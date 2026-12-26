package meta

import (
	"encoding/json"
	"html"
	"regexp"
	"strings"
	"unicode"

	"github.com/SakurazukiRio/webxtract/packages/go-webxtract/internal/dom"
)

// MetaAuthor 保存从 <meta> 标签提取的作者信息。
type MetaAuthor struct {
	SourceKey string
	Value     string
	IsURL     bool
	InHead    bool
}

// MetaDate 保存从 <meta> 标签提取的时间戳信息。
type MetaDate struct {
	SourceKey      string
	RawValue       string
	IsModifiedOnly bool
	InHead         bool
}

// JSONLDAuthor 保存从 JSON-LD 解析出的作者实体。
type JSONLDAuthor struct {
	Name       string
	EntityType string
	URL        string
}

// JSONLDArticle 保存从 JSON-LD 解析出的 Article/WebPage 记录。
type JSONLDArticle struct {
	Types          []string
	InHead         bool
	IsArticleType  bool
	StructuredBody string
	Headline       string
	Name           string
	URL            string
	Authors        []JSONLDAuthor
	DatePublished  string
	DateModified   string
	DateCreated    string
}

// Metadata 汇总 <title>、canonical/OG/Twitter meta 以及 JSON-LD 实体信息。
type Metadata struct {
	PageTitle         string
	PageTitleStripped string
	OGTitle           string
	TwitterTitle      string
	OGSiteName        string
	OGType            string
	CanonicalURL      string
	OGURL             string
	JSONLDArticles    []JSONLDArticle
	MetaAuthors       []MetaAuthor
	MetaDates         []MetaDate
	SchemaOrgData     []any
}

var (
	wsRe              = regexp.MustCompile(`\s+`)
	urlPrefixRe       = regexp.MustCompile(`(?i)^(?:https?://|//|/)`)
	htmlCommentWrapRe = regexp.MustCompile(`(?s)^\s*<!--\s*(.*?)\s*-->\s*$`)
	cdataWrapRe       = regexp.MustCompile(`(?s)^\s*<!\[CDATA\[\s*(.*?)\s*\]\]>\s*$`)
	trailingCommaRe   = regexp.MustCompile(`,\s*([}\]])`)
	controlCharRe     = regexp.MustCompile(`[\x00-\x08\x0b\x0c\x0e-\x1f]`)
	twitterLabelRe    = regexp.MustCompile(`(?i)^twitter:label(\d+)$`)
	twitterDataRe     = regexp.MustCompile(`(?i)^twitter:data(\d+)$`)
	twitterAuthorRe   = regexp.MustCompile(`(?i)^(?:written\s+by|authors?|by)\s*:?$`)
	strongSepRe       = regexp.MustCompile(`\s+(?:\||::|»|·|•)\s+`)
	dashSepRe         = regexp.MustCompile(`\s+(?:—|–|-)\s+`)
	anySepRe          = regexp.MustCompile(`\s+(?:\||::|»|·|•|—|–|-)\s+`)
	siteIndicatorRe   = regexp.MustCompile(`(?i)\b(?:blog|engineering|developers?|tech(?:nical|nology)?|talks?|labs?|news|journal|insights|docs|documentation|magazine|press|dev|io)\b|\.(?:com|dev|io|org|net|ai|co)\b`)
	notSiteSubtitleRe = regexp.MustCompile(`(?i)^(?:part\s+\d+|chapter\s+\d+|episode\s+\d+|vol\.?\s*\d+|jan(?:uary)?|feb(?:ruary)?|mar(?:ch)?|apr(?:il)?|may|jun(?:e)?|jul(?:y)?|aug(?:ust)?|sep(?:t(?:ember)?)?|oct(?:ober)?|nov(?:ember)?|dec(?:ember)?|q[1-4]\s+\d{4}|20\d{2}|19\d{2}|overview|introduction|intro|summary|conclusion|faq|guide|tutorial|update|updates|release\s+notes?|a\s+deep\s+dive|deep\s+dive|an\s+introduction|what'?s\s+new)\b`)
	nonAlnumCmpRe     = regexp.MustCompile(`[^a-z0-9]+`)
)

