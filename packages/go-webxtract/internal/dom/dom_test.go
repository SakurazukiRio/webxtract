package dom

import (
	"strings"
	"testing"
)

func TestWordCount(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want int
	}{
		{"empty", "", 0},
		{"english", "hello world foo", 3},
		{"chinese 4 chars", "你好世界", 2},
		{"chinese 5 chars", "你好世界啊", 3},
		{"mixed", "Go 语言性能极快", 4},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := WordCount(tt.in); got != tt.want {
				t.Errorf("WordCount(%q) = %d, want %d", tt.in, got, tt.want)
			}
		})
	}
}

func TestTrimPagePreservesJSONLDAndStripsNav(t *testing.T) {
	raw := `<html><head>
		<script type="application/ld+json">{"@type":"Article","headline":"Hi"}</script>
		<script>window.evil=1</script>
		<style>body{color:red}</style>
	</head><body>
		<nav><a href="/">Home</a></nav>
		<article><h1>Hi</h1><p>Content body here.</p></article>
		<footer>Copyright 2026</footer>
	</body></html>`
	trimmed := TrimPage(raw, false)
	if !strings.Contains(trimmed, `application/ld+json`) {
		t.Errorf("expected ld+json preserved, got: %s", trimmed)
	}
	if strings.Contains(trimmed, "window.evil") || strings.Contains(trimmed, "color:red") {
		t.Errorf("expected scripts/styles stripped, got: %s", trimmed)
	}
	if strings.Contains(trimmed, "<nav>") || strings.Contains(trimmed, "<footer>") {
		t.Errorf("expected nav/footer stripped, got: %s", trimmed)
	}
	if !strings.Contains(trimmed, "Content body here.") {
		t.Errorf("expected article preserved, got: %s", trimmed)
	}
}

func TestParseAndExtractBlocks(t *testing.T) {
	raw := `<html><body><article>
		<h1>Batched Writes</h1>
		<p>First paragraph with <a href="https://example.com">one link</a> and more prose.</p>
		<p>第二段中文正文内容足够长。</p>
	</article></body></html>`
	root := ParseHTML(raw)
	blocks, _ := ExtractBlocks(root, nil)
	if len(blocks) != 3 {
		t.Fatalf("expected 3 blocks, got %d: %+v", len(blocks), blocks)
	}
	if blocks[0].Tag != "h1" || blocks[0].Text != "Batched Writes" {
		t.Errorf("unexpected h1 block: %+v", blocks[0])
	}
	if !blocks[1].Context.InArticle || blocks[1].LinkCount != 1 {
		t.Errorf("unexpected p block context/links: %+v", blocks[1])
	}
	if blocks[2].WordCount <= 0 {
		t.Errorf("expected positive wordCount for Chinese block, got %d", blocks[2].WordCount)
	}
}
