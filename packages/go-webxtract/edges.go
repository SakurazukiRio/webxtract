package webxtract

import (
	"regexp"
	"slices"
	"strings"

	"github.com/SakurazukiRio/webxtract/packages/go-webxtract/internal/dom"
	"github.com/SakurazukiRio/webxtract/packages/go-webxtract/internal/features"
	"github.com/SakurazukiRio/webxtract/packages/go-webxtract/internal/model"
	"github.com/SakurazukiRio/webxtract/packages/go-webxtract/internal/render"
)

var (
	sentenceEndRe     = regexp.MustCompile(`[.!?。！？]`)
	preSentenceRe     = regexp.MustCompile(`\p{L}(?:[.!?](?:\s|$)|[。！？])`)
	promoNoiseRe      = regexp.MustCompile(`(?i)related|recommend|promot|newsletter|advert`)
	newsletterAriaRe  = regexp.MustCompile(`(?i)\b(?:newsletter|subscription|disclaimer|related[-_ ]?(?:posts?|articles?|stories)|advertisement)\b`)
	newsletterWordRe  = regexp.MustCompile(`(?i)\b(?:newsletter|subscribe)\b`)
	newsletterClassRe = regexp.MustCompile(`(?i)(?:^|[-_ ])(?:pitch|upsell|signup|subscribe)(?:[-_ ]|$)`)
	summaryPrefixRe   = regexp.MustCompile(`(?i)^(?:summary|abstract|简介|摘要)\s*[:：]\s*(.{30,})`)
	feedCommentRe     = regexp.MustCompile(`\bfeedCommentBody-`)
	feedPermalinkRe   = regexp.MustCompile(`\bfeedPermalinkUnit-`)
	articleBodyClsRe  = regexp.MustCompile(`(?i)(?:^|\s)(?:[\w-]*article-content|markdown-preview-view|single_post__content|letter-body)(?:\s|$)`)
	relatedCommentRe  = regexp.MustCompile(`(?i)related|recommend|comment`)
	supPrefixRe       = regexp.MustCompile(`^\s*\d+\s*\w{0,12}\s*$`)
	copyrightClsRe    = regexp.MustCompile(`(?i)copyright`)
	articleEdgeTagRe  = regexp.MustCompile(`^(?:p|div|#inline|blockquote|pre|table)$`)
	continueTagRe     = regexp.MustCompile(`^(?:h[2-6]|pre|li|blockquote)$`)
	proseEndSkipRe    = regexp.MustCompile(`^(?:pre|blockquote)$`)
)

type proseRecovery struct {
	start      int
	end        int
	confidence float64
	brief      bool
}

// isProse 对齐上游 fi()：判断原子块是否属于干净的正文候选。
func isProse(b *dom.Block) bool {
	c := b.Context
	return !b.Bio && !c.IsHidden && !c.InForm && len(c.ChromeClassFlags) == 0 &&
		!c.HasExtraction("byline") && !c.InNav && !c.InAside && !c.InFooter &&
		!c.InHeader && !c.InButton && b.LinkWordCount*4 < b.WordCount
}

// isPlainParagraph 对齐上游 di()：判断原子块是否为干净的 <p> 正文段落。
func isPlainParagraph(b *dom.Block) bool {
	return b.Tag == "p" && isProse(b)
}

// pageScore 对齐上游 mc()：当整页分类器得分处于模糊区间 [0.25, 0.5) 时，
// 若同一父容器下存在至少 3 个连续高置信正文块（总自由词数 >= 80，平均得分 >= 0.75），则提升整页得分。
func pageScore(doc *features.Document, rawScores []float64, pageForest *model.Forest) float64 {
	base := pageForest.Predict(doc.Doc[:])
	if base >= 0.5 || base < 0.25 {
		return base
	}
	var curParent *dom.Node
	count, words := 0, 0
	sum := 0.0
	for i, s := range rawScores {
		b := &doc.Blocks[i]
		if s < 0.5 || !isPlainParagraph(b) {
			curParent = nil
			continue
		}
		if curParent != b.Element.Parent {
			curParent = b.Element.Parent
			count, words, sum = 0, 0, 0
		}
		sum += s
		count++
		words += b.WordCount - b.LinkWordCount
		if count >= 3 && words >= 80 && sum/float64(count) >= 0.75 {
			return (base + sum/float64(count)) / 2.0
		}
	}
	return base
}

