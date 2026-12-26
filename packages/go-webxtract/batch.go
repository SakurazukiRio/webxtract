package webxtract

// BatchItemResult 表示 ExtractMany 返回的单个条目结果。
type BatchItemResult struct {
	Status string        `json:"status"`
	Result *Result       `json:"result,omitempty"`
	Error  *ExtractError `json:"error,omitempty"`
}

// BatchResult 与 JS extractMany() 返回结构对齐，按输入顺序保存结果。
type BatchResult struct {
	ModelVersion string            `json:"modelVersion"`
	Results      []BatchItemResult `json:"results"`
}

// ExtractMany 按顺序批量提取多段 HTML，并对单条错误进行隔离。
func ExtractMany(htmls []string, opts Options) BatchResult {
	results := make([]BatchItemResult, 0, len(htmls))
	for _, raw := range htmls {
		res, err := Extract(raw, opts)
		if err != nil {
			var ee *ExtractError
			if e, ok := err.(*ExtractError); ok {
				ee = e
			} else {
				ee = &ExtractError{Code: "internalError", Message: err.Error()}
			}
			results = append(results, BatchItemResult{Status: "error", Error: ee})
			continue
		}
		results = append(results, BatchItemResult{Status: "ok", Result: res})
	}
	return BatchResult{
		ModelVersion: ModelVersion,
		Results:      results,
	}
}
