package render

import (
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SakurazukiRio/webxtract/packages/go-webxtract/internal/dom"
)

type discussionResult struct {
	textPair
	linked string
}

var (
	discRoleTurnRe   = regexp.MustCompile(`^(user|assistant)$`)
	discBadgeRe      = regexp.MustCompile(`^(?:Contributor|Member|Owner|Collaborator)$`)
	discMailTrimRe   = regexp.MustCompile(`(?:\n\s*(?:(?:&gt;|>)\s*)?On [^\n]{1,220}wrote:|\n\s*--\s*\n)`)
	discBrDoubleRe   = regexp.MustCompile(`  \n\n`)
	discBrSingleRe   = regexp.MustCompile(`  \n`)
	discOrdListRe    = regexp.MustCompile(`(?m)^(\d+)\. `)
	discDatePrefixRe = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}`)
	discGalleryRe    = regexp.MustCompile(`media-gallery`)
	discXBaseRe      = regexp.MustCompile(`(?:^|//)(?:www\.)?(?:x|twitter)\.com/`)
	discStatusYearRe = regexp.MustCompile(`·.*20\d\d$`)
	discStatusPathRe = regexp.MustCompile(`/status/\d+(?:[/?#]|$)`)
	discHandleRe     = regexp.MustCompile(`/([^/]+)/status/`)
	discStatusIDRe   = regexp.MustCompile(`/status/(\d+)`)
	discYearDigitRe  = regexp.MustCompile(`\d{4}`)
	discCommentsRe   = regexp.MustCompile(`(?i)comments|discuss`)
	discXHandleMDRe  = regexp.MustCompile(`(?i)\[@((?:[a-z0-9]|\\_){1,15})\]\(https?://(?:www\.)?(?:x|twitter)\.com/(\w{1,15})/?\)`)
)

func readableHandles(md string) string {
	if !strings.Contains(md, "[@") || strings.ContainsRune(md, '`') {
		return md
	}
	var out strings.Builder
	last := 0
	for _, m := range discXHandleMDRe.FindAllStringSubmatchIndex(md, -1) {
		start, end := m[0], m[1]
		if start > 0 && (md[start-1] == '!' || md[start-1] == '\\') {
			continue
		}
		handle := md[m[2]:m[3]]
		user := md[m[4]:m[5]]
		if strings.ToLower(strings.ReplaceAll(handle, `\_`, "_")) == strings.ToLower(user) {
			out.WriteString(md[last:start])
			out.WriteByte('@')
			out.WriteString(handle)
			last = end
		}
	}
	if last == 0 {
		return md
	}
	out.WriteString(md[last:])
	return out.String()
}

func discEntry(author, date string, body textPair, score, href string, quote, preserveBreaks bool) textPair {
	var labelParts []string
	for _, s := range []string{author, date, score} {
		if s != "" {
			labelParts = append(labelParts, s)
		}
	}
	label := strings.Join(labelParts, " · ")

	var titleParts []string
	if author != "" {
		titleParts = append(titleParts, "**"+escapeMD(author)+"**")
	}
	if date != "" && href != "" {
		titleParts = append(titleParts, "["+escapeMD(date)+"]("+href+")")
	} else if date != "" {
		titleParts = append(titleParts, escapeMD(date))
	}
	if score != "" {
		titleParts = append(titleParts, escapeMD(score))
	}
	title := strings.Join(titleParts, " · ")

	mdBody := cleanedPair(body).md
	if preserveBreaks {
		mdBody = discBrDoubleRe.ReplaceAllString(mdBody, "  \n  \n")
	} else {
		mdBody = discBrSingleRe.ReplaceAllString(mdBody, "\n")
	}
	mdBody = discOrdListRe.ReplaceAllString(mdBody, `$1\. `)
	s := title + "\n\n" + mdBody
	if quote {
		lines := strings.Split(s, "\n")
		for i, line := range lines {
			lines[i] = "> " + line
		}
		s = strings.Join(lines, "\n")
	}
	return pair(blockWrap(label+"\n"+strings.TrimSpace(body.plain)), blockWrap(s))
}

func discWrap(lead textPair, comments []textPair) textPair {
	if len(comments) == 0 {
		return lead
	}
	parts := make([]textPair, 0, len(comments)+2)
	parts = append(parts, lead, pair(blockWrap("Comments"), blockWrap("---\n\n## Comments")))
	parts = append(parts, comments...)
	return joinPairs(parts, "")
}

