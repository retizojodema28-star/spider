package site

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

var (
	remarkSystemPattern = regexp.MustCompile(`(?i)(系统\s*[0-9]+|sys[0-9]+)`)
	remarkStagePattern  = regexp.MustCompile(`(?i)(?:^|[|;,\s])stage=([a-z0-9_-]+)`)
)

type parsedSiteRemarkMeta struct {
	SystemGroup string
	StageRaw    string
	StageLabel  string
	ABMode      string
	ABLabel     string
}

func parseSiteRemarkMeta(remark string) parsedSiteRemarkMeta {
	meta := parsedSiteRemarkMeta{
		SystemGroup: "常规/手工投放",
		StageRaw:    "evergreen",
		StageLabel:  "常规稳态站",
		ABMode:      "standard",
		ABLabel:     "默认全量组",
	}
	trimmed := strings.TrimSpace(remark)
	if trimmed == "" {
		return meta
	}
	if m := remarkSystemPattern.FindStringSubmatch(trimmed); m != nil {
		sys := strings.ReplaceAll(strings.ToUpper(m[1]), " ", "")
		sys = strings.ReplaceAll(sys, "SYS", "系统")
		meta.SystemGroup = sys
	} else if firstToken, _, ok := strings.Cut(trimmed, ";"); ok && len(firstToken) <= 24 && !strings.Contains(firstToken, "=") {
		if ft := strings.TrimSpace(firstToken); ft != "" {
			meta.SystemGroup = ft
		}
	}
	if m := remarkStagePattern.FindStringSubmatch(trimmed); m != nil {
		meta.StageRaw = strings.ToLower(m[1])
		switch meta.StageRaw {
		case "brand_new_crown":
			meta.StageLabel = "皇冠新站 (上线首推)"
		case "first_week_trial":
			meta.StageLabel = "首周试飞期 (1~5天)"
		case "traction_sprint":
			meta.StageLabel = "流量冲刺提权期"
		case "ramp_up_21d":
			meta.StageLabel = "21天爬坡稳固期"
		case "cliff_rescue":
			meta.StageLabel = "掉词回落抢救期"
		default:
			meta.StageLabel = meta.StageRaw
		}
	}
	if ab := parsePartnerABMode(trimmed); ab != "" {
		meta.ABMode = ab
		switch ab {
		case "direct":
			meta.ABLabel = "A组 · 全量直推 (direct)"
		case "gradual":
			meta.ABLabel = "B组 · 渐进放量 (gradual)"
		}
	}
	return meta
}

func languageDisplayLabel(lang string) string {
	switch strings.ToLower(strings.TrimSpace(lang)) {
	case "id":
		return "印尼站 (id)"
	case "vn", "vi":
		return "越南站 (vn)"
	case "pt":
		return "巴西葡语站 (pt)"
	case "th":
		return "泰国站 (th)"
	case "en":
		return "英语/国际站 (en)"
	default:
		if lang == "" {
			return "通用未标语种"
		}
		return lang
	}
}

type SiteExposureRow struct {
	TargetDomain           string   `json:"target_domain"`
	TargetURL              string   `json:"target_url"`
	AnchorText             string   `json:"anchor_text"`
	Language               string   `json:"lang"`
	LanguageLabel          string   `json:"lang_label"`
	RecommendTier          int      `json:"recommend_tier"`
	Weight                 int      `json:"weight"`
	Enabled                bool     `json:"enabled"`
	InCurrentPool          bool     `json:"in_current_pool"`
	SystemGroup            string   `json:"system_group"`
	StageKey               string   `json:"stage_key"`
	StageLabel             string   `json:"stage_label"`
	ABMode                 string   `json:"ab_mode"`
	ABLabel                string   `json:"ab_label"`
	Remark                 string   `json:"remark"`
	TodayGoogleExposures   uint64   `json:"today_google_exposures"`
	PeriodGoogleExposures  uint64   `json:"period_google_exposures"`
	GoogleMobileExposures  uint64   `json:"google_mobile_exposures"`
	GoogleDesktopExposures uint64   `json:"google_desktop_exposures"`
	OtherBotExposures      uint64   `json:"other_bot_exposures"`
	PartnerCount           int      `json:"partner_count"`
	SamplePartners         []string `json:"sample_partners"`
	LastBotAt              string   `json:"last_bot_at"`
	LastBotUnix            int64    `json:"-"`
}

