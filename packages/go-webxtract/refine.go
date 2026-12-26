package webxtract

import (
	"encoding/json"
	neturl "net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/SakurazukiRio/webxtract/packages/go-webxtract/internal/dom"
	"github.com/SakurazukiRio/webxtract/packages/go-webxtract/internal/features"
	"github.com/SakurazukiRio/webxtract/packages/go-webxtract/internal/meta"
	"github.com/SakurazukiRio/webxtract/packages/go-webxtract/internal/render"
)

type scoredAuthor struct {
	value string
	prob  float64
}

var (
	noiseAuthorRe       = regexp.MustCompile(`(?i)^#\w+\.\w+|^(published|updated)\s+\w+\s+\d`)
	byColonRe           = regexp.MustCompile(`(?i)\bby:?\s`)
	authorChromeAncRe   = regexp.MustCompile(`(?i)(?:^|[\s_-])(?:footer|reply|comments?)(?:[\s_-]|$)`)
	metaAuthorKeyRe     = regexp.MustCompile(`(?i)^(?:(?:og:)?article:)?author$`)
	metaAuthorURLRe     = regexp.MustCompile(`(?i)^(?:by )?([\p{L} .’'-]+?)\s+[-|]\s+https?://`)
	byTwoCapsRe         = regexp.MustCompile(`^[Bb]y [\p{Lu}][\p{L}’'.-]+ [\p{Lu}][\p{L}’'.-]+$`)
	titleBadRe          = regexp.MustCompile(`(?i)^(?:home|untitled|index)\b|https?:|[{}]|^\S+-\S+ \S+-\S+$`)
	titlePipeRe         = regexp.MustCompile(`^(.+?)\s+\|\s+([^|]+)$`)
	titleUpdatedYrRe    = regexp.MustCompile(`(?i)^(?:updated|revised)\s+\d{4}$`)
	titleDashRe         = regexp.MustCompile(`\s[-|]\s`)
	titleSepRe          = regexp.MustCompile(`\s[-·–—]\s|: `)
	coauthorEntryRe     = regexp.MustCompile(`^\p{Lu}[\p{L}’'.-]+(?: \p{Lu}[\p{L}’'.-]+){1,3}, \p{Lu}`)
	asideMetaClsRe      = regexp.MustCompile(`(?i)(?:meta|byline|date)`)
	platformClassRe     = regexp.MustCompile(`\b(?:fatitem|detailed-status|hP|timeline-comment-group|js-comment-body|gD|hnname|link)\b`)
	feedCommentBodyRe   = regexp.MustCompile(`\bfeedCommentBody-`)
	chatgptURLRe        = regexp.MustCompile(`(?i)^https?://(?:www\.)?chatgpt\.com/`)
	xURLStatusRe        = regexp.MustCompile(`(?i)^https?://(?:www\.)?(?:x|twitter)\.com/(\w+)/(?:status|article)/\d+`)
	ghIssuePRRe         = regexp.MustCompile(` · (?:Issue|Pull Request) #\d+`)
	ghRepoURLRe         = regexp.MustCompile(`^https://github\.com/([\w.-]+/[\w.-]+)/(?:pull|issues)/`)
	ghSuffixRe          = regexp.MustCompile(`( · Issue #\d+) · [\w.-]+/[\w.-]+$`)
	handleParenEndRe    = regexp.MustCompile(`\(@[\w.-]+\)$`)
	handleParenTrimRe   = regexp.MustCompile(`\s*\(@[\w.-]+\)$`)
	xSiteRe             = regexp.MustCompile(`^X (?:\(|$)`)
	jsonLDArticleTypeRe = regexp.MustCompile(`Article|Posting`)
)

// metaOverrides 承载平台/结构化元数据校准后需覆盖 renderDocument 默认值的字段。
type metaOverrides struct {
	hasSite      bool
	site         string
	hasAuthor    bool
	author       string
	hasPublished bool
	published    string
}

