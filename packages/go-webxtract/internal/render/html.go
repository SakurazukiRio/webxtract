package render

import (
	"fmt"
	"html"
	"regexp"
	"strconv"
	"strings"
)

type semanticRecord struct {
	source  string
	table   *tableRecord
	diagram string
}

var (
	htmlATXHeadRe   = regexp.MustCompile(`^(#{1,6})\s+(.*)$`)
	htmlFenceOpenRe = regexp.MustCompile("^(`{3,})([^`]*)$")
	htmlHRRe        = regexp.MustCompile(`^(?:---+|\*\*\*+|___+)$`)
	htmlOLItemRe    = regexp.MustCompile(`^(\d+)\.\s+(.*)$`)
	htmlULItemRe    = regexp.MustCompile(`^[-+*]\s+(.*)$`)
	htmlCodeLangRe  = regexp.MustCompile(`^[\w+#.-]{1,40}$`)
	htmlNoteRefRe   = regexp.MustCompile(`^\[\^(\d{1,8})\]`)
	htmlSafeTagRe   = regexp.MustCompile(`(?i)^</?(?:br|sub|sup)>$`)
	htmlTableSepRe  = regexp.MustCompile(`^\|?(?:\s*:?-+:?\s*\|)+\s*:?-+:?\s*\|?$`)
)

func escapeHTMLText(s string) string {
	s = strings.ReplaceAll(s, "&", "&amp;")
	s = strings.ReplaceAll(s, "<", "&lt;")
	return strings.ReplaceAll(s, ">", "&gt;")
}

func escapeHTMLAttr(s string) string {
	return strings.ReplaceAll(escapeHTMLText(s), `"`, "&quot;")
}

// documentHtml 对齐上游 src/document-html.js：
// 将受信任度视同外部输入的 Markdown 渲染为受限安全 HTML 片段，
// 支持语义表格/SVG 图表回填、Math 保留 span 以及文末脚注列表。
func documentHtml(body string, notes []Footnote, media []Embed, base string, records []semanticRecord) string {
	embeds := make(map[string]bool, len(media))
	for _, m := range media {
		embeds[m.Src] = true
	}
	res := renderHTMLFragment(body, base, embeds, records)
	if len(notes) > 0 {
		var b strings.Builder
		b.WriteString(res)
		b.WriteString(`<section class="footnotes"><ol>`)
		for _, note := range notes {
			b.WriteString(fmt.Sprintf(`<li id="fn-%d">%s</li>`, note.Number, renderHTMLFragment(note.Markdown, base, embeds, nil)))
		}
		b.WriteString(`</ol></section>`)
		return b.String()
	}
	return res
}

func renderHTMLFragment(source, base string, embeds map[string]bool, records []semanticRecord) string {
	if strings.TrimSpace(source) == "" {
		return ""
	}
	blocks := make(map[string]string)
	if len(records) > 0 {
		marker := "<!--wx-block-"
		for strings.Contains(source, marker) {
			marker += "_"
		}
		var out strings.Builder
		cursor := 0
		for _, rec := range records {
			if rec.source == "" {
				continue
			}
			rel := strings.Index(source[cursor:], rec.source)
			if rel < 0 {
				continue
			}
			at := cursor + rel
			if at > 0 && source[at-1] != '\n' {
				continue
			}
			key := fmt.Sprintf("%s%d-->", marker, len(blocks))
			if rec.diagram != "" {
				blocks[key] = rec.diagram
			} else if rec.table != nil {
				blocks[key] = tableMarkup(rec.table, func(md string) string {
					return renderInlineHTML(md, base, embeds)
				})
			}
			out.WriteString(source[cursor:at])
			out.WriteString(key)
			cursor = at + len(rec.source)
		}
		out.WriteString(source[cursor:])
		source = out.String()
	}
	return strings.TrimSpace(renderBlockMD(source, base, embeds, blocks))
}