var articleTypes = map[string]bool{
	"Article": true, "BlogPosting": true, "NewsArticle": true, "TechArticle": true,
	"SocialMediaPosting": true, "ScholarlyArticle": true, "Report": true,
	"OpinionNewsArticle": true, "AnalysisNewsArticle": true, "AdvertiserContentArticle": true,
	"SatiricalArticle": true, "AskPublicNewsArticle": true, "BackgroundNewsArticle": true,
	"ReportageNewsArticle": true, "ReviewNewsArticle": true, "LiveBlogPosting": true,
	"DiscussionForumPosting": true, "Posting": true,
}

var webPageTypes = map[string]bool{
	"WebPage": true, "ItemPage": true, "CollectionPage": true,
}

var orgTypes = map[string]bool{
	"Organization": true, "NewsMediaOrganization": true, "Corporation": true,
	"EducationalOrganization": true, "GovernmentOrganization": true,
	"LocalBusiness": true, "Brand": true, "NGO": true, "PerformingGroup": true, "Project": true,
}

var metaAuthorKeys = map[string]bool{
	"author": true, "authors": true, "article:author": true, "dc.creator": true,
	"dcterms.creator": true, "parsely-author": true, "sailthru.author": true,
	"citation_author": true, "creator": true,
}

var metaPublishedDateKeys = map[string]bool{
	"article:published_time": true, "article:published": true, "og:published_time": true,
	"datepublished": true, "publishdate": true, "publish_date": true, "pubdate": true,
	"firstpublishedtime": true, "dc.date": true, "dc.date.issued": true,
	"dcterms.created": true, "dcterms.issued": true, "datecreated": true,
	"published_at": true, "parsely-pub-date": true, "sailthru.date": true,
	"citation_publication_date": true, "citation_online_date": true,
}

var metaModifiedDateKeys = map[string]bool{
	"article:modified_time": true, "article:modified": true, "datemodified": true,
	"og:updated_time": true, "og:modified_time": true, "last-modified": true,
	"lastmodifiedtime": true, "dcterms.modified": true, "revised": true,
}

var brandNoiseWords = map[string]bool{
	"the": true, "blog": true, "engineering": true, "tech": true, "technical": true, "official": true,
}

func cleanText(val string) string {
	s := strings.TrimSpace(wsRe.ReplaceAllString(html.UnescapeString(val), " "))
	return s
}

func normCompare(val string) string {
	return strings.TrimSpace(nonAlnumCmpRe.ReplaceAllString(strings.ToLower(val), " "))
}

func filterBrandNoise(s string) string {
	var out []string
	for _, w := range strings.Split(s, " ") {
		if w != "" && !brandNoiseWords[w] {
			out = append(out, w)
		}
	}
	return strings.Join(out, " ")
}

func matchesSiteName(seg, siteName string) bool {
	sn := normCompare(seg)
	sit := normCompare(siteName)
	if sn == "" || sit == "" {
		return false
	}
	if sn == sit {
		return true
	}
	if sc, stc := filterBrandNoise(sn), filterBrandNoise(sit); sc != "" && stc != "" && sc == stc {
		return true
	}
	if len(strings.Split(sn, " ")) <= 5 {
		if strings.Contains(" "+sn+" ", " "+sit+" ") || strings.Contains(" "+sit+" ", " "+sn+" ") {
			return true
		}
	}
	return false
}

func looksLikeBrandToken(segment string) bool {
	seg := strings.TrimSpace(segment)
	if seg == "" || len(seg) > 35 || notSiteSubtitleRe.MatchString(seg) {
		return false
	}
	if siteIndicatorRe.MatchString(seg) {
		return true
	}
	words := strings.Fields(seg)
	if len(words) >= 1 && len(words) <= 2 {
		allBrand := true
		for _, w := range words {
			first := w[0]
			if !((first >= 'A' && first <= 'Z') || (first >= '0' && first <= '9')) || strings.HasSuffix(w, "?") || strings.HasSuffix(w, ".") {
				allBrand = false
				break
			}
		}
		return allBrand
	}
	return false
}

