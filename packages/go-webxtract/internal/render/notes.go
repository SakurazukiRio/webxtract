package render

import (
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/SakurazukiRio/webxtract/packages/go-webxtract/internal/dom"
)

// NoteSet 保存脚注引用、定义、顺序及需跳过的回链/续段节点映射。
type NoteSet struct {
	Refs          map[*dom.Node]int
	Definitions   map[*dom.Node]int
	DefOrder      []*dom.Node
	Skip          map[*dom.Node]bool
	Continuations map[*dom.Node][]*dom.Node
}

var (
	noteHintClsRe     = regexp.MustCompile(`foot|aside-link`)
	noteBackFtnRe     = regexp.MustCompile(`#_ftnref(\d+)$`)
	noteBackRefHrefRe = regexp.MustCompile(`(?i)(?:fnref|fnanchor|ftnt_ref|footnote-ref|cite_ref)`)
	noteBackRefClsRe  = regexp.MustCompile(`backref|backlink|footnote-back|footnote-to-top`)
	noteBackSymRe     = regexp.MustCompile(`^[↩↵]`)
	noteInlineClsRe   = regexp.MustCompile(`(?:^|\s)(inline-footnote|footnote-container|ltx_role_footnote)(?:\s|$)`)
	noteInnerClsRe    = regexp.MustCompile(`^(footnoteContent|footnote|ltx_note_content)$`)
	noteLtxMarkRe     = regexp.MustCompile(`ltx_note_mark|ltx_tag_note`)
	noteNum14Re       = regexp.MustCompile(`^\d{1,4}$`)
	noteDigitsRe      = regexp.MustCompile(`^\d+$`)
	noteFootnotesIDRe = regexp.MustCompile(`(?i)^footnotes?$`)
	noteFtIDRe        = regexp.MustCompile(`^ft-\d+$`)
	noteRefNumIDRe    = regexp.MustCompile(`^ref\d+$`)
	noteDefIDAllowRe  = regexp.MustCompile(`(?i)^(?:easy-footnote-bottom|label-|aside-|_?f(?:n|ootnote|tn)|note[-_:]?\d|cite_note|endnote|r(?:ef)?[-_]?\d)`)
	noteFootRoleClsRe = regexp.MustCompile(`(?i)footnote|noteref`)
	noteGroupClsRe    = regexp.MustCompile(`(?i)^(?:notes?|footnotes?|endnotes?)$`)
	noteNumDotRe      = regexp.MustCompile(`^\d+\. `)
)

