package dom

import (
	"regexp"
	"strings"
)

var (
	pruneTagRe         = regexp.MustCompile(`(?i)<(?:!--|(/?)(script|style|svg|nav|footer|noscript|form|aside)\b(?:[^>"'<]|"[^"]*"|'[^']*')*>)`)
	closeScriptRe      = regexp.MustCompile(`(?i)</script[\t\n\f\r ]*>`)
	closeStyleRe       = regexp.MustCompile(`(?i)</style[\t\n\f\r ]*>`)
	ldJSONRe           = regexp.MustCompile(`(?i)ld\+json`)
	mathTexRe          = regexp.MustCompile(`(?i)math/tex`)
	publishTimeAttrRe  = regexp.MustCompile(`id=["']publish_time["']`)
	wechatCreateTimeRe = regexp.MustCompile(`\bcreate_time\s*:\s*['"](\d{4}-\d{2}-\d{2}(?:\s+\d{2}:\d{2}(?::\d{2})?)?)['"]`)
	wechatCTRe         = regexp.MustCompile(`\bvar\s+ct\s*=\s*["'](\d{10})["']`)
	articleMainOpenRe  = regexp.MustCompile(`(?i)<(?:article|main)\b`)
	pOpenRe            = regexp.MustCompile(`(?i)<p\b`)
	formInteractiveRe  = regexp.MustCompile(`(?i)<(?:button|textarea|select)\b`)
	formInputRe        = regexp.MustCompile(`(?i)<input\b[^>]*>`)
	hiddenInputTypeRe  = regexp.MustCompile(`(?i)\btype\s*=\s*["']?hidden\b`)
	footerKeepRe       = regexp.MustCompile(`(?i)author|byline|ld\+json`)
	asideSkipOpenRe    = regexp.MustCompile(`(?i)^<aside\b[^>]*\b(?:widget|post-aside|footer-text-wrap)\b`)
	footnoteHintRe     = regexp.MustCompile(`(?i)foot(?:note|def)`)
	noscriptBlockRe    = regexp.MustCompile(`(?is)<noscript\b[^>]*>(.*?)</noscript\s*>`)
	noscriptScriptRe   = regexp.MustCompile(`(?is)<script\b[^>]*>.*?</script\s*>`)
	svgKeepRe          = regexp.MustCompile(`(?i)(?:<(?:text|desc)\b|<svg\b[^>]*\baria-label=[^>]*\brole=["'](?:img|graphics-symbol)["']|<svg\b[^>]*\brole=["'](?:img|graphics-symbol)["'][^>]*\baria-label=)`)
)

