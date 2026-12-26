package dom

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

var (
	trimLinesWSRe = regexp.MustCompile(`[ \t]*\n[ \t]*`)
	multiNewline  = regexp.MustCompile(`\n{3,}`)
	placeholderRe = regexp.MustCompile(`\x00(\d+)\x00`)
)

// Child 表示一个文本片段或子元素 Node。
type Child struct {
	Text string
	Node *Node
}

// Node 表示解析后的 HTML 树中的单个元素节点。
type Node struct {
	Tag         string
	Attrs       map[string]string
	Parent      *Node
	Children    []Child
	Depth       int
	NodeID      int
	Stop        int
	Context     *NodeContext
	IsRawText   bool
	Revealed    bool
	ProseLayout bool

	Order []*Node
	Index map[string][]*Node
}

// IsRoot 判断该节点是否为虚拟的 #document 根节点。
func (n *Node) IsRoot() bool {
	return n != nil && n.Tag == "#document"
}

// Classes 返回按空白拆分后的 class 类名列表。
func (n *Node) Classes() []string {
	if n == nil {
		return nil
	}
	raw := strings.TrimSpace(n.Attrs["class"])
	if raw == "" {
		return nil
	}
	return strings.Fields(raw)
}

// HasClass 判断元素是否包含指定 class 类名。
func (n *Node) HasClass(cls string) bool {
	return slices.Contains(n.Classes(), cls)
}

// Ancestors 返回从 Parent 开始向上遍历的祖先节点切片。
func (n *Node) Ancestors() []*Node {
	var out []*Node
	for cur := n.Parent; cur != nil; cur = cur.Parent {
		out = append(out, cur)
	}
	return out
}

// IterElements 按先序遍历返回所有后代元素，跳过标签位于 skipTags 中的子树。
// 无 skipTags 且存在先序索引时直接返回切片视图，零堆分配。
func (n *Node) IterElements(skipTags map[string]bool) []*Node {
	if skipTags == nil && n.NodeID > 0 && n.NodeID-1 < len(n.Order) && n.Order[n.NodeID-1] == n {
		end := min(n.Stop, len(n.Order))
		if n.NodeID >= end {
			return nil
		}
		return n.Order[n.NodeID:end]
	}
	var out []*Node
	var walk func(cur *Node)
	walk = func(cur *Node) {
		for _, ch := range cur.Children {
			if ch.Node == nil {
				continue
			}
			if skipTags != nil && skipTags[ch.Node.Tag] {
				continue
			}
			out = append(out, ch.Node)
			walk(ch.Node)
		}
	}
	walk(n)
	return out
}

// Find 返回第一个匹配 tagName 的后代元素。
func (n *Node) Find(tagName string, skipTags map[string]bool) *Node {
	if skipTags == nil && n.Index != nil && indexedTags[tagName] {
		list := n.Index[tagName]
		if len(list) > 0 {
			return list[0]
		}
		return nil
	}
	if skipTags == nil && n.NodeID > 0 && n.NodeID-1 < len(n.Order) && n.Order[n.NodeID-1] == n {
		end := min(n.Stop, len(n.Order))
		for i := n.NodeID - 1; i < end; i++ {
			if n.Order[i].Tag == tagName {
				return n.Order[i]
			}
		}
		return nil
	}
	for _, el := range n.IterElements(skipTags) {
		if el.Tag == tagName {
			return el
		}
	}
	return nil
}

// FindAll 返回所有匹配 tagName 的后代元素。
func (n *Node) FindAll(tagName string, skipTags map[string]bool) []*Node {
	if n.Tag == "#document" && skipTags == nil && indexedTags[tagName] {
		return n.Index[tagName]
	}
	var out []*Node
	for _, el := range n.IterElements(skipTags) {
		if el.Tag == tagName {
			out = append(out, el)
		}
	}
	return out
}

// RawText 拼接可见后代文本并保留原始空白字符。
func (n *Node) RawText() string {
	var b strings.Builder
	var walk func(cur *Node)
	walk = func(cur *Node) {
		for _, ch := range cur.Children {
			if ch.Node == nil {
				b.WriteString(ch.Text)
			} else if NonVisibleTags[ch.Node.Tag] {
				continue
			} else if ch.Node.Tag == "br" {
				b.WriteByte('\n')
			} else {
				walk(ch.Node)
			}
		}
	}
	walk(n)
	return b.String()
}

// SpacedText 将可见后代文本折叠为单行空白规范化字符串。
func (n *Node) SpacedText() string {
	if n.IsRawText {
		var b strings.Builder
		for _, ch := range n.Children {
			if ch.Node == nil {
				b.WriteString(ch.Text)
			}
		}
		return strings.TrimSpace(b.String())
	}
	var chunks []string
	var walk func(cur *Node)
	walk = func(cur *Node) {
		for _, ch := range cur.Children {
			if ch.Node == nil {
				if ch.Text != "" {
					chunks = append(chunks, ch.Text)
				}
			} else if !NonVisibleTags[ch.Node.Tag] {
				if ch.Node.Tag == "br" {
					chunks = append(chunks, " ")
				} else {
					walk(ch.Node)
				}
			}
		}
	}
	walk(n)
	return joinSpacedChunks(chunks)
}