type ExposureComparisonBucket struct {
	GroupName            string  `json:"group_name"`
	SiteCount            int     `json:"site_count"`
	ExposedSiteCount     int     `json:"exposed_site_count"`
	CoveragePct          float64 `json:"coverage_pct"`
	GoogleExposures      uint64  `json:"google_exposures"`
	TodayGoogleExposures uint64  `json:"today_google_exposures"`
	ExposureSharePct     float64 `json:"exposure_share_pct"`
	AvgExposuresPerSite  float64 `json:"avg_exposures_per_site"`
	AvgPartnerSpread     float64 `json:"avg_partner_spread"`
	AvgWeight            float64 `json:"avg_weight"`
	ExposuresPer100W     float64 `json:"exposures_per_100_weight"`
}

func resolveExposureDateWindow(c *gin.Context, loc *time.Location) (startDate, endDate, rangeKey, rangeLabel string) {
	if loc == nil {
		loc = time.FixedZone("UTC+7", 7*3600)
	}
	nowLocal := time.Now().In(loc)
	today := nowLocal.Format("2006-01-02")
	rangeKey = strings.ToLower(strings.TrimSpace(c.DefaultQuery("range", "7d")))

	customStart := NormalizeHubDate(c.Query("start_date"))
	customEnd := NormalizeHubDate(c.Query("end_date"))
	if customStart != "" && customEnd != "" {
		if customStart > customEnd {
			customStart, customEnd = customEnd, customStart
		}
		return customStart, customEnd, "custom", customStart + " 至 " + customEnd
	}

	switch rangeKey {
	case "today", "1d":
		return today, today, "today", "今日实时 (" + today + ")"
	case "yesterday":
		y := nowLocal.AddDate(0, 0, -1).Format("2006-01-02")
		return y, y, "yesterday", "昨日全天 (" + y + ")"
	case "30d":
		s := nowLocal.AddDate(0, 0, -29).Format("2006-01-02")
		return s, today, "30d", "近 30 天 (" + s + " ~ " + today + ")"
	case "all":
		return "2020-01-01", today, "all", "全部历史累计 (截至 " + today + ")"
	default:
		s := nowLocal.AddDate(0, 0, -6).Format("2006-01-02")
		return s, today, "7d", "近 7 天 (" + s + " ~ " + today + ")"
	}
}