// continueSection 对齐上游 gc()：在已选中的正文容器内，
// 补回因局部分类分数偏低而被漏掉的同样式正文段落及夹在中间的标题/代码/列表/引用。
func continueSection(blocks []dom.Block, selected []int, scores []float64) []int {
	if len(selected) < 3 {
		return selected
	}
	type secState struct {
		first   int
		end     int
		style   string
		hits    int
		words   int
		gaps    int
		missing int
	}
	states := make(map[*dom.Node]*secState)
	for i := selected[0]; i < len(blocks); i++ {
		b := &blocks[i]
		if !isPlainParagraph(b) {
			continue
		}
		parent := b.Element.Parent
		style := b.Element.Attrs["class"]
		st, ok := states[parent]
		if !ok {
			if scores[i] < 0.5 {
				continue
			}
			st = &secState{first: i, style: style}
			states[parent] = st
		}
		if style == st.style {
			if scores[i] >= 0.5 {
				st.hits++
				st.words += b.WordCount
			} else if st.hits >= 3 && st.words >= 80 {
				st.gaps++
				st.missing += b.WordCount
				st.end = i
			}
		}
	}
	for k, st := range states {
		if st.gaps < 3 || st.missing < 80 {
			delete(states, k)
		}
	}
	if len(states) == 0 {
		return selected
	}
	out := make([]int, 0, len(selected)+8)
	cur := 0
	for i := selected[0]; i < len(blocks); i++ {
		if cur < len(selected) && i == selected[cur] {
			out = append(out, selected[cur])
			cur++
			continue
		}
		b := &blocks[i]
		parent := b.Element.Parent
		if b.Tag == "li" && parent != nil {
			parent = parent.Parent
		}
		st := states[parent]
		if st == nil || i <= st.first || i > st.end || !isProse(b) {
			continue
		}
		if b.Tag == "p" {
			if b.Element.Attrs["class"] == st.style {
				out = append(out, i)
			}
		} else if continueTagRe.MatchString(b.Tag) {
			out = append(out, i)
		}
	}
	return out
}

// restoreProse 对齐上游 bc()：
// 1. 若首段之前紧邻一个与 description/og:description 完全一致的可见长段落，则补回作为导语。
// 2. 补回夹在两个高置信同父级 <p> 之间（间隔 1-2 块）、无外链/广告提示的长段落。
func restoreProse(doc *features.Document, selected []int, scores []float64) []int {
	if len(selected) == 0 {
		return selected
	}
	out := slices.Clone(selected)
	first := out[0]
	if first > 0 {
		prev := &doc.Blocks[first-1]
		if prev.Tag == "p" && len([]rune(prev.Text)) >= 50 && !prev.IsHidden &&
			!hasAncestorTag(prev.Element, "aside", "nav", "footer", "a") {
			normPrev := render.NormWS(prev.Text)
			for _, m := range doc.Root.FindAll("meta", nil) {
				key := strings.ToLower(m.Attrs["name"])
				if key == "" {
					key = strings.ToLower(m.Attrs["property"])
				}
				if (key == "description" || key == "og:description") && render.NormWS(m.Attrs["content"]) == normPrev {
					out = append([]int{first - 1}, out...)
					break
				}
			}
		}
	}
	for o := len(out) - 1; o > 0; o-- {
		l, c := out[o-1], out[o]
		if c-l < 2 || c-l > 3 || min(scores[l], scores[c]) < 0.85 {
			continue
		}
		r, h := &doc.Blocks[l], &doc.Blocks[c]
		a := r.Element.Parent
		if r.Tag != "p" || h.Tag != "p" || a != h.Element.Parent {
			continue
		}
		var fill []int
		for d := l + 1; d < c; d++ {
			f := &doc.Blocks[d]
			if scores[d] < 0.35 || len([]rune(f.Text)) < 80 || !isPlainParagraph(f) {
				break
			}
			ancs := f.Element.Ancestors()
			if !slices.Contains(ancs, a) {
				break
			}
			bad := false
			for _, g := range append([]*dom.Node{f.Element}, ancs...) {
				if g.Tag == "a" || promoNoiseRe.MatchString(g.Attrs["class"]) {
					bad = true
					break
				}
			}
			if bad {
				break
			}
			fill = append(fill, d)
		}
		if len(fill) == c-l-1 {
			out = slices.Insert(out, o, fill...)
		}
	}
	return out
}

