// audio.go 火山豆包语音合成（seed-tts-2.0）V3 原生协议转换
// Converts OpenAI speech requests to Volcengine V3 unidirectional NDJSON TTS.
// 版本: v0.0.29
// 日期: 2026-12-04
// 作者: opencode
package doubao

import (
	"bufio"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"github.com/modelbus/one-api-pro/common/client"
	"github.com/modelbus/one-api-pro/common/random"
	"github.com/modelbus/one-api-pro/relay/adaptor/openai"
	"github.com/modelbus/one-api-pro/relay/meta"
	"github.com/modelbus/one-api-pro/relay/relaymode"
	schema "github.com/modelbus/one-api-pro/relay/schema"
)

// 火山 V3 语音合成 NDJSON 响应码：0 为音频块（可能夹带 data=null 的元数据行），
// 20000000 为合成结束；其余按上游错误处理。
const (
	volcTTSSuccess = 0
	volcTTSDone    = 20000000

	// maxSpeechInstruction 是 instruction 的长度上限（Unicode 字符）。
	// 超过直接返回 400，避免把超长情感文本打到上游后才失败。
	maxSpeechInstruction = 500

	// volcTTSTimeout 是单次语音合成的上游超时。长文本合成可能超过默认的
	// 无超时连接，但不应无限等待；120s 覆盖绝大多数 1024 字符以内的请求。
	volcTTSTimeout = 120 * time.Second
)

// seedTTSFormat 把 OpenAI response_format 归一到火山 audio_params.format。
// 火山支持 wav / pcm / ogg_opus / mp3；ogg 映射到 ogg_opus，其余原样交由上游校验。
func seedTTSFormat(requestFormat string) string {
	format := strings.ToLower(strings.TrimSpace(requestFormat))
	if format == "" {
		format = "wav"
	}
	if format == "ogg" {
		return "ogg_opus"
	}
	return format
}

// seedTTSContentType 把内部音频格式映射为响应 Content-Type。
// 未知格式回退到二进制流，避免声言错误的编码。
func seedTTSContentType(format string) string {
	switch format {
	case "wav":
		return "audio/wav"
	case "mp3":
		return "audio/mpeg"
	case "pcm":
		return "audio/pcm"
	case "ogg_opus", "ogg", "opus":
		return "audio/ogg"
	default:
		return "application/octet-stream"
	}
}

// seedTTSSpeechRate 把 OpenAI speed（0.5–2.0）映射到火山 speech_rate（[-50,100]）。
// 1.0 → 0，1.07 → 7，2.0 → 100。
func seedTTSSpeechRate(speed *float64) int {
	if speed == nil {
		return 0
	}
	if math.IsNaN(*speed) || math.IsInf(*speed, 0) {
		return 0
	}
	rate := int(math.Round((*speed - 1) * 100))
	if rate < -50 {
		return -50
	}
	if rate > 100 {
		return 100
	}
	return rate
}

// volcTTSAudioParams 是火山 req_params.audio_params。
type volcTTSAudioParams struct {
	Format       string `json:"format"`
	SampleRate   int    `json:"sample_rate"`
	SpeechRate   int    `json:"speech_rate"`
	LoudnessRate int    `json:"loudness_rate"`
}

// volcTTSAdditions 是 req_params.additions 反序列化后的结构。
// 火山要求 additions 为「JSON 序列化后的字符串」，因此请求体里以 string 传递。
type volcTTSAdditions struct {
	ContextTexts []string `json:"context_texts,omitempty"`
}

// volcTTSReqParams 是火山 V3 请求的 req_params 主体。
type volcTTSReqParams struct {
	Text        string             `json:"text"`
	Speaker     string             `json:"speaker"`
	AudioParams volcTTSAudioParams `json:"audio_params"`
	Additions   string             `json:"additions,omitempty"`
}

// volcTTSRequest 是火山 V3 单向流式语音合成请求体。
type volcTTSRequest struct {
	User      map[string]string `json:"user"`
	ReqParams volcTTSReqParams  `json:"req_params"`
}

