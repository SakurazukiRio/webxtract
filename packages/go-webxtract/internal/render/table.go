package render

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/SakurazukiRio/webxtract/packages/go-webxtract/internal/dom"
)

type tableCell struct {
	tag      string
	scope    string
	colspan  int
	rowspan  int
	plain    string
	unfolded string
	md       string
}

type tableRow struct {
	section string
	line    []tableCell
}

type tableRecord struct {
	source  string
	caption string
	matrix  []tableRow
}

var (
	tblHiddenStyleRe = regexp.MustCompile(`(?i)(?:display\s*:\s*none|visibility\s*:\s*hidden)`)
	tblHiddenClsRe   = regexp.MustCompile(`(?:^|\s)(?:hidden|sr-only|visually-hidden)(?:\s|$)`)
	tblRespShowRe    = regexp.MustCompile(`\b(?:md|lg|xl):(?:table|block)`)
	tblGridClsRe     = regexp.MustCompile(`(?i)(?:^|[\s_-])(?:pricing|comparison|data)?(?:grid|table)(?:$|[\s_-])`)
	tblGutterClsRe   = regexp.MustCompile(`^(?:gutter|lntd|rouge-gutter)\b`)
	tblHeaderRowRe   = regexp.MustCompile(`(?i)(?:header|row)\b`)
	tblGridCellRe    = regexp.MustCompile(`(?i)(?:cell|col|header)\b`)
	tblMobileRowRe   = regexp.MustCompile(`(?i)mobile|label-row|responsive`)
	tblSrOnlyRe      = regexp.MustCompile(`(?:^|\s)(?:sr-only|visually-hidden|screen-reader-text)(?:\s|$)`)
	tblFenceLineRe   = regexp.MustCompile("(?ms)^```[\\s\\S]*?^```$")
	tblMultiNLRe     = regexp.MustCompile(` *\n+`)
)

func tblInvisible(q *dom.Node) bool {
	if _, ok := q.Attrs["hidden"]; ok {
		return true
	}
	if tblHiddenStyleRe.MatchString(q.Attrs["style"]) {
		return true
	}
	c := cls(q)
	return tblHiddenClsRe.MatchString(c) && !tblRespShowRe.MatchString(c)
}

func tblIsRow(q *dom.Node) bool {
	return q.Tag == "tr" || q.Attrs["role"] == "row"
}

func tblIsCell(q *dom.Node) bool {
	if q.Tag == "td" || q.Tag == "th" {
		return true
	}
	switch q.Attrs["role"] {
	case "columnheader", "rowheader", "cell", "gridcell":
		return true
	}
	return false
}

func tblSpan(a map[string]string, k string) int {
	raw := a[k]
	if raw == "" {
		raw = a["aria-"+k]
	}
	if raw == "" {
		return 1
	}
	n, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || n < 1 || n > 1000 {
		return 1
	}
	return n
}

func markedRow(cells []string) string {
	return "| " + strings.Join(cells, " | ") + " |"
}

func isSingleSymbol(s string) bool {
	rs := []rune(s)
	if len(rs) != 1 {
		return false
	}
	r := rs[0]
	return unicode.Is(unicode.Pd, r) || unicode.Is(unicode.So, r) || unicode.Is(unicode.Sm, r)
}

func hasLetterOrDigit(s string) bool {
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return true
		}
	}
	return false
}

// tableCandidate 对齐上游 src/document-table.js tableCandidate()。
func tableCandidate(n *dom.Node) bool {
	if n.Tag == "table" || n.Attrs["role"] == "table" || n.Attrs["role"] == "grid" {
		return true
	}
	return n.Tag == "div" && tblGridClsRe.MatchString(cls(n)) && len(kids(n)) >= 2
}