// recoverProse 对齐上游 Ar()：当整页分类器偏低或未选出块时，
// 基于同一父容器下连续干净正文块的加权得分尝试恢复文章主体区间。
func recoverProse(doc *features.Document, rawScores []float64, pageProb float64, passage *model.Forest) *proseRecovery {
	blocks := doc.Blocks
	h1 := doc.Root.Find("h1", nil)
	hasArticleMeta := strings.EqualFold(doc.Meta.OGType, "article") || len(doc.Meta.JSONLDArticles) > 0

	var curParent *dom.Node
	start, countWords, maxFree := 0, 0, 0
	weightedScore, passageWeighted, bestWeighted := 0.0, 0.0, 0.0
	var best *proseRecovery

	for p := 0; p < len(blocks); p++ {
		g := &blocks[p]
		if !isProse(g) || !articleEdgeTagRe.MatchString(g.Tag) ||
			(g.Tag == "pre" && !preSentenceRe.MatchString(g.Text)) ||
			(g.Tag == "table" && g.Element.Find("p", nil) == nil && g.Element.Find("br", nil) == nil && !sentenceEndRe.MatchString(g.Text)) {
			countWords = 0
			continue
		}
		if countWords == 0 || g.Element.Parent != curParent {
			curParent = g.Element.Parent
			start = p
			passageWeighted, weightedScore, countWords, maxFree = 0, 0, 0, 0
		}
		free := g.WordCount - g.LinkWordCount
		if free > maxFree {
			maxFree = free
		}
		countWords += free
		weightedScore += rawScores[p] * float64(free)
		passageWeighted += passage.Predict(doc.Body[p]) * float64(free)
		if maxFree < 15 || weightedScore <= bestWeighted {
			continue
		}
		w := weightedScore / float64(countWords)
		hasPunct := sentenceEndRe.MatchString(g.Text)
		hasLead := (hasArticleMeta || (h1 != nil && h1.NodeID < g.Element.NodeID)) && hasPunct
		strong := w >= 0.5 && passageWeighted >= float64(countWords)*0.5
		brief := hasLead && strong && !strings.HasPrefix(strings.ToLower(doc.Meta.OGType), "product") &&
			(doc.Doc[6] <= 1 || (doc.Doc[4] == 1 && doc.Meta.OGTitle != ""))
		if !brief {
			minWords := 40
			if start == p {
				minWords = 60
			}
			if countWords < minWords {
				continue
			}
		}
		confVal := pageProb
		if pageProb < 0.5 {
			multiOrLong := start != p || (countWords >= 80 && hasPunct)
			if brief || (multiOrLong && strong) || (len(blocks) == 1 && countWords >= 160) {
				confVal = w
			} else {
				confVal = (pageProb + w) / 2.0
			}
		}
		if w < 0.25 || confVal < 0.5 {
			continue
		}
		best = &proseRecovery{start: start, end: p, confidence: confVal, brief: brief}
		bestWeighted = weightedScore
	}
	return best
}

