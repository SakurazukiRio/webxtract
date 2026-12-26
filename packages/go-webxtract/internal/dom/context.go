// Package dom 构建带语义/噪声/可见性上下文标记的先序 HTML 节点树，
// 并将文档无损切分为 AtomicBlock 原子块。
package dom

import (
	"maps"
	"math"
	"regexp"
	"strings"
	"unicode"
)

// NonVisibleTags 列出子树不计入可见正文的 HTML 标签。
var NonVisibleTags = map[string]bool{
	"head": true, "script": true, "style": true, "noscript": true,
	"template": true, "svg": true, "canvas": true, "iframe": true,
	"marquee": true, "select": true, "textarea": true,
}

// BlockTags 列出构成块级边界的 HTML 元素。
var BlockTags = map[string]bool{
	"address": true, "article": true, "aside": true, "blockquote": true,
	"body": true, "caption": true, "dd": true, "details": true,
	"dialog": true, "div": true, "dl": true, "dt": true, "fieldset": true,
	"figcaption": true, "figure": true, "footer": true, "form": true,
	"h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true,
	"header": true, "hgroup": true, "hr": true, "li": true, "main": true,
	"nav": true, "ol": true, "p": true, "pre": true, "section": true,
	"summary": true, "table": true, "tbody": true, "td": true, "tfoot": true,
	"th": true, "thead": true, "tr": true, "ul": true,
}

// AtomicStopTags 列出始终作为独立原子块输出的标签。
var AtomicStopTags = map[string]bool{
	"pre": true, "h1": true, "h2": true, "h3": true,
	"h4": true, "h5": true, "h6": true, "figcaption": true,
}

// LayoutTableMarkers 列出将包含它们的外层表格识别为布局壳的标签。
var LayoutTableMarkers = map[string]bool{
	"article": true, "main": true, "h1": true, "nav": true,
}

// HeadingTags 列出 h1..h6 标题标签。
var HeadingTags = map[string]bool{
	"h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true,
}

// CodeTags 列出内联与块级代码元素。
var CodeTags = map[string]bool{
	"code": true, "pre": true, "kbd": true, "samp": true,
}

var readableParaBlocks = map[string]bool{
	"address": true, "article": true, "aside": true, "blockquote": true,
	"caption": true, "dd": true, "details": true, "dialog": true, "div": true,
	"dl": true, "dt": true, "fieldset": true, "figcaption": true, "figure": true,
	"footer": true, "form": true, "h1": true, "h2": true, "h3": true, "h4": true,
	"h5": true, "h6": true, "header": true, "hgroup": true, "hr": true,
	"main": true, "nav": true, "ol": true, "p": true, "pre": true,
	"section": true, "summary": true, "table": true, "ul": true,
}

var indexedTags = map[string]bool{
	"head": true, "body": true, "title": true, "meta": true, "link": true,
	"script": true, "h1": true, "article": true, "main": true, "time": true,
	"button": true, "select": true, "input": true, "table": true, "img": true,
}

