package meta

import (
	"testing"

	"github.com/SakurazukiRio/webxtract/packages/go-webxtract/internal/dom"
)

func TestParseDateString(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
		kind string
	}{
		{"iso date", "2026-12-20", "2026-12-20", "iso_date"},
		{"iso datetime", "2026-12-20T09:15:00Z", "2026-12-20", "iso_datetime"},
		{"chinese ymd", "发布时间：2026年12月20日", "2026-12-20", "cjk_ymd"},
		{"month first", "May 4, 2026", "2026-05-04", "month_first"},
		{"day first", "4 May 2026", "2026-05-04", "day_first"},
		{"french le", "Publié le 14/07/2026", "2026-07-14", "french_le_dmy"},
		{"month year", "January 2012", "2012-01-01", "month_year"},
		{"epoch seconds", "1766188800", "2025-12-20", "epoch_s"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ParseDateString(tt.in, true)
			if got == nil {
				t.Fatalf("ParseDateString(%q) = nil, want %s", tt.in, tt.want)
			}
			if got.ISO != tt.want || got.FormatKind != tt.kind {
				t.Errorf("got (%s, %s), want (%s, %s)", got.ISO, got.FormatKind, tt.want, tt.kind)
			}
		})
	}
}

func TestStripSiteName(t *testing.T) {
	tests := []struct {
		title string
		site  string
		want  string
	}{
		{"2026年独立游戏展亮点速览 | 示例游戏志", "示例游戏志", "2026年独立游戏展亮点速览"},
		{"Why we batched our writes - Example Blog", "Example Blog", "Why we batched our writes"},
		{"深入理解并发调度_极客技术专栏", "", "深入理解并发调度"},
	}
	for _, tt := range tests {
		t.Run(tt.title, func(t *testing.T) {
			if got := StripSiteName(tt.title, tt.site); got != tt.want {
				t.Errorf("StripSiteName(%q, %q) = %q, want %q", tt.title, tt.site, got, tt.want)
			}
		})
	}
}

func TestExtractMetadataJSONLD(t *testing.T) {
	raw := `<html><head>
		<title>Batched Writes | Tae Kim</title>
		<meta property="og:site_name" content="Tae Kim" />
		<meta property="og:type" content="article" />
		<script type="application/ld+json">
		{"@context":"https://schema.org","@graph":[
			{"@id":"#author","@type":"Person","name":"Tae Kim"},
			{"@type":"BlogPosting","headline":"Batched Writes","author":{"@id":"#author"},"datePublished":"2026-05-04"}
		]}
		</script>
	</head><body><article><h1>Batched Writes</h1></article></body></html>`
	root := dom.ParseHTML(raw)
	m := Extract(root)
	if m.PageTitleStripped != "Batched Writes" {
		t.Errorf("PageTitleStripped = %q, want %q", m.PageTitleStripped, "Batched Writes")
	}
	if len(m.JSONLDArticles) != 1 {
		t.Fatalf("expected 1 JSON-LD article, got %d", len(m.JSONLDArticles))
	}
	art := m.JSONLDArticles[0]
	if art.Headline != "Batched Writes" || art.DatePublished != "2026-05-04" {
		t.Errorf("unexpected JSON-LD article: %+v", art)
	}
	if len(art.Authors) != 1 || art.Authors[0].Name != "Tae Kim" || art.Authors[0].EntityType != "Person" {
		t.Errorf("expected resolved @id author Tae Kim (Person), got %+v", art.Authors)
	}
}