// StripSiteName 从 <title> 中剥离站点品牌后缀或前缀。
func StripSiteName(title, siteName string) string {
	cleaned := strings.TrimSpace(wsRe.ReplaceAllString(title, " "))
	if cleaned == "" {
		return ""
	}
	if sc := strings.TrimSpace(wsRe.ReplaceAllString(siteName, " ")); sc != "" {
		matches := anySepRe.FindAllStringIndex(cleaned, -1)
		if len(matches) > 0 {
			last := matches[len(matches)-1]
			left := strings.TrimSpace(cleaned[:last[0]])
			right := strings.TrimSpace(cleaned[last[1]:])
			if left != "" && right != "" && matchesSiteName(right, sc) && len(left) >= 2 {
				return left
			}
			first := matches[0]
			prefix := strings.TrimSpace(cleaned[:first[0]])
			rest := strings.TrimSpace(cleaned[first[1]:])
			if prefix != "" && rest != "" && matchesSiteName(prefix, sc) && len(rest) >= len(prefix) && len(strings.Fields(rest)) >= 2 {
				return rest
			}
		}
	}

	if strong := strongSepRe.FindAllStringIndex(cleaned, -1); len(strong) > 0 {
		last := strong[len(strong)-1]
		left := strings.TrimSpace(cleaned[:last[0]])
		right := strings.TrimSpace(cleaned[last[1]:])
		if left != "" && right != "" && !notSiteSubtitleRe.MatchString(right) && len(right) <= 45 && len(strings.Fields(right)) <= 5 && (len(strings.Fields(left)) >= 2 || len(left) >= 12) {
			return left
		}
		first := strong[0]
		prefix := strings.TrimSpace(cleaned[:first[0]])
		rest := strings.TrimSpace(cleaned[first[1]:])
		if prefix != "" && rest != "" && !notSiteSubtitleRe.MatchString(prefix) && len(prefix) <= 25 && len(strings.Fields(prefix)) <= 3 && len(strings.Fields(rest)) >= 4 && !strings.HasSuffix(prefix, "?") && !strings.HasSuffix(prefix, "!") && !strings.HasSuffix(prefix, ":") && (siteIndicatorRe.MatchString(prefix) || len(prefix)*2 <= len(rest)) {
			return rest
		}
	}

	if dash := dashSepRe.FindAllStringIndex(cleaned, -1); len(dash) > 0 {
		last := dash[len(dash)-1]
		left := strings.TrimSpace(cleaned[:last[0]])
		right := strings.TrimSpace(cleaned[last[1]:])
		if left != "" && right != "" && len(strings.Fields(left)) >= 3 && looksLikeBrandToken(right) {
			return left
		}
	}

	// 拆分“中文标题_站点品牌”形式（对齐 JS CJK_UNDERSCORE_SEP_RE 环视正则）。
	cjkParts := splitHanUnderscore(cleaned)
	if len(cjkParts) >= 2 {
		first := strings.TrimSpace(cjkParts[0])
		allShort := true
		for _, p := range cjkParts[1:] {
			l := len([]rune(strings.TrimSpace(p)))
			if l == 0 || l > 16 {
				allShort = false
				break
			}
		}
		if len([]rune(first)) >= 6 && allShort {
			return first
		}
	}
	return cleaned
}

func splitHanUnderscore(s string) []string {
	runes := []rune(s)
	var parts []string
	start := 0
	for i := 1; i < len(runes)-1; i++ {
		if runes[i] == '_' && unicode.Is(unicode.Han, runes[i-1]) && unicode.Is(unicode.Han, runes[i+1]) {
			parts = append(parts, string(runes[start:i]))
			start = i + 1
		}
	}
	parts = append(parts, string(runes[start:]))
	return parts
}

func isInHead(node *dom.Node, bodyID int) bool {
	for _, anc := range node.Ancestors() {
		if anc.Tag == "head" {
			return true
		}
		if anc.Tag == "body" {
			return false
		}
	}
	return bodyID > 0 && node.NodeID < bodyID
}

