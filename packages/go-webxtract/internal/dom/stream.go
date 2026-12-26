package dom

import (
	"regexp"
	"slices"
	"strings"
)

var (
	streamSlotIDRe = regexp.MustCompile(`^[BP]:\w+$`)
	streamCallRe   = regexp.MustCompile(`(?:^|;)\$R(?:C\("(B:\w+)","(S:\w+)"|S\("(S:\w+)","(P:\w+)")\);?\s*$`)
)

type streamSpan struct {
	id    string
	open  int // 起始标签 '<' 的字节偏移
	start int // 内容起点的字节偏移（template 为 '<'，div[hidden] 为 '>' 之后）
	close int // 结束标签 '<' 的字节偏移
	end   int // 结束标签 '>' 之后的字节偏移
	used  bool
	src   *streamSpan
}

// RestoreSections 对齐上游 src/stream.js：在绝不执行页面脚本的前提下，
// 将 React/Next.js 流式水合输出中位于隐藏 <div hidden id="S:..."> 的内容
// 静态回填到前序对应的 <template id="B:..."> / <template id="P:..."> 占位槽位中。
func RestoreSections(html string, pairs map[string]string) string {
	if len(pairs) == 0 || html == "" {
		return html
	}

	segments := make(map[string]*streamSpan)
	slots := make(map[string]*streamSpan)
	type stackItem struct {
		tag  string
		span *streamSpan
	}
	var stack []stackItem

	i := 0
	n := len(html)
	for i < n {
		lt := strings.IndexByte(html[i:], '<')
		if lt < 0 {
			break
		}
		open := i + lt
		if open+1 >= n {
			break
		}
		// 跳过 HTML 注释
		if strings.HasPrefix(html[open:], "<!--") {
			if end := strings.Index(html[open+4:], "-->"); end >= 0 {
				i = open + 4 + end + 3
				continue
			}
			break
		}
		// 跳过声明 / PI
		if html[open+1] == '!' || html[open+1] == '?' {
			gt := strings.IndexByte(html[open+1:], '>')
			if gt < 0 {
				break
			}
			i = open + 1 + gt + 1
			continue
		}

		gt := findTagEnd(html, open+1)
		if gt < 0 {
			break
		}
		tagBody := html[open+1 : gt]
		end := gt + 1
		i = end

		if len(tagBody) == 0 {
			continue
		}
		isClose := tagBody[0] == '/'
		if isClose {
			tagBody = tagBody[1:]
		}
		tagName, rest := splitTagName(tagBody)
		if tagName == "" {
			continue
		}

		if isClose {
			// 从栈顶匹配最近的同名标签（跳过隐式闭合的无关标签）
			matchIdx := -1
			for k := len(stack) - 1; k >= 0; k-- {
				if stack[k].tag == tagName {
					matchIdx = k
					break
				}
			}
			if matchIdx < 0 {
				continue
			}
			// 仅当闭合的是栈顶（非隐式闭合）时记录 span
			if matchIdx == len(stack)-1 {
				item := stack[matchIdx]
				stack = stack[:matchIdx]
				if item.span != nil {
					item.span.close = open
					item.span.end = end
					if tagName == "template" {
						slots[item.span.id] = item.span
					} else {
						segments[item.span.id] = item.span
					}
				}
			} else {
				stack = stack[:matchIdx]
			}
			continue
		}

		// 跳过 <script>/<style> 原始文本内容，防止内部字符干扰标签栈
		if tagName == "script" || tagName == "style" {
			closeIdx := findRawTagClose(html, end, tagName)
			if closeIdx >= 0 {
				i = closeIdx
			}
			continue
		}

		// 跳过空元素与自闭合标签，不压栈
		if voidStreamTags[tagName] || strings.HasSuffix(strings.TrimSpace(rest), "/") {
			continue
		}

		var sp *streamSpan
		if tagName == "template" || tagName == "div" {
			id, hasEmptyHidden := parseStreamAttrs(rest)
			if tagName == "template" && streamSlotIDRe.MatchString(id) {
				sp = &streamSpan{id: id, open: open, start: open}
			} else if tagName == "div" && hasEmptyHidden {
				if _, ok := pairs[id]; ok {
					sp = &streamSpan{id: id, open: open, start: end}
				}
			}
		}
		stack = append(stack, stackItem{tag: tagName, span: sp})
	}

	var changes []*streamSpan
	for srcID, dstID := range pairs {
		src := segments[srcID]
		dst := slots[dstID]
		if src == nil || dst == nil || dst.end > src.open || dst.used {
			continue
		}
		dst.used = true
		dstCopy := *dst
		dstCopy.src = src
		changes = append(changes, &dstCopy, src)
	}
	if len(changes) == 0 {
		return html
	}
	slices.SortFunc(changes, func(a, b *streamSpan) int {
		return a.open - b.open
	})

	var renderRange func(start, end int) string
	renderRange = func(start, end int) string {
		var b strings.Builder
		cur := start
		for _, e := range changes {
			if e.open < cur || e.end > end {
				continue
			}
			b.WriteString(html[cur:e.open])
			if e.src != nil && !e.src.used {
				e.src.used = true
				b.WriteString(renderRange(e.src.start, e.src.close))
			}
			cur = e.end
		}
		b.WriteString(html[cur:end])
		return b.String()
	}
	return renderRange(0, len(html))
}

