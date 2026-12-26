package render

import (
	neturl "net/url"
	"regexp"
	"strings"
	"unicode"

	"github.com/SakurazukiRio/webxtract/packages/go-webxtract/internal/dom"
	"github.com/SakurazukiRio/webxtract/packages/go-webxtract/internal/meta"
)

var (
	metaSchemaArtRe   = regexp.MustCompile(`Article|Posting|Report`)
	metaTitleSuffixRe = regexp.MustCompile(`\s(?:\||-|–|—|·)\s([^|]{1,65})$`)
	metaTitleSplitRe  = regexp.MustCompile(`\s+[|–—·-]\s+`)
	metaUpdatedYrRe   = regexp.MustCompile(`(?i)^(?:updated|revised)\s+\d{4}$`)
	metaGenericSfxRe  = regexp.MustCompile(`(?i)^(?:reference|documentation|docs|help|support|archive|index|overview|home|search|results)$`)
	metaHTTPRe        = regexp.MustCompile(`(?i)^https?://`)
)

func metaValid(v string) bool {
	s := strings.TrimSpace(v)
	if s == "" || strings.ContainsAny(s, "{}") {
		return false
	}
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return true
		}
	}
	return false
}

func firstValid(vals ...string) string {
	for _, v := range vals {
		if metaValid(v) {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func mapStr(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	s, _ := m[key].(string)
	return strings.TrimSpace(s)
}

func documentMetadata(all []*dom.Node, pageURL string, m *meta.Metadata, schema []any, authors []string, pubRaw, pubISO string) (base string, out RichOutput) {
	out = RichOutput{
		Images:        []Image{},
		Embeds:        []Embed{},
		CodeBlocks:    []CodeBlock{},
		Equations:     []Equation{},
		Charts:        []Chart{},
		Footnotes:     []Footnote{},
		MetaTags:      []MetaTag{},
		ExtractorType: "article",
	}
	values := make(map[string]string)
	icons := make(map[string]string)
	htmlLang, baseHref := "", ""
	for _, n := range all {
		a := n.Attrs
		if n.Tag == "html" && htmlLang == "" {
			htmlLang = a["lang"]
		}
		if n.Tag == "base" && baseHref == "" {
			baseHref = a["href"]
		}
		if n.Tag == "link" && a["href"] != "" && a["rel"] != "" {
			rel := strings.ToLower(strings.TrimSpace(a["rel"]))
			if _, ok := icons[rel]; !ok {
				icons[rel] = a["href"]
			}
		}
		if n.Tag != "meta" || a["content"] == "" {
			continue
		}
		var namePtr, propPtr *string
		if v := a["name"]; v != "" {
			cp := v
			namePtr = &cp
		}
		if v := a["property"]; v != "" {
			cp := v
			propPtr = &cp
		}
		out.MetaTags = append(out.MetaTags, MetaTag{Name: namePtr, Property: propPtr, Content: a["content"]})
		for _, k := range []string{a["name"], a["property"], a["http-equiv"]} {
			if k == "" {
				continue
			}
			lk := strings.ToLower(k)
			if _, ok := values[lk]; !ok {
				values[lk] = strings.TrimSpace(a["content"])
			}
		}
	}

	var records []map[string]any
	var article, website map[string]any
	for _, v := range schema {
		obj, ok := v.(map[string]any)
		if !ok {
			continue
		}
		records = append(records, obj)
		tp := mapStr(obj, "@type")
		if article == nil && metaSchemaArtRe.MatchString(tp) {
			article = obj
		}
		if website == nil && tp == "WebSite" {
			website = obj
		}
	}
	field := func(k string) string {
		if s := mapStr(article, k); s != "" {
			return s
		}
		for _, rec := range records {
			if s := mapStr(rec, k); s != "" {
				return s
			}
		}
		return ""
	}
	mainEntityURL := ""
	if article != nil {
		if me, ok := article["mainEntityOfPage"].(map[string]any); ok {
			mainEntityURL = mapStr(me, "url")
		}
	}

	var page *neturl.URL
	for _, cand := range []string{pageURL, m.OGURL, values["twitter:url"], field("url"), mainEntityURL, m.CanonicalURL, baseHref} {
		cand = strings.TrimSpace(cand)
		if !metaHTTPRe.MatchString(cand) {
			continue
		}
		if u, err := neturl.Parse(cand); err == nil && u.Hostname() != "" {
			page = u
			break
		}
	}
	if page != nil {
		out.Domain = strings.TrimPrefix(strings.ToLower(page.Hostname()), "www.")
		base = urlOf(baseHref, page.String(), false)
		if base == "" {
			base = page.String()
		}
	} else {
		base = urlOf(baseHref, "", false)
	}

	resolve := func(sources ...string) string {
		for _, x := range sources {
			if r := urlOf(x, base, false); r != "" {
				return r
			}
		}
		return ""
	}
	out.Favicon = resolve(values["og:image:favicon"], icons["icon"], icons["shortcut icon"], icons["apple-touch-icon"])
	if out.Favicon == "" && page != nil {
		if u, err := neturl.Parse("/favicon.ico"); err == nil {
			out.Favicon = page.ResolveReference(u).String()
		}
	}

	var leadAny any
	if article != nil {
		leadAny = article["image"]
	}
	if leadAny == nil {
		for _, rec := range records {
			if rec["image"] != nil {
				leadAny = rec["image"]
				break
			}
		}
	}
	if arr, ok := leadAny.([]any); ok && len(arr) > 0 {
		leadAny = arr[0]
	}
	leadURL, leadStr := "", ""
	switch lv := leadAny.(type) {
	case string:
		leadStr = lv
	case map[string]any:
		leadURL = mapStr(lv, "url")
	}
	if img := resolve(values["og:image"], values["og:image:url"], values["twitter:image"], values["twitter:image:src"], leadURL, leadStr, values["sailthru.image.full"]); img != "" {
		out.Image = &img
	}
	out.Description = NormWS(firstValid(values["description"], values["og:description"], field("description"), values["twitter:description"], values["sailthru.description"]))
	out.Language = strings.ReplaceAll(firstValid(htmlLang, values["content-language"], values["og:locale"], field("inLanguage")), "_", "-")

	authorStr := strings.Join(authors, ", ")
	suffix := ""
	if mm := metaTitleSuffixRe.FindStringSubmatch(m.PageTitle); mm != nil {
		suffix = mm[1]
	}
	inferred := ""
	if suffix != "" && !metaUpdatedYrRe.MatchString(suffix) {
		prefix := ""
		if parts := metaTitleSplitRe.Split(m.PageTitle, -1); len(parts) > 0 {
			prefix = strings.ToLower(parts[0])
		}
		if out.Domain != "" && (strings.Contains("."+out.Domain+".", "."+prefix+".") && prefix != "" || metaGenericSfxRe.MatchString(suffix)) {
			inferred = out.Domain
		} else {
			inferred = suffix
		}
	}
	mediumPub := ""
	if m.OGSiteName == "Medium" && article != nil {
		if pub, ok := article["publisher"].(map[string]any); ok {
			mediumPub = mapStr(pub, "name")
		}
	}
	artPub := ""
	if article != nil {
		if pub, ok := article["publisher"].(map[string]any); ok {
			artPub = mapStr(pub, "name")
		}
	}
	singleAuthor := ""
	if len(authors) == 1 {
		singleAuthor = authorStr
	}
	out.Site = firstValid(mediumPub, m.OGSiteName, mapStr(website, "name"), artPub, values["application-name"], inferred, singleAuthor, out.Domain)
	_ = firstValid(field("datePublished"), values["publishdate"], values["article:published_time"], pubRaw, pubISO)
	return base, out
}
