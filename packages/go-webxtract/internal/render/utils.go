package render

import (
	neturl "net/url"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/SakurazukiRio/webxtract/packages/go-webxtract/internal/dom"
)

type textPair struct {
	plain string
	md    string
}

var (
	escMDNeedRe     = regexp.MustCompile(`[<>&\\*_\[\]` + "`" + `]`)
	escEmailRe      = regexp.MustCompile(`&lt;([\w.+-]+@[\w.-]+)&gt;`)
	escCharRe       = regexp.MustCompile(`([\\` + "`" + `*_[\]])`)
	spaceRunRe      = regexp.MustCompile(`[ \t]+`)
	trimLineWSRe    = regexp.MustCompile(`[ \t]*\n[ \t]*`)
	multiNLRe       = regexp.MustCompile(`\n{3,}`)
	fenceTickRe     = regexp.MustCompile("`+")
	codeLangAttrRe  = regexp.MustCompile(`(?:^|\s)(?:lang(?:uage)?-)([\w+#.-]+)`)
	codeHighlightRe = regexp.MustCompile(`\b(?:language-[\w-]+|highlight)\b`)
	codeLangWordRe  = regexp.MustCompile(`\blanguage-([\w+#.-]+)`)
	codeHighLangRe  = regexp.MustCompile(`\bhighlight\s+([\w+#.-]+)`)
	codeNoiseClsRe  = regexp.MustCompile(`(?i)(?:^|\s)(?:lineno\w*|code__header|hover-container|line-numbers?-rows|gutter|rouge-gutter|ln|lnt|hljs-ln-numbers)(?:\s|$)`)
	codeNoSelectRe  = regexp.MustCompile(`user-select:\s*none`)
	codeSelectClsRe = regexp.MustCompile(`select-none|text-primary-44`)
	digitsWSRe      = regexp.MustCompile(`^\s*\d+\s*$`)
	langValidRe     = regexp.MustCompile(`^[\w#+.-]{1,40}$`)
	langLeadLineRe  = regexp.MustCompile(`^\s*[\w+#.-]{1,24}\n`)
	codeTabLangRe   = regexp.MustCompile(`(?i)^(?:js|javascript|ts|typescript|json|css|java|c|cpp|csharp|go)$`)
	codeTabIndentRe = regexp.MustCompile(`(?m)^ *\t`)
	codeUnsafeTabRe = regexp.MustCompile("`|\\\\\\r?\\n|\"\"\"|[@R]\"")
	fenceStartRe    = regexp.MustCompile("^ *(`{3,})")
	listStartRe     = regexp.MustCompile(`^(?:\d+\.|[-+*]) `)
	urlUnsafeCtrlRe = regexp.MustCompile(`[\x00-\x1f\x7f]`)
	urlPercentRe    = regexp.MustCompile(`[\s()<>\\"]`)
	quoteLineOnlyRe = regexp.MustCompile(`^(?:> )+ *$`)
	mdDollarSpaceRe = regexp.MustCompile(`\$[^$\n]+\$`)
	normTrailSpRe   = regexp.MustCompile(` {3,}$`)
	normLeadSpRe    = regexp.MustCompile(`^( +)(\S)`)
	normQuoteSpRe   = regexp.MustCompile(` {2,}([”’])`)
	normWSCheckRe   = regexp.MustCompile(`[^\S ]|  `)
	wsSplitRe       = regexp.MustCompile(`\s+`)
)

func cls(n *dom.Node) string {
	if n == nil || n.Attrs == nil {
		return ""
	}
	return n.Attrs["class"]
}

func kids(n *dom.Node) []*dom.Node {
	if n == nil {
		return nil
	}
	out := make([]*dom.Node, 0, len(n.Children))
	for _, ch := range n.Children {
		if ch.Node != nil {
			out = append(out, ch.Node)
		}
	}
	return out
}

func findNode(n *dom.Node, pred func(*dom.Node) bool) *dom.Node {
	if n == nil {
		return nil
	}
	for _, c := range n.IterElements(nil) {
		if pred(c) {
			return c
		}
	}
	return nil
}

func nodeText(n *dom.Node) string {
	return nodeTextDepth(n, 0)
}

func nodeTextDepth(n *dom.Node, depth int) string {
	if n == nil || depth > 160 {
		return ""
	}
	var b strings.Builder
	var walk func(cur *dom.Node, d int)
	walk = func(cur *dom.Node, d int) {
		if d > 160 {
			return
		}
		for _, ch := range cur.Children {
			if ch.Node == nil {
				b.WriteString(ch.Text)
			} else {
				walk(ch.Node, d+1)
			}
		}
	}
	walk(n, depth)
	return b.String()
}

