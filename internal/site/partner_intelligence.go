package site

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"
)

// ==================== 方向 8：裸 IP 合作站真实域名自动认领记忆库 ====================

type bareIPMemoryStore struct {
	mu      sync.RWMutex
	mapping map[string]string // bareIP -> resolvedDomain
}

var globalBareIPMemory = &bareIPMemoryStore{
	mapping: make(map[string]string, 256),
}

func normalizeBareIPKey(host string) string {
	h := strings.Trim(strings.TrimSpace(host), "[]")
	if idx := strings.LastIndexByte(h, ':'); idx >= 0 && !strings.Contains(h[:idx], ":") {
		h = h[:idx]
	}
	return strings.ToLower(h)
}

func rememberBareIPPartnerDomain(bareIP, resolvedDomain string) {
	ipKey := normalizeBareIPKey(bareIP)
	dom := strings.ToLower(strings.TrimSpace(resolvedDomain))
	if ipKey == "" || dom == "" || isLiteralIPHost(dom) || isTestOrInternalHost(dom) {
		return
	}
	globalBareIPMemory.mu.Lock()
	if len(globalBareIPMemory.mapping) < 4096 {
		globalBareIPMemory.mapping[ipKey] = dom
	}
	globalBareIPMemory.mu.Unlock()
}

func lookupRememberedBareIPDomain(bareIP string) (string, bool) {
	ipKey := normalizeBareIPKey(bareIP)
	if ipKey == "" {
		return "", false
	}
	globalBareIPMemory.mu.RLock()
	dom, ok := globalBareIPMemory.mapping[ipKey]
	globalBareIPMemory.mu.RUnlock()
	return dom, ok && dom != ""
}

func snapshotBareIPMappings() map[string]string {
	globalBareIPMemory.mu.RLock()
	defer globalBareIPMemory.mu.RUnlock()
	out := make(map[string]string, len(globalBareIPMemory.mapping))
	for k, v := range globalBareIPMemory.mapping {
		out[k] = v
	}
	return out
}

// ==================== 方向 9：正文锚文本 6:2:2 黄金比例自然多样化 ====================

// diversifyPartnerAnchorText 在真实外部合作站的正文内嵌外链上实施 6:2:2 自然白帽锚文本配比（防 Google Penguin 企鹅算法打击单一机械锚文本）：
// - 60%：原品牌核心锚文本（如 "TAIF168"）
// - 20%：品牌词 + 本土自然移动修饰词（如 "TAIF168 Resmi" / "TAIF168 Android"）
// - 20%：品牌词 + 目标主域名自然引述（如 "TAIF168 (taif168.org)"）
func diversifyPartnerAnchorText(rawAnchor, targetURL, lang, pageHash string, slot int) string {
	anchor := legacyTrim(rawAnchor)
	if anchor == "" {
		return anchor
	}
	dom := normalizeExposureTargetDomain("", targetURL)
	seed := sha1Hex("anchor-622-v1|" + pageHash + "|" + targetURL + "|" + strconv.Itoa(slot))
	bucket := int(hashUint32(seed[:8]) % 10)
	subVariant := int(hashUint32(seed[8:16]) % 2)

	switch {
	case bucket < 6: // 60% 纯品牌主词
		return anchor
	case bucket < 8: // 20% 品牌词 + 自然平台修饰词
		lowerAnchor := strings.ToLower(anchor)
		if strings.Contains(lowerAnchor, "apk") || strings.Contains(lowerAnchor, "android") || strings.Contains(lowerAnchor, "resmi") || strings.Contains(lowerAnchor, "oficial") {
			return anchor
		}
		switch lang {
		case "id":
			if subVariant == 0 {
				return anchor + " Resmi"
			}
			return anchor + " Android"
		case "vn":
			if subVariant == 0 {
				return anchor + " Chính Thức"
			}
			return anchor + " APK"
		case "pt":
			if subVariant == 0 {
				return anchor + " Oficial"
			}
			return anchor + " Mobile"
		default:
			if subVariant == 0 {
				return anchor + " Official"
			}
			return anchor + " Android"
		}
	default: // 20% 品牌 + 域名自然引用
		if dom == "" || strings.Contains(strings.ToLower(anchor), dom) {
			return anchor
		}
		if subVariant == 0 {
			return anchor + " (" + dom + ")"
		}
		return dom + " — " + anchor
	}
}

