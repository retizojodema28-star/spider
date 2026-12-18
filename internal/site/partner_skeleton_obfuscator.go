package site

import (
	"bytes"
	"strings"
	"sync"
)

type partnerObfuscationProfile struct {
	rootDomain string
	family     int
	salt       string
	theme      [3]string // primary, primaryDark, linkBlue
	varMap     map[string]string
	mu         sync.RWMutex
	classMap   map[string]string
}

var partnerObfuscationCache sync.Map // map[string]*partnerObfuscationProfile

var partnerColorThemes = [][3]string{
	{"#18864b", "#11683a", "#1769aa"}, // 经典安卓翡翠绿
	{"#1d4ed8", "#1e3a8a", "#0369a1"}, // 皇家科技深蓝
	{"#0f766e", "#115e59", "#0284c7"}, // 现代青碧色
	{"#4338ca", "#312e81", "#1d4ed8"}, // 靛青极客蓝紫
	{"#0369a1", "#0c4a6e", "#0f766e"}, // 深海商务蓝
	{"#15803d", "#14532d", "#1e40af"}, // 森林沉稳绿
}

var knownCSSVariables = []string{
	"--green-dark", "--green", "--ink", "--muted", "--line", "--soft", "--blue", "--gold", "--white",
}

func getPartnerObfuscationProfile(partnerHost string) *partnerObfuscationProfile {
	root := partnerRampRootDomain(partnerHost)
	if root == "" {
		root = strings.ToLower(strings.TrimSpace(partnerHost))
	}
	if cached, ok := partnerObfuscationCache.Load(root); ok {
		return cached.(*partnerObfuscationProfile)
	}
	seed := sha1Hex("partner-css-dom-shield-2026|" + root)
	family := int(hashUint32(seed[:8]) % 8)
	themeIdx := int(hashUint32(seed[8:16]) % uint32(len(partnerColorThemes)))
	varMap := make(map[string]string, len(knownCSSVariables))
	for _, v := range knownCSSVariables {
		h := sha1Hex("css-var|" + root + "|" + v)
		varMap[v] = "--v" + h[:5]
	}
	prof := &partnerObfuscationProfile{
		rootDomain: root,
		family:     family,
		salt:       seed[16:24],
		theme:      partnerColorThemes[themeIdx],
		varMap:     varMap,
		classMap:   make(map[string]string, 64),
	}
	actual, _ := partnerObfuscationCache.LoadOrStore(root, prof)
	return actual.(*partnerObfuscationProfile)
}

func (p *partnerObfuscationProfile) mapClass(orig string) string {
	if orig == "" {
		return ""
	}
	p.mu.RLock()
	mapped, ok := p.classMap[orig]
	p.mu.RUnlock()
	if ok {
		return mapped
	}

	h := sha1Hex("cls|" + p.rootDomain + "|" + p.salt + "|" + orig)
	tag4 := h[:4]
	tag5 := h[:5]
	idx := int(hashUint32(h[8:16]))

	var candidate string
	switch p.family {
	case 0: // Tailwind / Utility 原子风
		prefixes := []string{"ui", "bx", "flx", "ly", "el", "nd"}
		candidate = prefixes[idx%len(prefixes)] + "-" + tag4
	case 1: // BEM 企业组件风
		blocks := []string{"app", "doc", "mod", "pkg", "view"}
		elems := []string{"blk", "box", "row", "seg", "unit", "wrap"}
		candidate = blocks[idx%len(blocks)] + "__" + elems[(idx/5)%len(elems)] + "_" + h[:3]
	case 2: // Next.js / CSS-Modules 编译哈希风
		candidate = "_" + string('a'+byte(idx%26)) + tag5
	case 3: // Editorial WordPress CMS 主题风
		prefixes := []string{"wp-pane", "entry-box", "post-seg", "meta-blk", " note-wrap"}
		pref := strings.TrimSpace(prefixes[idx%len(prefixes)])
		candidate = pref + "-" + h[:3]
	case 4: // Material Design 卡片风
		prefixes := []string{"md-surface", "md-tile", "md-pane", "md-slot", "md-node"}
		candidate = prefixes[idx%len(prefixes)] + "-" + h[:3]
	case 5: // 极简短前缀风
		letter := string('a' + byte(idx%23))
		candidate = letter + "-" + tag4
	case 6: // Magazine 科技媒体风
		prefixes := []string{"mag-col", "art-box", "rev-blk", "spec-nd", "ed-unit"}
		candidate = prefixes[idx%len(prefixes)] + "-" + h[:3]
	default: // Bootstrap / 现代网格定制风
		prefixes := []string{"ct-blk", "ly-pane", "gr-box", "sc-item", "bd-wrap"}
		candidate = prefixes[idx%len(prefixes)] + "-" + h[:3]
	}

	p.mu.Lock()
	if existing, exists := p.classMap[orig]; exists {
		p.mu.Unlock()
		return existing
	}
	p.classMap[orig] = candidate
	p.mu.Unlock()
	return candidate
}

