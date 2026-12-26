package features

import (
	neturl "net/url"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/SakurazukiRio/webxtract/packages/go-webxtract/internal/dom"
	"github.com/SakurazukiRio/webxtract/packages/go-webxtract/internal/meta"
)

// Candidate 表示待打分的标题、作者或日期候选条目。
type Candidate struct {
	Value string
	Raw   string
	Bits  [12]int
	Hits  int
	Node  *dom.Node
	X     []float64
}

// RootStat 保存 DOM 容器节点聚合后的块统计信息。
type RootStat struct {
	Node     *dom.Node
	First    int
	Last     int
	Density  float64
	Count    int
	Words    int
	Linked   int
	Prose    int
	Longest  int
	Paras    int
	Repeated *siblingGroup
	Ordinal  int
	Vector   [10]float64
	VecReady bool
	X        []float64
}

type siblingGroup struct {
	n     int
	words int
}

// Document 承载解析产物以及编译对齐后的 v10.4 全套特征向量。
type Document struct {
	Root   *dom.Node
	Meta   *meta.Metadata
	Blocks []dom.Block
	Doc    [13]float64
	Body   [][]float64
	Title  []Candidate
	Author []Candidate
	Date   []Candidate
	Stats  []*RootStat
	ByNode []*RootStat
	Paths  [][]*RootStat

	n         int
	total     int
	totalFree int
	headingK  string
	proseBef  []int
	proseAft  []int
	h1        *dom.Node
}

var (
	titleSplitRe = regexp.MustCompile(`\s+[|:•·»«‹›<>–—~\-]\s+|\s*[»«›‹|]\s*`)
	pathDateRe   = regexp.MustCompile(`(?:^|/)((?:19|20)\d\d)[/-](\d\d?)[/-](\d\d?)(?:[-/]|$)`)
	protoHostRe  = regexp.MustCompile(`(?i)^(?:https?:)?//[^/]+`)
)

