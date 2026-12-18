package site

import (
	"fmt"
	"html/template"
	"math"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// HubSnapshot is immutable render input loaded by the MySQL snapshot worker.
// SnapshotMaxIDs retains PHP's cumulative date boundaries, including ID holes.
type HubSnapshot struct {
	Config              *HubConfig
	Subdomains          map[string][]string
	SnapshotMaxIDs      map[string]int
	ExternalRecords     map[int]HubExternalRecord
	RecordLanguages     map[int]string
	RecordRemarks       map[int]string
	ActiveDate          string
	MissingDateStrategy string // "nearest", otherwise PHP's "latest"
	ImageBaseURL        string // deprecated: ignored; images use indexed local site assets
	TierCounts          map[string]map[int]int
}

type HubExternalRecord struct {
	ID            int    `json:"id"`
	Domain        string `json:"domain"`
	AnchorText    string `json:"anchor_text"`
	TargetURL     string `json:"target_url"`
	RecommendTier int    `json:"recommend_tier"`
	Weight        int    `json:"weight"`
	Enabled       bool   `json:"enabled"`
}

type HubLink struct {
	Anchor        string `json:"anchor"`
	URL           string `json:"url"`
	Domain        string `json:"domain,omitempty"`
	Context       string `json:"context,omitempty"`
	RecommendTier int    `json:"recommend_tier,omitempty"`
}

func (l HubLink) Href() template.HTMLAttr { return legacyHref(l.URL) }

type HubSubdomain struct {
	Prefix string `json:"prefix"`
	Host   string `json:"host"`
	URL    string `json:"url"`
	Anchor string `json:"anchor"`
}

func (l HubSubdomain) Href() template.HTMLAttr { return legacyHref(l.URL) }

type HubDateLink struct {
	URL    string `json:"url"`
	Anchor string `json:"anchor"`
	Num    int    `json:"num"`
}

func (l HubDateLink) Href() template.HTMLAttr { return legacyHref(l.URL) }

type HubDateGroup struct {
	Date  string        `json:"date"`
	Label string        `json:"label"`
	Links []HubDateLink `json:"links"`
}

func hubHex(hash string, offset, length int) uint64 {
	if offset >= len(hash) {
		return 0
	}
	raw := hash[offset:min(len(hash), offset+length)]
	// PHP hexdec ignores non-hex characters rather than failing the conversion.
	var b strings.Builder
	for _, c := range raw {
		if c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F' {
			b.WriteRune(c)
		}
	}
	n, _ := strconv.ParseUint(b.String(), 16, 64)
	return n
}

func HubSubdomainNavigation(domain string, count int, hash string, prefixes []string) []HubSubdomain {
	out := []HubSubdomain{}
	if len(prefixes) == 0 || domain == "" {
		return out
	}
	offset := int(hubHex(hash, 16, 8) % uint64(len(prefixes)))
	for i := 0; i < min(count, len(prefixes)); i++ {
		prefix := prefixes[(offset+i)%len(prefixes)]
		host := prefix + "." + domain
		anchor := strings.ToUpper(prefix[:min(2, len(prefix))]) + fmt.Sprintf("-%02d", i+1)
		out = append(out, HubSubdomain{prefix, host, "https://" + host + "/", anchor})
	}
	return out
}

func NormalizeHubDate(raw string) string {
	raw = legacyTrim(raw)
	if len(raw) == 8 {
		raw = raw[:4] + "-" + raw[4:6] + "-" + raw[6:]
	}
	if len(raw) != 10 {
		return ""
	}
	t, err := time.Parse("2006-01-02", raw)
	if err != nil || t.Year() < 1 {
		return ""
	}
	return t.Format("2006-01-02")
}

var hubDateRoute = regexp.MustCompile(`(?i)^/link/([0-9]{8}|[0-9]{4}-[0-9]{2}-[0-9]{2})/([0-9]{1,4})/?$`)

// ParseHubDateRoute does not apply route_prefix or the configurable trigger.
func ParseHubDateRoute(path string, maxNumber int) (date string, number int, ok bool) {
	path = legacyUnescape(legacyURLPath(path), false)
	path = regexp.MustCompile(`/+`).ReplaceAllString(path, "/")
	m := hubDateRoute.FindStringSubmatch(path)
	if m == nil {
		return "", 0, false
	}
	n, _ := strconv.Atoi(m[2])
	date = NormalizeHubDate(m[1])
	if date == "" || n >= max(10, min(9999, maxNumber)) {
		return "", 0, false
	}
	return date, n, true
}

