package site

import (
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"
)

const spiderHourlyRingSize = 48

type spiderHourlyBucket struct {
	hourEpoch   atomic.Int64
	botHits     atomic.Uint64
	humanHits   atomic.Uint64
	cacheHits   atomic.Uint64
	cacheMisses atomic.Uint64
}

type partnerSpiderCounter struct {
	botHits   atomic.Uint64
	humanHits atomic.Uint64
	lastSeen  atomic.Int64
}

// spiderMetrics 用纯内存原子计数器完全替代日产 1.2TB 磁盘 IO 的全量 200 访问日志，
// 在 30,000+ QPS 下提供零阻塞的实时蜘蛛监控大盘。
type spiderMetrics struct {
	startedAt        time.Time
	totalRequests    atomic.Uint64
	verifiedBotHits  atomic.Uint64
	googleMobileHits atomic.Uint64
	googleDeskHits   atomic.Uint64
	bingBotHits      atomic.Uint64
	otherBotHits     atomic.Uint64
	filteredHumans   atomic.Uint64
	hubPageHits      atomic.Uint64
	detailPageHits   atomic.Uint64

	hourly        [spiderHourlyRingSize]spiderHourlyBucket
	partnerCounts sync.Map // map[string]*partnerSpiderCounter
	partnerTotal  atomic.Int64
}

func newSpiderMetrics() *spiderMetrics {
	return &spiderMetrics{startedAt: time.Now().UTC()}
}

func (m *spiderMetrics) bucketFor(now time.Time) *spiderHourlyBucket {
	hourEpoch := now.UTC().Unix() / 3600
	slot := int(uint64(hourEpoch) % spiderHourlyRingSize)
	b := &m.hourly[slot]
	if old := b.hourEpoch.Load(); old != hourEpoch {
		if b.hourEpoch.CompareAndSwap(old, hourEpoch) {
			b.botHits.Store(0)
			b.humanHits.Store(0)
			b.cacheHits.Store(0)
			b.cacheMisses.Store(0)
		}
	}
	return b
}

func (m *spiderMetrics) partnerCounter(domain string) *partnerSpiderCounter {
	if domain == "" {
		return nil
	}
	if v, ok := m.partnerCounts.Load(domain); ok {
		return v.(*partnerSpiderCounter)
	}
	if m.partnerTotal.Load() >= partnerTrackerMaxEntries {
		return nil
	}
	fresh := &partnerSpiderCounter{}
	actual, loaded := m.partnerCounts.LoadOrStore(domain, fresh)
	if !loaded {
		m.partnerTotal.Add(1)
		return fresh
	}
	return actual.(*partnerSpiderCounter)
}

func (m *spiderMetrics) RecordFilteredHuman(partnerDomain string, now time.Time) {
	if m == nil {
		return
	}
	m.totalRequests.Add(1)
	m.filteredHumans.Add(1)
	m.bucketFor(now).humanHits.Add(1)
	root := partnerRampRootDomain(partnerDomain)
	if root == "" {
		root = strings.ToLower(strings.TrimSpace(partnerDomain))
	}
	if pc := m.partnerCounter(root); pc != nil {
		pc.humanHits.Add(1)
		pc.lastSeen.Store(now.UTC().Unix())
	}
}

func (m *spiderMetrics) RecordVerifiedBot(ua, partnerDomain string, isHub, cacheHit bool, now time.Time) {
	if m == nil {
		return
	}
	m.totalRequests.Add(1)
	m.verifiedBotHits.Add(1)
	lowerUA := strings.ToLower(ua)
	switch {
	case strings.Contains(lowerUA, "google"):
		if strings.Contains(lowerUA, "mobile") || strings.Contains(lowerUA, "android") {
			m.googleMobileHits.Add(1)
		} else {
			m.googleDeskHits.Add(1)
		}
	case strings.Contains(lowerUA, "bing") || strings.Contains(lowerUA, "adidxbot") || strings.Contains(lowerUA, "microsoftpreview"):
		m.bingBotHits.Add(1)
	default:
		m.otherBotHits.Add(1)
	}
	if isHub {
		m.hubPageHits.Add(1)
	} else {
		m.detailPageHits.Add(1)
	}
	b := m.bucketFor(now)
	b.botHits.Add(1)
	if cacheHit {
		b.cacheHits.Add(1)
	} else {
		b.cacheMisses.Add(1)
	}
	root := partnerRampRootDomain(partnerDomain)
	if root == "" {
		root = strings.ToLower(strings.TrimSpace(partnerDomain))
	}
	if pc := m.partnerCounter(root); pc != nil {
		pc.botHits.Add(1)
		pc.lastSeen.Store(now.UTC().Unix())
	}
}

