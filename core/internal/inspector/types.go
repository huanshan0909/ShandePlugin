package inspector

type TokenUsage struct {
	InputTokens      int64 `json:"input_tokens"`
	OutputTokens     int64 `json:"output_tokens"`
	CacheWriteTokens int64 `json:"cache_write_tokens"`
	CacheReadTokens  int64 `json:"cache_read_tokens"`
	ReasoningTokens  int64 `json:"reasoning_tokens"`
	TotalTokens      int64 `json:"total_tokens"`
}

func (u *TokenUsage) Normalize() {
	if u.TotalTokens == 0 {
		u.TotalTokens = u.InputTokens + u.OutputTokens + u.CacheWriteTokens + u.CacheReadTokens
	}
}

func (u TokenUsage) EffectiveInputTokens() int64 {
	return u.InputTokens + u.CacheWriteTokens + u.CacheReadTokens
}

func (u TokenUsage) CacheHitRate() float64 {
	eff := u.EffectiveInputTokens()
	if eff <= 0 {
		return 0
	}
	return float64(u.CacheReadTokens) / float64(eff)
}

type ContextAnatomy struct {
	SystemTokens  int64 `json:"system_tokens"`
	ToolsTokens   int64 `json:"tools_tokens"`
	HistoryTokens int64 `json:"history_tokens"`
	CurrentTokens int64 `json:"current_tokens"`
	ToolCount     int   `json:"tool_count"`
	MessageCount  int   `json:"message_count"`
}

type TimelineItem struct {
	Role     string `json:"role"`               // system, tools, user, assistant, thinking, tool_use, tool_result
	Name     string `json:"name,omitempty"`     // tool name or label
	CallID   string `json:"call_id,omitempty"`  // tool call id
	Content  string `json:"content"`            // readable text or formatted JSON
	EstToken int64  `json:"est_tokens"`         // estimated tokens for this block
	Source   string `json:"source"`             // request or response
}

type RequestAnalysis struct {
	Model              string
	Stream             bool
	ClientType         string
	SessionFingerprint string
	SessionTitle       string
	Anatomy            ContextAnatomy
	Timeline           []TimelineItem
}

type ResponseAnalysis struct {
	Model      string
	StopReason string
	Usage      TokenUsage
	Timeline   []TimelineItem
	RawSummary string
}