func joinSpacedChunks(chunks []string) string {
	var b strings.Builder
	for _, ch := range chunks {
		c := collapseSpaces(ch)
		if c == "" {
			continue
		}
		if b.Len() == 0 {
			c = strings.TrimLeft(c, " ")
			if c != "" {
				b.WriteString(c)
			}
			continue
		}
		cur := b.String()
		prevRune, _ := utf8.DecodeLastRuneInString(cur)
		nextRune, _ := utf8.DecodeRuneInString(c)
		if prevRune == ' ' {
			c = strings.TrimLeft(c, " ")
		} else if nextRune != ' ' && NeedsInlineSpace(prevRune, nextRune) {
			b.WriteByte(' ')
		}
		b.WriteString(c)
	}
	return strings.TrimSpace(b.String())
}

// ReadableText 与 JS V2Node.readableText() 保持一致，提取保留段落与代码/表格边界的可读文本。
func (n *Node) ReadableText(proseOnly bool) string {
	if n.Tag == "pre" {
		return extractPreText(n)
	}
	if n.Tag == "table" {
		return formatTableReadable(n)
	}

	var parts []string
	var placeholders []string

	appendInline := func(value string, afterElement bool) {
		collapsed := collapseSpaces(value)
		if collapsed == "" {
			return
		}
		if len(parts) == 0 {
			if stripped := strings.TrimLeft(collapsed, " "); stripped != "" {
				parts = append(parts, stripped)
			}
			return
		}
		prev := parts[len(parts)-1]
		if strings.HasSuffix(prev, "\n") || strings.HasSuffix(prev, " ") {
			collapsed = strings.TrimPrefix(collapsed, " ")
			if collapsed != "" {
				parts = append(parts, collapsed)
			}
			return
		}
		if strings.HasPrefix(collapsed, " ") {
			parts = append(parts, collapsed)
			return
		}
		if afterElement {
			lastR, _ := utf8.DecodeLastRuneInString(prev)
			firstR, _ := utf8.DecodeRuneInString(collapsed)
			if NeedsInlineSpace(lastR, firstR) {
				parts = append(parts, " ")
			}
		}
		parts = append(parts, collapsed)
	}

	var walk func(cur *Node, inCodeInline, inKatexDedup bool)
	walk = func(cur *Node, inCodeInline, inKatexDedup bool) {
		prevWasElement := false
		curKatex := inKatexDedup
		if !curKatex && strings.Contains(cur.Attrs["class"], "katex") && cur.HasClass("katex") {
			curKatex = cur.Find("math", nil) != nil
		}
		for _, ch := range cur.Children {
			if ch.Node == nil {
				if ch.Text == "" {
					continue
				}
				if strings.TrimSpace(ch.Text) == "" {
					if len(parts) > 0 {
						last := parts[len(parts)-1]
						if !strings.HasSuffix(last, " ") && !strings.HasSuffix(last, "\n") {
							parts = append(parts, " ")
						}
					}
					prevWasElement = false
					continue
				}
				appendInline(ch.Text, false)
				prevWasElement = false
				continue
			}

			child := ch.Node
			ctag := child.Tag
			if NonVisibleTags[ctag] || (curKatex && ctag == "annotation") {
				continue
			}
			if curKatex && (child.HasClass("katex-html") || strings.EqualFold(child.Attrs["aria-hidden"], "true")) {
				continue
			}
			if ctag == "br" {
				parts = append(parts, "\n")
				prevWasElement = false
				continue
			}
			if proseOnly && (ctag == "pre" || ctag == "table") {
				parts = append(parts, "\n\n")
				continue
			}
			if ctag == "pre" {
				if preTxt := extractPreText(child); preTxt != "" {
					idx := len(placeholders)
					placeholders = append(placeholders, preTxt)
					parts = append(parts, fmt.Sprintf("\n\n\x00%d\x00\n\n", idx))
				}
				prevWasElement = false
				continue
			}
			if ctag == "table" {
				if tblTxt := formatTableReadable(child); tblTxt != "" {
					idx := len(placeholders)
					placeholders = append(placeholders, tblTxt)
					parts = append(parts, fmt.Sprintf("\n\n\x00%d\x00\n\n", idx))
				}
				prevWasElement = false
				continue
			}
			if ctag == "li" {
				if len(parts) > 0 && !strings.HasSuffix(parts[len(parts)-1], "\n") {
					parts = append(parts, "\n")
				}
				walk(child, inCodeInline, curKatex)
				if len(parts) > 0 && !strings.HasSuffix(parts[len(parts)-1], "\n") {
					parts = append(parts, "\n")
				}
				prevWasElement = false
				continue
			}
			if readableParaBlocks[ctag] {
				parts = append(parts, "\n\n")
				walk(child, inCodeInline, curKatex)
				parts = append(parts, "\n\n")
				prevWasElement = false
				continue
			}

			childInCode := inCodeInline || CodeTags[ctag]
			beforeLen := len(parts)
			if prevWasElement && !childInCode && len(parts) > 0 {
				last := parts[len(parts)-1]
				if !strings.HasSuffix(last, " ") && !strings.HasSuffix(last, "\n") {
					if ft, ok := firstVisibleRune(child); ok {
						lastR, _ := utf8.DecodeLastRuneInString(last)
						if NeedsInlineSpace(lastR, ft) {
							parts = append(parts, " ")
						}
					}
				}
			}
			walk(child, childInCode, curKatex)
			if len(parts) > beforeLen {
				prevWasElement = true
			}
		}
	}

	walk(n, CodeTags[n.Tag], false)
	text := normalizeBlockText(strings.Join(parts, ""))
	if len(placeholders) > 0 {
		text = placeholderRe.ReplaceAllStringFunc(text, func(tok string) string {
			sub := placeholderRe.FindStringSubmatch(tok)
			if len(sub) < 2 {
				return tok
			}
			idx := 0
			for _, b := range sub[1] {
				idx = idx*10 + int(b-'0')
			}
			if idx >= 0 && idx < len(placeholders) {
				return placeholders[idx]
			}
			return tok
		})
	}
	return text
}