// ConvertAudioSpeechRequest 实现 adaptor.AudioSpeechRequester。
// OpenAI 扁平字段转换为火山 V3 req_params；voice 必填且直接作为 speaker 音色 ID。
// instruction（别名 prompt / context_texts）非空时写入 additions.context_texts，
// 为空时不传 additions，避免改变默认音色表现。
// 版本: v0.0.29
// 日期: 2026-12-04
func (a *Adaptor) ConvertAudioSpeechRequest(request *schema.AudioSpeechRequest) (any, error) {
	if request == nil || strings.TrimSpace(request.Input) == "" {
		return nil, errors.New("input is required")
	}
	if strings.TrimSpace(request.Voice) == "" {
		return nil, errors.New("voice is required: use a Volcengine speaker id, e.g. zh_female_vv_uranus_bigtts")
	}
	instruction := request.SpeechInstruction()
	if characters := utf8.RuneCountInString(instruction); characters > maxSpeechInstruction {
		return nil, fmt.Errorf("instruction is too long: %d characters (max %d)", characters, maxSpeechInstruction)
	}
	additions := ""
	if instruction != "" {
		encoded, err := json.Marshal(volcTTSAdditions{ContextTexts: []string{instruction}})
		if err != nil {
			return nil, fmt.Errorf("encode additions failed: %w", err)
		}
		additions = string(encoded)
	}
	format := seedTTSFormat(request.ResponseFormat)
	a.speechFormat = format
	return &volcTTSRequest{
		User: map[string]string{"uid": "one-api-pro"},
		ReqParams: volcTTSReqParams{
			Text:    request.Input,
			Speaker: request.Voice,
			AudioParams: volcTTSAudioParams{
				Format:       format,
				SampleRate:   24000,
				SpeechRate:   seedTTSSpeechRate(request.Speed),
				LoudnessRate: 0,
			},
			Additions: additions,
		},
	}, nil
}

// DoRequest 为语音合成使用独立超时（120s）；其余模式沿用 OpenAI 适配器的行为。
// 火山 V3 是流式 NDJSON，响应体由 AudioSpeechResponse 逐行消费。
// 版本: v0.0.29
// 日期: 2026-12-04
func (a *Adaptor) DoRequest(c *gin.Context, m *meta.Meta, requestBody io.Reader) (*http.Response, error) {
	if m.Mode != relaymode.AudioSpeech {
		return a.Adaptor.DoRequest(c, m, requestBody)
	}
	fullRequestURL, err := a.GetRequestURL(m)
	if err != nil {
		return nil, fmt.Errorf("get request url failed: %w", err)
	}
	req, err := http.NewRequest(c.Request.Method, fullRequestURL, requestBody)
	if err != nil {
		return nil, fmt.Errorf("new request failed: %w", err)
	}
	if err = a.SetupRequestHeader(c, req, m); err != nil {
		return nil, fmt.Errorf("setup request header failed: %w", err)
	}
	speechClient := &http.Client{Timeout: volcTTSTimeout}
	if client.HTTPClient != nil {
		speechClient.Transport = client.HTTPClient.Transport
	}
	resp, err := speechClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("do request failed: %w", err)
	}
	if resp == nil {
		return nil, errors.New("resp is nil")
	}
	if req.Body != nil {
		_ = req.Body.Close()
	}
	if c.Request.Body != nil {
		_ = c.Request.Body.Close()
	}
	return resp, nil
}

// volcTTSLine 是火山 V3 NDJSON 响应的单行结构。
type volcTTSLine struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    string `json:"data"`
	Header  struct {
		Message string `json:"message"`
	} `json:"header"`
}

// volcTTSErrorStatus 把上游业务错误码映射为对外 HTTP 状态：
// 3xxx 多为参数/音色非法（4xx），其余按上游故障（5xx）处理。
func volcTTSErrorStatus(code int) int {
	if code >= 3000 && code < 5000 {
		return http.StatusBadRequest
	}
	return http.StatusBadGateway
}

// AudioSpeechResponse 实现 adaptor.AudioSpeechHandler。
// 逐行解析 NDJSON，累积 base64 音频块；结束后回传二进制音频与字符用量。
// 版本: v0.0.29
// 日期: 2026-12-04
func (a *Adaptor) AudioSpeechResponse(c *gin.Context, resp *http.Response, m *meta.Meta) (*schema.AudioSpeechResponse, *schema.ErrorWithStatusCode) {
	defer resp.Body.Close()
	// m 保留在签名中以匹配 adaptor.AudioSpeechHandler 接口；火山 V3 的响应
	// 不依赖渠道元数据，实际音频格式由请求 audio_params.format 决定。
	_ = m

	var audio []byte
	sawDone := false
	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
readLines:
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var item volcTTSLine
		if err := json.Unmarshal([]byte(line), &item); err != nil {
			return nil, openai.ErrorWrapper(fmt.Errorf("volc tts malformed line %q: %w", truncateForError(line), err), "volc_tts_malformed_line", http.StatusBadGateway)
		}
		switch item.Code {
		case volcTTSSuccess:
			if item.Data != "" {
				chunk, err := base64.StdEncoding.DecodeString(item.Data)
				if err != nil {
					return nil, openai.ErrorWrapper(fmt.Errorf("volc tts bad audio chunk: %w", err), "volc_tts_bad_audio_chunk", http.StatusBadGateway)
				}
				audio = append(audio, chunk...)
			}
		case volcTTSDone:
			// 合成结束，忽略后续行。
			sawDone = true
			break readLines
		default:
			message := item.Message
			if strings.TrimSpace(message) == "" {
				message = item.Header.Message
			}
			if strings.TrimSpace(message) == "" {
				message = fmt.Sprintf("upstream code %d", item.Code)
			}
			return nil, openai.ErrorWrapper(errors.New(message), fmt.Sprintf("volc_tts_%d", item.Code), volcTTSErrorStatus(item.Code))
		}
	}
	if err := scanner.Err(); err != nil && !errors.Is(err, io.EOF) {
		return nil, openai.ErrorWrapper(fmt.Errorf("volc tts stream read failed: %w", err), "volc_tts_read_failed", http.StatusBadGateway)
	}
	if !sawDone {
		return nil, openai.ErrorWrapper(errors.New("volc tts stream ended before completion marker (20000000); the connection may have been interrupted"), "volc_tts_incomplete_stream", http.StatusBadGateway)
	}
	if len(audio) == 0 {
		return nil, openai.ErrorWrapper(errors.New("Volcengine TTS produced no audio"), "volc_tts_audio_empty", http.StatusBadGateway)
	}
	format := a.speechFormat
	if format == "" {
		format = "wav"
	}
	return &schema.AudioSpeechResponse{
		Body:        audio,
		ContentType: seedTTSContentType(format),
	}, nil
}