// ==================== 方向 2：目标外链静默验活与死链自动熔断器 ====================

const circuitBreakerFailThreshold = 3

type targetHealthEntry struct {
	TargetDomain     string    `json:"target_domain"`
	TargetURL        string    `json:"target_url"`
	ConsecutiveFails int       `json:"consecutive_fails"`
	Tripped          bool      `json:"tripped"`
	LastStatusCode   int       `json:"last_status_code"`
	LastError        string    `json:"last_error,omitempty"`
	LastCheckedAt    time.Time `json:"last_checked_at"`
}

type targetLinkCircuitBreaker struct {
	entries sync.Map // targetDomain -> *targetHealthEntry
}

var globalTargetCircuitBreaker = &targetLinkCircuitBreaker{}

func isDeadHTTPStatus(code int) bool {
	// 严禁将 401/403/405/429（Cloudflare 五秒盾 / WAF 防爬）误判为死链！
	switch code {
	case 404, 410, 500, 502, 503, 504, 520, 521, 522, 523, 525, 526, 530:
		return true
	}
	return false
}

func (cb *targetLinkCircuitBreaker) IsTripped(domain, targetURL string) bool {
	if cb == nil {
		return false
	}
	d := normalizeExposureTargetDomain(domain, targetURL)
	if d == "" {
		return false
	}
	if v, ok := cb.entries.Load(d); ok {
		return v.(*targetHealthEntry).Tripped
	}
	return false
}

func (cb *targetLinkCircuitBreaker) RecordProbeResult(domain, targetURL string, alive bool, statusCode int, errMsg string, now time.Time) {
	if cb == nil {
		return
	}
	d := normalizeExposureTargetDomain(domain, targetURL)
	if d == "" {
		return
	}
	var prev targetHealthEntry
	if v, ok := cb.entries.Load(d); ok {
		prev = *(v.(*targetHealthEntry))
	}
	next := targetHealthEntry{
		TargetDomain:   d,
		TargetURL:      targetURL,
		LastStatusCode: statusCode,
		LastCheckedAt:  now.UTC(),
	}
	if alive {
		next.ConsecutiveFails = 0
		next.Tripped = false
		next.LastError = ""
	} else {
		next.ConsecutiveFails = prev.ConsecutiveFails + 1
		next.Tripped = next.ConsecutiveFails >= circuitBreakerFailThreshold
		next.LastError = errMsg
	}
	cb.entries.Store(d, &next)
}

func (cb *targetLinkCircuitBreaker) TrippedSummary() (trippedList []targetHealthEntry, checkedTotal int) {
	if cb == nil {
		return nil, 0
	}
	cb.entries.Range(func(_, val any) bool {
		checkedTotal++
		entry := *(val.(*targetHealthEntry))
		if entry.Tripped {
			trippedList = append(trippedList, entry)
		}
		return true
	})
	sort.Slice(trippedList, func(i, j int) bool {
		return trippedList[i].TargetDomain < trippedList[j].TargetDomain
	})
	return trippedList, checkedTotal
}

func probeSingleTargetURL(ctx context.Context, client *http.Client, targetURL string) (alive bool, code int, errMsg string) {
	doReq := func(method string) (*http.Response, error) {
		req, err := http.NewRequestWithContext(ctx, method, targetURL, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; LinkHealthMonitor/1.0)")
		req.Header.Set("Accept", "text/html,*/*;q=0.8")
		return client.Do(req)
	}
	resp, err := doReq(http.MethodHead)
	if err == nil && resp != nil {
		code = resp.StatusCode
		_ = resp.Body.Close()
		if !isDeadHTTPStatus(code) {
			return true, code, ""
		}
	}
	// HEAD 失败或返回异常状态时，用带 Range 的轻量 GET 二次确认，避免部分源站禁用 HEAD 导致误判
	respGet, errGet := doReq(http.MethodGet)
	if errGet != nil {
		msg := errGet.Error()
		if len(msg) > 120 {
			msg = msg[:120]
		}
		return false, 0, msg
	}
	defer respGet.Body.Close()
	code = respGet.StatusCode
	if isDeadHTTPStatus(code) {
		return false, code, fmt.Sprintf("HTTP %d", code)
	}
	return true, code, ""
}

