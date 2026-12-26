# go-webxtract

Webxtract v10.4（对应 `packages/dom-extractor` v0.0.7）的纯 Go（Zero CGO）全功能移植版。内嵌从 `packages/dom-extractor/dist/index.js` 提取的完整 10 头量化 GBDT 模型权重（`internal/model/weights/v10_4.bin`，解压后 12,388 字节，通过 `//go:embed` 直接打包进二进制，零外部 ML/JS 运行时依赖）。

## 目录结构

- `webxtract.go` — 对外 API：`Extract`、`Options`（含可选 `Extractors` 插件钩子）、`Result`、`Format`、`ExtractError`、自定义 `MarshalJSON`（富输出模式固定输出 `"image": null`，纯文本模式省略富字段）以及对齐 `frontmatter.js` 的 YAML Frontmatter。
- `extractor.go` — 可选的纯本地站点专属提取器接口 `SiteExtractor`（借鉴 Defuddle `extractor-registry`，未接管时无缝回退通用 v10.4 管线）。
- `edges.go` — 正文边界与恢复流水线：`pageScore`、`recoverProse`、`continueSection`、`restoreProse`、`articleEdges`、`trimDetached`、`isBoilerplateNode`、`articleContent`、`documentRoot`、`selectDocumentRange`。
- `refine.go` — 完整元数据与平台校准（对齐 `refineMetadata` 与平台覆写）：作者归属过滤、JSON-LD Person 全名补全、头像/合著作者回退、标题回退修正、aside 日期修正，以及 ChatGPT / GitHub Issue·PR / Reddit / Hacker News / Gmail / Mastodon / X·Twitter / Steam 规则。
- `batch.go` — 对外 API：`ExtractMany`（保持输入顺序，单条错误隔离）。
- `internal/model` — 纯 Go 实现的 10 头 v10.4 GBDT 森林解码与推理引擎（`page`、`title`、`author`、`date`、`root`、`semantic`、`structure`、`complete`、`passage`、`intent`）。
- `internal/dom` — `TrimPage` 辅助节点裁剪、`RestoreSections`（对齐 `stream.js` 的 Next.js/React `$RC`/`$RS` 静态流式回填）、先序 DOM 树构建、`NodeContext` 语义/隐藏/噪声标记、anti-FOUC 恢复、`WordCount` 以及 `ExtractBlocks` 原子块切分。
- `internal/meta` — 多语言日期解析（含中文年月日、法语、时间戳、月年格式与快速月份预筛）、`StripSiteName` 标题去站名、OG/Twitter/Meta 提取以及支持 `@graph`/`@id` 解析的宽松 JSON-LD 提取。
- `internal/features` — `Key`（NFKC 归一化）、70 维 `author`、48 维 `title`/`date`、14 维 `intent`、99 槽 `body` / 32 槽 `root` 特征向量，以及 `match.go` 零正则高频特征匹配辅助函数。
- `internal/render` — 完整富渲染管线（对齐 `packages/dom-extractor/src/*.js`）：
  - `render.go` — `RenderDocument`、`SpanRange`、图片候选与去重、内嵌媒体转换、BBCode 公告解析。
  - `equations.go` — LaTeX/KaTeX/MathML/MathJax CHTML 公式提取与转译。
  - `notes.go` — `CollectNotes` 脚注、LaTeXML 参考文献、内联脚注、命名锚点多条脚注与续段收集。
  - `discussions.go` — ChatGPT、Discourse 论坛（借鉴 Defuddle）、GitHub、Gmail、Mastodon、Reddit、Hacker News 与 X/Twitter 讨论线程解析。
  - `table.go` — 原生/ARIA/CSS 网格表格提取、`colspan`/`rowspan` 投影、移动端重复行去重与 `tableMarkup` 安全 HTML 生成。
  - `diagram.go` — `staticDiagram` 静态 SVG 安全重建（剔除脚本、外链、事件与动画）。
  - `data.go` — `chartData` 图表标注数据与 `comparisonTables` 价格对比表恢复。
  - `cleanup.go` / `byline.go` / `metadata.go` / `utils.go` / `html.go` — 控件/装饰过滤、冗余署名与头像去重、元数据汇总、代码块 Tab 预览以及受限安全 HTML 渲染器（含脚注 `<section class="footnotes">` 与 `<span class="math">`）。

## 使用示例

