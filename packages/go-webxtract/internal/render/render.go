// Package render 负责将选中的 DOM 正文子树转换为清洗 HTML、Markdown 及结构化媒体/页面元数据，
// 全程无任何外部运行时依赖。
package render

import (
	"encoding/json"
	neturl "net/url"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/SakurazukiRio/webxtract/packages/go-webxtract/internal/dom"
	"github.com/SakurazukiRio/webxtract/packages/go-webxtract/internal/meta"
)

// Image 描述提取出的图片信息（含补全后的绝对 src 与 alt 文本）。
type Image struct {
	Src string `json:"src"`
	Alt string `json:"alt"`
}

// Embed 描述提取出的内嵌媒体 iframe/video 链接。
type Embed struct {
	Src string `json:"src"`
}

// CodeBlock 描述提取出的围栏代码块。
type CodeBlock struct {
	Language string `json:"language"`
	Code     string `json:"code"`
}

// Equation 描述提取出的数学公式结构。
type Equation struct {
	Latex   string `json:"latex"`
	Display bool   `json:"display"`
}

// Chart 描述提取出的图表标签元数据。
type Chart struct {
	Title  string   `json:"title"`
	Axes   []string `json:"axes"`
	Series []string `json:"series"`
	Points []string `json:"points"`
}

// Footnote 描述提取出的脚注条目。
type Footnote struct {
	Number   int    `json:"number"`
	Text     string `json:"text"`
	Markdown string `json:"markdown"`
}

// MetaTag 与 JS 富结果中的 metaTags 元素结构保持一致。
type MetaTag struct {
	Name     *string `json:"name"`
	Property *string `json:"property"`
	Content  string  `json:"content"`
}

// RichOutput 汇总清洗后的 HTML、Markdown 及从文章区域抽取的结构化元数据。
type RichOutput struct {
	HTML          string
	Markdown      string
	BodyText      string
	Site          string
	Domain        string
	Description   string
	Language      string
	Favicon       string
	WordCount     int
	ExtractorType string
	Image         *string
	Images        []Image
	Embeds        []Embed
	CodeBlocks    []CodeBlock
	Equations     []Equation
	Charts        []Chart
	Footnotes     []Footnote
	MetaTags      []MetaTag
}

// DocOptions 承载单次富渲染所需的上下文参数与输出开关。
type DocOptions struct {
	Root         *dom.Node
	URL          string
	Meta         *meta.Metadata
	Schema       []any
	Blocks       []dom.Block
	BodyBlockIDs []int
	IsArticle    bool
	Title        string
	Authors      []string
	PublishedAt  string
	PublishedRaw string
	FallbackBody string
	WantHTML     bool
	WantMarkdown bool
	Main         *dom.Node
	Bounds       map[*dom.Node]bool
	Notes        *NoteSet
}

var (
	unsafeSchemeR     = regexp.MustCompile(`(?i)^\s*(?:javascript|vbscript|data):`)
	ignoredTagRe      = regexp.MustCompile(`^(?:head|meta|title|script|style|template|canvas|form|input|select|textarea|marquee|button|nav|footer|object|embed|iframe|audio|video)$`)
	ignoredClassRe    = regexp.MustCompile(`(?i)(?:^|\s)(?:mw-editsection|ad-unit|display-ad|blog-metadata|story-list|button-wrapper|footnotes-footer|footnotes-heading|dateline|jumpto|gutter|sidenote|gmail_quote|gmail_signature|a6S|ltx_note_outer|top-comment|timezone-widget|frontMatter|backlinks|css-newsletter|articleList\S*|comments-widget)(?:\s|$)`)
	ignoredIDRe       = regexp.MustCompile(`(?:^|[-_])(?:sidebar|footer|feedback-widget|toc-header)$`)
	ignoredRoleRe     = regexp.MustCompile(`^(?:tooltip|navigation|banner|contentinfo|dialog|toolbar|listbox)$`)
	ignoredNoiseRe    = regexp.MustCompile(`(?:^|\s)(?:related-posts?|related-stories|recommended-footer|sidebar|breadcrumbs?|post-meta|post[-_]tags|share[-_]?(?:buttons?|bar|wrapper)|social[-_](?:share|bar)|comments?[-_]link|site-header|nocontent|post-header|post-footer|comments-area|post-navigation|cookie-banner|newsletter-signup|subscription-widget|subscribe-form|byline)(?:\s|$)`)
	ignoredHideClsRe  = regexp.MustCompile(`(?:^|\s)(?:hidden|sr-only|visually-hidden|screen-reader-text|sidenote|line-numbers|skip-link)(?:\s|$)`)
	ignoredHideStyRe  = regexp.MustCompile(`(?i)(?:^|;)\s*(?:display\s*:\s*none|visibility\s*:\s*hidden)\s*(?:!important)?\s*(?:;|$)`)
	ignoredRespClRe   = regexp.MustCompile(`\b(?:sm|md|lg|xl):(?:block|inline|flex|grid|table)(?:\s|$)`)
	ignoredMobHideRe  = regexp.MustCompile(`(?:^|\s)(?:md|lg|xl):hidden(?:\s|$)`)
	ignoredSmShowRe   = regexp.MustCompile(`(?:^|\s)hidden\s.*sm:(?:flex|block|grid)`)
	ignoredRelSecRe   = regexp.MustCompile(`(?i)^\s*(?:related (?:posts|articles)|more stories)`)
	ignoredDigestRe   = regexp.MustCompile(`^(?:digestPostEmbed-|infobox\b)`)
	picPlaceholderRe  = regexp.MustCompile(`/max/\d{1,2}/.*\?q=\d+|/cleardot\.gif`)
	picBadClsRe       = regexp.MustCompile(`(?i)avatar|emoji|tracking-pixel`)
	picParentBadClsRe = regexp.MustCompile(`(?i)(?:^|[\s_-])(?:avatar|emoji|badge|tracking-pixel)(?:$|[\s_-])`)
	picBadPathRe      = regexp.MustCompile(`(?i)/(?:badges?|emojis?)/`)
	picStyleWidthRe   = regexp.MustCompile(`(?i)\bwidth\s*:\s*(\d+)\s*px`)
	picStyleHeightRe  = regexp.MustCompile(`(?i)\bheight\s*:\s*(\d+)\s*px`)
	picCDNWidthRe     = regexp.MustCompile(`(?i)(?:width[=:/]|[/,?&]w[_:=])(\d+)`)
	picLatexAltRe     = regexp.MustCompile(`\\[a-zA-Z]+`)
	userProfileHrefRe = regexp.MustCompile(`(?i)/(?:users?|authors?|members?|profiles?)/|/@`)
	creditPrePrefixRe = regexp.MustCompile(`^(?:圖片來自|圖片來源|图片来源)\s*[：:]`)
	imgKeyTrimRe      = regexp.MustCompile(`(?i)(?:-\d+x\d+|-(?:small|medium|large))?(?:\.(?:webp|jpe?g|png|avif))(?:\?.*)?$`)
	spanRichKeepRe    = regexp.MustCompile(`^(?:img|pre|math|sup|iframe|code|table)$`)
	spanSkipTagRe     = regexp.MustCompile(`^(?:p|li|div|span|h[1-6]|a|dd|dt|section|address|header)$`)
	spanKeepClsRe     = regexp.MustCompile(`^(?:caption|callout-title|callout-indicator|heading|heading-anchor)$`)
	spanAdjTagRe      = regexp.MustCompile(`^(?:img|picture|figure|pre|math|mjx-container|iframe)$`)
	bbCodeRe          = regexp.MustCompile(`(?i)\[url="?([^"\]]+)"?\]([^\[]*)\[/url\]|\[previewyoutube="?([\w-]+)[^\]]*\]|\[/?[\w*]+(?:=[^\]]*)?\]`)
	calloutKindRe     = regexp.MustCompile(`(?i)\b(?:callout-|alert-|admonition\s+)(info|warning|danger|success|tip|note|caution|important|error)\b`)
	calloutTitleRe    = regexp.MustCompile(`(?:^|\s)(?:admonition|callout)-title(?:\s|$)`)
	calloutAnyHdrRe   = regexp.MustCompile(`alert-heading|alert-title|admonition-title|callout-title`)
	minReadRe         = regexp.MustCompile(`(?i)^\d+\s*min(?:ute)?s?\s+read$`)
	postedByRe        = regexp.MustCompile(`(?i)^(?:posted|written|published) by `)
	relatedHdrRe      = regexp.MustCompile(`(?i)^related (?:articles|stories|posts)$`)
	weekDateRe        = regexp.MustCompile(`^(?:Monday|Tuesday|Wednesday|Thursday|Friday|Saturday|Sunday), [A-Z][a-z]+ \d{1,2}, \d{4}$`)
	likesSharesRe     = regexp.MustCompile(`(?i)^\s*(?:Pinned|\d+ (?:Likes|Shares))\s*$`)
	likesLinkRe       = regexp.MustCompile(`(?i)^\s*\d+ (?:Likes|Shares)\s*$`)
	metaDateClsRe     = regexp.MustCompile(`^(?:meta|date)$`)
	metaDateStartRe   = regexp.MustCompile(`(?i)^\s*(?:[A-Z][a-z]+ \d|[0-9])`)
	permAnchorClsRe   = regexp.MustCompile(`(?i)(?:^|\s)(?:permalink-widget|headerlink|heading-anchor|footnote-definition-label|upper-deck|breadcrumb|date-label|mw-cite-backlink)(?:\s|$)`)
	tailStopRe        = regexp.MustCompile(`(?i)^(?:related articles|see also)$`)
	headingTrailSymR  = regexp.MustCompile(`[¶#🔗]+$`)
	titleSuffixRe     = regexp.MustCompile(`^\s+([-–—|/·])\s+(.+)$`)
	genericTitleRe    = regexp.MustCompile(`(?i)^(?:chatgpt|untitled)$|footnote-definition`)
	ytEmbedPathRe     = regexp.MustCompile(`^/embed/([\w-]+)`)
	ytHostRe          = regexp.MustCompile(`(^|\.)youtube(?:-nocookie)?\.com$`)
	socialHostRe      = regexp.MustCompile(`(^|\.)(?:x\.com|twitter\.com|vimeo\.com)$`)
	ltxEqGroupRe      = regexp.MustCompile(`\bltx_equation(?:group)?\b`)
	ltxEqTableRe      = regexp.MustCompile(`\bltx_(?:equation|equationgroup|eqn_table)\b`)
	pdfLinkLabelRe    = regexp.MustCompile(`(?i)^(?:(?:view|download|full text) )?pdf(?: version)?$`)
	pdfHrefRe         = regexp.MustCompile(`(?i)\.pdf(?:$|[?#])`)
	fnTrailCleanupRe  = regexp.MustCompile(`(?i)(?:\s*(?:---|#{1,6} (?:Footnotes|Notes|Endnotes)))+\s*$`)
	fnTrailPlainRe    = regexp.MustCompile(`(?i)\n\s*(?:Footnotes|Notes|Endnotes)\s*$`)
	mdTrailHdrRe      = regexp.MustCompile(`(?:\n\s*(?:---|#{1,6} [^\n]+))+\s*$`)
	mdDupHRRe         = regexp.MustCompile(`\n\s*---\s*\n\s*---\s*\n`)
	mdOrdLeadRe       = regexp.MustCompile(`^(\d+)\. `)
	liMultiBlankRe    = regexp.MustCompile(`(?m) *\n(?:[ \t]*\n)+`)
	liNextListRe      = regexp.MustCompile(`^(?: *[-*] | *\d+\. )`)
	boldSpanStyleRe   = regexp.MustCompile(`(?i)font-weight:\s*(?:bold|[6-9]00)\b`)
	cjkLinkRe         = regexp.MustCompile(`[\p{Han}\p{Hiragana}\p{Katakana}]`)
	angleTagMDRe      = regexp.MustCompile(`(?i)&lt;([a-z][\w-]*)&gt;`)
	mdImgLinkRe       = regexp.MustCompile(`(?m)^(!\[.*?\]\([^\n]+?\))$`)
	mdHeadingLinkRe   = regexp.MustCompile(`(?m)^(#{1,6}) (.+)$`)
	feedCommentClsRe  = regexp.MustCompile(`\bfeedCommentBody-`)
	imageGridClsRe    = regexp.MustCompile(`\bimageGrid-`)
	mediaThumbClsRe   = regexp.MustCompile(`\bmedia-gallery__item-thumbnail\b`)
)