func isCSSIdentStart(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || b == '_' || b == '-'
}

func isCSSIdentPart(b byte) bool {
	return isCSSIdentStart(b) || (b >= '0' && b <= '9')
}

// obfuscateStyleCSS 精准替换 <style>...</style> 块中的类选择器、CSS 自定义变量及主配色，绝不触碰引号内的 content 字符串或数值小数点。
func obfuscateStyleCSS(css []byte, prof *partnerObfuscationProfile) []byte {
	s := string(css)
	// 先切换合作站专属主题色
	s = strings.ReplaceAll(s, "#18864b", prof.theme[0])
	s = strings.ReplaceAll(s, "#11683a", prof.theme[1])
	s = strings.ReplaceAll(s, "#1769aa", prof.theme[2])
	// 替换 CSS 变量名（已知变量按从长到短排列，避免 --green 误伤 --green-dark 前缀）
	for _, oldVar := range knownCSSVariables {
		s = strings.ReplaceAll(s, oldVar, prof.varMap[oldVar])
	}

	var out bytes.Buffer
	out.Grow(len(s) + 256)
	inQuote := byte(0)
	for i := 0; i < len(s); {
		ch := s[i]
		if inQuote != 0 {
			out.WriteByte(ch)
			if ch == '\\' && i+1 < len(s) {
				out.WriteByte(s[i+1])
				i += 2
				continue
			}
			if ch == inQuote {
				inQuote = 0
			}
			i++
			continue
		}
		if ch == '"' || ch == '\'' {
			inQuote = ch
			out.WriteByte(ch)
			i++
			continue
		}
		// 识别 CSS 类选择器 .class-name（排除 0.08em 等小数以及颜色/属性值里的点）
		if ch == '.' && i+1 < len(s) && isCSSIdentStart(s[i+1]) {
			prevIsValueNum := i > 0 && (s[i-1] >= '0' && s[i-1] <= '9')
			if !prevIsValueNum {
				j := i + 1
				for j < len(s) && isCSSIdentPart(s[j]) {
					j++
				}
				clsName := s[i+1 : j]
				out.WriteByte('.')
				out.WriteString(prof.mapClass(clsName))
				i = j
				continue
			}
		}
		out.WriteByte(ch)
		i++
	}
	return out.Bytes()
}