// TrimPage 跳过完整的辅助噪声区块（script、style、nav、footer 等），
// 同时保留 JSON-LD 结构化脚本以及富提取模式下所需的数学公式/脚注等节点。
// 遇到畸形 HTML 时原样返回，交由 HTML 解析器容错恢复。
func TrimPage(s string, preserve bool) string {
	hasWechatMeta := strings.Contains(s, "rich_media_content") && publishTimeAttrRe.MatchString(s)
	scriptDate := ""
	var pairs map[string]string
	pairsDisabled := false
	hasNoscriptArt := false

	var out strings.Builder
	out.Grow(len(s))
	pos := 0
	searchFrom := 0
	activeTag := ""
	level := 0
	begin := 0

	for searchFrom < len(s) {
		loc := pruneTagRe.FindStringSubmatchIndex(s[searchFrom:])
		if loc == nil {
			break
		}
		mStart := searchFrom + loc[0]
		mEnd := searchFrom + loc[1]
		isClosing := loc[2] >= 0 && loc[3] > loc[2]
		tag := ""
		if loc[4] >= 0 && loc[5] > loc[4] {
			tag = strings.ToLower(s[searchFrom+loc[4] : searchFrom+loc[5]])
		}
		openTag := s[mStart:mEnd]

		if tag == "" || tag == "script" || tag == "style" {
			if isClosing {
				searchFrom = mEnd
				continue
			}
			var closeIdx []int
			switch tag {
			case "script":
				closeIdx = closeScriptRe.FindStringIndex(s[mEnd:])
			case "style":
				closeIdx = closeStyleRe.FindStringIndex(s[mEnd:])
			default:
				idx := strings.Index(s[mEnd:], "-->")
				if idx >= 0 {
					closeIdx = []int{idx, idx + 3}
				}
			}
			if closeIdx == nil {
				return s
			}
			bodyEnd := mEnd + closeIdx[0]
			afterClose := mEnd + closeIdx[1]

			if tag == "script" && activeTag == "" && !ldJSONRe.MatchString(openTag) {
				if !pairsDisabled && bodyEnd > mEnd {
					tailStart := max(mEnd, bodyEnd-128)
					tail := s[tailStart:bodyEnd]
					if strings.Contains(tail, "$R") {
						if call := streamCallRe.FindStringSubmatch(tail); call != nil {
							if pairs == nil {
								pairs = make(map[string]string)
							}
							srcID := call[2]
							if srcID == "" {
								srcID = call[3]
							}
							dstID := call[1]
							if dstID == "" {
								dstID = call[4]
							}
							pairs[srcID] = dstID
							if len(pairs) > 64 {
								pairs = nil
								pairsDisabled = true
							}
						}
					}
				}
				if hasWechatMeta && scriptDate == "" && bodyEnd > mEnd {
					body := s[mEnd:bodyEnd]
					if strings.Contains(body, "create_time") || strings.Contains(body, "ct") {
						if dm := wechatCreateTimeRe.FindStringSubmatch(body); dm != nil {
							scriptDate = dm[1]
						} else if dm := wechatCTRe.FindStringSubmatch(body); dm != nil {
							scriptDate = dm[1]
						}
					}
				}
			}

			searchFrom = afterClose
			keep := tag == "script" && (ldJSONRe.MatchString(openTag) || (preserve && mathTexRe.MatchString(openTag)))
			if activeTag == "" && !keep {
				out.WriteString(s[pos:mStart])
				pos = afterClose
			}
			continue
		}

		if activeTag == "" {
			if isClosing || strings.HasSuffix(openTag, "/>") {
				searchFrom = mEnd
				continue
			}
			activeTag = tag
			level = 1
			begin = mStart
			out.WriteString(s[pos:mStart])
			searchFrom = mEnd
			continue
		}

		if tag == activeTag {
			if !isClosing {
				level++
			} else {
				level--
				if level == 0 {
					section := s[begin:mEnd]
					if shouldKeepTrimmedSection(activeTag, section, preserve) {
						if activeTag == "noscript" && articleMainOpenRe.MatchString(section) {
							hasNoscriptArt = true
						}
						out.WriteString(section)
					} else {
						out.WriteByte(' ')
					}
					activeTag = ""
					pos = mEnd
				}
			}
		}
		searchFrom = mEnd
	}

	if activeTag != "" {
		return s
	}
	out.WriteString(s[pos:])
	if scriptDate != "" {
		out.WriteString(`<meta name="pubdate" content="`)
		out.WriteString(scriptDate)
		out.WriteString(`">`)
	}
	page := out.String()
	if hasNoscriptArt {
		page = unwrapNoscriptArticles(page)
	}
	if len(pairs) > 0 {
		return RestoreSections(page, pairs)
	}
	return page
}

// unwrapNoscriptArticles 仅在主页面缺少正文段落（典型如 CSR/SEO 兜底壳页面）时，
// 将包含 <article>/<main> 与多个 <p> 的 <noscript> 子树解包为可见 DOM。
func unwrapNoscriptArticles(page string) string {
	outside := noscriptBlockRe.ReplaceAllString(page, "")
	if len(pOpenRe.FindAllStringIndex(outside, 3)) >= 2 {
		return page
	}
	return noscriptBlockRe.ReplaceAllStringFunc(page, func(full string) string {
		m := noscriptBlockRe.FindStringSubmatch(full)
		if len(m) < 2 {
			return full
		}
		inner := m[1]
		if !articleMainOpenRe.MatchString(inner) || len(inner) < 200 || len(pOpenRe.FindAllStringIndex(inner, 2)) < 2 {
			return full
		}
		return noscriptScriptRe.ReplaceAllString(inner, "")
	})
}

func shouldKeepTrimmedSection(tag, section string, preserve bool) bool {
	if articleMainOpenRe.MatchString(section) {
		return true
	}
	if tag == "form" && (len(section) > 12000 || (pOpenRe.MatchString(section) && !hasVisibleFormControl(section))) {
		return true
	}
	if preserve {
		switch tag {
		case "noscript":
			return true
		case "aside":
			if !asideSkipOpenRe.MatchString(section) || footnoteHintRe.MatchString(section) {
				return true
			}
		case "svg":
			if svgKeepRe.MatchString(section) {
				return true
			}
		case "footer":
			if footnoteHintRe.MatchString(section) {
				return true
			}
		}
	}
	return tag == "footer" && footerKeepRe.MatchString(section)
}

func hasVisibleFormControl(section string) bool {
	if formInteractiveRe.MatchString(section) {
		return true
	}
	for _, inp := range formInputRe.FindAllString(section, -1) {
		if !hiddenInputTypeRe.MatchString(inp) {
			return true
		}
	}
	return false
}