// NormWS 将连续空白折叠为单个空格并去除首尾空白（零正则快速路径）。
func NormWS(s string) string {
	if s == "" {
		return ""
	}
	// 快速路径检查是否需要折叠
	need := false
	prevSpace := true // 用于同时剔除前导空格
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == ' ' {
			if prevSpace {
				need = true
				break
			}
			prevSpace = true
			continue
		}
		if c == '\t' || c == '\n' || c == '\r' || c == '\f' || c == '\v' || c >= 0x80 {
			need = true
			break
		}
		prevSpace = false
	}
	if !need {
		if s[len(s)-1] == ' ' {
			return s[:len(s)-1]
		}
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	inWS := false
	for _, r := range s {
		if unicode.IsSpace(r) {
			if b.Len() > 0 {
				inWS = true
			}
			continue
		}
		if inWS {
			b.WriteByte(' ')
			inWS = false
		}
		b.WriteRune(r)
	}
	return b.String()
}

func escapeMD(s string) string {
	need := false
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '<', '>', '&', '\\', '`', '*', '_', '[', ']':
			need = true
		}
		if need {
			break
		}
	}
	if !need {
		return s
	}
	s = strings.ReplaceAll(s, "<", "&lt;")
	s = strings.ReplaceAll(s, ">", "&gt;")
	if strings.Contains(s, "@") {
		s = escEmailRe.ReplaceAllString(s, "<$1>")
	}
	return escCharRe.ReplaceAllString(s, `\$1`)
}

func blockWrap(s string) string {
	if s == "" {
		return ""
	}
	return "\n\n" + s + "\n\n"
}

func pair(plain, md string) textPair {
	return textPair{plain: plain, md: md}
}

func pairSame(s string) textPair {
	return textPair{plain: s, md: s}
}

func joinPairs(parts []textPair, sep string) textPair {
	if len(parts) == 0 {
		return textPair{}
	}
	if len(parts) == 1 {
		return parts[0]
	}
	var pb, mb strings.Builder
	pb.WriteString(parts[0].plain)
	mb.WriteString(parts[0].md)
	for i := 1; i < len(parts); i++ {
		pb.WriteString(sep)
		pb.WriteString(parts[i].plain)
		mb.WriteString(sep)
		mb.WriteString(parts[i].md)
	}
	return textPair{plain: pb.String(), md: mb.String()}
}

func cleanedPair(p textPair) textPair {
	plain := trimLineWSRe.ReplaceAllString(p.plain, "\n")
	plain = spaceRunRe.ReplaceAllString(plain, " ")
	plain = strings.TrimSpace(multiNLRe.ReplaceAllString(plain, "\n\n"))
	return textPair{plain: plain, md: normalizeMarkdown(p.md)}
}

// urlOf 对齐上游 document-utils.js urlOf()，仅放行 http/https（及 link=true 时的 mailto）。
func urlOf(raw, base string, allowMailto bool) string {
	s := strings.TrimSpace(urlUnsafeCtrlRe.ReplaceAllString(strings.TrimSpace(raw), ""))
	if s == "" {
		return ""
	}
	baseURL := base
	if baseURL == "" {
		baseURL = "https://relative.invalid/"
	}
	bu, err := neturl.Parse(baseURL)
	if err != nil {
		return ""
	}
	u, err := neturl.Parse(s)
	if err != nil {
		return ""
	}
	resolved := bu.ResolveReference(u)
	scheme := strings.ToLower(resolved.Scheme)
	if scheme != "http" && scheme != "https" && !(allowMailto && scheme == "mailto") {
		return ""
	}
	v := resolved.String()
	if base == "" && !strings.HasPrefix(strings.ToLower(s), "http://") && !strings.HasPrefix(strings.ToLower(s), "https://") && !strings.HasPrefix(s, "//") {
		v = s
	}
	return urlPercentRe.ReplaceAllStringFunc(v, func(ch string) string {
		const hex = "0123456789abcdef"
		b := ch[0]
		return "%" + string([]byte{hex[b>>4], hex[b&0x0f]})
	})
}

func delimiter(s string, minLen int) string {
	if minLen < 1 {
		minLen = 1
	}
	for _, m := range fenceTickRe.FindAllString(s, -1) {
		if len(m)+1 > minLen {
			minLen = len(m) + 1
		}
	}
	return strings.Repeat("`", minLen)
}

