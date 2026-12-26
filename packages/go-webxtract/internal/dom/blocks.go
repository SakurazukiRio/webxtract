package dom

import (
	"slices"
	"strings"
	"unicode/utf8"
)

// Block 表示从 DOM 树无损切分出的单个原子文本块。
type Block struct {
	BlockID       int
	Element       *Node
	Items         []Child
	Tag           string
	Text          string
	WordCount     int
	CharCount     int
	LinkCount     int
	LinkWordCount int
	Context       *NodeContext
	Bio           bool
	DOMDepth      int
	IsHidden      bool
	Unique        bool
}

// Dateline 记录从正文块中分离出来的独立“月份+年份”日期行。
type Dateline struct {
	Text    string
	Element *Node
}

// ExtractBlocks 将解析后的文档切分为 AtomicBlock，保持数据表格原子性并展开单栏正文布局表。
// 当 isMonthYear 非空时，会将独立的月年日期行从正文块中分离。
func ExtractBlocks(root *Node, isMonthYear func(string) bool) ([]Block, []Dateline) {
	var bodies []*Node
	for _, el := range root.FindAll("body", nil) {
		if !slices.ContainsFunc(el.Ancestors(), func(a *Node) bool {
			return a.Tag == "body" || NonVisibleTags[a.Tag]
		}) {
			bodies = append(bodies, el)
		}
	}
	roots := bodies
	if len(roots) == 0 {
		roots = []*Node{root}
	}

	hasBlockDesc := make(map[int]bool)
	layoutTables := make(map[int]bool)
	proseRows := make(map[*Node]bool)

	for _, start := range roots {
		var post []*Node
		stack := []*Node{start}
		for len(stack) > 0 {
			cur := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if cur.Tag != "#document" && NonVisibleTags[cur.Tag] {
				continue
			}
			post = append(post, cur)
			for _, ch := range cur.Children {
				if ch.Node != nil {
					stack = append(stack, ch.Node)
				}
			}
		}

		hasLayout := make(map[int]bool)
		for i := len(post) - 1; i >= 0; i-- {
			cur := post[i]
			cb, cl := false, false
			for _, ch := range cur.Children {
				if ch.Node == nil || NonVisibleTags[ch.Node.Tag] {
					continue
				}
				if BlockTags[ch.Node.Tag] || hasBlockDesc[ch.Node.NodeID] {
					cb = true
				}
				if LayoutTableMarkers[ch.Node.Tag] || hasLayout[ch.Node.NodeID] {
					cl = true
				}
			}
			if cur.Tag == "table" && !cl {
				for _, ch := range cur.Children {
					if ch.Node != nil && (ch.Node.Tag == "div" || ch.Node.Tag == "section" || ch.Node.Tag == "center") && hasBlockDesc[ch.Node.NodeID] {
						cl = true
						break
					}
				}
			}
			if cur.Tag == "table" && !cl {
				rows := directTableRows(cur)
				if len(rows) == 1 && !hasTableSemantics(cur) {
					for _, cell := range directRowCells(rows[0]) {
						paras := strings.Split(cell.ReadableText(true), "\n\n")
						longCount := 0
						for _, p := range paras {
							if len(p) >= 100 {
								longCount++
							}
						}
						if longCount >= 3 {
							proseRows[rows[0]] = true
							cl = true
							break
						}
					}
				}
				if !cl && (strings.EqualFold(cur.Attrs["role"], "presentation") ||
					((cur.Find("textarea", nil) != nil || (len(rows) > 1 || cur.Find("br", nil) == nil) && len(cur.FindAll("table", nil)) > 1) && !hasTableSemantics(cur))) {
					cl = true
					cur.ProseLayout = true
				}
			}
			if cb {
				hasBlockDesc[cur.NodeID] = true
			}
			if cl {
				hasLayout[cur.NodeID] = true
				if cur.Tag == "table" {
					layoutTables[cur.NodeID] = true
				}
			}
		}
	}

	var blocks []Block
	var datelines []Dateline

	emit := func(node *Node, items []Child, tag, clean string) {
		if clean == "" {
			return
		}
		words := WordCount(clean)
		bio, inLink := collectAncestorInfo(node)
		linkCount, linkWords := countLinksInItems(items, inLink, words)
		ctx := effectiveBlockContext(node, items)
		blocks = append(blocks, Block{
			BlockID:       len(blocks),
			Element:       node,
			Items:         items,
			Tag:           tag,
			Text:          clean,
			WordCount:     words,
			CharCount:     utf8.RuneCountInString(clean),
			LinkCount:     linkCount,
			LinkWordCount: linkWords,
			Context:       ctx,
			Bio:           bio,
			DOMDepth:      node.Depth,
			IsHidden:      ctx.IsHidden,
		})
	}

	flushInline := func(container *Node, pending *[]Child, prose bool) {
		if len(*pending) == 0 {
			return
		}
		filtered := make([]Child, 0, len(*pending))
		for _, item := range *pending {
			if item.Node != nil && NonVisibleTags[item.Node.Tag] {
				continue
			}
			filtered = append(filtered, item)
		}
		*pending = (*pending)[:0]

		lo, hi := 0, len(filtered)
		for lo < hi && filtered[lo].Node == nil && strings.TrimSpace(filtered[lo].Text) == "" {
			lo++
		}
		for hi > lo && filtered[hi-1].Node == nil && strings.TrimSpace(filtered[hi-1].Text) == "" {
			hi--
		}
		trimmed := filtered[lo:hi]
		if len(trimmed) == 0 {
			return
		}
		clean := formatInlineRun(trimmed)
		if clean == "" {
			return
		}
		primary := container
		if len(trimmed) == 1 && trimmed[0].Node != nil {
			primary = trimmed[0].Node
		}
		if prose && isMonthYear != nil && isMonthYear(clean) {
			datelines = append(datelines, Dateline{Text: clean, Element: primary})
			return
		}
		tag := "#inline"
		if prose {
			tag = "p"
		}
		emit(primary, trimmed, tag, clean)
	}

	var walk func(node *Node, prose bool)
	walk = func(node *Node, prose bool) {
		tag := node.Tag
		if tag == "td" && proseRows[node.Parent] {
			words := WordCount(node.SpacedText())
			_, linkWords := countLinksInItems([]Child{{Node: node}}, false, words)
			if words > 0 && linkWords >= words {
				return
			}
			prose = true
		}
		if tag != "#document" && NonVisibleTags[tag] {
			return
		}
		if AtomicStopTags[tag] {
			emit(node, []Child{{Node: node}}, node.Tag, node.ReadableText(false))
			return
		}
		if tag == "table" && !layoutTables[node.NodeID] {
			if prose && node.Find("a", nil) != nil && node.Find("img", nil) != nil && len(directTableRows(node)) == 1 && len(node.SpacedText()) < 100 {
				return
			}
			emit(node, []Child{{Node: node}}, node.Tag, node.ReadableText(false))
			return
		}
		if !prose && BlockTags[tag] && tag != "body" && !hasBlockDesc[node.NodeID] {
			emit(node, []Child{{Node: node}}, node.Tag, node.ReadableText(false))
			return
		}

		var pending []Child
		prevBR := false
		for _, ch := range node.Children {
			if prose {
				if prevBR && ch.Node == nil && strings.TrimSpace(ch.Text) == "" {
					continue
				}
				if ch.Node != nil && ch.Node.Tag == "br" && prevBR {
					flushInline(node, &pending, true)
					prevBR = false
					continue
				}
				prevBR = ch.Node != nil && ch.Node.Tag == "br"
			}
			if ch.Node == nil {
				pending = append(pending, ch)
				continue
			}
			if NonVisibleTags[ch.Node.Tag] {
				continue
			}
			if BlockTags[ch.Node.Tag] || hasBlockDesc[ch.Node.NodeID] || (prose && ch.Node.Tag == "font" && ch.Node.Find("br", nil) != nil) {
				flushInline(node, &pending, prose)
				walk(ch.Node, prose)
			} else {
				pending = append(pending, ch)
			}
		}
		flushInline(node, &pending, prose)
	}

	for _, start := range roots {
		walk(start, false)
	}

	// 若整页被单个主布局表格包裹且包含连续正文栏，则仅展开一次祖先表格以免误杀整篇正文。
	if slices.ContainsFunc(blocks, func(b Block) bool { return b.Tag == "table" }) {
		total := 0
		for _, b := range blocks {
			total += b.WordCount
		}
		var candIdx = -1
		for i, b := range blocks {
			if b.Tag == "table" && b.WordCount*2 > total {
				candIdx = i
				break
			}
		}
		if candIdx >= 0 {
			cand := blocks[candIdx]
			if (cand.LinkCount > 0 || cjkRangeRe.MatchString(cand.Text)) && cand.LinkWordCount*2 < cand.WordCount {
				table := cand.Element
				if col := proseColumn(table); col != nil {
					for n := col; n != nil && n != table.Parent; n = n.Parent {
						if n.Tag == "table" {
							layoutTables[n.NodeID] = true
						}
					}
					table.ProseLayout = true
					tail := slices.Clone(blocks[candIdx+1:])
					blocks = blocks[:candIdx]
					walk(table, false)
					for _, tb := range tail {
						tb.BlockID = len(blocks)
						blocks = append(blocks, tb)
					}
				}
			}
		}
	}

	return blocks, datelines
}