var (
	wsRe              = regexp.MustCompile(`\s+`)
	camel1Re          = regexp.MustCompile(`([A-Z]+)([A-Z][a-z])`)
	camel2Re          = regexp.MustCompile(`([a-z0-9])([A-Z])`)
	nonAlnumRe        = regexp.MustCompile(`[^a-zA-Z0-9]+`)
	hiddenStyleRe     = regexp.MustCompile(`(?i)(?:^|;)\s*(?:display\s*:\s*none|visibility\s*:\s*hidden)\s*(?:!important)?\s*(?:;|$)`)
	srOnlyClassRe     = regexp.MustCompile(`(?i)(?:^|\s)(?:sr[-_]?only|visually[-_]?hidden|screen[-_]?reader[-_]?(?:text|only)|a11y[-_]?hidden|u-visually-hidden|offscreen)(?:\s|$)`)
	chromeCombinedRe  = regexp.MustCompile(`\b(backdrop|breadcrumbs?|comments?|consent|cookies?|cookiebanner|drawer|footer|lightbox|menu|modal|newsletter|overlay|pagination|popup|promo|recommend(?:ation|ations|ed)?|related|share|sidebar|social|subscribe|toast)\b`)
	heroOverlayRe     = regexp.MustCompile(`\b(?:image|hero)\s+overlay\b`)
	sidebarLayoutRe   = regexp.MustCompile(`\b(?:(?:with|has|and|no)\s+sidebar|sidebar\s+(?:enabled|layout|wrapper|grid))\b`)
	cjkRangeRe        = regexp.MustCompile(`[\x{2E80}-\x{9FFF}\x{F900}-\x{FAFF}\x{FE30}-\x{FE4F}\x{FF00}-\x{FFEF}]`)
	extAuthorRe       = regexp.MustCompile(`\b(?:authors?|contributors?|writer)\b`)
	extBylineRe       = regexp.MustCompile(`\b(?:byline|by\s+line)\b`)
	extDateRe         = regexp.MustCompile(`\b(?:date|dateline|timestamp|posted\s+on|last\s+edited)\b`)
	extPublishRe      = regexp.MustCompile(`\b(?:publish(?:ed|ing)?|pub\s*date|date\s*published)\b`)
	extTimeRe         = regexp.MustCompile(`\b(?:time|datetime)\b`)
	extHeadlineRe     = regexp.MustCompile(`\bheadline\b`)
	extTitleRe        = regexp.MustCompile(`\btitle\b`)
	extEntryContentRe = regexp.MustCompile(`\bentry\s+content\b`)
	extPostContentRe  = regexp.MustCompile(`\b(?:post\s+content|post\s+body|blog\s+content|blog\s+body)\b`)
	extArticleBodyRe  = regexp.MustCompile(`\b(?:article\s+body|article\s+content|story\s+body|main\s+content|markdown\s+body|prose)\b`)
	precedesStatusRe  = regexp.MustCompile(`status\s+$`)
	precedesReadRe    = regexp.MustCompile(`read(?:ing)?\s+$`)
)

var chromeCanonical = map[string]string{
	"backdrop": "backdrop", "breadcrumb": "breadcrumb", "breadcrumbs": "breadcrumb",
	"comment": "comment", "comments": "comment", "consent": "consent",
	"cookiebanner": "cookie", "cookie": "cookie", "cookies": "cookie",
	"drawer": "drawer", "footer": "footer", "lightbox": "lightbox",
	"menu": "menu", "modal": "modal", "newsletter": "newsletter",
	"overlay": "overlay", "pagination": "pagination", "popup": "popup",
	"promo": "promo", "recommend": "recommend", "recommendation": "recommend",
	"recommendations": "recommend", "recommended": "recommend",
	"related": "related", "share": "share", "sidebar": "sidebar",
	"social": "social", "subscribe": "subscribe", "toast": "toast",
}

var slugStopwords = map[string]bool{
	"a": true, "an": true, "and": true, "are": true, "as": true, "at": true,
	"be": true, "by": true, "for": true, "from": true, "how": true, "in": true,
	"into": true, "is": true, "it": true, "of": true, "on": true, "or": true,
	"our": true, "that": true, "the": true, "this": true, "to": true, "we": true,
	"what": true, "when": true, "where": true, "who": true, "why": true,
	"with": true, "you": true, "your": true,
}

// NodeContext 保存沿 DOM 树继承的语义、可见性与 class/id 提示标记。
type NodeContext struct {
	InNav                bool
	InFooter             bool
	InAside              bool
	InHeader             bool
	InMain               bool
	InArticle            bool
	InForm               bool
	InCode               bool
	InButton             bool
	IsHidden             bool
	IsSrOnly             bool
	ChromeClassFlags     map[string]bool
	ExtractionClassFlags map[string]bool
}

// HasChrome 判断是否存在指定的规范化噪声标记（如 comment、sidebar、footer）。
func (c *NodeContext) HasChrome(flag string) bool {
	return c != nil && c.ChromeClassFlags[flag]
}

// HasExtraction 判断是否存在指定的抽取提示标记（如 author、byline、publish）。
func (c *NodeContext) HasExtraction(flag string) bool {
	return c != nil && c.ExtractionClassFlags[flag]
}

var defaultCtx = &NodeContext{}

