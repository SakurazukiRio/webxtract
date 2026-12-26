package webxtract

// SiteExtractor 定义可选的站点专属提取钩子（对齐 Defuddle extractor-registry 设计思路，
// 但严格保持纯本地执行、零网络 IO）。
//
// 调用顺序：在 Extract 校验 HTML 非空与体积后，按 Options.Extractors 顺序逐个调用 Match；
// 首个返回 Match==true 且 Extract 返回 handled==true 的提取器结果将直接作为最终输出，
// 否则无缝回退至通用 v10.4 机器学习提取管线。
type SiteExtractor interface {
	// Name 返回提取器标识名称，用于日志与调试定位。
	Name() string
	// Match 判断当前 URL 与原始 HTML 是否适用于该提取器。
	Match(pageURL string, rawHTML string) bool
	// Extract 执行纯本地站点专属解析；若无法处理则返回 (nil, false, nil) 触发回退。
	Extract(rawHTML string, opts Options) (*Result, bool, error)
}
