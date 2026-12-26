package render

import (
	"regexp"
	"slices"

	"github.com/SakurazukiRio/webxtract/packages/go-webxtract/internal/dom"
)

var (
	dataAxisClsRe  = regexp.MustCompile(`(?i)axis[-_]?label`)
	dataLegendRe   = regexp.MustCompile(`(?i)legend`)
	dataGfxRoleRe  = regexp.MustCompile(`^(?:img|graphics-symbol)$`)
	dataDigitRe    = regexp.MustCompile(`\d`)
	dataSkipAncRe  = regexp.MustCompile(`^(?:nav|footer|aside|dialog|template|form|table)$`)
	dataOfferTypeR = regexp.MustCompile(`/Offer$`)
)

// chartData 对齐上游 src/document-data.js chartData()：从 SVG 提取显式标注的标题、坐标轴、图例与数据点。
func chartData(svg *dom.Node) *Chart {
	points := []string{}
	axes := []string{}
	series := []string{}
	title := NormWS(svg.Attrs["aria-label"])
	for _, item := range svg.IterElements(nil) {
		if item.Tag == "title" && title == "" {
			title = NormWS(nodeText(item))
		}
		if item.Tag == "text" && dataAxisClsRe.MatchString(item.Attrs["class"]) {
			axes = append(axes, NormWS(nodeText(item)))
		}
		a := item.Attrs
		if a["aria-label"] != "" && a["aria-hidden"] != "true" &&
			dataGfxRoleRe.MatchString(a["role"]) && dataDigitRe.MatchString(a["aria-label"]) {
			points = append(points, NormWS(a["aria-label"]))
		}
	}
	if len(points) == 0 {
		return nil
	}
	var fig *dom.Node
	for _, anc := range svg.Ancestors() {
		if anc.Tag == "figure" {
			fig = anc
			break
		}
	}
	if fig != nil {
		legend := findNode(fig, func(q *dom.Node) bool {
			return q.Tag == "ul" && (q.Attrs["aria-label"] == "Series" || dataLegendRe.MatchString(q.Attrs["class"]))
		})
		if legend != nil {
			for _, li := range kids(legend) {
				if li.Tag == "li" {
					series = append(series, NormWS(nodeText(li)))
				}
			}
		}
	}
	return &Chart{Title: title, Axes: axes, Series: series, Points: points}
}

// comparisonTables 对齐上游 src/document-data.js comparisonTables()：
// 仅恢复关联到 tablist/tabpanel 且包含价格/Offer 语义的命名对比表。
func comparisonTables(all []*dom.Node) []*dom.Node {
	linked := make(map[string]bool)
	var tables []*dom.Node
	for _, n := range all {
		if n.Attrs["role"] == "tab" && n.Attrs["aria-controls"] != "" {
			linked[n.Attrs["aria-controls"]] = true
		}
		if n.Tag == "table" && n.Attrs["aria-label"] != "" {
			tables = append(tables, n)
		}
	}
	if len(linked) == 0 || len(tables) == 0 {
		return nil
	}
	var cands []*dom.Node
	seen := make(map[string]bool)
	for _, table := range tables {
		label := NormWS(table.Attrs["aria-label"])
		if label == "" || len([]rune(label)) > 150 {
			continue
		}
		path := table.Ancestors()
		if !slices.ContainsFunc(path, func(q *dom.Node) bool { return q.Tag == "main" }) {
			continue
		}
		badHidden := false
		badAnc := false
		var panels []*dom.Node
		for _, q := range path {
			if q.Attrs["role"] != "tabpanel" {
				_, hasHidden := q.Attrs["hidden"]
				if hasHidden || q.Attrs["aria-hidden"] == "true" || q.Attrs["role"] == "dialog" {
					badHidden = true
					break
				}
			} else {
				panels = append(panels, q)
			}
			if dataSkipAncRe.MatchString(q.Tag) {
				badAnc = true
				break
			}
		}
		if badHidden || badAnc || len(panels) == 0 || !linked[panels[0].Attrs["id"]] {
			continue
		}
		allLinked := true
		for _, p := range panels {
			if !linked[p.Attrs["id"]] && p.Attrs["aria-labelledby"] == "" {
				allLinked = false
				break
			}
		}
		if !allLinked {
			continue
		}
		if findNode(table, func(n *dom.Node) bool { return n.Tag == "th" }) == nil {
			continue
		}
		if findNode(table, func(n *dom.Node) bool {
			return n.Attrs["itemprop"] == "price" || dataOfferTypeR.MatchString(n.Attrs["itemtype"])
		}) == nil {
			continue
		}
		key := label + "\n" + NormWS(nodeText(table))
		if seen[key] {
			continue
		}
		seen[key] = true
		cands = append(cands, table)
	}
	return cands
}