func hubPageURL(scheme, domain, path, lang string) string {
	sep := "?"
	if strings.Contains(path, "?") {
		sep = "&"
	}
	return scheme + "://" + domain + path + sep + "lan=" + url.QueryEscape(lang)
}

func hubPageHref(path, lang string) string {
	sep := "?"
	if strings.Contains(path, "?") {
		sep = "&"
	}
	return path + sep + "lan=" + url.QueryEscape(lang)
}

func HubDateNavigation(scheme, domain, lang, effectiveDate string, maxNumber int, hash string) []HubDateGroup {
	out := []HubDateGroup{}
	day, err := time.Parse("2006-01-02", effectiveDate)
	if err != nil {
		return out
	}
	maxNumber = max(10, min(9999, maxNumber))
	for i := 0; i < 7; i++ {
		d := day.AddDate(0, 0, -i)
		date := d.Format("2006-01-02")
		if date < "2026-05-14" {
			break
		}
		label := d.Format("20060102")
		group := HubDateGroup{Date: date, Label: label, Links: []HubDateLink{}}
		seen := map[int]bool{}
		for slot := 0; len(group.Links) < 10 && slot < 200; slot++ {
			seed := legacyLower(domain) + "|" + legacyLower(lang) + "|" + effectiveDate + "|" + date + "|" + hash + "|" + strconv.Itoa(slot)
			n := int(hubHex(sha1Hex(seed), 0, 8) % uint64(maxNumber))
			if seen[n] {
				continue
			}
			seen[n] = true
			group.Links = append(group.Links, HubDateLink{hubPageURL(scheme, domain, "/link/"+label+"/"+strconv.Itoa(n)+"/", lang), label + "-" + strconv.Itoa(n), n})
		}
		out = append(out, group)
	}
	return out
}

func (s HubSnapshot) resolveDate(requested, today string) string {
	date := NormalizeHubDate(requested)
	if date != "" && s.SnapshotMaxIDs[date] > 0 {
		return date
	}
	dates := []string{}
	for d := range s.SnapshotMaxIDs {
		if NormalizeHubDate(d) != "" {
			dates = append(dates, d)
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(dates)))
	if date != "" && s.MissingDateStrategy == "nearest" && len(dates) > 0 {
		for _, d := range dates {
			if d <= date {
				return d
			}
		}
		return dates[0]
	}
	if NormalizeHubDate(s.ActiveDate) != "" && s.SnapshotMaxIDs[s.ActiveDate] > 0 {
		return s.ActiveDate
	}
	if len(dates) > 0 {
		return dates[0]
	}
	return today
}

var hubHTTP = regexp.MustCompile(`(?i)^https?://`)
var hubTestAnchor = regexp.MustCompile(`(?i)^test\s+external\s+link\b`)

func hubURLHost(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return u.Hostname()
}

func hubExternalCount(hash string, minCount, maxCount, poolSize int) int {
	if poolSize <= minCount {
		return poolSize
	}
	upper := min(maxCount, poolSize)
	if upper <= minCount {
		return upper
	}
	return minCount + int(hubHex(hash, 0, 8)%uint64(upper-minCount+1))
}

func normalizedRecommendTier(tier int) int {
	if tier < 0 {
		return 0
	}
	return tier
}

func (s HubSnapshot) recordLanguage(id int) string {
	if s.RecordLanguages == nil {
		return ""
	}
	return s.RecordLanguages[id]
}

// snapshotPreferredLang 判断在未显式传 recommend=N 时，当前快照是否包含与 pageLang 严格同语种的启用记录。
// 若包含则返回归一化后的目标语种（仅允许同语种 + 未标语种通用记录入选）；若不包含则返回空串表示回退全池。
func (s HubSnapshot) snapshotPreferredLang(date, pageLang string, filterTier int, filtered bool) string {
	if filtered || pageLang == "*" {
		return ""
	}
	pLang := normalizeAnchorVariantLang(pageLang)
	if pLang == "" {
		return ""
	}
	maxID := s.SnapshotMaxIDs[date]
	for id, record := range s.ExternalRecords {
		if id <= maxID && record.Enabled && hubHTTP.MatchString(record.TargetURL) && recommendTierMatches(record.RecommendTier, filterTier, filtered) {
			if normalizeAnchorVariantLang(s.recordLanguage(id)) == pLang {
				return pLang
			}
		}
	}
	return ""
}

