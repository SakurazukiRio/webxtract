package webxtract

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/SakurazukiRio/webxtract/packages/go-webxtract/internal/dom"
)

func TestStreamingHydrationRestoreSections(t *testing.T) {
	raw := `<html><head><title>Streamed Article</title></head><body>
<article><h1>Streamed Article</h1>
<template id="B:0"></template>
<p>Closing paragraph with enough words to anchor the article structure cleanly for classification.</p>
</article>
<div hidden id="S:0"><p>First streamed section recovered statically from hidden hydration payload without executing scripts.</p></div>
<script>$RC("B:0","S:0");</script>
</body></html>`

	got := dom.TrimPage(raw, true)
	if !strings.Contains(got, "First streamed section recovered statically") {
		t.Fatalf("expected TrimPage to restore $RC hidden segment, got:\n%s", got)
	}
	if strings.Contains(got, `<template id="B:0">`) {
		t.Fatalf("expected placeholder template to be replaced")
	}

	// $RS 变体测试
	rawRS := `<html><body><template id="P:1"></template><div hidden id="S:1"><p>RS segment content</p></div><script>$RS("S:1","P:1");</script></body></html>`
	gotRS := dom.TrimPage(rawRS, true)
	if !strings.Contains(gotRS, "RS segment content") {
		t.Fatalf("expected TrimPage to restore $RS hidden segment, got:\n%s", gotRS)
	}

	res, err := Extract(raw, Options{Formats: []Format{FormatMarkdown, FormatHTML}})
	if err != nil {
		t.Fatalf("Extract failed: %v", err)
	}
	if res.Markdown == nil || !strings.Contains(*res.Markdown, "First streamed section recovered statically") {
		t.Fatalf("expected markdown to contain restored streamed section, got: %v", res.Markdown)
	}
}

func TestRichEquationsFootnotesAndHTMLAllowlist(t *testing.T) {
	raw := `<!doctype html>
<html lang="en">
<head><title>Math and Notes</title></head>
<body>
<article>
<h1>Math and Notes</h1>
<p>Consider Einstein's relation $E = mc^2$ and a MathML fraction: <math display="block"><mfrac><mi>a</mi><mi>b</mi></mfrac></math>.</p>
<p>Here is a claim with a citation<sup><a href="#fn-1" id="fnref-1">1</a></sup> and a script tag <script>alert(1)</script>.</p>
<p>Also inline delimiter math \(x^2 + y^2 = r^2\) stays intact in markdown and HTML math spans.</p>
<section class="footnotes"><ol><li id="fn-1">Primary source note. <a href="#fnref-1">↩</a></li></ol></section>
</article>
</body></html>`

	res, err := Extract(raw, Options{URL: "https://example.org/math", Formats: []Format{FormatMarkdown, FormatHTML}})
	if err != nil {
		t.Fatalf("Extract failed: %v", err)
	}
	if res.Equations == nil || len(*res.Equations) < 3 {
		t.Fatalf("expected >= 3 equations, got: %+v", res.Equations)
	}
	foundFrac := false
	for _, eq := range *res.Equations {
		if strings.Contains(eq.Latex, `\frac{a}{b}`) && eq.Display {
			foundFrac = true
		}
	}
	if !foundFrac {
		t.Fatalf("expected MathML fraction converted to \\frac{a}{b}, got: %+v", *res.Equations)
	}
	if res.Footnotes == nil || len(*res.Footnotes) != 1 || !strings.Contains((*res.Footnotes)[0].Text, "Primary source note.") {
		t.Fatalf("expected 1 footnote without backref symbol, got: %+v", res.Footnotes)
	}
	if res.Markdown == nil || !strings.Contains(*res.Markdown, "[^1]") || !strings.Contains(*res.Markdown, "[^1]: Primary source note.") {
		t.Fatalf("expected markdown footnote markers and definition, got:\n%v", *res.Markdown)
	}
	if res.HTML == nil || !strings.Contains(*res.HTML, `<section class="footnotes"><ol><li id="fn-1">`) {
		t.Fatalf("expected HTML footnotes section, got:\n%v", *res.HTML)
	}
	if !strings.Contains(*res.HTML, `<span class="math">`) {
		t.Fatalf("expected HTML math span wrapper, got:\n%v", *res.HTML)
	}
	if strings.Contains(*res.HTML, "alert(1)") || strings.Contains(*res.HTML, "<script") {
		t.Fatalf("expected script stripped from HTML output")
	}
}