// WordCount 与 JS html-tree.js wordCount() 保持一致，在无分词词典时
// 将汉字按 ceil(han / 2) 估算词数，加上按空白切分的非汉字词数。
func WordCount(s string) int {
	total := 0
	inWord := false
	han := 0
	for _, r := range s {
		if r >= 0x3400 && r <= 0x9fff {
			han++
			inWord = false
			continue
		}
		isSpace := r == ' ' || (r >= '\t' && r <= '\r') || (r >= 160 && unicode.IsSpace(r))
		if !inWord && !isSpace {
			total++
		}
		inWord = !isSpace
	}
	return total + int(math.Ceil(float64(han)/2.0))
}

// NeedsInlineSpace 与 html-tree.js needsInlineSpace() 保持一致，
// 判断两个相邻文本片段之间是否需要补空格（中日韩字符与标点边界不补）。
func NeedsInlineSpace(prev, next rune) bool {
	if strings.ContainsRune(",.;:!?)]}", next) || strings.ContainsRune("([{", prev) {
		return false
	}
	if isCJK(prev) || isCJK(next) {
		return false
	}
	return true
}

func isCJK(r rune) bool {
	return (r >= 0x2E80 && r <= 0x9FFF) ||
		(r >= 0xF900 && r <= 0xFAFF) ||
		(r >= 0xFE30 && r <= 0xFE4F) ||
		(r >= 0xFF00 && r <= 0xFFEF)
}

func collapseSpaces(s string) string {
	// 快速路径：无连续空格或非 ' ' 空白字符时原样返回（零分配）。
	need := false
	prevSpace := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == ' ' {
			if prevSpace {
				need = true
				break
			}
			prevSpace = true
			continue
		}
		if c == '\t' || c == '\n' || c == '\r' || c == '\f' || c == '\v' || c >= 0x80 {
			need = true
			break
		}
		prevSpace = false
	}
	if !need {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	inWS := false
	for _, r := range s {
		if r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '\f' || r == '\v' || (r >= 0x80 && unicode.IsSpace(r)) {
			if !inWS {
				b.WriteByte(' ')
				inWS = true
			}
			continue
		}
		b.WriteRune(r)
		inWS = false
	}
	return b.String()
}

func normalizeTokens(raw string) string {
	if raw == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(raw) + 4)
	prevType := 0 // 0=sep, 1=lower/digit, 2=upper
	lastSpace := true
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		if c >= 'a' && c <= 'z' || c >= '0' && c <= '9' {
			b.WriteByte(c)
			prevType = 1
			lastSpace = false
		} else if c >= 'A' && c <= 'Z' {
			nextIsLower := i+1 < len(raw) && raw[i+1] >= 'a' && raw[i+1] <= 'z'
			if !lastSpace && (prevType == 1 || (prevType == 2 && nextIsLower)) {
				b.WriteByte(' ')
			}
			b.WriteByte(c + 32)
			prevType = 2
			lastSpace = false
		} else {
			if !lastSpace && b.Len() > 0 {
				b.WriteByte(' ')
				lastSpace = true
			}
			prevType = 0
		}
	}
	res := b.String()
	return strings.TrimRight(res, " ")
}

func shouldUseIDForChrome(tag, rawID string) bool {
	if rawID == "" || HeadingTags[tag] || tag == "article" {
		return false
	}
	if tag == "section" {
		norm := normalizeTokens(rawID)
		if norm == "" {
			return false
		}
		count := 0
		hasStop := false
		for i := 0; i < len(norm); {
			for i < len(norm) && norm[i] == ' ' {
				i++
			}
			if i >= len(norm) {
				break
			}
			j := i
			for j < len(norm) && norm[j] != ' ' {
				j++
			}
			count++
			if slugStopwords[norm[i:j]] {
				hasStop = true
			}
			i = j
		}
		if count >= 4 || (count >= 3 && hasStop) {
			return false
		}
	}
	return true
}