// Build 解析原始 HTML 并构建编译对齐后的 v10.4 特征向量。
func Build(rawHTML string, preserveRich bool, pageURL string) *Document {
	root := dom.ParseHTML(dom.TrimPage(rawHTML, preserveRich))
	blocks, datelines := dom.ExtractBlocks(root, meta.IsMonthYear)
	m := meta.Extract(root)

	n := len(blocks)
	byNode := make([]*RootStat, len(root.Order)+1)
	var stats []*RootStat
	paths := make([][]*RootStat, n)
	counts := make(map[string]int, n)

	var endNode *dom.Node
	if root.Find("body", nil) != nil {
		endNode = root
	}
	h1 := root.Find("h1", nil)
	headingTitle := m.OGTitle
	if headingTitle == "" {
		headingTitle = m.PageTitleStripped
	}
	headingKey := Key(headingTitle)

	proseBef := make([]int, n+1)
	proseAft := make([]int, n+1)
	prefix := make([]int, n+1)
	total, headings, paragraphs := 0, 0, 0
	for i := 0; i < n; i++ {
		b := &blocks[i]
		last := &blocks[n-1-i]
		total += b.WordCount
		if b.Tag == "h1" {
			headings++
		}
		if b.Tag == "p" {
			paragraphs++
		}
		freeLen := b.WordCount - b.LinkWordCount
		prefix[i+1] = prefix[i] + freeLen
		proseBef[i+1] = max(proseBef[i], freeLen)
		proseAft[i+1] = max(proseAft[i], last.WordCount-last.LinkWordCount)
	}

	longest, links := 0, 0
	for i := 0; i < n; i++ {
		b := &blocks[i]
		counts[b.Text]++
		links += b.LinkWordCount
		if b.WordCount > blocks[longest].WordCount {
			longest = i
		}
		c := b.Context
		evidence := 0.0
		if !b.IsHidden && !c.InNav && !c.InFooter && !c.InAside && len(c.ChromeClassFlags) == 0 && b.WordCount > 0 {
			diff := float64(b.WordCount - b.LinkWordCount)
			evidence = (diff * diff) / float64(b.WordCount)
		}
		var path []*RootStat
		for p := b.Element; p != nil && p != endNode; p = p.Parent {
			if p.NodeID < 0 || p.NodeID >= len(byNode) {
				continue
			}
			z := byNode[p.NodeID]
			if z == nil {
				z = &RootStat{Node: p, First: i, Last: i}
				byNode[p.NodeID] = z
				stats = append(stats, z)
			}
			if len(path) > 0 && len(path) <= 5 {
				z.Density += evidence / float64(len(path))
			}
			path = append(path, z)
			z.Last = i
			z.Count++
			z.Words += b.WordCount
			z.Linked += b.LinkWordCount
			z.Prose += b.WordCount - b.LinkWordCount
			if b.WordCount > z.Longest {
				z.Longest = b.WordCount
			}
			if b.Tag == "p" {
				z.Paras++
			}
		}
		paths[i] = path
	}

	totalFree := total - links
	pathInfo := make([]map[string]*siblingGroup, len(byNode))
	for _, z := range stats {
		k := z.Node.Parent
		if k == nil || k.NodeID < 0 || k.NodeID >= len(pathInfo) {
			continue
		}
		if pathInfo[k.NodeID] == nil {
			pathInfo[k.NodeID] = make(map[string]*siblingGroup)
		}
		sig := z.Node.Tag + " " + z.Node.Attrs["class"]
		g := pathInfo[k.NodeID][sig]
		if g == nil {
			g = &siblingGroup{}
			pathInfo[k.NodeID][sig] = g
		}
		z.Repeated = g
		z.Ordinal = g.n
		g.n++
		g.words += z.Words
	}

	longestWords := 0
	if n > 0 {
		longestWords = blocks[longest].WordCount
	}
	docVec := [13]float64{
		float64(n),
		float64(total),
		ratio(links, total),
		float64(longestWords),
		float64(headings),
		float64(paragraphs),
		float64(len(root.FindAll("article", nil))),
		float64(len(m.JSONLDArticles)),
		b2f(strings.EqualFold(m.OGType, "article")),
		float64(len(m.MetaDates)),
		float64(len(m.MetaAuthors)),
		b2f(m.OGTitle != ""),
		ratio(total, n),
	}

	summary := func(z *RootStat) [10]float64 {
		if z == nil {
			return [10]float64{}
		}
		if !z.VecReady {
			z.Vector = [10]float64{
				float64(z.Count),
				float64(z.Words),
				ratio(z.Linked, z.Words),
				ratio(z.Prose, totalFree),
				float64(z.Longest),
				float64(z.Paras),
				ratio(z.Words, z.Count),
				ratio(z.First, n),
				ratio(z.Last+1, n),
				b2f(z.First <= longest && z.Last >= longest),
			}
			z.VecReady = true
		}
		return z.Vector
	}
	repeats := func(z *RootStat) [3]float64 {
		if z == nil || z.Repeated == nil {
			return [3]float64{}
		}
		return [3]float64{float64(z.Repeated.n), float64(z.Ordinal), ratio(z.Words, z.Repeated.words)}
	}

	// 正文密度胜出容器
	peak := 0.0
	var winner *RootStat
	for _, z := range stats {
		if z.Words > 0 {
			z.Density *= 1.0 - float64(z.Linked)/float64(z.Words)
		}
		if z.Density > peak {
			peak = z.Density
			winner = z
		}
	}
	if peak == 0 {
		peak = 1
	}

	// 构建严格对齐 dist/index.js 编译结果 wt[0..98] 的 99 槽正文块特征向量。
	// 复用单个 strings.Builder 避免每个块重复申请缓冲区。
	labelCache := make(map[string][6]float64)
	var depthSB strings.Builder
	depthStats := func(path []*RootStat) [6]float64 {
		depthSB.Reset()
		for j := 0; j < len(path) && j < 5; j++ {
			if j > 0 {
				depthSB.WriteByte(' ')
			}
			a := path[j].Node.Attrs
			depthSB.WriteString(a["class"])
			depthSB.WriteByte(' ')
			depthSB.WriteString(a["id"])
			depthSB.WriteByte(' ')
			depthSB.WriteString(a["role"])
		}
		sig := depthSB.String()
		if cached, ok := labelCache[sig]; ok {
			return cached
		}
		low := asciiLower(sig)
		val := [6]float64{
			b2f(matchDepthComment(low)),
			b2f(matchDepthRecommend(low)),
			b2f(matchDepthByline(low)),
			b2f(matchDepthContent(low)),
			b2f(matchDepthFigure(low)),
			b2f(matchDepthMenu(low)),
		}
		labelCache[sig] = val
		return val
	}

	h1ID := 0
	if h1 != nil {
		h1ID = h1.NodeID
	}

	// 单次连续分配所有正文块 99 槽特征向量，将 n 次小切片堆分配降为 1 次。
	bodyFlat := make([]float64, n*99)
	bodyVecs := make([][]float64, n)
	for i := 0; i < n; i++ {
		b := &blocks[i]
		p := b.Element
		c := b.Context
		path := paths[i]
		b.Unique = counts[b.Text] == 1

		rel := 0.0
		winIdx := -1
		for j := 1; j < len(path); j++ {
			if j <= 5 && path[j].Density > rel {
				rel = path[j].Density
			}
			if winIdx < 0 && winner != nil && path[j] == winner {
				winIdx = j - 1
			}
		}
		free := float64(b.WordCount - b.LinkWordCount)
		d1 := 0.0
		if len(path) > 1 {
			d1 = path[1].Density
		}
		d2 := 0.0
		if len(path) > 2 {
			d2 = path[2].Density
		}
		wc := float64(b.WordCount)
		if wc == 0 {
			wc = 1
		}
		bt := [8]float64{
			free,
			float64(utf8.RuneCountInString(b.Text)) / wc,
			free / peak,
			float64(max(-1, winIdx)),
			rel / peak,
			d1 / peak,
			d2 / peak,
			peak,
		}

		var nearStat, farStat *RootStat
		if len(path) > 1 {
			nearStat = path[1]
		}
		if len(path) > 2 {
			farStat = path[2]
		}
		tt := depthStats(path)
		qt := repeats(nearStat)
		jt := repeats(farStat)

		var inner, outer [10]float64
		if len(path) > 0 {
			iz := path[0]
			if len(path) > 1 {
				iz = path[1]
			}
			inner = summary(iz)
			oz := iz
			if len(path) > 2 {
				oz = path[2]
			}
			outer = summary(oz)
		}

		sameParent := func(off int) float64 {
			j := i + off
			if j < 0 || j >= n {
				return 0
			}
			return b2f(blocks[j].Element.Parent == p.Parent)
		}
		prevLinkWords := -1.0
		prevIsP := 0.0
		if i-1 >= 0 {
			prevLinkWords = float64(blocks[i-1].LinkWordCount)
			prevIsP = b2f(blocks[i-1].Tag == "p")
		}
		nextWords := -1.0
		nextIsP := 0.0
		if i+1 < n {
			nextWords = float64(blocks[i+1].WordCount)
			nextIsP = b2f(blocks[i+1].Tag == "p")
		}
		parentTag := ""
		if p.Parent != nil {
			parentTag = p.Parent.Tag
		}

		// 严格对齐 dist/index.js 编译后的 99 个特征槽位 wt[0..98]，直接写入预分配连续切片。
		v := bodyFlat[i*99 : (i+1)*99]
		v[0] = float64(p.Depth)
		v[1] = b2f(p.Context.InMain)
		v[2] = b2f(p.Context.InArticle)
		v[3] = b2f(p.Context.InAside)
		v[4] = b2f(p.Context.InNav)
		v[5] = b2f(p.Context.InHeader)
		v[6] = b2f(p.Context.InFooter)
		v[7] = float64(len(p.Context.ChromeClassFlags))
		v[8] = b2f(p.Context.HasChrome("comment"))
		v[9] = b2f(p.Context.HasChrome("newsletter"))
		v[10] = b2f(p.Context.IsHidden)
		v[11] = b2f(p.Context.HasExtraction("author"))
		v[12] = b2f(p.Context.HasExtraction("title"))
		v[13] = b2f(p.Context.HasExtraction("post-content"))
		v[14] = b2f(p.Context.HasExtraction("entry-content"))
		v[15] = b2f(p.Context.HasExtraction("article-body"))
		v[16], v[17], v[18], v[19], v[20], v[21] = tt[0], tt[1], tt[2], tt[3], tt[4], tt[5]
		v[22], v[23] = qt[0], qt[2]
		v[24], v[25], v[26] = jt[0], jt[1], jt[2]
		v[27] = b2f(matchBodyBoiler(b.Text))
		v[28] = b2f(matchBodyEndPunct(b.Text))
		v[29] = float64(i)
		v[30] = float64(b.WordCount)
		v[31] = float64(b.LinkWordCount)
		v[32] = ratio(b.LinkWordCount, b.WordCount)
		v[33] = b2f(b.Tag == "p")
		v[34] = b2f(b.Tag == "li")
		v[35] = b2f(b.Tag == "table")
		v[36] = b2f(b.Tag == "pre")
		v[37] = b2f(b.Tag == "div")
		v[38] = b2f(c.InCode)
		v[39] = float64(counts[b.Text])
		v[40] = ratio(prefix[i], totalFree)
		v[41] = ratio(prefix[i+1], totalFree)
		v[42] = float64(p.NodeID - h1ID)
		v[43] = float64(len(path))
		v[44] = float64(proseBef[i])
		v[45] = float64(proseAft[n-i-1])
		v[46] = b2f(parentTag == "article")
		v[47] = b2f(parentTag == "main")
		v[48] = b2f(b.Tag == "figcaption")
		v[49] = float64(utf8.RuneCountInString(b.Text))
		v[50] = sameParent(-2)
		v[51] = prevLinkWords
		v[52] = sameParent(-1)
		v[53] = prevIsP
		v[54] = nextWords
		v[55] = sameParent(1)
		v[56] = nextIsP
		v[57] = sameParent(2)
		v[58] = float64(prefix[i] - prefix[max(0, i-3)])
		v[59] = float64(prefix[min(n, i+4)] - prefix[i+1])
		v[60] = float64(prefix[i] - prefix[max(0, i-10)])
		v[61] = float64(prefix[min(n, i+11)] - prefix[i+1])
		v[62], v[63], v[64], v[65], v[66] = inner[0], inner[1], inner[2], inner[3], inner[4]
		v[67], v[68], v[69], v[70] = inner[5], inner[6], inner[7], inner[8]
		v[71], v[72], v[73], v[74], v[75] = outer[0], outer[1], outer[2], outer[3], outer[4]
		v[76], v[77], v[78], v[79] = outer[5], outer[6], outer[7], outer[8]
		v[80], v[81], v[82], v[83], v[84] = docVec[0], docVec[1], docVec[2], docVec[3], docVec[4]
		v[85], v[86], v[87], v[88], v[89] = docVec[5], docVec[6], docVec[7], docVec[8], docVec[9]
		v[90], v[91], v[92] = docVec[10], docVec[11], docVec[12]
		v[93], v[94], v[95], v[96], v[97], v[98] = bt[0], bt[3], bt[4], bt[5], bt[6], bt[7]
		bodyVecs[i] = v
	}

	// 富提取模式下构建严格对齐的 32 槽 root 容器特征向量。
	if preserveRich {
		for _, z := range stats {
			p := z.Node
			if !isRootCandidateTag(p.Tag) {
				continue
			}
			a := p.Attrs
			sig := a["class"] + " " + a["id"] + " " + a["data-testid"]
			parentCls := ""
			var parentStat *RootStat
			if p.Parent != nil {
				parentCls = p.Parent.Attrs["class"]
				if p.Parent.NodeID >= 0 && p.Parent.NodeID < len(byNode) {
					parentStat = byNode[p.Parent.NodeID]
				}
			}
			sz := summary(z)
			rp := repeats(parentStat)
			_, hasHidden := a["hidden"]
			parentWords := 0
			parentCount := -1
			if parentStat != nil {
				parentWords = parentStat.Words
				parentCount = parentStat.Count
			}
			firstKey := ""
			if z.First >= 0 && z.First < n {
				r := []rune(blocks[z.First].Text)
				if len(r) > 48 {
					r = r[:48]
				}
				firstKey = Key(string(r))
			}
			z.X = []float64{
				sz[0], sz[1], sz[2], sz[3], sz[4], sz[5], sz[6], // 0..6
				rp[0], rp[2], // 7..8
				b2f(hasHidden),                                                  // 9
				b2f(matchRootContent(asciiLower(sig))),                          // 10
				b2f(matchRootPost(asciiLower(sig))),                             // 11
				b2f(matchRootPrimary(asciiLower(sig + " " + parentCls))),        // 12
				b2f(p.Context.InArticle),                                        // 13
				b2f(h1 != nil && p.NodeID < h1.NodeID && p.Stop >= h1.NodeID),   // 14
				ratio(z.Words, parentWords),                                     // 15
				ratio(z.Count, n),                                               // 16
				ratio(z.Words, total),                                           // 17
				float64(proseBef[z.First]),                                      // 18
				float64(proseAft[n-1-z.Last]),                                   // 19
				b2f(headingKey != "" && strings.Contains(headingKey, firstKey)), // 20
				b2f(parentCount == z.Count),                                     // 21
				docVec[0], docVec[2], docVec[3], docVec[4],                      // 22..25
				docVec[5], docVec[6], docVec[8], docVec[9], // 26..29
				docVec[10], docVec[12], // 30..31
			}
		}
	}

	titles, dates := extractTitleAndDateCandidates(m, root, blocks, datelines, pageURL)
	authors := extractAuthorCandidates(m, root, blocks)

	return &Document{
		Root:      root,
		Meta:      m,
		Blocks:    blocks,
		Doc:       docVec,
		Body:      bodyVecs,
		Title:     titles,
		Author:    authors,
		Date:      dates,
		Stats:     stats,
		ByNode:    byNode,
		Paths:     paths,
		n:         n,
		total:     total,
		totalFree: totalFree,
		headingK:  headingKey,
		proseBef:  proseBef,
		proseAft:  proseAft,
		h1:        h1,
	}
}