func renderBlockMD(source, base string, embeds map[string]bool, semantic map[string]string) string {
	lines := strings.Split(strings.ReplaceAll(source, "\r\n", "\n"), "\n")
	var out strings.Builder
	i := 0
	for i < len(lines) {
		line := lines[i]
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			i++
			continue
		}
		// 语义占位块（完整表格 / 静态 SVG 图表）
		if htmlBlock, ok := semantic[trimmed]; ok {
			out.WriteString(htmlBlock)
			out.WriteByte('\n')
			i++
			continue
		}
		// 独立 $$ 块级数学公式
		if trimmed == "$$" {
			j := i + 1
			for j < len(lines) && strings.TrimSpace(lines[j]) != "$$" {
				j++
			}
			if j < len(lines) {
				rawMath := strings.Join(lines[i:j+1], "\n")
				out.WriteString(`<p><span class="math">` + escapeHTMLText(rawMath) + `</span></p>` + "\n")
				i = j + 1
				continue
			}
		}
		// 围栏代码块
		if fm := htmlFenceOpenRe.FindStringSubmatch(line); fm != nil {
			fence := fm[1]
			lang := strings.TrimSpace(fm[2])
			j := i + 1
			var codeLines []string
			for j < len(lines) {
				if strings.TrimSpace(lines[j]) == fence || (strings.HasPrefix(strings.TrimSpace(lines[j]), fence) && len(strings.TrimSpace(lines[j])) >= len(fence) && strings.Trim(strings.TrimSpace(lines[j]), "`") == "") {
					break
				}
				codeLines = append(codeLines, lines[j])
				j++
			}
			attr := ""
			if htmlCodeLangRe.MatchString(lang) {
				attr = ` class="language-` + lang + `"`
			}
			out.WriteString("<pre><code" + attr + ">" + escapeHTMLText(strings.Join(codeLines, "\n")) + "</code></pre>\n")
			if j < len(lines) {
				i = j + 1
			} else {
				i = j
			}
			continue
		}
		// 水平分割线
		if htmlHRRe.MatchString(trimmed) {
			out.WriteString("<hr>\n")
			i++
			continue
		}
		// ATX 标题
		if hm := htmlATXHeadRe.FindStringSubmatch(trimmed); hm != nil {
			lvl := len(hm[1])
			out.WriteString(fmt.Sprintf("<h%d>%s</h%d>\n", lvl, renderInlineHTML(strings.TrimSpace(hm[2]), base, embeds), lvl))
			i++
			continue
		}
		// 引用块
		if strings.HasPrefix(trimmed, ">") {
			var qLines []string
			for i < len(lines) {
				t := strings.TrimSpace(lines[i])
				if !strings.HasPrefix(t, ">") {
					break
				}
				qLines = append(qLines, strings.TrimPrefix(strings.TrimPrefix(t, ">"), " "))
				i++
			}
			out.WriteString("<blockquote>" + renderBlockMD(strings.Join(qLines, "\n"), base, embeds, semantic) + "</blockquote>\n")
			continue
		}
		// GFM 管道表格（未被 semantic 替换时的兜底）
		if strings.ContainsRune(trimmed, '|') && i+1 < len(lines) && htmlTableSepRe.MatchString(strings.TrimSpace(lines[i+1])) {
			headerCells := splitPipeRow(trimmed)
			i += 2
			var bodyRows [][]string
			for i < len(lines) {
				rt := strings.TrimSpace(lines[i])
				if rt == "" || !strings.ContainsRune(rt, '|') {
					break
				}
				bodyRows = append(bodyRows, splitPipeRow(rt))
				i++
			}
			out.WriteString("<table><thead><tr>")
			for _, c := range headerCells {
				out.WriteString("<th>" + renderInlineHTML(c, base, embeds) + "</th>")
			}
			out.WriteString("</tr></thead>")
			if len(bodyRows) > 0 {
				out.WriteString("<tbody>")
				for _, r := range bodyRows {
					out.WriteString("<tr>")
					for _, c := range r {
						out.WriteString("<td>" + renderInlineHTML(c, base, embeds) + "</td>")
					}
					out.WriteString("</tr>")
				}
				out.WriteString("</tbody>")
			}
			out.WriteString("</table>\n")
			continue
		}
		// 无序/有序列表
		if htmlULItemRe.MatchString(trimmed) || htmlOLItemRe.MatchString(trimmed) {
			isOL := htmlOLItemRe.MatchString(trimmed)
			tag := "ul"
			startAttr := ""
			if isOL {
				tag = "ol"
				if m := htmlOLItemRe.FindStringSubmatch(trimmed); m != nil && m[1] != "1" {
					if n, err := strconv.Atoi(m[1]); err == nil && n > 0 {
						startAttr = fmt.Sprintf(` start="%d"`, n)
					}
				}
			}
			out.WriteString("<" + tag + startAttr + ">")
			for i < len(lines) {
				lt := strings.TrimSpace(lines[i])
				if lt == "" {
					break
				}
				var itemText string
				if isOL {
					m := htmlOLItemRe.FindStringSubmatch(lt)
					if m == nil {
						break
					}
					itemText = m[2]
				} else {
					m := htmlULItemRe.FindStringSubmatch(lt)
					if m == nil {
						break
					}
					itemText = m[1]
				}
				i++
				for i < len(lines) && (strings.HasPrefix(lines[i], "\t") || strings.HasPrefix(lines[i], "  ")) {
					cont := strings.TrimSpace(lines[i])
					if cont == "" {
						break
					}
					itemText += "\n" + cont
					i++
				}
				out.WriteString("<li>" + renderInlineHTML(itemText, base, embeds) + "</li>")
			}
			out.WriteString("</" + tag + ">\n")
			continue
		}
		// 普通段落（支持段落内的语义块切分）
		var pLines []string
		for i < len(lines) {
			lt := lines[i]
			t := strings.TrimSpace(lt)
			if t == "" || semantic[t] != "" || htmlFenceOpenRe.MatchString(lt) || htmlATXHeadRe.MatchString(t) ||
				htmlHRRe.MatchString(t) || strings.HasPrefix(t, ">") || htmlULItemRe.MatchString(t) || htmlOLItemRe.MatchString(t) || t == "$$" {
				break
			}
			pLines = append(pLines, lt)
			i++
		}
		if len(pLines) > 0 {
			joined := strings.Join(pLines, "\n")
			out.WriteString("<p>" + renderInlineHTML(joined, base, embeds) + "</p>\n")
		}
	}
	return out.String()
}

