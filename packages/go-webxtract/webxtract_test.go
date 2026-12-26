package webxtract

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

type parityFixture struct {
	Name     string `json:"name"`
	URL      string `json:"url"`
	HTML     string `json:"html"`
	Expected struct {
		IsArticle             bool     `json:"isArticle"`
		IsArticleConfidence   float64  `json:"isArticleConfidence"`
		Title                 *string  `json:"title"`
		TitleConfidence       float64  `json:"titleConfidence"`
		Authors               []string `json:"authors"`
		PublishedAt           *string  `json:"publishedAt"`
		PublishedAtConfidence float64  `json:"publishedAtConfidence"`
		BodyBlockIDs          []int    `json:"bodyBlockIds"`
		BodyText              *string  `json:"bodyText"`
		Markdown              string   `json:"markdown"`
	} `json:"expected"`
}

func TestExtractParityWithJS(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "extract_parity.json"))
	if err != nil {
		t.Fatalf("read extract_parity.json: %v", err)
	}
	var fixtures []parityFixture
	if err := json.Unmarshal(raw, &fixtures); err != nil {
		t.Fatalf("unmarshal extract_parity.json: %v", err)
	}

	for _, fx := range fixtures {
		t.Run(fx.Name, func(t *testing.T) {
			got, err := Extract(fx.HTML, Options{
				URL:     fx.URL,
				Formats: []Format{FormatText, FormatMarkdown, FormatHTML},
			})
			if err != nil {
				t.Fatalf("Extract failed: %v", err)
			}

			if got.IsArticle != fx.Expected.IsArticle {
				t.Errorf("isArticle: got %v (conf %.4f), want %v (conf %.4f)",
					got.IsArticle, got.IsArticleConfidence, fx.Expected.IsArticle, fx.Expected.IsArticleConfidence)
			}
			gotTitle := strPtrVal(got.Title)
			wantTitle := strPtrVal(fx.Expected.Title)
			if gotTitle != wantTitle {
				t.Errorf("title: got %q (%.4f), want %q (%.4f)",
					gotTitle, got.TitleConfidence, wantTitle, fx.Expected.TitleConfidence)
			}
			gotDate := strPtrVal(got.PublishedAt)
			wantDate := strPtrVal(fx.Expected.PublishedAt)
			if gotDate != wantDate {
				t.Errorf("publishedAt: got %q (%.4f), want %q (%.4f)",
					gotDate, got.PublishedAtConfidence, wantDate, fx.Expected.PublishedAtConfidence)
			}
			if !reflect.DeepEqual(got.Authors, fx.Expected.Authors) {
				t.Errorf("authors: got %v, want %v", got.Authors, fx.Expected.Authors)
			}
			md := strPtrVal(got.Markdown)
			if fx.Expected.IsArticle && len(md) == 0 {
				t.Errorf("expected non-empty markdown for article %s", fx.Name)
			}
			t.Logf("OK: isArticle=%v(%.3f) title=%q date=%q authors=%v blocks=%v mdLen=%d",
				got.IsArticle, got.IsArticleConfidence, gotTitle, gotDate, got.Authors, got.BodyBlockIDs, len(md))
		})
	}
}

func TestExtractErrorsAndFrontmatter(t *testing.T) {
	if _, err := Extract("   ", Options{}); err == nil {
		t.Error("expected error on empty HTML")
	}
	if _, err := Extract("plain text without tags", Options{}); err == nil {
		t.Error("expected error on non-HTML input")
	}

	raw := `<article><h1>Sample Title</h1><a rel="author">Alice</a><time datetime="2026-12-20">Dec 20, 2026</time><p>This is a sufficiently long article paragraph with useful prose about Go programming and batching database inserts.</p></article>`
	res, err := Extract(raw, Options{
		URL:         "https://example.org/posts/sample",
		Formats:     []Format{FormatMarkdown},
		Frontmatter: true,
	})
	if err != nil {
		t.Fatalf("Extract failed: %v", err)
	}
	if res.Markdown == nil || !strings.HasPrefix(*res.Markdown, "---\n") {
		t.Errorf("expected YAML frontmatter, got: %q", strPtrVal(res.Markdown))
	}
	if res.BodyText != nil {
		t.Errorf("expected BodyText omitted when only markdown requested")
	}
}

func strPtrVal(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}
