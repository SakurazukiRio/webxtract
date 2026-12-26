package features

import (
	"math"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/SakurazukiRio/webxtract/packages/go-webxtract/internal/dom"
	"github.com/SakurazukiRio/webxtract/packages/go-webxtract/internal/meta"
)

var (
	authorSplitRe    = regexp.MustCompile(`(?i)\s+(?:and|&)\s+|\s*[,;|·•]\s*`)
	authorCueRe      = regexp.MustCompile(`(?i)\b(?:(?:written|posted|published|created|edited|contributed)\s+by|author(?:s)?|by)\s*:?\s+`)
	authorPrefixRe   = regexp.MustCompile(`(?i)^(?:(?:written|posted|created|published|contributed)\s+by|authors?|by)\b\s*[:\-]?\s*`)
	authorAndEdgeRe  = regexp.MustCompile(`(?i)^(?:and |& )`)
	authorOnAtRe     = regexp.MustCompile(`(?i)\s+(?:on|at)\s+(?:\d|[A-Z][a-z]+\s+\d).*$`)
	authorTrimEdgeRe = regexp.MustCompile(`^[\s:·\[\(]+|[\s\]\)]+$`)
	authorProfileRe  = regexp.MustCompile(`(?i)/(?:authors?|people|contributors?|profile|writers?|users?)/|/@[^/]+`)
	authorCalendarRe = regexp.MustCompile(`(?i)\b(?:19|20)\d{2}\b|\b(?:jan|feb|mar|apr|may|jun|jul|aug|sep|oct|nov|dec)[a-z]*\.?\s+\d`)
	authorMetaKeyRe  = regexp.MustCompile(`(?i)(?:^|\s|:)author(?:\s|$)|^creator\b`)
	authorSocialRe   = regexp.MustCompile(`(?i)^(?:fediverse:creator|twitter:site|byl|byline|dc\.creator\.name)$`)
	authorRelMeRe    = regexp.MustCompile(`(?i)\bme\b`)
	authorAvatarRe   = regexp.MustCompile(`(?i)avatar|author|profile`)
	authorAvatarPref = regexp.MustCompile(`(?i)^(?:avatar|photo|portrait)(?: of| for)?\s+`)
	authorTitleByRe  = regexp.MustCompile(`(?i)^(?:posts|articles|more)\s+by\s`)
	authorTitleStrip = regexp.MustCompile(`(?i)^.*?\bby\s+`)
	authorByEndRe    = regexp.MustCompile(`(?i)\bby\s*$`)
	authorSepEndRe   = regexp.MustCompile(`[|•·:—–-]\s*$`)
	authorURLRe      = regexp.MustCompile(`(?i)^(?:https?:|/)`)
	authorCopyRe     = regexp.MustCompile(`(?i)(?:©|copyright)\s*(?:\(c\)\s*)?(?:\d{4}(?:\s*[-–]\s*\d{2,4})?\s*)?([\p{L}][\p{L}\p{M}'’ -]{1,70}?)(?:[.,|•]|\s+all rights|$)`)
	authorTeamRe     = regexp.MustCompile(`(?i)\b(?:team|staff|editorial|editors?|news|blog|support)\b`)
	authorAfterYear  = regexp.MustCompile(`(?:\d{4}\s*[-–—·|,]?\s*)([^\d]+)$`)
	authorHasLetter  = regexp.MustCompile(`\p{L}`)
	authorNameOnlyRe = regexp.MustCompile(`^[\p{L}\p{M} .’'-]+$`)
	authorFullOnlyRe = regexp.MustCompile(`^[\p{L}\p{M}\s.'’-]+$`)
	authorPunctRe    = regexp.MustCompile(`[|@/:]`)
	authorEndPunctRe = regexp.MustCompile(`[.!?]$`)
	authorTwoCapsRe  = regexp.MustCompile(`^\p{Lu}[\p{L}’'-]+ \p{Lu}`)
)