// ResolveURL 基于 baseURL 补全相对链接，并拦截 javascript:/vbscript:/data: 危险协议。
func ResolveURL(raw, baseURL string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || unsafeSchemeR.MatchString(trimmed) {
		return ""
	}
	parsed, err := neturl.Parse(trimmed)
	if err != nil {
		return ""
	}
	if baseURL != "" {
		if base, berr := neturl.Parse(baseURL); berr == nil {
			parsed = base.ResolveReference(parsed)
		}
	}
	res := parsed.String()
	if unsafeSchemeR.MatchString(res) {
		return ""
	}
	return res
}

func ignored(n *dom.Node) bool {
	if n == nil {
		return true
	}
	t, a, c := n.Tag, n.Attrs, cls(n)
	if ignoredTag(t) {
		return true
	}
	if t == "ul" && strings.EqualFold(a["aria-label"], "tags") {
		ks := kids(n)
		if len(ks) > 0 && slices.IndexFunc(ks, func(v *dom.Node) bool {
			return findNode(v, func(q *dom.Node) bool { return q.Tag == "a" || q.Tag == "button" }) == nil
		}) < 0 {
			return true
		}
	}
	if t == "table" && (a["id"] == "toc" || n.HasClass("toc")) &&
		findNode(n, func(q *dom.Node) bool { return q.Tag == "a" && strings.HasPrefix(q.Attrs["href"], "#") }) != nil {
		return true
	}
	if c != "" && ignoredDigestRe.MatchString(c) {
		return true
	}
	if t == "div" && strings.Contains(c, "sm:hidden") && n.Parent != nil &&
		slices.ContainsFunc(kids(n.Parent), func(v *dom.Node) bool { return ignoredSmShowRe.MatchString(cls(v)) }) &&
		findNode(n, func(q *dom.Node) bool { return q.Tag == "svg" }) != nil {
		return true
	}
	if c != "" && ignoredMobHideRe.MatchString(c) {
		return true
	}
	_, hasHidden := a["hidden"]
	if (t == "p" || t == "table" || (t == "div" && findNode(n, func(q *dom.Node) bool { return q.Tag == "table" || q.Tag == "svg" }) != nil)) &&
		strings.Contains(c, "hidden") && ignoredRespClRe.MatchString(c) && !hasHidden && !strings.Contains(a["style"], "display:none") {
		return false
	}
	if a["role"] == "status" && a["aria-hidden"] == "true" {
		return true
	}
	if (a["role"] != "" && ignoredRoleRe.MatchString(a["role"])) ||
		(c != "" && ignoredClassRe.MatchString(c)) ||
		(a["id"] != "" && ignoredIDRe.MatchString(a["id"])) {
		return true
	}
	if t == "section" {
		if ignoredRelSecRe.MatchString(NormWS(nodeText(n))) {
			return true
		}
		if findNode(n, func(q *dom.Node) bool { return dom.HeadingTags[q.Tag] }) == nil {
			linkPs := 0
			for _, q := range kids(n) {
				if q.Tag == "p" && findNode(q, func(x *dom.Node) bool { return x.Tag == "a" }) != nil {
					linkPs++
				}
			}
			if linkPs >= 3 && len([]rune(NormWS(nodeText(n)))) < 240 {
				return true
			}
		}
	}
	if t == "ul" {
		ks := kids(n)
		if len(ks) >= 4 {
			allExtShort := true
			for _, li := range ks {
				if li.Tag != "li" || findNode(li, func(q *dom.Node) bool {
					return q.Tag == "a" && (strings.HasPrefix(q.Attrs["href"], "http:") || strings.HasPrefix(q.Attrs["href"], "https:"))
				}) == nil || len([]rune(nodeText(li))) >= 85 {
					allExtShort = false
					break
				}
			}
			if allExtShort {
				return true
			}
		}
	}
	if ctrlReactIDRe.MatchString(a["id"]) || strings.Contains(strings.ToLower(c), "footnote") || strings.Contains(strings.ToLower(c), "endnote") || strings.Contains(strings.ToLower(c), "callout-content") {
		return false
	}
	if hasHidden || (!n.Revealed && a["style"] != "" && ignoredHideStyRe.MatchString(a["style"])) || (c != "" && ignoredHideClsRe.MatchString(c)) {
		return true
	}
	if c == "" && a["id"] == "" {
		return false
	}
	return ignoredNoiseRe.MatchString(c + " " + a["id"])
}

func picture(n *dom.Node, base string) *Image {
	a := n.Attrs
	alt := NormWS(a["alt"])
	var sources []string
	if n.Parent != nil && n.Parent.Tag == "picture" {
		for _, t := range kids(n.Parent) {
			if t.Tag == "source" {
				sources = append(sources, t.Attrs["srcset"])
			}
		}
	}
	var candidates []string
	sets := append([]string{a["data-srcset"], a["data-lazy-srcset"]}, sources...)
	sets = append(sets, a["srcset"])
	for _, set := range sets {
		if set == "" || strings.HasPrefix(strings.ToLower(strings.TrimSpace(set)), "data:") {
			continue
		}
		type srcsetItem struct {
			url string
			w   float64
		}
		parts := splitSrcset(set)
		items := make([]srcsetItem, 0, len(parts))
		for _, p := range parts {
			fs := strings.Fields(p)
			if len(fs) == 0 {
				continue
			}
			w := 0.0
			if len(fs) > 1 {
				w, _ = strconv.ParseFloat(strings.TrimRight(fs[1], "wx"), 64)
			}
			items = append(items, srcsetItem{url: fs[0], w: w})
		}
		sort.SliceStable(items, func(i, j int) bool { return items[i].w > items[j].w })
		for _, it := range items {
			candidates = append(candidates, it.url)
		}
	}
	raws := append([]string{a["data-src"], a["data-original"], a["data-lazy-src"]}, candidates...)
	raws = append(raws, a["src"], a["data-image-loader"])
	src := ""
	for _, raw := range raws {
		if strings.TrimSpace(raw) == "" {
			continue
		}
		cand := urlOf(raw, base, false)
		if cand != "" && !picPlaceholderRe.MatchString(cand) {
			src = cand
			break
		}
	}
	if n.Parent != nil && mediaThumbClsRe.MatchString(cls(n.Parent)) {
		if full := urlOf(n.Parent.Attrs["href"], base, false); full != "" && !picPlaceholderRe.MatchString(full) {
			src = full
		}
	}
	w, _ := strconv.Atoi(a["width"])
	h, _ := strconv.Atoi(a["height"])
	if style := a["style"]; style != "" {
		if w == 0 {
			if m := picStyleWidthRe.FindStringSubmatch(style); m != nil {
				w, _ = strconv.Atoi(m[1])
			}
		}
		if h == 0 {
			if m := picStyleHeightRe.FindStringSubmatch(style); m != nil {
				h, _ = strconv.Atoi(m[1])
			}
		}
	}
	inFigure := n.Parent != nil && (n.Parent.Tag == "figure" || n.Parent.Tag == "picture")
	// 借鉴 Defuddle small-images.ts：阈值 32px，并回退检查 CDN URL 中的尺寸参数（如 ?w=32 / /w:32/），
	// 同时放行疑似 LaTeX 公式小图以免误伤。
	isFormulaAlt := picLatexAltRe.MatchString(alt)
	cdnSmall := false
	if w == 0 && h == 0 && !inFigure && !isFormulaAlt {
		if m := picCDNWidthRe.FindStringSubmatch(src); m != nil {
			if cw, err := strconv.Atoi(m[1]); err == nil && cw > 0 && cw <= 32 {
				cdnSmall = true
			}
		}
	}
	smallIcon := !inFigure && !isFormulaAlt && ((w > 0 && h > 0 && w <= 32 && h <= 32) || cdnSmall)
	smallParentBad := n.Parent != nil && !inFigure && (w == 0 || w <= 64) && (h == 0 || h <= 64) && picParentBadClsRe.MatchString(cls(n.Parent))
	badBadgePath := (w == 0 || w <= 64) && (h == 0 || h <= 64) && picBadPathRe.MatchString(src)
	if src == "" || (strings.Contains(strings.ToLower(alt), "avatar") && w <= 64 && h <= 64) ||
		(alt == "" && w == 1 && h == 1) || picBadClsRe.MatchString(cls(n)) ||
		smallParentBad || smallIcon || badBadgePath {
		return nil
	}
	return &Image{Src: src, Alt: alt}
}