// Extract 提取全部结构化 HTML 元数据与 JSON-LD 文章记录。
func Extract(root *dom.Node) *Metadata {
	body := root.Find("body", nil)
	bodyID := 0
	if body != nil {
		bodyID = body.NodeID
	}

	skipSVGMath := map[string]bool{"svg": true, "math": true}
	var headTitle, fallbackTitle string
	for _, tn := range root.FindAll("title", skipSVGMath) {
		t := cleanText(tn.RawText())
		if t == "" {
			continue
		}
		if isInHead(tn, bodyID) {
			if headTitle == "" {
				headTitle = t
			}
		} else if fallbackTitle == "" {
			fallbackTitle = t
		}
	}
	pageTitle := headTitle
	if pageTitle == "" {
		pageTitle = fallbackTitle
	}

	var canonHead, canonBody string
	for _, ln := range root.FindAll("link", nil) {
		for _, rel := range strings.Fields(strings.ToLower(ln.Attrs["rel"])) {
			if rel == "canonical" {
				if href := strings.TrimSpace(ln.Attrs["href"]); href != "" {
					if isInHead(ln, bodyID) {
						if canonHead == "" {
							canonHead = href
						}
					} else if canonBody == "" {
						canonBody = href
					}
				}
				break
			}
		}
	}

	ogHead := map[string]string{}
	ogBody := map[string]string{}
	twLabels := map[string]string{}
	twLabelsAny := map[string]string{}
	type twDataEntry struct {
		idx    string
		val    string
		inHead bool
	}
	var twData []twDataEntry
	var metaAuthors []MetaAuthor
	var metaDates []MetaDate

	for _, mn := range root.FindAll("meta", nil) {
		content := cleanText(mn.Attrs["content"])
		if content == "" {
			continue
		}
		inH := isInHead(mn, bodyID)
		var keys []string
		for _, attr := range []string{"name", "property", "itemprop", "http-equiv"} {
			k := strings.ToLower(strings.TrimSpace(mn.Attrs[attr]))
			if k != "" {
				dup := false
				for _, ex := range keys {
					if ex == k {
						dup = true
						break
					}
				}
				if !dup {
					keys = append(keys, k)
				}
			}
		}
		for _, key := range keys {
			switch key {
			case "og:title", "twitter:title", "og:site_name", "og:type", "og:url":
				bkt := ogBody
				if inH {
					bkt = ogHead
				}
				if _, ok := bkt[key]; !ok {
					bkt[key] = content
				}
			}
			if metaAuthorKeys[key] {
				metaAuthors = append(metaAuthors, MetaAuthor{
					SourceKey: key,
					Value:     content,
					IsURL:     urlPrefixRe.MatchString(content),
					InHead:    inH,
				})
			}
			if metaPublishedDateKeys[key] {
				metaDates = append(metaDates, MetaDate{SourceKey: key, RawValue: content, InHead: inH})
			} else if metaModifiedDateKeys[key] {
				metaDates = append(metaDates, MetaDate{SourceKey: key, RawValue: content, IsModifiedOnly: true, InHead: inH})
			}
			if ml := twitterLabelRe.FindStringSubmatch(key); ml != nil {
				flag := "0"
				if inH {
					flag = "1"
				}
				twLabels[ml[1]+":"+flag] = content
				if _, ok := twLabelsAny[ml[1]]; !ok {
					twLabelsAny[ml[1]] = content
				}
			} else if md := twitterDataRe.FindStringSubmatch(key); md != nil {
				twData = append(twData, twDataEntry{idx: md[1], val: content, inHead: inH})
			}
		}
	}

	seenTW := map[string]bool{}
	for _, entry := range twData {
		flag := "0"
		if entry.inHead {
			flag = "1"
		}
		lbl, ok := twLabels[entry.idx+":"+flag]
		if !ok {
			lbl = twLabelsAny[entry.idx]
		}
		if lbl == "" || !twitterAuthorRe.MatchString(strings.TrimSpace(lbl)) {
			continue
		}
		dk := entry.idx + "\x00" + entry.val
		if seenTW[dk] {
			continue
		}
		seenTW[dk] = true
		metaAuthors = append(metaAuthors, MetaAuthor{
			SourceKey: "twitter:data" + entry.idx,
			Value:     entry.val,
			IsURL:     urlPrefixRe.MatchString(entry.val),
			InHead:    entry.inHead,
		})
	}

	pick := func(k string) string {
		if v, ok := ogHead[k]; ok {
			return v
		}
		return ogBody[k]
	}
	siteName := pick("og:site_name")
	canon := canonHead
	if canon == "" {
		canon = canonBody
	}
	jsonld, schema := extractJSONLD(root, bodyID)
	stripped := ""
	if pageTitle != "" {
		stripped = StripSiteName(pageTitle, siteName)
	}
	return &Metadata{
		PageTitle:         pageTitle,
		PageTitleStripped: stripped,
		OGTitle:           pick("og:title"),
		TwitterTitle:      pick("twitter:title"),
		OGSiteName:        siteName,
		OGType:            pick("og:type"),
		CanonicalURL:      canon,
		OGURL:             pick("og:url"),
		JSONLDArticles:    jsonld,
		MetaAuthors:       metaAuthors,
		MetaDates:         metaDates,
		SchemaOrgData:     schema,
	}
}

