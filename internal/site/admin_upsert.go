package site

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

var lotteryLowFTDPattern = regexp.MustCompile(`(?i)(?:^|[^a-z])(?:toto|4d|togel|lotre|lottery)(?:$|[^a-z])|(?:4d|toto)`)

// IsLotteryLowFTDTarget 识别 *4d / *toto / togel / lotre / lottery 等高跳出低首存彩票词，
// 与建站主系统 255 方案规则对齐，避免浪费蜘蛛池高权重资源。
func IsLotteryLowFTDTarget(domain, targetURL, anchorText string) bool {
	host := normalizeExternalHostKey(domain, targetURL)
	combined := strings.ToLower(strings.TrimSpace(host + " " + targetURL + " " + anchorText))
	return lotteryLowFTDPattern.MatchString(combined)
}

type adminUpsertItem struct {
	EffectiveDate string  `json:"effective_date"`
	SourceFile    string  `json:"source_file"`
	Language      *string `json:"lang"`
	Domain        string  `json:"domain"`
	AnchorText    *string `json:"anchor_text"`
	Label         *string `json:"label"`
	TargetURL     *string `json:"target_url"`
	URL           *string `json:"url"`
	Category      *string `json:"category"`
	RecommendTier *int    `json:"recommend_tier"`
	Weight        *int    `json:"weight"`
	Enabled       *bool   `json:"enabled"`
	Remark        *string `json:"remark"`
}

type adminUpsertExternalRequest struct {
	SiteKey        string            `json:"site_key"`
	UpdateExisting bool              `json:"update_existing"`
	AllowLottery   bool              `json:"allow_lottery"`
	EffectiveDate  string            `json:"effective_date"`
	SourceFile     string            `json:"source_file"`
	Items          []adminUpsertItem `json:"items"`

	// 同步支持单条平铺字段快捷入池，无需包一层 items 数组。
	Language      *string `json:"lang"`
	Domain        string  `json:"domain"`
	AnchorText    *string `json:"anchor_text"`
	Label         *string `json:"label"`
	TargetURL     *string `json:"target_url"`
	URL           *string `json:"url"`
	Category      *string `json:"category"`
	RecommendTier *int    `json:"recommend_tier"`
	Weight        *int    `json:"weight"`
	Enabled       *bool   `json:"enabled"`
	Remark        *string `json:"remark"`
}

type adminUpsertItemResult struct {
	Domain string `json:"domain"`
	Action string `json:"action"`
	ID     uint   `json:"id,omitempty"`
	Weight int    `json:"weight,omitempty"`
	Remark string `json:"remark,omitempty"`
	Reason string `json:"reason,omitempty"`
}

func normalizeExternalHostKey(domain, targetURL string) string {
	d := strings.ToLower(strings.TrimSpace(domain))
	if d != "" && d != "global" {
		if norm, err := normalizeAdminDomain(d); err == nil && norm != "" {
			return norm
		}
	}
	if targetURL != "" {
		if u, err := url.Parse(strings.TrimSpace(targetURL)); err == nil && u.Hostname() != "" {
			return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(u.Hostname())), ".")
		}
	}
	return strings.TrimSuffix(d, ".")
}

func coalesceUpsertStrPtr(primary, fallback *string) *string {
	if primary != nil {
		return primary
	}
	return fallback
}

func (a *adminServer) prepareUpsertCandidate(siteKey, defaultDate, defaultSource string, item adminUpsertItem) (SiteLink, string, string, string, error) {
	langPtr := item.Language
	anchorPtr := coalesceUpsertStrPtr(item.AnchorText, item.Label)
	targetPtr := coalesceUpsertStrPtr(item.TargetURL, item.URL)

	rawDomain := strings.TrimSpace(item.Domain)
	rawTarget := ""
	if targetPtr != nil {
		rawTarget = strings.TrimSpace(*targetPtr)
	}
	if rawTarget == "" && rawDomain != "" && rawDomain != "global" {
		rawTarget = "https://" + strings.TrimPrefix(strings.TrimPrefix(rawDomain, "https://"), "http://")
	}
	hostKey := normalizeExternalHostKey(rawDomain, rawTarget)
	if hostKey == "" || hostKey == "global" {
		return SiteLink{}, "", "", "", fmt.Errorf("domain or valid target_url is required")
	}
	if rawDomain == "" {
		rawDomain = hostKey
	}

	rawLang := "id"
	if langPtr != nil && strings.TrimSpace(*langPtr) != "" {
		rawLang = strings.TrimSpace(*langPtr)
	}
	rawAnchor := hostKey
	if anchorPtr != nil && strings.TrimSpace(*anchorPtr) != "" {
		rawAnchor = strings.TrimSpace(*anchorPtr)
	}
	rawCategory := ""
	if item.Category != nil {
		rawCategory = strings.TrimSpace(*item.Category)
	}
	rawRemark := ""
	if item.Remark != nil {
		rawRemark = strings.TrimSpace(*item.Remark)
	}

	effDate := defaultDate
	if item.EffectiveDate != "" {
		effDate = NormalizeHubDate(item.EffectiveDate)
		if effDate == "" {
			return SiteLink{}, "", "", "", fmt.Errorf("invalid effective_date")
		}
	}
	srcFile := defaultSource
	if item.SourceFile != "" {
		if validateText(item.SourceFile, 160) != nil {
			return SiteLink{}, "", "", "", fmt.Errorf("invalid source_file")
		}
		srcFile = item.SourceFile
	}

	link, _, err := a.normalizeLink(adminLinkInput{
		SiteKey:       siteKey,
		Kind:          "external",
		Language:      rawLang,
		Domain:        rawDomain,
		AnchorText:    rawAnchor,
		TargetURL:     rawTarget,
		Category:      rawCategory,
		RecommendTier: item.RecommendTier,
		Weight:        item.Weight,
		Enabled:       item.Enabled,
		Remark:        rawRemark,
	}, "external")
	if err != nil {
		return SiteLink{}, "", "", "", err
	}
	return link, hostKey, effDate, srcFile, nil
}