func splitPipeRow(line string) []string {
	s := strings.TrimPrefix(strings.TrimSuffix(line, "|"), "|")
	var cells []string
	var cur strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) && s[i+1] == '|' {
			cur.WriteByte('|')
			i++
			continue
		}
		if s[i] == '|' {
			cells = append(cells, strings.TrimSpace(cur.String()))
			cur.Reset()
			continue
		}
		cur.WriteByte(s[i])
	}
	cells = append(cells, strings.TrimSpace(cur.String()))
	return cells
}

// renderInlineHTML 将单段 Markdown 内联语法转换为安全的 HTML 片段。
func renderInlineHTML(src, base string, embeds map[string]bool) string {
	if src == "" {
		return ""
	}
	var out strings.Builder
	i := 0
	n := len(src)
	for i < n {
		// 硬换行（两个空格 + \n）
		if src[i] == ' ' && i+2 < n && src[i+1] == ' ' && src[i+2] == '\n' {
			out.WriteString("<br>")
			i += 3
			continue
		}
		if src[i] == '\n' {
			out.WriteByte('\n')
			i++
			continue
		}
		// 反斜杠转义
		if src[i] == '\\' && i+1 < n {
			next := src[i+1]
			if strings.ContainsRune("\\`*_{}[]()#+-.!|<>~", rune(next)) {
				out.WriteString(escapeHTMLText(string(next)))
				i += 2
				continue
			}
		}
		// 行内代码
		if src[i] == '`' {
			ticks := 0
			for i+ticks < n && src[i+ticks] == '`' {
				ticks++
			}
			delim := src[i : i+ticks]
			if end := strings.Index(src[i+ticks:], delim); end >= 0 {
				code := src[i+ticks : i+ticks+end]
				out.WriteString("<code>" + escapeHTMLText(code) + "</code>")
				i += ticks + end + ticks
				continue
			}
		}
		// TeX 数学公式保护（显式扫描避免 RE2 重复次数上限 1000）
		if src[i] == '$' {
			if strings.HasPrefix(src[i:], "$$\n") {
				if end := strings.Index(src[i+3:], "\n$$"); end >= 1 && end <= 65536 {
					rawMath := src[i : i+3+end+3]
					out.WriteString(`<span class="math">` + escapeHTMLText(rawMath) + `</span>`)
					i += len(rawMath)
					continue
				}
			}
			if i+1 < n && src[i+1] != '$' && src[i+1] != ' ' && src[i+1] != '\t' && src[i+1] != '\n' && src[i+1] != '\r' {
				if end := strings.IndexByte(src[i+1:], '$'); end >= 1 && end <= 8192 {
					rawEnd := i + 1 + end + 1
					if !strings.ContainsRune(src[i+1:i+1+end], '\n') && (rawEnd >= n || src[rawEnd] < '0' || src[rawEnd] > '9') {
						out.WriteString(`<span class="math">` + escapeHTMLText(src[i:rawEnd]) + `</span>`)
						i = rawEnd
						continue
					}
				}
			}
		}
		// 脚注引用 [^n]
		if src[i] == '[' && i+1 < n && src[i+1] == '^' {
			if m := htmlNoteRefRe.FindStringSubmatch(src[i:]); m != nil {
				out.WriteString(fmt.Sprintf(`<sup><a href="#fn-%s">%s</a></sup>`, m[1], m[1]))
				i += len(m[0])
				continue
			}
		}
		// 图片 ![alt](src)
		if src[i] == '!' && i+1 < n && src[i+1] == '[' {
			if alt, dest, title, end, ok := parseMDLink(src, i+1); ok {
				href := urlOf(dest, base, false)
				if href != "" && embeds[href] {
					out.WriteString(`<a href="` + escapeHTMLAttr(href) + `" aria-label="Open embedded media">▶</a>`)
				} else if href != "" {
					titleAttr := ""
					if title != "" {
						titleAttr = ` title="` + escapeHTMLAttr(title) + `"`
					}
					out.WriteString(`<img src="` + escapeHTMLAttr(href) + `" alt="` + escapeHTMLAttr(html.UnescapeString(alt)) + `"` + titleAttr + `>`)
				} else {
					out.WriteString(escapeHTMLText(alt))
				}
				i = end
				continue
			}
		}
		// 链接 [label](href "title")
		if src[i] == '[' {
			if label, dest, title, end, ok := parseMDLink(src, i); ok {
				linkBase := base
				if strings.HasPrefix(dest, "#") {
					linkBase = ""
				}
				href := urlOf(dest, linkBase, true)
				inner := renderInlineHTML(label, base, embeds)
				if href != "" {
					titleAttr := ""
					if title != "" {
						titleAttr = ` title="` + escapeHTMLAttr(title) + `"`
					}
					out.WriteString(`<a href="` + escapeHTMLAttr(href) + `"` + titleAttr + `>` + inner + `</a>`)
				} else {
					out.WriteString("<a>" + inner + "</a>")
				}
				i = end
				continue
			}
		}
		// 白名单内联 HTML 标签 (<br>, <sub>, <sup>)
		if src[i] == '<' {
			if gt := strings.IndexByte(src[i:], '>'); gt >= 0 && gt <= 8 {
				tagStr := src[i : i+gt+1]
				if htmlSafeTagRe.MatchString(tagStr) {
					out.WriteString(strings.ToLower(tagStr))
					i += gt + 1
					continue
				}
			}
		}
		// 加粗 **...**
		if strings.HasPrefix(src[i:], "**") {
			if end := strings.Index(src[i+2:], "**"); end > 0 {
				out.WriteString("<strong>" + renderInlineHTML(src[i+2:i+2+end], base, embeds) + "</strong>")
				i += end + 4
				continue
			}
		}
		// 删除线 ~~...~~
		if strings.HasPrefix(src[i:], "~~") {
			if end := strings.Index(src[i+2:], "~~"); end > 0 {
				out.WriteString("<del>" + renderInlineHTML(src[i+2:i+2+end], base, embeds) + "</del>")
				i += end + 4
				continue
			}
		}
		// 斜体 *...*
		if src[i] == '*' && i+1 < n && src[i+1] != ' ' {
			if end := strings.IndexByte(src[i+1:], '*'); end > 0 && src[i+end] != ' ' {
				out.WriteString("<em>" + renderInlineHTML(src[i+1:i+1+end], base, embeds) + "</em>")
				i += end + 2
				continue
			}
		}
		out.WriteString(escapeHTMLText(string(src[i])))
		i++
	}
	return out.String()
}

