package site

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type RuntimeOptions struct {
	LanguageRoot string
	AssetRoot    string
	Languages    []string
	PollInterval time.Duration
	OnError      func(error)
	// DeferAdminReload 为真时，后台每次增删改外链只入库（不立即重建前台蜘蛛内存快照、不冲刷缓存），
	// 统一由每日 ScheduledReloadHours（默认 00:00 与 12:00）准点一次性发车生效。
	DeferAdminReload     bool
	ScheduledReloadHours []int
	ReloadLocation       *time.Location
	NowFunc              func() time.Time
	OnReload             func(*Snapshot)
}

// Snapshot and everything reachable from it are read-only after publication.
// Retain one Snapshot for an entire HTTP request to avoid mixing revisions.
type Snapshot struct {
	Hub                     HubSnapshot
	LinkMetadata            map[uint]RuntimeLinkMetadata
	TargetWeightMultipliers map[string]float64
	LocalImageFiles         map[string]bool
	Revision              uint64
	LoadedAt              time.Time
	Config                SiteConfig
	Configs               []SiteConfig
	Apps                  []App
	Links                 []SiteLink
	DomainBindings        []DomainBinding
	ImageBindings         []DomainImageBinding
	InternalDomains       []InternalDomain
	MainPageExternalLinks []SiteLink
	Bank                  *LanguageBank
	Languages             []string
	legacyBySite          *sync.Map
}

type Runtime struct {
	db           *gorm.DB
	opts         RuntimeOptions
	current      atomic.Pointer[Snapshot]
	adminCurrent atomic.Pointer[Snapshot]
	exposures    *spiderExposurePersistence
	reloadMu     sync.Mutex
	adminMu      sync.Mutex
	hooksMu      sync.Mutex
	reloadHooks  []func(*Snapshot)
}

func runtimeLanguages(langs []string) ([]string, error) {
	out := []string{"id"}
	seen := map[string]bool{"id": true}
	for _, lang := range langs {
		lang = strings.ToLower(strings.TrimSpace(lang))
		if !languagePattern.MatchString(lang) {
			return nil, fmt.Errorf("invalid language %q", lang)
		}
		if !seen[lang] {
			out = append(out, lang)
			seen[lang] = true
		}
	}
	return out, nil
}

func NewRuntime(ctx context.Context, db *gorm.DB, opts RuntimeOptions) (*Runtime, error) {
	if db == nil {
		return nil, fmt.Errorf("runtime database is required")
	}
	langs, err := runtimeLanguages(opts.Languages)
	if err != nil {
		return nil, err
	}
	opts.Languages = langs
	if opts.PollInterval <= 0 {
		opts.PollInterval = 2 * time.Second
	}
	if len(opts.ScheduledReloadHours) == 0 {
		opts.ScheduledReloadHours = []int{0, 12}
	} else {
		opts.ScheduledReloadHours = normalizeReloadHours(opts.ScheduledReloadHours)
	}
	if opts.ReloadLocation == nil {
		opts.ReloadLocation = time.FixedZone("UTC+7", 7*3600)
	}
	r := &Runtime{
		db:        db,
		opts:      opts,
		exposures: newSpiderExposurePersistence(db, opts.ReloadLocation),
	}
	if err := r.Reload(ctx); err != nil {
		return nil, err
	}
	return r, nil
}

func (r *Runtime) ExposureTracker() *spiderExposurePersistence {
	if r == nil {
		return nil
	}
	return r.exposures
}

func (r *Runtime) Snapshot() *Snapshot     { return r.current.Load() }
func (r *Runtime) DeferAdminReload() bool  { return r != nil && r.opts.DeferAdminReload }
func (r *Runtime) ReloadLocation() *time.Location {
	if r == nil || r.opts.ReloadLocation == nil {
		return time.FixedZone("UTC+7", 7*3600)
	}
	return r.opts.ReloadLocation
}

func (r *Runtime) now() time.Time {
	if r != nil && r.opts.NowFunc != nil {
		return r.opts.NowFunc()
	}
	return time.Now()
}

// NextScheduledReload 计算距离给定时间最近的下一个定时发车时刻（默认每日 00:00 与 12:00）。
func (r *Runtime) NextScheduledReload(from time.Time) time.Time {
	loc := r.ReloadLocation()
	hours := []int{0, 12}
	if r != nil && len(r.opts.ScheduledReloadHours) > 0 {
		hours = r.opts.ScheduledReloadHours
	}
	localNow := from.In(loc)
	y, m, d := localNow.Date()
	for dayOffset := 0; dayOffset <= 1; dayOffset++ {
		for _, h := range hours {
			cand := time.Date(y, m, d+dayOffset, h, 0, 0, 0, loc)
			if cand.After(localNow) {
				return cand
			}
		}
	}
	return time.Date(y, m, d+1, hours[0], 0, 0, 0, loc)
}