func buildExposureStatsHandler(runtime *Runtime, metrics *spiderMetrics, tracker *partnerDomainTracker, exportCSV bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		if runtime == nil || runtime.db == nil {
			adminError(c, http.StatusServiceUnavailable, "runtime storage unavailable")
			return
		}
		loc := runtime.ReloadLocation()
		// 管理员点开页面时，立即把内存中未满 30 秒的最新实时蜘蛛曝光增量落库（带 1 秒防抖），做到真正的秒级实时可见！
		if exp := runtime.ExposureTracker(); exp != nil {
			exp.FlushIfStale(c.Request.Context(), time.Second)
		}

		startDate, endDate, rangeKey, rangeLabel := resolveExposureDateWindow(c, loc)
		todayDate := time.Now().In(loc).Format("2006-01-02")

		// 1. 读取选定日期窗口内的全局每日趋势
		var dailyOverviews []SpiderDailyOverview
		_ = runtime.db.WithContext(c.Request.Context()).
			Where("stat_date >= ? AND stat_date <= ?", startDate, endDate).
			Order("stat_date asc").
			Find(&dailyOverviews).Error

		var totalGMobile, totalGDesktop, totalBing, totalOtherBot, totalHuman uint64
		var totalHubHits, totalDetailHits, totalFeedHits, totalGExposures, totalOtherExposures uint64
		maxActivePartners := 0
		for _, ov := range dailyOverviews {
			totalGMobile += ov.GooglebotMobileHits
			totalGDesktop += ov.GooglebotDesktopHits
			totalBing += ov.BingbotHits
			totalOtherBot += ov.OtherBotHits
			totalHuman += ov.FilteredHumanHits
			totalHubHits += ov.HubRouteBotHits
			totalDetailHits += ov.DetailRouteBotHits
			totalFeedHits += ov.FeedRouteBotHits
			totalGExposures += ov.GoogleLinkExposures
			totalOtherExposures += ov.OtherLinkExposures
			if ov.ActivePartnerCount > maxActivePartners {
				maxActivePartners = ov.ActivePartnerCount
			}
		}

		// 同时读取最近 14 天每日趋势（含每天被曝光的独立站点数）供趋势柱状图展示
		trendStart := time.Now().In(loc).AddDate(0, 0, -13).Format("2006-01-02")
		var trendOverviews []SpiderDailyOverview
		_ = runtime.db.WithContext(c.Request.Context()).
			Where("stat_date >= ? AND stat_date <= ?", trendStart, todayDate).
			Order("stat_date asc").
			Find(&trendOverviews).Error

		type daySiteCount struct {
			StatDate     string
			ExposedSites int
		}
		var dayCounts []daySiteCount
		_ = runtime.db.WithContext(c.Request.Context()).
			Model(&SpiderLinkExposureDaily{}).
			Select("stat_date, COUNT(DISTINCT target_domain) as exposed_sites").
			Where("stat_date >= ? AND stat_date <= ? AND google_exposures > 0", trendStart, todayDate).
			Group("stat_date").
			Scan(&dayCounts).Error
		exposedByDay := make(map[string]int, len(dayCounts))
		for _, dc := range dayCounts {
			exposedByDay[dc.StatDate] = dc.ExposedSites
		}

		dailyTrend := make([]gin.H, 0, len(trendOverviews))
		for _, ov := range trendOverviews {
			gTotal := ov.GooglebotMobileHits + ov.GooglebotDesktopHits
			dailyTrend = append(dailyTrend, gin.H{
				"stat_date":              ov.StatDate,
				"googlebot_hits":         gTotal,
				"googlebot_mobile_hits":  ov.GooglebotMobileHits,
				"googlebot_desktop_hits": ov.GooglebotDesktopHits,
				"bingbot_hits":           ov.BingbotHits,
				"google_link_exposures":  ov.GoogleLinkExposures,
				"exposed_sites":          exposedByDay[ov.StatDate],
				"active_partners":        ov.ActivePartnerCount,
			})
		}

		// 2. 读取选定周期（以及今日）所有目标站点的按日曝光明细并在内存中聚合
		queryStart := startDate
		if todayDate < queryStart {
			queryStart = todayDate
		}
		queryEnd := endDate
		if todayDate > queryEnd {
			queryEnd = todayDate
		}
		var expRows []SpiderLinkExposureDaily
		_ = runtime.db.WithContext(c.Request.Context()).
			Where("stat_date >= ? AND stat_date <= ?", queryStart, queryEnd).
			Find(&expRows).Error

		type aggTargetStat struct {
			todayGoogle    uint64
			periodGoogle   uint64
			periodMobile   uint64
			periodDesktop  uint64
			periodOther    uint64
			maxDayPartners int
			partnerUnion   map[string]bool
			partnerOrdered []string
			lastBotAt      time.Time
		}
		aggMap := make(map[string]*aggTargetStat, 512)
		for _, er := range expRows {
			st := aggMap[er.TargetDomain]
			if st == nil {
				st = &aggTargetStat{partnerUnion: make(map[string]bool, 12)}
				aggMap[er.TargetDomain] = st
			}
			if er.StatDate == todayDate {
				st.todayGoogle += er.GoogleExposures
			}
			if er.StatDate >= startDate && er.StatDate <= endDate {
				st.periodGoogle += er.GoogleExposures
				st.periodMobile += er.GoogleMobileExposures
				st.periodDesktop += er.GoogleDesktopExposures
				st.periodOther += er.OtherBotExposures
				if er.PartnerCount > st.maxDayPartners {
					st.maxDayPartners = er.PartnerCount
				}
				if er.SamplePartners != "" {
					for _, sp := range strings.Split(er.SamplePartners, ",") {
						sp = strings.TrimSpace(sp)
						if sp != "" && !st.partnerUnion[sp] {
							st.partnerUnion[sp] = true
							if len(st.partnerOrdered) < 15 {
								st.partnerOrdered = append(st.partnerOrdered, sp)
							}
						}
					}
				}
				if er.LastBotAt.After(st.lastBotAt) {
					st.lastBotAt = er.LastBotAt
				}
			}
		}

		// 3. 读取当前在库所有外链站点（使用最新 AdminSnapshot，确保刚上架的新站也立即可见并参与配比）
		snap := runtime.AdminSnapshot(c.Request.Context())
		siteKey := strings.TrimSpace(c.DefaultQuery("site_key", "default"))
		type poolSiteMeta struct {
			domain        string
			targetURL     string
			anchorText    string
			lang          string
			recommendTier int
			weight        int
			enabled       bool
			remark        string
		}
		poolByDomain := make(map[string]poolSiteMeta, 1500)
		if snap != nil {
			for _, lk := range snap.Links {
				if lk.SiteKey != siteKey || (lk.Kind != "external" && lk.Kind != "main-external" && lk.Kind != "main_page_external") {
					continue
				}
				if isExcludedFreePlatformLink(lk.Domain, lk.TargetURL) {
					continue
				}
				normDom := normalizeExposureTargetDomain(lk.Domain, lk.TargetURL)
				if normDom == "" {
					continue
				}
				prev, exists := poolByDomain[normDom]
				// 同一域名若有多条链接，保留启用状态优先、权重更高的主记录展示元数据
				if !exists || (!prev.enabled && lk.Enabled) || (lk.Enabled == prev.enabled && lk.Weight > prev.weight) {
					poolByDomain[normDom] = poolSiteMeta{
						domain:        normDom,
						targetURL:     lk.TargetURL,
						anchorText:    lk.AnchorText,
						lang:          lk.Language,
						recommendTier: lk.RecommendTier,
						weight:        lk.Weight,
						enabled:       lk.Enabled,
						remark:        lk.Remark,
					}
				}
			}
		}

		// 合并在库站点与历史曾获曝光站点
		allDomains := make(map[string]bool, len(poolByDomain)+len(aggMap))
		for d := range poolByDomain {
			allDomains[d] = true
		}
		for d, st := range aggMap {
			if st.periodGoogle > 0 || st.todayGoogle > 0 || st.periodOther > 0 {
				allDomains[d] = true
			}
		}

		allRows := make([]SiteExposureRow, 0, len(allDomains))
		systemOptionsMap := map[string]bool{}
		stageOptionsMap := map[string]string{}

		var activePoolTotal, activePoolExposed int
		var activePoolExposuresSum uint64

		for dom := range allDomains {
			pm, inPool := poolByDomain[dom]
			st := aggMap[dom]
			meta := parseSiteRemarkMeta(pm.remark)
			if !inPool {
				meta.SystemGroup = "历史已下架站点"
				meta.StageRaw = "archived"
				meta.StageLabel = "已移出当前池"
				pm.targetURL = "https://" + dom
			}

			var todayG, periodG, periodMob, periodDesk, periodOther uint64
			partnerCnt := 0
			var samples []string
			lastAtStr := ""
			var lastUnix int64
			if st != nil {
				todayG = st.todayGoogle
				periodG = st.periodGoogle
				periodMob = st.periodMobile
				periodDesk = st.periodDesktop
				periodOther = st.periodOther
				partnerCnt = max(st.maxDayPartners, len(st.partnerUnion))
				samples = st.partnerOrdered
				if !st.lastBotAt.IsZero() {
					lastAtStr = st.lastBotAt.In(loc).Format("2006-01-02 15:04:05")
					lastUnix = st.lastBotAt.Unix()
				}
			}
			if samples == nil {
				samples = []string{}
			}

			if inPool && pm.enabled {
				activePoolTotal++
				activePoolExposuresSum += periodG
				if periodG > 0 {
					activePoolExposed++
				}
				systemOptionsMap[meta.SystemGroup] = true
				stageOptionsMap[meta.StageRaw] = meta.StageLabel
			}

			allRows = append(allRows, SiteExposureRow{
				TargetDomain:           dom,
				TargetURL:              pm.targetURL,
				AnchorText:             pm.anchorText,
				Language:               pm.lang,
				LanguageLabel:          languageDisplayLabel(pm.lang),
				RecommendTier:          pm.recommendTier,
				Weight:                 pm.weight,
				Enabled:                pm.enabled,
				InCurrentPool:          inPool,
				SystemGroup:            meta.SystemGroup,
				StageKey:               meta.StageRaw,
				StageLabel:             meta.StageLabel,
				ABMode:                 meta.ABMode,
				ABLabel:                meta.ABLabel,
				Remark:                 pm.remark,
				TodayGoogleExposures:   todayG,
				PeriodGoogleExposures:  periodG,
				GoogleMobileExposures:  periodMob,
				GoogleDesktopExposures: periodDesk,
				OtherBotExposures:      periodOther,
				PartnerCount:           partnerCnt,
				SamplePartners:         samples,
				LastBotAt:              lastAtStr,
				LastBotUnix:            lastUnix,
			})
		}

		// 4. 构建与建站系统做配比的四维效能汇总（基于所有当前在库启用站点 + 周期曝光）
		comparisons := gin.H{
			"by_system":   buildComparisonBuckets(allRows, func(r SiteExposureRow) string { return r.SystemGroup }),
			"by_stage":    buildComparisonBuckets(allRows, func(r SiteExposureRow) string { return r.StageLabel }),
			"by_language": buildComparisonBuckets(allRows, func(r SiteExposureRow) string { return r.LanguageLabel }),
			"by_ab_mode":  buildComparisonBuckets(allRows, func(r SiteExposureRow) string { return r.ABLabel }),
		}

		// 5. 应用前端筛选与排序条件
		filterLang := strings.ToLower(strings.TrimSpace(c.Query("lang")))
		filterSystem := strings.TrimSpace(c.Query("system"))
		filterStage := strings.TrimSpace(c.Query("stage"))
		filterExposure := strings.ToLower(strings.TrimSpace(c.DefaultQuery("exposure_filter", "all")))
		filterQ := strings.ToLower(strings.TrimSpace(c.Query("q")))
		includeArchived := c.Query("include_archived") == "1"

		filteredRows := make([]SiteExposureRow, 0, len(allRows))
		for _, r := range allRows {
			if !includeArchived && !r.InCurrentPool {
				continue
			}
			if filterLang != "" && strings.ToLower(r.Language) != filterLang {
				continue
			}
			if filterSystem != "" && r.SystemGroup != filterSystem {
				continue
			}
			if filterStage != "" && r.StageKey != filterStage && r.StageLabel != filterStage {
				continue
			}
			switch filterExposure {
			case "exposed":
				if r.PeriodGoogleExposures == 0 {
					continue
				}
			case "zero":
				if r.PeriodGoogleExposures > 0 {
					continue
				}
			}
			if filterQ != "" {
				haystack := strings.ToLower(r.TargetDomain + " " + r.AnchorText + " " + r.TargetURL + " " + r.Remark + " " + strings.Join(r.SamplePartners, " "))
				if !strings.Contains(haystack, filterQ) {
					continue
				}
			}
			filteredRows = append(filteredRows, r)
		}

		sortBy := strings.ToLower(strings.TrimSpace(c.DefaultQuery("sort", "google_exposures")))
		sort.Slice(filteredRows, func(i, j int) bool {
			a, b := filteredRows[i], filteredRows[j]
			switch sortBy {
			case "today":
				if a.TodayGoogleExposures != b.TodayGoogleExposures {
					return a.TodayGoogleExposures > b.TodayGoogleExposures
				}
			case "partners":
				if a.PartnerCount != b.PartnerCount {
					return a.PartnerCount > b.PartnerCount
				}
			case "weight":
				if a.Weight != b.Weight {
					return a.Weight > b.Weight
				}
			case "recent":
				if a.LastBotUnix != b.LastBotUnix {
					return a.LastBotUnix > b.LastBotUnix
				}
			}
			if a.PeriodGoogleExposures != b.PeriodGoogleExposures {
				return a.PeriodGoogleExposures > b.PeriodGoogleExposures
			}
			if a.TodayGoogleExposures != b.TodayGoogleExposures {
				return a.TodayGoogleExposures > b.TodayGoogleExposures
			}
			if a.Weight != b.Weight {
				return a.Weight > b.Weight
			}
			return a.TargetDomain < b.TargetDomain
		})

		// 6. 若请求 CSV 导出，直接输出带 UTF-8 BOM 的 Excel 兼容配比报表
		if exportCSV {
			writeExposureCSV(c, filteredRows, rangeKey, todayDate)
			return
		}

		totalGooglebotHits := totalGMobile + totalGDesktop
		// 若数据库尚无持久化总览行但内存统计仪已有实时计数，做平滑保底对齐
		if totalGExposures < activePoolExposuresSum {
			totalGExposures = activePoolExposuresSum
		}
		coveragePct := 0.0
		avgExpPerSite := 0.0
		if activePoolTotal > 0 {
			coveragePct = roundTwoDecimals(float64(activePoolExposed) * 100.0 / float64(activePoolTotal))
			avgExpPerSite = roundTwoDecimals(float64(activePoolExposuresSum) / float64(activePoolTotal))
		}
		avgExpPerBot := 0.0
		if totalGooglebotHits > 0 {
			avgExpPerBot = roundTwoDecimals(float64(totalGExposures) / float64(totalGooglebotHits))
		}

		// 提取当前进程内实时合作源站奶牛榜
		var topPartners any = []any{}
		if metrics != nil {
			summary := metrics.Summary(nil, tracker)
			if pp, ok := summary["partner_pool"].(gin.H); ok {
				topPartners = pp["top_partners"]
				if activeExt, ok2 := pp["active_external_24h"].(int); ok2 && activeExt > maxActivePartners {
					maxActivePartners = activeExt
				}
			}
		}

		sysOpts := make([]string, 0, len(systemOptionsMap))
		for k := range systemOptionsMap {
			sysOpts = append(sysOpts, k)
		}
		sort.Strings(sysOpts)

		stageOpts := make([]gin.H, 0, len(stageOptionsMap))
		for k, lbl := range stageOptionsMap {
			stageOpts = append(stageOpts, gin.H{"key": k, "label": lbl})
		}
		sort.Slice(stageOpts, func(i, j int) bool {
			return stageOpts[i]["label"].(string) < stageOpts[j]["label"].(string)
		})

		limit := 500
		if rawLim := c.Query("limit"); rawLim != "" {
			if n, err := strconv.Atoi(rawLim); err == nil && n >= 1 && n <= 5000 {
				limit = n
			}
		}
		displaySites := filteredRows
		if len(displaySites) > limit {
			displaySites = displaySites[:limit]
		}

		adminOK(c, gin.H{
			"generated_at": time.Now().In(loc).Format("2006-01-02 15:04:05"),
			"timezone":     loc.String(),
			"window": gin.H{
				"range":       rangeKey,
				"range_label": rangeLabel,
				"start_date":  startDate,
				"end_date":    endDate,
				"today":       todayDate,
			},
			"overview": gin.H{
				"googlebot_total_hits":        totalGooglebotHits,
				"googlebot_mobile_hits":       totalGMobile,
				"googlebot_desktop_hits":      totalGDesktop,
				"bingbot_hits":                totalBing,
				"other_bot_hits":              totalOtherBot,
				"filtered_human_hits":         totalHuman,
				"hub_route_bot_hits":          totalHubHits,
				"detail_route_bot_hits":       totalDetailHits,
				"feed_route_bot_hits":         totalFeedHits,
				"google_link_exposures":       totalGExposures,
				"other_link_exposures":        totalOtherExposures,
				"avg_exposures_per_googlebot": avgExpPerBot,
				"total_pool_sites":            activePoolTotal,
				"exposed_sites":               activePoolExposed,
				"zero_exposure_sites":         max(0, activePoolTotal-activePoolExposed),
				"coverage_pct":                coveragePct,
				"avg_exposures_per_site":      avgExpPerSite,
				"active_partner_count":        maxActivePartners,
			},
			"daily_trend":      dailyTrend,
			"comparisons":      comparisons,
			"filtered_total":   len(filteredRows),
			"displayed_count":  len(displaySites),
			"sites":            displaySites,
			"top_partners":     topPartners,
			"filter_options": gin.H{
				"systems": sysOpts,
				"stages":  stageOpts,
			},
		})
	}
}