// normalizeBlockText 零正则执行换行两侧水平空白裁剪、3+ 连续换行折叠与首尾空白去除。
func normalizeBlockText(s string) string {
	if s == "" {
		return ""
	}
	// 快速路径：无 '\n' 且首尾无空白时直接返回
	if !strings.ContainsRune(s, '\n') {
		return strings.TrimSpace(s)
	}
	var b strings.Builder
	b.Grow(len(s))
	nlRun := 0
	pendingHS := 0
	hsStart := -1
	wrote := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == ' ' || c == '\t' {
			if wrote && nlRun == 0 {
				if hsStart < 0 {
					hsStart = i
				}
				pendingHS++
			}
			continue
		}
		if c == '\n' {
			pendingHS = 0
			hsStart = -1
			if wrote {
				nlRun++
			}
			continue
		}
		if nlRun > 0 {
			if nlRun > 2 {
				nlRun = 2
			}
			for k := 0; k < nlRun; k++ {
				b.WriteByte('\n')
			}
			nlRun = 0
		} else if pendingHS > 0 {
			b.WriteString(s[hsStart : hsStart+pendingHS])
			pendingHS = 0
			hsStart = -1
		}
		b.WriteByte(c)
		wrote = true
	}
	return strings.TrimSpace(b.String())
}

func firstVisibleRune(n *Node) (rune, bool) {
	for _, ch := range n.Children {
		if ch.Node == nil {
			s := strings.TrimLeft(ch.Text, " \t\n\r")
			if s != "" {
				r, _ := utf8.DecodeRuneInString(s)
				return r, true
			}
			continue
		}
		if NonVisibleTags[ch.Node.Tag] {
			continue
		}
		if r, ok := firstVisibleRune(ch.Node); ok {
			return r, true
		}
	}
	return 0, false
}

func extractPreText(n *Node) string {
	raw := n.RawText()
	raw = strings.ReplaceAll(raw, "\r\n", "\n")
	raw = strings.ReplaceAll(raw, "\r", "\n")
	return strings.Trim(raw, "\n")
}

func directTableRows(table *Node) []*Node {
	var rows []*Node
	var walk func(cur *Node)
	walk = func(cur *Node) {
		for _, ch := range cur.Children {
			if ch.Node == nil {
				continue
			}
			switch ch.Node.Tag {
			case "tr":
				rows = append(rows, ch.Node)
			case "thead", "tbody", "tfoot":
				walk(ch.Node)
			}
		}
	}
	walk(table)
	return rows
}

func directRowCells(row *Node) []*Node {
	var cells []*Node
	for _, ch := range row.Children {
		if ch.Node != nil && (ch.Node.Tag == "th" || ch.Node.Tag == "td") {
			cells = append(cells, ch.Node)
		}
	}
	return cells
}

// HasTableSemantics 判断表格是否具备显式数据表语义（th/thead/caption/role）。
func HasTableSemantics(table *Node) bool {
	return hasTableSemantics(table)
}

func hasTableSemantics(table *Node) bool {
	if table.Find("th", NonVisibleTags) != nil || table.Find("thead", NonVisibleTags) != nil || table.Find("caption", NonVisibleTags) != nil {
		return true
	}
	if strings.EqualFold(table.Attrs["role"], "table") || strings.EqualFold(table.Attrs["role"], "grid") || strings.EqualFold(table.Attrs["role"], "treegrid") {
		return true
	}
	return false
}

func formatTableReadable(table *Node) string {
	rows := directTableRows(table)
	var lines []string
	for _, row := range rows {
		cells := directRowCells(row)
		if len(cells) == 0 {
			continue
		}
		vals := make([]string, 0, len(cells))
		hasContent := false
		for _, cell := range cells {
			t := cell.SpacedText()
			if t != "" {
				hasContent = true
			}
			vals = append(vals, t)
		}
		if hasContent {
			lines = append(lines, strings.Join(vals, " | "))
		}
	}
	return strings.Join(lines, "\n")
}
