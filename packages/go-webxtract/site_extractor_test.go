package webxtract

import (
	"strings"
	"testing"
)

type stubExtractor struct {
	name    string
	match   string
	handled bool
	title   string
}

func (s *stubExtractor) Name() string { return s.name }
func (s *stubExtractor) Match(pageURL, _ string) bool {
	return strings.Contains(pageURL, s.match)
}
func (s *stubExtractor) Extract(_ string, _ Options) (*Result, bool, error) {
	if !s.handled {
		return nil, false, nil
	}
	t := s.title
	md := "# " + t
	et := "article"
	return &Result{
		ModelVersion:      ModelVersion,
		IsArticle:         true,
		Title:             &t,
		Markdown:          &md,
		ExtractorType:     &et,
		Authors:           []string{},
		AuthorConfidences: []float64{},
		BodyBlockIDs:      []int{},
	}, true, nil
}

func TestSiteExtractorHookAndFallback(t *testing.T) {
	raw := `<html><head><title>Fallback Page</title></head><body><article><h1>Fallback Page</h1><p>This article provides enough readable text for the default GBDT extraction pipeline to run smoothly.</p></article></body></html>`

	t.Run("custom_extractor_takes_over", func(t *testing.T) {
		res, err := Extract(raw, Options{
			URL:        "https://bilibili.com/video/BV1xx411c7mD",
			Formats:    []Format{FormatMarkdown},
			Extractors: []SiteExtractor{&stubExtractor{name: "bilibili", match: "bilibili.com", handled: true, title: "B站测试视频"}},
		})
		if err != nil {
			t.Fatalf("Extract failed: %v", err)
		}
		if res.Title == nil || *res.Title != "B站测试视频" {
			t.Fatalf("expected custom extractor title, got: %v", res.Title)
		}
	})

	t.Run("unhandled_extractor_falls_back", func(t *testing.T) {
		res, err := Extract(raw, Options{
			URL:        "https://bilibili.com/opus/123",
			Formats:    []Format{FormatMarkdown},
			Extractors: []SiteExtractor{&stubExtractor{name: "bilibili", match: "bilibili.com", handled: false}},
		})
		if err != nil {
			t.Fatalf("Extract failed: %v", err)
		}
		if res.Title == nil || *res.Title != "Fallback Page" {
			t.Fatalf("expected fallback title, got: %v", res.Title)
		}
	})
}

func TestDefuddleSmallImagesAndMetaBlockWindow(t *testing.T) {
	raw := `<!doctype html>
<html lang="zh-CN">
<head><title>Defuddle 清洗测试</title><meta property="article:published_time" content="2026-12-26"/></head>
<body>
<main>
  <h1>Defuddle 清洗规则验证标题</h1>
  <div class="text-sm text-gray-500"><span>置顶公告</span></div>
  <div class="flex items-center gap-2">
    <time datetime="2026-12-26T10:00:00Z">2026-12-26</time>
    <span>阅读 3 分钟</span>
  </div>
  <div class="prose">
    <p>这是正文第一段，包含足够长的完整中文叙述用于验证元信息栏与各类小图标的精准剔除效果。</p>
    <p><img alt="内联小图标" style="width: 28px; height: 28px" src="https://example.com/icon28.png"/>正文第二段保留。</p>
    <p><img alt="CDN小图" src="https://cdn.example.com/avatar.png?w=32"/>正文第三段保留。</p>
    <p><img alt="\alpha + \beta" width="24" height="16" src="https://example.com/formula.png"/></p>
    <figure><img alt="正常插图" width="800" height="600" src="https://example.com/photo.jpg"/><figcaption>正文配图</figcaption></figure>
  </div>
</main>
</body></html>`

	res, err := Extract(raw, Options{URL: "https://example.com/defuddle-test", Formats: []Format{FormatMarkdown}})
	if err != nil {
		t.Fatalf("Extract failed: %v", err)
	}
	md := ""
	if res.Markdown != nil {
		md = *res.Markdown
	}
	for _, noise := range []string{"icon28.png", "avatar.png?w=32", "阅读 3 分钟"} {
		if strings.Contains(md, noise) {
			t.Fatalf("expected %q filtered, got:\n%s", noise, md)
		}
	}
	if !strings.Contains(md, "photo.jpg") {
		t.Fatalf("expected figure photo.jpg preserved, got:\n%s", md)
	}
	if !strings.Contains(md, "正文第一段") || !strings.Contains(md, "正文第二段") {
		t.Fatalf("expected prose paragraphs preserved, got:\n%s", md)
	}
}

func TestDiscourseForumExtraction(t *testing.T) {
	raw := `<!doctype html>
<html>
<head>
  <meta name="generator" content="Discourse 3.3.0"/>
  <meta property="og:site_name" content="ACG 讨论社区"/>
  <title>新作动画观后感 - ACG 讨论社区</title>
</head>
<body>
  <h1 class="fancy-title">新作动画观后感</h1>
  <div class="topic-post topic-owner">
    <span class="creator">楼主A</span>
    <time datetime="2026-12-20T08:00:00Z">Dec 20</time>
    <div class="post"><p>第一话作画和配乐都很惊艳，分镜节奏也非常舒服。</p></div>
  </div>
  <div class="topic-post">
    <span class="creator">回复者B</span>
    <time datetime="2026-12-21T09:00:00Z">Dec 21</time>
    <div class="post"><p>同意！结尾的 ED 切换简直神来之笔。</p></div>
  </div>
</body></html>`

	res, err := Extract(raw, Options{URL: "https://forum.example.com/t/anime-review/123", Formats: []Format{FormatMarkdown}})
	if err != nil {
		t.Fatalf("Extract failed: %v", err)
	}
	if res.ExtractorType == nil || *res.ExtractorType != "discussion" {
		t.Fatalf("expected extractorType=discussion, got: %v", res.ExtractorType)
	}
	if res.Markdown == nil || !strings.Contains(*res.Markdown, "第一话作画和配乐") || !strings.Contains(*res.Markdown, "## Comments") || !strings.Contains(*res.Markdown, "**回复者B**") {
		t.Fatalf("unexpected discourse markdown:\n%v", res.Markdown)
	}
}