func buildComparisonBuckets(rows []SiteExposureRow, keyFn func(SiteExposureRow) string) []ExposureComparisonBucket {
	type acc struct {
		sites        int
		exposed      int
		googleExp    uint64
		todayExp     uint64
		partnerSum   int
		weightSum    int
	}
	groups := make(map[string]*acc)
	var grandTotalExp uint64
	for _, r := range rows {
		if !r.InCurrentPool || !r.Enabled {
			continue
		}
		g := keyFn(r)
		if g == "" {
			g = "未分类"
		}
		a := groups[g]
		if a == nil {
			a = &acc{}
			groups[g] = a
		}
		a.sites++
		if r.PeriodGoogleExposures > 0 {
			a.exposed++
		}
		a.googleExp += r.PeriodGoogleExposures
		a.todayExp += r.TodayGoogleExposures
		a.partnerSum += r.PartnerCount
		a.weightSum += max(1, r.Weight)
		grandTotalExp += r.PeriodGoogleExposures
	}

	out := make([]ExposureComparisonBucket, 0, len(groups))
	for name, a := range groups {
		cov := 0.0
		avgExp := 0.0
		avgPartners := 0.0
		avgW := 0.0
		if a.sites > 0 {
			cov = roundTwoDecimals(float64(a.exposed) * 100.0 / float64(a.sites))
			avgExp = roundTwoDecimals(float64(a.googleExp) / float64(a.sites))
			avgPartners = roundTwoDecimals(float64(a.partnerSum) / float64(a.sites))
			avgW = roundTwoDecimals(float64(a.weightSum) / float64(a.sites))
		}
		share := 0.0
		if grandTotalExp > 0 {
			share = roundTwoDecimals(float64(a.googleExp) * 100.0 / float64(grandTotalExp))
		}
		expPer100W := 0.0
		if a.weightSum > 0 {
			expPer100W = roundTwoDecimals(float64(a.googleExp) * 100.0 / float64(a.weightSum))
		}
		out = append(out, ExposureComparisonBucket{
			GroupName:            name,
			SiteCount:            a.sites,
			ExposedSiteCount:     a.exposed,
			CoveragePct:          cov,
			GoogleExposures:      a.googleExp,
			TodayGoogleExposures: a.todayExp,
			ExposureSharePct:     share,
			AvgExposuresPerSite:  avgExp,
			AvgPartnerSpread:     avgPartners,
			AvgWeight:            avgW,
			ExposuresPer100W:     expPer100W,
		})
	}

	sort.Slice(out, func(i, j int) bool {
		if out[i].GoogleExposures != out[j].GoogleExposures {
			return out[i].GoogleExposures > out[j].GoogleExposures
		}
		return out[i].SiteCount > out[j].SiteCount
	})
	return out
}