func extractChromeFlags(norm string, inCode bool) map[string]bool {
	if norm == "" {
		return nil
	}
	var out map[string]bool
	checkedOverlay, skipOverlay := false, false
	checkedSidebar, skipSidebar := false, false
	for i := 0; i < len(norm); {
		for i < len(norm) && norm[i] == ' ' {
			i++
		}
		if i >= len(norm) {
			break
		}
		j := i
		for j < len(norm) && norm[j] != ' ' {
			j++
		}
		flag, ok := chromeCanonical[norm[i:j]]
		i = j
		if !ok {
			continue
		}
		if flag == "comment" && inCode {
			continue
		}
		if flag == "overlay" {
			if !checkedOverlay {
				skipOverlay = heroOverlayRe.MatchString(norm)
				checkedOverlay = true
			}
			if skipOverlay {
				continue
			}
		} else if flag == "sidebar" {
			if !checkedSidebar {
				skipSidebar = sidebarLayoutRe.MatchString(norm)
				checkedSidebar = true
			}
			if skipSidebar {
				continue
			}
		}
		if out == nil {
			out = make(map[string]bool)
		}
		out[flag] = true
	}
	return out
}

func extractExtractionFlags(norm string) map[string]bool {
	if norm == "" {
		return nil
	}
	var out map[string]bool
	add := func(flag string) {
		if out == nil {
			out = make(map[string]bool)
		}
		out[flag] = true
	}
	prev := ""
	for i := 0; i < len(norm); {
		for i < len(norm) && norm[i] == ' ' {
			i++
		}
		if i >= len(norm) {
			break
		}
		j := i
		for j < len(norm) && norm[j] != ' ' {
			j++
		}
		tok := norm[i:j]
		nextStart := j
		for nextStart < len(norm) && norm[nextStart] == ' ' {
			nextStart++
		}
		nextEnd := nextStart
		for nextEnd < len(norm) && norm[nextEnd] != ' ' {
			nextEnd++
		}
		next := norm[nextStart:nextEnd]

		switch tok {
		case "author", "authors", "contributor", "contributors", "writer":
			add("author")
		case "byline":
			add("byline")
		case "by":
			if next == "line" {
				add("byline")
			}
		case "date", "dateline", "timestamp":
			add("date")
		case "posted":
			if next == "on" {
				add("date")
			}
		case "last":
			if next == "edited" {
				add("date")
			}
		case "publish", "published", "publishing", "pubdate":
			if prev != "status" {
				add("publish")
			}
		case "pub":
			if next == "date" && prev != "status" {
				add("publish")
			}
		case "time", "datetime":
			if prev != "read" && prev != "reading" {
				add("time")
			}
		case "headline":
			add("headline")
		case "title":
			add("title")
		case "entry":
			if next == "content" {
				add("entry-content")
			}
		case "post", "blog":
			if next == "content" || next == "body" {
				add("post-content")
			}
		case "prose":
			add("article-body")
		case "article", "story":
			if next == "body" || next == "content" {
				add("article-body")
			}
		case "main", "markdown":
			if (tok == "main" && next == "content") || (tok == "markdown" && next == "body") {
				add("article-body")
			}
		}
		prev = tok
		i = j
	}
	return out
}

// matchNotPrecededBy 用于替代 JS 负向后顾断言，以兼容 Go RE2 正则引擎。
func matchNotPrecededBy(expr *regexp.Regexp, s string, prefix *regexp.Regexp) bool {
	locs := expr.FindAllStringIndex(s, -1)
	for _, loc := range locs {
		if !prefix.MatchString(s[:loc[0]]) {
			return true
		}
	}
	return false
}

func unionFlagSets(a, b map[string]bool) map[string]bool {
	if len(b) == 0 {
		return a
	}
	if len(a) == 0 {
		return b
	}
	allIn := true
	for k := range b {
		if !a[k] {
			allIn = false
			break
		}
	}
	if allIn {
		return a
	}
	out := make(map[string]bool, len(a)+len(b))
	maps.Copy(out, a)
	maps.Copy(out, b)
	return out
}

func intersectFlagSets(a, b map[string]bool) map[string]bool {
	if len(a) == 0 || len(b) == 0 {
		return nil
	}
	var out map[string]bool
	for k := range a {
		if b[k] {
			if out == nil {
				out = make(map[string]bool)
			}
			out[k] = true
		}
	}
	return out
}