func embedLink(src string) string {
	u, err := neturl.Parse(src)
	label := "Post"
	if err == nil {
		h := strings.ToLower(u.Hostname())
		if strings.HasSuffix(h, "youtube.com") {
			label = "YouTube"
		} else if strings.HasSuffix(h, "vimeo.com") {
			label = "Vimeo"
		}
	}
	return "[" + label + "](" + src + ")"
}

func announcementBBCode(data, base string, embeds *[]Embed) (textPair, bool) {
	var arr []struct {
		AnnouncementBody struct {
			Body string `json:"body"`
		} `json:"announcement_body"`
	}
	if err := json.Unmarshal([]byte(data), &arr); err != nil || len(arr) == 0 {
		return textPair{}, false
	}
	body := arr[0].AnnouncementBody.Body
	if body == "" {
		return textPair{}, false
	}
	var parts []textPair
	offset := 0
	for _, m := range bbCodeRe.FindAllStringSubmatchIndex(body, -1) {
		full := body[m[0]:m[1]]
		hasURL := m[2] >= 0
		hasYT := m[6] >= 0
		before := body[offset:m[0]]
		if hasYT || full == "[/p]" {
			before = strings.TrimRight(before, "\n") + "\n"
		}
		parts = append(parts, pair(before, strings.ReplaceAll(strings.ReplaceAll(escapeMD(before), "\r\n", "  \n"), "\n", "  \n")))
		if hasURL {
			u := body[m[2]:m[3]]
			lbl := body[m[4]:m[5]]
			href := urlOf(u, base, true)
			elbl := escapeMD(lbl)
			if href != "" {
				parts = append(parts, pair(lbl, "["+elbl+"]("+href+")"))
			} else {
				parts = append(parts, pair(lbl, elbl))
			}
		} else if hasYT {
			vid := body[m[6]:m[7]]
			src := "https://www.youtube.com/watch?v=" + vid
			*embeds = append(*embeds, Embed{Src: src})
			prefix := "\n\n"
			if strings.HasSuffix(before, "\n") {
				prefix = "\n"
			}
			parts = append(parts, pair("", prefix+embedLink(src)+"\n\n"))
		}
		offset = m[1]
	}
	tail := body[offset:]
	parts = append(parts, pair(tail, escapeMD(tail)))
	return joinPairs(parts, ""), true
}

// SpanRange 对齐上游 document.js spanRange()：
// 在不丢弃相邻插图与关联脚注定义的前提下应用模型选出的起止块边界。
func SpanRange(main, root *dom.Node, blocks []dom.Block, notes *NoteSet, picked []dom.Block, isArticle bool) (*dom.Node, map[*dom.Node]bool) {
	bounds := make(map[*dom.Node]bool)
	if !isArticle || len(picked) == 0 {
		return main, bounds
	}
	lo := picked[0].Element.NodeID
	last := picked[len(picked)-1].Element
	hi := last.Stop
	if hi < last.NodeID {
		hi = last.NodeID
	}
	path := make(map[*dom.Node]bool)
	for _, a := range picked[0].Element.Ancestors() {
		path[a] = true
	}
	chosen := make(map[*dom.Node]bool, len(picked))
	for _, b := range picked {
		chosen[b.Element] = true
	}
	for i := range blocks {
		b := &blocks[i]
		if chosen[b.Element] || !spanSkipTagRe.MatchString(b.Tag) || spanKeepClsRe.MatchString(cls(b.Element)) {
			continue
		}
		if b.Element.NodeID < lo || b.Element.NodeID > hi {
			continue
		}
		if b.Tag == "li" &&
			findNode(b.Element, func(q *dom.Node) bool { return q.Tag == "template" && q.HasClass("tooltip-content") }) != nil &&
			findNode(b.Element, func(q *dom.Node) bool {
				return q.Tag == "a" && !slices.ContainsFunc(q.Ancestors(), func(v *dom.Node) bool { return v.Tag == "template" })
			}) != nil {
			continue
		}
		if findNode(b.Element, func(q *dom.Node) bool {
			return q != b.Element && (chosen[q] || spanRichKeepRe.MatchString(q.Tag))
		}) != nil {
			continue
		}
		bounds[b.Element] = true
	}
	if !path[main] || !slices.Contains(last.Ancestors(), main) {
		if body := root.Find("body", nil); body != nil {
			main = body
		} else {
			main = root
		}
	}
	for _, n := range root.Order {
		if ((n.NodeID < lo && !path[n]) || n.NodeID > hi) && (notes == nil || notes.Definitions[n] == 0) {
			bounds[n] = true
		}
	}
	for _, edge := range []*dom.Node{picked[0].Element, last} {
		if edge.Parent == nil {
			continue
		}
		sibs := kids(edge.Parent)
		idx := slices.Index(sibs, edge)
		if idx < 0 {
			continue
		}
		for _, delta := range []int{-1, 1} {
			for j := idx + delta; j >= 0 && j < len(sibs); j += delta {
				adj := sibs[j]
				if adj.Tag == "br" {
					continue
				}
				if adj.Tag == "div" && edge.Tag == "table" && adj.Stop-adj.NodeID < 12 &&
					findNode(adj, func(q *dom.Node) bool { return q.Tag == "img" }) != nil &&
					findNode(adj, func(q *dom.Node) bool { return strings.Contains(cls(q), "caption") }) != nil &&
					findNode(adj, func(q *dom.Node) bool { return q.Tag == "a" }) == nil &&
					len([]rune(NormWS(nodeText(adj)))) < 160 {
					delete(bounds, adj)
					for _, q := range adj.IterElements(nil) {
						delete(bounds, q)
					}
					break
				}
				if !spanAdjTagRe.MatchString(adj.Tag) {
					break
				}
				delete(bounds, adj)
				for _, q := range adj.IterElements(nil) {
					delete(bounds, q)
				}
			}
		}
	}
	return main, bounds
}