func TestRichTablesSpansChartsAndDiagrams(t *testing.T) {
	raw := `<!doctype html>
<html lang="en">
<head><title>Pricing and Diagram</title></head>
<body>
<main>
<h1>Pricing and Diagram</h1>
<p>Comparison of plan features across tiers with merged header cells and accessible chart values.</p>
<table>
  <caption>Plan Comparison</caption>
  <thead><tr><th colspan="2">Plan</th><th>Price</th></tr></thead>
  <tbody>
    <tr><td>Starter</td><td>Basic</td><td>$10</td></tr>
    <tr><td>Pro</td><td>Full</td><td>$30</td></tr>
  </tbody>
</table>
<figure>
  <svg viewBox="0 0 200 100" aria-label="Quarterly Revenue">
    <title>Quarterly Revenue</title>
    <text class="axis-label" x="10" y="90">Quarter</text>
    <rect role="graphics-symbol" aria-label="Q1: 42M" x="20" y="50" width="30" height="40"></rect>
    <rect role="graphics-symbol" aria-label="Q2: 58M" x="70" y="30" width="30" height="60"></rect>
  </svg>
  <ul aria-label="Series"><li>Revenue</li></ul>
</figure>
<svg viewBox="0 0 100 50" aria-label="Simple flow"><rect x="10" y="10" width="80" height="30" onclick="evil()"/><text x="50" y="25">Flow</text></svg>
</main>
</body></html>`

	res, err := Extract(raw, Options{URL: "https://example.org/pricing", Formats: []Format{FormatMarkdown, FormatHTML}})
	if err != nil {
		t.Fatalf("Extract failed: %v", err)
	}
	if res.Markdown == nil || !strings.Contains(*res.Markdown, "Plan Comparison") || !strings.Contains(*res.Markdown, "| Plan |  | Price |") {
		t.Fatalf("expected colspan markdown table projection, got:\n%v", *res.Markdown)
	}
	if res.HTML == nil || !strings.Contains(*res.HTML, `colspan="2"`) || !strings.Contains(*res.HTML, "<caption>Plan Comparison</caption>") {
		t.Fatalf("expected semantic HTML table with colspan and caption, got:\n%v", *res.HTML)
	}
	if res.Charts == nil || len(*res.Charts) != 1 || len((*res.Charts)[0].Points) != 2 {
		t.Fatalf("expected 1 chart with 2 points, got: %+v", res.Charts)
	}
	if strings.Contains(*res.HTML, "onclick") {
		t.Fatalf("expected staticDiagram sanitizer to strip onclick event handler")
	}
}

func TestDiscussionsAndPlatformMetadata(t *testing.T) {
	t.Run("chatgpt_conversation", func(t *testing.T) {
		raw := `<html><head><title>Chat</title></head><body>
<div data-message-author-role="user"><p>How do Go slices work?</p></div>
<div data-message-author-role="assistant"><p>Slices wrap a backing array with pointer, length, and capacity.</p></div>
</body></html>`
		res, err := Extract(raw, Options{URL: "https://chatgpt.com/share/abc", Formats: []Format{FormatMarkdown}})
		if err != nil {
			t.Fatalf("Extract failed: %v", err)
		}
		if res.ExtractorType == nil || *res.ExtractorType != "discussion" {
			t.Fatalf("expected extractorType=discussion, got: %v", res.ExtractorType)
		}
		if res.Site == nil || *res.Site != "ChatGPT" {
			t.Fatalf("expected site=ChatGPT, got: %v", res.Site)
		}
		if res.Markdown == nil || !strings.Contains(*res.Markdown, "**You said**") || !strings.Contains(*res.Markdown, "**ChatGPT said**") {
			t.Fatalf("unexpected discussion markdown:\n%v", *res.Markdown)
		}
	})

	t.Run("github_issue_comments", func(t *testing.T) {
		raw := `<html><head><title>Fix bug · Issue #42 · acme/repo</title></head><body>
<div class="timeline-comment-group"><a class="author">alice</a><relative-time datetime="2026-01-10T00:00:00Z"></relative-time><div class="js-comment-body"><p>Reproduced on Go 1.27.</p></div></div>
<div class="timeline-comment-group"><a class="author">bob</a><relative-time datetime="2026-01-11T00:00:00Z"></relative-time><div class="js-comment-body"><p>Patch submitted in PR #43.</p></div></div>
</body></html>`
		res, err := Extract(raw, Options{URL: "https://github.com/acme/repo/issues/42", Formats: []Format{FormatMarkdown}})
		if err != nil {
			t.Fatalf("Extract failed: %v", err)
		}
		if res.ExtractorType == nil || *res.ExtractorType != "discussion" {
			t.Fatalf("expected extractorType=discussion, got: %v", res.ExtractorType)
		}
		if res.Site == nil || *res.Site != "GitHub - acme/repo" {
			t.Fatalf("expected site=GitHub - acme/repo, got: %v", res.Site)
		}
		if res.Markdown == nil || !strings.Contains(*res.Markdown, "## Comments") || !strings.Contains(*res.Markdown, "**bob**") {
			t.Fatalf("unexpected github markdown:\n%v", *res.Markdown)
		}
	})

	t.Run("hacker_news_thread", func(t *testing.T) {
		raw := `<html><head><title>Show HN: Tool | Hacker News</title></head><body>
<table id="hnmain">
  <tr class="fatitem"><td><span class="titleline"><a href="https://example.com/tool">Show HN: Tool</a></span><a href="user?id=founder">founder</a><span class="age" title="2026-03-01T12:00:00"></span></td></tr>
  <tr><td><span class="ind"><img width="0"></span><a href="user?id=dev1">dev1</a><span class="age" title="2026-03-01T13:00:00"><a href="item?id=101">1h</a></span><div class="commtext">Very clean implementation.</div></td></tr>
  <tr><td><span class="ind"><img width="40"></span><a href="user?id=founder">founder</a><span class="age" title="2026-03-01T14:00:00"><a href="item?id=102">30m</a></span><div class="commtext">Thanks for trying it!</div></td></tr>
</table></body></html>`
		res, err := Extract(raw, Options{URL: "https://news.ycombinator.com/item?id=100", Formats: []Format{FormatMarkdown}})
		if err != nil {
			t.Fatalf("Extract failed: %v", err)
		}
		if res.ExtractorType == nil || *res.ExtractorType != "discussion" {
			t.Fatalf("expected extractorType=discussion, got: %v", res.ExtractorType)
		}
		if res.Markdown == nil || !strings.Contains(*res.Markdown, "> > **founder**") {
			t.Fatalf("expected nested HN reply quote, got:\n%v", *res.Markdown)
		}
	})
}