type discComment struct {
	body  textPair
	level int
}

func discNest(comments []discComment) []textPair {
	var result []textPair
	for _, c := range comments {
		if c.level == 0 || len(result) == 0 {
			result = append(result, c.body)
			continue
		}
		lvl := min(16, c.level)
		prefix := strings.Repeat("> ", lvl)
		parent := &result[len(result)-1]
		parent.plain += c.body.plain
		lines := strings.Split(strings.TrimSpace(c.body.md), "\n")
		for i, line := range lines {
			lines[i] = prefix + line
		}
		parent.md = strings.TrimRight(parent.md, " \t\r\n") + "\n" + prefix + "\n" + strings.Join(lines, "\n") + "\n\n"
	}
	return result
}

func discBy(n *dom.Node, c string) *dom.Node {
	return findNode(n, func(v *dom.Node) bool { return v.HasClass(c) })
}

func discGet(n *dom.Node, c string) string {
	return NormWS(nodeText(discBy(n, c)))
}

func discDateAttr(n *dom.Node) string {
	if n == nil {
		return ""
	}
	return discDatePrefixRe.FindString(n.Attrs["datetime"])
}

func isDiscoursePage(all []*dom.Node) bool {
	for _, n := range all {
		if n.Tag == "meta" && strings.EqualFold(n.Attrs["name"], "generator") &&
			strings.HasPrefix(n.Attrs["content"], "Discourse") {
			return true
		}
	}
	return false
}