// RenderDocument 对齐上游 src/document.js renderDocument()，
// 整合讨论帖、邮件、公式、脚注、复杂表格、静态 SVG 图表、代码预览与安全 HTML 渲染。
func RenderDocument(opts DocOptions) RichOutput {
	all := opts.Root.Order
	base, out := documentMetadata(all, opts.URL, opts.Meta, opts.Schema, opts.Authors, opts.PublishedRaw, opts.PublishedAt)
	notes := opts.Notes
	if notes == nil {
		notes = CollectNotes(all, base)
	}
	main := opts.Main
	if main == nil {
		if body := opts.Root.Find("body", nil); body != nil {
			main = body
		} else {
			main = opts.Root
		}
	}
	bounds := opts.Bounds
	if bounds == nil {
		bounds = make(map[*dom.Node]bool)
	}

	citations := make(map[string]int)
	var citationOrder []string
	citationIDs := make(map[*dom.Node]int)
	for _, n := range all {
		if n.Attrs["data-testid"] != "webpage-citation-pill" {
			continue
		}
		aNode := findNode(n, func(q *dom.Node) bool { return q.Tag == "a" })
		if aNode == nil {
			continue
		}
		href := urlOf(aNode.Attrs["href"], base, false)
		if !metaHTTPRe.MatchString(href) {
			continue
		}
		if _, ok := citations[href]; !ok {
			citations[href] = len(notes.Definitions) + len(citations) + 1
			citationOrder = append(citationOrder, href)
		}
		citationIDs[n] = citations[href]
	}

	longform := main.Attrs["data-testid"] == "twitterArticleRichTextView"
	var records *[]semanticRecord
	if opts.WantHTML {
		r := []semanticRecord{}
		records = &r
	}
	chartByNode := make(map[*dom.Node]*Chart)
	for _, n := range opts.Root.FindAll("svg", nil) {
		if n.NodeID < main.NodeID || n.NodeID > main.Stop {
			continue
		}
		if slices.ContainsFunc(n.Ancestors(), func(v *dom.Node) bool {
			switch v.Tag {
			case "aside", "template", "nav", "footer", "button", "dialog":
				return true
			}
			return false
		}) {
			continue
		}
		if d := chartData(n); d != nil {
			chartByNode[n] = d
		}
	}

	renderedTable := false
	inTable := false
	var firstHeading *dom.Node
	if main != nil {
		firstHeading = findNode(main, func(n *dom.Node) bool { return n.Tag == "h1" })
	}
	pubStr := ""
	if opts.PublishedAt != "" {
		pubStr = opts.PublishedAt
	}
	byline := creditLine(firstHeading, pubStr, opts.Authors, firstNonEmpty(opts.PublishedRaw, opts.PublishedAt))
	titleLower := strings.ToLower(NormWS(nodeText(opts.Root.Find("title", nil))))
	headingLower := strings.ToLower(strings.TrimSpace(headingTrailSymR.ReplaceAllString(strings.ToLower(NormWS(nodeText(firstHeading))), "")))
	ogLower := strings.ToLower(NormWS(opts.Meta.OGTitle))
	pageName := titleLower
	if pageName == "" {
		pageName = ogLower
	}
	remainder := ""
	if headingLower != "" && strings.HasPrefix(pageName, headingLower) {
		remainder = pageName[len(headingLower):]
	}
	suffixM := titleSuffixRe.FindStringSubmatch(remainder)
	suffixWords := 0
	if suffixM != nil {
		suffixWords = dom.WordCount(suffixM[2])
	}
	sectionWords := dom.WordCount(headingLower)
	isSite := suffixM != nil && (suffixM[2] == strings.ToLower(opts.Meta.OGSiteName) ||
		(strings.ContainsAny(suffixM[1], "-–—") && suffixWords < 3 && sectionWords > suffixWords) ||
		(!strings.ContainsAny(suffixM[1], "-–—") && suffixWords <= 3 && sectionWords >= 2*suffixWords))
	keepHeading := firstHeading != nil && !firstHeading.HasClass("page-header") && !strings.Contains(ogLower, "{{") &&
		headingLower != "" && pageName != "" && !genericTitleRe.MatchString(pageName) &&
		pageName != headingLower && ogLower != headingLower && !isSite &&
		!strings.HasPrefix(headingLower, "http://") && !strings.HasPrefix(headingLower, "https://")

	if firstHeading != nil && keepHeading && firstHeading.Parent != nil && firstHeading.Parent.Parent == main &&
		(cls(firstHeading.Parent) == "article-header" || cls(firstHeading.Parent) == "post-title") &&
		len(kids(firstHeading.Parent)) == 1 {
		delete(bounds, firstHeading.Parent)
		delete(bounds, firstHeading)
	}

	portraits := authorPortraits(all, opts.Authors)
	used := make(map[int]bool)
	listNumbers := make(map[*dom.Node]int)
	authoredReading := make(map[*dom.Node]bool)
	for _, h := range all {
		if !dom.HeadingTags[h.Tag] || h.Tag == "h1" || h.Tag == "h6" || !strings.EqualFold(NormWS(nodeText(h)), "further reading") ||
			!slices.Contains(h.Ancestors(), main) || h.Parent == nil {
			continue
		}
		fam := kids(h.Parent)
		at := slices.Index(fam, h)
		if at < 0 || at+2 >= len(fam) || fam[at+1].Tag != "p" || (fam[at+2].Tag != "ul" && fam[at+2].Tag != "ol") ||
			len([]rune(NormWS(nodeText(fam[at+1])))) < 60 {
			continue
		}
		authoredReading[h] = true
		for _, sib := range fam[at:] {
			if sib != h && sib.Tag != "p" && sib.Tag != "ul" && sib.Tag != "ol" {
				break
			}
			delete(bounds, sib)
			for _, q := range sib.IterElements(nil) {
				delete(bounds, q)
			}
		}
	}
	if len(bounds) > 0 {
		for _, n := range all {
			if n.NodeID < main.NodeID || n.NodeID > main.Stop {
				continue
			}
			if strings.Contains(cls(n), "thumbcaption") && n.Parent != nil && !bounds[n.Parent] &&
				findNode(n.Parent, func(q *dom.Node) bool { return q.Tag == "img" && !bounds[q] }) != nil {
				delete(bounds, n)
				for _, q := range n.IterElements(nil) {
					delete(bounds, q)
				}
			}
			if n.Tag == "hr" && n.Parent != nil && n.Parent.Tag == "div" && n.Parent.Parent != nil &&
				n.Parent.Parent.HasClass("markup") && !bounds[n.Parent.Parent] && len(kids(n.Parent)) == 1 {
				delete(bounds, n.Parent)
				delete(bounds, n)
			}
		}
	}
	if len(notes.Definitions) > 0 {
		for _, n := range all {
			if n.Tag != "h2" || n.Parent == nil || !n.Parent.HasClass("mw-parser-output") || n.NodeID < main.NodeID || n.NodeID > main.Stop {
				continue
			}
			lbl := findNode(n, func(q *dom.Node) bool { return q.HasClass("mw-headline") })
			if lbl == nil {
				continue
			}
			lt := strings.ToLower(NormWS(nodeText(lbl)))
			if lt != "references" && lt != "external links" {
				continue
			}
			delete(bounds, n)
			for _, q := range n.IterElements(nil) {
				delete(bounds, q)
			}
			if lbl.Attrs["id"] == "External_links" {
				sibs := kids(n.Parent)
				if at := slices.Index(sibs, n); at >= 0 && at+1 < len(sibs) && sibs[at+1].Tag == "ul" {
					delete(bounds, sibs[at+1])
					for _, q := range sibs[at+1].IterElements(nil) {
						delete(bounds, q)
					}
				}
			}
		}
	}

	var firstBlock *dom.Node
	if len(opts.BodyBlockIDs) > 0 && opts.BodyBlockIDs[0] >= 0 && opts.BodyBlockIDs[0] < len(opts.Blocks) {
		firstBlock = opts.Blocks[opts.BodyBlockIDs[0]].Element
	}
	if firstBlock != nil && len(bounds) > 0 {
		if firstHeading != nil && out.Description != "" && firstBlock.Tag == "p" && NormWS(nodeText(firstBlock)) == out.Description {
			for _, n := range all {
				if n.Tag == "img" && n.NodeID > firstHeading.NodeID && n.NodeID < firstBlock.NodeID && n.Attrs["alt"] != "" && !n.Context.IsHidden {
					w, _ := strconv.Atoi(n.Attrs["width"])
					if w >= 400 && picture(n, base) != nil && !slices.ContainsFunc(n.Ancestors(), func(v *dom.Node) bool {
						return v.Tag == "aside" || v.Tag == "nav" || v.Tag == "footer" || v.Tag == "a"
					}) {
						delete(bounds, n)
						for _, anc := range n.Ancestors() {
							delete(bounds, anc)
						}
						break
					}
				}
			}
		}
		for _, w := range firstBlock.Ancestors() {
			if w.HasClass("elementor-widget-text-editor") && w.Parent != nil {
				grp := kids(w.Parent)
				if at := slices.Index(grp, w); at > 0 {
					bef := grp[at-1]
					if bef.HasClass("elementor-widget-heading") && findNode(bef, func(q *dom.Node) bool { return dom.HeadingTags[q.Tag] && q.Tag != "h1" }) != nil {
						delete(bounds, bef)
						for _, q := range bef.IterElements(nil) {
							delete(bounds, q)
						}
					}
				}
				break
			}
		}
	}

	lastImage := ""
	var lastFigure *dom.Node
	seenFigures := make(map[string]bool)
	inDiscussion := true
	inNote := false
	htmlLang := ""
	if len(all) > 0 {
		htmlLang = all[0].Attrs["lang"]
	}
	isCJKDoc := strings.Contains(htmlLang, "zh") || strings.Contains(htmlLang, "ja")

	var renderNode func(n *dom.Node, isNote bool) textPair
	var renderChildren func(n *dom.Node) textPair

	renderChildren = func(n *dom.Node) textPair {
		if n.Tag == "ol" {
			num := 1
			if s, err := strconv.Atoi(n.Attrs["start"]); err == nil && s > 0 {
				num = s
			}
			for _, it := range kids(n) {
				if it.Tag == "li" {
					listNumbers[it] = num
					num++
				}
			}
		}
		var parts []textPair
		tail := false
		var prev *dom.Node
		for _, ch := range n.Children {
			if ch.Node != nil && (dom.HeadingTags[ch.Node.Tag] || ch.Node.HasClass("mw-heading")) {
				lbl := NormWS(nodeText(ch.Node))
				low := strings.ToLower(lbl)
				tail = (lbl == "Next Steps" && n.HasClass("mdx-content") && findNode(n, func(q *dom.Node) bool { return q.HasClass("card-group") }) != nil) ||
					tailStopRe.MatchString(lbl) ||
					(low == "further reading" && !authoredReading[ch.Node]) ||
					(low == "references" && len(notes.Definitions) > 0 && !n.HasClass("ltx_bibliography"))
			}
			if tail {
				continue
			}
			if ch.Node == nil {
				s := ch.Text
				if strings.TrimSpace(s) == "" {
					if (n.Tag == "span" || n.Tag == "small") && n.HasClass("container") {
						continue
					}
					if n.Tag == "ul" || n.Tag == "ol" {
						continue
					}
				}
				if len(parts) > 0 && strings.HasSuffix(parts[len(parts)-1].md, "]") && strings.Contains(parts[len(parts)-1].md, "[^") && startsWithLetterOrNum(s) {
					parts = append(parts, pairSame(" "))
				}
				if strings.HasPrefix(s, "،") && len(parts) > 0 && strings.HasSuffix(parts[len(parts)-1].md, "**") {
					parts = append(parts, pairSame(" "))
				}
				if prev != nil && (prev.Tag == "math" || prev.Tag == "mjx-container") && startsWithLetter(s) &&
					len(parts) > 0 && strings.HasSuffix(parts[len(parts)-1].md, "$") {
					parts = append(parts, pairSame(" "))
				}
				var p textPair
				if strings.Contains(s, "\n\n") && (n.HasClass("whitespace-pre-wrap") || (n.Parent != nil && n.Parent.HasClass("whitespace-pre-wrap"))) {
					var segs []textPair
					for _, seg := range multiNLRe.Split(strings.ReplaceAll(s, "\n\n", "\n\n\n"), -1) {
						segs = append(segs, mathText(seg, &out.Equations))
					}
					p = joinPairs(segs, "\n\n")
				} else {
					p = mathText(s, &out.Equations)
				}
				parts = append(parts, p)
				prev = nil
				continue
			}
			cn := ch.Node
			part := renderNode(cn, inNote)
			gap := inlineGap(n, prev, cn)
			if cn.Tag == "sup" && prev != nil && (prev.Tag == "i" || prev.Tag == "em") &&
				len([]rune(nodeText(prev))) == 1 && len([]rune(nodeText(cn))) == 1 &&
				slices.ContainsFunc(kids(cn), func(q *dom.Node) bool { return q.Tag == "em" || q.Tag == "i" }) {
				gap = "\u2009"
			}
			if gap != "" && part.md != "" && len(parts) > 0 && parts[len(parts)-1].md != "" {
				parts = append(parts, pairSame(gap))
			}
			if cn.Tag == "span" && cn.HasClass("tooltip-trigger") && part.md != "" && len(parts) > 0 {
				lastMD := parts[len(parts)-1].md
				if lastMD != "" && !strings.HasSuffix(lastMD, " ") && !strings.HasSuffix(lastMD, "\n") {
					part.md = " " + part.md
				}
			}
			prev = cn
			parts = append(parts, part)
		}
		return joinPairs(parts, "")
	}

	renderNode = func(n *dom.Node, isNote bool) textPair {
		if n == nil || n.Depth > 160 {
			return textPair{}
		}
		t, a, c := n.Tag, n.Attrs, cls(n)
		if !inDiscussion && !inNote && !inTable && bounds[n] {
			keepFirst := n == firstHeading && keepHeading &&
				(n.Parent == main || (firstBlock != nil && n.Parent == firstBlock.Parent) || findNode(n, func(q *dom.Node) bool { return q.Tag == "br" }) != nil)
			if !keepFirst && !n.HasClass("single_post__excerpt") {
				return textPair{}
			}
		}
		if !isNote && (notes.Skip[n] || notes.Definitions[n] > 0) {
			return textPair{}
		}
		if t == "cite" && n.HasClass("ltx_cite") {
			ks := kids(n)
			if len(ks) > 0 && slices.IndexFunc(ks, func(q *dom.Node) bool { return notes.Refs[q] == 0 }) < 0 {
				ps := make([]textPair, len(ks))
				for i, q := range ks {
					ps[i] = renderNode(q, isNote)
				}
				return joinPairs(ps, " ")
			}
		}
		if id := citationIDs[n]; id > 0 {
			used[id] = true
			return pair(" ["+strconv.Itoa(id)+"] ", "[^"+strconv.Itoa(id)+"]")
		}
		if num := notes.Refs[n]; num > 0 {
			used[num] = true
			return pair(" ["+strconv.Itoa(num)+"] ", "[^"+strconv.Itoa(num)+"]")
		}
		if eq := extractEquation(n); eq != nil {
			if t == "math" && slices.ContainsFunc(n.Ancestors(), func(v *dom.Node) bool { return ltxEqGroupRe.MatchString(cls(v)) }) {
				eq.Display = true
			}
			out.Equations = append(out.Equations, *eq)
			return pair(" "+eq.Latex+" ", mathMarkdown(*eq))
		}
		if t == "table" && ltxEqTableRe.MatchString(c) {
			var formulae []*dom.Node
			for _, q := range n.IterElements(nil) {
				if q.Tag == "math" {
					formulae = append(formulae, q)
				}
			}
			if len(formulae) > 0 {
				ps := make([]textPair, len(formulae))
				for i, q := range formulae {
					ps[i] = renderNode(q, isNote)
				}
				return joinPairs(ps, "")
			}
		}
		if t == "iframe" {
			src := urlOf(a["src"], base, false)
			if src == "" {
				return textPair{}
			}
			u, err := neturl.Parse(src)
			if err != nil {
				return textPair{}
			}
			host := strings.ToLower(u.Hostname())
			if m := ytEmbedPathRe.FindStringSubmatch(u.Path); m != nil && ytHostRe.MatchString(host) {
				src = "https://www.youtube.com/watch?v=" + m[1]
			} else if host == "platform.twitter.com" && noteDigitsRe.MatchString(u.Query().Get("id")) {
				src = "https://x.com/i/status/" + u.Query().Get("id")
			} else if !socialHostRe.MatchString(host) {
				return textPair{}
			}
			out.Embeds = append(out.Embeds, Embed{Src: src})
			return pair("", blockWrap(embedLink(src)))
		}
		if t == "span" && n.HasClass("sr-only") {
			txt := nodeText(n)
			if (txt == "+" || txt == "/") && slices.ContainsFunc(n.Ancestors(), func(q *dom.Node) bool { return strings.Contains(cls(q), "frac") }) {
				return pairSame(txt)
			}
		}
		if t == "a" {
			if sr := findNode(n, func(v *dom.Node) bool { return v.HasClass("sr-only") }); sr != nil {
				rem := strings.Replace(nodeText(n), nodeText(sr), "", 1)
				if !hasLetterOrDigit(rem) {
					lbl := NormWS(nodeText(sr))
					href := urlOf(a["href"], base, true)
					if href != "" {
						return pair(lbl, "["+escapeMD(lbl)+"]("+href+")")
					}
					return pair(lbl, escapeMD(lbl))
				}
			}
			if n.HasClass("ltx_ref") && strings.HasPrefix(a["href"], "#") &&
				(strings.HasPrefix(a["href"], "#S") || strings.HasPrefix(a["href"], "#A") || strings.HasPrefix(a["href"], "#eq")) {
				return renderChildren(n)
			}
		}
		if t == "ul" && (a["aria-label"] == "Series" || dataLegendRe.MatchString(c)) &&
			slices.ContainsFunc(n.Ancestors(), func(q *dom.Node) bool {
				return q.Tag == "figure" && findNode(q, func(v *dom.Node) bool { return v.Tag == "text" && dataAxisClsRe.MatchString(cls(v)) }) != nil
			}) {
			return textPair{}
		}
		if t == "button" && inTable && a["aria-expanded"] != "" && n.Parent != nil &&
			(n.Parent.Tag == "th" || n.Parent.Attrs["role"] == "rowheader" || n.Parent.Attrs["role"] == "columnheader" || n.Parent.Attrs["aria-colspan"] != "") {
			return renderChildren(n)
		}
		if t == "button" && n.Parent != nil && n.Parent.Attrs["data-keyword"] != "" && a["aria-haspopup"] == "dialog" &&
			slices.ContainsFunc(n.Ancestors(), func(q *dom.Node) bool { return q.Tag == "p" }) {
			return renderChildren(n)
		}
		if n != main && !isNote && isControl(n) {
			return textPair{}
		}
		if n != main && !isNote && ignored(n) {
			return textPair{}
		}
		if (t == "div" || t == "p") && len(n.Children) == 1 && n.Children[0].Node == nil && minReadRe.MatchString(strings.TrimSpace(n.Children[0].Text)) {
			return textPair{}
		}
		if t == "div" && len(n.Children) > 0 && n.Children[0].Node == nil && postedByRe.MatchString(n.Children[0].Text) &&
			opts.PublishedRaw != "" && strings.Contains(NormWS(nodeText(n)), opts.PublishedRaw) && len([]rune(NormWS(nodeText(n)))) < 140 {
			for _, nm := range opts.Authors {
				if strings.Contains(NormWS(nodeText(n)), nm) {
					return textPair{}
				}
			}
		}
		if t == "div" && slices.ContainsFunc(n.Children, func(q dom.Child) bool { return q.Node != nil && q.Node.HasClass("story-list") }) {
			if ks := kids(n); len(ks) > 0 && relatedHdrRe.MatchString(NormWS(nodeText(ks[0]))) {
				return textPair{}
			}
		}
		if n.HasClass("notetitle") && len(notes.Definitions) > 0 && strings.EqualFold(NormWS(nodeText(n)), "notes") {
			return textPair{}
		}
		if t == "figcaption" {
			if credit, ok := renderAttribution(n, renderChildren); ok {
				return credit
			}
		}
		if t == "a" && strings.HasPrefix(a["href"], "#") && noteBackSymRe.MatchString(nodeText(n)) {
			return textPair{}
		}
		if (n == firstHeading && !keepHeading) || n == byline || isPostMetaBarAfterHeading(n, firstHeading, opts.PublishedAt != "" || len(opts.Authors) > 0) {
			return textPair{}
		}
		if t == "p" && findNode(n, func(v *dom.Node) bool { return v.Tag == "time" && NormWS(nodeText(n)) == NormWS(nodeText(v)) }) != nil {
			return textPair{}
		}
		if dom.HeadingTags[t] && weekDateRe.MatchString(NormWS(nodeText(n))) {
			return textPair{}
		}
		if t == "a" && likesLinkRe.MatchString(nodeText(n)) {
			return textPair{}
		}
		if t == "div" && len(kids(n)) == 0 && likesSharesRe.MatchString(nodeText(n)) {
			return textPair{}
		}
		if t == "div" && n.HasClass("CodeTabGroup") {
			var pres []textPair
			for _, v := range n.IterElements(nil) {
				if v.Tag == "pre" {
					pres = append(pres, renderNode(v, isNote))
				}
			}
			if len(pres) > 0 {
				return joinPairs(pres, "")
			}
		}
		if t == "a" && strings.HasPrefix(a["href"], "#") && findNode(n, func(q *dom.Node) bool { return dom.HeadingTags[q.Tag] }) != nil {
			return renderChildren(n)
		}
		if permAnchorClsRe.MatchString(c) {
			return textPair{}
		}
		if metaDateClsRe.MatchString(c) && metaDateStartRe.MatchString(nodeText(n)) {
			return textPair{}
		}
		if t == "a" && strings.HasPrefix(a["href"], "#") {
			nt := NormWS(nodeText(n))
			if nt == "#" || nt == "¶" || nt == "🔗" || nt == "\u00a7" {
				return textPair{}
			}
		}
		if t == "h1" && n != firstHeading && headingLower == strings.ToLower(NormWS(nodeText(n))) {
			return textPair{}
		}
		if t == "div" && c == "footnote-definition" && isNote {
			return renderChildren(n)
		}
		if a["data-partnereventstore"] != "" {
			if body, ok := announcementBBCode(a["data-partnereventstore"], base, &out.Embeds); ok {
				return body
			}
		}
		if t == "noscript" && findNode(n, func(q *dom.Node) bool { return q.Tag == "img" }) == nil {
			return textPair{}
		}
		if t == "div" && a["data-testid"] == "markdown-code-block" {
			if pre := findNode(n, func(q *dom.Node) bool { return q.Tag == "pre" }); pre != nil {
				return renderNode(pre, isNote)
			}
		}
		if t == "figure" {
			var capNode *dom.Node
			for _, q := range kids(n) {
				if q.Tag == "figcaption" {
					capNode = q
					break
				}
			}
			if capNode != nil {
				if imgEl := findNode(n, func(q *dom.Node) bool { return q.Tag == "img" }); imgEl != nil {
					if im := picture(imgEl, base); im != nil && findNode(n, func(q *dom.Node) bool { return q.Tag == "img" && q != imgEl }) == nil {
						key := im.Src + "\n" + NormWS(nodeText(capNode))
						if seenFigures[key] {
							return textPair{}
						}
						seenFigures[key] = true
					}
				}
			}
		}
		if t == "img" {
			if isDecorative(n) {
				return textPair{}
			}
			if alt, ok := a["alt"]; ok && alt == "" && portraits[a["src"]] &&
				!slices.ContainsFunc(n.Ancestors(), func(v *dom.Node) bool { return v.Tag == "figure" || v.Tag == "picture" }) {
				return textPair{}
			}
			im := picture(n, base)
			if im != nil && im.Alt == "" && a["srcset"] != "" && a["src"] == "" && n.Parent != nil && n.Parent.Tag == "figure" {
				for _, q := range kids(n.Parent) {
					if q.Tag == "img" && q.Attrs["alt"] != "" && q.Attrs["src"] != "" && strings.Contains(a["srcset"], q.Attrs["src"]) {
						if sib := picture(q, base); sib != nil {
							im = sib
						}
						break
					}
				}
			}
			if im == nil {
				return textPair{}
			}
			if longform && strings.HasPrefix(im.Src, "https://pbs.twimg.com/media/") {
				if u, err := neturl.Parse(im.Src); err == nil {
					q := u.Query()
					if nm := q.Get("name"); nm == "small" || nm == "medium" {
						q.Set("name", "large")
						u.RawQuery = q.Encode()
						im.Src = u.String()
					}
				}
			}
			key := imgKeyTrimRe.ReplaceAllString(im.Src, "")
			var fig *dom.Node
			for _, q := range n.Ancestors() {
				if q.Tag == "figure" {
					fig = q
					break
				}
			}
			if key == lastImage && n.Parent != nil && n.Parent.Tag != "p" &&
				(fig == nil || fig == lastFigure || !slices.ContainsFunc(kids(fig), func(q *dom.Node) bool { return q.Tag == "figcaption" })) {
				return textPair{}
			}
			lastImage = key
			lastFigure = fig
			out.Images = append(out.Images, *im)
			caption := ""
			if im.Alt != "" && n.Parent != nil &&
				((n.Parent.Tag == "noscript" && !slices.ContainsFunc(n.Ancestors(), func(q *dom.Node) bool {
					return q.Tag == "figure" && findNode(q, func(v *dom.Node) bool { return v.Tag == "figcaption" }) != nil
				})) || (n.Parent.Tag == "figure" && n.Parent.Parent != nil && n.Parent.Parent.Tag == "blockquote" &&
					findNode(n.Parent, func(q *dom.Node) bool { return q.Tag == "figcaption" }) == nil)) {
				caption = blockWrap(im.Alt)
			}
			markup := "![" + escapeMD(im.Alt) + "](" + im.Src + ")"
			mdOut := blockWrap(markup)
			if n.Parent != nil && (n.Parent.Tag == "p" || (n.Parent.Tag == "article" && slices.ContainsFunc(kids(n.Parent), func(q *dom.Node) bool { return q != n && q.Tag == "img" }))) {
				mdOut = markup
			}
			plainOut := caption
			if plainOut == "" {
				plainOut = " "
			}
			return pair(plainOut, mdOut+escapeMD(caption))
		}
		if t == "svg" {
			if (a["role"] == "graphics-symbol" && !inTable) || isListIcon(n) || isDecorative(n) {
				return textPair{}
			}
			result := renderChartText(n)
			if data, ok := chartByNode[n]; ok {
				listLines := make([]string, len(data.Points))
				for i, pt := range data.Points {
					listLines[i] = "- " + strings.ReplaceAll(escapeMD(pt), "$", `\$`)
				}
				return pair(blockWrap(strings.TrimSpace(result.plain))+blockWrap(strings.Join(data.Points, "\n")),
					blockWrap(strings.TrimSpace(result.md))+blockWrap(strings.Join(listLines, "\n")))
			}
			if !strings.ContainsRune(result.plain, '\n') && !inTable && n.Parent != nil && n.Parent.Tag != "p" && a["role"] != "graphics-symbol" {
				if diag := staticDiagram(n); diag != nil {
					if records != nil {
						*records = append(*records, semanticRecord{source: diag.source, diagram: diag.diagram})
					}
					return pair(blockWrap(result.plain), blockWrap(diag.source))
				}
			}
			return result
		}
		if t == "br" {
			if n.Parent != nil && n.Parent.Tag == "p" {
				imgs := 0
				for _, q := range kids(n.Parent) {
					if q.Tag == "img" {
						imgs++
					}
				}
				if imgs >= 2 {
					return pair("\n", "\n\n")
				}
			}
			if n.Parent != nil && n.Parent.Tag == "td" && !inTable {
				return pair("\n", "\n\n  \n")
			}
			return pair("\n", "  \n")
		}
		if t == "div" && n.HasClass("signature-delimiter") && NormWS(nodeText(n)) == "--" {
			return pair(blockWrap("--"), blockWrap(`\--`))
		}
		if t == "hr" {
			return pair("\n", blockWrap("---"))
		}
		if t == "div" && n.HasClass("code-block") && a["data-lang"] == "" {
			if pre := findNode(n, func(v *dom.Node) bool { return v.Tag == "pre" }); pre != nil {
				return renderNode(pre, isNote)
			}
		}
		if t == "div" && n.HasClass("example") {
			lines := kids(n)
			if len(lines) > 0 && slices.IndexFunc(lines, func(v *dom.Node) bool {
				return (v.Tag != "code" && v.Tag != "pre") || !v.HasClass("lean")
			}) < 0 {
				return fenced(lines, &out.CodeBlocks)
			}
		}
		if t == "pre" || (t == "table" && strings.Contains(c, "highlight")) || (t == "div" && strings.Contains(c, "code-block") && a["data-lang"] != "") {
			if t == "pre" && isImageCreditPre(n) {
				txt := NormWS(nodeText(n))
				return pair(blockWrap(txt), blockWrap(escapeMD(txt)))
			}
			return fenced([]*dom.Node{n}, &out.CodeBlocks)
		}
		if t == "code" && findNode(n, func(x *dom.Node) bool { return x.Tag == "pre" || x.Tag == "table" }) == nil {
			if n.HasClass("block") || strings.Contains(a["style"], "white-space:pre") || strings.Contains(a["style"], "white-space: pre") ||
				findNode(n, func(v *dom.Node) bool { return v.Tag == "br" }) != nil {
				return fenced([]*dom.Node{n}, &out.CodeBlocks)
			}
			s := nodeText(n)
			mark := delimiter(s, 1)
			return pair(s, mark+s+mark)
		}
		if tableCandidate(n) {
			wasInTable := inTable
			inTable = t != "table" || findNode(n, func(q *dom.Node) bool { return q.Tag == "th" }) != nil
			tbl, ok := documentTable(n, renderChildren, records)
			inTable = wasInTable
			if ok {
				renderedTable = true
				return tbl
			}
		}

		p := renderChildren(n)
		plain, md := p.plain, p.md
		if strings.TrimSpace(md) == "" {
			return p
		}
		if t == "span" && (n.HasClass("tooltip-trigger") || (n.HasClass("container") && findNode(n, func(v *dom.Node) bool { return v.Tag == "sub" }) != nil)) {
			return pair(strings.TrimSpace(plain), strings.TrimSpace(md))
		}
		if t == "a" {
			if strings.HasPrefix(a["href"], "#") && findNode(n, func(q *dom.Node) bool { return dom.HeadingTags[q.Tag] && q.Attrs["id"] == a["href"][1:] }) != nil {
				return p
			}
			if slices.ContainsFunc(n.Ancestors(), func(q *dom.Node) bool { return dom.HeadingTags[q.Tag] }) {
				return p
			}
			if strings.Contains(md, "![") {
				href := urlOf(a["href"], base, true)
				if strings.ContainsRune(strings.TrimSpace(md), '\n') && findNode(n, func(q *dom.Node) bool { return q.Tag == "figure" }) != nil {
					if href == "" {
						return p
					}
					return pair(plain, mdImgLinkRe.ReplaceAllString(md, "[$1]("+href+")"))
				}
				if href != "" && n.Parent != nil && n.Parent.Tag == "p" && NormWS(nodeText(n.Parent)) != "" &&
					slices.ContainsFunc(n.Parent.Children, func(ch dom.Child) bool { return ch.Node == nil && strings.TrimSpace(ch.Text) != "" }) {
					return pair(plain, "["+strings.TrimSpace(md)+"]("+href+") ")
				}
				if href != "" {
					return pair(plain, blockWrap("["+strings.TrimSpace(md)+"]("+href+")"))
				}
				return pair(plain, md)
			}
			if findNode(n, func(q *dom.Node) bool { return dom.HeadingTags[q.Tag] }) != nil {
				if href := urlOf(a["href"], base, true); href != "" {
					return pair(plain, mdHeadingLinkRe.ReplaceAllStringFunc(md, func(line string) string {
						m := mdHeadingLinkRe.FindStringSubmatch(line)
						return m[1] + " [" + strings.TrimSpace(m[2]) + "](" + href + ")"
					}))
				}
			}
			if findNode(n, func(q *dom.Node) bool { return dom.BlockTags[q.Tag] }) != nil {
				return p
			}
			md = angleTagMDRe.ReplaceAllString(md, `\<`+"$1"+`>`)
			spaced := cjkLinkRe.MatchString(plain) || isCJKDoc
			gap := ""
			if spaced {
				gap = " "
			}
			lead := ""
			if !spaced && startsWithSpace(plain) && n.Parent != nil && n.Parent.Tag == "span" {
				lead = " "
			}
			linkBase := base
			if strings.HasPrefix(a["href"], "#") {
				linkBase = ""
			}
			href := strings.ReplaceAll(strings.ReplaceAll(urlOf(a["href"], linkBase, true), "%28", `\(`), "%29", `\)`)
			if href == "" {
				return pair(gap+plain+gap, md)
			}
			titlePart := ""
			if a["title"] != "" && !strings.ContainsAny(a["title"], `<>"`+"\n\\") {
				titlePart = ` "` + a["title"] + `"`
			}
			return pair(gap+plain+gap, lead+gap+"["+strings.TrimSpace(md)+"]("+href+titlePart+")"+gap)
		}
		if (t == "b" || t == "strong" || t == "i" || t == "em" || t == "code") &&
			slices.ContainsFunc(n.Ancestors(), func(q *dom.Node) bool { return dom.HeadingTags[q.Tag] }) {
			return p
		}
		if longform && t == "span" && boldSpanStyleRe.MatchString(a["style"]) && !strings.Contains(md, "**") {
			return pair(plain, "**"+strings.TrimSpace(md)+"**")
		}
		if t == "b" || t == "strong" || t == "i" || t == "em" {
			mark := "*"
			if t == "b" || t == "strong" {
				mark = "**"
			}
			lead := ""
			if startsWithSpace(md) {
				lead = " "
			}
			trail := ""
			if strings.HasSuffix(md, " ") {
				trail = " "
			}
			return pair(plain, lead+mark+strings.TrimSpace(md)+mark+trail)
		}
		if t == "sub" || (t == "sup" && !strings.Contains(md, "[^")) {
			return pair(plain, "<"+t+">"+md+"</"+t+">")
		}
		if t == "del" || t == "s" {
			return pair(plain, "~~"+strings.TrimSpace(md)+"~~")
		}
		if t == "li" && !isNote {
			prefix := "- "
			if num, ok := listNumbers[n]; ok {
				prefix = strconv.Itoa(num) + ". "
			}
			liMD := strings.TrimSpace(md)
			liMD = liMultiBlankRe.ReplaceAllStringFunc(liMD, func(sep string) string {
				return "\n"
			})
			liMD = strings.ReplaceAll(liMD, "\n", "\n\t")
			if strings.Contains(liMD, "\n\t\n\t") {
				liMD = strings.ReplaceAll(liMD, "\n\t\n\t", "\n\n")
			}
			_ = liNextListRe
			return pair("\n"+strings.TrimSpace(plain), "\n"+prefix+liMD)
		}
		if dom.HeadingTags[t] {
			lvl := int(t[1] - '0')
			if lvl < 2 {
				lvl = 2
			}
			md = strings.Repeat("#", lvl) + " " + mdOrdLeadRe.ReplaceAllString(NormWS(md), `$1\. `)
			return pair(blockWrap(strings.TrimSpace(plain)), blockWrap(strings.TrimSpace(md)))
		}
		kind := a["data-callout"]
		if kind == "" {
			if cm := calloutKindRe.FindStringSubmatch(c); cm != nil {
				kind = cm[1]
			}
		}
		if kind != "" || t == "blockquote" {
			lbl := ""
			if kind != "" {
				fold := ""
				if f := a["data-callout-fold"]; f == "+" || f == "-" {
					fold = f
				}
				lbl = "[!" + escapeMD(kind) + "]" + fold + " "
				if findNode(n, func(q *dom.Node) bool { return calloutAnyHdrRe.MatchString(cls(q)) }) == nil {
					titleCap := strings.ToUpper(kind[:1]) + kind[1:]
					md = titleCap + "\n" + strings.TrimSpace(md)
					plain = titleCap + " " + plain
				}
				if ct := findNode(n, func(q *dom.Node) bool { return calloutTitleRe.MatchString(cls(q)) }); ct != nil {
					ttl := NormWS(nodeText(ct))
					if ttl != "" && !strings.HasPrefix(strings.TrimSpace(md), ttl) {
						md = ttl + "\n" + md
					}
				}
				md = strings.TrimSpace(md)
			}
			full := lbl + strings.TrimSpace(md)
			qLines := strings.Split(full, "\n")
			for i, l := range qLines {
				qLines[i] = "> " + l
			}
			return pair(blockWrap(strings.TrimSpace(kind+" "+plain)), blockWrap(strings.Join(qLines, "\n")))
		}
		if dom.BlockTags[t] || a["data-as"] == "p" {
			return pair(blockWrap(strings.TrimSpace(plain)), blockWrap(strings.TrimSpace(md)))
		}
		return pair(plain, md)
	}

	thread := discussionContent(all, base, func(n *dom.Node) textPair {
		return renderNode(n, false)
	})
	inDiscussion = false

	var letter *dom.Node
	if main.HasClass("letter-body") && main.Parent != nil {
		for _, n := range kids(main.Parent) {
			if n.HasClass("email-meta") {
				letter = n
				break
			}
		}
	}
	if letter != nil {
		delete(bounds, letter)
		for _, n := range letter.IterElements(nil) {
			delete(bounds, n)
		}
	}
	var intro *dom.Node
	for _, n := range all {
		if n.HasClass("single_post__excerpt") {
			intro = n
			break
		}
	}
	prefix := letter
	if prefix == nil && intro != nil && main.HasClass("single_post__content") {
		prefix = intro
	}

	var content textPair
	if thread != nil {
		content = thread.textPair
	} else {
		var lead *textPair
		if firstHeading == nil && len(bounds) == 0 && opts.Title != "" && main.Parent != nil {
			sibs := kids(main.Parent)
			idx := slices.IndexFunc(sibs, func(n *dom.Node) bool {
				return n.Tag == "h1" && n.NodeID < main.NodeID && !n.Context.IsHidden && NormWS(nodeText(n)) == opts.Title
			})
			if idx > 0 {
				grp := sibs[idx-1]
				if (grp.Tag == "figure" || grp.Tag == "div") && !grp.Context.IsHidden && !ignored(grp) && !isControl(grp) {
					parts := kids(grp)
					imgIdx := slices.IndexFunc(parts, func(n *dom.Node) bool { return n.Tag == "img" })
					if imgIdx >= 0 && imgIdx+1 < len(parts) {
						im, cp := parts[imgIdx], parts[imgIdx+1]
						if !im.Context.IsHidden && !cp.Context.IsHidden &&
							(cp.Tag == "figcaption" || strings.Contains(strings.ToLower(cls(cp)), "caption")) &&
							NormWS(nodeText(cp)) != "" {
							ph := renderNode(im, false)
							if ph.md != "" {
								v := joinPairs([]textPair{ph, renderNode(cp, false)}, "\n\n")
								lead = &v
							}
						}
					}
				}
			}
		}
		if prefix != nil {
			content = joinPairs([]textPair{renderNode(prefix, false), renderNode(main, false)}, "")
		} else {
			content = renderNode(main, false)
		}
		if lead != nil {
			content = joinPairs([]textPair{*lead, content}, "\n\n")
		}
	}

	if thread == nil && len(out.Equations) > 0 && len(bounds) > 0 {
		for _, q := range kids(main) {
			if bounds[q] && (q.Tag == "a" || q.Tag == "span" || q.Tag == "p") && pdfLinkLabelRe.MatchString(NormWS(nodeText(q))) {
				if aEl := findNode(q, func(v *dom.Node) bool { return v.Tag == "a" && pdfHrefRe.MatchString(v.Attrs["href"]) }); aEl != nil && !ignored(q) && !isControl(q) {
					if href := urlOf(aEl.Attrs["href"], base, false); href != "" && !strings.Contains(content.md, href) {
						lbl := NormWS(nodeText(q))
						content.md = blockWrap("["+escapeMD(lbl)+"]("+href+")") + content.md
						content.plain = blockWrap(lbl) + content.plain
					}
				}
				break
			}
		}
	}

	if thread == nil && letter == nil && !renderedTable {
		for _, tbl := range comparisonTables(all) {
			if ignored(tbl) || isControl(tbl) {
				continue
			}
			inTable = true
			val, ok := documentTable(tbl, renderChildren, records)
			inTable = false
			if !ok || strings.TrimSpace(val.md) == "" {
				continue
			}
			lbl := NormWS(tbl.Attrs["aria-label"])
			content.md += blockWrap("### "+escapeMD(lbl)) + val.md
			content.plain += blockWrap(lbl) + val.plain
		}
	}

	if len(used) > 0 {
		hasSrLabel := slices.ContainsFunc(all, func(n *dom.Node) bool {
			return n.Attrs["id"] == "footnote-label" && n.HasClass("sr-only")
		})
		if !hasSrLabel {
			content.md = fnTrailCleanupRe.ReplaceAllString(content.md, "")
			content.plain = fnTrailPlainRe.ReplaceAllString(content.plain, "")
		} else if !strings.HasSuffix(strings.TrimSpace(content.md), "## Footnotes") {
			content.md += blockWrap("## Footnotes")
		}
		if slices.ContainsFunc(all, func(n *dom.Node) bool {
			return (cls(n) == "footnotes" || cls(n) == "footnotes-segment") && len(kids(n)) > 0 && kids(n)[0].Tag == "hr"
		}) {
			content.md += blockWrap("---")
		}
	}

	markdownBody := content.md
	for _, def := range notes.DefOrder {
		num := notes.Definitions[def]
		if !used[num] && !(strings.HasPrefix(def.Attrs["id"], "cite_note") &&
			(main.HasClass("mw-parser-output") || slices.ContainsFunc(def.Ancestors(), func(n *dom.Node) bool {
				return n.HasClass("mw-parser-output") && n.NodeID >= main.NodeID && n.Stop <= main.Stop
			}))) {
			continue
		}
		inNote = true
		p := cleanedPair(renderNode(def, true))
		for _, next := range notes.Continuations[def] {
			p = cleanedPair(joinPairs([]textPair{p, renderNode(next, true)}, ""))
		}
		inNote = false
		if def.Tag == "p" && strings.HasPrefix(p.plain, strconv.Itoa(num)+". ") {
			p.plain = noteNumDotRe.ReplaceAllString(p.plain, "")
			p.md = noteNumDotRe.ReplaceAllString(p.md, "")
		}
		if cls(def) == "footnote-footer" {
			p.plain = strings.TrimSpace(strings.TrimPrefix(p.plain, "."))
			p.md = strings.TrimSpace(strings.TrimPrefix(p.md, "."))
		}
		if p.plain == "" && p.md == "" {
			continue
		}
		out.Footnotes = append(out.Footnotes, Footnote{Number: num, Text: p.plain, Markdown: p.md})
		content.plain += blockWrap("[" + strconv.Itoa(num) + "] " + p.plain)
		content.md += blockWrap("[^" + strconv.Itoa(num) + "]: " + p.md)
	}
	for _, href := range citationOrder {
		num := citations[href]
		if !used[num] {
			continue
		}
		u, err := neturl.Parse(href)
		if err != nil {
			continue
		}
		lbl := strings.TrimPrefix(u.Hostname(), "www.")
		md := "[" + escapeMD(lbl) + "](" + href + ")"
		content.md += blockWrap("[^" + strconv.Itoa(num) + "]: " + md)
		content.plain += blockWrap("[" + strconv.Itoa(num) + "] " + lbl)
		out.Footnotes = append(out.Footnotes, Footnote{Number: num, Text: lbl, Markdown: md})
	}

	content.md = strings.TrimSpace(content.md)
	content.md = strings.TrimPrefix(content.md, "---\n")
	if main.HasClass("markup") || findNode(main, func(q *dom.Node) bool { return q.HasClass("markup") }) != nil {
		content.md = mdDupHRRe.ReplaceAllString(content.md, "\n\n---\n\n")
	} else {
		content.md = mdDupHRRe.ReplaceAllString(content.md, "\n\n")
	}
	content.md = mdTrailHdrRe.ReplaceAllString(content.md, "")
	cleaned := cleanedPair(content)

	if feedCommentClsRe.MatchString(cls(main)) {
		known := make(map[string]bool, len(out.Images))
		for _, im := range out.Images {
			known[im.Src] = true
		}
		leadImg := ""
		if out.Image != nil {
			leadImg = *out.Image
		}
		for _, file := range attachments(main, base, leadImg) {
			if known[file.Src] {
				continue
			}
			known[file.Src] = true
			out.Images = append(out.Images, file)
			cleaned.md += strings.TrimRight(blockWrap("!["+escapeMD(file.Alt)+"]("+file.Src+")"), "\n")
		}
	}

	if out.Image == nil && len(out.Images) > 0 {
		first := out.Images[0].Src
		out.Image = &first
	}
	for _, ch := range chartByNode {
		out.Charts = append(out.Charts, *ch)
	}

	switch {
	case thread != nil:
		out.ExtractorType = "discussion"
	case letter != nil:
		out.ExtractorType = "email"
	case opts.IsArticle:
		out.ExtractorType = "article"
	default:
		out.ExtractorType = "document"
	}

	out.BodyText = cleaned.plain
	if out.BodyText == "" {
		out.BodyText = opts.FallbackBody
	}
	out.WordCount = dom.WordCount(out.BodyText)

	if opts.WantHTML {
		htmlSrc := cleaned.md
		if thread != nil && thread.linked != "" {
			htmlSrc = cleanedPair(pair("", thread.linked)).md
		} else if len(out.Footnotes) > 0 {
			htmlSrc = cleanedPair(pair("", markdownBody)).md
		}
		if htmlSrc == "" {
			htmlSrc = escapeMD(opts.FallbackBody)
		}
		var recs []semanticRecord
		if records != nil {
			recs = *records
		}
		out.HTML = documentHtml(htmlSrc, out.Footnotes, out.Embeds, base, recs)
	}
	if opts.WantMarkdown {
		md := cleaned.md
		if len(out.CodeBlocks) > 0 {
			md = codePreview(md, out.CodeBlocks)
		}
		if md == "" {
			md = escapeMD(opts.FallbackBody)
		}
		out.Markdown = md
	}
	return out
}