func (m *spiderMetrics) Summary(cache *publicPageCache, tracker *partnerDomainTracker) gin.H {
	if m == nil {
		return gin.H{}
	}
	cacheHits, cacheMisses, cachedPages := cache.Stats()
	hitRatePct := 0.0
	if totalCache := cacheHits + cacheMisses; totalCache > 0 {
		hitRatePct = float64(cacheHits) * 100.0 / float64(totalCache)
	}

	type partnerRow struct {
		Domain    string `json:"domain"`
		BotHits   uint64 `json:"bot_hits"`
		HumanHits uint64 `json:"human_hits"`
		TierCap   int    `json:"page_universe_cap"`
	}
	rows := make([]partnerRow, 0, 64)
	dormantCount := 0
	crawledCount := 0
	m.partnerCounts.Range(func(key, value any) bool {
		dom := key.(string)
		pc := value.(*partnerSpiderCounter)
		bh := pc.botHits.Load()
		hh := pc.humanHits.Load()
		if bh > 0 {
			crawledCount++
		} else if hh > 0 && isTrackablePublicDomain(dom) {
			dormantCount++
		}
		spec := partnerPageUniverseSpec(dom, bh)
		rows = append(rows, partnerRow{
			Domain:    dom,
			BotHits:   bh,
			HumanHits: hh,
			TierCap:   spec.TotalPages,
		})
		return true
	})
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].BotHits != rows[j].BotHits {
			return rows[i].BotHits > rows[j].BotHits
		}
		return rows[i].HumanHits > rows[j].HumanHits
	})
	if len(rows) > 50 {
		rows = rows[:50]
	}

	type hourlyItem struct {
		HourUTC     string `json:"hour_utc"`
		BotHits     uint64 `json:"bot_hits"`
		HumanHits   uint64 `json:"human_hits"`
		CacheHits   uint64 `json:"cache_hits"`
		CacheMisses uint64 `json:"cache_misses"`
	}
	hours := make([]hourlyItem, 0, 24)
	minHour := time.Now().UTC().Unix()/3600 - 48
	for i := range m.hourly {
		he := m.hourly[i].hourEpoch.Load()
		if he <= minHour || he == 0 {
			continue
		}
		t := time.Unix(he*3600, 0).UTC()
		hours = append(hours, hourlyItem{
			HourUTC:     t.Format("2006-01-02 15:00"),
			BotHits:     m.hourly[i].botHits.Load(),
			HumanHits:   m.hourly[i].humanHits.Load(),
			CacheHits:   m.hourly[i].cacheHits.Load(),
			CacheMisses: m.hourly[i].cacheMisses.Load(),
		})
	}
	sort.Slice(hours, func(i, j int) bool { return hours[i].HourUTC > hours[j].HourUTC })

	activeExternal := 0
	if tracker != nil {
		if v := tracker.cachedView.Load(); v != nil {
			activeExternal = v.activePartners
		}
	}

	return gin.H{
		"started_at":             m.startedAt.Format(time.RFC3339),
		"total_requests":         m.totalRequests.Load(),
		"verified_bot_hits":      m.verifiedBotHits.Load(),
		"googlebot_mobile_hits":  m.googleMobileHits.Load(),
		"googlebot_desktop_hits": m.googleDeskHits.Load(),
		"bingbot_hits":           m.bingBotHits.Load(),
		"other_bot_hits":         m.otherBotHits.Load(),
		"filtered_human_hits":    m.filteredHumans.Load(),
		"hub_route_hits":         m.hubPageHits.Load(),
		"detail_route_hits":      m.detailPageHits.Load(),
		"memory_page_cache": gin.H{
			"hits":         cacheHits,
			"misses":       cacheMisses,
			"hit_rate_pct": hitRatePct,
			"cached_pages": cachedPages,
			"capacity":     pageCacheShardCount * pageCacheEntriesPerShard,
		},
		"partner_pool": gin.H{
			"active_external_24h": activeExternal,
			"crawled_partners":    crawledCount,
			"dormant_partners":    dormantCount,
			"top_partners":        rows,
		},
		"disk_health": collectRuntimeDiskHealth(),
		"hourly_utc":  hours,
	}
}