// discussionContent 对齐上游 src/discussions.js：
// 支持 ChatGPT 对话、Discourse 论坛、GitHub Issue/PR、Gmail 邮件线程、Mastodon、Reddit、Hacker News 与 X/Twitter 线程。
func discussionContent(all []*dom.Node, base string, render func(*dom.Node) textPair) *discussionResult {
	one := func(c string) *dom.Node {
		for _, n := range all {
			if n.HasClass(c) {
				return n
			}
		}
		return nil
	}
	many := func(c string) []*dom.Node {
		var out []*dom.Node
		for _, n := range all {
			if n.HasClass(c) {
				out = append(out, n)
			}
		}
		return out
	}
	link := func(n *dom.Node) string {
		if n == nil {
			return ""
		}
		return urlOf(n.Attrs["href"], base, false)
	}

	// ChatGPT 对话
	var turns []*dom.Node
	for _, n := range all {
		if discRoleTurnRe.MatchString(n.Attrs["data-message-author-role"]) {
			turns = append(turns, n)
		}
	}
	if len(turns) > 0 {
		var parts []textPair
		last := ""
		for _, turn := range turns {
			role := turn.Attrs["data-message-author-role"]
			if role != last {
				if last != "" {
					parts = append(parts, pair("", blockWrap("---")))
				}
				speaker := "ChatGPT said"
				if role == "user" {
					speaker = "You said"
				}
				parts = append(parts, pair(blockWrap(speaker), blockWrap("**"+speaker+"**")))
			}
			parts = append(parts, render(turn))
			last = role
		}
		return &discussionResult{textPair: joinPairs(parts, "")}
	}

	// GitHub Issue Body (新 UI)
	for _, n := range all {
		if n.Attrs["data-testid"] == "issue-body" {
			if viewer := findNode(n, func(q *dom.Node) bool { return q.Attrs["id"] == "issue-body-viewer" }); viewer != nil {
				login := findNode(n, func(q *dom.Node) bool { return q.Tag == "a" && strings.Contains(cls(q), "authorLoginLink") })
				badge := findNode(n, func(q *dom.Node) bool {
					return q.Tag == "span" && discBadgeRe.MatchString(strings.TrimSpace(nodeText(q)))
				})
				heading := findNode(n, func(q *dom.Node) bool { return q.Tag == "h2" })
				var parts []textPair
				if heading != nil {
					h := NormWS(nodeText(heading))
					parts = append(parts, pair(blockWrap(h), blockWrap("## "+escapeMD(h))))
				}
				if login != nil {
					parts = append(parts, render(login))
				}
				if badge != nil {
					b := NormWS(nodeText(badge))
					parts = append(parts, pair(blockWrap(b), blockWrap(escapeMD(b))))
				}
				parts = append(parts, render(viewer))
				return &discussionResult{textPair: joinPairs(parts, "")}
			}
		}
	}

	// Discourse 论坛主题与回复（借鉴 Defuddle extractors/discourse.ts，纯本地 HTML 解析）
	if isDiscoursePage(all) && one("topic-post") != nil {
		posts := many("topic-post")
		var op *dom.Node
		for _, p := range posts {
			if p.HasClass("topic-owner") {
				op = p
				break
			}
		}
		var lead textPair
		if op != nil {
			if body := discBy(op, "post"); body != nil {
				lead = render(body)
			} else if body := discBy(op, "cooked"); body != nil {
				lead = render(body)
			}
		}
		var comments []textPair
		for _, p := range posts {
			if p == op {
				continue
			}
			body := discBy(p, "post")
			if body == nil {
				body = discBy(p, "cooked")
			}
			if body == nil {
				continue
			}
			author := discGet(p, "creator")
			if author == "" {
				author = discGet(p, "username")
			}
			tm := findNode(p, func(v *dom.Node) bool { return v.Tag == "time" })
			comments = append(comments, discEntry(author, discDateAttr(tm), render(body), "", "", true, false))
		}
		if lead.md != "" || len(comments) > 0 {
			return &discussionResult{textPair: discWrap(lead, comments)}
		}
	}

	// GitHub Issue/PR Timeline
	if one("js-comment-body") != nil && one("timeline-comment-group") != nil {
		bodies := many("js-comment-body")
		lead := render(bodies[0])
		comments := make([]textPair, 0, len(bodies)-1)
		for _, body := range bodies[1:] {
			parent := body.Parent
			for _, anc := range body.Ancestors() {
				if anc.HasClass("timeline-comment-group") {
					parent = anc
					break
				}
			}
			comments = append(comments, discEntry(
				discGet(parent, "author"),
				discDateAttr(findNode(parent, func(v *dom.Node) bool { return v.Tag == "relative-time" })),
				render(body), "", "", true, false,
			))
		}
		return &discussionResult{textPair: discWrap(lead, comments)}
	}

	// Gmail 邮件线程
	if one("adn") != nil && one("a3s") != nil {
		var mail []textPair
		for _, n := range many("adn") {
			body := discBy(n, "a3s")
			if body == nil {
				continue
			}
			r := cleanedPair(render(body))
			trimMail := func(s string) string {
				if loc := discMailTrimRe.FindStringIndex(s); loc != nil {
					return strings.TrimSpace(s[:loc[0]])
				}
				return strings.TrimSpace(s)
			}
			im := discBy(body, "im")
			mail = append(mail, discEntry(
				discGet(n, "gD"),
				discGet(n, "g3"),
				pair(trimMail(r.plain), trimMail(r.md)),
				"", "", true, im != nil && im.Tag == "span",
			))
		}
		if len(mail) > 0 {
			return &discussionResult{textPair: joinPairs(mail, "")}
		}
	}

	// Mastodon 状态与回复
	if one("status__content__text") != nil && one("display-name") != nil {
		var replies []discComment
		var main []textPair
		author := ""
		hasAuthor := false
		for _, part := range many("status__content__text") {
			box := part.Parent
			for _, anc := range part.Ancestors() {
				if anc.HasClass("status__wrapper") || anc.HasClass("detailed-status") {
					box = anc
					break
				}
			}
			handle := discGet(box, "display-name__account")
			name := discGet(box, "display-name__html")
			tm := findNode(box, func(n *dom.Node) bool { return n.Tag == "time" })
			parts := []textPair{render(part)}
			for _, n := range box.IterElements(nil) {
				if n.Tag != "img" || n.Parent == nil {
					continue
				}
				gpCls := ""
				if n.Parent.Parent != nil {
					gpCls = cls(n.Parent.Parent)
				}
				if discGalleryRe.MatchString(cls(n.Parent) + " " + gpCls) {
					parts = append(parts, render(n))
				}
			}
			body := joinPairs(parts, "")
			if card := discBy(box, "status-card"); card != nil {
				title := discGet(card, "status-card__title")
				desc := discGet(card, "status-card__description")
				href := link(card)
				pic := findNode(card, func(n *dom.Node) bool { return n.Tag == "img" })
				caption := escapeMD(title)
				linkTo := func(v string) string {
					if href != "" {
						return "[" + v + "](" + href + ")"
					}
					return v
				}
				if pic != nil {
					if im := strings.TrimSpace(render(pic).md); im != "" {
						if strings.HasPrefix(im, "![]") {
							im = "![" + caption + "]" + im[3:]
						}
						body.md += blockWrap(linkTo(im))
					}
				}
				if title != "" {
					body.md += blockWrap(linkTo(caption))
				}
				if desc != "" {
					body.md += blockWrap(escapeMD(desc))
				}
				var pParts []string
				if title != "" {
					pParts = append(pParts, title)
				}
				if desc != "" {
					pParts = append(pParts, desc)
				}
				body.plain += blockWrap(strings.Join(pParts, "\n"))
			}
			if !hasAuthor {
				author = name
				hasAuthor = true
			}
			if len(replies) == 0 && author == name {
				main = append(main, body)
			} else {
				lvl := 0
				if discBy(box, "status--in-thread") != nil && discBy(box, "status--first-in-thread") == nil {
					lvl = 1
				}
				var timeParent *dom.Node
				if tm != nil {
					timeParent = tm.Parent
				}
				replies = append(replies, discComment{
					level: lvl,
					body:  discEntry(name+" "+handle, discDateAttr(tm), body, "", link(timeParent), true, false),
				})
			}
		}
		lead := joinPairs(main, "\n\n")
		mdParts := make([]string, len(main))
		for i, p := range main {
			mdParts[i] = strings.TrimSpace(p.md)
		}
		lead.md = strings.Join(mdParts, "\n\n---\n\n")
		return &discussionResult{textPair: discWrap(lead, discNest(replies))}
	}

	// Reddit 评论区
	if one("commentarea") != nil && one("md") != nil {
		mds := many("md")
		allItems := make([]discComment, 0, len(mds))
		for _, part := range mds {
			var box *dom.Node
			for _, anc := range part.Ancestors() {
				if anc.HasClass("thing") && anc.HasClass("comment") {
					box = anc
					break
				}
			}
			if box == nil {
				allItems = append(allItems, discComment{body: render(part), level: 0})
				continue
			}
			lvl := 0
			for _, anc := range box.Ancestors() {
				if anc.HasClass("comment") {
					lvl++
				}
			}
			href := strings.Replace(urlOf(box.Attrs["data-permalink"], base, false), "https://old.reddit.com/", "https://reddit.com/", 1)
			if href == "" {
				href = link(discBy(box, "bylink"))
			}
			tm := findNode(box, func(n *dom.Node) bool { return n.Tag == "time" })
			allItems = append(allItems, discComment{
				level: lvl,
				body:  discEntry(discGet(box, "author"), discDateAttr(tm), render(part), discGet(box, "score"), href, true, false),
			})
		}
		return &discussionResult{textPair: discWrap(allItems[0].body, discNest(allItems[1:]))}
	}

	// Hacker News 帖子/列表
	if slices.ContainsFunc(all, func(n *dom.Node) bool { return n.Attrs["id"] == "hnmain" }) {
		article := one("fatitem")
		single := one("titleline") == nil
		commNodes := many("commtext")
		comments := make([]discComment, 0, len(commNodes))
		for _, part := range commNodes {
			box := part.Parent
			for _, anc := range part.Ancestors() {
				if anc.Tag == "tr" {
					box = anc
					break
				}
			}
			age := discBy(box, "age")
			user := findNode(box, func(n *dom.Node) bool { return strings.HasPrefix(n.Attrs["href"], "user?id=") })
			ind := discBy(box, "ind")
			lvl := 0
			if ind != nil {
				if im := findNode(ind, func(q *dom.Node) bool { return q.Tag == "img" }); im != nil {
					if w, err := strconv.Atoi(im.Attrs["width"]); err == nil && w > 0 {
						lvl = w / 40
					}
				}
			}
			dt := ""
			href := ""
			if age != nil {
				if len(age.Attrs["title"]) >= 10 {
					dt = age.Attrs["title"][:10]
				}
				if !single {
					href = link(findNode(age, func(n *dom.Node) bool { return n.Tag == "a" }))
				}
			}
			comments = append(comments, discComment{
				level: lvl,
				body:  discEntry(NormWS(nodeText(user)), dt, render(part), discGet(box, "score"), href, !single, false),
			})
		}
		if article != nil && len(comments) > 0 {
			line := discBy(article, "titleline")
			if line == nil {
				ps := make([]textPair, len(comments))
				for i, c := range comments {
					ps[i] = c.body
				}
				return &discussionResult{textPair: joinPairs(ps, "")}
			}
			href := link(findNode(line, func(n *dom.Node) bool { return n.Tag == "a" }))
			return &discussionResult{textPair: discWrap(pair(href, "["+escapeMD(href)+"]("+href+")"), discNest(comments))}
		}
		if article == nil && one("titleline") != nil {
			lines := many("titleline")
			rows := make([]textPair, 0, len(lines)+2)
			for i, line := range lines {
				var tr *dom.Node
				for _, anc := range line.Ancestors() {
					if anc.Tag == "tr" {
						tr = anc
						break
					}
				}
				if tr == nil || tr.Parent == nil {
					rows = append(rows, render(line))
					continue
				}
				idx := -1
				for j, ch := range tr.Parent.Children {
					if ch.Node == tr {
						idx = j
						break
					}
				}
				var metaNode *dom.Node
				if idx >= 0 && idx+1 < len(tr.Parent.Children) && tr.Parent.Children[idx+1].Node != nil {
					metaNode = tr.Parent.Children[idx+1].Node
				} else if idx >= 0 && idx+2 < len(tr.Parent.Children) {
					metaNode = tr.Parent.Children[idx+2].Node
				}
				anchor := findNode(line, func(n *dom.Node) bool { return n.Tag == "a" })
				if anchor == nil || metaNode == nil {
					rows = append(rows, render(line))
					continue
				}
				site := discGet(line, "sitestr")
				user := findNode(metaNode, func(n *dom.Node) bool { return strings.HasPrefix(n.Attrs["href"], "user?id=") })
				comm := findNode(metaNode, func(n *dom.Node) bool { return n.Tag == "a" && discCommentsRe.MatchString(NormWS(nodeText(n))) })
				var infoParts []string
				if sc := discGet(metaNode, "score"); sc != "" {
					infoParts = append(infoParts, sc)
				}
				if user != nil {
					infoParts = append(infoParts, "by "+escapeMD(NormWS(nodeText(user))))
				}
				if comm != nil {
					infoParts = append(infoParts, NormWS(render(comm).md))
				}
				info := strings.Join(infoParts, " · ")
				title := render(anchor)
				siteMD := ""
				if site != "" {
					siteMD = " (" + escapeMD(site) + ")"
				}
				infoMD := ""
				if info != "" {
					infoMD = "  \n\t" + info
				}
				plainStr := strings.Join([]string{title.plain, site, discGet(metaNode, "score"), NormWS(nodeText(user)), NormWS(nodeText(comm))}, " ")
				rows = append(rows, pair(plainStr, strconv.Itoa(i+1)+". "+title.md+siteMD+infoMD))
			}
			if more := one("morelink"); more != nil {
				rows = append(rows, textPair{}, render(more))
			}
			return &discussionResult{textPair: joinPairs(rows, "\n")}
		}
	}

	// X / Twitter 线程与引用推文
	var tweets []*dom.Node
	hasTweetText := false
	for _, n := range all {
		if n.Tag == "article" {
			tweets = append(tweets, n)
		}
		if n.Attrs["data-testid"] == "tweetText" {
			hasTweetText = true
		}
	}
	if len(tweets) > 1 && (discXBaseRe.MatchString(base) || hasTweetText) {
		seen := make(map[string]bool)
		var posts, linked []textPair
		skipQuotes := map[string]bool{"article": true}
		var yearNode *dom.Node
		for _, n := range all {
			if n.Tag == "a" && strings.Contains(n.Attrs["href"], "/status/") && discStatusYearRe.MatchString(NormWS(nodeText(n))) {
				yearNode = n
				break
			}
		}
		for _, tweet := range tweets {
			var own []*dom.Node
			for _, ch := range kids(tweet) {
				own = append(own, ch)
				own = append(own, ch.IterElements(skipQuotes)...)
			}
			field := func(k string) *dom.Node {
				for _, n := range own {
					if n.Attrs["data-testid"] == k {
						return n
					}
				}
				return nil
			}
			body := field("tweetText")
			if body == nil {
				for _, n := range own {
					if n.Attrs["dir"] == "auto" && n.HasClass("font-normal") && !strings.HasPrefix(NormWS(nodeText(n)), "@") {
						body = n
						break
					}
				}
			}
			if body == nil {
				continue
			}
			name := ""
			if profile := field("User-Name"); profile != nil {
				var np []string
				for _, n := range profile.IterElements(nil) {
					if n.Tag == "a" && findNode(n, func(v *dom.Node) bool { return v.Tag == "time" }) == nil {
						np = append(np, NormWS(nodeText(n)))
					}
				}
				name = strings.Join(np, " ")
			} else {
				for _, n := range own {
					if n.Attrs["dir"] == "auto" && n.HasClass("font-bold") {
						name = NormWS(nodeText(n))
						break
					}
				}
			}
			var tm *dom.Node
			for _, n := range own {
				if n.Tag == "time" {
					tm = n
					break
				}
			}
			isPermalink := func(n *dom.Node) bool {
				return n.Tag == "a" && discStatusPathRe.MatchString(n.Attrs["href"])
			}
			var anchor *dom.Node
			if tm != nil {
				for _, n := range tm.Ancestors() {
					if isPermalink(n) && slices.Contains(own, n) {
						anchor = n
						break
					}
				}
			}
			if anchor == nil {
				for _, n := range own {
					t := NormWS(nodeText(n))
					if isPermalink(n) && t != "" && !strings.Contains(t, "Views") && !slices.Contains(n.Ancestors(), body) {
						anchor = n
						break
					}
				}
			}
			href := link(anchor)
			handle := ""
			if hm := discHandleRe.FindStringSubmatch(href); hm != nil {
				handle = hm[1]
			}
			id := ""
			if im := discStatusIDRe.FindStringSubmatch(href); im != nil {
				id = im[1]
			}
			key := id
			if key == "" {
				dtStr := ""
				if tm != nil {
					dtStr = tm.Attrs["datetime"]
				}
				kb, _ := json.Marshal([]string{name, dtStr, NormWS(nodeText(body))})
				key = string(kb)
			}
			if seen[key] {
				continue
			}
			seen[key] = true
			when := discDateAttr(tm)
			if when == "" && anchor != nil {
				lbl := NormWS(nodeText(anchor))
				if idx := strings.LastIndex(lbl, "·"); idx >= 0 {
					lbl = strings.TrimSpace(lbl[idx+len("·"):])
				}
				stampStr := lbl
				if !discYearDigitRe.MatchString(lbl) && yearNode != nil {
					yr := NormWS(nodeText(yearNode))
					if len(yr) >= 4 {
						stampStr += ", " + yr[len(yr)-4:]
					}
				}
				if parsed, err := time.Parse("Jan 2, 2006 UTC", stampStr+" UTC"); err == nil {
					when = parsed.Format("2006-01-02")
				}
			}
			cParts := []textPair{render(body)}
			for _, n := range own {
				if n.Tag == "img" && strings.Contains(n.Attrs["src"], "/media/") {
					cParts = append(cParts, render(n))
				}
			}
			content := joinPairs(cParts, "")
			author := name
			if handle != "" && !strings.Contains(name, "@") {
				if name != "" {
					author = name + " @" + handle
				} else {
					author = "@" + handle
				}
			}
			ancs := tweet.Ancestors()
			parentIdx := slices.IndexFunc(ancs, func(n *dom.Node) bool { return n.Tag == "article" })
			quoted := parentIdx >= 0
			card := quoted && slices.ContainsFunc(ancs[:parentIdx], func(n *dom.Node) bool { return n.Attrs["role"] == "link" })
			compact := readableHandles(content.md)
			appendPost := func(list *[]textPair, val textPair, target string) {
				var post textPair
				if len(*list) > 0 {
					post = discEntry(author, when, val, "", target, true, false)
				} else {
					post = val
				}
				if quoted && len(*list) > 0 {
					(*list)[len(*list)-1] = joinPairs([]textPair{(*list)[len(*list)-1], post}, "")
				} else {
					*list = append(*list, post)
				}
			}
			appendPost(&linked, content, href)
			pTarget := href
			if card {
				pTarget = ""
			}
			appendPost(&posts, pair(content.plain, compact), pTarget)
		}
		if len(posts) > 0 {
			res := discWrap(posts[0], posts[1:])
			linkedRes := discWrap(linked[0], linked[1:])
			return &discussionResult{textPair: res, linked: linkedRes.md}
		}
	}
	return nil
}