// TranslateAudioSpeechError 把上游 HTTP 级错误（非 200）转成明确的客户端错误。
// 401/403 会提示检查「语音专属 API Key」，而不是笼统的 bad response status code。
// 版本: v0.0.29
// 日期: 2026-12-04
func (a *Adaptor) TranslateAudioSpeechError(resp *http.Response) *schema.ErrorWithStatusCode {
	if resp == nil {
		return openai.ErrorWrapper(errors.New("volc tts upstream returned no response"), "volc_tts_no_response", http.StatusBadGateway)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	message := volcTTSUpstreamMessage(body)
	if message == "" {
		message = http.StatusText(resp.StatusCode)
	}
	status := resp.StatusCode
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		status = http.StatusUnauthorized
		message = fmt.Sprintf("火山语音鉴权失败（HTTP %d）：请确认渠道密钥是语音控制台/Agent Plan 企业版语音的专属 API Key（方舟大模型 key 不通用）；若 key 类型正确，则 key 可能已失效或无该音色权限。上游原文：%s", resp.StatusCode, message)
	case resp.StatusCode >= 500:
		status = http.StatusBadGateway
	}
	return openai.ErrorWrapper(errors.New(message), "volc_tts_upstream_error", status)
}

// volcTTSUpstreamMessage 从上游错误响应里提取可读 message。
// 兼容 NDJSON（code/message/header.message）、OpenAI 风格 error.message 与纯文本。
func volcTTSUpstreamMessage(body []byte) string {
	trimmed := strings.TrimSpace(string(body))
	if trimmed == "" {
		return ""
	}
	candidates := []string{trimmed}
	if firstLine, _, found := strings.Cut(trimmed, "\n"); found {
		candidates = append(candidates, strings.TrimSpace(firstLine))
	}
	for _, candidate := range candidates {
		if candidate == "" {
			continue
		}
		var line volcTTSLine
		if json.Unmarshal([]byte(candidate), &line) == nil {
			if strings.TrimSpace(line.Message) != "" {
				return line.Message
			}
			if strings.TrimSpace(line.Header.Message) != "" {
				return line.Header.Message
			}
		}
		var generic struct {
			Message string `json:"message"`
			Msg     string `json:"msg"`
			Error   struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal([]byte(candidate), &generic) == nil {
			switch {
			case strings.TrimSpace(generic.Message) != "":
				return generic.Message
			case strings.TrimSpace(generic.Msg) != "":
				return generic.Msg
			case strings.TrimSpace(generic.Error.Message) != "":
				return generic.Error.Message
			}
		}
	}
	return truncateForError(trimmed)
}

// truncateForError 截断过长的上游原文，避免错误响应体膨胀。
// 按 rune 截断，避免把 UTF-8 字符切成非法字节序列。
func truncateForError(value string) string {
	runes := []rune(value)
	if len(runes) <= 500 {
		return value
	}
	return string(runes[:500]) + "..."
}

// SpeechProbeVoice 返回渠道测试按钮使用的默认音色（官方通用女声）。
// 非种子 TTS 模型返回空串，由调用方决定是否跳过测试。
// 版本: v0.0.29
// 日期: 2026-12-04
func (a *Adaptor) SpeechProbeVoice(modelName string) string {
	if strings.HasPrefix(strings.ToLower(modelName), "seed-tts") {
		return "zh_female_shuangkuaisisi_uranus_bigtts"
	}
	return ""
}

// NewVolcTTSRequestID 为每次合成生成唯一 X-Api-Request-Id。
// 版本: v0.0.28
// 日期: 2026-11-23
func NewVolcTTSRequestID() string {
	return random.GetUUID()
}