func computeElementContext(tag string, attrs map[string]string, parent *NodeContext) *NodeContext {
	inNav := parent.InNav || tag == "nav"
	inFooter := parent.InFooter || tag == "footer"
	inAside := parent.InAside || tag == "aside"
	inHeader := parent.InHeader || tag == "header"
	inMain := parent.InMain || tag == "main"
	inArticle := parent.InArticle || tag == "article"
	inForm := parent.InForm || tag == "form"
	inCode := parent.InCode || CodeTags[tag]
	inButton := parent.InButton || tag == "button"
	isHidden := parent.IsHidden
	isSrOnly := parent.IsSrOnly

	chrome := parent.ChromeClassFlags
	ext := parent.ExtractionClassFlags
	if tag == "time" && !ext["time"] {
		ext = unionFlagSets(ext, map[string]bool{"time": true})
	}

	if role := strings.ToLower(strings.TrimSpace(attrs["role"])); role != "" {
		switch role {
		case "navigation":
			inNav = true
		case "banner":
			inHeader = true
		case "contentinfo":
			inFooter = true
		case "complementary":
			inAside = true
		case "main":
			inMain = true
		case "article":
			inArticle = true
		case "button":
			inButton = true
		case "search":
			inForm = true
		}
	}

	if hasOwnHidingAttrs(attrs) {
		isHidden = true
	}

	rawClass := attrs["class"]
	rawID := attrs["id"]
	if rawClass != "" && srOnlyClassRe.MatchString(rawClass) {
		isSrOnly = true
		isHidden = true
	}

	if rawClass != "" {
		norm := normalizeTokens(rawClass)
		if norm != "" {
			chrome = unionFlagSets(chrome, extractChromeFlags(norm, inCode))
			ext = unionFlagSets(ext, extractExtractionFlags(norm))
		}
	}
	if shouldUseIDForChrome(tag, rawID) {
		norm := normalizeTokens(rawID)
		if norm != "" {
			chrome = unionFlagSets(chrome, extractChromeFlags(norm, inCode))
			ext = unionFlagSets(ext, extractExtractionFlags(norm))
		}
	}
	if testID := attrs["data-testid"]; testID != "" {
		norm := normalizeTokens(testID)
		if norm != "" {
			ext = unionFlagSets(ext, extractExtractionFlags(norm))
		}
	}
	if itemprop := strings.ToLower(strings.TrimSpace(attrs["itemprop"])); itemprop == "author" || itemprop == "creator" {
		ext = unionFlagSets(ext, map[string]bool{"author": true})
	}
	if rel := strings.ToLower(strings.TrimSpace(attrs["rel"])); rel == "author" {
		ext = unionFlagSets(ext, map[string]bool{"author": true})
	}

	if inNav == parent.InNav && inFooter == parent.InFooter &&
		inAside == parent.InAside && inHeader == parent.InHeader &&
		inMain == parent.InMain && inArticle == parent.InArticle &&
		inForm == parent.InForm && inCode == parent.InCode &&
		inButton == parent.InButton && isHidden == parent.IsHidden &&
		isSrOnly == parent.IsSrOnly &&
		len(chrome) == len(parent.ChromeClassFlags) &&
		len(ext) == len(parent.ExtractionClassFlags) {
		return parent
	}

	return &NodeContext{
		InNav:                inNav,
		InFooter:             inFooter,
		InAside:              inAside,
		InHeader:             inHeader,
		InMain:               inMain,
		InArticle:            inArticle,
		InForm:               inForm,
		InCode:               inCode,
		InButton:             inButton,
		IsHidden:             isHidden,
		IsSrOnly:             isSrOnly,
		ChromeClassFlags:     chrome,
		ExtractionClassFlags: ext,
	}
}

func hasOwnHidingAttrs(attrs map[string]string) bool {
	if _, ok := attrs["hidden"]; ok {
		return true
	}
	if strings.EqualFold(strings.TrimSpace(attrs["aria-hidden"]), "true") {
		return true
	}
	if style := attrs["style"]; style != "" && hiddenStyleRe.MatchString(style) {
		return true
	}
	return false
}