// refineMetadata 对齐 dist/index.js 的 mn()（research/v10/metadata.js refineMetadata）与 Ml() 平台规则，
// 完成作者归属校准、标题回退修正、aside 时间修正以及 X/GitHub/Reddit/HN/Gmail/Mastodon/Steam/ChatGPT 元数据补全。
func refineMetadata(doc *features.Document, res *Result, names []scoredAuthor, pageURL string) metaOverrides {
	root := doc.Root
	m := doc.Meta
	pageTitle := m.PageTitle
	ogTitle := m.OGTitle

	var articleSchema map[string]any
	for _, entry := range m.SchemaOrgData {
		obj, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		if t, ok := obj["@type"].(string); ok && jsonLDArticleTypeRe.MatchString(t) {
			articleSchema = obj
			break
		}
	}

	metaTags := root.FindAll("meta", nil)
	explicit := make(map[string]bool)
	firstExplicit := ""
	for _, mt := range metaTags {
		key := mt.Attrs["name"]
		if key == "" {
			key = mt.Attrs["property"]
		}
		if metaAuthorKeyRe.MatchString(key) {
			val := render.NormWS(mt.Attrs["content"])
			if val != "" {
				explicit[val] = true
				if firstExplicit == "" {
					firstExplicit = val
				}
			}
		}
	}

	var jsonLDAuthorName string
	var jsonLDAuthorType string
	if articleSchema != nil {
		if auth, ok := articleSchema["author"].(map[string]any); ok {
			if nm, ok := auth["name"].(string); ok {
				jsonLDAuthorName = nm
			}
			if tp, ok := auth["@type"].(string); ok {
				jsonLDAuthorType = tp
			}
		}
	}

	h1s := root.FindAll("h1", nil)
	headings := make(map[string]bool, len(h1s))
	for _, h := range h1s {
		headings[render.NormWS(h.ReadableText(false))] = true
	}

	curTitle := ""
	if res.Title != nil {
		curTitle = *res.Title
	}
	articles := root.FindAll("article", nil)
	var singleArt *dom.Node
	if len(articles) == 1 {
		singleArt = articles[0]
	}

	var keep []scoredAuthor
	for _, n := range names {
		v, p := n.value, n.prob
		if p < 0.5 || noiseAuthorRe.MatchString(v) {
			continue
		}
		if explicit[v] || (jsonLDAuthorName != "" && v == jsonLDAuthorName) || p >= 0.95 {
			keep = append(keep, n)
			continue
		}
		hasInlineBy := false
		for i := range doc.Blocks {
			b := &doc.Blocks[i]
			if len([]rune(b.Text)) < 140 && byColonRe.MatchString(b.Text) && strings.Contains(b.Text, v) {
				hasInlineBy = true
				break
			}
		}
		if hasInlineBy {
			keep = append(keep, n)
			continue
		}

		var matching []*dom.Node
		for i := range doc.Blocks {
			b := &doc.Blocks[i]
			if b.Text == v || strings.HasPrefix(b.Text, v+" ") {
				matching = append(matching, b.Element)
			}
		}
		if len(matching) > 0 {
			allChrome := true
			for _, el := range matching {
				inBad := false
				for _, anc := range append([]*dom.Node{el}, el.Ancestors()...) {
					if anc.Tag == "footer" || authorChromeAncRe.MatchString(anc.Attrs["class"]+" "+anc.Attrs["id"]) {
						inBad = true
						break
					}
				}
				if !inBad {
					allChrome = false
					break
				}
			}
			if allChrome {
				continue
			}
		} else {
			inBio := false
			for i := range doc.Blocks {
				b := &doc.Blocks[i]
				if strings.HasSuffix(b.Text, " "+v) {
					for _, anc := range b.Element.Ancestors() {
						if strings.Contains(anc.Attrs["class"], "author-bio") {
							inBio = true
							break
						}
					}
					if inBio {
						break
					}
				}
			}
			if inBio {
				continue
			}
		}
		if headings[v] || v == curTitle || v == pageTitle || v == m.OGSiteName || v == ogTitle {
			continue
		}
		keep = append(keep, n)
	}

	var inferred string
	if jsonLDAuthorName != "" && jsonLDAuthorType == "Person" && len(keep) == 1 &&
		strings.HasSuffix(jsonLDAuthorName, " "+keep[0].value) {
		inferred = jsonLDAuthorName
	}
	if len(keep) == 0 {
		if firstExplicit != "" {
			if mm := metaAuthorURLRe.FindStringSubmatch(firstExplicit); mm != nil {
				inferred = mm[1]
			}
		}
		limit := min(12, len(doc.Blocks))
		for i := 0; i < limit; i++ {
			if byTwoCapsRe.MatchString(doc.Blocks[i].Text) {
				inferred = strings.TrimPrefix(strings.TrimPrefix(doc.Blocks[i].Text, "By "), "by ")
				break
			}
		}
		if inferred == "" && res.PublishedAtRaw != nil && *res.PublishedAtRaw != "" {
			pubRaw := *res.PublishedAtRaw
			for _, img := range root.FindAll("img", nil) {
				if img.Parent == nil || img.Parent.Tag != "a" || img.Parent.Parent == nil {
					continue
				}
				alt := img.Attrs["alt"]
				if alt == "" || render.NormWS(img.Parent.ReadableText(false)) != alt {
					continue
				}
				w, _ := strconv.Atoi(img.Attrs["width"])
				if w > 64 {
					continue
				}
				gpText := render.NormWS(img.Parent.Parent.ReadableText(false))
				if len([]rune(gpText)) < 120 && strings.Contains(gpText, pubRaw) {
					inferred = alt
					break
				}
			}
		}
	}

	// 标题回退规则
	if pageTitle != "" && pageTitle != curTitle && ogTitle == "" && articleSchema == nil && m.OGSiteName == "" &&
		len([]rune(pageTitle)) <= 160 && strings.ContainsAny(pageTitle, " \t\n") && !titleBadRe.MatchString(pageTitle) {
		if pm := titlePipeRe.FindStringSubmatch(pageTitle); pm != nil {
			if titleUpdatedYrRe.MatchString(pm[2]) {
				curTitle = pageTitle
			} else if titleDashRe.MatchString(pm[1]) && (strings.Contains(pm[1], curTitle) || strings.Contains(pm[1], "|")) {
				curTitle = pm[1]
			}
		} else {
			longColon := strings.Contains(curTitle, ": ") && len([]rune(pageTitle)) < len([]rune(curTitle)) && res.TitleConfidence > 0.9
			cond1 := !titleSepRe.MatchString(pageTitle) && !longColon &&
				(!headings[curTitle] || res.PublishedAt == nil || strings.HasPrefix(pageTitle, curTitle+",") || res.TitleConfidence < 0.5)
			cond2 := res.TitleConfidence < 0.5 && curTitle != "" && (len(articles) > 1 ||
				(strings.HasPrefix(pageTitle, curTitle+" - ") && !slices.ContainsFunc(h1s, func(l *dom.Node) bool {
					return strings.EqualFold(render.NormWS(l.ReadableText(false)), curTitle)
				})))
			if cond1 || cond2 {
				curTitle = pageTitle
			}
		}
	}
	if ogTitle != "" && ((strings.HasSuffix(pageTitle, ": "+ogTitle) && curTitle == pageTitle) ||
		(pageTitle == ogTitle && strings.HasPrefix(curTitle, ogTitle+": "))) {
		curTitle = ogTitle
	}

	var overrides metaOverrides
	var authorList []string
	if len(keep) == 0 && inferred == "" && res.PublishedAtRaw != nil && len(h1s) == 1 {
		e := h1s[0]
		if e.Parent != nil {
			var sibs []*dom.Node
			for _, ch := range e.Parent.Children {
				if ch.Node != nil {
					sibs = append(sibs, ch.Node)
				}
			}
			if idx := slices.Index(sibs, e); idx >= 0 && idx+1 < len(sibs) {
				k := sibs[idx+1]
				if k.Tag == "div" && len(k.Children) < 8 {
					var elems []*dom.Node
					for _, ch := range k.Children {
						if ch.Node != nil {
							elems = append(elems, ch.Node)
						}
					}
					if len(elems) == 2 && elems[0].Tag == "p" && elems[1].Tag == "p" &&
						render.NormWS(elems[0].ReadableText(false)) == *res.PublishedAtRaw {
						y := render.NormWS(elems[1].ReadableText(false))
						parts := strings.Split(y, ", and ")
						if len([]rune(y)) < 200 && len(parts) >= 2 {
							allOK := true
							for _, part := range parts {
								if !coauthorEntryRe.MatchString(part) {
									allOK = false
									break
								}
							}
							if allOK {
								overrides.hasAuthor = true
								overrides.author = y
								authorList = make([]string, len(parts))
								for i, part := range parts {
									authorList[i] = strings.SplitN(part, ",", 2)[0]
								}
							}
						}
					}
				}
			}
		}
	}

	// 若日期仅出现在 <aside> 中，尝试从 h1 附近 meta/byline/date 段落重新提取
	if singleArt != nil && res.PublishedAtRaw != nil && *res.PublishedAtRaw != "" {
		r := *res.PublishedAtRaw
		inAside := false
		for _, t := range root.FindAll("time", nil) {
			if t.Attrs["datetime"] == r && hasAncestorTag(t, "aside") {
				inAside = true
				break
			}
		}
		hasMetaContent := false
		for _, mt := range metaTags {
			if mt.Attrs["content"] == r {
				hasMetaContent = true
				break
			}
		}
		hasSchemaPub := false
		if articleSchema != nil {
			if dp, ok := articleSchema["datePublished"].(string); ok && dp != "" {
				hasSchemaPub = true
			}
		}
		if inAside && !hasMetaContent && !hasSchemaPub {
			if h1 := singleArt.Find("h1", nil); h1 != nil {
				for _, p := range singleArt.FindAll("p", nil) {
					diff := h1.NodeID - p.NodeID
					if diff < 0 {
						diff = -diff
					}
					if diff <= 3 && asideMetaClsRe.MatchString(p.Attrs["class"]) {
						txt := p.ReadableText(false)
						if len([]rune(txt)) < 64 {
							if dm := meta.ParseDateString(render.NormWS(txt), false); dm != nil && !dm.IsAmbiguous {
								iso := dm.ISO
								raw := dm.RawMatch
								res.PublishedAt = &iso
								res.PublishedAtRaw = &raw
								res.PublishedAtConfidence = 0
								break
							}
						}
					}
				}
			}
		}
	}

	// 平台特定元数据覆写（对齐 Ml）
	origTitle := ""
	if res.Title != nil {
		origTitle = *res.Title
	}
	res.Title = ptrOrNil(curTitle)
	if platAuthor := applyPlatformMetadata(doc, res, metaTags, articleSchema, pageTitle, ogTitle, keep, pageURL, &overrides); platAuthor != "" {
		inferred = platAuthor
	}
	if res.Title != nil && *res.Title != origTitle {
		res.TitleConfidence = 0
	} else if res.Title == nil && origTitle != "" {
		res.TitleConfidence = 0
	}

	if inferred = strings.TrimSpace(inferred); inferred != "" && len([]rune(inferred)) < 120 {
		overrides.hasAuthor = false
		overrides.author = ""
		authorList = []string{render.NormWS(inferred)}
	}

	if authorList != nil {
		res.Authors = authorList
		confs := make([]float64, len(authorList))
		for i, nm := range authorList {
			for _, orig := range names {
				if orig.value == nm {
					confs[i] = orig.prob
					break
				}
			}
		}
		res.AuthorConfidences = confs
	} else {
		res.Authors = make([]string, len(keep))
		res.AuthorConfidences = make([]float64, len(keep))
		for i, k := range keep {
			res.Authors[i] = k.value
			res.AuthorConfidences[i] = k.prob
		}
	}

	allPos := 0
	for _, n := range names {
		if n.prob >= 0.5 {
			allPos++
		}
	}
	if authorList != nil || len(keep) != allPos {
		maxC := 0.0
		for _, c := range res.AuthorConfidences {
			if c > maxC {
				maxC = c
			}
		}
		res.BylineConfidence = maxC
	}
	return overrides
}