// articleEdges 对齐上游 _l()：裁剪正文主容器结束后误纳入的底部导航/链接块/页脚列表。
func articleEdges(blocks []dom.Block, selected []int, scores []float64) []int {
	var curParent *dom.Node
	count, words := 0, 0
	lastCore := -1
	for r := 0; r < len(selected); r++ {
		h := &blocks[selected[r]]
		if (h.Tag != "p" && h.Tag != "div") || h.LinkWordCount*4 >= h.WordCount ||
			len(h.Context.ChromeClassFlags) > 0 || h.IsHidden {
			continue
		}
		if curParent != h.Element.Parent {
			curParent = h.Element.Parent
			count, words = 0, 0
		}
		count++
		words += h.WordCount
		if words >= 80 && (count >= 3 || (h.Tag == "div" && h.WordCount >= 80)) {
			lastCore = r
		}
	}
	if lastCore < 0 || lastCore+1 == len(selected) {
		return selected
	}
	coreParent := blocks[selected[lastCore]].Element.Parent
	for r := lastCore + 1; r < len(selected); r++ {
		h := selected[r]
		a := &blocks[h]
		u := a.Element
		if a.Context.InArticle || (coreParent != nil && coreParent.NodeID <= u.NodeID && u.NodeID <= coreParent.Stop) {
			continue
		}
		linkGap := 0
		sawFooter := false
		for b := selected[r-1] + 1; b < h; b++ {
			w := &blocks[b]
			if w.Context.InFooter || w.Context.HasChrome("footer") {
				sawFooter = true
			}
			if w.WordCount-w.LinkWordCount >= 15 {
				linkGap = 0
			} else if w.LinkCount > 0 && w.LinkWordCount == w.WordCount {
				linkGap++
			}
		}
		parentTag := ""
		if u.Parent != nil {
			parentTag = u.Parent.Tag
		}
		if (sawFooter && (parentTag == "body" || parentTag == "html") && a.Tag == "#inline") ||
			(r == len(selected)-1 && !a.Context.InHeader && (linkGap >= 2 || sawFooter || a.LinkCount >= 5) &&
				a.LinkCount >= 2 && a.LinkWordCount*2 > a.WordCount && !proseEndSkipRe.MatchString(a.Tag) &&
				!(a.Tag == "table" && dom.HasTableSemantics(u))) {
			return selected[:r]
		}
		isListBreak := linkGap > 0 && a.Tag == "li" && h > 0 && blocks[h-1].Tag == "li" && u.Parent != blocks[h-1].Element.Parent
		isLowScoreBreak := scores[h] < 0.85 && (sawFooter || linkGap >= 2)
		if !isListBreak && !isLowScoreBreak {
			continue
		}
		proseCount := 0
		keepTail := false
		for b := r; b < len(selected); b++ {
			x := &blocks[selected[b]]
			if x.Context.InArticle || dom.HeadingTags[x.Tag] || x.Tag == "blockquote" || x.Tag == "pre" || x.Tag == "table" {
				keepTail = true
				break
			}
			if (x.Tag == "p" || x.Tag == "div") && x.WordCount-x.LinkWordCount >= 15 {
				proseCount++
				if proseCount > 1 || scores[selected[b]] >= 0.85 {
					keepTail = true
					break
				}
			}
		}
		if !keepTail {
			return selected[:r]
		}
	}
	return selected
}