func fenced(nodes []*dom.Node, blocks *[]CodeBlock) textPair {
	if len(nodes) == 0 {
		return textPair{}
	}
	source := nodes[0]
	language := firstNonEmpty(source.Attrs["language"], source.Attrs["data-lang"], source.Attrs["data-language"])
	if language == "" {
		if m := codeLangAttrRe.FindStringSubmatch(cls(source)); m != nil {
			language = m[1]
		}
	}
	if language == "" && source.HasClass("lean") {
		language = "lean"
	}
	var highlighter *dom.Node
	for _, anc := range source.Ancestors() {
		if codeHighlightRe.MatchString(cls(anc)) {
			highlighter = anc
			break
		}
	}
	if language == "" && highlighter != nil {
		scope := highlighter
		for _, anc := range highlighter.Ancestors() {
			if codeLangWordRe.MatchString(cls(anc)) {
				scope = anc
				break
			}
		}
		if m := codeLangWordRe.FindStringSubmatch(cls(scope)); m != nil {
			language = m[1]
		} else if m := codeHighLangRe.FindStringSubmatch(cls(scope)); m != nil {
			language = m[1]
		}
	}

	var rawWalk func(c *dom.Node, d int) string
	rawWalk = func(c *dom.Node, d int) string {
		if c == nil || d > 160 {
			return ""
		}
		var b strings.Builder
		for _, ch := range c.Children {
			if ch.Node == nil {
				b.WriteString(ch.Text)
				continue
			}
			cn := ch.Node
			if cn.Tag == "br" {
				b.WriteByte('\n')
				continue
			}
			if cn.Tag == "script" || cn.Tag == "style" || cn.Tag == "button" || cn.Tag == "svg" ||
				codeNoiseClsRe.MatchString(cls(cn)) {
				continue
			}
			if (codeNoSelectRe.MatchString(cn.Attrs["style"]) || codeSelectClsRe.MatchString(cls(cn))) &&
				digitsWSRe.MatchString(nodeText(cn)) {
				continue
			}
			if language == "" {
				if v := cn.Attrs["data-lang"]; v != "" {
					language = v
				} else if m := codeLangAttrRe.FindStringSubmatch(cls(cn)); m != nil {
					language = m[1]
				}
			}
			s := rawWalk(cn, d+1)
			ccls := cls(cn)
			if cn.Tag == "tr" || strings.Contains(ccls, "ec-line") || strings.Contains(ccls, "flex-row") {
				b.WriteString(strings.TrimRight(s, " \t\r\n"))
				b.WriteByte('\n')
			} else {
				b.WriteString(s)
			}
		}
		return b.String()
	}

	var code string
	if len(nodes) == 1 {
		code = rawWalk(nodes[0], 0)
	} else {
		parts := make([]string, len(nodes))
		for i, n := range nodes {
			parts[i] = strings.TrimSuffix(rawWalk(n, 0), "\n")
		}
		code = strings.Join(parts, "\n")
	}
	code = strings.TrimPrefix(code, "\n")
	code = strings.TrimRight(code, "\n")
	if source.Tag == "table" {
		var nonEmpty []string
		for _, line := range strings.Split(code, "\n") {
			if strings.TrimSpace(line) != "" {
				nonEmpty = append(nonEmpty, line)
			}
		}
		code = strings.Join(nonEmpty, "\n")
	}
	if source.HasClass("js-file-line-container") {
		code = strings.TrimSpace(code)
	}
	if language == "plaintext" || strings.HasPrefix(language, "highlight-source-") {
		language = ""
	}
	if language == "" && langLeadLineRe.MatchString(code) && findNode(source, func(n *dom.Node) bool { return n.HasClass("cm-content") }) != nil {
		trimmed := strings.TrimLeftFunc(code, unicode.IsSpace)
		first, rest, _ := strings.Cut(trimmed, "\n")
		language = strings.ToLower(first)
		code = multiNLRe.ReplaceAllString(rest, "\n\n")
	}
	if language == "lean" {
		code = strings.TrimSpace(code)
	}
	if strings.TrimSpace(code) == "" {
		return textPair{}
	}
	if !langValidRe.MatchString(language) {
		language = ""
	}
	fence := delimiter(code, 3)
	*blocks = append(*blocks, CodeBlock{Language: language, Code: code})
	return pair(blockWrap(code), blockWrap(fence+language+"\n"+code+"\n"+fence))
}

func codePreview(md string, blocks []CodeBlock) string {
	if !strings.ContainsRune(md, '\t') {
		return md
	}
	cursor := 0
	var out strings.Builder
	changed := false
	for _, b := range blocks {
		if !codeTabLangRe.MatchString(b.Language) || !codeTabIndentRe.MatchString(b.Code) || codeUnsafeTabRe.MatchString(b.Code) {
			continue
		}
		fence := delimiter(b.Code, 3)
		prefix := fence + b.Language + "\n"
		needle := prefix + b.Code + "\n" + fence
		rel := strings.Index(md[cursor:], needle)
		if rel < 0 {
			continue
		}
		at := cursor + rel
		if at > 0 && md[at-1] != '\n' {
			continue
		}
		start := at + len(prefix)
		display := expandLeadingTabs(b.Code)
		out.WriteString(md[cursor:start])
		out.WriteString(display)
		cursor = start + len(b.Code)
		changed = true
	}
	if !changed {
		return md
	}
	out.WriteString(md[cursor:])
	return out.String()
}

