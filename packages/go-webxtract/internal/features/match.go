package features

import (
	"strings"
	"unicode/utf8"
)

// asciiLower 快速将字符串转为小写：纯 ASCII 且无大写字母时零分配直接返回。
func asciiLower(s string) string {
	hasUpper := false
	for i := 0; i < len(s); i++ {
		if s[i] >= 'A' && s[i] <= 'Z' {
			hasUpper = true
			break
		}
		if s[i] >= 0x80 {
			return strings.ToLower(s)
		}
	}
	if !hasUpper {
		return s
	}
	b := make([]byte, len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'A' && c <= 'Z' {
			c += 32
		}
		b[i] = c
	}
	return string(b)
}

func containsAny(low string, subs ...string) bool {
	for _, sub := range subs {
		if strings.Contains(low, sub) {
			return true
		}
	}
	return false
}

func isRootCandidateTag(tag string) bool {
	switch tag {
	case "#document", "main", "body", "div", "article", "section", "form", "td", "blockquote":
		return true
	}
	return false
}

func matchDepthComment(low string) bool {
	return containsAny(low, "comment", "reply", "replies", "discussion", "thread")
}

func matchDepthRecommend(low string) bool {
	return containsAny(low, "recommend", "related", "popular", "trending", "suggest", "newsletter", "widget", "social", "sidebar", "promo", "carousel", "breadcrumb")
}

func matchDepthByline(low string) bool {
	if containsAny(low, "byline", "author", "posted", "dateline", "timestamp") {
		return true
	}
	for i := 0; i+4 < len(low); i++ {
		if low[i:i+4] == "meta" {
			next := low[i+4]
			if next == '-' || next == '_' || next == ' ' {
				return true
			}
		}
	}
	return false
}

func matchDepthContent(low string) bool {
	if containsAny(low, "prose") {
		return true
	}
	return matchSepPair(low, "entry", "content") ||
		matchSepPair(low, "post", "body") ||
		matchSepPair(low, "post", "content") ||
		matchSepPair(low, "article", "body") ||
		matchSepPair(low, "article", "text") ||
		matchSepPair(low, "article", "content") ||
		matchSepPair(low, "rich", "text")
}

// matchSepPair 匹配 JS 正则 a.?b（a 与 b 之间可隔 0 或 1 个非换行字符）。
func matchSepPair(low, a, b string) bool {
	from := 0
	for {
		idx := strings.Index(low[from:], a)
		if idx < 0 {
			return false
		}
		after := from + idx + len(a)
		if strings.HasPrefix(low[after:], b) {
			return true
		}
		if after < len(low) {
			r, sz := utf8.DecodeRuneInString(low[after:])
			if r != '\n' && strings.HasPrefix(low[after+sz:], b) {
				return true
			}
		}
		from += idx + 1
	}
}

func matchDepthFigure(low string) bool {
	return containsAny(low, "figure", "caption", "photo", "credit", "image")
}

func matchDepthMenu(low string) bool {
	return containsAny(low, "menu", "nav", "share", "footer", "banner", "advert")
}

func matchRootContent(low string) bool {
	return containsAny(low, "content", "body", "text", "prose", "markdown")
}

func matchRootPost(low string) bool {
	return containsAny(low, "post", "article", "story", "entry", "document", "message")
}

func matchRootPrimary(low string) bool {
	return containsAny(low, "permalink", "primary", "detail")
}

func matchBodyEndPunct(s string) bool {
	if s == "" {
		return false
	}
	r, _ := utf8.DecodeLastRuneInString(s)
	return r == '.' || r == '!' || r == '?' || r == '”' || r == '’' || r == '"' || r == '。'
}

func matchBodyBoiler(s string) bool {
	if s == "" {
		return false
	}
	low := asciiLower(s)
	for _, p := range []string{"related", "recommended", "subscribe", "you may", "read more", "read next", "more from", "more like", "share", "leave a", "sign up"} {
		if strings.HasPrefix(low, p) {
			return true
		}
	}
	return matchWord(low, "reply") || matchWord(low, "replies")
}

func matchWord(s, word string) bool {
	from := 0
	for {
		idx := strings.Index(s[from:], word)
		if idx < 0 {
			return false
		}
		pos := from + idx
		end := pos + len(word)
		leftOK := pos == 0 || !isWordByte(s[pos-1])
		rightOK := end == len(s) || !isWordByte(s[end])
		if leftOK && rightOK {
			return true
		}
		from = pos + 1
	}
}

func isWordByte(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '_'
}

func matchMetaDateName(s string) bool {
	switch asciiLower(s) {
	case "date", "firstpublishedtime", "publish-time", "publish_time", "publishtime",
		"published-time", "published_time", "publishedtime", "pub-date", "pub_date",
		"pubdate", "published", "dc.date.published":
		return true
	}
	return false
}

func matchDateBlockHint(s string) bool {
	digits := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= '0' && c <= '9' {
			digits++
			if digits >= 4 {
				return true
			}
			continue
		}
		if c == '/' && digits >= 1 && i+3 < len(s) && s[i+1] >= '0' && s[i+1] <= '9' {
			j := i + 2
			if s[j] >= '0' && s[j] <= '9' {
				j++
			}
			if j+2 < len(s) && s[j] == '/' && s[j+1] >= '0' && s[j+1] <= '9' && s[j+2] >= '0' && s[j+2] <= '9' {
				return true
			}
		}
		digits = 0
	}
	return false
}

func isDigitsOnly(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func matchAuthorSocialKey(s string) bool {
	switch asciiLower(s) {
	case "fediverse:creator", "twitter:site", "byl", "byline", "dc.creator.name":
		return true
	}
	return false
}

func matchAuthorProfileHref(href string) bool {
	if href == "" {
		return false
	}
	low := asciiLower(href)
	if strings.Contains(low, "/@") {
		return true
	}
	return containsAny(low, "/author/", "/authors/", "/people/", "/contributor/", "/contributors/", "/profile/", "/writer/", "/writers/", "/user/", "/users/")
}

func matchAuthorURL(s string) bool {
	if len(s) == 0 {
		return false
	}
	if s[0] == '/' {
		return true
	}
	low := asciiLower(s)
	return strings.HasPrefix(low, "http:") || strings.HasPrefix(low, "https:")
}

func matchAuthorAvatarHint(s string) bool {
	if s == "" {
		return false
	}
	return containsAny(asciiLower(s), "avatar", "author", "profile")
}

func matchAuthorMetaKey(s string) bool {
	if s == "" {
		return false
	}
	low := asciiLower(s)
	if strings.HasPrefix(low, "creator") && (len(low) == 7 || !isWordByte(low[7])) {
		return true
	}
	from := 0
	for {
		idx := strings.Index(low[from:], "author")
		if idx < 0 {
			return false
		}
		pos := from + idx
		end := pos + 6
		leftOK := pos == 0 || low[pos-1] == ' ' || low[pos-1] == '\t' || low[pos-1] == ':'
		rightOK := end == len(low) || low[end] == ' ' || low[end] == '\t'
		if leftOK && rightOK {
			return true
		}
		from = pos + 1
	}
}

func matchAuthorRelMe(rel string) bool {
	if rel == "" {
		return false
	}
	return matchWord(asciiLower(rel), "me")
}

func matchAuthorPunct(s string) bool {
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '|', '@', '/', ':':
			return true
		}
	}
	return false
}

func matchAuthorEndPunct(s string) bool {
	if s == "" {
		return false
	}
	last := s[len(s)-1]
	return last == '.' || last == '!' || last == '?'
}
