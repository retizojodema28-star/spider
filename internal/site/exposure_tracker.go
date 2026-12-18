package site

import (
	"context"
	"net/url"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// SpiderDailyOverview 按天（UTC+7 业务时区）持久化全局搜索引擎蜘蛛访问与外链总曝光汇总（每天仅 1 行）。
type SpiderDailyOverview struct {
	StatDate             string    `gorm:"primaryKey;size:10" json:"stat_date"`
	GooglebotMobileHits  uint64    `gorm:"not null;default:0" json:"googlebot_mobile_hits"`
	GooglebotDesktopHits uint64    `gorm:"not null;default:0" json:"googlebot_desktop_hits"`
	BingbotHits          uint64    `gorm:"not null;default:0" json:"bingbot_hits"`
	OtherBotHits         uint64    `gorm:"not null;default:0" json:"other_bot_hits"`
	FilteredHumanHits    uint64    `gorm:"not null;default:0" json:"filtered_human_hits"`
	HubRouteBotHits      uint64    `gorm:"not null;default:0" json:"hub_route_bot_hits"`
	DetailRouteBotHits   uint64    `gorm:"not null;default:0" json:"detail_route_bot_hits"`
	FeedRouteBotHits     uint64    `gorm:"not null;default:0" json:"feed_route_bot_hits"`
	GoogleLinkExposures  uint64    `gorm:"not null;default:0" json:"google_link_exposures"`
	OtherLinkExposures   uint64    `gorm:"not null;default:0" json:"other_link_exposures"`
	ActivePartnerCount   int       `gorm:"not null;default:0" json:"active_partner_count"`
	UpdatedAt            time.Time `json:"updated_at"`
}

// SpiderLinkExposureDaily 按天记录每一个在库外链目标主站被真实搜索引擎蜘蛛抓取展示的曝光明细（联合唯一键 stat_date + target_domain）。
type SpiderLinkExposureDaily struct {
	ID                     uint      `gorm:"primaryKey" json:"id"`
	StatDate               string    `gorm:"size:10;not null;uniqueIndex:idx_spider_exp_date_domain,priority:1;index" json:"stat_date"`
	TargetDomain           string    `gorm:"size:255;not null;uniqueIndex:idx_spider_exp_date_domain,priority:2;index" json:"target_domain"`
	GoogleExposures        uint64    `gorm:"not null;default:0" json:"google_exposures"`
	GoogleMobileExposures  uint64    `gorm:"not null;default:0" json:"google_mobile_exposures"`
	GoogleDesktopExposures uint64    `gorm:"not null;default:0" json:"google_desktop_exposures"`
	OtherBotExposures      uint64    `gorm:"not null;default:0" json:"other_bot_exposures"`
	PartnerCount           int       `gorm:"not null;default:0" json:"partner_count"`
	SamplePartners         string    `gorm:"size:1000;not null;default:''" json:"sample_partners"`
	LastBotAt              time.Time `json:"last_bot_at"`
	UpdatedAt              time.Time `json:"updated_at"`
}

type botClassifyKind int

const (
	botKindGoogleMobile botClassifyKind = iota + 1
	botKindGoogleDesktop
	botKindBing
	botKindOther
)

func classifyVerifiedBotUA(ua string) botClassifyKind {
	lower := strings.ToLower(ua)
	switch {
	case strings.Contains(lower, "google"):
		if strings.Contains(lower, "mobile") || strings.Contains(lower, "android") {
			return botKindGoogleMobile
		}
		return botKindGoogleDesktop
	case strings.Contains(lower, "bing") || strings.Contains(lower, "adidxbot") || strings.Contains(lower, "microsoftpreview"):
		return botKindBing
	default:
		return botKindOther
	}
}

type spiderRouteKind int

const (
	spiderRouteDetail spiderRouteKind = iota
	spiderRouteHub
	spiderRouteFeed
)

// normalizeExposureTargetDomain 将外链记录的 Domain 或 TargetURL 统一归一化为可与建站系统精确配比的主域名（小写、去端口、去末尾点与 www.）。
func normalizeExposureTargetDomain(domain, targetURL string) string {
	raw := strings.TrimSpace(strings.ToLower(domain))
	if raw == "" || raw == "global" || strings.Contains(raw, "/") {
		raw = ""
	}
	if raw == "" && targetURL != "" {
		if u, err := url.Parse(strings.TrimSpace(targetURL)); err == nil && u.Hostname() != "" {
			raw = strings.ToLower(u.Hostname())
		}
	}
	if idx := strings.IndexByte(raw, ':'); idx >= 0 {
		raw = raw[:idx]
	}
	raw = strings.Trim(raw, ".")
	raw = strings.TrimPrefix(raw, "www.")
	return raw
}

// extractExposedTargetHostsFromLegacy 提取详情页/金字塔页实际渲染展示给蜘蛛的唯一外链目标域名集合。
func extractExposedTargetHostsFromLegacy(page LegacyPage) []string {
	seen := make(map[string]struct{}, 8)
	out := make([]string, 0, 6)
	add := func(rawURL string) {
		d := normalizeExposureTargetDomain("", rawURL)
		if d == "" || d == "download.invalid" {
			return
		}
		if _, ok := seen[d]; !ok {
			seen[d] = struct{}{}
			out = append(out, d)
		}
	}
	if len(page.LeadEditorialParagraphs) > 0 {
		for _, para := range page.LeadEditorialParagraphs {
			if para.Link != nil && para.Link.Path != "" {
				add(para.Link.Path)
			}
		}
	}
	for _, lk := range page.BodyExternalLinks {
		add(lk.Path)
	}
	if len(out) == 0 && len(page.LeadEditorialParagraphs) == 0 {
		for _, lk := range page.ExternalLinks {
			add(lk.Path)
		}
	}
	return out
}

// extractExposedTargetHostsFromHub 提取 /link/ 聚合页实际渲染展示给蜘蛛的唯一外链目标域名集合。
func extractExposedTargetHostsFromHub(page HubPage) []string {
	seen := make(map[string]struct{}, 16)
	out := make([]string, 0, 12)
	add := func(domain, rawURL string) {
		d := normalizeExposureTargetDomain(domain, rawURL)
		if d == "" {
			return
		}
		if _, ok := seen[d]; !ok {
			seen[d] = struct{}{}
			out = append(out, d)
		}
	}
	for _, art := range page.ArticleBlocks {
		if art.Link != nil {
			add(art.Link.Domain, art.Link.URL)
		}
	}
	for _, lk := range page.DisplayLeftLinks {
		add(lk.Domain, lk.URL)
	}
	for _, lk := range page.BottomLinks {
		add(lk.Domain, lk.URL)
	}
	return out
}

// extractExposedTargetHostsFromSiteLinks 提取 /feed.php 推荐流实际输出给蜘蛛的唯一外链目标域名集合。
func extractExposedTargetHostsFromSiteLinks(links []SiteLink) []string {
	seen := make(map[string]struct{}, len(links))
	out := make([]string, 0, len(links))
	for _, lk := range links {
		d := normalizeExposureTargetDomain(lk.Domain, lk.TargetURL)
		if d == "" {
			continue
		}
		if _, ok := seen[d]; !ok {
			seen[d] = struct{}{}
			out = append(out, d)
		}
	}
	return out
}

type overviewDayDelta struct {
	googleMobile      uint64
	googleDesktop     uint64
	bing              uint64
	otherBot          uint64
	filteredHuman     uint64
	hubHits           uint64
	detailHits        uint64
	feedHits          uint64
	googleExposures   uint64
	otherExposures    uint64
}

type targetDayDelta struct {
	googleExposures  uint64
	googleMobileExp  uint64
	googleDesktopExp uint64
	otherBotExp      uint64
	lastBotAt        time.Time
	newPartners      map[string]struct{}
}

// spiderExposurePersistence 在内存中高速攒批外链曝光与蜘蛛访问增量，后台定时批量合并落盘到 MySQL，
// 既保证 30,000+ QPS 下前台请求 0 SQL 查询、0 阻塞，又保证跨天跨重启永久保留完整的按日配比账本。
type spiderExposurePersistence struct {
	db       *gorm.DB
	loc      *time.Location
	dirty    atomic.Bool
	lastSync atomic.Int64

	mu            sync.Mutex
	overviews     map[string]*overviewDayDelta            // statDate -> delta
	dayPartners   map[string]map[string]struct{}          // statDate -> set of active partner domains
	targetDeltas  map[string]map[string]*targetDayDelta   // statDate -> targetDomain -> delta
	knownPartners map[string]map[string]map[string]bool   // statDate -> targetDomain -> partnerRoot -> seen today
	flushMu       sync.Mutex
}

func newSpiderExposurePersistence(db *gorm.DB, loc *time.Location) *spiderExposurePersistence {
	if loc == nil {
		loc = time.FixedZone("UTC+7", 7*3600)
	}
	p := &spiderExposurePersistence{
		db:            db,
		loc:           loc,
		overviews:     make(map[string]*overviewDayDelta),
		dayPartners:   make(map[string]map[string]struct{}),
		targetDeltas:  make(map[string]map[string]*targetDayDelta),
		knownPartners: make(map[string]map[string]map[string]bool),
	}
	return p
}

func (p *spiderExposurePersistence) statDateFor(now time.Time) string {
	if now.IsZero() {
		now = time.Now()
	}
	return now.In(p.loc).Format("2006-01-02")
}

func (p *spiderExposurePersistence) RecordHumanFiltered(now time.Time) {
	if p == nil || p.db == nil {
		return
	}
	day := p.statDateFor(now)
	p.mu.Lock()
	ov := p.overviews[day]
	if ov == nil {
		ov = &overviewDayDelta{}
		p.overviews[day] = ov
	}
	ov.filteredHuman++
	p.mu.Unlock()
	p.dirty.Store(true)
}

func (p *spiderExposurePersistence) RecordBotVisitAndExposures(ua, partnerDomain string, routeKind spiderRouteKind, exposedTargets []string, now time.Time) {
	if p == nil || p.db == nil {
		return
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	day := p.statDateFor(now)
	kind := classifyVerifiedBotUA(ua)
	isGoogle := kind == botKindGoogleMobile || kind == botKindGoogleDesktop
	partnerRoot := partnerRampRootDomain(partnerDomain)
	if partnerRoot == "" {
		partnerRoot = strings.ToLower(strings.TrimSpace(partnerDomain))
	}
	if partnerRoot != "" && !isTrackablePublicDomain(partnerRoot) && !isLiteralIPHost(partnerRoot) {
		partnerRoot = ""
	}

	p.mu.Lock()
	ov := p.overviews[day]
	if ov == nil {
		ov = &overviewDayDelta{}
		p.overviews[day] = ov
	}
	switch kind {
	case botKindGoogleMobile:
		ov.googleMobile++
	case botKindGoogleDesktop:
		ov.googleDesktop++
	case botKindBing:
		ov.bing++
	default:
		ov.otherBot++
	}
	switch routeKind {
	case spiderRouteHub:
		ov.hubHits++
	case spiderRouteFeed:
		ov.feedHits++
	default:
		ov.detailHits++
	}
	if partnerRoot != "" {
		pset := p.dayPartners[day]
		if pset == nil {
			pset = make(map[string]struct{})
			p.dayPartners[day] = pset
		}
		if len(pset) < partnerTrackerMaxEntries {
			pset[partnerRoot] = struct{}{}
		}
	}

	if len(exposedTargets) > 0 {
		if isGoogle {
			ov.googleExposures += uint64(len(exposedTargets))
		} else {
			ov.otherExposures += uint64(len(exposedTargets))
		}
		byTarget := p.targetDeltas[day]
		if byTarget == nil {
			byTarget = make(map[string]*targetDayDelta, 128)
			p.targetDeltas[day] = byTarget
		}
		knownByDay := p.knownPartners[day]
		if knownByDay == nil {
			knownByDay = make(map[string]map[string]bool, 128)
			p.knownPartners[day] = knownByDay
		}
		for _, target := range exposedTargets {
			if target == "" {
				continue
			}
			td := byTarget[target]
			if td == nil {
				td = &targetDayDelta{}
				byTarget[target] = td
			}
			switch kind {
			case botKindGoogleMobile:
				td.googleExposures++
				td.googleMobileExp++
			case botKindGoogleDesktop:
				td.googleExposures++
				td.googleDesktopExp++
			default:
				td.otherBotExp++
			}
			if now.After(td.lastBotAt) {
				td.lastBotAt = now
			}
			if partnerRoot != "" {
				seenMap := knownByDay[target]
				if seenMap == nil {
					seenMap = make(map[string]bool, 16)
					knownByDay[target] = seenMap
				}
				if !seenMap[partnerRoot] && len(seenMap) < 2000 {
					seenMap[partnerRoot] = true
					if td.newPartners == nil {
						td.newPartners = make(map[string]struct{}, 4)
					}
					td.newPartners[partnerRoot] = struct{}{}
				}
			}
		}
	}
	// 防止跨多天运行后内存保留过期天的 partner 去重缓存：只保留最近 2 天
	if len(p.knownPartners) > 2 {
		for k := range p.knownPartners {
			if k != day {
				delete(p.knownPartners, k)
			}
		}
	}
	if len(p.dayPartners) > 2 {
		for k := range p.dayPartners {
			if k != day {
				delete(p.dayPartners, k)
			}
		}
	}
	p.mu.Unlock()
	p.dirty.Store(true)
}

// RunBackgroundFlusher 每 30 秒自动把内存攒下的蜘蛛与外链曝光增量刷入数据库，并在进程退出时兜底刷盘一次。
func (p *spiderExposurePersistence) RunBackgroundFlusher(ctx context.Context) {
	if p == nil || p.db == nil {
		return
	}
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			flushCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			_ = p.Flush(flushCtx)
			cancel()
			return
		case <-ticker.C:
			if p.dirty.Load() {
				flushCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
				_ = p.Flush(flushCtx)
				cancel()
			}
		}
	}
}