func escapeRawControlsInJSONStrings(text string) string {
	var b strings.Builder
	b.Grow(len(text))
	inStr, esc := false, false
	for i := 0; i < len(text); i++ {
		ch := text[i]
		if inStr {
			if esc {
				b.WriteByte(ch)
				esc = false
			} else if ch == '\\' {
				b.WriteByte(ch)
				esc = true
			} else if ch == '"' {
				b.WriteByte(ch)
				inStr = false
			} else if ch == '\n' {
				b.WriteString(`\n`)
			} else if ch == '\r' {
				b.WriteString(`\r`)
			} else if ch == '\t' {
				b.WriteString(`\t`)
			} else if ch < 0x20 {
				b.WriteByte(' ')
			} else {
				b.WriteByte(ch)
			}
		} else {
			if ch == '"' {
				inStr = true
			}
			b.WriteByte(ch)
		}
	}
	return b.String()
}

func parseJSONRelaxed(raw string) any {
	text := strings.TrimSpace(raw)
	if text == "" {
		return nil
	}
	var v any
	if json.Unmarshal([]byte(text), &v) == nil {
		return v
	}
	if json.Unmarshal([]byte(escapeRawControlsInJSONStrings(text)), &v) == nil {
		return v
	}
	cleaned := text
	if m := htmlCommentWrapRe.FindStringSubmatch(cleaned); m != nil {
		cleaned = m[1]
	}
	if m := cdataWrapRe.FindStringSubmatch(cleaned); m != nil {
		cleaned = m[1]
	}
	cleaned = trailingCommaRe.ReplaceAllString(controlCharRe.ReplaceAllString(escapeRawControlsInJSONStrings(cleaned), " "), "$1")
	if json.Unmarshal([]byte(cleaned), &v) == nil {
		return v
	}
	if strings.Contains(cleaned, "&quot;") || strings.Contains(cleaned, "&#34;") {
		if json.Unmarshal([]byte(escapeRawControlsInJSONStrings(html.UnescapeString(cleaned))), &v) == nil {
			return v
		}
	}
	return nil
}

func normalizeTypes(raw any) []string {
	var items []string
	switch v := raw.(type) {
	case string:
		items = []string{v}
	case []any:
		for _, el := range v {
			if s, ok := el.(string); ok {
				items = append(items, s)
			}
		}
	}
	var out []string
	for _, item := range items {
		t := strings.TrimSpace(item)
		if idx := strings.LastIndexByte(t, '/'); idx >= 0 {
			t = t[idx+1:]
		}
		if t == "" {
			continue
		}
		dup := false
		for _, ex := range out {
			if ex == t {
				dup = true
				break
			}
		}
		if !dup {
			out = append(out, t)
		}
	}
	return out
}