func attachments(main *dom.Node, base, lead string) []Image {
	for _, owner := range []*dom.Node{main, main.Parent} {
		if owner == nil || owner.Parent == nil {
			continue
		}
		if owner != main {
			cnt := 0
			for _, v := range kids(owner) {
				if feedCommentClsRe.MatchString(cls(v)) {
					cnt++
				}
			}
			if cnt > 1 {
				break
			}
		}
		sibs := kids(owner.Parent)
		at := slices.Index(sibs, owner)
		if at < 0 || at+1 >= len(sibs) {
			continue
		}
		grid := sibs[at+1]
		if !imageGridClsRe.MatchString(cls(grid)) || grid.Attrs["aria-hidden"] == "true" || ignored(grid) || isControl(grid) {
			continue
		}
		seen := make(map[string]bool)
		var list []Image
		for _, n := range grid.IterElements(nil) {
			if n.Tag != "img" || isDecorative(n) {
				continue
			}
			anc := n
			for anc != nil && anc != grid && !ignored(anc) && !isControl(anc) && anc.Attrs["aria-hidden"] != "true" {
				anc = anc.Parent
			}
			if anc != grid {
				continue
			}
			if im := picture(n, base); im != nil && !seen[im.Src] {
				seen[im.Src] = true
				list = append(list, *im)
			}
		}
		if len(list) == 1 && lead != "" && list[0].Alt == "" {
			list[0].Src = lead
		}
		return list
	}
	return nil
}