// FlushIfStale 供后台查看统计看板前调用：若存在未落盘增量且距上次落盘已超 minInterval，立刻同步刷盘使管理员看到最新实时数字。
func (p *spiderExposurePersistence) FlushIfStale(ctx context.Context, minInterval time.Duration) {
	if p == nil || p.db == nil || !p.dirty.Load() {
		return
	}
	nowUnix := time.Now().UnixNano()
	if minInterval > 0 && nowUnix-p.lastSync.Load() < minInterval.Nanoseconds() {
		return
	}
	_ = p.Flush(ctx)
}

func (p *spiderExposurePersistence) Flush(ctx context.Context) error {
	if p == nil || p.db == nil {
		return nil
	}
	p.flushMu.Lock()
	defer p.flushMu.Unlock()

	p.mu.Lock()
	if len(p.overviews) == 0 && len(p.targetDeltas) == 0 {
		p.dirty.Store(false)
		p.mu.Unlock()
		return nil
	}
	overviewsSnap := p.overviews
	p.overviews = make(map[string]*overviewDayDelta)
	targetsSnap := p.targetDeltas
	p.targetDeltas = make(map[string]map[string]*targetDayDelta)
	partnerCountByDay := make(map[string]int, len(p.dayPartners))
	for day, pset := range p.dayPartners {
		partnerCountByDay[day] = len(pset)
	}
	p.dirty.Store(false)
	p.mu.Unlock()

	nowUTC := time.Now().UTC()
	db := p.db.WithContext(ctx)

	for day, ov := range overviewsSnap {
		activeCnt := partnerCountByDay[day]
		row := SpiderDailyOverview{
			StatDate:             day,
			GooglebotMobileHits:  ov.googleMobile,
			GooglebotDesktopHits: ov.googleDesktop,
			BingbotHits:          ov.bing,
			OtherBotHits:         ov.otherBot,
			FilteredHumanHits:    ov.filteredHuman,
			HubRouteBotHits:      ov.hubHits,
			DetailRouteBotHits:   ov.detailHits,
			FeedRouteBotHits:     ov.feedHits,
			GoogleLinkExposures:  ov.googleExposures,
			OtherLinkExposures:   ov.otherExposures,
			ActivePartnerCount:   activeCnt,
			UpdatedAt:            nowUTC,
		}
		err := db.Clauses(clause.OnConflict{
			Columns: []clause.Column{{Name: "stat_date"}},
			DoUpdates: clause.Assignments(map[string]any{
				"googlebot_mobile_hits":  gorm.Expr("googlebot_mobile_hits + ?", ov.googleMobile),
				"googlebot_desktop_hits": gorm.Expr("googlebot_desktop_hits + ?", ov.googleDesktop),
				"bingbot_hits":           gorm.Expr("bingbot_hits + ?", ov.bing),
				"other_bot_hits":         gorm.Expr("other_bot_hits + ?", ov.otherBot),
				"filtered_human_hits":    gorm.Expr("filtered_human_hits + ?", ov.filteredHuman),
				"hub_route_bot_hits":     gorm.Expr("hub_route_bot_hits + ?", ov.hubHits),
				"detail_route_bot_hits":  gorm.Expr("detail_route_bot_hits + ?", ov.detailHits),
				"feed_route_bot_hits":    gorm.Expr("feed_route_bot_hits + ?", ov.feedHits),
				"google_link_exposures":  gorm.Expr("google_link_exposures + ?", ov.googleExposures),
				"other_link_exposures":   gorm.Expr("other_link_exposures + ?", ov.otherExposures),
				"active_partner_count":   gorm.Expr("CASE WHEN ? > active_partner_count THEN ? ELSE active_partner_count END", activeCnt, activeCnt),
				"updated_at":             nowUTC,
			}),
		}).Create(&row).Error
		if err != nil {
			return err
		}
	}

	for day, byTarget := range targetsSnap {
		if len(byTarget) == 0 {
			continue
		}
		domains := make([]string, 0, len(byTarget))
		for dom := range byTarget {
			domains = append(domains, dom)
		}
		var existingRows []SpiderLinkExposureDaily
		_ = db.Where("stat_date = ? AND target_domain IN ?", day, domains).Find(&existingRows).Error
		existingMap := make(map[string]SpiderLinkExposureDaily, len(existingRows))
		for _, er := range existingRows {
			existingMap[er.TargetDomain] = er
		}

		upserts := make([]SpiderLinkExposureDaily, 0, len(byTarget))
		for dom, td := range byTarget {
			prev, exists := existingMap[dom]
			mergedSamples, addedCount := mergePartnerSamples(prev.SamplePartners, td.newPartners, 12)
			newPartnerTotal := prev.PartnerCount + addedCount
			if !exists {
				newPartnerTotal = len(td.newPartners)
			}
			lastAt := td.lastBotAt
			if exists && prev.LastBotAt.After(lastAt) {
				lastAt = prev.LastBotAt
			}
			if lastAt.IsZero() {
				lastAt = nowUTC
			}
			upserts = append(upserts, SpiderLinkExposureDaily{
				StatDate:               day,
				TargetDomain:           dom,
				GoogleExposures:        prev.GoogleExposures + td.googleExposures,
				GoogleMobileExposures:  prev.GoogleMobileExposures + td.googleMobileExp,
				GoogleDesktopExposures: prev.GoogleDesktopExposures + td.googleDesktopExp,
				OtherBotExposures:      prev.OtherBotExposures + td.otherBotExp,
				PartnerCount:           newPartnerTotal,
				SamplePartners:         mergedSamples,
				LastBotAt:              lastAt,
				UpdatedAt:              nowUTC,
			})
		}

		for start := 0; start < len(upserts); start += 100 {
			end := min(len(upserts), start+100)
			batch := upserts[start:end]
			err := db.Clauses(clause.OnConflict{
				Columns: []clause.Column{{Name: "stat_date"}, {Name: "target_domain"}},
				DoUpdates: clause.AssignmentColumns([]string{
					"google_exposures",
					"google_mobile_exposures",
					"google_desktop_exposures",
					"other_bot_exposures",
					"partner_count",
					"sample_partners",
					"last_bot_at",
					"updated_at",
				}),
			}).Create(&batch).Error
			if err != nil {
				return err
			}
		}
	}

	p.lastSync.Store(time.Now().UnixNano())
	return nil
}

func mergePartnerSamples(existingCSV string, incoming map[string]struct{}, maxKeep int) (mergedCSV string, newlyAdded int) {
	seen := make(map[string]bool, maxKeep+len(incoming))
	list := make([]string, 0, maxKeep)
	if existingCSV != "" {
		for _, part := range strings.Split(existingCSV, ",") {
			part = strings.TrimSpace(part)
			if part != "" && !seen[part] {
				seen[part] = true
				list = append(list, part)
			}
		}
	}
	if len(incoming) > 0 {
		incSorted := make([]string, 0, len(incoming))
		for p := range incoming {
			if p != "" {
				incSorted = append(incSorted, p)
			}
		}
		sort.Strings(incSorted)
		for _, p := range incSorted {
			if !seen[p] {
				seen[p] = true
				newlyAdded++
				if len(list) < maxKeep {
					list = append(list, p)
				}
			}
		}
	}
	return strings.Join(list, ","), newlyAdded
}