func defaultHealthProbeHTTPClient() *http.Client {
	tr := &http.Transport{
		DialContext:           (&net.Dialer{Timeout: 4 * time.Second}).DialContext,
		TLSHandshakeTimeout:   4 * time.Second,
		ResponseHeaderTimeout: 5 * time.Second,
		DisableKeepAlives:     true,
		TLSClientConfig:       &tls.Config{MinVersion: tls.VersionTLS12},
	}
	return &http.Client{
		Timeout:   6 * time.Second,
		Transport: tr,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 4 {
				return http.ErrUseLastResponse
			}
			return nil
		},
	}
}

func (cb *targetLinkCircuitBreaker) ProbeLinksOnce(ctx context.Context, links []SiteLink, client *http.Client) {
	if cb == nil || len(links) == 0 {
		return
	}
	if client == nil {
		client = defaultHealthProbeHTTPClient()
	}
	type targetJob struct {
		domain string
		url    string
	}
	seen := make(map[string]bool, len(links))
	jobs := make([]targetJob, 0, len(links))
	for _, lk := range links {
		if !lk.Enabled || lk.Kind != "external" || strings.TrimSpace(lk.TargetURL) == "" {
			continue
		}
		d := normalizeExposureTargetDomain(lk.Domain, lk.TargetURL)
		if d == "" || seen[d] || isTestOrInternalHost(d) {
			continue
		}
		seen[d] = true
		jobs = append(jobs, targetJob{domain: d, url: strings.TrimSpace(lk.TargetURL)})
	}
	if len(jobs) == 0 {
		return
	}

	const workers = 4
	ch := make(chan targetJob, len(jobs))
	for _, j := range jobs {
		ch <- j
	}
	close(ch)

	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for job := range ch {
				if ctx.Err() != nil {
					return
				}
				pCtx, cancel := context.WithTimeout(ctx, 6*time.Second)
				alive, code, errStr := probeSingleTargetURL(pCtx, client, job.url)
				cancel()
				cb.RecordProbeResult(job.domain, job.url, alive, code, errStr, time.Now().UTC())
			}
		}()
	}
	wg.Wait()
}

// RunBackgroundHealthMonitor 在生产守护进程中每 30 分钟温和巡检一次在库目标站连通性，自动熔断连续 3 次失联的死链并在恢复后自动解封。
func (r *Runtime) RunBackgroundHealthMonitor(ctx context.Context) {
	if r == nil || strings.EqualFold(strings.TrimSpace(envOr("LINK_HEALTH_PROBE_ENABLED", "true")), "false") {
		return
	}
	client := defaultHealthProbeHTTPClient()
	// 启动 45 秒后执行首轮温和巡检，避开进程刚启动流量高峰
	initTimer := time.NewTimer(45 * time.Second)
	select {
	case <-ctx.Done():
		initTimer.Stop()
		return
	case <-initTimer.C:
	}
	if s := r.Snapshot(); s != nil {
		globalTargetCircuitBreaker.ProbeLinksOnce(ctx, s.Links, client)
	}
	ticker := time.NewTicker(30 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if s := r.Snapshot(); s != nil {
				globalTargetCircuitBreaker.ProbeLinksOnce(ctx, s.Links, client)
			}
		}
	}
}

// ==================== 方向 3 + 战略语种主次配比（印尼第一 > 越南第二 > 巴西第三） ====================

// strategicMarketPriorityFactor 定义跨区国际站（.com/.net/.org/裸IP 等全池通挂来源）的业务市场主次权重倾斜：
// 确保无论总盘还是头部单站曝光均严格遵循「印尼主力第一 > 越南第二 > 巴西第三」，防止小盘子高权重巴西站喧宾夺主。
// （注：.ac.id / .vn / .com.br 等专属国别合作站内部只筛选同语种外链，同语种内部乘数相同，完全不影响本土站内部排序。）
func strategicMarketPriorityFactor(lang string) float64 {
	switch normalizeQueryLanguage(lang) {
	case "id":
		return 1.55 // 印尼主力大盘优先倾斜
	case "vn":
		return 1.00 // 越南标准第二梯队
	case "pt":
		return 0.42 // 巴西控制配额在第三梯队
	default:
		return 1.00
	}
}

