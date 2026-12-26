// Package meta 实现多语言日期解析、标题去站名以及 HTML/JSON-LD 结构化元数据提取。
package meta

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	MinYear    = 1990
	MaxYear    = 2035
	minEpochS  = 631_152_000
	maxEpochS  = 2_082_758_399
	minEpochMs = minEpochS * 1000
	maxEpochMs = maxEpochS*1000 + 999
)

// DateMention 表示从文本中识别出的单个日期出现位置及其上下文线索。
type DateMention struct {
	ISO             string
	RawMatch        string
	FormatKind      string
	HasPublishedCue bool
	HasUpdatedCue   bool
	HasReadingTime  bool
	IsPressDateline bool
	IsAmbiguous     bool
	Start           int
	End             int
}

var monthMap = map[string]int{
	"january": 1, "jan": 1, "february": 2, "feb": 2, "march": 3, "mar": 3,
	"april": 4, "apr": 4, "may": 5, "june": 6, "jun": 6, "july": 7, "jul": 7,
	"august": 8, "aug": 8, "september": 9, "sept": 9, "sep": 9,
	"october": 10, "oct": 10, "november": 11, "nov": 11, "december": 12, "dec": 12,
	"janvier": 1, "janv": 1, "février": 2, "fevrier": 2, "févr": 2, "fevr": 2, "fév": 2, "fev": 2,
	"mars": 3, "avril": 4, "avr": 4, "mai": 5, "juin": 6, "juillet": 7, "juil": 7,
	"août": 8, "aout": 8, "septembre": 9, "octobre": 10, "novembre": 11,
	"décembre": 12, "decembre": 12, "déc": 12,
	"januar": 1, "jänner": 1, "februar": 2, "märz": 3, "maerz": 3, "mrz": 3,
	"juni": 6, "juli": 7, "oktober": 10, "okt": 10, "dezember": 12, "dez": 12,
	"enero": 1, "ene": 1, "febrero": 2, "marzo": 3, "abril": 4, "mayo": 5,
	"junio": 6, "julio": 7, "agosto": 8, "septiembre": 9, "setiembre": 9,
	"octubre": 10, "noviembre": 11, "diciembre": 12, "dic": 12,
	"січня": 1, "лютого": 2, "березня": 3, "квітня": 4, "травня": 5, "червня": 6,
	"липня": 7, "серпня": 8, "вересня": 9, "жовтня": 10, "листопада": 11, "грудня": 12,
	"января": 1, "февраля": 2, "марта": 3, "апреля": 4, "мая": 5, "июня": 6,
	"июля": 7, "августа": 8, "сентября": 9, "октября": 10, "ноября": 11, "декабря": 12,
}