// CollectNotes 对齐上游 src/notes.js collectNotes()：
// 在可见性过滤前建立引用与定义节点映射，支持学术引用、内联脚注、命名锚点多条脚注及跨段续行。
func CollectNotes(all []*dom.Node, base string) *NoteSet {
	ns := &NoteSet{
		Refs:          make(map[*dom.Node]int),
		Definitions:   make(map[*dom.Node]int),
		Skip:          make(map[*dom.Node]bool),
		Continuations: make(map[*dom.Node][]*dom.Node),
	}
	targets := make(map[string]*dom.Node)
	type numEntry struct {
		n      *dom.Node
		marker *dom.Node
	}
	numbered := make(map[string]numEntry)
	inline := make(map[*dom.Node]*dom.Node)
	duplicates := make(map[string]*dom.Node)

	connect := func(ref, def *dom.Node) {
		if ref == nil || def == nil || ref == def || slices.Contains(ref.Ancestors(), def) {
			return
		}
		if _, ok := ns.Definitions[def]; !ok {
			ns.Definitions[def] = len(ns.Definitions) + 1
			ns.DefOrder = append(ns.DefOrder, def)
		}
		ns.Refs[ref] = ns.Definitions[def]
	}

	var links []*dom.Node
	for _, n := range all {
		a := n.Attrs
		c := cls(n)
		if n.Tag == "sup" || strings.ContainsRune(a["href"], '#') || a["data-definition"] != "" || (c != "" && noteHintClsRe.MatchString(c)) {
			links = append(links, n)
		}
		if id := firstNonEmpty(a["id"], a["name"]); id != "" {
			targets[id] = n
		}
		if c == "footnote-footer" {
			if ks := kids(n); len(ks) > 0 && ks[0].Tag == "a" {
				ns.Skip[ks[0]] = true
			}
		}
		if c == "footnote-body-heading" {
			ks := kids(n)
			if len(ks) > 0 && ks[0].Attrs["id"] != "" && n.Parent != nil {
				sibs := kids(n.Parent)
				idx := slices.Index(sibs, n)
				if idx >= 0 && idx+1 < len(sibs) && sibs[idx+1].Tag == "p" {
					inline[ks[0]] = sibs[idx+1]
					ns.Skip[n] = true
					ns.Skip[ks[0]] = true
				}
			}
		}
		if a["data-type"] == "footnote" {
			if ks := kids(n); len(ks) > 0 && ks[0].Tag == "sup" {
				ns.Skip[ks[0]] = true
			}
		}
		if c == "footdef" {
			if anc := findNode(n, func(q *dom.Node) bool { return q.Attrs["id"] != "" }); anc != nil {
				targets["label-"+anc.Attrs["id"]] = n
			}
		}
		if n.Tag == "ol" && n.Parent != nil && n.Parent.Tag == "aside" && a["start"] != "" {
			if start, err := strconv.Atoi(a["start"]); err == nil {
				for i, li := range kids(n) {
					targets["aside-"+strconv.Itoa(start+i)] = li
				}
			}
		}
		if n.Tag == "a" {
			href := a["href"]
			if bm := noteBackFtnRe.FindStringSubmatch(href); bm != nil {
				for _, anc := range n.Ancestors() {
					if anc.Tag == "p" {
						targets["_ftn"+bm[1]] = anc
						break
					}
				}
				ns.Skip[n] = true
			}
			_, frag, _ := strings.Cut(href, "#")
			if noteBackRefHrefRe.MatchString(frag) || noteBackRefClsRe.MatchString(c) ||
				a["role"] == "doc-backlink" || (strings.HasPrefix(href, "#") && noteBackSymRe.MatchString(nodeText(n))) {
				ns.Skip[n] = true
			}
		}
		if noteInlineClsRe.MatchString(c) {
			if inner := findNode(n, func(v *dom.Node) bool { return noteInnerClsRe.MatchString(cls(v)) }); inner != nil {
				for _, v := range kids(inner) {
					if noteLtxMarkRe.MatchString(cls(v)) {
						ns.Skip[v] = true
					}
				}
				var sb strings.Builder
				for _, ch := range inner.Children {
					if ch.Node == nil {
						sb.WriteString(ch.Text)
					} else if !ns.Skip[ch.Node] {
						sb.WriteString(nodeText(ch.Node))
					}
				}
				key := NormWS(sb.String())
				if key != "" {
					if _, ok := duplicates[key]; !ok {
						duplicates[key] = inner
					}
					inline[n] = duplicates[key]
				}
			}
		}
		if n.Tag != "p" {
			continue
		}
		var first *dom.Node
		for _, ch := range n.Children {
			if ch.Node != nil {
				first = ch.Node
				break
			}
			if strings.TrimSpace(ch.Text) != "" {
				break
			}
		}
		if first == nil {
			continue
		}
		marker := first
		if first.Tag == "b" {
			if ks := kids(first); len(ks) > 0 {
				marker = ks[0]
			} else {
				continue
			}
		}
		if marker == nil || (marker.Tag != "strong" && marker.Tag != "sup") {
			continue
		}
		num := NormWS(nodeText(marker))
		if !noteNum14Re.MatchString(num) {
			continue
		}
		numbered[num] = numEntry{n: n, marker: marker}
	}

	// 单段落内多个命名锚点代表多条独立脚注
	for _, n := range all {
		if n.Tag != "p" || !noteFootnotesIDRe.MatchString(n.Attrs["id"]) {
			continue
		}
		var part *dom.Node
		for _, ch := range n.Children {
			if ch.Node != nil && ch.Node.Tag == "a" && ch.Node.Attrs["name"] != "" {
				cp := *n
				cp.Children = nil
				part = &cp
				targets[ch.Node.Attrs["name"]] = part
				ns.Skip[n] = true
			} else if part != nil {
				part.Children = append(part.Children, ch)
			}
		}
	}

	// LaTeXML 参考文献按文档出现顺序编号
	biblio := make(map[*dom.Node]*dom.Node)
	bibDefs := make(map[*dom.Node]bool)
	for _, n := range links {
		if n.Tag != "a" || !n.HasClass("ltx_ref") {
			continue
		}
		_, id, ok := strings.Cut(n.Attrs["href"], "#")
		if !ok {
			continue
		}
		def := targets[id]
		if def != nil && def.HasClass("ltx_bibitem") && slices.ContainsFunc(n.Ancestors(), func(q *dom.Node) bool { return q.Tag == "cite" }) {
			biblio[n] = def
			bibDefs[def] = true
		}
	}
	if len(biblio) > 0 {
		for _, def := range all {
			if !bibDefs[def] {
				continue
			}
			ns.Definitions[def] = len(ns.Definitions) + 1
			ns.DefOrder = append(ns.DefOrder, def)
			for _, q := range kids(def) {
				if q.HasClass("ltx_tag_bibitem") {
					ns.Skip[q] = true
				}
			}
		}
		for n, def := range biblio {
			connect(n, def)
		}
	}

	for marker, body := range inline {
		if ns.Skip[marker] && marker.Attrs["id"] != "" {
			targets[marker.Attrs["id"]] = body
		}
	}

	baseNoQ := strings.SplitN(strings.SplitN(base, "?", 2)[0], "#", 2)[0]
	for _, n := range links {
		if ns.Skip[n] {
			continue
		}
		a := n.Attrs
		p := n.Parent
		if n.Tag == "a" && strings.ContainsRune(a["href"], '#') && n.HasClass("footnote-anchor") {
			page, id, _ := strings.Cut(a["href"], "#")
			link := targets[id]
			if a["id"] != "" && link != nil && link.Parent != nil && link.Parent.HasClass("footnote") &&
				strings.HasSuffix(link.Attrs["href"], "#"+a["id"]) {
				linkPage, _, _ := strings.Cut(link.Attrs["href"], "#")
				if page == "" || page == baseNoQ || page == linkPage {
					ns.Skip[link] = true
					connect(n, link.Parent)
					continue
				}
			}
		}
		if n.Tag == "a" && p != nil && p.HasClass("fn") && strings.HasPrefix(a["href"], "#") && noteDigitsRe.MatchString(nodeText(n)) {
			def := targets[a["href"][1:]]
			if def != nil && def.Tag == "p" && strings.HasPrefix(NormWS(nodeText(def)), nodeText(n)+". ") {
				_, seen := ns.Definitions[def]
				connect(n, def)
				if seen || def.Parent == nil || !slices.ContainsFunc(def.Parent.Classes(), func(name string) bool {
					return noteGroupClsRe.MatchString(name)
				}) {
					continue
				}
				var extra []*dom.Node
				ch := def.Parent.Children
				startIdx := -1
				for i, item := range ch {
					if item.Node == def {
						startIdx = i + 1
						break
					}
				}
				for i := startIdx; startIdx >= 0 && i < len(ch); i++ {
					if ch[i].Node == nil {
						if strings.TrimSpace(ch[i].Text) == "" {
							continue
						}
						break
					}
					el := ch[i].Node
					if el.Tag != "p" || el.Attrs["id"] != "" || noteNumDotRe.MatchString(NormWS(nodeText(el))) {
						break
					}
					extra = append(extra, el)
					ns.Skip[el] = true
				}
				ns.Continuations[def] = extra
				continue
			}
		}
		if cls(n) == "footnoteref" && strings.HasPrefix(a["id"], "footnoteref-") {
			connect(n, targets[strings.Replace(a["id"], "footnoteref-", "footnote-", 1)])
			continue
		}
		if n.Tag == "sup" && cls(n) == "footnote-ref" && p != nil && noteFtIDRe.MatchString(p.Attrs["id"]) {
			connect(p, targets["fn"+NormWS(nodeText(n))])
			continue
		}
		if n.Tag == "a" && a["data-type"] == "noteref" && strings.ContainsRune(a["href"], '#') {
			_, frag, _ := strings.Cut(a["href"], "#")
			connect(n, targets[frag])
			continue
		}
		if n.Tag == "a" && n.HasClass("footnote-reference") && strings.HasPrefix(a["href"], "#") {
			if _, ok := targets[a["href"][1:]]; !ok {
				ns.Skip[n] = true
			}
		}
		if def, ok := inline[n]; ok {
			connect(n, def)
			continue
		}
		if n.Tag == "sup" && len(kids(n)) == 0 {
			if item, ok := numbered[NormWS(nodeText(n))]; ok && item.n.NodeID > n.NodeID && item.marker != n {
				connect(n, item.n)
				ns.Skip[item.marker] = true
				continue
			}
		}
		var id string
		switch {
		case n.Tag == "sup" && strings.Contains(cls(n), "caption"):
			id = "footnote-" + NormWS(nodeText(n))
		case cls(n) == "footref":
			id = "label-" + a["for"]
		case a["data-definition"] != "":
			id = a["data-definition"]
		case strings.Contains(cls(n), "aside-link"):
			id = "aside-" + NormWS(nodeText(n))
		case strings.HasPrefix(a["href"], "#"):
			id = a["href"][1:]
		}
		if id == "" {
			continue
		}
		def := targets[id]
		if def == nil {
			continue
		}
		if noteRefNumIDRe.MatchString(id) && strings.HasPrefix(def.Attrs["href"], "#") {
			ns.Skip[n] = true
			continue
		}
		parentIsSup := p != nil && p.Tag == "sup"
		hasSupKid := slices.ContainsFunc(kids(n), func(v *dom.Node) bool { return v.Tag == "sup" })
		if a["data-definition"] == "" && !noteDefIDAllowRe.MatchString(id) && !parentIsSup &&
			!noteFootRoleClsRe.MatchString(cls(n)+" "+a["role"]) && !hasSupKid {
			continue
		}
		if def == n || ns.Skip[n] {
			continue
		}
		if def.Tag == "sup" && def.Parent != nil && strings.Contains(cls(def.Parent), "footnote-definition") {
			def = def.Parent
		}
		if def.Tag == "a" || (def.Tag == "span" && strings.TrimSpace(nodeText(def)) == "") {
			for _, q := range def.Ancestors() {
				if q.Tag == "li" || q.Tag == "p" || q.Tag == "aside" || q.Tag == "dd" || cls(q) == "reference" {
					ns.Skip[def] = true
					def = q
					break
				}
			}
		}
		connect(n, def)
	}

	// 延续编号脚注跨列表或水平分隔线后的段落
	for _, item := range numbered {
		n := item.n
		if _, ok := ns.Definitions[n]; !ok || cls(n) == "footnote" || n.Parent == nil {
			continue
		}
		sibs := kids(n.Parent)
		idx := slices.Index(sibs, n)
		if idx < 0 {
			continue
		}
		afterRule := slices.ContainsFunc(sibs[:idx], func(v *dom.Node) bool { return v.Tag == "hr" })
		var parts []*dom.Node
		for _, v := range sibs[idx+1:] {
			if v.Tag == "p" && NormWS(nodeText(v)) == "" {
				continue
			}
			if _, isDef := ns.Definitions[v]; isDef || (v.Tag != "ul" && v.Tag != "ol" && v.Tag != "p") || (v.Tag == "p" && !afterRule) {
				break
			}
			parts = append(parts, v)
			ns.Skip[v] = true
		}
		ns.Continuations[n] = parts
	}
	return ns
}