type authorAcc struct {
	value      string
	bits       [23]int
	hits       int
	visible    int
	clean      int
	credit     int
	first      int
	near       int
	time       int
	prior      int
	comment    int
	by         int
	link       int
	linkedName int
	sig        int
}

// extractAuthorCandidates 对齐 research/v10/author.js（70 维作者特征向量，未重编号）。
func extractAuthorCandidates(m *meta.Metadata, root *dom.Node, blocks []dom.Block) []Candidate {
	headingID := 0
	if h1 := root.Find("h1", nil); h1 != nil {
		headingID = h1.NodeID
	}
	leadID := 0
	for i := range blocks {
		b := &blocks[i]
		if b.Tag == "p" && b.WordCount > 12 && !b.Context.IsHidden && !b.Context.InNav {
			leadID = b.Element.NodeID
			break
		}
	}
	endID := 1
	if len(blocks) > 0 && blocks[len(blocks)-1].Element.NodeID > 0 {
		endID = blocks[len(blocks)-1].Element.NodeID
	}
	timeNodes := root.FindAll("time", nil)
	dates := make([]int, 0, min(12, len(timeNodes)))
	for i := 0; i < len(timeNodes) && i < 12; i++ {
		dates = append(dates, timeNodes[i].NodeID)
	}

	people := make(map[string]*authorAcc)
	var order []string

	const inf = math.MaxInt32
	add := func(s string, source int, n *dom.Node) {
		if s == "" || len([]rune(s)) > 400 || matchAuthorURL(s) {
			return
		}
		var ctx *dom.NodeContext
		if n != nil {
			ctx = n.Context
		}
		raw := authorPrefixRe.ReplaceAllString(strings.TrimSpace(s), "")
		for _, part := range authorSplitRe.Split(raw, -1) {
			v := authorAndEdgeRe.ReplaceAllString(part, "")
			v = authorOnAtRe.ReplaceAllString(v, "")
			v = authorTrimEdgeRe.ReplaceAllString(v, "")
			v = cleanText(v)
			if v == "" || len([]rune(v)) > 110 || !hasAnyLetter(v) {
				continue
			}
			k := Key(v)
			z, ok := people[k]
			if !ok {
				z = &authorAcc{value: v, first: inf, near: inf, time: inf}
				people[k] = z
				order = append(order, k)
			}
			z.bits[source] = 1
			z.hits++
			if n == nil {
				continue
			}
			id := n.NodeID
			if id < z.first {
				z.first = id
			}
			if headingID > 0 {
				if d := absInt(id - headingID); d < z.near {
					z.near = d
				}
			}
			if leadID > 0 && id < leadID {
				z.prior++
			}
			for _, td := range dates {
				if d := absInt(id - td); d < z.time {
					z.time = d
				}
			}
			if ctx != nil {
				if !ctx.IsHidden {
					z.visible++
				}
				if len(ctx.ChromeClassFlags) == 0 && !ctx.InNav && !ctx.InFooter {
					z.clean++
				}
				if ctx.HasChrome("comment") {
					z.comment++
				}
				if ctx.HasExtraction("byline") || ctx.HasExtraction("author") {
					z.credit++
				}
			}
			if n.Tag == "a" {
				z.link++
			}
			prevBy := false
			if n.Parent != nil {
				for idx, ch := range n.Parent.Children {
					if ch.Node == n && idx > 0 && n.Parent.Children[idx-1].Node == nil {
						if authorByEndRe.MatchString(n.Parent.Children[idx-1].Text) {
							prevBy = true
						}
						break
					}
				}
			}
			if authorCueRe.MatchString(s) || prevBy {
				z.by++
			}
			if matchAuthorProfileHref(n.Attrs["href"]) {
				z.linkedName++
			}
			if n.Attrs["rel"] == "author" || n.Attrs["itemprop"] == "author" {
				z.sig++
			}
		}
	}

	for _, r := range m.JSONLDArticles {
		for _, v := range r.Authors {
			src := 2
			if v.EntityType == "Person" {
				src = 0
			} else if v.EntityType == "Organization" {
				src = 1
			}
			add(v.Name, src, nil)
		}
	}
	for _, a := range m.MetaAuthors {
		if !a.IsURL {
			add(a.Value, 3, nil)
		}
	}
	if m.OGSiteName != "" {
		add(m.OGSiteName, 18, nil)
	}
	for _, n := range root.Order {
		a := n.Attrs
		if n.Tag == "meta" {
			mk := firstNonEmpty(a["itemprop"], a["property"], a["name"])
			if matchAuthorMetaKey(mk) {
				add(a["content"], 9, nil)
			}
			np := firstNonEmpty(a["name"], a["property"])
			if matchAuthorSocialKey(np) {
				add(a["content"], 20, nil)
			}
			if a["name"] == "twitter:creator" {
				add(a["content"], 10, nil)
			}
		}
		if n.Tag == "a" {
			if strings.HasPrefix(strings.ToLower(a["href"]), "mailto:") {
				add(n.ReadableText(false), 19, n)
			}
			if (a["href"] == "/" || a["href"] == "./") && n.Context.InHeader {
				add(n.ReadableText(false), 21, n)
			}
			if matchAuthorRelMe(a["rel"]) {
				add(n.ReadableText(false), 14, n)
			}
			if matchAuthorProfileHref(a["href"]) {
				add(n.ReadableText(false), 5, n)
			}
			if authorTitleByRe.MatchString(a["title"]) {
				add(authorTitleStrip.ReplaceAllString(a["title"], ""), 11, n)
			}
		}
		if a["itemprop"] == "name" && slices.ContainsFunc(n.Ancestors(), func(q *dom.Node) bool {
			return q.Attrs["itemprop"] == "author" || q.Attrs["itemprop"] == "creator"
		}) {
			add(firstNonEmpty(a["content"], n.ReadableText(false)), 15, n)
		}
		if n.Tag == "img" && a["alt"] != "" && matchAuthorAvatarHint(firstNonEmpty(a["class"], a["src"])) {
			add(authorAvatarPref.ReplaceAllString(a["alt"], ""), 16, n)
		}
		if a["rel"] == "author" || a["itemprop"] == "author" {
			add(firstNonEmpty(a["content"], n.ReadableText(false)), 4, n)
		}
		switch n.Tag {
		case "a", "span", "b", "strong", "small", "address", "em", "i":
			if n.Context.HasExtraction("author") || n.Context.HasExtraction("byline") {
				add(n.ReadableText(false), 6, n)
			}
		}
	}
	for i := range blocks {
		b := &blocks[i]
		if len([]rune(b.Text)) > 220 {
			continue
		}
		s, n, ctx := b.Text, b.Element, b.Context
		hasAuth := ctx.HasExtraction("author") || ctx.HasExtraction("byline")
		if hasAuth {
			add(s, 7, n)
		}
		if cm := authorCopyRe.FindStringSubmatch(s); cm != nil {
			add(cm[1], 22, n)
		}
		var mLoc []int
		if loc := authorCueRe.FindStringIndex(s); loc != nil {
			if loc[0] == 0 || hasAuth || authorCalendarRe.MatchString(s) || authorSepEndRe.MatchString(s[:loc[0]]) {
				mLoc = loc
			}
		}
		if mLoc != nil {
			add(s[mLoc[1]:], 8, n)
		}
		if b.WordCount <= 5 && b.WordCount > 1 && authorNameOnlyRe.MatchString(s) {
			add(s, 12, n)
		}
		if mLoc != nil || hasAuth || authorCalendarRe.MatchString(s) {
			for _, ch := range n.Children {
				if ch.Node == nil && strings.TrimSpace(ch.Text) != "" && strings.TrimSpace(ch.Text) != s {
					add(ch.Text, 17, n)
				}
			}
		}
		if (mLoc != nil || hasAuth) && authorCalendarRe.MatchString(s) {
			if dm := authorAfterYear.FindStringSubmatch(s); dm != nil {
				add(dm[1], 13, n)
			}
		}
	}

	all := make([]*authorAcc, 0, len(order))
	maxHits := 1
	maxLevels := 0
	closest := inf
	earliest := -1
	var c0, c3, c5, c6, c8, named int
	levels := make([]int, len(order))
	leads := make([]int, len(order))

	for i, k := range order {
		z := people[k]
		all = append(all, z)
		if z.hits > maxHits {
			maxHits = z.hits
		}
		lvl := 0
		for _, bit := range z.bits {
			lvl += bit
		}
		levels[i] = lvl
		if lvl > maxLevels {
			maxLevels = lvl
		}
		lead := min(z.near, z.time)
		leads[i] = lead
		if lead < closest {
			closest = lead
		}
		if earliest == -1 && (z.credit > 0 || z.by > 0 || z.sig > 0 || z.linkedName > 0) {
			earliest = i
		}
		c0 += z.bits[0]
		c3 += z.bits[3]
		c5 += z.bits[5]
		c6 += z.bits[6]
		c8 += z.bits[8]
		if z.bits[0]+z.bits[1]+z.bits[2]+z.bits[3]+z.bits[4] > 0 {
			named++
		}
	}

	brand := Key(m.OGSiteName)
	title := Key(m.PageTitle)
	dist := func(v int) float64 {
		if v == inf {
			return -1
		}
		return float64(v)
	}

	out := make([]Candidate, 0, len(all))
	for i, z := range all {
		s := z.value
		k := Key(s)
		x := make([]float64, 0, 70)
		for _, bit := range z.bits {
			x = append(x, float64(bit))
		}
		x = append(x,
			b2f(leads[i] == closest),
			b2f(i == earliest),
			float64(c0), float64(c3), float64(c5), float64(c6), float64(c8),
			float64(z.hits),
			float64(levels[i]),
			float64(i),
			float64(len(all)),
			float64(utf8.RuneCountInString(s)),
			float64(len(strings.Split(s, " "))),
			b2f(hasDigit(s)),
			b2f(matchAuthorPunct(s)),
			b2f(startsWithUpper(s)),
			b2f(authorTwoCapsRe.MatchString(s)),
			b2f(authorCalendarRe.MatchString(s)),
			b2f(k == brand),
			b2f(strings.Contains(title, k)),
			float64(z.hits)/float64(maxHits),
			float64(levels[i]-maxLevels),
			float64(named),
			b2f(brand != "" && strings.Contains(brand, k)),
			b2f(brand != "" && strings.Contains(k, brand)),
			b2f(strings.HasPrefix(s, "@")),
			b2f(z.bits[18] == 1 && z.visible > 0),
			float64(z.visible),
			float64(z.clean),
			float64(z.credit),
			float64(z.comment),
			float64(z.by),
			float64(z.prior),
			float64(z.link),
			float64(z.linkedName),
			float64(z.sig),
			dist(z.near),
			dist(z.time),
			dist(z.first),
			dist(z.first)/float64(endID),
			float64(z.clean)/float64(z.hits),
			float64(z.comment)/float64(z.hits),
			b2f(leadID > 0),
			b2f(headingID > 0),
			b2f(authorTeamRe.MatchString(s)),
			b2f(matchAuthorEndPunct(s)),
			b2f(authorFullOnlyRe.MatchString(s)),
		)
		out = append(out, Candidate{Value: s, Raw: s, X: x})
	}
	return out
}

func startsWithUpper(s string) bool {
	if s == "" {
		return false
	}
	r, _ := utf8.DecodeRuneInString(s)
	return unicode.IsUpper(r)
}

func hasAnyLetter(s string) bool {
	for _, r := range s {
		if unicode.IsLetter(r) {
			return true
		}
	}
	return false
}

func hasDigit(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= '0' && s[i] <= '9' {
			return true
		}
	}
	return false
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