// trimDetached 对齐上游 un()：先执行 articleEdges，再裁剪核心正文前后孤立的噪声/导航/布局表格块。
func trimDetached(blocks []dom.Block, selected []int, scores []float64) []int {
	selected = articleEdges(blocks, selected, scores)
	firstCore, lastCore := -1, -1
	totalFree := 0
	for _, h := range selected {
		a := &blocks[h]
		if a.WordCount < 15 || a.LinkWordCount*4 >= a.WordCount || len(a.Context.ChromeClassFlags) > 0 || a.IsHidden {
			continue
		}
		if a.Tag == "table" {
			if a.WordCount < 80 || scores[h] < 0.7 {
				continue
			}
		} else if (a.Tag != "p" && a.Tag != "div" && a.Tag != "#inline" && a.Tag != "blockquote") || scores[h] < 0.85 {
			continue
		}
		if firstCore < 0 {
			firstCore = h
		}
		lastCore = h
		totalFree += a.WordCount - a.LinkWordCount
	}
	if firstCore < 0 || totalFree < 80 {
		return selected
	}
	isEdgeNoise := func(h, anchor int) bool {
		u := &blocks[h]
		d := u.Element
		c := u.Context
		if c.InNav || c.InFooter || c.InAside || c.HasChrome("footer") ||
			c.HasChrome("sidebar") || c.HasChrome("menu") || c.HasChrome("related") {
			return true
		}
		if u.Tag == "table" && !c.InArticle && d.Parent != blocks[anchor].Element.Parent && u.LinkCount >= 3 {
			parentTag := ""
			if d.Parent != nil {
				parentTag = d.Parent.Tag
			}
			if (u.LinkWordCount*2 >= u.WordCount || (scores[h] < 0.85 && parentTag == "td")) && !dom.HasTableSemantics(d) {
				return true
			}
		}
		return false
	}
	lo, hi := 0, len(selected)-1
	for lo < len(selected) && selected[lo] < firstCore && isEdgeNoise(selected[lo], firstCore) {
		lo++
	}
	for hi >= lo && selected[hi] > lastCore && isEdgeNoise(selected[hi], lastCore) {
		hi--
	}
	if lo > 0 || hi+1 < len(selected) {
		return slices.Clone(selected[lo : hi+1])
	}
	return selected
}

// isBoilerplateNode 对齐上游 fn()：标记订阅弹窗、免责声明、相关推荐及广告容器节点。
func isBoilerplateNode(n *dom.Node, cache map[*dom.Node]bool) bool {
	if n == nil || n.Tag == "body" || n.Tag == "main" || n.Tag == "article" || n.Tag == "#document" {
		return false
	}
	if v, ok := cache[n]; ok {
		return v
	}
	sig := n.Attrs["aria-label"] + " " + n.Attrs["data-testid"]
	if newsletterAriaRe.MatchString(sig) {
		cache[n] = true
		return true
	}
	if n.Stop-n.NodeID < 20 {
		clsID := n.Attrs["class"] + " " + n.Attrs["id"]
		hasPitch := newsletterClassRe.MatchString(clsID)
		hasHeading := false
		if !hasPitch && n.Tag == "section" {
			for _, ch := range n.Children {
				if ch.Node != nil && (ch.Node.Tag == "h2" || ch.Node.Tag == "h3" || ch.Node.Tag == "h4") &&
					newsletterWordRe.MatchString(ch.Node.ReadableText(false)) {
					hasHeading = true
					break
				}
			}
		}
		if hasPitch || hasHeading {
			txt := n.ReadableText(false)
			if len([]rune(txt)) < 360 && newsletterWordRe.MatchString(txt) {
				cache[n] = true
				return true
			}
		}
	}
	res := isBoilerplateNode(n.Parent, cache)
	cache[n] = res
	return res
}

