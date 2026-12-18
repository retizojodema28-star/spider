package site

import (
	"bytes"
	"encoding/json"
	"math"
	"net"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

const (
	legacyMaxRelatedLinks      = 6
	legacyMaxPageExternalLinks = 200
)

var legacyLinkWord = regexp.MustCompile(`(?i)(^|[^a-z0-9])link([^a-z0-9]|$)`)
var legacyDomainWord = regexp.MustCompile(`(?i)^[a-z0-9.-]+\.[a-z]{2,}$`)

// LegacySnapshotFromRuntime selects the formal default site's collections.
// Call LegacySnapshotFromRuntimeForSite when ConfigForHost selects another site.
func LegacySnapshotFromRuntime(s *Snapshot) LegacySnapshot {
	return LegacySnapshotFromRuntimeForSite(s, "default")
}

// LegacySnapshotFromRuntimeForSite selects a site's managed collections, not
// individual links by request domain, app slug, or language. It intentionally
// does not use LinksFor: PHP only applies language preference to main-page links.
// Blank selector means default; records must have the selected SiteKey exactly.
func LegacySnapshotFromRuntimeForSite(s *Snapshot, siteKey string) LegacySnapshot {
	if s == nil {
		return LegacySnapshot{}
	}
	if siteKey == "" {
		siteKey = "default"
	}
	if s.legacyBySite != nil {
		if cached, ok := s.legacyBySite.Load(siteKey); ok {
			return cached.(LegacySnapshot)
		}
	}
	out := LegacySnapshot{LanguageBank: s.Bank, Apps: s.Apps, DomainBindings: s.DomainBindings, ImageBindings: s.ImageBindings, LocalImageFiles: s.LocalImageFiles, HubEnabled: true, ExternalLinks: []LegacyManagedLink{}, MainExternalLinks: []LegacyManagedLink{}, InternalDomains: []LegacyManagedLink{}}
	for _, l := range s.Links {
		if l.SiteKey != siteKey {
			continue
		}
		if (l.Kind == "external" || l.Kind == "main_page_external" || l.Kind == "main-external") && isExcludedFreePlatformLink(l.Domain, l.TargetURL) {
			continue
		}
		out.Links = append(out.Links, l)
		row := legacyManagedFromSite(l)
		if m, ok := s.LinkMetadata[l.ID]; ok {
			// SQL IDs remain admin handles; PHP sorts/hashes collection-local IDs.
			// Zero only occurs in pre-migration snapshots or older test fixtures.
			if m.PHPID != 0 {
				row.ID = m.PHPID
			}
			row.PHPJSON = json.RawMessage(m.PHPJSON)
		}
		row.extHashCache = row.computeHashJSON(false)
		switch l.Kind {
		case "external":
			out.ExternalLinks = append(out.ExternalLinks, row)
		case "main_page_external", "main-external":
			out.MainExternalLinks = append(out.MainExternalLinks, row)
		}
	}
	for _, d := range s.InternalDomains {
		if d.SiteKey != siteKey {
			continue
		}
		id := d.PHPID
		if id == 0 {
			id = d.ID // compatibility for pre-migration snapshots/old fixtures
		}
		dRow := LegacyManagedLink{ID: id, Domain: d.Domain, Title: d.Title, Path: d.Path, Language: d.Language, Category: d.Category, Weight: d.Weight, Enabled: d.Enabled, Remark: d.Remark}
		dRow.intHashCache = dRow.computeHashJSON(true)
		out.InternalDomains = append(out.InternalDomains, dRow)
	}
	if s.legacyBySite != nil && s.Bank != nil {
		s.legacyBySite.Store(siteKey, out)
	}
	return out
}

func legacyManagedFromSite(l SiteLink) LegacyManagedLink {
	return LegacyManagedLink{ID: l.ID, Domain: l.Domain, Title: l.AnchorText, Path: l.TargetURL, Language: l.Language, AnchorText: l.AnchorText, TargetURL: l.TargetURL, Category: l.Category, RecommendTier: l.RecommendTier, Weight: l.Weight, Enabled: l.Enabled, Remark: l.Remark}
}

func legacyBuildLinks(p *LegacyPage, s LegacySnapshot) {
	maxRelated := legacyMaxRelatedLinks
	if s.MaxRelatedLinks != nil {
		maxRelated = min(max(0, *s.MaxRelatedLinks), legacyMaxRelatedLinks)
	}
	words := p.Keywords
	if len(words) == 0 {
		words = s.AppNames
	}
	candidates := []string{}
	for _, word := range legacyUnique(words, false) {
		if !legacyLinkWord.MatchString(word) {
			candidates = append(candidates, word)
		}
	}
	if maxRelated > 0 {
		pinned := min(2, min(maxRelated, len(candidates)))
		chosen := append([]string(nil), candidates[:pinned]...)
		remaining := legacyShuffle(legacyUnique(candidates[pinned:], true), func(word string) string { return sha1Hex(p.Hash + "|recommendation|item|" + word) })
		chosen = append(chosen, remaining[:min(maxRelated-pinned, len(remaining))]...)
		for i, word := range chosen {
			source, pin := "word_bank_rotation", 0
			if i < 2 {
				source, pin = "word_bank_primary", 1
			}
			p.RelatedLinks = append(p.RelatedLinks, LegacyLink{Title: word + " APK", Path: ApplyLegacyPrefix("/apps/"+legacySlug(word), p.RoutePrefix), Source: source, Pinned: pin})
		}
	}
	labels := legacyLabelsFor(p.Language)
	keyword := legacyNavWord(p.Brand)
	if keyword == "" {
		keyword = legacyNavWord(p.Host)
		suffixes := []string{}
		for _, lang := range []string{p.Language, "en", "id", "th", "vn"} {
			localized := legacyLabelsFor(lang).SEO.PathSuffixes
			for _, key := range []string{"official", "apk", "login", "download", "location", "discussion"} {
				suffixes = append(suffixes, localized[key])
			}
		}
		suffixes = legacyUnique(suffixes, false)
		sort.SliceStable(suffixes, func(i, j int) bool { return len(suffixes[i]) > len(suffixes[j]) })
		for _, suffix := range suffixes {
			if strings.HasSuffix(keyword, suffix) {
				keyword = strings.TrimSuffix(keyword, suffix)
				break
			}
		}
	}
	if keyword == "" {
		keyword = "apk"
	}
	for _, key := range []string{"official", "apk", "login", "download", "location", "discussion"} {
		suffix := labels.SEO.PathSuffixes[key]
		if p.Language == "th" && suffix != "apk" && !strings.HasPrefix(suffix, "apk") {
			suffix = "apk" + suffix
		}
		p.Navigation = append(p.Navigation, LegacyLink{Title: labels.Nav[key], Path: p.internalURL("/"+keyword+suffix+"/", true)})
	}
	p.ShowListPanel, p.ShowSubdomainPanel, p.ShowExternalPanel = s.ShowListPanel, s.ShowSubdomainPanel, s.ShowExternalPanel
	internal, external, main := s.InternalDomains, s.ExternalLinks, s.MainExternalLinks
	if s.InternalDomains == nil || s.ExternalLinks == nil || s.MainExternalLinks == nil {
		for _, link := range s.Links {
			row := legacyManagedFromSite(link)
			switch link.Kind {
			case "internal_domain", "internal-domain":
				if s.InternalDomains == nil {
					internal = append(internal, row)
				}
			case "external":
				if s.ExternalLinks == nil && !isExcludedFreePlatformLink(link.Domain, link.TargetURL) {
					external = append(external, row)
				}
			case "main_page_external", "main-external":
				if s.MainExternalLinks == nil && !isExcludedFreePlatformLink(link.Domain, link.TargetURL) {
					main = append(main, row)
				}
			}
		}
	}
	if s.ShowListPanel {
		categories := s.Categories
		if categories == nil {
			categories = legacyCategories
		}
		list := []LegacyLink{}
		for _, cat := range categories {
			title := legacyCategory(cat, p.Language)
			switch p.Language {
			case "id":
				title = "Daftar APK " + title
			case "th":
				title = "รายการ APK " + title
			case "vn":
				title = "Danh sách APK " + legacyLower(title)
			case "pt":
				title = "Catálogo APK de " + title
			default:
				title += " APK List"
			}
			if _, known := legacyCategoryText[legacyLower(legacyTrim(cat))]; !known {
				title = cat
				if len(title) > 0 && title[0] >= 'a' && title[0] <= 'z' {
					title = strings.ToUpper(title[:1]) + title[1:]
				}
				title += " APK List"
			}
			list = append(list, LegacyLink{Title: title, Path: "/category/" + slugifyPHP(cat)})
		}
		list = legacyShuffle(list, func(l LegacyLink) string { return sha1Hex(p.Hash + "|list|" + string(legacyJSON(l))) })
		p.ListLinks = list[:min(8, len(list))]
		for i := range p.ListLinks {
			p.ListLinks[i].Path = ApplyLegacyPrefix(p.ListLinks[i].Path, p.RoutePrefix)
		}
	}
	if s.ShowSubdomainPanel && maxRelated > 0 {
		rows := []LegacyManagedLink{}
		for _, row := range internal {
			if row.Enabled && row.Domain != "" {
				rows = append(rows, row)
			}
		}
		sort.SliceStable(rows, func(i, j int) bool {
			if rows[i].Weight != rows[j].Weight {
				return rows[i].Weight > rows[j].Weight
			}
			return rows[i].Domain < rows[j].Domain
		})
		rows = legacyShuffle(rows, func(l LegacyManagedLink) string {
			return sha1Hex(p.Hash + "|internal-domain|" + string(l.hashJSON(true)))
		})
		for _, row := range rows[:min(len(rows), max(1, maxRelated))] {
			path := row.Path
			if path == "" {
				path = "/"
			}
			if !strings.HasPrefix(path, "/") {
				path = "/" + path
			}
			if strings.HasPrefix(path, "//") {
				path = "/"
			}
			p.SubdomainLinks = append(p.SubdomainLinks, LegacyLink{Title: row.Title, Path: "//" + row.Domain + path})
		}
		if len(p.SubdomainLinks) == 0 {
			root := legacyRootDomain(p.Host, s.Hosts)
			names := map[string][]string{"id": {"aplikasi", "unduhan", "aman", "pembaruan", "ulasan"}, "en": {"Apps", "Download", "Safe", "Update", "Review"}, "th": {"แอป", "ดาวน์โหลด", "ปลอดภัย", "อัปเดต", "รีวิว"}, "vn": {"ứng dụng", "tải về", "an toàn", "cập nhật", "đánh giá"}}
			texts := names[p.Language]
			if texts == nil {
				texts = names["en"]
			}
			for i, sub := range []string{"apps", "download", "safe", "update", "review"} {
				title := texts[i] + " mirror"
				switch p.Language {
				case "id":
					title = "Mirror " + texts[i]
				case "th":
					title = "มิเรอร์" + texts[i]
				case "vn":
					title = "Bản sao " + texts[i]
				}
				p.SubdomainLinks = append(p.SubdomainLinks, LegacyLink{Title: title, Path: "//" + sub + "." + root + "/apps"})
			}
			p.SubdomainLinks = legacyShuffle(p.SubdomainLinks, func(l LegacyLink) string { return sha1Hex(p.Hash + "|subdomain|" + string(legacyJSON(l))) })
		}
	}
	externalLimit := max(0, min(legacyMaxPageExternalLinks, p.Config.ExternalLinkLimit))
	if p.IsExternalPartner && externalLimit > 5 {
		// 外部真实合作站单页导出外链严格精简在 3~5 条黄金区间，100% 嵌进正文段落，拒绝群发目录高密度降权
		externalLimit = 5
	}
	if s.ShowExternalPanel && externalLimit > 0 {
		targetPageLang := p.RequestedLanguage
		if targetPageLang == "" {
			targetPageLang = p.Language
		}
		candidates := legacyExternalCandidatePool(external, p.RecommendTierFilter, p.RecommendFiltered)
		var rows []LegacyManagedLink
		if p.RegionAgnosticLinks {
			rows = candidates
		} else {
			rows = filterLegacyLinksByPageLanguage(candidates, targetPageLang, p.RecommendFiltered)
		}
		partnerHost := ""
		if partnerRampRootDomain(p.Host) != "" && partnerRampRootDomain(p.Host) != partnerRampRootDomain(p.EntryHost) {
			partnerHost = p.Host
		}
		// 存量老页面永久锁死外链不按天洗牌（0 Link Churn）；每次新上站点由自动长出的新增期号文章页（p.IsEditionPage=true）以 6.5x 头条优先度挂载并永久焊死！
		p.ExternalLinks = legacySelectExternalTargetsForPartnerContext(rows, p.Hash, externalLimit, partnerHost, s.ActivePartnerDomains, p.IsEditionPage)
		rowMetaByURL := make(map[string]LegacyManagedLink, len(rows))
		for _, r := range rows {
			if r.TargetURL != "" {
				rowMetaByURL[r.TargetURL] = r
			}
		}
		sourceHost := partnerHost
		if sourceHost == "" {
			sourceHost = p.Host
		}
		for i := range p.ExternalLinks {
			meta := rowMetaByURL[p.ExternalLinks[i].Path]
			finalURL := resolveDeterministicTargetURL(p.ExternalLinks[i].Path, meta.Remark, p.Hash)
			p.ExternalLinks[i].Path = finalURL
			p.ExternalLinks[i].Title = tieredAnchorForTarget(p.ExternalLinks[i].Title, meta.Remark, meta.Language, p.Language, meta.Domain, finalURL, sourceHost, s.ActivePartnerList, p.Hash)
			p.ExternalLinks[i].Context = localizedExternalLinkContext(p.Language, meta.Language, p.ExternalLinks[i].Title, meta.Domain, finalURL, p.Brand, p.Hash, i)
		}
		if len(p.ExternalLinks) == 0 && !p.RecommendFiltered {
			base := p.Config.DownloadBaseURL
			if base == "" {
				base = "https://download.invalid/apk/"
			}
			for _, word := range words[:min(externalLimit, len(words))] {
				p.ExternalLinks = append(p.ExternalLinks, LegacyLink{Title: word + " Official APK", Path: strings.TrimRight(base, "/") + "/" + legacySlug(word) + ".apk", External: true})
			}
		}
	}
	if externalLimit > 0 {
		rows := legacyExternalCandidatePool(main, 0, false)
		if !p.RegionAgnosticLinks {
			preferred := []LegacyManagedLink{}
			for _, row := range rows {
				lang := legacyLower(row.Language)
				if lang == p.Language || lang == "" || lang == "global" {
					preferred = append(preferred, row)
				}
			}
			if len(preferred) > 0 {
				rows = preferred
			}
		}
		p.MainExternalLinks = legacySelectWeightedTargets(rows, p.Hash, "|main-page-external-link|", externalLimit)
	}
	for _, item := range [][2]string{{"telegram", "TG"}, {"instagram", "IG"}, {"x", "X"}, {"youtube", "YT"}, {"link", "LK"}} {
		p.SocialLinks = append(p.SocialLinks, LegacyLink{Title: item[1], Path: p.internalURL("/"+item[0]+"/", false)})
	}
	for _, group := range []struct {
		key   string
		items []string
	}{{"footer_service", []string{"apk-install", "signature-verification", "download-service", "premium"}}, {"footer_developers", []string{"developer-console", "submit-apk", "traffic-monetization"}}, {"footer_company", []string{"about-us", "contact-us", "business-cooperation", "support-center"}}} {
		g := LegacyLinkGroup{Heading: p.Labels[group.key]}
		for _, item := range group.items {
			key := strings.ReplaceAll(item, "-", "_")
			if item == "premium" {
				key = "premium_service"
			}
			g.Links = append(g.Links, LegacyLink{Title: p.Labels[key], Path: p.internalURL("/"+item+"/", false)})
		}
		p.FooterGroups = append(p.FooterGroups, g)
	}
	for _, item := range []string{"privacy-policy", "copyright-policy", "terms", "eu-amau"} {
		p.LegalLinks = append(p.LegalLinks, LegacyLink{Title: p.Labels[strings.ReplaceAll(item, "-", "_")], Path: p.internalURL("/"+item+"/", false)})
	}
}

func legacyNavWord(s string) string {
	if parsed, err := url.Parse(s); err == nil && parsed.Hostname() != "" {
		return strings.Split(legacyLower(parsed.Hostname()), ".")[0]
	}
	if legacyDomainWord.MatchString(s) {
		return strings.Split(legacyLower(s), ".")[0]
	}
	return legacyRouteWord(foldLatinDiacritics(legacyTrim(s)))
}

func legacyRootDomain(host string, hosts []string) string {
	if host == "localhost" || net.ParseIP(host) != nil {
		for _, h := range hosts {
			if h != "localhost" && net.ParseIP(h) == nil && !strings.Contains(h, "*") {
				return h
			}
		}
		return "example.com"
	}
	parts := strings.Split(host, ".")
	return strings.Join(parts[max(0, len(parts)-2):], ".")
}

func legacyExternalCandidatePool(rows []LegacyManagedLink, recommendTier int, recommendFiltered bool) []LegacyManagedLink {
	out := make([]LegacyManagedLink, 0, len(rows))
	for _, row := range rows {
		if row.Enabled && row.TargetURL != "" && !isExcludedFreePlatformLink(row.Domain, row.TargetURL) && recommendTierMatches(row.RecommendTier, recommendTier, recommendFiltered) {
			out = append(out, row)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Weight != out[j].Weight {
			return out[i].Weight > out[j].Weight
		}
		return out[i].ID > out[j].ID
	})
	return out
}

// filterLegacyLinksByPageLanguage 在未显式指定 recommend=N 时，自动按页面语言（lan）筛选同语种外链：
// 若池内存在与页面同语种（如 id / vn / pt）的外链，则仅保留同语种及未标语种通用记录，彻底杜绝印/越跨语种混挂；
// 若池内尚无该页面语种的任何外链（如测试夹具或未铺设语种），平滑回退原候选池避免页面开天窗。
func filterLegacyLinksByPageLanguage(rows []LegacyManagedLink, pageLang string, recommendFiltered bool) []LegacyManagedLink {
	if recommendFiltered || len(rows) == 0 {
		return rows
	}
	pLang := normalizeAnchorVariantLang(pageLang)
	if pLang == "" {
		return rows
	}
	hasExactLang := false
	for i := range rows {
		if normalizeAnchorVariantLang(rows[i].Language) == pLang {
			hasExactLang = true
			break
		}
	}
	if !hasExactLang {
		return rows
	}
	filtered := make([]LegacyManagedLink, 0, len(rows))
	for i := range rows {
		lLang := normalizeAnchorVariantLang(rows[i].Language)
		if lLang == pLang || lLang == "" {
			filtered = append(filtered, rows[i])
		}
	}
	return filtered
}

func legacyExternalRows(rows []LegacyManagedLink, limit int) []LegacyManagedLink {
	return legacyExternalRowsFiltered(rows, limit, 0, false)
}

func legacyExternalRowsFiltered(rows []LegacyManagedLink, limit, recommendTier int, recommendFiltered bool) []LegacyManagedLink {
	if limit <= 0 {
		return nil
	}
	out := legacyExternalCandidatePool(rows, recommendTier, recommendFiltered)
	return out[:min(len(out), min(legacyMaxPageExternalLinks, limit))]
}

func legacyExternalTargets(rows []LegacyManagedLink) []LegacyLink {
	out := []LegacyLink{}
	for _, row := range rows {
		if row.TargetURL != "" {
			out = append(out, LegacyLink{Title: row.AnchorText, Path: row.TargetURL, External: true})
		}
	}
	return out
}

// legacySelectExternalTargets samples from the full enabled candidate pool using
// deterministic weighted rendezvous hashing so higher-weight tiers receive
// proportionally more crawl slots without starving normal-weight links beyond row 200.
func legacySelectExternalTargets(rows []LegacyManagedLink, pageHash string, limit int) []LegacyLink {
	return legacySelectExternalTargetsForPartner(rows, pageHash, limit, "", 0)
}

func legacySelectExternalTargetsForPartner(rows []LegacyManagedLink, pageHash string, limit int, partnerHost string, activePartners int) []LegacyLink {
	return legacySelectExternalTargetsForPartnerContext(rows, pageHash, limit, partnerHost, activePartners, false)
}

func legacySelectExternalTargetsForPartnerContext(rows []LegacyManagedLink, pageHash string, limit int, partnerHost string, activePartners int, isEditionPage bool) []LegacyLink {
	if limit <= 0 || len(rows) == 0 {
		return nil
	}
	isRealPartner := partnerHost != "" && !isTestOrInternalHost(partnerHost)
	hasRampTag := false
	for i := range rows {
		if parsePartnerRampPct(rows[i].Remark) < 100 {
			hasRampTag = true
			break
		}
	}
	if !hasRampTag || partnerHost == "" {
		if isRealPartner || (partnerHost != "" && isHighAuthorityPartnerHost(partnerHost)) {
			return legacySelectWeightedTargetsForPartnerContext(rows, pageHash, "|external-link|", limit, partnerHost, false, isEditionPage)
		}
		return legacySelectWeightedTargetsWithRamp(rows, pageHash, "|external-link|", limit, false)
	}
	if activePartners >= partnerRampMinMultiDomains {
		eligible := make([]LegacyManagedLink, 0, len(rows))
		deferred := make([]LegacyManagedLink, 0)
		for _, row := range rows {
			if partnerAllowedInMultiMode(row.Remark, row.Domain, row.TargetURL, partnerHost) {
				eligible = append(eligible, row)
			} else {
				deferred = append(deferred, row)
			}
		}
		if len(eligible) >= limit {
			return legacySelectWeightedTargetsForPartnerContext(eligible, pageHash, "|external-link|", limit, partnerHost, false, isEditionPage)
		}
		out := legacySelectWeightedTargetsForPartnerContext(eligible, pageHash, "|external-link|", len(eligible), partnerHost, false, isEditionPage)
		if rem := limit - len(out); rem > 0 && len(deferred) > 0 {
			out = append(out, legacySelectWeightedTargetsForPartnerContext(deferred, pageHash, "|external-link-fallback|", rem, partnerHost, true, isEditionPage)...)
		}
		return out
	}
	return legacySelectWeightedTargetsForPartnerContext(rows, pageHash, "|external-link|", limit, partnerHost, true, isEditionPage)
}

func legacySelectWeightedTargets(rows []LegacyManagedLink, pageHash, salt string, limit int) []LegacyLink {
	return legacySelectWeightedTargetsWithRamp(rows, pageHash, salt, limit, false)
}

func legacySelectWeightedTargetsWithRamp(rows []LegacyManagedLink, pageHash, salt string, limit int, applySoftRamp bool) []LegacyLink {
	return legacySelectWeightedTargetsForPartnerContext(rows, pageHash, salt, limit, "", applySoftRamp, false)
}

func legacySelectWeightedTargetsForPartner(rows []LegacyManagedLink, pageHash, salt string, limit int, partnerHost string, applySoftRamp bool) []LegacyLink {
	return legacySelectWeightedTargetsForPartnerContext(rows, pageHash, salt, limit, partnerHost, applySoftRamp, false)
}

// stablePartnerLinkIdentity 使用不随每日同步调权（Weight / Remark 变动）而漂移的目标域名与网址作为恒定抽签身份，
// 防止 spider-domain-sync 更新 stage/weight 后触发 SHA1 突变造成全网老页面洗牌断链（Link Churn）。
func stablePartnerLinkIdentity(row LegacyManagedLink) string {
	tHost := strings.ToLower(strings.TrimSpace(targetHostForRamp(row.Domain, row.TargetURL)))
	return tHost + "|" + strings.TrimSpace(row.TargetURL)
}

func legacySelectWeightedTargetsForPartnerContext(rows []LegacyManagedLink, pageHash, salt string, limit int, partnerHost string, applySoftRamp, isEditionPage bool) []LegacyLink {
	if limit <= 0 || len(rows) == 0 {
		return nil
	}
	isRealPartner := partnerHost != "" && !isTestOrInternalHost(partnerHost)
	uniform := true
	firstWeight := effectiveWeightForPageContext(rows[0].Weight, rows[0].Remark, rows[0].Domain, rows[0].TargetURL, partnerHost, applySoftRamp, isEditionPage)
	for i := 1; i < len(rows); i++ {
		if effectiveWeightForPageContext(rows[i].Weight, rows[i].Remark, rows[i].Domain, rows[i].TargetURL, partnerHost, applySoftRamp, isEditionPage) != firstWeight {
			uniform = false
			break
		}
	}
	if uniform && !applySoftRamp && !isRealPartner && !isHighAuthorityPartnerHost(partnerHost) {
		shuffled := legacyShuffle(rows, func(l LegacyManagedLink) string {
			return sha1Hex(pageHash + salt + string(l.hashJSON(false)))
		})
		return legacyExternalTargets(shuffled[:min(limit, len(shuffled))])
	}
	type scoredLink struct {
		row    LegacyManagedLink
		score  float64
		digest string
	}
	const denom = float64(uint64(1) << 52)
	scored := make([]scoredLink, len(rows))
	for i, row := range rows {
		var identity string
		if isRealPartner {
			identity = stablePartnerLinkIdentity(row)
		} else {
			identity = string(row.hashJSON(false))
		}
		digest := sha1Hex(pageHash + salt + identity)
		rawBits, _ := strconv.ParseUint(digest[:13], 16, 64)
		u := (float64(rawBits&(uint64(1)<<52-1)) + 0.5) / denom
		w := effectiveWeightForPageContext(row.Weight, row.Remark, row.Domain, row.TargetURL, partnerHost, applySoftRamp, isEditionPage)
		scored[i] = scoredLink{
			row:    row,
			score:  -math.Log(u) / w,
			digest: digest,
		}
	}
	sort.SliceStable(scored, func(i, j int) bool {
		if scored[i].score != scored[j].score {
			return scored[i].score < scored[j].score
		}
		return scored[i].digest < scored[j].digest
	})
	chosen := make([]LegacyManagedLink, 0, min(limit, len(scored)))
	for i := 0; i < min(limit, len(scored)); i++ {
		chosen = append(chosen, scored[i].row)
	}
	return legacyExternalTargets(chosen)
}

func (l LegacyManagedLink) hashJSON(internal bool) []byte {
	if internal && len(l.intHashCache) > 0 {
		return l.intHashCache
	}
	if !internal && len(l.extHashCache) > 0 {
		return l.extHashCache
	}
	return l.computeHashJSON(internal)
}

func (l LegacyManagedLink) computeHashJSON(internal bool) []byte {
	if len(l.PHPJSON) > 0 {
		var b bytes.Buffer
		if json.Compact(&b, l.PHPJSON) == nil {
			return b.Bytes()
		}
	}
	if internal {
		return legacyJSON(struct {
			ID       uint   `json:"id"`
			Domain   string `json:"domain"`
			Title    string `json:"title"`
			Path     string `json:"path"`
			Language string `json:"lang"`
			Category string `json:"category"`
			Weight   int    `json:"weight"`
			Enabled  bool   `json:"enabled"`
			Remark   string `json:"remark"`
		}{l.ID, l.Domain, l.Title, l.Path, l.Language, l.Category, l.Weight, l.Enabled, l.Remark})
	}
	// Same ordered fields as PHP's normalized admin import. Imported rows with
	// additional/source fields must supply PHPJSON, since they affect the hash.
	return legacyJSON(struct {
		Domain   string `json:"domain"`
		Language string `json:"lang"`
		Anchor   string `json:"anchor_text"`
		Target   string `json:"target_url"`
		Category string `json:"category"`
		Weight   int    `json:"weight"`
		Enabled  bool   `json:"enabled"`
		Remark   string `json:"remark"`
		URL      string `json:"url"`
		Label    string `json:"label"`
		Source   string `json:"source_file"`
		ID       uint   `json:"id"`
	}{l.Domain, l.Language, l.AnchorText, l.TargetURL, l.Category, l.Weight, l.Enabled, l.Remark, l.TargetURL, l.AnchorText, "admin_stats_textarea", l.ID})
}
