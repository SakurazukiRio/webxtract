package render

import (
	"regexp"
	"slices"
	"strings"

	"github.com/SakurazukiRio/webxtract/packages/go-webxtract/internal/dom"
	"github.com/SakurazukiRio/webxtract/packages/go-webxtract/internal/meta"
)

var (
	bylinePrefixRe  = regexp.MustCompile(`(?i)^(?:(?:page|article|written|posted) )?by\s+`)
	bylineSepTrimRe = regexp.MustCompile(`^[ ,.|·-]+`)
	bylineDateLblRe = regexp.MustCompile(`(?i)^(?:[\w.-]+\.[a-z]{2,}\.?\s+)?(?:last\s+)?(?:published|updated)(?: on)?[: ]+`)
)

// creditLine 对齐上游 src/document-byline.js creditLine()：
// 仅移除紧随主标题之后、结构紧凑且与模型识别出的单一作者+日期完全冗余的署名行。
func creditLine(heading *dom.Node, publishedAt string, authors []string, published string) *dom.Node {
	if heading == nil || heading.Parent == nil || publishedAt == "" || len(authors) != 1 {
		return nil
	}
	row := heading.Parent.Children
	pos := -1
	for i, ch := range row {
		if ch.Node == heading {
			pos = i + 1
			break
		}
	}
	if pos < 0 {
		return nil
	}
	for pos < len(row) && row[pos].Node == nil && strings.TrimSpace(row[pos].Text) == "" {
		pos++
	}
	if pos >= len(row) || row[pos].Node == nil {
		return nil
	}
	line := row[pos].Node
	ks := kids(line)
	if line.Tag != "p" || len(ks) != 1 || ks[0].Tag != "small" {
		return nil
	}
	label := NormWS(nodeText(line))
	if len([]rune(label)) > 180 || label != NormWS(nodeText(ks[0])) {
		return nil
	}
	author := authors[0]
	body := bylinePrefixRe.ReplaceAllString(label, "")
	if label == body || !strings.HasPrefix(body, author) {
		return nil
	}
	rest := bylineSepTrimRe.ReplaceAllString(body[len(author):], "")
	dateStr := bylineDateLblRe.ReplaceAllString(rest, "")
	dm := meta.ParseDateString(dateStr, false)
	pm := meta.ParseDateString(published, false)
	if dm != nil && dm.ISO == publishedAt && !dm.IsAmbiguous && dm.RawMatch == dateStr && pm != nil && pm.ISO == publishedAt {
		return line
	}
	return nil
}

// authorPortraits 对齐上游 src/document-byline.js authorPortraits()：
// 识别作者署名卡片中 alt="" 的头像 URL，避免在文末作者简介中重复渲染。
func authorPortraits(all []*dom.Node, authors []string) map[string]bool {
	portraits := make(map[string]bool)
	if len(authors) == 0 {
		return portraits
	}
	for _, n := range all {
		if n.Tag != "img" || n.Parent == nil {
			continue
		}
		alt, hasAlt := n.Attrs["alt"]
		src := n.Attrs["src"]
		if !hasAlt || alt != "" || src == "" || strings.HasPrefix(strings.ToLower(src), "data:") {
			continue
		}
		parent := n.Parent
		switch parent.Tag {
		case "div", "span", "header", "a":
		default:
			continue
		}
		if len(parent.Children) > 10 {
			continue
		}
		for _, v := range kids(parent) {
			if v.Tag == "img" {
				continue
			}
			matched := slices.ContainsFunc(v.Children, func(ch dom.Child) bool {
				return ch.Node == nil && slices.Contains(authors, NormWS(ch.Text))
			})
			if matched && len([]rune(NormWS(nodeText(v)))) <= 120 {
				portraits[src] = true
				break
			}
		}
	}
	return portraits
}