var voidStreamTags = map[string]bool{
	"area": true, "base": true, "br": true, "col": true, "embed": true,
	"hr": true, "img": true, "input": true, "link": true, "meta": true,
	"param": true, "source": true, "track": true, "wbr": true,
}

func findTagEnd(s string, from int) int {
	var quote byte
	for i := from; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if c == quote {
				quote = 0
			}
			continue
		}
		if c == '"' || c == '\'' {
			quote = c
		} else if c == '>' {
			return i
		}
	}
	return -1
}

func splitTagName(body string) (name, rest string) {
	i := 0
	for i < len(body) && (body[i] == ' ' || body[i] == '\t' || body[i] == '\n' || body[i] == '\r' || body[i] == '\f') {
		i++
	}
	start := i
	for i < len(body) && body[i] != ' ' && body[i] != '\t' && body[i] != '\n' && body[i] != '\r' && body[i] != '\f' && body[i] != '/' {
		i++
	}
	if i == start {
		return "", ""
	}
	return strings.ToLower(body[start:i]), body[i:]
}

func parseStreamAttrs(rest string) (id string, hasEmptyHidden bool) {
	i := 0
	n := len(rest)
	for i < n {
		for i < n && (rest[i] == ' ' || rest[i] == '\t' || rest[i] == '\n' || rest[i] == '\r' || rest[i] == '\f') {
			i++
		}
		if i >= n || rest[i] == '/' {
			break
		}
		kStart := i
		for i < n && rest[i] != '=' && rest[i] != ' ' && rest[i] != '\t' && rest[i] != '\n' && rest[i] != '\r' && rest[i] != '\f' && rest[i] != '/' {
			i++
		}
		key := strings.ToLower(rest[kStart:i])
		for i < n && (rest[i] == ' ' || rest[i] == '\t' || rest[i] == '\n' || rest[i] == '\r' || rest[i] == '\f') {
			i++
		}
		val := ""
		if i < n && rest[i] == '=' {
			i++
			for i < n && (rest[i] == ' ' || rest[i] == '\t' || rest[i] == '\n' || rest[i] == '\r' || rest[i] == '\f') {
				i++
			}
			if i < n && (rest[i] == '"' || rest[i] == '\'') {
				q := rest[i]
				i++
				vStart := i
				for i < n && rest[i] != q {
					i++
				}
				val = rest[vStart:i]
				if i < n {
					i++
				}
			} else {
				vStart := i
				for i < n && rest[i] != ' ' && rest[i] != '\t' && rest[i] != '\n' && rest[i] != '\r' && rest[i] != '\f' {
					i++
				}
				val = rest[vStart:i]
			}
		}
		if key == "id" {
			id = val
		} else if key == "hidden" && val == "" {
			hasEmptyHidden = true
		}
	}
	return id, hasEmptyHidden
}

func findRawTagClose(s string, from int, tag string) int {
	var re *regexp.Regexp
	if tag == "script" {
		re = closeScriptRe
	} else {
		re = closeStyleRe
	}
	loc := re.FindStringIndex(s[from:])
	if loc == nil {
		return -1
	}
	return from + loc[1]
}