// computeExposureHungerMultipliers 读取当日已入库的各目标站谷歌蜘蛛曝光账本，
// 叠加「印尼 1.55x > 越南 1.00x > 巴西 0.42x」战略市场主次系数，并按各市场各自配额基准计算饥饿补量与死链熔断系数。
func computeExposureHungerMultipliers(ctx context.Context, db *gorm.DB, loc *time.Location, links []SiteLink, cb *targetLinkCircuitBreaker, now time.Time) map[string]float64 {
	if loc == nil {
		loc = time.FixedZone("UTC+7", 7*3600)
	}
	if now.IsZero() {
		now = time.Now()
	}
	today := now.In(loc).Format("2006-01-02")

	activeTargets := make([]string, 0, len(links))
	langByTarget := make(map[string]string, len(links))
	seen := make(map[string]bool, len(links))
	for _, lk := range links {
		if !lk.Enabled || lk.Kind != "external" {
			continue
		}
		d := normalizeExposureTargetDomain(lk.Domain, lk.TargetURL)
		if d == "" {
			continue
		}
		if langByTarget[d] == "" && strings.TrimSpace(lk.Language) != "" {
			langByTarget[d] = normalizeQueryLanguage(lk.Language)
		}
		if seen[d] {
			continue
		}
		seen[d] = true
		activeTargets = append(activeTargets, d)
	}
	if len(activeTargets) == 0 {
		return nil
	}

	expByDomain := make(map[string]uint64, len(activeTargets))
	var totalGoogleExp uint64
	if db != nil && db.Migrator().HasTable(&SpiderLinkExposureDaily{}) {
		var rows []SpiderLinkExposureDaily
		if err := db.WithContext(ctx).Where("stat_date = ?", today).Find(&rows).Error; err == nil {
			for _, row := range rows {
				d := strings.ToLower(strings.TrimSpace(row.TargetDomain))
				if seen[d] {
					expByDomain[d] = row.GoogleExposures
					totalGoogleExp += row.GoogleExposures
				}
			}
		}
	}

	multipliers := make(map[string]float64, len(activeTargets))
	avgExp := float64(totalGoogleExp) / float64(len(activeTargets))
	enableHungerBoost := totalGoogleExp >= 50 && avgExp >= 1.0

	for _, d := range activeTargets {
		mktFactor := strategicMarketPriorityFactor(langByTarget[d])
		mult := mktFactor
		if enableHungerBoost {
			// 每个语种按其战略配额基准（avgExp * mktFactor）衡量是否没吃饱，杜绝巴西站借饥饿补量反超印尼
			targetBaseline := avgExp * mktFactor
			got := float64(expByDomain[d])
			hunger := 1.0
			switch {
			case got == 0:
				if langByTarget[d] == "pt" {
					hunger = 1.25
				} else {
					hunger = 2.00
				}
			case got < targetBaseline*0.35:
				hunger = 1.60
			case got < targetBaseline*0.70:
				hunger = 1.25
			}
			mult *= hunger
		}
		if cb != nil && cb.IsTripped(d, "") {
			mult = 0.01 // 死链熔断期间临时压低选链概率，把蜘蛛权重全留给活站
		}
		if mult != 1.0 {
			multipliers[d] = mult
		}
	}
	return multipliers
}

// ==================== 方向 10：合作商接入健康体检榜 ====================

type PartnerHealthDiagnosticRow struct {
	PartnerDomain   string `json:"partner_domain"`
	ResolvedDomain  string `json:"resolved_domain,omitempty"`
	BotHits         uint64 `json:"bot_hits"`
	HumanHits       uint64 `json:"human_hits"`
	UniversePages   int    `json:"universe_pages"`
	GeoLanguage     string `json:"geo_language"`
	SkeletonVariant int    `json:"skeleton_variant"`
	CSSFamily       int    `json:"css_family"`
	Status          string `json:"status"`
	Diagnosis       string `json:"diagnosis"`
	LastSeenUTC     string `json:"last_seen_utc"`
}