// articleContent 对齐上游 dn()：剔除重复摘要、广告短代码、打印按钮、文末版权与责编行，
// 并返回被标记为噪声的节点集合以便后续选根时避开误包容器。
func articleContent(doc *features.Document, selected []int, title string) ([]int, map[*dom.Node]bool) {
	boiler := make(map[*dom.Node]bool)
	articles := doc.Root.FindAll("article", nil)
	var singleArt *dom.Node
	if len(articles) == 1 {
		singleArt = articles[0]
	}
	var mainAnc *dom.Node
	if singleArt != nil {
		for _, a := range singleArt.Ancestors() {
			if a.Tag == "main" {
				mainAnc = a
				break
			}
		}
	}
	containsNode := func(parent, child *dom.Node) bool {
		return parent != nil && child != nil && parent.NodeID <= child.NodeID && child.NodeID <= parent.Stop
	}
	if mainAnc != nil && singleArt.Find("h1", nil) == nil {
		insideLen, outsideLen := 0, 0
		for _, d := range selected {
			f := &doc.Blocks[d]
			if containsNode(singleArt, f.Element) {
				insideLen += len([]rune(f.Text))
			} else if f.Tag == "p" && containsNode(mainAnc, f.Element) && f.Element.NodeID < singleArt.NodeID &&
				len(f.Context.ChromeClassFlags) == 0 && !f.IsHidden && f.LinkWordCount*4 < f.WordCount {
				outsideLen += len([]rune(f.Text))
			}
		}
		if outsideLen > max(3*insideLen, 300) {
			boiler[singleArt] = true
		}
	}

	var keep []int
	for a, u := range selected {
		d := &doc.Blocks[u]
		f := d.Element
		p := d.Text
		if a < 3 && d.Tag == "div" && len([]rune(p)) < 500 && a+1 < len(selected) {
			if gm := summaryPrefixRe.FindStringSubmatch(p); gm != nil {
				next := &doc.Blocks[selected[a+1]]
				if next.Tag == "p" && strings.Contains(next.Text, gm[1]) {
					boiler[f] = true
					continue
				}
			}
		}
		if d.Context.InButton || f.Attrs["id"] == "publish_time" ||
			(boiler[singleArt] && containsNode(singleArt, f)) ||
			isBoilerplateNode(f, boiler) ||
			adShortcodeRe.MatchString(p) || printCloseRe.MatchString(p) ||
			(d.Tag == "p" && d.LinkCount == 1 && d.LinkWordCount >= d.WordCount-2 && relatedLinkRe.MatchString(p)) ||
			(len(keep) == 0 && d.Tag == "li" && (p == title || (len([]rune(p)) < 100 && sourceLineRe.MatchString(p)))) {
			continue
		}
		keep = append(keep, u)
	}
	if len(keep) == 0 {
		return selected, boiler
	}
	end := len(keep)
	words := 0
	for j := len(keep) - 1; j > 0; j-- {
		b := &doc.Blocks[keep[j]]
		parentCls := ""
		if b.Element.Parent != nil {
			parentCls = b.Element.Parent.Attrs["class"]
		}
		if closingCredRe.MatchString(b.Text) || (b.Tag == "p" && copyrightClsRe.MatchString(parentCls) && copyrightRe.MatchString(b.Text)) {
			end = j
			continue
		}
		if b.Tag == "p" && b.LinkWordCount*4 < b.WordCount {
			words += b.WordCount
			if words >= 40 {
				break
			}
		}
	}
	return slices.Clone(keep[:end]), boiler
}

