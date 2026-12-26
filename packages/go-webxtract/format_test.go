package webxtract_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	webxtract "github.com/SakurazukiRio/webxtract/packages/go-webxtract"
)

const multiFormatSampleHTML = `<!doctype html>
<html lang="zh-CN">
<head>
  <meta charset="utf-8" />
  <title>Go 多格式提取验证 - 示例站点</title>
  <meta property="og:site_name" content="示例站点" />
  <meta property="og:type" content="article" />
  <meta name="description" content="用于校验 text、markdown、html 与 JSON 契约的示例页面。" />
  <script>window.shouldBeStripped = true;</script>
</head>
<body>
  <article>
    <h1>Go 多格式提取验证</h1>
    <a rel="author">林小满</a>
    <time datetime="2026-12-25">2026年12月25日</time>
    <p>本文用于验证 <strong>纯 Go 版</strong> 在多种输出格式下的字段完整性与排版质量。</p>
    <ul>
      <li>支持 <strong>text</strong> 快速路径</li>
      <li>支持纯 Markdown 列表与代码块</li>
    </ul>
    <pre><code class="language-go">fmt.Println("hello")</code></pre>
  </article>
</body>
</html>`

func TestMultiFormatOutputsAndJSONSchema(t *testing.T) {
	t.Run("text only omits markdown and html in JSON", func(t *testing.T) {
		res, err := webxtract.Extract(multiFormatSampleHTML, webxtract.Options{
			URL:     "https://example.cn/posts/multi",
			Formats: []webxtract.Format{webxtract.FormatText},
		})
		if err != nil {
			t.Fatalf("Extract failed: %v", err)
		}
		raw, err := json.Marshal(res)
		if err != nil {
			t.Fatalf("json.Marshal failed: %v", err)
		}
		var obj map[string]any
		if err := json.Unmarshal(raw, &obj); err != nil {
			t.Fatalf("json.Unmarshal failed: %v", err)
		}
		if _, ok := obj["bodyText"]; !ok {
			t.Errorf("expected bodyText present")
		}
		for _, forbidden := range []string{"markdown", "html", "images", "codeBlocks"} {
			if _, ok := obj[forbidden]; ok {
				t.Errorf("expected %q omitted in text-only mode", forbidden)
			}
		}
	})

	t.Run("markdown only emits bullets code and no frontmatter by default", func(t *testing.T) {
		res, err := webxtract.Extract(multiFormatSampleHTML, webxtract.Options{
			URL:     "https://example.cn/posts/multi",
			Formats: []webxtract.Format{webxtract.FormatMarkdown},
		})
		if err != nil {
			t.Fatalf("Extract failed: %v", err)
		}
		if res.Markdown == nil {
			t.Fatalf("expected markdown present")
		}
		md := *res.Markdown
		if strings.HasPrefix(md, "---\n") {
			t.Errorf("expected no YAML frontmatter by default, got: %s", md)
		}
		if !strings.Contains(md, "- 支持 **text** 快速路径") {
			t.Errorf("expected markdown bullet list item, got:\n%s", md)
		}
		if !strings.Contains(md, "```go\nfmt.Println(\"hello\")\n```") {
			t.Errorf("expected fenced go code block, got:\n%s", md)
		}
		if res.BodyText != nil || res.HTML != nil {
			t.Errorf("expected bodyText and html omitted in markdown-only mode")
		}
	})

	t.Run("html only strips scripts and emits list tags", func(t *testing.T) {
		res, err := webxtract.Extract(multiFormatSampleHTML, webxtract.Options{
			URL:     "https://example.cn/posts/multi",
			Formats: []webxtract.Format{webxtract.FormatHTML},
		})
		if err != nil {
			t.Fatalf("Extract failed: %v", err)
		}
		if res.HTML == nil {
			t.Fatalf("expected html present")
		}
		h := *res.HTML
		if strings.Contains(h, "<script") || strings.Contains(h, "shouldBeStripped") {
			t.Errorf("expected script stripped from html output, got:\n%s", h)
		}
		if !strings.Contains(h, "<ul>") || !strings.Contains(h, "<li>") {
			t.Errorf("expected grouped <ul><li> in html output, got:\n%s", h)
		}
		if res.BodyText != nil || res.Markdown != nil {
			t.Errorf("expected bodyText and markdown omitted in html-only mode")
		}
	})

	t.Run("combined JSON keys cover all upstream schema.json properties", func(t *testing.T) {
		schemaRaw, err := os.ReadFile(filepath.Join("..", "dom-extractor", "schema.json"))
		if err != nil {
			t.Fatalf("read upstream schema.json: %v", err)
		}
		var schema struct {
			Properties map[string]any `json:"properties"`
			Required   []string       `json:"required"`
		}
		if err := json.Unmarshal(schemaRaw, &schema); err != nil {
			t.Fatalf("unmarshal schema.json: %v", err)
		}

		res, err := webxtract.Extract(multiFormatSampleHTML, webxtract.Options{
			URL:     "https://example.cn/posts/multi",
			Formats: []webxtract.Format{webxtract.FormatText, webxtract.FormatMarkdown, webxtract.FormatHTML},
		})
		if err != nil {
			t.Fatalf("Extract failed: %v", err)
		}
		raw, err := json.Marshal(res)
		if err != nil {
			t.Fatalf("json.Marshal failed: %v", err)
		}
		var obj map[string]any
		if err := json.Unmarshal(raw, &obj); err != nil {
			t.Fatalf("json.Unmarshal failed: %v", err)
		}

		var missing []string
		for prop := range schema.Properties {
			// image 在无图时按上游允许为 null，Go 指针若为 omitempty 会省略；这里单独校验非 image 字段
			if prop == "image" {
				continue
			}
			if _, ok := obj[prop]; !ok {
				missing = append(missing, prop)
			}
		}
		sort.Strings(missing)
		if len(missing) > 0 {
			t.Errorf("JSON output missing schema.json keys: %v", missing)
		}
		for _, req := range schema.Required {
			if _, ok := obj[req]; !ok {
				t.Errorf("JSON output missing required key %q", req)
			}
		}
	})
}

func TestExtractManyJSON(t *testing.T) {
	batch := webxtract.ExtractMany([]string{multiFormatSampleHTML, "   "}, webxtract.Options{
		Formats: []webxtract.Format{webxtract.FormatMarkdown},
	})
	if len(batch.Results) != 2 {
		t.Fatalf("expected 2 results, got %d", len(batch.Results))
	}
	if batch.Results[0].Status != "ok" || batch.Results[0].Result == nil || batch.Results[0].Result.Markdown == nil {
		t.Errorf("expected first item ok with markdown, got %+v", batch.Results[0])
	}
	if batch.Results[1].Status != "error" || batch.Results[1].Error == nil || batch.Results[1].Error.Code != "emptyInput" {
		t.Errorf("expected second item emptyInput error, got %+v", batch.Results[1])
	}
	if _, err := json.Marshal(batch); err != nil {
		t.Errorf("batch json.Marshal failed: %v", err)
	}
}