// documentTable 对齐上游 src/document-table.js documentTable()：
// 支持原生表格、ARIA table/grid 及保守的 CSS 行列网格，处理 colspan/rowspan 投影与移动端重复标签行。
func documentTable(n *dom.Node, renderChildren func(*dom.Node) textPair, records *[]semanticRecord) (textPair, bool) {
	if n.ProseLayout {
		return textPair{}, false
	}
	native := n.Tag == "table"
	if native && findNode(n, func(q *dom.Node) bool {
		return q != n && (q.Tag == "table" || tblGutterClsRe.MatchString(cls(q)))
	}) != nil {
		return textPair{}, false
	}
	grid := !native && n.Attrs["role"] == ""

	var unwrap func(node *dom.Node, matches func(*dom.Node) bool, depth int) []*dom.Node
	unwrap = func(node *dom.Node, matches func(*dom.Node) bool, depth int) []*dom.Node {
		var list []*dom.Node
		for _, q := range kids(node) {
			if tblInvisible(q) {
				continue
			}
			if matches(q) {
				list = append(list, q)
			} else if depth < 4 && (q.Tag == "div" || q.Tag == "span") && !tblIsRow(q) && !tblIsCell(q) {
				list = append(list, unwrap(q, matches, depth+1)...)
			}
		}
		return list
	}

	var rows []*dom.Node
	for _, child := range kids(n) {
		if tblInvisible(child) {
			continue
		}
		if tblIsRow(child) {
			rows = append(rows, child)
		} else if child.Tag == "thead" || child.Tag == "tbody" || child.Tag == "tfoot" || child.Attrs["role"] == "rowgroup" {
			if child.Tag == "thead" && slices.ContainsFunc(kids(child), tblIsCell) {
				rows = append(rows, child)
			} else {
				rows = append(rows, unwrap(child, tblIsRow, 0)...)
			}
		} else if grid && tblHeaderRowRe.MatchString(cls(child)) {
			rows = append(rows, child)
		} else if grid {
			return textPair{}, false
		}
	}
	if len(rows) == 0 {
		return textPair{}, false
	}

	source := make([][]*dom.Node, len(rows))
	for i, row := range rows {
		source[i] = unwrap(row, func(q *dom.Node) bool {
			return tblIsCell(q) || (grid && tblGridCellRe.MatchString(cls(q)))
		}, 0)
	}
	if grid {
		if len(source[0]) < 2 {
			return textPair{}, false
		}
		for i, r := range source {
			if len(r) != len(source[0]) || len(r) != len(kids(rows[i])) {
				return textPair{}, false
			}
		}
		if !strings.Contains(strings.ToLower(cls(rows[0])+cls(source[0][0])), "header") {
			return textPair{}, false
		}
	}

	var matrix []tableRow
	for i, cells := range source {
		row := rows[i]
		if len(cells) == 0 {
			continue
		}
		if i+1 < len(source) {
			next := source[i+1]
			firstTxt := NormWS(nodeText(cells[0]))
			if (row.Attrs["aria-hidden"] == "true" || tblMobileRowRe.MatchString(cls(row))) &&
				len(next) > 1 && firstTxt != "" && firstTxt == NormWS(nodeText(next[0])) {
				restEmpty := true
				for _, q := range cells[1:] {
					if NormWS(nodeText(q)) != "" {
						restEmpty = false
						break
					}
				}
				nextHasVal := false
				for _, q := range next[1:] {
					if NormWS(nodeText(q)) != "" {
						nextHasVal = true
						break
					}
				}
				if restEmpty && nextHasVal {
					continue
				}
			}
		}

		group := ""
		if row.Tag == "thead" {
			group = "thead"
		} else {
			for _, anc := range row.Ancestors() {
				if anc == n {
					break
				}
				if anc.Tag == "thead" || anc.Tag == "tfoot" || anc.Tag == "tbody" {
					group = anc.Tag
					break
				}
			}
		}
		section := "tbody"
		if group == "thead" || group == "tfoot" {
			section = group
		} else if i == 0 {
			allHead := true
			anyRowScope := false
			for _, q := range cells {
				if q.Tag != "th" && q.Attrs["role"] != "columnheader" {
					allHead = false
				}
				if q.Attrs["scope"] == "row" {
					anyRowScope = true
				}
			}
			if (allHead || grid) && !anyRowScope {
				section = "thead"
			}
		}

		line := make([]tableCell, 0, len(cells))
		for _, cell := range cells {
			a := cell.Attrs
			role := a["role"]
			isHeader := cell.Tag == "th" || role == "columnheader" || role == "rowheader" || (grid && section == "thead")
			scope := ""
			switch a["scope"] {
			case "row", "col", "rowgroup", "colgroup":
				scope = a["scope"]
			default:
				if role == "columnheader" {
					scope = "col"
				} else if role == "rowheader" {
					scope = "row"
				}
			}
			value := cleanedPair(renderChildren(cell))
			if role == "columnheader" {
				ks := kids(cell)
				if len(ks) == 2 && ks[0].Tag == "span" && ks[1].Tag == "span" && len(kids(ks[0])) == 0 && len(kids(ks[1])) == 0 {
					short := NormWS(nodeText(ks[0]))
					long := NormWS(nodeText(ks[1]))
					if len([]rune(short)) >= 3 && len(long) > len(short) && strings.HasPrefix(long, short) && value.plain == short+long {
						value = pair(long, escapeMD(long))
					}
				}
			}
			if isSingleSymbol(value.md) {
				sym := value.md
				status := findNode(cell, func(v *dom.Node) bool {
					if !tblSrOnlyRe.MatchString(cls(v)) || v.Attrs["aria-hidden"] == "true" || len(kids(v)) > 0 || v.Parent == nil {
						return false
					}
					return slices.ContainsFunc(kids(v.Parent), func(q *dom.Node) bool {
						return q.Attrs["aria-hidden"] == "true" && NormWS(nodeText(q)) == sym
					})
				})
				if status != nil {
					label := NormWS(nodeText(status))
					if len([]rune(label)) <= 100 && hasLetterOrDigit(label) {
						value = pair(label, escapeMD(label))
					}
				}
			}
			if value.md == "" && a["aria-label"] != "" {
				label := NormWS(a["aria-label"])
				value = pair(label, escapeMD(label))
			}
			md := tblFenceLineRe.ReplaceAllStringFunc(value.md, func(m string) string {
				return strings.ReplaceAll(m, "\n", " ")
			})
			md = tblMultiNLRe.ReplaceAllString(md, "<br>")
			tag := "td"
			if isHeader {
				tag = "th"
			}
			line = append(line, tableCell{
				tag:      tag,
				scope:    scope,
				colspan:  tblSpan(a, "colspan"),
				rowspan:  tblSpan(a, "rowspan"),
				plain:    value.plain,
				unfolded: value.md,
				md:       md,
			})
		}
		matrix = append(matrix, tableRow{section: section, line: line})
	}
	if len(matrix) == 0 {
		return textPair{}, false
	}
	hasAnyMD := false
	for _, r := range matrix {
		for _, c := range r.line {
			if c.md != "" {
				hasAnyMD = true
				break
			}
		}
		if hasAnyMD {
			break
		}
	}
	if !hasAnyMD {
		return textPair{}, true
	}

	var capNode *dom.Node
	for _, q := range kids(n) {
		if q.Tag == "caption" {
			capNode = q
			break
		}
	}
	var caption textPair
	if capNode != nil {
		caption = cleanedPair(renderChildren(capNode))
	}

	singleTD := capNode == nil && findNode(n, func(q *dom.Node) bool { return q.Tag == "math" }) == nil
	if singleTD {
		for _, r := range matrix {
			if len(r.line) != 1 || r.line[0].tag != "td" {
				singleTD = false
				break
			}
		}
		if singleTD {
			parts := make([]textPair, len(matrix))
			for i, r := range matrix {
				parts[i] = pair(r.line[0].plain, r.line[0].unfolded)
			}
			return joinPairs(parts, "\n\n"), true
		}
	}

	var plainRows []string
	for _, r := range matrix {
		ps := make([]string, len(r.line))
		for i, c := range r.line {
			ps[i] = c.plain
		}
		plainRows = append(plainRows, strings.Join(ps, " "))
	}
	plain := strings.Join(plainRows, "\n")

	fallback := func() (textPair, bool) {
		mdRows := make([]string, len(matrix))
		for i, r := range matrix {
			ms := make([]string, len(r.line))
			for j, c := range r.line {
				ms[j] = c.md
			}
			mdRows[i] = strings.Join(ms, " ")
		}
		return pair(blockWrap(plain), blockWrap(strings.Join(mdRows, "\n\n"))), true
	}

	var occupied []int
	var lines [][]string
	width := 0
	for i, row := range matrix {
		var parts []string
		for _, cell := range row.line {
			for len(parts) < len(occupied) && occupied[len(parts)] > i {
				parts = append(parts, "")
			}
			if (len(parts)+cell.colspan)*len(matrix) > 100000 {
				return fallback()
			}
			for j := 0; j < cell.colspan; j++ {
				idx := len(parts)
				for len(occupied) <= idx {
					occupied = append(occupied, 0)
				}
				occupied[idx] = i + cell.rowspan
				if j == 0 {
					parts = append(parts, strings.ReplaceAll(cell.md, "|", `\|`))
				} else {
					parts = append(parts, "")
				}
			}
		}
		if len(parts) > width {
			width = len(parts)
		}
		lines = append(lines, parts)
	}

	mdLines := make([]string, 0, len(lines)+1)
	for _, line := range lines {
		padded := make([]string, width)
		copy(padded, line)
		mdLines = append(mdLines, markedRow(padded))
	}
	sep := make([]string, width)
	for i := range sep {
		sep[i] = "---"
	}
	mdLines = slices.Insert(mdLines, 1, markedRow(sep))

	capPlain, capMD := "", ""
	if caption.plain != "" {
		capPlain = blockWrap(caption.plain)
	}
	if caption.md != "" {
		capMD = blockWrap(NormWS(caption.md))
	}
	value := cleanedPair(pair(capPlain+blockWrap(plain), capMD+blockWrap(strings.Join(mdLines, "\n"))))
	if records != nil {
		*records = append(*records, semanticRecord{
			source: value.md,
			table:  &tableRecord{source: value.md, caption: caption.md, matrix: matrix},
		})
	}
	return pair(blockWrap(value.plain), blockWrap(value.md)), true
}

