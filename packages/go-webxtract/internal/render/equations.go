package render

import (
	neturl "net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"

	"github.com/SakurazukiRio/webxtract/packages/go-webxtract/internal/dom"
)

var mathSymbolMap = map[rune]string{
	'α': "alpha", 'β': "beta", 'γ': "gamma", 'δ': "delta", 'ε': "epsilon",
	'ζ': "zeta", 'η': "eta", 'θ': "theta", 'ι': "iota", 'κ': "kappa",
	'λ': "lambda", 'μ': "mu", 'ν': "nu", 'ξ': "xi", 'π': "pi",
	'ρ': "rho", 'σ': "sigma", 'τ': "tau", 'υ': "upsilon", 'φ': "phi",
	'χ': "chi", 'ψ': "psi", 'ω': "omega",
	'Γ': "Gamma", 'Δ': "Delta", 'Θ': "Theta", 'Λ': "Lambda", 'Ξ': "Xi",
	'Π': "Pi", 'Σ': "Sigma", 'Υ': "Upsilon", 'Φ': "Phi", 'Ψ': "Psi", 'Ω': "Omega",
	'∑': "sum", '∏': "prod", '∫': "int", '∞': "infty", '∂': "partial", '∇': "nabla",
	'×': "times", '⋅': "cdot", '·': "cdot", '≠': "neq", '≤': "leq", '≥': "geq",
	'±': "pm", '→': "rightarrow", '∈': "in", '∀': "forall", '∃': "exists",
	'≈': "approx", '…': "ldots", '⋯': "hdots", 'ϕ': "phi", '∓': "mp", '√': "sqrt",
}

var mathFenceNamed = map[string]string{
	"{": `\{`, "}": `\}`, "⟨": `\langle `, "⟩": `\rangle `,
	"⌈": `\lceil `, "⌉": `\rceil `, "⌊": `\lfloor `, "⌋": `\rfloor `,
	"‖": `\Vert `, "": ".",
}

var (
	mjxCodeRe       = regexp.MustCompile(`mjx-c([A-Fa-f\d]+)`)
	mathPositionalR = regexp.MustCompile(`^(?:mfrac|mroot|msub|msup|msubsup|munder|mover|munderover|mtr|mlabeledtr|mfenced)$`)
	mathInlineTagRe = regexp.MustCompile(`^(?:mi|mn|mo)$`)
	mathWSRe        = regexp.MustCompile(`[ \t\r\n]+`)
	mathDotRe       = regexp.MustCompile(`˙|\x{0307}`)
	mathLabelParen  = regexp.MustCompile(`\\text\{([()])\}`)
	mathCmdSpaceRe  = regexp.MustCompile(`(\\[a-zA-Z]+) ([_^])`)
	mathDisplayStyR = regexp.MustCompile(`^\{\\displaystyle\s+([\s\S]*)\}$`)
	mathAltTexRe    = regexp.MustCompile(`(?i)\\[a-z]+(?:\b|\{)`)
	mathDisplayClsR = regexp.MustCompile(`math-(?:display|block)|katex-display|aligncenter`)
	mathLatexClsRe  = regexp.MustCompile(`(?i)(?:^|\s)latex(?:\s|$)`)
	mathLatexSrcRe  = regexp.MustCompile(`(?:latex\.php|[?&]latex=)`)
	mathImgSrcRe    = regexp.MustCompile(`codecogs|/formula/|cht=tx`)
	mathContainerR  = regexp.MustCompile(`(?:^|\s)(?:katex|katex-display|mwe-math-element)(?:\s|$)`)
	mathLiteralTagR = regexp.MustCompile(`(?i)</?[a-z][^>]*>`)
	mathTextWSCheck = regexp.MustCompile(`  |[\t\n\r\f\x{00a0}]`)
	mathTextWSRun   = regexp.MustCompile(`[ \t\n\r\f\x{00a0}]+`)
	mathNumPrefixRe = regexp.MustCompile(`^\d[\d,.]*\s+`)
)