func (a *adminServer) upsertExternalLinks(c *gin.Context) {
	var req adminUpsertExternalRequest
	if !adminDecode(c, &req) {
		return
	}
	if len(req.Items) == 0 && (req.Domain != "" || req.TargetURL != nil || req.URL != nil) {
		req.Items = []adminUpsertItem{{
			EffectiveDate: req.EffectiveDate,
			SourceFile:    req.SourceFile,
			Language:      req.Language,
			Domain:        req.Domain,
			AnchorText:    req.AnchorText,
			Label:         req.Label,
			TargetURL:     req.TargetURL,
			URL:           req.URL,
			Category:      req.Category,
			RecommendTier: req.RecommendTier,
			Weight:        req.Weight,
			Enabled:       req.Enabled,
			Remark:        req.Remark,
		}}
	}
	if len(req.Items) == 0 {
		adminError(c, 422, "items or domain required")
		return
	}
	if len(req.Items) > 2000 {
		adminError(c, 422, "upsert is limited to 2000 items per request")
		return
	}
	if req.SiteKey == "" {
		req.SiteKey = "default"
	}
	if err := a.runtime.validSite(req.SiteKey); err != nil {
		adminError(c, 422, err.Error())
		return
	}
	defaultDate := time.Now().UTC().Format("2006-01-02")
	if req.EffectiveDate != "" {
		defaultDate = NormalizeHubDate(req.EffectiveDate)
		if defaultDate == "" {
			adminError(c, 422, "invalid effective_date")
			return
		}
	}
	defaultSource := "admin_api_upsert"
	if req.SourceFile != "" {
		if validateText(req.SourceFile, 160) != nil {
			adminError(c, 422, "invalid source_file")
			return
		}
		defaultSource = req.SourceFile
	}

	type preparedItem struct {
		raw      adminUpsertItem
		link     SiteLink
		hostKey  string
		effDate  string
		srcFile  string
		rejected bool
	}

	prepared := make([]preparedItem, 0, len(req.Items))
	batchSeen := make(map[string]bool, len(req.Items))
	results := make([]adminUpsertItemResult, 0, len(req.Items))
	rejected := make([]adminUpsertItemResult, 0)
	skippedCount := 0

	for idx, it := range req.Items {
		link, hostKey, effDate, srcFile, err := a.prepareUpsertCandidate(req.SiteKey, defaultDate, defaultSource, it)
		if err != nil {
			adminError(c, 422, fmt.Sprintf("item %d: %s", idx+1, err.Error()))
			return
		}
		if batchSeen[hostKey] {
			skippedCount++
			results = append(results, adminUpsertItemResult{Domain: hostKey, Action: "skipped", Reason: "duplicate_in_batch"})
			continue
		}
		batchSeen[hostKey] = true
		if !req.AllowLottery && IsLotteryLowFTDTarget(link.Domain, link.TargetURL, link.AnchorText) {
			rej := adminUpsertItemResult{Domain: hostKey, Action: "rejected", Reason: "lottery_low_ftd"}
			rejected = append(rejected, rej)
			results = append(results, rej)
			continue
		}
		prepared = append(prepared, preparedItem{
			raw:     it,
			link:    link,
			hostKey: hostKey,
			effDate: effDate,
			srcFile: srcFile,
		})
	}

	createdCount, updatedCount := 0, 0
	if !a.commit(c, func(tx *gorm.DB) error {
		var existing []SiteLink
		if err := tx.Where("site_key = ? AND kind = ?", req.SiteKey, "external").Order("id asc").Find(&existing).Error; err != nil {
			return err
		}
		existingByHost := make(map[string]SiteLink, len(existing))
		for _, cur := range existing {
			hk := normalizeExternalHostKey(cur.Domain, cur.TargetURL)
			if hk != "" {
				if _, ok := existingByHost[hk]; !ok {
					existingByHost[hk] = cur
				}
			}
		}

		type createdBatchKey struct {
			date   string
			source string
		}
		createdBatches := map[createdBatchKey][]SiteLink{}
		var createdBatchOrder []createdBatchKey
		needReindex := false

		for _, p := range prepared {
			cur, exists := existingByHost[p.hostKey]
			if !exists {
				newLink := p.link
				if err := adminCreateLinkWithMetadata(tx, &newLink, p.effDate, p.srcFile); err != nil {
					return err
				}
				existingByHost[p.hostKey] = newLink
				key := createdBatchKey{date: p.effDate, source: p.srcFile}
				if _, ok := createdBatches[key]; !ok {
					createdBatchOrder = append(createdBatchOrder, key)
				}
				createdBatches[key] = append(createdBatches[key], newLink)
				needReindex = true
				createdCount++
				results = append(results, adminUpsertItemResult{
					Domain: p.hostKey,
					Action: "created",
					ID:     newLink.ID,
					Weight: newLink.Weight,
					Remark: newLink.Remark,
				})
				continue
			}

			if !req.UpdateExisting {
				skippedCount++
				results = append(results, adminUpsertItemResult{
					Domain: p.hostKey,
					Action: "skipped",
					ID:     cur.ID,
					Weight: cur.Weight,
					Remark: cur.Remark,
					Reason: "already_exists",
				})
				continue
			}

			updated := cur
			if p.raw.Language != nil && strings.TrimSpace(*p.raw.Language) != "" {
				updated.Language = p.link.Language
			}
			if anchorPtr := coalesceUpsertStrPtr(p.raw.AnchorText, p.raw.Label); anchorPtr != nil && strings.TrimSpace(*anchorPtr) != "" {
				updated.AnchorText = p.link.AnchorText
			}
			if targetPtr := coalesceUpsertStrPtr(p.raw.TargetURL, p.raw.URL); targetPtr != nil && strings.TrimSpace(*targetPtr) != "" {
				updated.TargetURL = p.link.TargetURL
			}
			if p.raw.Category != nil {
				updated.Category = p.link.Category
			}
			if p.raw.RecommendTier != nil {
				updated.RecommendTier = p.link.RecommendTier
			}
			if p.raw.Weight != nil {
				updated.Weight = p.link.Weight
			}
			if p.raw.Enabled != nil {
				updated.Enabled = p.link.Enabled
			}
			if p.raw.Remark != nil {
				updated.Remark = p.link.Remark
			}

			if updated.Language == cur.Language &&
				updated.AnchorText == cur.AnchorText &&
				updated.TargetURL == cur.TargetURL &&
				updated.Category == cur.Category &&
				updated.RecommendTier == cur.RecommendTier &&
				updated.Weight == cur.Weight &&
				updated.Enabled == cur.Enabled &&
				updated.Remark == cur.Remark {
				skippedCount++
				results = append(results, adminUpsertItemResult{
					Domain: p.hostKey,
					Action: "skipped",
					ID:     cur.ID,
					Weight: cur.Weight,
					Remark: cur.Remark,
					Reason: "unchanged",
				})
				continue
			}

			res := tx.Model(&SiteLink{}).Where("id = ? AND site_key = ? AND kind = ?", cur.ID, req.SiteKey, "external").
				Select("Language", "AnchorText", "TargetURL", "Category", "RecommendTier", "Weight", "Enabled", "Remark").
				Updates(&updated)
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected == 0 {
				return gorm.ErrRecordNotFound
			}
			var m RuntimeLinkMetadata
			err := tx.First(&m, "link_id = ?", cur.ID).Error
			if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
			eff := m.EffectiveDate
			if eff == "" {
				eff = p.effDate
			}
			src := m.SourceFile
			if src == "" {
				src = p.srcFile
			}
			if err := saveRuntimeLinkMetadata(tx, updated, eff, src, m.PHPID); err != nil {
				return err
			}
			if req.SiteKey == "default" {
				var snapshots []RuntimeExternalRecord
				if err := tx.Where("link_id = ?", cur.ID).Find(&snapshots).Error; err != nil {
					return err
				}
				for _, rec := range snapshots {
					if err := tx.Model(&RuntimeExternalRecord{}).Where("id = ?", rec.ID).Updates(map[string]any{
						"recommend_tier": updated.RecommendTier,
						"payload":        runtimePHPLinkJSON(updated, src, rec.ID),
					}).Error; err != nil {
						return err
					}
				}
			}
			if m.PHPID == 0 {
				needReindex = true
			}
			updatedCount++
			results = append(results, adminUpsertItemResult{
				Domain: p.hostKey,
				Action: "updated",
				ID:     cur.ID,
				Weight: updated.Weight,
				Remark: updated.Remark,
			})
		}

		if createdCount == 0 && updatedCount == 0 {
			return errAdminNoop
		}
		if req.SiteKey == "default" {
			for _, key := range createdBatchOrder {
				if err := appendRuntimeExternal(tx, createdBatches[key], key.date, key.source); err != nil {
					return err
				}
			}
		}
		if needReindex {
			if err := reindexRuntimeLinks(tx, req.SiteKey, "external", false); err != nil {
				return err
			}
		}
		return nil
	}) {
		return
	}

	adminOK(c, gin.H{
		"created":  createdCount,
		"updated":  updatedCount,
		"skipped":  skippedCount,
		"rejected": rejected,
		"results":  results,
	})
}