var (
	monthAlt         string
	monthYearRe      *regexp.Regexp
	monthFirstRe     *regexp.Regexp
	dayFirstRe       *regexp.Regexp
	yearFirstTextRe  *regexp.Regexp
	isoDateTimeRe    = regexp.MustCompile(`(?i)(199\d|20[0-3]\d)-(\d{1,2})-(\d{1,2})(?:[T\s]+|-)(\d{1,2}:\d{2})(?::\d{2}(?:\.\d+)?)?(?:\s*(?:Z|[+-]\d{2}:?\d{2}|GMT|UTC))?`)
	isoDateRe        = regexp.MustCompile(`(199\d|20[0-3]\d)([- /])(\d{1,2})([- /])(\d{1,2})`)
	dotYMDRe         = regexp.MustCompile(`(199\d|20[0-3]\d)\.(\d{1,2})\.(\d{1,2})`)
	dotDMYRe         = regexp.MustCompile(`(\d{1,2})\.(\d{1,2})\.(199\d|20[0-3]\d)`)
	frenchLeDMYRe    = regexp.MustCompile(`(?i)\ble\s+(\d{1,2})([/. -])(\d{1,2})([/. -])(199\d|20[0-3]\d|\d{2})`)
	cjkYMDRe         = regexp.MustCompile(`(199\d|20[0-3]\d)\s*年\s*(\d{1,2})\s*月\s*(\d{1,2})\s*日`)
	numericSlashRe   = regexp.MustCompile(`(\d{1,2})/(\d{1,2})/(199\d|20[0-3]\d|\d{2})`)
	epoch13Re        = regexp.MustCompile(`^\d{13}$`)
	epoch10Re        = regexp.MustCompile(`^\d{10}$`)
	yearHintRe       = regexp.MustCompile(`199\d|20[0-3]\d`)
	publishedCueRe   = regexp.MustCompile(`(?i)\b(?:published(?:\s+on|\s+at)?|posted(?:\s+on|\s+at)?|written(?:\s+on)?|created(?:\s+on)?|date\s*:|publi[ée](?:\s+le)?|post[ée](?:\s+le)?|ver[öo]ffentlicht(?:\s+am)?|publicado(?:\s+el)?)\b|发布时间|发布日期|发文日期|公布日期|印发日期|成文日期`)
	frenchLeBeforeRe = regexp.MustCompile(`(?i)\ble\s+$`)
	updatedCueRe     = regexp.MustCompile(`(?i)\b(?:(?:last\s+)?updated(?:\s+on|\s+at)?|(?:last\s+)?modified(?:\s+on|\s+at)?|(?:last\s+)?edited(?:\s+on|\s+at)?|revised(?:\s+on)?|mis[e]?\s+[àa]\s+jour(?:\s+le)?|aktualisiert(?:\s+am)?|actualizado(?:\s+el)?)\b|更新时间|修改时间|最后更新`)
	readingTimeRe    = regexp.MustCompile(`(?i)\b(?:\d+\s*(?:min(?:ute)?s?)\s*(?:read|to\s+read|reading)|(?:est\.?\s+)?reading\s+time|time\s+to\s+read|temps\s+de\s+lecture)\b`)
	pressDatelineRe  = regexp.MustCompile(`(?:^|[\n\r])\s*([A-Z][A-Z\s.\-]{2,30})(?:,\s*(?:[A-Z]{2}|[A-Z][a-z]{1,6}\.))?(?:\s*\([A-Za-z\s.&-]{2,30}\))?\s*(?:—|–|--|-|,)\s*$`)
	frenchEURe       = regexp.MustCompile(`(?i)\b(?:le|du|publi[ée]|post[ée]|par|mis\s+[àa]\s+jour|am|vom|el)\b`)
)

var nonCityCaps = map[string]bool{
	"ARTICLE": true, "BLOG": true, "DATE": true, "EDITED": true, "MODIFIED": true,
	"NEWS": true, "POSTED": true, "PUBLISHED": true, "RELEASE": true,
	"UPDATED": true, "WRITTEN": true,
}

func init() {
	keys := make([]string, 0, len(monthMap))
	for k := range monthMap {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if len(keys[i]) != len(keys[j]) {
			return len(keys[i]) > len(keys[j])
		}
		return keys[i] < keys[j]
	})
	quoted := make([]string, len(keys))
	for i, k := range keys {
		quoted[i] = regexp.QuoteMeta(k)
	}
	monthAlt = strings.Join(quoted, "|")
	weekdayOpt := `(?:(?:mon(?:day)?|tue(?:s(?:day)?)?|wed(?:nesday)?|thu(?:r(?:s(?:day)?)?)?|fri(?:day)?|sat(?:urday)?|sun(?:day)?|lundi|mardi|mercredi|jeudi|vendredi|samedi|dimanche|montag|dienstag|mittwoch|donnerstag|freitag|samstag|sonntag|lunes|martes|mi[eé]rcoles|jueves|viernes|s[aá]bado|domingo)\.?\s*,?\s+)?`

	monthYearRe = regexp.MustCompile(`(?i)^(` + monthAlt + `)\.?\s+(\d{4})$`)
	monthFirstRe = regexp.MustCompile(`(?i)` + weekdayOpt + `(` + monthAlt + `)\.?\s+(\d{1,2})(?:st|nd|rd|th|er)?\.?\s*(?:,\s*|\s+)(199\d|20[0-3]\d)`)
	dayFirstRe = regexp.MustCompile(`(?i)` + weekdayOpt + `(\d{1,2})(?:st|nd|rd|th|er)?\.?\s+(?:de\s+)?(` + monthAlt + `)\.?\s*(?:(?:de\s+|,\s*)|\s+)(199\d|20[0-3]\d)`)
	yearFirstTextRe = regexp.MustCompile(`(?i)(199\d|20[0-3]\d)(?:\s*,\s*|\s+)(` + monthAlt + `)\.?\s+(\d{1,2})(?:st|nd|rd|th|er)?`)
}

