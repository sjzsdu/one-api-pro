// audio.go 网关语音请求与归一化响应
// Defines speech requests and buffered audio results with billing usage.
// 版本: v0.0.29
// 日期: 2026-12-04
// 作者: Codex
package model

import "strings"

// AudioSpeechRequest 是 OpenAI speech 协议的标准请求结构，网关内部统一使用。
//
// 历史上该结构只存在于 relay/adaptor/openai 包（TextToSpeechRequest），导致
// provider 适配器拿不到强类型请求、无法做协议转换。把它上移到 relay/schema
// 后，任何渠道都可通过实现 adaptor.AudioSpeechRequester 接入原生 TTS 协议。
//
// Speed 使用指针以区分「未传」与「显式 0」——透传时应保持字段缺失，避免
// 上游把 0 解释成合法的静止语速。
//
// Instruction 是网关为情感控制新增的可选字段（火山种子 TTS 的 additions.context_texts）。
// Prompt / ContextTexts 是它的等价别名，兼容不同客户端习惯；三者按
// Instruction → Prompt → ContextTexts 的优先级取值，且原样透传，不做改写。
// 版本: v0.0.29
// 日期: 2026-12-04
type AudioSpeechRequest struct {
	Model          string   `json:"model"`
	Input          string   `json:"input"`
	Voice          string   `json:"voice,omitempty"`
	Speed          *float64 `json:"speed,omitempty"`
	ResponseFormat string   `json:"response_format,omitempty"`
	Instruction    string   `json:"instruction,omitempty"`
	Prompt         string   `json:"prompt,omitempty"`
	ContextTexts   string   `json:"context_texts,omitempty"`
}

// SpeechInstruction 返回情感控制文本，按 Instruction → Prompt → ContextTexts 取值。
// 返回原值（不 trim、不改写），仅用 TrimSpace 判断字段是否为空。
// 版本: v0.0.29
// 日期: 2026-12-04
func (r *AudioSpeechRequest) SpeechInstruction() string {
	if r == nil {
		return ""
	}
	switch {
	case strings.TrimSpace(r.Instruction) != "":
		return r.Instruction
	case strings.TrimSpace(r.Prompt) != "":
		return r.Prompt
	case strings.TrimSpace(r.ContextTexts) != "":
		return r.ContextTexts
	default:
		return ""
	}
}

// AudioSpeechResponse carries validated audio and explicit provider billing units.
// 版本: v0.0.28
// 日期: 2026-11-23
type AudioSpeechResponse struct {
	Body        []byte
	ContentType string
	Characters  *int
	TokenUsage  *Usage
}
