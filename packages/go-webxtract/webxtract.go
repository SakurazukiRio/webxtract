// Package webxtract 提供 Webxtract v10.4 的纯 Go 移植实现，
// 可在不依赖浏览器或 JS 运行时的前提下，从原始 HTML 提取元数据、纯文本、清洗 HTML 与 Markdown。
package webxtract

import (
	"encoding/json"
	"errors"
	"fmt"
	neturl "net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/SakurazukiRio/webxtract/packages/go-webxtract/internal/dom"
	"github.com/SakurazukiRio/webxtract/packages/go-webxtract/internal/features"
	"github.com/SakurazukiRio/webxtract/packages/go-webxtract/internal/model"
	"github.com/SakurazukiRio/webxtract/packages/go-webxtract/internal/render"
)

// ModelVersion 标识当前内嵌的 Webxtract 模型版本号。
const ModelVersion = "go-webxtract-0.0.7"

const (
	maxHTMLBytes       = 10 * 1024 * 1024
	intentRejectCutoff = 0.047
)

// Format 指定输出正文的数据格式。
type Format string

const (
	FormatText     Format = "text"
	FormatMarkdown Format = "markdown"
	FormatHTML     Format = "html"
)

// Options 配置提取行为。
type Options struct {
	// Formats 指定要返回的正文格式列表，默认仅返回 [FormatText]。
	Formats []Format
	// Frontmatter 为 true 时仅在 Markdown 顶部追加 YAML 元数据头（默认关闭）。
	Frontmatter bool
	// URL 为可选的来源页面地址提示，用于解析相对链接与 URL 日期路径。
	// 本库绝不会发起任何网络请求。
	URL string
	// Extractors 为可选的站点专属提取器列表，按顺序在通用 GBDT 管线之前尝试匹配。
	Extractors []SiteExtractor
}

// Result 承载结构化元数据以及按需请求的正文字段，JSON 字段名与上游 schema.json 对齐。
type Result struct {
	ModelVersion          string              `json:"modelVersion"`
	IsArticle             bool                `json:"isArticle"`
	IsArticleConfidence   float64             `json:"isArticleConfidence"`
	Title                 *string             `json:"title"`
	TitleConfidence       float64             `json:"titleConfidence"`
	Authors               []string            `json:"authors"`
	AuthorConfidences     []float64           `json:"authorConfidences"`
	BylineConfidence      float64             `json:"bylineConfidence"`
	AuthorPresence        *float64            `json:"authorPresence"`
	PublishedAt           *string             `json:"publishedAt"`
	PublishedAtRaw        *string             `json:"publishedAtRaw"`
	PublishedAtConfidence float64             `json:"publishedAtConfidence"`
	BodyText              *string             `json:"bodyText,omitempty"`
	BodyConfidence        float64             `json:"bodyConfidence"`
	BodyBlockIDs          []int               `json:"bodyBlockIds"`
	HTML                  *string             `json:"html,omitempty"`
	Markdown              *string             `json:"markdown,omitempty"`
	Author                *string             `json:"author,omitempty"`
	Published             *string             `json:"published,omitempty"`
	Site                  *string             `json:"site,omitempty"`
	Domain                *string             `json:"domain,omitempty"`
	Description           *string             `json:"description,omitempty"`
	Language              *string             `json:"language,omitempty"`
	Favicon               *string             `json:"favicon,omitempty"`
	WordCount             *int                `json:"wordCount,omitempty"`
	ParseTime             *int64              `json:"parseTime,omitempty"`
	ExtractorType         *string             `json:"extractorType,omitempty"`
	Image                 *string             `json:"image,omitempty"`
	Images                *[]render.Image     `json:"images,omitempty"`
	Embeds                *[]render.Embed     `json:"embeds,omitempty"`
	CodeBlocks            *[]render.CodeBlock `json:"codeBlocks,omitempty"`
	Equations             *[]render.Equation  `json:"equations,omitempty"`
	Charts                *[]render.Chart     `json:"charts,omitempty"`
	Footnotes             *[]render.Footnote  `json:"footnotes,omitempty"`
	MetaTags              *[]render.MetaTag   `json:"metaTags,omitempty"`
	SchemaOrgData         *[]any              `json:"schemaOrgData,omitempty"`
	rich                  bool
}