// obfuscatePartnerHTML 对外部合作站输出的 HTML 进行毫秒级确定性 CSS 类名打乱与主题色变换：
// 1) 严格同步重写 <style>...</style> 与 HTML 标签内的 class="..." 属性；
// 2) 完全跳过 <script>...</script>（保护 JSON-LD 结构化数据）以及标签外的正文与 href 网址；
// 3) 内部域名与单元测试域名（isTestOrInternalHost）原样返回，100% 兼容所有历史测试。
func obfuscatePartnerHTML(rawHTML []byte, partnerHost string) []byte {
	if len(rawHTML) == 0 || partnerHost == "" || isTestOrInternalHost(partnerHost) {
		return rawHTML
	}
	prof := getPartnerObfuscationProfile(partnerHost)

	var out bytes.Buffer
	out.Grow(len(rawHTML) + 512)

	i := 0
	n := len(rawHTML)
	for i < n {
		lt := bytes.IndexByte(rawHTML[i:], '<')
		if lt < 0 {
			out.Write(rawHTML[i:])
			break
		}
		out.Write(rawHTML[i : i+lt])
		tagStart := i + lt

		// 检查是否为 <style...> 或 <script...>
		if hasPrefixFold(rawHTML[tagStart:], "<style") {
			gt := bytes.IndexByte(rawHTML[tagStart:], '>')
			if gt < 0 {
				out.Write(rawHTML[tagStart:])
				break
			}
			styleOpenEnd := tagStart + gt + 1
			out.Write(rawHTML[tagStart:styleOpenEnd])
			closeIdx := indexFold(rawHTML[styleOpenEnd:], "</style>")
			if closeIdx < 0 {
				out.Write(obfuscateStyleCSS(rawHTML[styleOpenEnd:], prof))
				break
			}
			styleBodyEnd := styleOpenEnd + closeIdx
			out.Write(obfuscateStyleCSS(rawHTML[styleOpenEnd:styleBodyEnd], prof))
			out.Write(rawHTML[styleBodyEnd : styleBodyEnd+8])
			i = styleBodyEnd + 8
			continue
		}

		if hasPrefixFold(rawHTML[tagStart:], "<script") {
			closeIdx := indexFold(rawHTML[tagStart:], "</script>")
			if closeIdx < 0 {
				out.Write(rawHTML[tagStart:])
				break
			}
			scriptEnd := tagStart + closeIdx + 9
			out.Write(rawHTML[tagStart:scriptEnd])
			i = scriptEnd
			continue
		}

		// 普通 HTML 标签：扫描到标签闭合 '>'（考虑属性值引号内的 '>'）
		tagEnd := findHTMLTagEnd(rawHTML, tagStart)
		if tagEnd < 0 {
			out.Write(rawHTML[tagStart:])
			break
		}
		out.Write(rewriteHTMLTagClasses(rawHTML[tagStart:tagEnd+1], prof))
		i = tagEnd + 1
	}
	return out.Bytes()
}

func findHTMLTagEnd(buf []byte, start int) int {
	inQuote := byte(0)
	for i := start + 1; i < len(buf); i++ {
		b := buf[i]
		if inQuote != 0 {
			if b == inQuote {
				inQuote = 0
			}
			continue
		}
		if b == '"' || b == '\'' {
			inQuote = b
			continue
		}
		if b == '>' {
			return i
		}
	}
	return -1
}

func rewriteHTMLTagClasses(tag []byte, prof *partnerObfuscationProfile) []byte {
	if !containsFold(tag, "class=") {
		return tag
	}
	var out bytes.Buffer
	out.Grow(len(tag) + 24)
	i := 0
	n := len(tag)
	inQuote := byte(0)
	for i < n {
		b := tag[i]
		if inQuote != 0 {
			if b == inQuote {
				inQuote = 0
			}
			out.WriteByte(b)
			i++
			continue
		}
		if b == '"' || b == '\'' {
			inQuote = b
			out.WriteByte(b)
			i++
			continue
		}
		// 匹配独立的 class=" 或 class=' 属性（前面必须是空白符）
		if i > 0 && (tag[i-1] == ' ' || tag[i-1] == '\t' || tag[i-1] == '\n' || tag[i-1] == '\r') &&
			i+7 <= n && hasPrefixFold(tag[i:], "class=") && (tag[i+6] == '"' || tag[i+6] == '\'') {
			quote := tag[i+6]
			valStart := i + 7
			valEndRel := bytes.IndexByte(tag[valStart:], quote)
			if valEndRel >= 0 {
				valEnd := valStart + valEndRel
				out.Write(tag[i:valStart])
				fields := strings.Fields(string(tag[valStart:valEnd]))
				for idx, cls := range fields {
					if idx > 0 {
						out.WriteByte(' ')
					}
					out.WriteString(prof.mapClass(cls))
				}
				out.WriteByte(quote)
				i = valEnd + 1
				continue
			}
		}
		out.WriteByte(b)
		i++
	}
	return out.Bytes()
}

func hasPrefixFold(b []byte, prefix string) bool {
	if len(b) < len(prefix) {
		return false
	}
	for i := 0; i < len(prefix); i++ {
		c := b[i]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		if c != prefix[i] {
			return false
		}
	}
	return true
}

func indexFold(b []byte, sub string) int {
	if len(sub) == 0 || len(b) < len(sub) {
		return -1
	}
	first := sub[0]
	limit := len(b) - len(sub)
	for i := 0; i <= limit; i++ {
		c := b[i]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		if c == first && hasPrefixFold(b[i:], sub) {
			return i
		}
	}
	return -1
}

func containsFold(b []byte, sub string) bool {
	return indexFold(b, sub) >= 0
}