func extractTitleAndDateCandidates(m *meta.Metadata, root *dom.Node, blocks []dom.Block, datelines []dom.Dateline, pageURL string) ([]Candidate, []Candidate) {
	addr := firstNonEmpty(m.CanonicalURL, m.OGURL, pageURL)
	path := strings.SplitN(strings.SplitN(addr, "?", 2)[0], "#", 2)[0]
	path = protoHostRe.ReplaceAllString(path, "")
	if dec, err := neturl.PathUnescape(path); err == nil {
		path = dec
	}
	slug := make(map[string]bool)
	for _, tok := range strings.Split(Key(path), " ") {
		if tok != "" {
			slug[tok] = true
		}
	}
	h1 := root.Find("h1", nil)
	heading := ""
	h1ID := 0
	if h1 != nil {
		heading = Key(h1.ReadableText(false))
		h1ID = h1.NodeID
	}

	tMap := make(map[string]*Candidate)
	var tOrder []string
	dMap := make(map[string]*Candidate)
	var dOrder []string
	moMap := make(map[string]*Candidate)
	var moOrder []string

	addTo := func(mp map[string]*Candidate, ord *[]string, val string, col int, n *dom.Node, raw string) {
		v := cleanText(val)
		if v == "" || len([]rune(v)) > 500 {
			return
		}
		k := Key(v)
		if k == "" {
			return
		}
		c, ok := mp[k]
		if !ok {
			if raw == "" {
				raw = v
			}
			c = &Candidate{Value: v, Raw: raw}
			mp[k] = c
			*ord = append(*ord, k)
		}
		c.Bits[col] = 1
		c.Hits++
		if n != nil && c.Node == nil {
			c.Node = n
		}
	}

	dateCache := make(map[string]*meta.DateMention)
	addDate := func(raw string, col int, n *dom.Node, linked bool) {
		if raw == "" || col == 2 || col == 3 {
			return
		}
		if n != nil && (n.Context.InCode || slices.ContainsFunc(n.Ancestors(), func(a *dom.Node) bool { return a.Tag == "blockquote" })) {
			return
		}
		dm, cached := dateCache[raw]
		if !cached {
			dm = meta.ParseDateString(raw, true)
			dateCache[raw] = dm
		}
		if dm == nil {
			return
		}
		if dm.FormatKind == "month_year" {
			if linked || (n != nil && (n.Tag == "a" || n.Context.InNav || n.Context.InFooter)) {
				return
			}
			addTo(moMap, &moOrder, dm.ISO, col, n, dm.RawMatch)
		} else {
			addTo(dMap, &dOrder, dm.ISO, col, n, dm.RawMatch)
		}
	}

	addTo(tMap, &tOrder, m.OGTitle, 0, nil, "")
	addTo(tMap, &tOrder, m.PageTitleStripped, 1, nil, "")
	addTo(tMap, &tOrder, m.PageTitle, 2, nil, "")
	addTo(tMap, &tOrder, m.TwitterTitle, 3, nil, "")
	if m.PageTitle != "" {
		if parts := titleSplitRe.Split(m.PageTitle, -1); len(parts) > 1 {
			addTo(tMap, &tOrder, parts[0], 8, nil, "")
			addTo(tMap, &tOrder, parts[len(parts)-1], 9, nil, "")
		}
	}
	for _, x := range m.JSONLDArticles {
		addTo(tMap, &tOrder, x.Headline, 4, nil, "")
		addTo(tMap, &tOrder, x.Name, 5, nil, "")
		addDate(x.DatePublished, 0, nil, false)
		addDate(x.DateCreated, 1, nil, false)
		addDate(x.DateModified, 2, nil, false)
	}
	for _, x := range m.MetaDates {
		col := 4
		if x.IsModifiedOnly {
			col = 3
		}
		addDate(x.RawValue, col, nil, false)
	}
	pathDate := pathDateRe.FindStringSubmatch(path)
	if pathDate != nil {
		addDate(pathDate[1]+"-"+pathDate[2]+"-"+pathDate[3], 9, nil, false)
	}
	for _, n := range root.Order {
		at := n.Attrs
		if at["itemprop"] == "datePublished" || at["itemprop"] == "dateCreated" ||
			(n.Tag == "meta" && matchMetaDateName(at["name"])) {
			addDate(firstNonEmpty(at["content"], at["datetime"], n.ReadableText(false)), 10, n, false)
		}
		if at["itemprop"] == "headline" {
			addTo(tMap, &tOrder, firstNonEmpty(at["content"], n.ReadableText(false)), 10, n, "")
		}
		if n.Tag == "h3" {
			addTo(tMap, &tOrder, n.ReadableText(false), 11, n, "")
		}
		if n.Tag == "time" || at["datetime"] != "" {
			addDate(firstNonEmpty(at["datetime"], n.ReadableText(false)), 5, n, false)
		}
		if n.Tag == "h1" {
			addTo(tMap, &tOrder, n.ReadableText(false), 6, n, "")
		} else if n.Tag == "h2" {
			addTo(tMap, &tOrder, n.ReadableText(false), 7, n, "")
		}
	}
	for i := range blocks {
		b := &blocks[i]
		if idx := strings.IndexByte(b.Text, '\n'); idx > 0 && idx < 180 && meta.IsMonthYear(b.Text[:idx]) {
			addDate(b.Text[:idx], 8, b.Element, false)
		}
		if len([]rune(b.Text)) > 180 {
			continue
		}
		if matchDateBlockHint(b.Text) {
			col := 8
			if b.Context.HasExtraction("publish") {
				col = 6
			} else if b.Context.HasExtraction("time") {
				col = 7
			}
			addDate(b.Text, col, b.Element, b.LinkWordCount > 0)
		}
	}
	for _, dl := range datelines {
		addDate(dl.Text, 8, dl.Element, false)
	}

	lastID := 1
	if len(blocks) > 0 && blocks[len(blocks)-1].Element.NodeID > 0 {
		lastID = blocks[len(blocks)-1].Element.NodeID
	}
	brand := Key(m.OGSiteName)
	pageKey := Key(m.PageTitle)
	social := Key(m.OGTitle)

	pack := func(mp map[string]*Candidate, ord []string, isDate bool) []Candidate {
		out := make([]Candidate, 0, len(ord))
		for i, k := range ord {
			v := mp[k]
			n := v.Node
			s := v.Value
			terms := strings.Split(k, " ")
			wordsInPath := 0
			for _, tok := range terms {
				if slug[tok] {
					wordsInPath++
				}
			}
			levels := 0
			for _, bit := range v.Bits {
				levels += bit
			}
			var nodeTag, itemprop string
			nodeRatio, nodeDist, nodeHidden, nodeChrome := -1.0, -1.0, 0.0, 0.0
			inArt, inHead, inMain, inFoot, inComment := 0.0, 0.0, 0.0, 0.0, 0.0
			if n != nil {
				nodeTag = n.Tag
				itemprop = n.Attrs["itemprop"]
				nodeRatio = ratio(n.NodeID, lastID)
				nodeDist = float64(absInt(n.NodeID - h1ID))
				nodeHidden = b2f(n.Context.IsHidden)
				nodeChrome = float64(len(n.Context.ChromeClassFlags))
				inArt = b2f(n.Context.InArticle)
				inHead = b2f(n.Context.InHeader)
				inMain = b2f(n.Context.InMain)
				inFoot = b2f(n.Context.InFooter)
				inComment = b2f(n.Context.HasChrome("comment"))
			}

			x := make([]float64, 0, 48)
			for _, bit := range v.Bits {
				x = append(x, float64(bit))
			}
			x = append(x,
				float64(v.Hits),
				float64(levels),
				float64(i),
				float64(len(ord)),
				float64(utf8.RuneCountInString(s)),
				float64(len(strings.Split(s, " "))),
				b2f(hasDigit(s)),
				b2f(matchAuthorPunct(s)),
				b2f(startsWithUpper(s)),
				b2f(authorTwoCapsRe.MatchString(s)),
				b2f(k == brand),
				b2f(k == pageKey),
				b2f(strings.Contains(pageKey, k)),
				b2f(k == social),
				b2f(isDigitsOnly(s)),
				b2f(nodeTag == "a"),
				b2f(n != nil),
				nodeRatio,
				nodeDist,
				nodeHidden,
				nodeChrome,
				b2f(k == heading),
				float64(wordsInPath)/float64(len(terms)),
				float64(wordsInPath),
				b2f(brand != "" && strings.Contains(k, brand)),
				inArt, inHead, inMain, inFoot, inComment,
				b2f(v.Bits[5] == 1 && nodeTag == "time"),
				b2f(itemprop == "datePublished"),
				b2f(itemprop == "headline"),
				b2f(isDate && pathDate != nil && v.Bits[9] == 1),
				b2f(k != "" && strings.Contains(social, k)),
				float64(len(terms))/float64(max(1, utf8.RuneCountInString(pageKey))),
			)
			v.X = x
			out = append(out, *v)
		}
		return out
	}

	titles := pack(tMap, tOrder, false)
	var dates []Candidate
	if len(dOrder) > 0 {
		dates = pack(dMap, dOrder, true)
	} else {
		dates = pack(moMap, moOrder, true)
	}
	return titles, dates
}