// documentRoot 对齐上游 dc()：识别特殊文章/长推文/邮件/评论主体容器。
func documentRoot(doc *features.Document, articles []*dom.Node, selected []int) *dom.Node {
	var cands []*dom.Node
	pageTitle := doc.Meta.PageTitle
	for _, l := range doc.Root.Order {
		_, hasHidden := l.Attrs["hidden"]
		if l.Tag == "div" && hasHidden && l.Attrs["role"] != "tabpanel" && !hasAncestorAttr(l, "role", "tabpanel") &&
			l.Find("h1", nil) != nil && len(selected) > 0 &&
			allSelectedInside(doc.Blocks, selected, l) &&
			anySelectedLongP(doc.Blocks, selected) {
			return l
		}
		if l.Attrs["data-testid"] == "twitterArticleRichTextView" &&
			hasAncestorAttr(l, "data-testid", "twitterArticleReadView") && !l.Context.IsHidden {
			return l
		}
		if l.Context.IsHidden && strings.Contains(l.Attrs["class"], "letter-body") &&
			l.Find("h1", nil) != nil && !hasAncestorAttr(l, "role", "tabpanel") {
			allPInside := len(selected) > 0
			hasP := false
			for _, idx := range selected {
				b := &doc.Blocks[idx]
				if b.Tag == "p" {
					hasP = true
					if !slices.Contains(b.Element.Ancestors(), l) {
						allPInside = false
						break
					}
				}
			}
			if allPInside && hasP {
				return l
			}
		}
		if l.Context.IsHidden || (l.Tag != "div" && l.Tag != "section") {
			continue
		}
		c := l.Attrs["class"]
		if feedCommentRe.MatchString(c) {
			r := []rune(render.NormWS(l.ReadableText(false)))
			if len(r) > 40 {
				r = r[:40]
			}
			rs := string(r)
			hasPermalink := slices.ContainsFunc(l.Ancestors(), func(h *dom.Node) bool {
				return feedPermalinkRe.MatchString(h.Attrs["class"])
			})
			if hasPermalink || (len(r) >= 24 && strings.Contains(pageTitle, rs)) {
				return l
			}
		}
		if strings.Contains(c, "letter-body") {
			hasEmailMeta := l.Parent != nil && slices.ContainsFunc(l.Parent.Children, func(ch dom.Child) bool {
				return ch.Node != nil && ch.Node.HasClass("email-meta")
			})
			if hasEmailMeta || (l.Find("h1", nil) != nil && l.Find("p", nil) != nil && len(articles) == 0) {
				return l
			}
		}
		if (l.Attrs["itemprop"] == "articleBody" || articleBodyClsRe.MatchString(c)) &&
			!hasAncestorTag(l, "aside", "nav", "footer", "template") &&
			l.Find("p", nil) != nil {
			cands = append(cands, l)
		}
	}
	if len(cands) == 1 {
		l := cands[0]
		firstP := -1
		for _, r := range selected {
			if doc.Blocks[r].Tag == "p" {
				firstP = r
				break
			}
		}
		pInside := firstP < 0 || (doc.Blocks[firstP].Element.NodeID >= l.NodeID && doc.Blocks[firstP].Element.NodeID <= l.Stop)
		if pInside && len(l.FindAll("p", nil)) > 1 && (len(articles) == 0 || (len(articles) == 1 && slices.Contains(l.Ancestors(), articles[0]))) {
			return l
		}
	}
	if len(articles) == 0 || articles[0].Context.IsHidden {
		return nil
	}
	o := articles[0]
	if len(articles) > 1 {
		if len(articles) >= 3 && len(selected) <= 2 && len(selected) > 0 {
			allSib := true
			for _, l := range articles[1:] {
				if l.Parent != articles[1].Parent || l.Stop > o.Stop {
					allSib = false
					break
				}
			}
			allBefore := true
			for _, idx := range selected {
				nid := doc.Blocks[idx].Element.NodeID
				if nid >= articles[1].NodeID || nid < o.NodeID {
					allBefore = false
					break
				}
			}
			badAnc := slices.ContainsFunc(articles[1].Ancestors(), func(l *dom.Node) bool {
				return relatedCommentRe.MatchString(l.Attrs["class"])
			})
			if allSib && allBefore && !badAnc {
				return o
			}
		}
		return nil
	}
	if len(o.FindAll("p", nil)) <= 6 && (o.Find("pre", nil) != nil || o.Find("dl", nil) != nil) &&
		hasDescendantTag(o, "h2", "h3", "h4", "h5", "h6") && o.Find("p", nil) != nil &&
		!hasDescendantMatch(o, func(l *dom.Node) bool { return l.Tag == "aside" || l.Attrs["role"] == "tabpanel" }) {
		return o
	}
	return nil
}