func normalizeReloadHours(hours []int) []int {
	seen := map[int]bool{}
	out := make([]int, 0, len(hours))
	for _, h := range hours {
		if h >= 0 && h <= 23 && !seen[h] {
			seen[h] = true
			out = append(out, h)
		}
	}
	if len(out) == 0 {
		return []int{0, 12}
	}
	sort.Ints(out)
	return out
}

// ParseReloadHours 解析环境变量 RELOAD_HOURS（如 "0,12"）。
func ParseReloadHours(raw string) ([]int, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return []int{0, 12}, nil
	}
	parts := strings.Split(raw, ",")
	out := make([]int, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		h, err := strconv.Atoi(part)
		if err != nil || h < 0 || h > 23 {
			return nil, fmt.Errorf("invalid reload hour %q (must be 0..23)", part)
		}
		out = append(out, h)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("RELOAD_HOURS must contain at least one hour")
	}
	return normalizeReloadHours(out), nil
}

// ParseReloadTimezone 解析环境变量 RELOAD_TZ，内置常见亚洲与 UTC 偏移兜底，即使精简容器未装 tzdata 也能稳定运行。
func ParseReloadTimezone(raw string) (*time.Location, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.FixedZone("UTC+7", 7*3600), nil
	}
	switch strings.ToUpper(raw) {
	case "UTC", "GMT":
		return time.UTC, nil
	case "UTC+7", "GMT+7", "ASIA/JAKARTA", "ASIA/BANGKOK", "ASIA/HO_CHI_MINH", "ASIA/SAIGON":
		if loc, err := time.LoadLocation(raw); err == nil {
			return loc, nil
		}
		return time.FixedZone("UTC+7", 7*3600), nil
	case "UTC+8", "GMT+8", "ASIA/SHANGHAI", "ASIA/SINGAPORE", "ASIA/MANILA":
		if loc, err := time.LoadLocation(raw); err == nil {
			return loc, nil
		}
		return time.FixedZone("UTC+8", 8*3600), nil
	}
	loc, err := time.LoadLocation(raw)
	if err != nil {
		return nil, fmt.Errorf("unknown RELOAD_TZ %q: %w", raw, err)
	}
	return loc, nil
}

// AdminSnapshot 为后台管理列表提供实时最新入库视图，而绝不干扰前台蜘蛛正在读取的 12:00/00:00 锁定快照与缓存池。
func (r *Runtime) AdminSnapshot(ctx context.Context) *Snapshot {
	if r == nil {
		return nil
	}
	if !r.opts.DeferAdminReload {
		return r.Snapshot()
	}
	var rev RuntimeRevision
	if err := r.db.WithContext(ctx).First(&rev, 1).Error; err != nil {
		if adm := r.adminCurrent.Load(); adm != nil {
			return adm
		}
		return r.Snapshot()
	}
	if adm := r.adminCurrent.Load(); adm != nil && adm.Revision == rev.Revision {
		return adm
	}
	r.adminMu.Lock()
	defer r.adminMu.Unlock()
	if adm := r.adminCurrent.Load(); adm != nil && adm.Revision == rev.Revision {
		return adm
	}
	s, err := r.buildSnapshotFromDB(ctx)
	if err != nil {
		if adm := r.adminCurrent.Load(); adm != nil {
			return adm
		}
		return r.Snapshot()
	}
	r.adminCurrent.Store(s)
	return s
}

// Reload builds a complete replacement. A failed read preserves the old snapshot.
func (r *Runtime) Reload(ctx context.Context) error {
	r.reloadMu.Lock()
	defer r.reloadMu.Unlock()
	s, err := r.buildSnapshotFromDB(ctx)
	if err != nil {
		return err
	}
	r.current.Store(s)
	r.adminCurrent.Store(s)
	publishActiveTargetMultipliers(s.TargetWeightMultipliers)
	if r.opts.OnReload != nil {
		r.opts.OnReload(s)
	}
	r.hooksMu.Lock()
	hooks := make([]func(*Snapshot), len(r.reloadHooks))
	copy(hooks, r.reloadHooks)
	r.hooksMu.Unlock()
	for _, fn := range hooks {
		if fn != nil {
			fn(s)
		}
	}
	return nil
}

