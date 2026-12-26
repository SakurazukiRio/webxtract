package render

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/SakurazukiRio/webxtract/packages/go-webxtract/internal/dom"
)

var (
	ctrlInteractiveRe = regexp.MustCompile(`(?i)(?:^|[\s_-])(?:carousel|slider|swiper|testimonials?|tabs?)(?:[\s_-]|$)`)
	ctrlAsideRecRe    = regexp.MustCompile(`(?i)^(?:you may (?:also )?like|what to read next|recommended (?:articles|stories)|read (?:more|next)|related (?:stories|articles))\b`)
	ctrlSlideClsRe    = regexp.MustCompile(`(?i)(?:^|[\s_-])(?:slide|panel|pagination|measure|counter|dots)(?:[\s_-]|$)`)
	ctrlCarNavRe      = regexp.MustCompile(`(?i)(?:carousel|slider|swiper|slide)[-_ ]*(?:navigation|controls?|dots|pagination|counter|indicators?)\b`)
	ctrlPagClsRe      = regexp.MustCompile(`(?i)(?:^|[\s_-])(?:pagination|counter|dots|controls|indicators)(?:[\s_-]|$)`)
	ctrlCountClsRe    = regexp.MustCompile(`(?i)count|position`)
	ctrlFractionRe    = regexp.MustCompile(`(?i)^\d{1,4}\s*(?:/|of)\s*\d{1,4}$`)
	ctrlLogoRe        = regexp.MustCompile(`(?i)(?:^|[\s_-])(?:logo|wordmark|brandmark)(?:[\s_-]|$)`)
	ctrlLogoTrimRe    = regexp.MustCompile(`(?i)(?:^logo (?:of |for )?|\s+logo$)`)
	ctrlBadLabelRe    = regexp.MustCompile(`(?i)^\d|slide|testimonial`)
	ctrlGapCatRe      = regexp.MustCompile(`(?i)(?:^|[_\s-])(?:category|title|label)\b`)
	ctrlGapSubRe      = regexp.MustCompile(`(?i)(?:^|[_\s-])(?:subtitle|benchmark|name|description)\b`)
	ctrlGapQualRe     = regexp.MustCompile(`(?i)(?:^|[_\s-])(?:qualifier|detail|note|unit|subtitle)\b`)
	ctrlTickNumRe     = regexp.MustCompile(`^[-+−]?\d[\d.,]*%?$`)
	ctrlTickClsRe     = regexp.MustCompile(`(?i)tick`)
	ctrlChartClsRe    = regexp.MustCompile(`(?i)chart|plot`)
	ctrlItemClsRe     = regexp.MustCompile(`(?:^|[ _-])item(?:$|[ _-])`)
	ctrlReactIDRe     = regexp.MustCompile(`^(?:S:|react-)`)
)

func isPanel(n *dom.Node) bool {
	return n.Attrs["role"] == "tabpanel" || n.Attrs["aria-roledescription"] == "slide" || ctrlInteractiveRe.MatchString(cls(n))
}

func isControl(n *dom.Node) bool {
	a := n.Attrs
	role := a["role"]
	switch role {
	case "tablist", "tab", "menubar", "menu", "menuitem", "scrollbar":
		return true
	}
	if role == "tabpanel" {
		_, hasHidden := a["hidden"]
		_, hasInert := a["inert"]
		if a["aria-hidden"] == "true" || hasHidden || a["data-state"] == "inactive" || hasInert {
			return true
		}
	}
	if n.Tag == "aside" && findNode(n, func(v *dom.Node) bool { return v.Tag == "a" }) != nil {
		first := ""
		for _, ch := range n.Children {
			if ch.Node != nil {
				first = nodeText(ch.Node)
				break
			}
			if strings.TrimSpace(ch.Text) != "" {
				first = ch.Text
				break
			}
		}
		if ctrlAsideRecRe.MatchString(NormWS(first)) {
			return true
		}
	}
	switch n.Tag {
	case "div", "span", "p", "ol", "ul", "section", "li", "a":
		hidden := a["aria-hidden"] == "true"
		if hidden && !ctrlReactIDRe.MatchString(a["id"]) {
			if a["aria-roledescription"] == "slide" || ctrlSlideClsRe.MatchString(cls(n)) ||
				(n.Parent != nil && slices.ContainsFunc(kids(n.Parent), func(v *dom.Node) bool { return v.Attrs["role"] == "tablist" })) {
				return true
			}
		}
		if cls(n) != "" && ctrlCarNavRe.MatchString(cls(n)) {
			return true
		}
		if cls(n) != "" && ctrlPagClsRe.MatchString(cls(n)) && slices.ContainsFunc(n.Ancestors(), isPanel) {
			return true
		}
		if (hidden || (cls(n) != "" && ctrlCountClsRe.MatchString(cls(n)))) && ctrlFractionRe.MatchString(NormWS(nodeText(n))) && slices.ContainsFunc(n.Ancestors(), isPanel) {
			return true
		}
	}
	return false
}