// selectDocumentRange 对齐上游 pc()：为富渲染器选择 main 根节点与需要裁剪的边界节点集合 bounds。
func selectDocumentRange(doc *features.Document, selected []int, notes *render.NoteSet, clipped bool, rootForest *model.Forest, boiler map[*dom.Node]bool) (*dom.Node, map[*dom.Node]bool) {
	articles := doc.Root.FindAll("article", nil)
	if o := documentRoot(doc, articles, selected); o != nil {
		if clipped && len(selected) > 0 && !o.Context.IsHidden {
			linkHeavy := 0
			sawChrome := false
			for d := selected[len(selected)-1] + 1; d < len(doc.Blocks); d++ {
				f := &doc.Blocks[d]
				if f.Element.NodeID > o.Stop {
					break
				}
				if f.Element.NodeID < o.NodeID {
					continue
				}
				if f.LinkCount > 0 && f.LinkWordCount*2 >= f.WordCount {
					linkHeavy++
				}
				if len(f.Context.ChromeClassFlags) > 0 {
					sawChrome = true
				}
			}
			if linkHeavy >= 3 && sawChrome {
				picked := gatherBlocks(doc.Blocks, selected)
				return render.SpanRange(o, doc.Root, doc.Blocks, notes, picked, true)
			}
		}
		return o, map[*dom.Node]bool{}
	}

	var l *dom.Node
	if len(articles) == 1 && !boiler[articles[0]] {
		l = articles[0]
	} else {
		l = doc.Root.Find("main", nil)
	}
	if !clipped {
		var best *dom.Node
		bestP := -1.0
		for _, st := range doc.Stats {
			if len(st.X) == 0 {
				continue
			}
			u := st.Node
			if u.Context.IsHidden && (u.Attrs["role"] == "tabpanel" || hasAncestorAttr(u, "role", "tabpanel")) {
				continue
			}
			p := rootForest.Predict(st.X)
			if best == nil || p > bestP {
				best = u
				bestP = p
			}
		}
		var main *dom.Node
		if best != nil && bestP >= 0.5 {
			main = best
		} else if l != nil {
			main = l
		} else if body := doc.Root.Find("body", nil); body != nil {
			main = body
		} else {
			main = doc.Root
		}
		return main, map[*dom.Node]bool{}
	}

	c := l
	if c == nil {
		if body := doc.Root.Find("body", nil); body != nil {
			c = body
		} else {
			c = doc.Root
		}
	}
	if c.Tag == "main" && len(doc.Root.FindAll("main", nil)) > 1 {
		for _, u := range selected {
			b := &doc.Blocks[u]
			if isPlainParagraph(b) && b.WordCount >= 15 {
				for _, anc := range b.Element.Ancestors() {
					if anc.Tag == "main" {
						c = anc
						break
					}
				}
				break
			}
		}
	}
	var inside []int
	for _, a := range selected {
		nid := doc.Blocks[a].Element.NodeID
		if c.NodeID <= nid && nid <= c.Stop {
			inside = append(inside, a)
		}
	}
	if len(inside) == 0 {
		inside = selected
	}
	picked := gatherBlocks(doc.Blocks, inside)
	return render.SpanRange(c, doc.Root, doc.Blocks, notes, picked, clipped)
}

func gatherBlocks(blocks []dom.Block, indices []int) []dom.Block {
	out := make([]dom.Block, 0, len(indices))
	for _, idx := range indices {
		if idx >= 0 && idx < len(blocks) {
			out = append(out, blocks[idx])
		}
	}
	return out
}

func allSelectedInside(blocks []dom.Block, selected []int, container *dom.Node) bool {
	for _, idx := range selected {
		nid := blocks[idx].Element.NodeID
		if nid < container.NodeID || nid > container.Stop {
			return false
		}
	}
	return true
}

func anySelectedLongP(blocks []dom.Block, selected []int) bool {
	for _, idx := range selected {
		if blocks[idx].Tag == "p" && len([]rune(blocks[idx].Text)) > 100 {
			return true
		}
	}
	return false
}

func hasAncestorTag(n *dom.Node, tags ...string) bool {
	for _, a := range n.Ancestors() {
		for _, t := range tags {
			if a.Tag == t {
				return true
			}
		}
	}
	return false
}

func hasAncestorAttr(n *dom.Node, key, val string) bool {
	for _, a := range n.Ancestors() {
		if a.Attrs[key] == val {
			return true
		}
	}
	return false
}

func hasDescendantTag(n *dom.Node, tags ...string) bool {
	for _, el := range n.IterElements(nil) {
		for _, t := range tags {
			if el.Tag == t {
				return true
			}
		}
	}
	return false
}

func hasDescendantMatch(n *dom.Node, pred func(*dom.Node) bool) bool {
	for _, el := range n.IterElements(nil) {
		if pred(el) {
			return true
		}
	}
	return false
}