// MarshalJSON 确保富输出模式下即使 Image 为 nil 也严格输出 "image": null（对齐 schema.json），
// 而在纯文本模式下省略所有富输出字段。
func (r Result) MarshalJSON() ([]byte, error) {
	type resultAlias Result
	if !r.rich {
		return json.Marshal(resultAlias(r))
	}
	return json.Marshal(struct {
		resultAlias
		Image *string `json:"image"`
	}{
		resultAlias: resultAlias(r),
		Image:       r.Image,
	})
}

// ExtractError 表示结构化的输入校验或解析错误。
type ExtractError struct {
	Code    string
	Message string
}

func (e *ExtractError) Error() string {
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

var (
	elementTagRe = regexp.MustCompile(`<[a-zA-Z][^>]*>`)
	loadOnce     sync.Once
	defaultEns   *model.Ensemble
	defaultErr   error
)

func getEnsemble() (*model.Ensemble, error) {
	loadOnce.Do(func() {
		defaultEns, defaultErr = model.LoadDefault()
	})
	return defaultEns, defaultErr
}

// Extract 使用内嵌的 v10.4 GBDT 集成模型在本地解析原始 HTML。
func Extract(rawHTML string, opts Options) (*Result, error) {
	if strings.TrimSpace(rawHTML) == "" {
		return nil, &ExtractError{Code: "emptyInput", Message: "html is empty"}
	}
	if len(rawHTML) > maxHTMLBytes {
		return nil, &ExtractError{Code: "inputTooLarge", Message: "HTML exceeds 10 MB"}
	}
	if !elementTagRe.MatchString(rawHTML) {
		return nil, &ExtractError{Code: "parseError", Message: "HTML has no usable DOM elements"}
	}

	// 若调用方传入站点专属提取器，按注册顺序优先尝试（未接管则无缝回退通用管线）
	for _, ext := range opts.Extractors {
		if ext == nil || !ext.Match(opts.URL, rawHTML) {
			continue
		}
		custom, handled, extErr := ext.Extract(rawHTML, opts)
		if extErr != nil {
			return nil, extErr
		}
		if handled && custom != nil {
			return custom, nil
		}
	}

	ens, err := getEnsemble()
	if err != nil {
		return nil, errors.New("load embedded model: " + err.Error())
	}

	wantText, wantMD, wantHTML := resolveFormats(opts.Formats)
	wantRich := wantMD || wantHTML

	start := time.Now()
	doc := features.Build(rawHTML, wantRich, opts.URL)

	rawScores := make([]float64, len(doc.Body))
	for i, vec := range doc.Body {
		rawScores[i] = ens.Body(vec)
	}

	page := pageScore(doc, rawScores, ens.Page)
	scores, mass := passageScores(doc, rawScores, ens.Passage)

	var selected []int
	for i, s := range scores {
		if s >= 0.5 {
			selected = append(selected, i)
		}
	}
	if len(selected) == 0 && mass > 0 {
		scores = rawScores
		for i, s := range rawScores {
			if s >= 0.5 {
				selected = append(selected, i)
			}
		}
	}

	var recovered *proseRecovery
	if page < 0.5 || len(selected) == 0 {
		recovered = recoverProse(doc, rawScores, page, ens.Passage)
		if recovered == nil && !sameSlice(scores, rawScores) {
			recovered = recoverProse(doc, scores, page, ens.Passage)
		}
	}
	regionProb := page
	if recovered != nil {
		regionProb = recovered.confidence
	}
	hasRegion := regionProb >= 0.5
	intent := 1.0
	if hasRegion {
		intent = ens.Intent.Predict(features.PageIntentVector(doc, rawScores))
	}
	p := regionProb
	if intent < intentRejectCutoff {
		p = intent
	}
	isArticle := p >= 0.5
	enabled := hasRegion || wantRich

	var titleCand *features.Candidate
	var titleProb float64
	var dateCand *features.Candidate
	var dateProb float64
	var allNames []scoredAuthor
	presence := 0.0

	if enabled {
		titleCand, titleProb = bestCandidate(doc.Title, ens.Title)
		dateCand, dateProb = bestCandidate(filterPublicationDates(doc, opts.URL), ens.Date)
		for i := range doc.Author {
			ap := ens.Author.Predict(doc.Author[i].X)
			if ap > presence {
				presence = ap
			}
			allNames = append(allNames, scoredAuthor{value: doc.Author[i].Value, prob: ap})
		}
	}
	if !enabled {
		selected = []int{}
	}
	if recovered != nil && len(selected) == 0 {
		for k := recovered.start; k <= recovered.end; k++ {
			selected = append(selected, k)
		}
	}
	if hasRegion && len(selected) == 0 {
		for i := range doc.Blocks {
			b := &doc.Blocks[i]
			if !b.IsHidden && !b.Context.InNav && !b.Context.InFooter && !b.Context.InButton &&
				b.LinkWordCount*2 < b.WordCount && ens.Passage.Predict(doc.Body[i]) >= 0.5 {
				selected = append(selected, i)
			}
		}
	}
	if hasRegion && len(selected) <= 1 {
		short := len(selected) == 0 || doc.Blocks[selected[0]].WordCount < 5
		if short {
			var found []int
			for i := range doc.Blocks {
				b := &doc.Blocks[i]
				if b.Context.InArticle && (b.Tag == "div" || b.Tag == "p") && isProse(b) && b.WordCount >= 80 && scores[i] >= 0.35 {
					found = append(found, i)
				}
			}
			if len(found) == 1 {
				selected = found
			}
		}
	}

	needClip := recovered == nil || (recovered.brief && (doc.Doc[6] <= 1 || len(selected) == 1))
	clipped := mass > 0 && needClip && hasRegion && len(selected) > 0 && ens.Complete.Predict(doc.Doc[:]) < 0.5
	if hasRegion && len(selected) > 0 {
		selected = continueSection(doc.Blocks, selected, scores)
		selected = restoreProse(doc, selected, scores)
		if clipped && len(selected) > 1 {
			selected = trimDetached(doc.Blocks, selected, scores)
		}
	}
	var boiler map[*dom.Node]bool
	if len(selected) > 0 {
		selected, boiler = articleContent(doc, selected, candVal(titleCand))
	}

	bodyConf := 0.0
	if len(selected) > 0 {
		sum := 0.0
		for _, i := range selected {
			sum += scores[i]
		}
		bodyConf = sum / float64(len(selected))
	}
	if selected == nil {
		selected = []int{}
	}

	res := &Result{
		ModelVersion:        ModelVersion,
		IsArticle:           isArticle,
		IsArticleConfidence: conf(isArticle, p),
		TitleConfidence:     titleProb,
		Authors:             []string{},
		AuthorConfidences:   []float64{},
		BodyConfidence:      bodyConf,
		BodyBlockIDs:        selected,
		rich:                wantRich,
	}
	if titleCand != nil && titleCand.Value != "" {
		v := titleCand.Value
		res.Title = &v
	}
	if enabled {
		pv := presence
		res.AuthorPresence = &pv
	}
	if dateCand != nil && dateProb >= 0.5 {
		v := dateCand.Value
		r := dateCand.Raw
		res.PublishedAt = &v
		res.PublishedAtRaw = &r
		res.PublishedAtConfidence = dateProb
	} else {
		res.PublishedAtConfidence = 1.0 - dateProb
	}

	var overrides metaOverrides
	if enabled {
		overrides = refineMetadata(doc, res, allNames, opts.URL)
	}
	if len(res.Authors) > 0 && res.BylineConfidence == 0 {
		res.BylineConfidence = presence
	} else if len(res.Authors) == 0 {
		res.BylineConfidence = 1.0 - presence
	}

	fallbackBody := ""
	if len(selected) > 0 {
		parts := make([]string, 0, len(selected))
		for _, idx := range selected {
			if txt := strings.TrimSpace(doc.Blocks[idx].Text); txt != "" {
				parts = append(parts, txt)
			}
		}
		fallbackBody = strings.Join(parts, "\n\n")
	}
	if wantText && fallbackBody != "" {
		joined := fallbackBody
		res.BodyText = &joined
	}

	if wantRich {
		pubRaw, pubISO, titleStr := "", "", ""
		if res.PublishedAtRaw != nil {
			pubRaw = *res.PublishedAtRaw
		}
		if res.PublishedAt != nil {
			pubISO = *res.PublishedAt
		}
		if res.Title != nil {
			titleStr = *res.Title
		}
		notes := render.CollectNotes(doc.Root.Order, opts.URL)
		mainNode, bounds := selectDocumentRange(doc, selected, notes, clipped, ens.Root, boiler)
		rich := render.RenderDocument(render.DocOptions{
			Root:         doc.Root,
			URL:          opts.URL,
			Meta:         doc.Meta,
			Schema:       doc.Meta.SchemaOrgData,
			Blocks:       doc.Blocks,
			BodyBlockIDs: selected,
			IsArticle:    res.IsArticle,
			Title:        titleStr,
			Authors:      res.Authors,
			PublishedAt:  pubISO,
			PublishedRaw: pubRaw,
			FallbackBody: fallbackBody,
			WantHTML:     wantHTML,
			WantMarkdown: wantMD,
			Main:         mainNode,
			Bounds:       bounds,
			Notes:        notes,
		})

		authorStr := strings.Join(res.Authors, ", ")
		if overrides.hasAuthor {
			authorStr = overrides.author
		}
		siteStr := rich.Site
		if overrides.hasSite {
			siteStr = overrides.site
		}
		pubStr := pubISO
		if pubStr == "" && pubRaw != "" {
			pubStr = pubRaw
		}
		if overrides.hasPublished {
			pubStr = overrides.published
		}
		if wantText && rich.BodyText != "" {
			bt := rich.BodyText
			res.BodyText = &bt
		}
		wc := rich.WordCount
		pt := time.Since(start).Milliseconds()
		res.Author = &authorStr
		res.Published = &pubStr
		res.Site = &siteStr
		res.Domain = &rich.Domain
		res.Description = &rich.Description
		res.Language = &rich.Language
		res.Favicon = &rich.Favicon
		res.WordCount = &wc
		res.ExtractorType = &rich.ExtractorType
		res.Image = rich.Image
		imgs := rich.Images
		embeds := rich.Embeds
		codes := rich.CodeBlocks
		eqs := rich.Equations
		charts := rich.Charts
		fns := rich.Footnotes
		mtags := rich.MetaTags
		res.Images = &imgs
		res.Embeds = &embeds
		res.CodeBlocks = &codes
		res.Equations = &eqs
		res.Charts = &charts
		res.Footnotes = &fns
		res.MetaTags = &mtags
		schema := doc.Meta.SchemaOrgData
		if schema == nil {
			schema = []any{}
		}
		res.SchemaOrgData = &schema
		if wantHTML {
			htmlVal := rich.HTML
			res.HTML = &htmlVal
		}
		if wantMD {
			md := rich.Markdown
			if opts.Frontmatter {
				md = withFrontmatter(res, opts.URL, md)
			}
			res.Markdown = &md
		}
		res.ParseTime = &pt
	}

	return res, nil
}

func resolveFormats(formats []Format) (wantText, wantMD, wantHTML bool) {
	if len(formats) == 0 {
		return true, false, false
	}
	for _, f := range formats {
		switch f {
		case FormatText:
			wantText = true
		case FormatMarkdown:
			wantMD = true
		case FormatHTML:
			wantHTML = true
		}
	}
	if !wantText && !wantMD && !wantHTML {
		return true, false, false
	}
	return wantText, wantMD, wantHTML
}

func bestCandidate(cands []features.Candidate, forest *model.Forest) (*features.Candidate, float64) {
	var best *features.Candidate
	bestP := -1.0
	for i := range cands {
		p := forest.Predict(cands[i].X)
		if best == nil || p > bestP {
			best = &cands[i]
			bestP = p
		}
	}
	if best == nil {
		return nil, 0
	}
	return best, bestP
}

func passageScores(doc *features.Document, raw []float64, passage *model.Forest) ([]float64, int) {
	alt := make([]float64, len(raw))
	hasAlt := make([]bool, len(raw))
	mass, added, lost := 0, 0, 0
	for i, s := range raw {
		b := &doc.Blocks[i]
		w := b.WordCount - b.LinkWordCount
		if s >= 0.5 {
			mass += b.WordCount
		} else if w >= 15 && !b.IsHidden && !b.Context.HasChrome("comment") &&
			!b.Context.HasChrome("sidebar") && b.Unique && !dom.HeadingTags[b.Tag] {
			ap := passage.Predict(doc.Body[i])
			alt[i] = ap
			hasAlt[i] = true
			if ap >= 0.5 {
				added += w
			}
		}
	}
	if mass > 0 && added == 0 {
		return raw, mass
	}
	if mass > 0 && added <= mass/4 {
		for i, s := range raw {
			b := &doc.Blocks[i]
			w := b.WordCount - b.LinkWordCount
			if s >= 0.5 && w >= 15 {
				ap := passage.Predict(doc.Body[i])
				alt[i] = ap
				hasAlt[i] = true
				if ap < 0.25 {
					lost += w
				}
			}
		}
		if added+lost <= mass/4 {
			return raw, mass
		}
	}
	out := make([]float64, len(raw))
	for i, s := range raw {
		b := &doc.Blocks[i]
		if mass > 0 && ((s >= 0.85 && b.Tag == "p") ||
			(!b.Unique && b.WordCount >= 15) ||
			b.Context.HasChrome("comment") ||
			(b.WordCount < 15 && s < 0.25 && (i == len(raw)-1 || i == 0))) {
			out[i] = s
			continue
		}
		ap := alt[i]
		if !hasAlt[i] {
			ap = passage.Predict(doc.Body[i])
		}
		out[i] = (2*ap + s) / 3.0
	}
	return out, mass
}

var (
	citeSkipRe    = regexp.MustCompile(`(?i)(?:^|[\s_-])(?:related|recommend(?:ed|ations)?|more-stories|read-next|footnotes?|endnotes?|references|bibliography|reflist|citation|cite[-_]note|infobox|doc-noteref|fn\d+|updated-at|updated-time)(?:$|[\s_:-])`)
	updatedPrefRe = regexp.MustCompile(`(?i)(?:updated|modified|revised)\s*(?:on|at)?\s*[:·-]?\s*$`)
	adShortcodeRe = regexp.MustCompile(`(?i)^\[adinserter\b[^\]]*\]$`)
	printCloseRe  = regexp.MustCompile(`^(?:打印本页|关闭窗口)(?:\s+(?:打印本页|关闭窗口))*$`)
	relatedLinkRe = regexp.MustCompile(`(?i)^(?:related|read (?:more|next)|see also):`)
	sourceLineRe  = regexp.MustCompile(`^(?:发布时间|发布日期|发文日期|信息来源)\s*[：:]`)
	closingCredRe = regexp.MustCompile(`^(?:[（(]?责任编辑[：:\s]|责编[：:\s]|【?免责声明[】：:]|(?:热门|相关)推荐$)`)
	copyrightRe   = regexp.MustCompile(`(?i)版权|著作权|copyright|©`)
)

func filterPublicationDates(doc *features.Document, pageURL string) []features.Candidate {
	var articles []*dom.Node
	var h1 *dom.Node
	var nested map[*dom.Node]bool
	out := make([]features.Candidate, 0, len(doc.Date))
	for _, c := range doc.Date {
		if c.Node == nil || c.Bits[0] == 1 || c.Bits[1] == 1 || c.Bits[4] == 1 || c.Bits[9] == 1 {
			out = append(out, c)
			continue
		}
		path := append([]*dom.Node{c.Node}, c.Node.Ancestors()...)
		var art *dom.Node
		artCount := 0
		for _, n := range path {
			if n.Tag == "article" {
				if art == nil {
					art = n
				}
				artCount++
			}
		}
		if art != nil {
			if articles == nil {
				articles = doc.Root.FindAll("article", nil)
				h1 = doc.Root.Find("h1", nil)
			}
			if len(articles) > 1 && nested == nil {
				nested = make(map[*dom.Node]bool)
				for idx, p := range articles {
					if idx+1 < len(articles) && articles[idx+1].NodeID <= p.Stop {
						nested[p] = true
					}
				}
			}
			if len(articles) > 1 && art.Find("h1", nil) == nil {
				selfLink := false
				if pageURL != "" {
					for _, n := range path {
						if n.Tag == "a" && n.Attrs["href"] != "" && render.ResolveURL(n.Attrs["href"], pageURL) == pageURL {
							selfLink = true
							break
						}
					}
				}
				if !selfLink {
					lessThan2P := len(art.FindAll("p", nil)) < 2
					cardAfterH1 := (h1 != nil && h1.NodeID < art.NodeID) || (h1 == nil && art.Find("a", nil) != nil)
					if artCount > 1 || (!nested[art] && lessThan2P && cardAfterH1) {
						continue
					}
				}
			}
		}
		skip := false
		for _, n := range path {
			if n.Tag == "cite" || n.Attrs["itemprop"] == "dateModified" {
				skip = true
				break
			}
			if n.Tag != "html" && n.Tag != "body" && n.Tag != "main" {
				sig := strings.Join([]string{n.Attrs["class"], n.Attrs["id"], n.Attrs["role"], n.Attrs["itemprop"]}, " ")
				if citeSkipRe.MatchString(sig) {
					skip = true
					break
				}
			}
		}
		if skip {
			continue
		}
		line := c.Node
		if c.Node.Tag == "time" && c.Node.Parent != nil {
			line = c.Node.Parent
		}
		val := ""
		if line.Stop-line.NodeID < 24 {
			val = line.ReadableText(false)
		} else {
			val = c.Node.ReadableText(false)
		}
		if rs := []rune(val); len(rs) > 360 {
			val = string(rs[:360])
		}
		prefix := val
		if pos := strings.Index(val, c.Raw); pos >= 0 {
			prefix = val[:pos]
		} else if c.Node != line {
			nodeTxt := c.Node.ReadableText(false)
			if nodeTxt != "" {
				if p, _, ok := strings.Cut(val, nodeTxt); ok {
					prefix = p
				}
			}
		}
		if updatedPrefRe.MatchString(prefix) || (line.Tag == "p" && line.Find("sup", nil) != nil && supPrefixRe.MatchString(prefix)) {
			continue
		}
		out = append(out, c)
	}
	return out
}

func sameSlice(a, b []float64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func yamlQuote(s string) string {
	b, _ := json.Marshal(s)
	var out strings.Builder
	for _, r := range string(b) {
		if (r >= 0x7f && r <= 0x9f) || r == 0x2028 || r == 0x2029 || r == 0xfffe || r == 0xffff {
			fmt.Fprintf(&out, `\u%04x`, r)
		} else {
			out.WriteRune(r)
		}
	}
	return out.String()
}

func withFrontmatter(res *Result, sourceURL, md string) string {
	var lines []string
	if res.Title != nil && *res.Title != "" {
		lines = append(lines, "title: "+yamlQuote(*res.Title))
	}
	if res.Author != nil && *res.Author != "" {
		lines = append(lines, "author: "+yamlQuote(*res.Author))
	} else if len(res.Authors) > 0 {
		lines = append(lines, "author: "+yamlQuote(strings.Join(res.Authors, ", ")))
	}
	if res.Site != nil && *res.Site != "" {
		lines = append(lines, "site: "+yamlQuote(*res.Site))
	}
	if res.PublishedAt != nil && *res.PublishedAt != "" {
		lines = append(lines, "published: "+yamlQuote(*res.PublishedAt))
	}
	if sourceURL != "" {
		if u, err := neturl.Parse(sourceURL); err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.User == nil {
			lines = append(lines, "source: "+yamlQuote(sourceURL))
		}
	}
	if res.Domain != nil && *res.Domain != "" {
		lines = append(lines, "domain: "+yamlQuote(*res.Domain))
	}
	if res.Language != nil && *res.Language != "" {
		lines = append(lines, "language: "+yamlQuote(*res.Language))
	}
	wc := 0
	if res.WordCount != nil {
		wc = *res.WordCount
	}
	lines = append(lines, fmt.Sprintf("word_count: %d", wc))
	return "---\n" + strings.Join(lines, "\n") + "\n---\n\n" + md
}

func candVal(c *features.Candidate) string {
	if c == nil {
		return ""
	}
	return c.Value
}

func conf(positive bool, p float64) float64 {
	if positive {
		return p
	}
	return 1.0 - p
}