func writeExposureCSV(c *gin.Context, rows []SiteExposureRow, rangeKey, todayDate string) {
	var buf bytes.Buffer
	// 写入 UTF-8 BOM 头，保证 Excel 直接双击打开中文零乱码
	buf.WriteString("\xEF\xBB\xBF")
	w := csv.NewWriter(&buf)
	_ = w.Write([]string{
		"目标站域名 (target_domain)",
		"目标网址 (target_url)",
		"锚文本关键词 (anchor_text)",
		"语种 (lang)",
		"建站系统分组 (system_group)",
		"试飞/运营阶段 (stage)",
		"AB投放策略 (ab_mode)",
		"推荐档位 (tier)",
		"设定权重 (weight)",
		"在库启用状态 (status)",
		"今日谷歌蜘蛛曝光次数 (today_google_exposures)",
		"周期谷歌蜘蛛总曝光次数 (period_google_exposures)",
		"谷歌移动蜘蛛曝光 (googlebot_mobile)",
		"谷歌桌面蜘蛛曝光 (googlebot_desktop)",
		"必应等其他蜘蛛曝光 (other_bots)",
		"投喂独立合作源站数 (partner_domain_count)",
		"代表投喂合作源站 (sample_partners)",
		"最近一次谷歌蜘蛛抓取时间 (last_bot_at)",
		"原始备注 (remark)",
	})
	for _, r := range rows {
		statusText := "启用中"
		if !r.InCurrentPool {
			statusText = "已下架历史站"
		} else if !r.Enabled {
			statusText = "已停用"
		}
		_ = w.Write([]string{
			r.TargetDomain,
			r.TargetURL,
			r.AnchorText,
			r.Language,
			r.SystemGroup,
			r.StageLabel,
			r.ABLabel,
			strconv.Itoa(r.RecommendTier),
			strconv.Itoa(r.Weight),
			statusText,
			strconv.FormatUint(r.TodayGoogleExposures, 10),
			strconv.FormatUint(r.PeriodGoogleExposures, 10),
			strconv.FormatUint(r.GoogleMobileExposures, 10),
			strconv.FormatUint(r.GoogleDesktopExposures, 10),
			strconv.FormatUint(r.OtherBotExposures, 10),
			strconv.Itoa(r.PartnerCount),
			strings.Join(r.SamplePartners, " | "),
			r.LastBotAt,
			r.Remark,
		})
	}
	w.Flush()

	filename := fmt.Sprintf("spider_site_exposures_%s_%s.csv", rangeKey, todayDate)
	c.Header("Content-Type", "text/csv; charset=utf-8")
	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filename))
	c.Data(http.StatusOK, "text/csv; charset=utf-8", buf.Bytes())
}