func proseColumn(table *Node) *Node {
	var parent, column *Node
	count, chars := 0, 0
	for _, n := range table.IterElements(NonVisibleTags) {
		if n.Tag == "th" || n.Tag == "thead" || n.Tag == "caption" {
			return nil
		}
		if n.Tag == "table" {
			role := strings.ToLower(n.Attrs["role"])
			if role == "table" || role == "grid" || role == "treegrid" {
				return nil
			}
		}
		if n.Tag != "p" || n.Context.IsHidden {
			continue
		}
		l := len(n.ReadableText(false))
		if n.Parent != parent || (l == 0 && n.Find("img", nil) != nil) {
			count, chars = 0, 0
		}
		parent = n.Parent
		if l == 0 {
			continue
		}
		count++
		chars += l
		if count >= 3 && chars >= 300 {
			if column != nil && column != parent {
				return nil
			}
			column = parent
		}
	}
	return column
}

func collectAncestorInfo(node *Node) (bio, inLink bool) {
	if node == nil {
		return false, false
	}
	for cur := node; cur != nil; cur = cur.Parent {
		if cur.Tag == "a" && cur.Attrs["href"] != "" {
			inLink = true
		}
		cls := strings.ToLower(cur.Attrs["class"] + " " + cur.Attrs["id"])
		if strings.Contains(cls, "author-bio") || strings.Contains(cls, "about-author") {
			bio = true
		}
	}
	return bio, inLink
}