// IsMonthYear 判断 s 是否为独立的“月份 年份”日期行。
func IsMonthYear(s string) bool {
	return monthYearRe.MatchString(strings.TrimSpace(s))
}

// ValidateYMD 校验年月日是否在 [MinYear, MaxYear] 范围内且为合法公历日期，返回 YYYY-MM-DD。
func ValidateYMD(year, month, day int) string {
	if year < MinYear || year > MaxYear || month < 1 || month > 12 || day < 1 || day > 31 {
		return ""
	}
	dt := time.Date(year, time.Month(month), day, 0, 0, 0, 0, time.UTC)
	if dt.Year() != year || int(dt.Month()) != month || dt.Day() != day {
		return ""
	}
	return fmt.Sprintf("%04d-%02d-%02d", year, month, day)
}

func expandYear(raw string) (int, bool) {
	y, err := strconv.Atoi(raw)
	if err != nil {
		return 0, false
	}
	if len(raw) == 4 {
		if y >= MinYear && y <= MaxYear {
			return y, true
		}
		return 0, false
	}
	if len(raw) == 2 {
		if y >= 0 && y <= 35 {
			return 2000 + y, true
		}
		if y >= 90 && y <= 99 {
			return 1900 + y, true
		}
	}
	return 0, false
}

func parseEpochValue(raw string) *DateMention {
	s := strings.TrimSpace(raw)
	isMs := epoch13Re.MatchString(s)
	if !isMs && !epoch10Re.MatchString(s) {
		return nil
	}
	val, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return nil
	}
	if isMs {
		if val < minEpochMs || val > maxEpochMs {
			return nil
		}
	} else {
		if val < minEpochS || val > maxEpochS {
			return nil
		}
	}
	var dt time.Time
	kind := "epoch_s"
	if isMs {
		dt = time.UnixMilli(val).UTC()
		kind = "epoch_ms"
	} else {
		dt = time.Unix(val, 0).UTC()
	}
	return &DateMention{
		ISO:        fmt.Sprintf("%04d-%02d-%02d", dt.Year(), int(dt.Month()), dt.Day()),
		RawMatch:   s,
		FormatKind: kind,
		Start:      0,
		End:        len(s),
	}
}

// hasYearHint 零正则快速检测文本中是否含 1990..2039 年份数字。
func hasYearHint(s string) bool {
	for i := 0; i+3 < len(s); i++ {
		if s[i] == '2' && s[i+1] == '0' && s[i+2] >= '0' && s[i+2] <= '3' && s[i+3] >= '0' && s[i+3] <= '9' {
			return true
		}
		if s[i] == '1' && s[i+1] == '9' && s[i+2] == '9' && s[i+3] >= '0' && s[i+3] <= '9' {
			return true
		}
	}
	return false
}

var monthStems = []string{
	"jan", "feb", "mar", "apr", "may", "jun", "jul", "aug", "sep", "oct", "nov", "dec",
	"fév", "fev", "avr", "mai", "jui", "aoû", "aou", "déc",
	"jän", "mär", "mae", "mrz", "okt", "dez",
	"ene", "abr", "set", "dic",
	"січ", "лют", "бер", "кві", "тра", "чер", "лип", "сер", "вер", "жов", "лис", "гру",
	"янв", "фев", "мар", "апр", "мая", "июн", "июл", "авг", "сен", "окт", "ноя", "дек",
}

// hasPossibleMonth 在调用庞大的多语言月份正则前执行快速小写子串筛查。
func hasPossibleMonth(s string) bool {
	low := strings.ToLower(s)
	for _, st := range monthStems {
		if strings.Contains(low, st) {
			return true
		}
	}
	return false
}

func isWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsNumber(r) || r == '_'
}

func hasBadBoundaryBefore(s string, idx int, extra string) bool {
	if idx <= 0 {
		return false
	}
	r, _ := utf8.DecodeLastRuneInString(s[:idx])
	return isWordRune(r) || strings.ContainsRune(extra, r)
}

func hasBadBoundaryAfter(s string, idx int, extra string) bool {
	if idx >= len(s) {
		return false
	}
	r, _ := utf8.DecodeRuneInString(s[idx:])
	return isWordRune(r) || strings.ContainsRune(extra, r)
}

func hasDotDigitAfter(s string, idx int) bool {
	return idx+1 < len(s) && s[idx] == '.' && s[idx+1] >= '0' && s[idx+1] <= '9'
}

func hasDigitAfter(s string, idx int) bool {
	return idx < len(s) && s[idx] >= '0' && s[idx] <= '9'
}

type rawCandidate struct {
	prio, start, end int
	iso, raw, kind   string
	ambig, defPub    bool
}

// ExtractDateMentions 在文本中扫描 30 余种多语言格式的日期提及。
func ExtractDateMentions(text string) []DateMention {
	if text == "" {
		return nil
	}
	slash := strings.ContainsRune(text, '/')
	dot := strings.ContainsRune(text, '.')
	dash := strings.ContainsRune(text, '-')
	spelled := strings.ContainsAny(text, " \t\n\r") && hasYearHint(text) && hasPossibleMonth(text)

	var cands []rawCandidate
	push := func(prio, s, e int, iso, raw, kind string, ambig, defPub bool) {
		if iso != "" {
			cands = append(cands, rawCandidate{prio, s, e, iso, raw, kind, ambig, defPub})
		}
	}

	if dash {
		for _, m := range isoDateTimeRe.FindAllStringSubmatchIndex(text, -1) {
			if hasBadBoundaryBefore(text, m[0], "./-") || hasBadBoundaryAfter(text, m[1], "/-") {
				continue
			}
			y, _ := strconv.Atoi(text[m[2]:m[3]])
			mo, _ := strconv.Atoi(text[m[4]:m[5]])
			d, _ := strconv.Atoi(text[m[6]:m[7]])
			push(1, m[0], m[1], ValidateYMD(y, mo, d), text[m[0]:m[1]], "iso_datetime", false, false)
		}
	}
	if dash || slash {
		for _, m := range isoDateRe.FindAllStringSubmatchIndex(text, -1) {
			sep1, sep2 := text[m[4]:m[5]], text[m[8]:m[9]]
			if sep1 != sep2 || sep1 == " " {
				continue
			}
			if hasBadBoundaryBefore(text, m[0], "./:-") || hasDotDigitAfter(text, m[1]) || hasBadBoundaryAfter(text, m[1], "/-") {
				continue
			}
			y, _ := strconv.Atoi(text[m[2]:m[3]])
			mo, _ := strconv.Atoi(text[m[6]:m[7]])
			d, _ := strconv.Atoi(text[m[10]:m[11]])
			push(2, m[0], m[1], ValidateYMD(y, mo, d), text[m[0]:m[1]], "iso_date", false, false)
		}
	}
	if strings.Contains(strings.ToLower(text), "le") {
		for _, m := range frenchLeDMYRe.FindAllStringSubmatchIndex(text, -1) {
			if text[m[4]:m[5]] != text[m[8]:m[9]] {
				continue
			}
			if hasDotDigitAfter(text, m[1]) || hasBadBoundaryAfter(text, m[1], "/-") {
				continue
			}
			y, ok := expandYear(text[m[10]:m[11]])
			if !ok {
				continue
			}
			d, _ := strconv.Atoi(text[m[2]:m[3]])
			mo, _ := strconv.Atoi(text[m[6]:m[7]])
			push(2, m[0], m[1], ValidateYMD(y, mo, d), text[m[0]:m[1]], "french_le_dmy", false, true)
		}
	}
	if spelled {
		for _, m := range monthFirstRe.FindAllStringSubmatchIndex(text, -1) {
			if hasBadBoundaryBefore(text, m[0], "") || hasDigitAfter(text, m[1]) {
				continue
			}
			mo := monthMap[strings.ToLower(text[m[2]:m[3]])]
			d, _ := strconv.Atoi(text[m[4]:m[5]])
			y, _ := strconv.Atoi(text[m[6]:m[7]])
			push(3, m[0], m[1], ValidateYMD(y, mo, d), text[m[0]:m[1]], "month_first", false, false)
		}
		for _, m := range dayFirstRe.FindAllStringSubmatchIndex(text, -1) {
			if hasBadBoundaryBefore(text, m[0], "./-") || hasDigitAfter(text, m[1]) {
				continue
			}
			d, _ := strconv.Atoi(text[m[2]:m[3]])
			mo := monthMap[strings.ToLower(text[m[4]:m[5]])]
			y, _ := strconv.Atoi(text[m[6]:m[7]])
			push(3, m[0], m[1], ValidateYMD(y, mo, d), text[m[0]:m[1]], "day_first", false, false)
		}
		for _, m := range yearFirstTextRe.FindAllStringSubmatchIndex(text, -1) {
			if hasBadBoundaryBefore(text, m[0], "./-") || hasDigitAfter(text, m[1]) {
				continue
			}
			y, _ := strconv.Atoi(text[m[2]:m[3]])
			mo := monthMap[strings.ToLower(text[m[4]:m[5]])]
			d, _ := strconv.Atoi(text[m[6]:m[7]])
			push(4, m[0], m[1], ValidateYMD(y, mo, d), text[m[0]:m[1]], "year_first_text", false, false)
		}
	}
	if strings.ContainsRune(text, '年') {
		for _, m := range cjkYMDRe.FindAllStringSubmatchIndex(text, -1) {
			y, _ := strconv.Atoi(text[m[2]:m[3]])
			mo, _ := strconv.Atoi(text[m[4]:m[5]])
			d, _ := strconv.Atoi(text[m[6]:m[7]])
			push(4, m[0], m[1], ValidateYMD(y, mo, d), text[m[0]:m[1]], "cjk_ymd", false, false)
		}
	}
	if dot {
		for _, m := range dotYMDRe.FindAllStringSubmatchIndex(text, -1) {
			if hasBadBoundaryBefore(text, m[0], "./:-") || hasDotDigitAfter(text, m[1]) || hasBadBoundaryAfter(text, m[1], "") {
				continue
			}
			y, _ := strconv.Atoi(text[m[2]:m[3]])
			mo, _ := strconv.Atoi(text[m[4]:m[5]])
			d, _ := strconv.Atoi(text[m[6]:m[7]])
			push(5, m[0], m[1], ValidateYMD(y, mo, d), text[m[0]:m[1]], "dot_ymd", false, false)
		}
		for _, m := range dotDMYRe.FindAllStringSubmatchIndex(text, -1) {
			if hasBadBoundaryBefore(text, m[0], "./:-") || hasDotDigitAfter(text, m[1]) || hasBadBoundaryAfter(text, m[1], "") {
				continue
			}
			d, _ := strconv.Atoi(text[m[2]:m[3]])
			mo, _ := strconv.Atoi(text[m[4]:m[5]])
			y, _ := strconv.Atoi(text[m[6]:m[7]])
			push(5, m[0], m[1], ValidateYMD(y, mo, d), text[m[0]:m[1]], "dot_dmy", false, false)
		}
	}
	if slash {
		for _, m := range numericSlashRe.FindAllStringSubmatchIndex(text, -1) {
			if hasBadBoundaryBefore(text, m[0], "./:$%-") || hasDotDigitAfter(text, m[1]) || hasBadBoundaryAfter(text, m[1], "/%$-") {
				continue
			}
			y, ok := expandYear(text[m[6]:m[7]])
			if !ok {
				continue
			}
			a, _ := strconv.Atoi(text[m[2]:m[3]])
			b, _ := strconv.Atoi(text[m[4]:m[5]])
			beforeStart := max(0, m[0]-25)
			hasEU := frenchEURe.MatchString(text[beforeStart:m[0]])
			var iso string
			ambig := false
			switch {
			case a > 12 && b >= 1 && b <= 12:
				iso = ValidateYMD(y, b, a)
			case b > 12 && a >= 1 && a <= 12:
				iso = ValidateYMD(y, a, b)
			case a >= 1 && a <= 12 && b >= 1 && b <= 12:
				if a == b {
					iso = ValidateYMD(y, a, b)
				} else if hasEU {
					iso = ValidateYMD(y, b, a)
				} else {
					iso = ValidateYMD(y, a, b)
					ambig = true
				}
			}
			push(6, m[0], m[1], iso, text[m[0]:m[1]], "numeric_slash", ambig, false)
		}
	}
	if spelled && len(cands) == 0 {
		if m := monthYearRe.FindStringSubmatchIndex(text); m != nil {
			mo := monthMap[strings.ToLower(text[m[2]:m[3]])]
			y, _ := strconv.Atoi(text[m[4]:m[5]])
			push(7, m[0], m[1], ValidateYMD(y, mo, 1), text[m[0]:m[1]], "month_year", false, false)
		}
	}
	if len(cands) == 0 {
		return nil
	}

	sort.Slice(cands, func(i, j int) bool {
		if cands[i].prio != cands[j].prio {
			return cands[i].prio < cands[j].prio
		}
		li, lj := cands[i].end-cands[i].start, cands[j].end-cands[j].start
		if li != lj {
			return li > lj
		}
		return cands[i].start < cands[j].start
	})

	var chosen []rawCandidate
	for _, c := range cands {
		overlaps := false
		for _, ch := range chosen {
			if !(c.end <= ch.start || c.start >= ch.end) {
				overlaps = true
				break
			}
		}
		if !overlaps {
			chosen = append(chosen, c)
		}
	}
	sort.Slice(chosen, func(i, j int) bool { return chosen[i].start < chosen[j].start })

	out := make([]DateMention, 0, len(chosen))
	for _, c := range chosen {
		hasPub, hasUpd, hasRT, isPress := buildContextFlags(text, c.start, c.end, c.defPub)
		out = append(out, DateMention{
			ISO:             c.iso,
			RawMatch:        c.raw,
			FormatKind:      c.kind,
			HasPublishedCue: hasPub,
			HasUpdatedCue:   hasUpd,
			HasReadingTime:  hasRT,
			IsPressDateline: isPress,
			IsAmbiguous:     c.ambig,
			Start:           c.start,
			End:             c.end,
		})
	}
	return out
}

