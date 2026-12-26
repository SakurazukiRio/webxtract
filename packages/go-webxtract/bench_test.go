package webxtract

import (
	"os"
	"path/filepath"
	"testing"
)

func BenchmarkExtractLive(b *testing.B) {
	liveDir := os.Getenv("WEBXTRACT_LIVE_DIR")
	if liveDir == "" {
		b.Skip("未设置 WEBXTRACT_LIVE_DIR，跳过真实网页基准测试")
	}
	cases := []struct {
		name string
		file string
		url  string
	}{
		{"go_blog", "go_blog.html", "https://go.dev/blog/survey2024-h2-results"},
		{"ruanyifeng_cn", "ruanyifeng_cn.html", "https://www.ruanyifeng.com/blog/2025/02/weekly-issue-339.html"},
		{"gofmt", "python_peps.html", "https://go.dev/blog/gofmt"},
	}
	for _, tc := range cases {
		rawBytes, err := os.ReadFile(filepath.Join(liveDir, tc.file))
		if err != nil {
			continue
		}
		raw := string(rawBytes)
		b.Run(tc.name+"/text", func(b *testing.B) {
			opts := Options{URL: tc.url, Formats: []Format{FormatText}}
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err := Extract(raw, opts); err != nil {
					b.Fatal(err)
				}
			}
		})
		b.Run(tc.name+"/rich", func(b *testing.B) {
			opts := Options{URL: tc.url, Formats: []Format{FormatText, FormatMarkdown, FormatHTML}}
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err := Extract(raw, opts); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
