package features

import (
	"regexp"
	"strings"
)

var (
	currencyPriceRe = regexp.MustCompile(`\p{Sc}\s*\d|\d\s*\p{Sc}`)
	ogProductRe     = regexp.MustCompile(`(?i)^(?:og:)?product(?:\.|$)`)
	schemaProductRe = regexp.MustCompile(`(?:^|/)Product(?:Group)?$`)
	schemaCatalogRe = regexp.MustCompile(`(?:^|/)(?:Offer|Service|ItemList|CollectionPage)$`)
)

// PageIntentVector 构建供 v10.4 intent 分类头使用的 14 维输入向量（对齐 research/v10/page.js）。
func PageIntentVector(doc *Document, scores []float64) []float64 {
	peak := 0.0
	prices := 0
	selected := 0
	for i := range doc.Blocks {
		b := &doc.Blocks[i]
		s := 0.0
		if i < len(scores) {
			s = scores[i]
		}
		if s > peak {
			peak = s
		}
		if s >= 0.5 {
			selected += b.WordCount - b.LinkWordCount
		}
		if b.WordCount-b.LinkWordCount < 10 && currencyPriceRe.MatchString(b.Text) {
			prices++
		}
	}

	words := doc.Doc[1]
	if words == 0 {
		words = 1
	}
	product := ogProductRe.MatchString(doc.Meta.OGType)
	catalog := false
	for _, item := range doc.Meta.SchemaOrgData {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		rawType := m["@type"]
		var types []string
		switch v := rawType.(type) {
		case string:
			types = []string{v}
		case []any:
			for _, el := range v {
				if s, ok := el.(string); ok {
					types = append(types, s)
				}
			}
		}
		for _, t := range types {
			if schemaProductRe.MatchString(t) {
				product = true
			}
			if schemaCatalogRe.MatchString(t) {
				catalog = true
			}
		}
	}

	jsonldArticleCount := 0
	for _, a := range doc.Meta.JSONLDArticles {
		if a.IsArticleType {
			jsonldArticleCount++
		}
	}
	nonModMetaDates := 0
	for _, d := range doc.Meta.MetaDates {
		if !d.IsModifiedOnly {
			nonModMetaDates++
		}
	}

	return []float64{
		float64(len(doc.Date)),
		b2f(product),
		float64(jsonldArticleCount),
		float64(len(doc.Root.FindAll("button", nil))),
		float64(prices),
		b2f(catalog),
		b2f(strings.EqualFold(doc.Meta.OGType, "website")),
		float64(len(doc.Root.FindAll("select", nil))),
		float64(nonModMetaDates),
		peak,
		float64(len(doc.Root.Order)) / words,
		doc.Doc[8],
		float64(selected) / words,
		float64(len(doc.Root.FindAll("input", nil))),
	}
}