func (s HubSnapshot) recordMatchesPreferredLang(id int, preferredLang string) bool {
	if preferredLang == "" {
		return true
	}
	lLang := normalizeAnchorVariantLang(s.recordLanguage(id))
	return lLang == preferredLang || lLang == ""
}

func (s HubSnapshot) filteredPoolSizeForLang(date, preferredLang string, filterTier int, filtered bool) int {
	if preferredLang == "" {
		if counts, ok := s.TierCounts[date]; ok {
			if filtered {
				return counts[normalizedRecommendTier(filterTier)]
			}
			total := 0
			for _, count := range counts {
				total += count
			}
			return total
		}
	}
	maxID := s.SnapshotMaxIDs[date]
	poolSize := 0
	for id, record := range s.ExternalRecords {
		if id <= maxID && record.Enabled && hubHTTP.MatchString(record.TargetURL) && recommendTierMatches(record.RecommendTier, filterTier, filtered) && s.recordMatchesPreferredLang(id, preferredLang) {
			poolSize++
		}
	}
	return poolSize
}

func (s HubSnapshot) selectSnapshotForPartner(date, hash, pageLang, preferredLang string, needed, filterTier int, filtered bool, partnerHost, sourceHost string, activePartners int, activePartnerList []string, isDatedEdition ...bool) []HubLink {
	maxID := s.SnapshotMaxIDs[date]
	out := []HubLink{}
	if needed <= 0 || maxID <= 0 {
		return out
	}
	isRealPartner := partnerHost != "" && !isTestOrInternalHost(partnerHost)
	editionMode := len(isDatedEdition) > 0 && isDatedEdition[0]
	// 关键防 Link Churn 锁：若为外部合作站的常青 /link/ 总页（未指定具体日期期号），抽签种子固定为 "evergreen-hub"，绝不随每日 date 跳变引发 100% 大洗牌！
	// 而带明确日期的新归档页（如 /link/2026-12-17/1，editionMode=true）则使用其自身期号日期种子并以 6.5x 权重优先挂载最新上线皇冠新站！
	seedDate := date
	if isRealPartner && !editionMode {
		seedDate = "evergreen-hub"
	}
	multiMode := partnerHost != "" && activePartners >= partnerRampMinMultiDomains
	softRamp := partnerHost != "" && !multiMode
	selected := []HubExternalRecord{}
	deferred := []HubExternalRecord{}
	seen := map[int]bool{}
	remarkOf := func(id int) string {
		if s.RecordRemarks == nil {
			return ""
		}
		return s.RecordRemarks[id]
	}
	try := func(id int) {
		if seen[id] {
			return
		}
		seen[id] = true
		r, ok := s.ExternalRecords[id]
		if !ok || !r.Enabled || !hubHTTP.MatchString(r.TargetURL) || !recommendTierMatches(r.RecommendTier, filterTier, filtered) || !s.recordMatchesPreferredLang(id, preferredLang) {
			return
		}
		r.ID = id
		if r.Domain == "" {
			if u, e := url.Parse(r.TargetURL); e == nil {
				r.Domain = u.Hostname()
			}
		}
		if multiMode && !partnerAllowedInMultiMode(remarkOf(id), r.Domain, r.TargetURL, partnerHost) {
			deferred = append(deferred, r)
			return
		}
		selected = append(selected, r)
	}
	candidateCap := needed
	hasVariedWeight := false
	firstWeight := -1.0
	for id, rec := range s.ExternalRecords {
		if id <= maxID && rec.Enabled && hubHTTP.MatchString(rec.TargetURL) && recommendTierMatches(rec.RecommendTier, filterTier, filtered) && s.recordMatchesPreferredLang(id, preferredLang) {
			ew := effectiveWeightForPageContext(rec.Weight, remarkOf(id), rec.Domain, rec.TargetURL, partnerHost, softRamp, editionMode)
			if firstWeight < 0 {
				firstWeight = ew
			} else if ew != firstWeight {
				hasVariedWeight = true
				break
			}
		}
	}
	if hasVariedWeight || multiMode || isRealPartner {
		candidateCap = min(maxID, max(needed*6, 160))
	}
	start := int(hubHex(sha1Hex(seedDate+"|start|"+hash), 0, 8)%uint64(maxID)) + 1
	step := int(hubHex(sha1Hex(seedDate+"|step|"+hash), 0, 8)%uint64(max(1, maxID-1))) + 1
	if step%2 == 0 {
		step++
	}
	for i, cursor := 0, start; i < min(maxID, candidateCap*20+1000) && len(selected) < candidateCap; i, cursor = i+1, cursor+step {
		try((cursor-1)%maxID + 1)
	}
	for id := 1; id <= maxID && len(selected) < candidateCap; id++ {
		try(id)
	}
	if len(selected) < needed && len(deferred) > 0 {
		take := min(needed-len(selected), len(deferred))
		selected = append(selected, deferred[:take]...)
	}
	score := func(r HubExternalRecord) string {
		return sha1Hex(seedDate + "|" + hash + "|" + strconv.Itoa(r.ID) + "|" + r.TargetURL)
	}
	if (hasVariedWeight || isRealPartner) && len(selected) > needed {
		const denom = float64(uint64(1) << 52)
		type weightedRec struct {
			rec    HubExternalRecord
			wScore float64
			digest string
		}
		wList := make([]weightedRec, len(selected))
		for i, rec := range selected {
			digest := score(rec)
			rawBits, _ := strconv.ParseUint(digest[:13], 16, 64)
			u := (float64(rawBits&(uint64(1)<<52-1)) + 0.5) / denom
			w := effectiveWeightForPageContext(rec.Weight, remarkOf(rec.ID), rec.Domain, rec.TargetURL, partnerHost, softRamp, editionMode)
			wList[i] = weightedRec{rec: rec, wScore: -math.Log(u) / w, digest: digest}
		}
		sort.SliceStable(wList, func(i, j int) bool {
			if wList[i].wScore != wList[j].wScore {
				return wList[i].wScore < wList[j].wScore
			}
			return wList[i].digest > wList[j].digest
		})
		selected = selected[:needed]
		for i := 0; i < needed; i++ {
			selected[i] = wList[i].rec
		}
	} else if len(selected) > needed {
		selected = selected[:needed]
	}
	sort.SliceStable(selected, func(i, j int) bool {
		a, b := score(selected[i]), score(selected[j])
		if a != b {
			return a > b
		}
		return selected[i].Weight > selected[j].Weight
	})
	for _, r := range selected {
		lang := s.recordLanguage(r.ID)
		rem := remarkOf(r.ID)
		finalURL := resolveDeterministicTargetURL(r.TargetURL, rem, hash)
		anchor := tieredAnchorForTarget(r.AnchorText, rem, lang, pageLang, r.Domain, finalURL, sourceHost, activePartnerList, hash)
		out = append(out, HubLink{Anchor: anchor, URL: finalURL, Domain: r.Domain, RecommendTier: normalizedRecommendTier(r.RecommendTier)})
	}
	return out
}