func indexJSONLDIDs(obj any, idIndex map[string]map[string]any, depth int) {
	if depth > 25 || obj == nil {
		return
	}
	switch v := obj.(type) {
	case []any:
		for _, item := range v {
			indexJSONLDIDs(item, idIndex, depth+1)
		}
	case map[string]any:
		if rawID, ok := v["@id"].(string); ok && strings.TrimSpace(rawID) != "" {
			k := strings.TrimSpace(rawID)
			if existing, exists := idIndex[k]; !exists {
				cp := make(map[string]any, len(v))
				for fk, fv := range v {
					cp[fk] = fv
				}
				idIndex[k] = cp
			} else {
				for fk, fv := range v {
					if cur, ok := existing[fk]; !ok || isEmptyJSONVal(cur) {
						existing[fk] = fv
					} else if fk == "@type" && isEmptyJSONVal(cur) && fv != nil {
						existing[fk] = fv
					}
				}
			}
		}
		for _, fv := range v {
			indexJSONLDIDs(fv, idIndex, depth+1)
		}
	}
}

func isEmptyJSONVal(v any) bool {
	if v == nil {
		return true
	}
	switch x := v.(type) {
	case string:
		return x == ""
	case []any:
		return len(x) == 0
	}
	return false
}

func resolveEntity(obj map[string]any, idIndex map[string]map[string]any) map[string]any {
	rawID, ok := obj["@id"].(string)
	if !ok || strings.TrimSpace(rawID) == "" {
		return obj
	}
	target, exists := idIndex[strings.TrimSpace(rawID)]
	if !exists {
		return obj
	}
	merged := make(map[string]any, len(target)+len(obj))
	for k, v := range target {
		merged[k] = v
	}
	for k, v := range obj {
		if !isEmptyJSONVal(v) {
			merged[k] = v
		}
	}
	return merged
}

func extractFirstStr(val any) string {
	switch v := val.(type) {
	case string:
		return cleanText(v)
	case []any:
		for _, item := range v {
			if s := extractFirstStr(item); s != "" {
				return s
			}
		}
	case map[string]any:
		for _, k := range []string{"@value", "name", "text"} {
			if s := extractFirstStr(v[k]); s != "" {
				return s
			}
		}
	}
	return ""
}

func extractURLStr(val any) string {
	switch v := val.(type) {
	case string:
		return strings.TrimSpace(v)
	case []any:
		for _, item := range v {
			if s := extractURLStr(item); s != "" {
				return s
			}
		}
	case map[string]any:
		for _, k := range []string{"url", "@id"} {
			if s := extractURLStr(v[k]); s != "" {
				return s
			}
		}
	}
	return ""
}

func extractJSONLDAuthors(raw any, idIndex map[string]map[string]any, depth int) []JSONLDAuthor {
	if depth > 8 || raw == nil {
		return nil
	}
	switch v := raw.(type) {
	case string:
		if nm := cleanText(v); nm != "" {
			return []JSONLDAuthor{{Name: nm, EntityType: "Unknown"}}
		}
	case []any:
		var out []JSONLDAuthor
		for _, item := range v {
			out = append(out, extractJSONLDAuthors(item, idIndex, depth+1)...)
		}
		return out
	case map[string]any:
		resolved := resolveEntity(v, idIndex)
		types := normalizeTypes(resolved["@type"])
		entityType := "Unknown"
		for _, t := range types {
			if t == "Person" {
				entityType = "Person"
				break
			}
			if orgTypes[t] {
				entityType = "Organization"
			}
		}
		u := extractURLStr(resolved["url"])
		if u == "" {
			if cid, ok := resolved["@id"].(string); ok {
				cid = strings.TrimSpace(cid)
				if (strings.HasPrefix(cid, "http://") || strings.HasPrefix(cid, "https://")) && !strings.ContainsRune(cid, '#') {
					u = cid
				}
			}
		}
		if names, ok := resolved["name"].([]any); ok {
			var out []JSONLDAuthor
			for _, item := range names {
				if nm := extractFirstStr(item); nm != "" {
					out = append(out, JSONLDAuthor{Name: nm, EntityType: entityType, URL: u})
				}
			}
			return out
		}
		name := extractFirstStr(resolved["name"])
		if name == "" {
			gn, fn := extractFirstStr(resolved["givenName"]), extractFirstStr(resolved["familyName"])
			if gn != "" || fn != "" {
				name = strings.TrimSpace(gn + " " + fn)
			}
		}
		if name == "" {
			name = extractFirstStr(resolved["alternateName"])
		}
		if name != "" {
			return []JSONLDAuthor{{Name: name, EntityType: entityType, URL: u}}
		}
	}
	return nil
}