func isDecorative(n *dom.Node) bool {
	a := n.Attrs
	parentCls := ""
	if n.Parent != nil {
		parentCls = cls(n.Parent)
	}
	if !(a["role"] == "presentation" || a["aria-hidden"] == "true" ||
		(a["alt"] != "" && ctrlLogoRe.MatchString(a["alt"])) ||
		(cls(n) != "" && ctrlLogoRe.MatchString(cls(n))) ||
		(parentCls != "" && ctrlLogoRe.MatchString(parentCls))) {
		return false
	}
	ancs := n.Ancestors()
	if len(ancs) > 7 {
		ancs = ancs[:7]
	}
	for _, q := range ancs {
		ks := kids(q)
		hasFigCap := slices.ContainsFunc(ks, func(x *dom.Node) bool { return x.Tag == "figcaption" })
		if q.Tag == "figure" && hasFigCap && findNode(q, func(v *dom.Node) bool { return v.Tag == "blockquote" }) == nil {
			return false
		}
		if isPanel(q) || q.Attrs["role"] == "tablist" {
			return true
		}
		if q.Tag == "article" || q.Tag == "main" {
			break
		}
		if slices.ContainsFunc(ks, func(x *dom.Node) bool { return x.Tag == "blockquote" }) && hasFigCap {
			return true
		}
	}
	return false
}

func renderAttribution(n *dom.Node, renderChildren func(*dom.Node) textPair) (textPair, bool) {
	if n.Parent == nil || !slices.ContainsFunc(kids(n.Parent), func(q *dom.Node) bool { return q.Tag == "blockquote" }) {
		return textPair{}, false
	}
	ancs := n.Ancestors()
	if len(ancs) > 6 {
		ancs = ancs[:6]
	}
	var panel *dom.Node
	for _, q := range ancs {
		if isPanel(q) {
			panel = q
			break
		}
	}
	icon := findNode(n.Parent, func(q *dom.Node) bool { return q.Tag == "img" && ctrlLogoRe.MatchString(q.Attrs["alt"]) })
	company := ""
	if icon != nil {
		company = strings.TrimSpace(ctrlLogoTrimRe.ReplaceAllString(icon.Attrs["alt"], ""))
	}
	label := ""
	if panel != nil {
		label = panel.Attrs["aria-label"]
	}
	name := company
	if name == "" && label != "" && !ctrlBadLabelRe.MatchString(label) {
		name = label
	}
	if name == "" || len([]rune(name)) > 90 || strings.Contains(strings.ToLower(NormWS(nodeText(n))), strings.ToLower(name)) {
		return textPair{}, false
	}
	val := renderChildren(n)
	if strings.TrimSpace(val.plain) == "" {
		return textPair{}, false
	}
	return pair(blockWrap(strings.TrimSpace(val.plain)+", "+name), blockWrap(strings.TrimSpace(val.md)+", "+escapeMD(name))), true
}

func inlineGap(parent, prev, next *dom.Node) string {
	if prev == nil || next == nil || prev.Tag != "span" || next.Tag != "span" {
		return ""
	}
	if parent.Tag != "th" && parent.Tag != "td" && parent.Tag != "figcaption" &&
		parent.Attrs["role"] != "cell" && parent.Attrs["role"] != "columnheader" && parent.Attrs["role"] != "rowheader" {
		return ""
	}
	if ctrlGapCatRe.MatchString(cls(prev)) && ctrlGapSubRe.MatchString(cls(next)) {
		return " — "
	}
	prevTxt := nodeText(prev)
	nextTxt := nodeText(next)
	startsLetter := false
	for _, r := range nextTxt {
		startsLetter = unicode.IsLetter(r)
		break
	}
	if ctrlGapQualRe.MatchString(cls(next)) || (strings.HasSuffix(strings.TrimRight(prevTxt, " \t\n"), "%") && startsLetter) {
		return " "
	}
	return ""
}

