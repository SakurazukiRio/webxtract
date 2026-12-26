// Package features 计算内嵌 GBDT 森林所需的精确 v10.4 特征向量，
// 与 research/v10/compile.mjs 编译后的槽位顺序严格对齐。
package features

import (
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

func cleanText(s string) string {
	if s == "" {
		return ""
	}
	need := false
	prevSpace := true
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

// Key 对候选字符串做身份归一化（NFKC + 小写字母数字分词），用于跨来源去重与匹配。
func Key(s string) string {
	if s == "" {
		return ""
	}
	isASCII := true
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			isASCII = false
			break
		}
	}
	var b strings.Builder
	b.Grow(len(s))
	if isASCII {
		space := false
		for i := 0; i < len(s); i++ {
			c := s[i]
			if c >= 'A' && c <= 'Z' {
				c += 32
			}
			if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') {
				if space && b.Len() > 0 {
					b.WriteByte(' ')
				}
				b.WriteByte(c)
				space = false
			} else if b.Len() > 0 {
				space = true
			}
		}
		return b.String()
	}

	cleaned := cleanText(s)
	if !norm.NFKC.IsNormalString(cleaned) {
		cleaned = norm.NFKC.String(cleaned)
	}
	normalized := strings.ToLower(cleaned)
	space := false
	for _, r := range normalized {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			if space && b.Len() > 0 {
				b.WriteByte(' ')
			}
			b.WriteRune(r)
			space = false
		} else if b.Len() > 0 {
			space = true
		}
	}
	return b.String()
}

func ratio(num, den int) float64 {
	if den == 0 {
		return float64(num)
	}
	return float64(num) / float64(den)
}

func b2f(v bool) float64 {
	if v {
		return 1
	}
	return 0
}

func equalKey(s, heading string) bool {
	if heading == "" {
		return Key(s) == ""
	}
	return Key(s) == heading
}
