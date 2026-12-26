package dom

import (
	"strings"

	"golang.org/x/net/html"
)

// ParseHTML 构建带有先序索引、语义/可见性/class 上下文标记及 anti-FOUC 恢复能力的 DOM 树。
func ParseHTML(raw string) *Node {
	doc, err := html.Parse(strings.NewReader(raw))
	root := &Node{
		Tag:     "#document",
		Attrs:   map[string]string{},
		Context: defaultCtx,
		Index:   make(map[string][]*Node),
	}
	if err != nil || doc == nil {
		return root
	}

	order := make([]*Node, 0, max(16, len(raw)/64))
	var visHidden []*Node

	var build func(src *html.Node, parent *Node, depth int)
	build = func(src *html.Node, parent *Node, depth int) {
		for c := src.FirstChild; c != nil; c = c.NextSibling {
			switch c.Type {
			case html.TextNode:
				if c.Data != "" {
					parent.Children = append(parent.Children, Child{Text: c.Data})
				}
			case html.ElementNode:
				tag := strings.ToLower(c.Data)
				var attrs map[string]string
				if len(c.Attr) > 0 {
					attrs = make(map[string]string, len(c.Attr))
					for _, a := range c.Attr {
						key := strings.ToLower(a.Key)
						if _, exists := attrs[key]; !exists {
							attrs[key] = a.Val
						}
					}
				}
				ctx := computeElementContext(tag, attrs, parent.Context)
				node := &Node{
					Tag:       tag,
					Attrs:     attrs,
					Parent:    parent,
					Depth:     depth,
					Context:   ctx,
					IsRawText: tag == "script" || tag == "style",
				}
				order = append(order, node)
				node.NodeID = len(order)
				if indexedTags[tag] {
					root.Index[tag] = append(root.Index[tag], node)
				}
				if ctx.IsHidden && !parent.Context.IsHidden && !ctx.IsSrOnly {
					visHidden = append(visHidden, node)
				}
				parent.Children = append(parent.Children, Child{Node: node})
				build(c, node, depth+1)
				node.Stop = len(order)
			}
		}
	}

	build(doc, root, 0)
	root.Stop = len(order)
	root.Order = order
	for _, n := range order {
		n.Order = order
		n.Index = root.Index
	}

	if len(visHidden) > 0 {
		revealAntiFOUC(root, visHidden)
	}
	return root
}

func visibleTextLength(node *Node) int {
	total := 0
	var walk func(cur *Node)
	walk = func(cur *Node) {
		for _, ch := range cur.Children {
			if ch.Node == nil {
				if t := strings.TrimSpace(ch.Text); t != "" {
					total += len(t)
				}
				continue
			}
			if !NonVisibleTags[ch.Node.Tag] && !ch.Node.Context.IsHidden {
				walk(ch.Node)
			}
		}
	}
	walk(node)
	return total
}

// revealAntiFOUC 恢复首屏前被隐藏但承载主要正文的单一容器（常见于 anti-FOUC 水合壳），
// 同时保留其内部子节点原有的显式隐藏规则。
func revealAntiFOUC(root *Node, visHidden []*Node) {
	var best *Node
	bestLen := 0
	for _, node := range visHidden {
		if node.Context.IsSrOnly || (node.Find("p", nil) == nil && node.Find("section", nil) == nil) {
			continue
		}
		l := len(node.ReadableText(false))
		if l > bestLen {
			bestLen = l
			best = node
		}
	}
	if best == nil || bestLen < 200 {
		return
	}
	scope := root.Find("body", nil)
	if scope == nil {
		scope = root
	}
	if visibleTextLength(scope)*4 >= bestLen {
		return
	}
	best.Revealed = true

	var unhide func(n *Node, isRoot bool)
	unhide = func(n *Node, isRoot bool) {
		if !isRoot && hasOwnHidingAttrs(n.Attrs) {
			return
		}
		if n.Context.IsHidden {
			cp := *n.Context
			cp.IsHidden = false
			n.Context = &cp
		}
		for _, ch := range n.Children {
			if ch.Node != nil {
				unhide(ch.Node, false)
			}
		}
	}
	unhide(best, true)
}