// ParseDateString 解析单个日期属性或文本字符串（可选允许 10/13 位纪元时间戳）。
func ParseDateString(value string, allowEpoch bool) *DateMention {
	s := strings.TrimSpace(value)
	if s == "" {
		return nil
	}
	if allowEpoch {
		if ep := parseEpochValue(s); ep != nil {
			return ep
		}
	}
	mentions := ExtractDateMentions(s)
	if len(mentions) == 0 {
		return nil
	}
	m := mentions[0]
	return &m
}

func buildContextFlags(text string, start, end int, defaultPublished bool) (hasPub, hasUpd, hasRT, isPress bool) {
	before := text[max(0, start-50):start]
	after := text[end:min(len(text), end+50)]
	after25 := after[:min(len(after), 25)]
	after20 := after[:min(len(after), 20)]

	hasUpd = updatedCueRe.MatchString(before) || (!publishedCueRe.MatchString(before) && updatedCueRe.MatchString(after25))
	hasPub = defaultPublished || publishedCueRe.MatchString(before)
	if !hasPub && !hasUpd {
		hasPub = frenchLeBeforeRe.MatchString(before) || publishedCueRe.MatchString(after20)
	}
	hasRT = readingTimeRe.MatchString(before + " " + after)
	lineBefore := text[max(0, start-80):start]
	if m := pressDatelineRe.FindStringSubmatch(lineBefore); m != nil {
		isPress = !nonCityCaps[strings.TrimSpace(m[1])]
	}
	return hasPub, hasUpd, hasRT, isPress
}