// RegisterReloadHook 注册内存快照发车回调（如清空进程内预压缩成品页缓存池）。
func (r *Runtime) RegisterReloadHook(fn func(*Snapshot)) {
	if r == nil || fn == nil {
		return
	}
	r.hooksMu.Lock()
	r.reloadHooks = append(r.reloadHooks, fn)
	r.hooksMu.Unlock()
}

func (r *Runtime) buildSnapshotFromDB(ctx context.Context) (*Snapshot, error) {
	s := &Snapshot{Languages: append([]string(nil), r.opts.Languages...), legacyBySite: &sync.Map{}}
	var versions []LanguageVersion
	var metadata []RuntimeLinkMetadata
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var rev RuntimeRevision
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&rev, 1).Error; err != nil {
			return err
		}
		s.Revision = rev.Revision
		for _, q := range []*gorm.DB{
			tx.Order("site_key asc").Find(&s.Configs),
			tx.Preload("Screenshots", func(db *gorm.DB) *gorm.DB { return db.Order("position asc") }).Order("name asc, id asc").Find(&s.Apps),
			tx.Order("weight desc, id asc").Find(&s.Links),
			tx.Order("domain asc").Find(&s.DomainBindings),
			tx.Order("domain asc").Find(&s.ImageBindings),
			tx.Order("weight desc, id asc").Find(&s.InternalDomains),
			tx.Order("language asc").Find(&versions),
			tx.Order("link_id asc").Find(&metadata),
		} {
			if q.Error != nil {
				return q.Error
			}
		}
		var err error
		s.Hub, err = loadRuntimeHub(tx, s.Links)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("load runtime snapshot: %w", err)
	}
	s.LinkMetadata = map[uint]RuntimeLinkMetadata{}
	for _, m := range metadata {
		s.LinkMetadata[m.LinkID] = m
	}
	s.Config = SiteConfig{SiteKey: "default", DisplayName: "APK Hub", DefaultLanguage: "id", RoutePrefix: "", DownloadBaseURL: "https://download.invalid/apk/", ImageBasePath: "/assets", ExternalLinkLimit: 12, MaxRelatedLinks: 6}
	for _, cfg := range s.Configs {
		if cfg.SiteKey == "default" {
			s.Config = cfg
		}
	}
	if s.Config.DefaultLanguage == "" {
		s.Config.DefaultLanguage = "id"
	}
	for _, link := range s.Links {
		if link.Kind == "main-external" {
			s.MainPageExternalLinks = append(s.MainPageExternalLinks, link)
		}
	}
	// Reuse the previous immutable bank when only unrelated data changed.
	bank := &LanguageBank{languages: map[string]languageData{}}
	for _, v := range versions {
		data, err := decodeRuntimeBank(v.Payload)
		if err != nil {
			return nil, fmt.Errorf("decode active bank %s: %w", v.Language, err)
		}
		bank.languages[v.Language] = data
	}
	for _, lang := range s.Languages {
		if _, ok := bank.languages[lang]; ok {
			continue
		}
		if old := r.Snapshot(); old != nil && old.Bank != nil {
			if data, ok := old.Bank.languages[lang]; ok {
				bank.languages[lang] = data
				continue
			}
		}
		if r.opts.LanguageRoot == "" {
			continue
		}
		data, err := readRuntimeLanguage(ctx, r.opts.LanguageRoot, lang)
		if err != nil {
			return nil, err
		}
		bank.languages[lang] = data
	}
	if r.opts.AssetRoot != "" {
		files, err := IndexLegacyLocalImageFiles(r.opts.AssetRoot)
		if err != nil {
			return nil, fmt.Errorf("index local images: %w", err)
		}
		s.LocalImageFiles = files
	}
	s.Bank = bank
	s.TargetWeightMultipliers = computeExposureHungerMultipliers(ctx, r.db, r.ReloadLocation(), s.Links, globalTargetCircuitBreaker, r.now())
	s.LoadedAt = time.Now().UTC()
	return s, nil
}

// ReloadIfChanged performs one cheap revision query; no public request calls it.
func (r *Runtime) ReloadIfChanged(ctx context.Context) error {
	var rev RuntimeRevision
	if err := r.db.WithContext(ctx).First(&rev, 1).Error; err != nil {
		return err
	}
	if old := r.Snapshot(); old != nil && old.Revision == rev.Revision {
		return nil
	}
	return r.Reload(ctx)
}

