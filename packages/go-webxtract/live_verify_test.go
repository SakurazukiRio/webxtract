package webxtract_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	webxtract "github.com/SakurazukiRio/webxtract/packages/go-webxtract"
)

func TestLiveVerificationOptional(t *testing.T) {
	dir := os.Getenv("WEBXTRACT_LIVE_DIR")
	if dir == "" {
		t.Skip("set WEBXTRACT_LIVE_DIR to run live URL verification")
	}
	cases := []struct {
		name string
		url  string
		file string
	}{
		{"go_blog", "https://go.dev/blog/survey2024-h2-results", "go_blog.html"},
		{"ruanyifeng_cn", "https://www.ruanyifeng.com/blog/2025/02/weekly-issue-339.html", "ruanyifeng_cn.html"},
		{"gofmt", "https://go.dev/blog/gofmt", "python_peps.html"},
	}
	for _, c := range cases {
		raw, err := os.ReadFile(filepath.Join(dir, c.file))
		if err != nil {
			t.Fatalf("read %s: %v", c.file, err)
		}
		t0 := time.Now()
		res, err := webxtract.Extract(string(raw), webxtract.Options{
			URL:     c.url,
			Formats: []webxtract.Format{webxtract.FormatText, webxtract.FormatMarkdown, webxtract.FormatHTML},
		})
		elapsed := float64(time.Since(t0).Microseconds()) / 1000.0
		if err != nil {
			t.Fatalf("Extract %s failed: %v", c.name, err)
		}
		first5 := res.BodyBlockIDs
		if len(first5) > 5 {
			first5 = first5[:5]
		}
		last3 := res.BodyBlockIDs
		if len(last3) > 3 {
			last3 = last3[len(last3)-3:]
		}
		mdHead, mdLen, wc := "", 0, 0
		if res.Markdown != nil {
			mdHead = *res.Markdown
			mdLen = len(*res.Markdown)
		}
		if res.WordCount != nil {
			wc = *res.WordCount
		}
		if len([]rune(mdHead)) > 200 {
			mdHead = string([]rune(mdHead)[:200])
		}
		fmt.Printf("\n=== GO [%s] (%.2f ms, %d bytes) ===\n", c.name, elapsed, len(raw))
		fmt.Printf("  isArticle: %v (%.4f)\n", res.IsArticle, res.IsArticleConfidence)
		if res.Title != nil {
			fmt.Printf("  title: %q (%.4f)\n", *res.Title, res.TitleConfidence)
		}
		fmt.Printf("  authors: %v\n", res.Authors)
		if res.PublishedAt != nil {
			fmt.Printf("  publishedAt: %q (%.4f)\n", *res.PublishedAt, res.PublishedAtConfidence)
		}
		fmt.Printf("  blocks: %d (first 5: %v, last 3: %v)\n", len(res.BodyBlockIDs), first5, last3)
		imgCnt := 0
		if res.Images != nil {
			imgCnt = len(*res.Images)
		}
		fmt.Printf("  markdown len: %d, wordCount: %d, images: %d\n", mdLen, wc, imgCnt)
		fmt.Printf("  md head: %q\n", strings.ReplaceAll(mdHead, "\n", `\n`))
	}
}