func hubSelectLinks(hash, date, today string, cfg HubConfig, legacy LegacySnapshot, s HubSnapshot, recommendTier int, recommendFiltered bool) (left, bottom []HubLink, snapshotDate string, poolSize int) {
	return hubSelectLinksForSourceWithLang(hash, date, today, "", cfg, legacy, s, recommendTier, recommendFiltered, "", "")
}

func hubSelectLinksForSourceWithLang(hash, date, today, pageLang string, cfg HubConfig, legacy LegacySnapshot, s HubSnapshot, recommendTier int, recommendFiltered bool, partnerHost, sourceHost string) (left, bottom []HubLink, snapshotDate string, poolSize int) {
	if sourceHost == "" {
		sourceHost = partnerHost
	}
	resolved := s.resolveDate(date, today)
	fromSnapshot := s.SnapshotMaxIDs[resolved] > 0
	preferredLang := ""
	var valid []LegacyManagedLink
	if fromSnapshot {
		snapshotDate = resolved
		preferredLang = s.snapshotPreferredLang(resolved, pageLang, recommendTier, recommendFiltered)
		poolSize = s.filteredPoolSizeForLang(resolved, preferredLang, recommendTier, recommendFiltered)
	} else {
		rows := append([]LegacyManagedLink(nil), legacy.ExternalLinks...)
		if legacy.ExternalLinks == nil {
			for _, r := range legacy.Links {
				if r.Kind == "external" {
					rows = append(rows, legacyManagedFromSite(r))
				}
			}
		}
		// Sample from the full filtered pool rather than truncating at row 200.
		candidates := legacyExternalCandidatePool(rows, recommendTier, recommendFiltered)
		if pageLang == "*" {
			rows = candidates
		} else {
			rows = filterLegacyLinksByPageLanguage(candidates, pageLang, recommendFiltered)
		}
		valid = []LegacyManagedLink{}
		for _, r := range rows {
			if hubHTTP.MatchString(r.TargetURL) {
				valid = append(valid, r)
			}
		}
		poolSize = len(valid)
	}
	isRealPartner := partnerHost != "" && !isTestOrInternalHost(partnerHost)
	isDatedEdition := NormalizeHubDate(date) != ""
	countHash := hash
	if snapshotDate != "" && (!isRealPartner || isDatedEdition) {
		countHash += "|" + snapshotDate
	}
	n := min(poolSize, hubExternalCount(countHash, cfg.ExternalMin, cfg.ExternalMax, poolSize))
	totalTarget := min(poolSize, n+cfg.BottomLinkCount)
	var links []HubLink
	if fromSnapshot {
		links = s.selectSnapshotForPartner(resolved, hash, pageLang, preferredLang, totalTarget, recommendTier, recommendFiltered, partnerHost, sourceHost, legacy.ActivePartnerDomains, legacy.ActivePartnerList, isDatedEdition)
	} else {
		candidateRows := valid
		if partnerHost != "" && legacy.ActivePartnerDomains >= partnerRampMinMultiDomains {
			eligible := make([]LegacyManagedLink, 0, len(valid))
			deferred := make([]LegacyManagedLink, 0)
			for _, r := range valid {
				if partnerAllowedInMultiMode(r.Remark, r.Domain, r.TargetURL, partnerHost) {
					eligible = append(eligible, r)
				} else {
					deferred = append(deferred, r)
				}
			}
			if len(eligible) >= totalTarget {
				candidateRows = eligible
			} else {
				candidateRows = append(eligible, deferred...)
			}
		}
		softRamp := partnerHost != "" && legacy.ActivePartnerDomains < partnerRampMinMultiDomains
		sort.SliceStable(candidateRows, func(i, j int) bool {
			score := func(r LegacyManagedLink) uint64 {
				ew := int(effectiveWeightForPageContext(r.Weight, r.Remark, r.Domain, r.TargetURL, partnerHost, softRamp, isDatedEdition))
				return hubHex(sha1Hex(hash+"|"+r.TargetURL+"|"+r.Domain), 0, 12)*1001 + uint64(max(0, min(9000, ew)))
			}
			a, b := score(candidateRows[i]), score(candidateRows[j])
			if a != b {
				return a > b
			}
			return candidateRows[i].TargetURL < candidateRows[j].TargetURL
		})
		links = make([]HubLink, 0, min(totalTarget, len(candidateRows)))
		for _, r := range candidateRows[:min(totalTarget, len(candidateRows))] {
			finalURL := resolveDeterministicTargetURL(r.TargetURL, r.Remark, hash)
			anchor := tieredAnchorForTarget(r.AnchorText, r.Remark, r.Language, pageLang, r.Domain, finalURL, sourceHost, legacy.ActivePartnerList, hash)
			links = append(links, HubLink{Anchor: anchor, URL: finalURL, Domain: r.Domain, RecommendTier: normalizedRecommendTier(r.RecommendTier)})
		}
	}
	for i := range links {
		if !hubTestAnchor.MatchString(legacyTrim(links[i].Anchor)) {
			continue
		}
		d := legacyTrim(links[i].Domain)
		if d == "" {
			if u, e := url.Parse(links[i].URL); e == nil {
				d = u.Hostname()
			}
		}
		if d == "" {
			d = "external resource"
		}
		links[i].Anchor = d
	}
	left = append([]HubLink{}, links[:min(n, len(links))]...)
	bottom = append([]HubLink{}, links[min(n, len(links)):]...)
	return
}