func applyPlatformMetadata(doc *features.Document, res *Result, metaTags []*dom.Node, articleSchema map[string]any, pageTitle, ogTitle string, keep []scoredAuthor, pageURL string, overrides *metaOverrides) string {
	var hnMain, twTitle, partnerStore, feedComment *dom.Node
	hasTweet, hasChatGPT := false, false
	byClass := make(map[string]*dom.Node)
	for _, n := range doc.Root.Order {
		a := n.Attrs
		if a["id"] == "hnmain" {
			hnMain = n
		}
		if a["data-testid"] == "twitter-article-title" && !n.Context.IsHidden && twTitle == nil {
			twTitle = n
		}
		if a["data-testid"] == "tweet" {
			hasTweet = true
		}
		if a["data-message-author-role"] != "" {
			hasChatGPT = true
		}
		if a["data-partnereventstore"] != "" && partnerStore == nil {
			partnerStore = n
		}
		cls := a["class"]
		if feedCommentBodyRe.MatchString(cls) {
			feedComment = n
		}
		if cls != "" && platformClassRe.MatchString(cls) {
			for _, c := range n.Classes() {
				if _, ok := byClass[c]; !ok {
					byClass[c] = n
				}
			}
		}
	}

	fatitem := byClass["fatitem"]
	linkNode := byClass["link"]
	detailedStatus := byClass["detailed-status"]
	hP := byClass["hP"]
	tlComment := byClass["timeline-comment-group"]
	curTitle := ""
	if res.Title != nil {
		curTitle = *res.Title
	}
	var author string

	if partnerStore != nil && twTitle == nil {
		var items []struct {
			AnnouncementBody struct {
				Headline string `json:"headline"`
			} `json:"announcement_body"`
		}
		if err := json.Unmarshal([]byte(partnerStore.Attrs["data-partnereventstore"]), &items); err == nil && len(items) > 0 {
			hl := items[0].AnnouncementBody.Headline
			if hl != "" && strings.Contains(pageTitle, " - "+hl+" - ") {
				res.Title = ptrOrNil(hl)
				var groups []struct {
					GroupName string `json:"group_name"`
				}
				if rawG := partnerStore.Attrs["data-groupvanityinfo"]; rawG != "" {
					if err := json.Unmarshal([]byte(rawG), &groups); err == nil && len(groups) > 0 && groups[0].GroupName != "" {
						if strings.HasPrefix(pageTitle, groups[0].GroupName+" - ") {
							author = groups[0].GroupName
						}
					}
				}
				if pageURL != "" {
					if u, err := neturl.Parse(pageURL); err == nil && u.Hostname() != "" {
						overrides.hasSite = true
						overrides.site = u.Hostname()
					}
				}
			}
		}
	}

	if hasChatGPT && chatgptURLRe.MatchString(pageURL) {
		overrides.hasSite = true
		overrides.site = "ChatGPT"
	}
	if hnMain != nil && (byClass["hnname"] != nil || (fatitem == nil && pageTitle != "")) {
		if hnName := render.NormWS(byClass["hnname"].ReadableText(false)); hnName != "" {
			overrides.hasSite = true
			overrides.site = hnName
		} else {
			overrides.hasSite = true
			overrides.site = pageTitle
		}
	}
	if articleSchema != nil {
		if t, _ := articleSchema["@type"].(string); t == "DiscussionForumPosting" && ogTitle != "" && strings.HasPrefix(pageTitle, ogTitle) {
			res.Title = ptrOrNil(ghSuffixRe.ReplaceAllString(ogTitle, "$1"))
		}
	}

	xMatch := xURLStatusRe.FindStringSubmatch(pageURL)
	if fatitem != nil && hnMain != nil {
		for _, el := range fatitem.IterElements(nil) {
			if strings.HasPrefix(el.Attrs["href"], "user?id=") {
				author = el.ReadableText(false)
				break
			}
		}
		for _, el := range fatitem.IterElements(nil) {
			if el.HasClass("age") {
				t := el.Attrs["title"]
				if len(t) >= 10 {
					c := t[:10]
					if dm := meta.ParseDateString(c, false); dm != nil && dm.ISO == c {
						res.PublishedAt = ptrOrNil(c)
						res.PublishedAtRaw = ptrOrNil(c)
						res.PublishedAtConfidence = 0
					}
				}
				break
			}
		}
	} else if linkNode != nil && linkNode.Attrs["data-subreddit"] != "" && linkNode.Attrs["data-author"] != "" {
		author = linkNode.Attrs["data-author"]
		overrides.hasSite = true
		overrides.site = "r/" + linkNode.Attrs["data-subreddit"]
		for _, el := range linkNode.IterElements(nil) {
			if el.HasClass("title") {
				if t := render.NormWS(el.ReadableText(false)); t != "" {
					res.Title = ptrOrNil(t)
				} else {
					res.Title = ptrOrNil(curTitle)
				}
				break
			}
		}
	} else if hP != nil && hP.Attrs["data-legacy-thread-id"] != "" {
		if gd := byClass["gD"]; gd != nil {
			author = gd.Attrs["name"]
		}
		parts := strings.Split(pageTitle, " - ")
		site := "Gmail"
		if len(parts) > 0 && parts[len(parts)-1] != "" {
			site = parts[len(parts)-1]
		}
		overrides.hasSite = true
		overrides.site = site
		if res.PublishedAt != nil && *res.PublishedAt != "" {
			overrides.hasPublished = true
			overrides.published = *res.PublishedAt
		}
		if t := render.NormWS(hP.ReadableText(false)); t != "" {
			res.Title = ptrOrNil(t)
		}
	} else if detailedStatus != nil {
		for _, el := range detailedStatus.IterElements(nil) {
			if el.HasClass("display-name__html") {
				author = el.ReadableText(false)
				break
			}
		}
		if author != "" && doc.Meta.OGSiteName != "" && strings.Contains(ogTitle, "(@") {
			res.Title = ptrOrNil("Post by " + author + " on " + doc.Meta.OGSiteName)
		}
	} else if tlComment != nil && byClass["js-comment-body"] != nil {
		if pageTitle != "" && ghIssuePRRe.MatchString(pageTitle) {
			res.Title = ptrOrNil(pageTitle)
			if gm := ghRepoURLRe.FindStringSubmatch(pageURL); gm != nil && strings.HasSuffix(pageTitle, " · "+gm[1]) {
				overrides.hasSite = true
				overrides.site = "GitHub - " + gm[1]
			}
		}
		for _, el := range tlComment.IterElements(nil) {
			if el.Tag == "a" && el.HasClass("author") {
				author = el.ReadableText(false)
				break
			}
		}
	} else if twTitle != nil || (xMatch != nil && (hasTweet || xSiteRe.MatchString(doc.Meta.OGSiteName))) {
		addName := ""
		for _, mt := range metaTags {
			if mt.Attrs["itemprop"] == "additionalName" && mt.Attrs["content"] != "" {
				addName = strings.TrimPrefix(mt.Attrs["content"], "@")
				break
			}
		}
		if addName != "" && len(keep) == 1 {
			author = keep[0].value + " (@" + addName + ")"
		} else if xMatch != nil {
			author = "@" + xMatch[1]
		}
		if twTitle != nil {
			if t := render.NormWS(twTitle.ReadableText(false)); t != "" {
				res.Title = ptrOrNil(t)
			}
		} else if xMatch != nil {
			res.Title = ptrOrNil("Post by @" + xMatch[1] + " on X")
		}
		if doc.Meta.OGSiteName == "" {
			overrides.hasSite = true
			overrides.site = "X"
		}
	} else if ogTitle != "" && strings.HasPrefix(pageTitle, ogTitle+":") && handleParenEndRe.MatchString(ogTitle) && feedComment != nil {
		res.Title = ptrOrNil(ogTitle)
		author = handleParenTrimRe.ReplaceAllString(ogTitle, "")
	}
	return author
}

func ptrOrNil(s string) *string {
	if s == "" {
		return nil
	}
	cp := s
	return &cp
}