func renderChartText(n *dom.Node) textPair {
	var labels, axes, ticks, points []string
	description := ""
	for _, child := range n.IterElements(nil) {
		if child.Tag == "desc" {
			description = NormWS(nodeText(child))
		}
		if child.Tag != "text" {
			continue
		}
		label := NormWS(nodeText(child))
		if label == "" {
			continue
		}
		labels = append(labels, label)
		if dataAxisClsRe.MatchString(cls(child)) {
			axes = append(axes, label)
		} else if ctrlTickClsRe.MatchString(cls(child)) || ctrlTickNumRe.MatchString(label) {
			ticks = append(ticks, label)
		} else {
			points = append(points, label)
		}
	}
	ancs := n.Ancestors()
	if len(ancs) > 5 {
		ancs = ancs[:5]
	}
	var fig *dom.Node
	for _, v := range ancs {
		if v.Tag == "figure" {
			fig = v
			break
		}
	}
	title := n.Attrs["aria-label"]
	if title == "" {
		if tNode := findNode(n, func(v *dom.Node) bool { return v.Tag == "title" }); tNode != nil {
			title = NormWS(nodeText(tNode))
		}
	}
	named := title != ""
	if named && fig != nil {
		if fc := findNode(fig, func(v *dom.Node) bool { return v.Tag == "figcaption" }); fc != nil && strings.Contains(nodeText(fc), title) {
			named = false
		}
	}
	if len(axes) > 0 || (len(ticks) >= 3 && (title != "" || description != "" || ctrlChartClsRe.MatchString(cls(n)))) {
		var lines []string
		if named {
			lines = append(lines, title)
		}
		if description != "" {
			lines = append(lines, description)
		}
		if len(axes) > 0 {
			lines = append(lines, "Axes: "+strings.Join(axes, " / "))
		}
		if len(points) > 0 {
			prefix := ""
			if len(axes) > 0 {
				prefix = "Labels: "
			}
			lines = append(lines, prefix+strings.Join(points, ", "))
		}
		if fig != nil {
			legend := findNode(fig, func(q *dom.Node) bool {
				return q.Tag == "ul" && (q.Attrs["aria-label"] == "Series" || dataLegendRe.MatchString(cls(q)))
			})
			if legend != nil {
				var sParts []string
				for _, q := range kids(legend) {
					if t := NormWS(nodeText(q)); t != "" {
						sParts = append(sParts, t)
					}
				}
				if len(sParts) > 0 {
					lines = append(lines, "Series: "+strings.Join(sParts, ", "))
				}
			}
		}
		if len(lines) > 0 {
			summary := strings.Join(lines, "\n")
			return pair(blockWrap(summary), blockWrap(strings.ReplaceAll(escapeMD(summary), "\n", "  \n")))
		}
	}
	s := description
	if s == "" {
		s = strings.Join(labels, " ")
	}
	if s == "" && named {
		s = title
	}
	return pair(s, escapeMD(s))
}

func isListIcon(n *dom.Node) bool {
	a := n.Attrs
	if a["role"] != "" || a["aria-label"] != "" || n.Parent == nil {
		return false
	}
	if n.Parent.Tag != "li" && n.Parent.Attrs["role"] != "listitem" && !ctrlItemClsRe.MatchString(cls(n.Parent)) {
		return false
	}
	w, werr := strconv.ParseFloat(a["width"], 64)
	h, herr := strconv.ParseFloat(a["height"], 64)
	if werr != nil || herr != nil || w > 32 || h > 32 {
		return false
	}
	if findNode(n, func(q *dom.Node) bool { return q.Tag == "text" }) != nil {
		return false
	}
	if findNode(n, func(q *dom.Node) bool { return q.Tag == "desc" }) == nil {
		return false
	}
	return slices.ContainsFunc(kids(n.Parent), func(q *dom.Node) bool { return q != n })
}