func countLinksInItems(items []Child, inLink bool, blockWords int) (linkCount, linkWords int) {
	if inLink {
		return 1, blockWords
	}
	var walk func(n *Node, insideA bool)
	walk = func(n *Node, insideA bool) {
		if NonVisibleTags[n.Tag] {
			return
		}
		nowA := insideA || (n.Tag == "a" && n.Attrs["href"] != "")
		if !insideA && nowA {
			linkCount++
			if w := WordCount(n.SpacedText()); w > 0 {
				linkWords += w
			}
			return
		}
		for _, ch := range n.Children {
			if ch.Node != nil {
				walk(ch.Node, nowA)
			}
		}
	}
	for _, it := range items {
		if it.Node != nil {
			walk(it.Node, false)
		}
	}
	if linkWords > blockWords {
		linkWords = blockWords
	}
	return linkCount, linkWords
}

func effectiveBlockContext(node *Node, items []Child) *NodeContext {
	var leaves []*NodeContext
	for _, it := range items {
		if it.Node != nil && !NonVisibleTags[it.Node.Tag] {
			leaves = append(leaves, it.Node.Context)
		}
	}
	if len(leaves) == 0 {
		return node.Context
	}
	if len(leaves) == 1 {
		return leaves[0]
	}
	chrome := leaves[0].ChromeClassFlags
	ext := leaves[0].ExtractionClassFlags
	out := *leaves[0]
	for _, c := range leaves[1:] {
		out.InNav = out.InNav && c.InNav
		out.InFooter = out.InFooter && c.InFooter
		out.InAside = out.InAside && c.InAside
		out.InHeader = out.InHeader && c.InHeader
		out.InMain = out.InMain && c.InMain
		out.InArticle = out.InArticle && c.InArticle
		out.InForm = out.InForm && c.InForm
		out.InCode = out.InCode && c.InCode
		out.InButton = out.InButton && c.InButton
		out.IsHidden = out.IsHidden && c.IsHidden
		out.IsSrOnly = out.IsSrOnly && c.IsSrOnly
		chrome = intersectFlagSets(chrome, c.ChromeClassFlags)
		ext = intersectFlagSets(ext, c.ExtractionClassFlags)
	}
	out.ChromeClassFlags = chrome
	out.ExtractionClassFlags = ext
	return &out
}

func formatInlineRun(items []Child) string {
	var parts []string
	prevWasElem := false
	for _, item := range items {
		if item.Node == nil {
			if strings.TrimSpace(item.Text) == "" {
				if len(parts) > 0 {
					last := parts[len(parts)-1]
					if !strings.HasSuffix(last, " ") && !strings.HasSuffix(last, "\n") {
						parts = append(parts, " ")
					}
				}
				prevWasElem = false
				continue
			}
			collapsed := collapseSpaces(item.Text)
			if len(parts) == 0 {
				if stripped := strings.TrimLeft(collapsed, " "); stripped != "" {
					parts = append(parts, stripped)
				}
			} else {
				prev := parts[len(parts)-1]
				if strings.HasSuffix(prev, " ") || strings.HasSuffix(prev, "\n") {
					collapsed = strings.TrimPrefix(collapsed, " ")
					if collapsed != "" {
						parts = append(parts, collapsed)
					}
				} else {
					parts = append(parts, collapsed)
				}
			}
			prevWasElem = false
			continue
		}
		if NonVisibleTags[item.Node.Tag] {
			continue
		}
		if item.Node.Tag == "br" {
			parts = append(parts, "\n")
			prevWasElem = false
			continue
		}
		sub := item.Node.ReadableText(false)
		if sub == "" {
			continue
		}
		if prevWasElem && len(parts) > 0 {
			prev := parts[len(parts)-1]
			if !strings.HasSuffix(prev, " ") && !strings.HasSuffix(prev, "\n") {
				prevR, _ := utf8.DecodeLastRuneInString(prev)
				firstR, _ := utf8.DecodeRuneInString(sub)
				if NeedsInlineSpace(prevR, firstR) {
					parts = append(parts, " ")
				}
			}
		}
		parts = append(parts, sub)
		prevWasElem = true
	}
	clean := normalizeBlockText(strings.Join(parts, ""))
	return clean
}