func parseMDLink(s string, start int) (label, dest, title string, end int, ok bool) {
	if start >= len(s) || s[start] != '[' {
		return "", "", "", 0, false
	}
	depth := 0
	closeBr := -1
	for j := start; j < len(s); j++ {
		if s[j] == '\\' && j+1 < len(s) {
			j++
			continue
		}
		if s[j] == '[' {
			depth++
		} else if s[j] == ']' {
			depth--
			if depth == 0 {
				closeBr = j
				break
			}
		}
	}
	if closeBr < 0 || closeBr+1 >= len(s) || s[closeBr+1] != '(' {
		return "", "", "", 0, false
	}
	label = s[start+1 : closeBr]
	pStart := closeBr + 2
	pDepth := 1
	closeP := -1
	for j := pStart; j < len(s); j++ {
		if s[j] == '\\' && j+1 < len(s) {
			j++
			continue
		}
		if s[j] == '(' {
			pDepth++
		} else if s[j] == ')' {
			pDepth--
			if pDepth == 0 {
				closeP = j
				break
			}
		}
	}
	if closeP < 0 {
		return "", "", "", 0, false
	}
	raw := strings.TrimSpace(s[pStart:closeP])
	if sp := strings.IndexAny(raw, " \t"); sp > 0 {
		dest = strings.TrimSpace(raw[:sp])
		tPart := strings.TrimSpace(raw[sp+1:])
		if len(tPart) >= 2 && tPart[0] == '"' && tPart[len(tPart)-1] == '"' {
			title = tPart[1 : len(tPart)-1]
		}
	} else {
		dest = raw
	}
	dest = strings.ReplaceAll(strings.ReplaceAll(dest, `\(`, "("), `\)`, ")")
	return label, dest, title, closeP + 1, true
}