// tableMarkup 将 tableRecord 渲染为保留 scope/colspan/rowspan/caption 的受限安全 HTML 表格。
func tableMarkup(rec *tableRecord, renderInline func(string) string) string {
	var out strings.Builder
	out.WriteString("<table>")
	if rec.caption != "" {
		out.WriteString("<caption>")
		out.WriteString(renderInline(rec.caption))
		out.WriteString("</caption>")
	}
	group := ""
	for _, row := range rec.matrix {
		if group != row.section {
			if group != "" {
				out.WriteString("</" + group + ">")
			}
			group = row.section
			out.WriteString("<" + group + ">")
		}
		out.WriteString("<tr>")
		for _, cell := range row.line {
			out.WriteByte('<')
			out.WriteString(cell.tag)
			if cell.scope != "" {
				out.WriteString(` scope="` + cell.scope + `"`)
			}
			if cell.colspan > 1 {
				out.WriteString(` colspan="` + strconv.Itoa(cell.colspan) + `"`)
			}
			if cell.rowspan > 1 {
				out.WriteString(` rowspan="` + strconv.Itoa(cell.rowspan) + `"`)
			}
			out.WriteByte('>')
			out.WriteString(renderInline(cell.md))
			out.WriteString("</" + cell.tag + ">")
		}
		out.WriteString("</tr>")
	}
	if group != "" {
		out.WriteString("</" + group + ">")
	}
	out.WriteString("</table>")
	return out.String()
}