func extractJSONLD(root *dom.Node, bodyID int) ([]JSONLDArticle, []any) {
	type ldBlock struct {
		inHead bool
		data   any
	}
	var blocks []ldBlock
	var schema []any
	idIndex := make(map[string]map[string]any)

	for _, script := range root.FindAll("script", nil) {
		t := strings.ToLower(strings.TrimSpace(strings.SplitN(script.Attrs["type"], ";", 2)[0]))
		if t != "application/ld+json" {
			continue
		}
		var b strings.Builder
		for _, ch := range script.Children {
			if ch.Node == nil {
				b.WriteString(ch.Text)
			}
		}
		raw := b.String()
		if strings.TrimSpace(raw) == "" {
			continue
		}
		data := parseJSONRelaxed(raw)
		if data == nil {
			continue
		}
		inH := isInHead(script, bodyID)
		blocks = append(blocks, ldBlock{inHead: inH, data: data})
		var items []any
		if arr, ok := data.([]any); ok {
			items = arr
		} else {
			items = []any{data}
		}
		for _, item := range items {
			if m, ok := item.(map[string]any); ok {
				if g, ok := m["@graph"].([]any); ok {
					schema = append(schema, g...)
				} else {
					schema = append(schema, m)
				}
			}
		}
		indexJSONLDIDs(data, idIndex, 0)
	}

	var articles []JSONLDArticle
	var walk func(obj any, inH bool, depth int)
	walk = func(obj any, inH bool, depth int) {
		if depth > 25 || obj == nil {
			return
		}
		switch v := obj.(type) {
		case []any:
			for _, item := range v {
				walk(item, inH, depth+1)
			}
		case map[string]any:
			types := normalizeTypes(v["@type"])
			isArt, isWP := false, false
			for _, t := range types {
				if articleTypes[t] {
					isArt = true
				}
				if webPageTypes[t] {
					isWP = true
				}
			}
			if isArt || isWP {
				headline := extractFirstStr(v["headline"])
				name := extractFirstStr(v["name"])
				dp := extractFirstStr(v["datePublished"])
				dm := extractFirstStr(v["dateModified"])
				dc := extractFirstStr(v["dateCreated"])
				authors := extractJSONLDAuthors(v["author"], idIndex, 0)
				if len(authors) == 0 && v["creator"] != nil {
					authors = extractJSONLDAuthors(v["creator"], idIndex, 0)
				}
				seen := map[string]bool{}
				deduped := authors[:0]
				for _, a := range authors {
					k := a.Name + "\x00" + a.EntityType + "\x00" + a.URL
					if !seen[k] {
						seen[k] = true
						deduped = append(deduped, a)
					}
				}
				authors = deduped
				u := extractURLStr(v["url"])
				if u == "" {
					u = extractURLStr(v["mainEntityOfPage"])
				}
				sb, _ := v["articleBody"].(string)
				if isArt || headline != "" || dp != "" || dm != "" || dc != "" || len(authors) > 0 {
					articles = append(articles, JSONLDArticle{
						Types:          types,
						InHead:         inH,
						IsArticleType:  isArt,
						StructuredBody: sb,
						Headline:       headline,
						Name:           name,
						URL:            u,
						Authors:        authors,
						DatePublished:  dp,
						DateModified:   dm,
						DateCreated:    dc,
					})
				}
			}
			for k, fv := range v {
				if k == "author" || k == "creator" || k == "publisher" || k == "image" || k == "logo" {
					continue
				}
				walk(fv, inH, depth+1)
			}
		}
	}

	for _, blk := range blocks {
		walk(blk.data, blk.inHead, 0)
	}
	return articles, schema
}