func (r *Runtime) Run(ctx context.Context) error {
	if r.exposures != nil {
		flusherDone := make(chan struct{})
		go func() {
			defer close(flusherDone)
			r.exposures.RunBackgroundFlusher(ctx)
		}()
		defer func() { <-flusherDone }()
	}
	go r.RunBackgroundHealthMonitor(ctx)
	if r.opts.DeferAdminReload {
		return r.runScheduled(ctx)
	}
	ticker := time.NewTicker(r.opts.PollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			if err := r.ReloadIfChanged(ctx); err != nil && r.opts.OnError != nil {
				r.opts.OnError(err)
			}
		}
	}
}

// runScheduled 严格只在每日定时发车整点（默认 00:00 与 12:00）检查并一次性原子刷新前台内存快照，
// 彻底消灭平时逐条上架外链导致的内存反复重载与缓存震荡。
func (r *Runtime) runScheduled(ctx context.Context) error {
	for {
		now := r.now()
		next := r.NextScheduledReload(now)
		wait := next.Sub(now)
		if wait < 50*time.Millisecond {
			wait = 50 * time.Millisecond
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil
		case <-timer.C:
			// 每日 00:00 / 12:00 定时发车时强制刷新一次快照，使新入库外链与当日曝光缺口补量权重、死链熔断状态准点同步生效
			if err := r.Reload(ctx); err != nil && r.opts.OnError != nil {
				r.opts.OnError(err)
			}
		}
	}
}

func snapshotHost(host string) string {
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	return strings.ToLower(strings.TrimSuffix(strings.Trim(host, "[]"), "."))
}

// ConfigForHost 按候选域名的先后顺序解析站点配置：先命中绑定的域名生效。
// 公开请求传入 (domain 参数域名, 入口 Host)，与语言绑定的解析顺序一致。
func (s *Snapshot) ConfigForHost(hosts ...string) SiteConfig {
	cfg := s.Config
domains:
	for _, host := range hosts {
		host = snapshotHost(host)
		for _, b := range s.DomainBindings {
			if b.Domain == host {
				for _, v := range s.Configs {
					if v.SiteKey == b.SiteKey {
						cfg = v
						break
					}
				}
				cfg.DefaultLanguage = b.Language
				break domains
			}
		}
	}
images:
	for _, host := range hosts {
		host = snapshotHost(host)
		for _, b := range s.ImageBindings {
			if b.Domain == host {
				cfg.ImageBasePath = b.ImageBasePath
				break images
			}
		}
	}
	return cfg
}

func (s *Snapshot) ActiveApps() []App {
	out := make([]App, 0, len(s.Apps))
	for _, a := range s.Apps {
		if a.Active {
			out = append(out, a)
		}
	}
	return out
}

func (s *Snapshot) FindApp(slug string) (App, bool) {
	for _, a := range s.Apps {
		if a.Active && a.Slug == slug {
			return a, true
		}
	}
	return App{}, false
}

func (s *Snapshot) LinksFor(siteKey, kind, appSlug, language, host string) []SiteLink {
	out := []SiteLink{}
	host = snapshotHost(host)
	for _, l := range s.Links {
		if l.Enabled && l.SiteKey == siteKey && l.Kind == kind && l.Language == language && (l.AppSlug == "" || l.AppSlug == appSlug) && (l.Domain == "" || l.Domain == "global" || l.Domain == host) {
			out = append(out, l)
		}
	}
	return out
}

type runtimeBankJSON struct {
	Words     []string `json:"words"`
	Sentences []string `json:"sentences"`
}

func decodeRuntimeBank(payload string) (languageData, error) {
	var b runtimeBankJSON
	if err := json.Unmarshal([]byte(payload), &b); err != nil {
		return languageData{}, err
	}
	if len(b.Words) == 0 || len(b.Sentences) == 0 {
		return languageData{}, fmt.Errorf("bank requires words and sentences")
	}
	return languageData{words: b.Words, sentences: b.Sentences}, nil
}

// SortedInternalDomains returns matching enabled cross-domain navigation.
func (s *Snapshot) SortedInternalDomains(siteKey, lang string) []InternalDomain {
	out := []InternalDomain{}
	for _, d := range s.InternalDomains {
		if d.Enabled && d.SiteKey == siteKey && d.Language == lang {
			out = append(out, d)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Weight == out[j].Weight {
			return out[i].ID < out[j].ID
		}
		return out[i].Weight > out[j].Weight
	})
	return out
}