func TestImageNullInRichJSONAndOmittedInTextOnly(t *testing.T) {
	raw := `<html><head><title>No Image Page</title></head><body><article><h1>No Image Page</h1><p>This article intentionally has no images, only plain prose paragraphs long enough to classify properly.</p></article></body></html>`

	richRes, err := Extract(raw, Options{Formats: []Format{FormatMarkdown}})
	if err != nil {
		t.Fatalf("Extract rich failed: %v", err)
	}
	rb, _ := json.Marshal(richRes)
	var richMap map[string]any
	if err := json.Unmarshal(rb, &richMap); err != nil {
		t.Fatalf("unmarshal rich: %v", err)
	}
	val, exists := richMap["image"]
	if !exists || val != nil {
		t.Fatalf(`expected rich JSON to contain "image": null, got exists=%v val=%v`, exists, val)
	}

	textRes, err := Extract(raw, Options{Formats: []Format{FormatText}})
	if err != nil {
		t.Fatalf("Extract text failed: %v", err)
	}
	tb, _ := json.Marshal(textRes)
	var textMap map[string]any
	if err := json.Unmarshal(tb, &textMap); err != nil {
		t.Fatalf("unmarshal text: %v", err)
	}
	if _, exists := textMap["image"]; exists {
		t.Fatalf(`expected text-only JSON to omit "image"`)
	}
}