```go
res, err := webxtract.Extract(rawHTML, webxtract.Options{
    URL:     "https://example.org/blog/batched-writes",
    Formats: []webxtract.Format{webxtract.FormatText, webxtract.FormatMarkdown, webxtract.FormatHTML},
})
```

## 验证与基准测试命令

```sh
go test -v ./...
go vet ./...
# 可选：针对本地缓存真实网页运行基准测试
WEBXTRACT_LIVE_DIR=/path/to/htmls go test -run=^$ -bench=BenchmarkExtractLive -benchmem .
```

## 实测结果（对比上游 `packages/dom-extractor/dist/index.js`）

### 1. 对拍准确性
- **10 头 GBDT 权重推理**（`internal/model`）：10 头 × 5 组确定性向量误差均 `< 1e-12`。
- **端到端合成样本**（`testdata/extract_parity.json`）：`english_blog`、`chinese_news`、`code_and_list`、`product_page_non_article` 全部通过。
- **专项功能测试**（`rich_features_test.go`、`site_extractor_test.go`）：流式水合 `$RC`/`$RS`、`<noscript>` 兜底正文解包、公式（`$...$`/`\(...\)`/MathML `\frac`）、脚注与 HTML `<section class="footnotes">`、合并单元格表格、SVG 图表与 `onclick` 清洗、ChatGPT/Discourse/GitHub/HN 讨论线程、徽章/小图标与 CDN 尺寸参数过滤、`h1` 邻近元信息栏窗口清理、`SiteExtractor` 接管/回退以及 `"image": null` JSON 契约全部通过。
- **真实网页验证**：
  - `go_blog`（65.9 KB）：`isArticle=true (0.9771)`、`titleConfidence=0.9849`、`blocks=94/94`、`images=36/36`。
  - `ruanyifeng_cn`（110.5 KB）：`isArticle=true (0.9571)`、`titleConfidence=0.7330`（修正 UTF-8/字符数口径后与 JS 精确一致）、`blocks=167/167`、`images=42/42`、`markdownBytes=22,763 B`（与 JS 0 字节差异），且正确提取出真实作者 `["阮一峰"]`（上游 JS 返回 `[]`）。
  - `gofmt`（37.2 KB）：`isArticle=true (0.9575)`、`titleConfidence=0.9470`、`blocks=28/28`、`images=0/0`、`markdownBytes=4,346 B`（与 JS 0 字节差异）、`wordCount=579/579`。

### 2. 性能基准（Windows 本机，`i5-4570`，已预热）
经 `pprof` 定位并消除 `features.Build`、`meta.ExtractDateMentions`、`dom.context` 与 `render.RenderDocument` 中的热点 `(?i)` 正则回溯与空白折叠正则后：

| 页面 (HTML 大小) | 模式 | Bun (JS) p50 / p95 | Go 优化前 p50 | Go 优化后 p50 / p95 | `go test -bench` 均值 |
| :--- | :--- | :---: | :---: | :---: | :---: |
| `go_blog` (65.9 KB) | `text` | 6.28 / 11.26 ms | 12.39 ms | **5.98** / 10.35 ms | 6.76 ms (`975 KB/op`) |
| `go_blog` (65.9 KB) | `text+md+html` | 13.68 / 34.76 ms | 17.44 ms | 18.28 / **22.96 ms** | 22.96 ms (`3.8 MB/op`) |
| `ruanyifeng_cn` (110.5 KB) | `text` | 12.97 / 19.34 ms | 51.81 ms | 21.18 / 33.85 ms | 25.37 ms (`3.9 MB/op`) |
| `ruanyifeng_cn` (110.5 KB) | `text+md+html` | 24.49 / 74.56 ms | 62.59 ms | 30.04 / **37.77 ms** | 31.18 ms (`6.1 MB/op`) |
| `gofmt` (37.2 KB) | `text` | 3.67 / 33.78 ms | 4.57 ms | **3.53** / **7.61 ms** | 3.61 ms (`350 KB/op`) |
| `gofmt` (37.2 KB) | `text+md+html` | 5.07 / 13.71 ms | 8.20 ms | 6.55 / **8.53 ms** | 7.30 ms (`1.0 MB/op`) |

*(注：优化后 Go 在 `go_blog`/`gofmt` 的纯文本 p50 上已反超预热后的 Bun，在全部 3 个页面的 rich 模式 p95 尾延迟上均明显低于 Bun；同时在真实服务场景中还具备零 JS 运行时启动、Zero CGO、单二进制部署与原生 goroutine 并发优势。)*