func buildPartnerHealthDiagnostics(metrics *spiderMetrics, tracker *partnerDomainTracker) map[string]any {
	bareMap := snapshotBareIPMappings()
	rows := make([]PartnerHealthDiagnosticRow, 0, 128)

	var healthyHighAuth, healthyNormal, bareIPCount, lowSpiderCount int
	if metrics != nil {
		metrics.partnerCounts.Range(func(k, v any) bool {
			dom, _ := k.(string)
			cnt, _ := v.(*partnerSpiderCounter)
			if dom == "" || cnt == nil || dom == "fengyun.cfd" {
				return true
			}
			botH := cnt.botHits.Load()
			humH := cnt.humanHits.Load()
			lastUnix := cnt.lastSeen.Load()
			lastStr := ""
			if lastUnix > 0 {
				lastStr = time.Unix(lastUnix, 0).UTC().Format("2006-01-02 15:04:05")
			}

			isIP := isLiteralIPHost(dom)
			resolved := ""
			if isIP {
				resolved = bareMap[normalizeBareIPKey(dom)]
			}
			evalHost := dom
			if resolved != "" {
				evalHost = resolved
			}
			spec := partnerPageUniverseSpec(evalHost, botH)
			geo := inferGeoLangFromPartnerTLD(evalHost)
			if geo == "" {
				geo = "id (global-pool)"
			}
			prof := getPartnerObfuscationProfile(evalHost)
			skel := partnerLayoutVariant(evalHost, "fengyun.cfd")

			status := "healthy_active"
			diag := "接入正常（10万页三层金字塔 + 独立类名反关联已生效）"
			switch {
			case isIP && resolved != "":
				status = "bare_ip_recovered"
				diag = "合作商传参为裸 IP，系统已通过流量来路自动认领还原为 " + resolved
				bareIPCount++
			case isIP:
				status = "bare_ip_warning"
				diag = "合作商 ?domain= 传了服务器裸 IP（已自动隐藏自残 Canonical 并启用跨区全池兜底），建议通知对方改为传真实域名"
				bareIPCount++
			case botH == 0 && humH >= 15:
				status = "low_spider_alert"
				diag = "仅有访问透传但谷歌蜘蛛为 0，建议检查合作站 robots.txt 或防火墙是否误拦了 Googlebot"
				lowSpiderCount++
			case spec.HighAuthority || spec.TotalPages >= 500000:
				status = "healthy_high_authority"
				diag = "高权/高活跃王牌合作站（已自动扩容至 50 万页金字塔并参与带动休眠站）"
				healthyHighAuth++
			default:
				healthyNormal++
			}

			rows = append(rows, PartnerHealthDiagnosticRow{
				PartnerDomain:   dom,
				ResolvedDomain:  resolved,
				BotHits:         botH,
				HumanHits:       humH,
				UniversePages:   spec.TotalPages,
				GeoLanguage:     geo,
				SkeletonVariant: skel,
				CSSFamily:       prof.family,
				Status:          status,
				Diagnosis:       diag,
				LastSeenUTC:     lastStr,
			})
			return true
		})
	}

	sort.Slice(rows, func(i, j int) bool {
		// 异常提醒排前面方便运营优先止损，其次按蜘蛛抓取量降序
		rank := func(s string) int {
			switch s {
			case "bare_ip_warning":
				return 0
			case "low_spider_alert":
				return 1
			case "bare_ip_recovered":
				return 2
			case "healthy_high_authority":
				return 3
			default:
				return 4
			}
		}
		ri, rj := rank(rows[i].Status), rank(rows[j].Status)
		if ri != rj {
			return ri < rj
		}
		if rows[i].BotHits != rows[j].BotHits {
			return rows[i].BotHits > rows[j].BotHits
		}
		return rows[i].PartnerDomain < rows[j].PartnerDomain
	})

	if len(rows) > 300 {
		rows = rows[:300]
	}
	trippedLinks, probedTotal := globalTargetCircuitBreaker.TrippedSummary()

	return map[string]any{
		"total_observed_partners": len(rows),
		"healthy_high_authority":  healthyHighAuth,
		"healthy_active":          healthyNormal,
		"bare_ip_partners":        bareIPCount,
		"low_spider_alerts":       lowSpiderCount,
		"remembered_bare_ips":     bareMap,
		"circuit_breaker": map[string]any{
			"probed_targets":  probedTotal,
			"tripped_count":   len(trippedLinks),
			"tripped_targets": trippedLinks,
		},
		"partners": rows,
	}
}