func TestUtilityMetaBarAndBadgeIconFiltered(t *testing.T) {
	raw := `<!doctype html>
<html lang="zh-CN">
<head><title>安全事件通告 - 2Libra</title></head>
<body>
<main>
  <h1>ZeroTier 官方披露安全事件：内部网络及数据库遭未授权访问</h1>
  <div class="flex items-center flex-wrap gap-2 mb-2">
    <div class="flex items-center">
      <a href="/user/7723/about">7723</a>
      <div class="tooltip flex shrink-0 tooltip-top emoji ml-2"><img alt="讲故事的人" width="14" height="14" src="https://r2.2libra.com/badge/svg/storyteller.svg"/></div>
    </div>
    <time datetime="2026-12-25T14:34:23.515Z">昨天 22:34</time>
    <div>1 条回复</div>
    <div>27 次浏览</div>
  </div>
  <div class="prose">
    <p>关于 2026 年 12 月 21 日数据安全事件的重要通告，我们立即展开调查并迅速采取措施恢复系统环境的安全性。</p>
    <p>初步调查结果显示，内部网络及部分账单数据遭到未经授权的访问，建议受影响用户尽快轮换密钥并重建网络。</p>
    <figure><img alt="架构示意图" width="800" height="450" src="https://example.com/images/arch.png"/><figcaption>安全事件排查架构图</figcaption></figure>
  </div>
</main>
</body></html>`

	res, err := Extract(raw, Options{URL: "https://2libra.com/post/network-security/i_o2tWD", Formats: []Format{FormatMarkdown, FormatHTML}})
	if err != nil {
		t.Fatalf("Extract failed: %v", err)
	}
	md := ""
	if res.Markdown != nil {
		md = *res.Markdown
	}
	for _, noise := range []string{"storyteller.svg", "讲故事的人", "/user/7723/about", "昨天 22:34"} {
		if strings.Contains(md, noise) {
			t.Fatalf("expected metadata/badge noise %q filtered from markdown, got:\n%s", noise, md)
		}
	}
	if !strings.Contains(md, "重要通告") {
		t.Fatalf("expected article body preserved, got:\n%s", md)
	}
	if !strings.Contains(md, "arch.png") {
		t.Fatalf("expected normal article figure image preserved, got:\n%s", md)
	}
	if res.Images == nil || len(*res.Images) != 1 || (*res.Images)[0].Src != "https://example.com/images/arch.png" {
		t.Fatalf("expected only arch.png in images, got: %+v", res.Images)
	}
}

func TestNoscriptArticleFallbackAndCreditPre(t *testing.T) {
	t.Run("unwrap_noscript_article_for_csr_shell", func(t *testing.T) {
		raw := `<!doctype html><html><head><title>4G Demo</title></head><body>
<div id="ssr-news-detail-article"></div>
<noscript>
  <main><h1>新作动画公开预告</h1>
    <article class="render-content">
      <p>官方今日宣布人气动画第四季将于明年春季开播，并公开首支主视觉图与先导预告片。</p>
      <p>制作阵容方面将延续原班监督与系列构成，更多声优与播出平台信息预计在近期活动公布。</p>
      <p>此外，官方同步开启了纪念周边预购与线上特别展览，供全球粉丝参与互动。</p>
    </article>
  </main>
</noscript></body></html>`
		res, err := Extract(raw, Options{URL: "https://example.com/news/1", Formats: []Format{FormatText, FormatMarkdown}})
		if err != nil {
			t.Fatalf("Extract failed: %v", err)
		}
		if !res.IsArticle {
			t.Fatalf("expected isArticle=true after noscript unwrap, got false (conf=%.4f)", res.IsArticleConfidence)
		}
		if res.Markdown == nil || !strings.Contains(*res.Markdown, "制作阵容方面将延续原班监督") {
			t.Fatalf("expected noscript article body extracted, got:\n%v", res.Markdown)
		}
	})

	t.Run("keep_normal_page_noscript_hidden", func(t *testing.T) {
		raw := `<html><head><title>Normal</title></head><body>
<article><h1>Normal</h1>
<p>First visible paragraph with plenty of real prose content so noscript stays hidden as usual.</p>
<p>Second visible paragraph ensuring the outer DOM clearly already carries the main article text.</p>
<noscript><article><p>Fallback hidden text</p><p>Should never leak into normal SSR articles.</p></article></noscript>
</article></body></html>`
		res, err := Extract(raw, Options{Formats: []Format{FormatMarkdown}})
		if err != nil {
			t.Fatalf("Extract failed: %v", err)
		}
		if res.Markdown != nil && strings.Contains(*res.Markdown, "Should never leak") {
			t.Fatalf("expected noscript to stay hidden on normal SSR page")
		}
	})

	t.Run("image_credit_pre_rendered_as_plain_text", func(t *testing.T) {
		raw := `<html><head><title>Credit Pre</title></head><body><article><h1>Credit Pre</h1>
<pre>圖片來自：https://example.com/source</pre>
<p>這是一段正常的文章正文內容，介紹最新發表的模型與相關活動詳情，字數足夠進行分類。</p>
<pre><code class="language-go">fmt.Println("keep real code")</code></pre>
</article></body></html>`
		res, err := Extract(raw, Options{Formats: []Format{FormatMarkdown}})
		if err != nil {
			t.Fatalf("Extract failed: %v", err)
		}
		if res.Markdown == nil || strings.Contains(*res.Markdown, "```\n圖片來自") {
			t.Fatalf("expected credit <pre> not fenced as code block, got:\n%v", res.Markdown)
		}
		if res.CodeBlocks == nil || len(*res.CodeBlocks) != 1 || (*res.CodeBlocks)[0].Language != "go" {
			t.Fatalf("expected only real Go code block kept, got: %+v", res.CodeBlocks)
		}
	})
}