func mathSymbol(r rune) string {
	if cmd, ok := mathSymbolMap[r]; ok {
		return `\` + cmd + " "
	}
	switch r {
	case '(', '[':
		return `\left` + string(r)
	case ')', ']':
		return `\right` + string(r)
	case '−':
		return "-"
	}
	if r >= 0x2061 && r <= 0x2064 {
		return " "
	}
	return string(r)
}

func mathFence(side, val string) (string, bool) {
	mark := strings.TrimSpace(val)
	if len(mark) == 1 && (mark[0] == '(' || mark[0] == ')' || mark[0] == '[' || mark[0] == ']' || mark[0] == '|' || mark[0] == '.') {
		return side + mark, true
	}
	if mapped, ok := mathFenceNamed[mark]; ok {
		return side + mapped, true
	}
	return "", false
}

func fencedMath(parts []string, attrs map[string]string) string {
	open := "("
	if v, ok := attrs["open"]; ok {
		open = v
	}
	closeD := ")"
	if v, ok := attrs["close"]; ok {
		closeD = v
	}
	left, lok := mathFence(`\left`, open)
	right, rok := mathFence(`\right`, closeD)
	sepStr := ","
	if v, ok := attrs["separators"]; ok {
		sepStr = v
	}
	seps := []rune(strings.ReplaceAll(strings.ReplaceAll(sepStr, " ", ""), "\t", ""))
	var body strings.Builder
	for i, v := range parts {
		if i > 0 && len(seps) > 0 {
			idx := i - 1
			if idx >= len(seps) {
				idx = len(seps) - 1
			}
			body.WriteString(strings.TrimRight(mathSymbol(seps[idx]), " "))
			body.WriteByte(' ')
		} else if i > 0 {
			body.WriteByte(' ')
		}
		body.WriteString(v)
	}
	if lok && rok {
		return left + body.String() + right
	}
	return open + body.String() + closeD
}

func mathTextToTeX(s string) string {
	trimmed := strings.TrimSpace(s)
	var b strings.Builder
	for _, r := range trimmed {
		if _, ok := mathSymbolMap[r]; ok {
			b.WriteString(mathSymbol(r))
		} else {
			for _, nr := range norm.NFKC.String(string(r)) {
				b.WriteString(mathSymbol(nr))
			}
		}
	}
	return b.String()
}

func mathNodeToTeX(n *dom.Node, d int) string {
	if n == nil || d > 120 {
		return ""
	}
	tag := strings.TrimPrefix(n.Tag, "mjx-")
	a := n.Attrs
	if tag == "c" {
		if m := mjxCodeRe.FindStringSubmatch(cls(n)); m != nil {
			if code, err := strconv.ParseInt(m[1], 16, 32); err == nil && code > 0 && code <= utf8.MaxRune {
				return mathTextToTeX(string(rune(code)))
			}
		}
		return ""
	}
	if tag == "mtext" {
		lit := strings.Trim(mathWSRe.ReplaceAllString(nodeText(n), " "), " ")
		if lit == "" {
			return ""
		}
		return `\text{` + lit + "}"
	}
	if tag == "annotation" || tag == "annotation-xml" || tag == "mspace" || n.Tag == "mjx-surd" {
		return ""
	}
	if n.Tag == "mjx-munderover" && len(n.Children) > 0 && n.Children[0].Node != nil && n.Children[0].Node.Tag == "mjx-over" {
		for _, ch := range n.Children {
			if ch.Node != nil && ch.Node.Tag == "mjx-box" {
				return mathNodeToTeX(ch.Node, d+1) + "^{" + mathNodeToTeX(n.Children[0].Node, d+1) + "}"
			}
		}
	}
	if n.Tag == "mjx-msubsup" && len(n.Children) > 0 && n.Children[0].Node != nil {
		for _, ch := range n.Children {
			if ch.Node != nil && ch.Node.Tag == "mjx-script" {
				var scripts []*dom.Node
				for _, sc := range ch.Node.Children {
					if sc.Node != nil && sc.Node.Tag != "mjx-spacer" {
						scripts = append(scripts, sc.Node)
					}
				}
				if len(scripts) == 2 {
					return mathNodeToTeX(n.Children[0].Node, d+1) + "_{" + mathNodeToTeX(scripts[1], d+1) + "}^{" + mathNodeToTeX(scripts[0], d+1) + "}"
				}
				break
			}
		}
	}
	children := n.Children
	if n.Tag == "mjx-mfrac" && len(n.Children) > 0 && n.Children[0].Node != nil && n.Children[0].Node.Tag == "mjx-frac" {
		children = n.Children[0].Node.Children
	}
	positional := mathPositionalR.MatchString(n.Tag)
	var parts []string
	for _, ch := range children {
		var val string
		if ch.Node == nil {
			val = mathTextToTeX(ch.Text)
		} else {
			val = mathNodeToTeX(ch.Node, d+1)
		}
		if val != "" || (positional && ch.Node != nil) {
			parts = append(parts, val)
		}
	}
	at := func(i int) string {
		if i < len(parts) {
			return parts[i]
		}
		return ""
	}
	x, y, z := at(0), at(1), at(2)
	sep := " "
	if mathInlineTagRe.MatchString(tag) {
		sep = ""
	}
	s := strings.Join(parts, sep)
	switch tag {
	case "mfenced":
		return fencedMath(parts, a)
	case "mrow":
		if len(parts) == 3 && x == "|" && z == "|" && strings.HasPrefix(y, `\begin{aligned}`) && strings.HasSuffix(y, `\end{aligned}`) {
			inner := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(y, `\begin{aligned}`), `\end{aligned}`))
			return `\begin{vmatrix} ` + inner + ` \end{vmatrix}`
		}
		return s
	case "mfrac":
		cmd := `\frac`
		if a["linethickness"] == "0" {
			cmd = `\genfrac{}{}{0pt}{}`
		}
		return cmd + "{" + x + "}{" + y + "}"
	case "msqrt":
		return `\sqrt{` + s + "}"
	case "mroot":
		return `\sqrt[` + y + "]{" + x + "}"
	case "msub", "munder":
		return x + "_{" + y + "}"
	case "msup":
		return x + "^{" + y + "}"
	case "msubsup", "munderover":
		out := x
		if y != "" {
			out += "_{" + y + "}"
		}
		if z != "" {
			out += "^{" + z + "}"
		}
		return out
	case "mover":
		return `\overset{` + mathDotRe.ReplaceAllString(strings.TrimSpace(y), `\cdot`) + "}{" + x + "}"
	case "mlabeledtr":
		lbl := strings.ReplaceAll(mathLabelParen.ReplaceAllString(x, "$1"), "⋆", `\star`)
		return strings.Join(parts[1:], " ") + " " + lbl
	case "mtable":
		if len(parts) == 1 {
			for _, ch := range n.Children {
				if ch.Node != nil && ch.Node.Tag == "mlabeledtr" {
					return x
				}
			}
		}
		return `\begin{aligned}` + strings.Join(parts, ` \\ `) + `\end{aligned}`
	case "mtr":
		return strings.Join(parts, " & ")
	case "mi":
		if a["mathvariant"] == "bold" {
			return `\mathbf{` + s + "}"
		}
	}
	return s
}

func imageFormula(a map[string]string) string {
	if mathAltTexRe.MatchString(a["alt"]) {
		return a["alt"]
	}
	base, _ := neturl.Parse("https://localhost/")
	u, err := neturl.Parse(a["src"])
	if err != nil {
		return ""
	}
	resolved := base.ResolveReference(u)
	var s string
	if strings.HasSuffix(strings.ToLower(resolved.Hostname()), "codecogs.com") {
		s = resolved.RawQuery
	} else if resolved.Query().Get("cht") == "tx" {
		s = resolved.Query().Get("chl")
	} else if _, after, ok := strings.Cut(resolved.Path, "/formula/"); ok {
		s = after
	}
	if s == "" {
		return ""
	}
	dec, err := neturl.QueryUnescape(s)
	if err != nil {
		return s
	}
	return dec
}

// extractEquation 对齐上游 src/equations.js equation()：
// 优先使用作者提供的 LaTeX 源，仅在缺失时将 MathML/MathJax 转为 TeX。
func extractEquation(n *dom.Node) *Equation {
	a := n.Attrs
	t := n.Tag
	c := cls(n)
	source := firstNonEmpty(a["data-math"], a["data-tex"], a["data-latex"])
	if source == "" && strings.Contains(c, "hurmet-tex") {
		source = a["data-entry"]
	}
	converted := false
	display := a["display"] == "block" || a["display"] == "true" || mathDisplayClsR.MatchString(c)
	if source == "" {
		if t == "img" && mathLatexClsRe.MatchString(c) && a["alt"] != "" && mathLatexSrcRe.MatchString(a["src"]) {
			source = a["alt"]
		} else if t == "img" && (strings.ContainsRune(a["alt"], '\\') || mathImgSrcRe.MatchString(a["src"])) {
			source = imageFormula(a)
		} else if t == "script" && strings.HasPrefix(strings.ToLower(a["type"]), "math/tex") {
			source = nodeText(n)
			display = strings.Contains(strings.ToLower(a["type"]), "display")
		} else if t == "math" || t == "mjx-container" || mathContainerR.MatchString(c) {
			var m *dom.Node
			if t == "math" {
				m = n
			} else {
				m = findNode(n, func(q *dom.Node) bool { return q.Tag == "math" })
			}
			ann := findNode(n, func(q *dom.Node) bool {
				return q.Tag == "annotation" && strings.Contains(strings.ToLower(q.Attrs["encoding"]), "tex")
			})
			if m != nil && m.Attrs["display"] == "block" && !strings.Contains(c, "mwe-math-element") {
				display = true
			}
			if m != nil {
				source = strings.TrimSpace(m.Attrs["alttext"])
			}
			if source == "" && ann != nil {
				source = strings.TrimSpace(nodeText(ann))
			}
			if source == "" {
				target := m
				if target == nil {
					target = findNode(n, func(q *dom.Node) bool { return q.Tag == "mjx-math" })
				}
				if target != nil {
					source = mathNodeToTeX(target, 0)
					converted = true
				}
			}
		}
	}
	if source != "" && strings.Contains(c, "hurmet-tex") &&
		findNode(n, func(v *dom.Node) bool { return v.Tag == "math" && v.Attrs["display"] == "block" }) != nil {
		display = true
	}
	if source == "" {
		return nil
	}
	if strings.Contains(c, "hurmet-tex") {
		source = strings.ReplaceAll(source, "\r\n", "\n")
		var parts []string
		for _, line := range strings.Split(source, "\n") {
			parts = append(parts, strings.TrimSpace(line))
		}
		source = strings.Join(parts, " ")
	}
	if t == "mjx-container" && converted {
		source = mathWSRe.ReplaceAllString(source, " ")
		source = strings.ReplaceAll(source, " }", "}")
		source = strings.ReplaceAll(source, `\left( `, `\left(`)
		source = strings.ReplaceAll(source, ` \right)`, `\right)`)
		source = mathCmdSpaceRe.ReplaceAllString(source, "$1$2")
	}
	if converted {
		source = strings.ReplaceAll(source, "\u00a0", " ")
	}
	latex := strings.TrimSpace(source)
	if m := mathDisplayStyR.FindStringSubmatch(latex); m != nil {
		latex = m[1]
	}
	if latex == "" {
		return nil
	}
	return &Equation{Latex: latex, Display: display}
}

func mathMarkdown(eq Equation) string {
	if mathLiteralTagR.MatchString(eq.Latex) {
		fence := delimiter(eq.Latex, 3)
		return blockWrap(fence + "\n" + eq.Latex + "\n" + fence)
	}
	if eq.Display {
		return blockWrap("$$\n" + eq.Latex + "\n$$")
	}
	return "$" + eq.Latex + "$"
}

// mathText 对齐上游 src/equations.js mathText()：
// 在普通文本节点中识别 $$...$$、\[...\]、\(...\) 与 $...$ 公式，绝不触碰代码块。
// 因 Go RE2 不支持负向环视，采用显式扫描确保行为严格一致。
func mathText(raw string, equations *[]Equation) textPair {
	s := raw
	if mathTextWSCheck.MatchString(raw) {
		s = mathTextWSRun.ReplaceAllString(raw, " ")
	}
	if !strings.ContainsRune(s, '$') && !strings.ContainsRune(s, '\\') {
		return pair(s, escapeMD(s))
	}
	var md strings.Builder
	start := 0
	i := 0
	n := len(s)
	for i < n {
		// $$...$$
		if s[i] == '$' && i+1 < n && s[i+1] == '$' {
			end := strings.IndexByte(s[i+2:], '$')
			if end >= 1 && end <= 8192 && i+2+end+1 < n && s[i+2+end+1] == '$' {
				inner := s[i+2 : i+2+end]
				latex := strings.TrimSpace(inner)
				full := s[i : i+2+end+2]
				i = i + 2 + end + 2
				if latex == "" {
					continue
				}
				display := strings.TrimSpace(s) == full
				eq := Equation{Latex: latex, Display: display}
				*equations = append(*equations, eq)
				md.WriteString(escapeMD(s[start : i-len(full)]))
				md.WriteString(mathMarkdown(eq))
				start = i
				continue
			}
		}
		// \[...\]
		if s[i] == '\\' && i+1 < n && s[i+1] == '[' {
			end := strings.Index(s[i+2:], `\]`)
			if end >= 1 && end <= 8192 && !strings.ContainsRune(s[i+2:i+2+end], ']') {
				inner := s[i+2 : i+2+end]
				latex := strings.TrimSpace(inner)
				fullEnd := i + 2 + end + 2
				if latex != "" {
					eq := Equation{Latex: latex, Display: true}
					*equations = append(*equations, eq)
					md.WriteString(escapeMD(s[start:i]))
					md.WriteString(mathMarkdown(eq))
					start = fullEnd
					i = fullEnd
					continue
				}
			}
		}
		// \(...\)
		if s[i] == '\\' && i+1 < n && s[i+1] == '(' {
			end := strings.Index(s[i+2:], `\)`)
			if end >= 1 && end <= 2048 {
				inner := s[i+2 : i+2+end]
				latex := strings.TrimSpace(inner)
				fullEnd := i + 2 + end + 2
				if latex != "" {
					eq := Equation{Latex: latex, Display: false}
					*equations = append(*equations, eq)
					md.WriteString(escapeMD(s[start:i]))
					md.WriteString(mathMarkdown(eq))
					start = fullEnd
					i = fullEnd
					continue
				}
			}
		}
		// (?<![\\$])\$(?![\s$])([^$]{1,1024}?)\$(?!\d)
		if s[i] == '$' && (i == 0 || (s[i-1] != '\\' && s[i-1] != '$')) && i+1 < n {
			nr, _ := utf8.DecodeRuneInString(s[i+1:])
			if nr != '$' && nr != ' ' && nr != '\t' && nr != '\n' && nr != '\r' && nr != '\f' {
				end := strings.IndexByte(s[i+1:], '$')
				if end >= 1 && end <= 1024 {
					fullEnd := i + 1 + end + 1
					if fullEnd >= n || s[fullEnd] < '0' || s[fullEnd] > '9' {
						rawInner := s[i+1 : i+1+end]
						latex := strings.TrimSpace(rawInner)
						if latex != "" && !mathNumPrefixRe.MatchString(latex) && !endsWithSpace(rawInner) {
							eq := Equation{Latex: latex, Display: false}
							*equations = append(*equations, eq)
							md.WriteString(escapeMD(s[start:i]))
							md.WriteString(mathMarkdown(eq))
							start = fullEnd
							i = fullEnd
							continue
						}
					}
				}
			}
		}
		i++
	}
	md.WriteString(escapeMD(s[start:]))
	return pair(s, md.String())
}

func endsWithSpace(s string) bool {
	if s == "" {
		return false
	}
	c := s[len(s)-1]
	return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f'
}