func startsWithLetterOrNum(s string) bool {
	for _, r := range s {
		return unicode.IsLetter(r) || unicode.IsDigit(r)
	}
	return false
}

func startsWithLetter(s string) bool {
	for _, r := range s {
		return unicode.IsLetter(r)
	}
	return false
}

func splitSrcset(set string) []string {
	var parts []string
	start := 0
	for i := 0; i < len(set); i++ {
		if set[i] != ',' {
			continue
		}
		if i+1 < len(set) && (set[i+1] == ' ' || set[i+1] == '\t' || set[i+1] == '\n' || set[i+1] == '\r') {
			parts = append(parts, set[start:i])
			j := i + 1
			for j < len(set) && (set[j] == ' ' || set[j] == '\t' || set[j] == '\n' || set[j] == '\r') {
				j++
			}
			start = j
			i = j - 1
			continue
		}
		if strings.HasPrefix(set[i+1:], "http://") || strings.HasPrefix(set[i+1:], "https://") {
			parts = append(parts, set[start:i])
			start = i + 1
		}
	}
	parts = append(parts, set[start:])
	return parts
}

// isPostMetaBarAfterHeading 借鉴 Defuddle metadata-block.ts：
// 识别紧随主标题 h1 后最多 3 个兄弟节点内、使用纯工具类（无语义 class）渲染的紧凑作者/日期信息栏
// （如：用户主页链接 + 徽章图标 + <time> + 回复/浏览数）。
func isPostMetaBarAfterHeading(n, firstHeading *dom.Node, hasConfirmedMeta bool) bool {
	if n == nil || firstHeading == nil || n.Tag != "div" || n.Parent == nil || n.Parent != firstHeading.Parent {
		return false
	}
	sibs := kids(n.Parent)
	at := slices.Index(sibs, firstHeading)
	if at < 0 {
		return false
	}
	withinWindow := false
	for i := 1; i <= 3 && at+i < len(sibs); i++ {
		if sibs[at+i] == n {
			withinWindow = true
			break
		}
	}
	if !withinWindow {
		return false
	}
	// 正文容器不应包含段落、标题、代码块或表格
	if findNode(n, func(q *dom.Node) bool {
		return q.Tag == "p" || dom.HeadingTags[q.Tag] || q.Tag == "pre" || q.Tag == "table"
	}) != nil {
		return false
	}
	if len([]rune(NormWS(nodeText(n)))) > 300 {
		return false
	}
	hasTime := findNode(n, func(q *dom.Node) bool { return q.Tag == "time" }) != nil
	hasProfileLink := findNode(n, func(q *dom.Node) bool {
		return q.Tag == "a" && (q.Attrs["rel"] == "author" || userProfileHrefRe.MatchString(q.Attrs["href"]))
	}) != nil
	if !((hasTime && hasProfileLink) || (hasConfirmedMeta && hasTime && len([]rune(NormWS(nodeText(n)))) <= 160)) {
		return false
	}
	// 若包含大图（>64px）则视为正文头部图块而非纯元信息栏
	for _, img := range n.IterElements(nil) {
		if img.Tag != "img" {
			continue
		}
		w, _ := strconv.Atoi(img.Attrs["width"])
		h, _ := strconv.Atoi(img.Attrs["height"])
		if w > 64 || h > 64 {
			return false
		}
	}
	return true
}

// isImageCreditPre 识别部分资讯站（如宅宅新聞）误用 <pre> 包裹的单行图片来源标注，
// 避免在 Markdown 中被渲染成代码块。
func isImageCreditPre(n *dom.Node) bool {
	if n == nil || n.Tag != "pre" || findNode(n, func(q *dom.Node) bool { return q.Tag == "code" }) != nil {
		return false
	}
	raw := strings.TrimSpace(nodeText(n))
	if raw == "" || strings.ContainsRune(raw, '\n') || len([]rune(raw)) > 160 {
		return false
	}
	return creditPrePrefixRe.MatchString(raw)
}

func ignoredTag(t string) bool {
	switch t {
	case "head", "meta", "title", "script", "style", "template", "canvas", "form",
		"input", "select", "textarea", "marquee", "button", "nav", "footer",
		"object", "embed", "iframe", "audio", "video":
		return true
	}
	return false
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