func expandLeadingTabs(code string) string {
	lines := strings.Split(code, "\n")
	for i, line := range lines {
		j := 0
		for j < len(line) && (line[j] == ' ' || line[j] == '\t') {
			j++
		}
		if j == 0 || !strings.ContainsRune(line[:j], '\t') {
			continue
		}
		col := 0
		for _, ch := range line[:j] {
			if ch == '\t' {
				col += 4 - (col % 4)
			} else {
				col++
			}
		}
		lines[i] = strings.Repeat(" ", col) + line[j:]
	}
	return strings.Join(lines, "\n")
}

// normalizeMarkdown 对齐上游 document-utils.js normalizeMarkdown()：
// 折叠块间多余空行，同时保护围栏代码块与 $$ 数学块内部格式不被篡改。
func normalizeMarkdown(markdown string) string {
	mathMode := false
	fenceLen := 0
	blank := false
	var lines []string
	for _, line := range strings.Split(strings.TrimSpace(markdown), "\n") {
		marker := fenceStartRe.FindStringSubmatch(line)
		if fenceLen > 0 {
			lines = append(lines, line)
			if marker != nil && len(marker[1]) >= fenceLen && strings.TrimSpace(line) == marker[1] {
				fenceLen = 0
			}
			continue
		}
		if marker != nil {
			if blank && marker[0] == marker[1] && len(lines) >= 2 && listStartRe.MatchString(lines[len(lines)-2]) {
				lines = lines[:len(lines)-1]
			}
			fenceLen = len(marker[1])
		}
		if line == "$$" {
			if !mathMode && blank && len(lines) >= 2 && lines[len(lines)-2] == "$$" {
				lines[len(lines)-1] = " "
			}
			lines = append(lines, line)
			blank = false
			mathMode = !mathMode
			continue
		}
		if mathMode {
			lines = append(lines, line)
			continue
		}
		if len(line) == 2 && line == "  " &&
			((len(lines) > 0 && strings.HasSuffix(lines[len(lines)-1], "  ")) ||
				(blank && len(lines) >= 2 && strings.HasSuffix(lines[len(lines)-2], "|"))) {
			if len(lines) == 0 || lines[len(lines)-1] != "  " {
				lines = append(lines, line)
			}
			continue
		}
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			if !blank {
				lines = append(lines, "")
			}
			blank = true
			continue
		}
		if quoteLineOnlyRe.MatchString(line) {
			lines = append(lines, line)
			blank = false
			continue
		}
		if !startsWithSpace(line) && !strings.HasSuffix(line, " ") && !strings.Contains(line, " ,") && !strings.Contains(line, " .") && !strings.Contains(line, "  ”") && !strings.Contains(line, "  ’") {
			lines = append(lines, line)
			blank = false
			continue
		}
		s := collapsePunctSpace(line)
		s = normQuoteSpRe.ReplaceAllString(s, " $1")
		s = normTrailSpRe.ReplaceAllString(s, "")
		if strings.HasSuffix(s, " ") && !strings.HasSuffix(s, "  ") {
			s = s[:len(s)-1]
		}
		s = normLeadSpRe.ReplaceAllString(s, "$2")
		lines = append(lines, s)
		blank = false
	}
	return strings.Join(lines, "\n")
}

func collapsePunctSpace(line string) string {
	// 保护 $...$ 数学区间，避免把公式内的空格误删
	if !strings.ContainsRune(line, '$') {
		return stripSpaceBeforePunct(line)
	}
	var out strings.Builder
	cur := 0
	for _, loc := range mdDollarSpaceRe.FindAllStringIndex(line, -1) {
		out.WriteString(stripSpaceBeforePunct(line[cur:loc[0]]))
		out.WriteString(line[loc[0]:loc[1]])
		cur = loc[1]
	}
	out.WriteString(stripSpaceBeforePunct(line[cur:]))
	return out.String()
}

func stripSpaceBeforePunct(s string) string {
	if !strings.Contains(s, " ,") && !strings.Contains(s, " .") {
		return s
	}
	var b strings.Builder
	i := 0
	for i < len(s) {
		if s[i] == ' ' && (i == 0 || (s[i-1] != ':' && s[i-1] != '$')) {
			j := i
			for j < len(s) && s[j] == ' ' {
				j++
			}
			if j < len(s) && (s[j] == ',' || s[j] == '.') {
				b.WriteByte(s[j])
				i = j + 1
				continue
			}
			b.WriteString(s[i:j])
			i = j
			continue
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

func startsWithSpace(s string) bool {
	if s == "" {
		return false
	}
	r, _ := utf8.DecodeRuneInString(s)
	return unicode.IsSpace(r)
}
