// audio_test.go 火山豆包 V3 语音合成协议转换单测
// Unit tests for Volcengine V3 speech request and NDJSON response conversion.
// 版本: v0.0.28
// 日期: 2026-11-23
// 作者: opencode
package doubao

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/modelbus/one-api-pro/relay/meta"
	"github.com/modelbus/one-api-pro/relay/relaymode"
	schema "github.com/modelbus/one-api-pro/relay/schema"
)

func TestConvertAudioSpeechRequest(t *testing.T) {
	speed := 1.07
	a := &Adaptor{}
	converted, err := a.ConvertAudioSpeechRequest(&schema.AudioSpeechRequest{
		Model:          "seed-tts-2.0",
		Input:          "你好，欢迎使用语音合成。",
		Voice:          "zh_female_vv_uranus_bigtts",
		ResponseFormat: "mp3",
		Speed:          &speed,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	body, ok := converted.(*volcTTSRequest)
	if !ok {
		t.Fatalf("unexpected type %T", converted)
	}
	if body.ReqParams.Speaker != "zh_female_vv_uranus_bigtts" {
		t.Fatalf("speaker mismatch: %q", body.ReqParams.Speaker)
	}
	if body.ReqParams.AudioParams.Format != "mp3" {
		t.Fatalf("format mismatch: %q", body.ReqParams.AudioParams.Format)
	}
	if body.ReqParams.AudioParams.SpeechRate != 7 {
		t.Fatalf("speech rate mismatch: %d", body.ReqParams.AudioParams.SpeechRate)
	}
	if body.User["uid"] == "" {
		t.Fatal("user uid is empty")
	}
}

func TestConvertAudioSpeechRequestRejectsMissingVoice(t *testing.T) {
	a := &Adaptor{}
	if _, err := a.ConvertAudioSpeechRequest(&schema.AudioSpeechRequest{Input: "hi"}); err == nil {
		t.Fatal("expected error for missing voice")
	}
}

func TestSeedTTSFormatAndSpeechRate(t *testing.T) {
	if got := seedTTSFormat("ogg"); got != "ogg_opus" {
		t.Fatalf("ogg mapping mismatch: %q", got)
	}
	if got := seedTTSFormat(""); got != "wav" {
		t.Fatalf("default format mismatch: %q", got)
	}
	zero := 0.5
	two := 2.0
	if got := seedTTSSpeechRate(&zero); got != -50 {
		t.Fatalf("min rate mismatch: %d", got)
	}
	if got := seedTTSSpeechRate(&two); got != 100 {
		t.Fatalf("max rate mismatch: %d", got)
	}
	if got := seedTTSSpeechRate(nil); got != 0 {
		t.Fatalf("nil rate mismatch: %d", got)
	}
}

func TestVolcTTSRequestIDIsUUID(t *testing.T) {
	first, second := NewVolcTTSRequestID(), NewVolcTTSRequestID()
	if first == "" || second == "" || first == second {
		t.Fatalf("request ids must be unique non-empty: %q %q", first, second)
	}
}

func TestAudioSpeechResponseParsesNDJSON(t *testing.T) {
	// NDJSON: 元数据行(data=null) → 两个音频块 → 结束码。
	lines := []string{
		`{"code":0,"data":null,"sequence":-1}`,
		`{"code":0,"data":"` + "UklGRg==" + `"}`, // "RIFF" base64
		`{"code":0,"data":"` + "ZmFrZQ==" + `"}`, // "fake" base64
		`{"code":20000000,"message":"Success"}`,
		`{"code":0,"data":"should-be-ignored"}`,
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(strings.Join(lines, "\n")))
	}))
	defer srv.Close()

	resp, err := http.Get(srv.URL)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	defer resp.Body.Close()

	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	a := &Adaptor{}
	result, respErr := a.AudioSpeechResponse(c, resp, &meta.Meta{})
	if respErr != nil {
		t.Fatalf("unexpected response error: %v", respErr)
	}
	if string(result.Body) != "RIFFfake" {
		t.Fatalf("audio bytes mismatch: %q", string(result.Body))
	}
	if result.ContentType != "audio/wav" {
		t.Fatalf("content type mismatch: %q", result.ContentType)
	}
}

func TestAudioSpeechResponseSurfacesUpstreamError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"code":3050,"message":"音色不存在","header":{"message":"voice not found"}}`))
	}))
	defer srv.Close()

	resp, err := http.Get(srv.URL)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	defer resp.Body.Close()

	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	a := &Adaptor{}
	_, respErr := a.AudioSpeechResponse(c, resp, &meta.Meta{})
	if respErr == nil {
		t.Fatal("expected error for upstream code 3050")
	}
	var payload map[string]any
	if jsonErr := json.Unmarshal([]byte(respErr.Error.Message), &payload); jsonErr == nil {
		_ = payload
	}
}

func TestConvertAudioSpeechRequestInstruction(t *testing.T) {
	tests := []struct {
		name        string
		request     schema.AudioSpeechRequest
		wantContext string
		wantAbsent  bool
	}{
		{
			name:        "instruction field",
			request:     schema.AudioSpeechRequest{Input: "hi", Voice: "v", Instruction: "用热情兴奋的语气"},
			wantContext: "用热情兴奋的语气",
		},
		{
			name:        "prompt alias",
			request:     schema.AudioSpeechRequest{Input: "hi", Voice: "v", Prompt: "用冷静审视的语气"},
			wantContext: "用冷静审视的语气",
		},
		{
			name:        "context_texts alias",
			request:     schema.AudioSpeechRequest{Input: "hi", Voice: "v", ContextTexts: "轻声细语"},
			wantContext: "轻声细语",
		},
		{
			name:       "empty instruction omits additions",
			request:    schema.AudioSpeechRequest{Input: "hi", Voice: "v"},
			wantAbsent: true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			a := &Adaptor{}
			converted, err := a.ConvertAudioSpeechRequest(&tc.request)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			body := converted.(*volcTTSRequest)
			if tc.wantAbsent {
				if body.ReqParams.Additions != "" {
					t.Fatalf("additions should be omitted, got %q", body.ReqParams.Additions)
				}
				return
			}
			var additions volcTTSAdditions
			if err := json.Unmarshal([]byte(body.ReqParams.Additions), &additions); err != nil {
				t.Fatalf("additions is not a JSON string: %v (%q)", err, body.ReqParams.Additions)
			}
			if len(additions.ContextTexts) != 1 || additions.ContextTexts[0] != tc.wantContext {
				t.Fatalf("context_texts mismatch: %#v", additions.ContextTexts)
			}
		})
	}
}

func TestConvertAudioSpeechRequestInstructionLimit(t *testing.T) {
	a := &Adaptor{}
	maxInstruction := strings.Repeat("字", maxSpeechInstruction)
	if _, err := a.ConvertAudioSpeechRequest(&schema.AudioSpeechRequest{Input: "hi", Voice: "v", Instruction: maxInstruction}); err != nil {
		t.Fatalf("500-char instruction should be accepted: %v", err)
	}
	tooLong := strings.Repeat("字", maxSpeechInstruction+1)
	if _, err := a.ConvertAudioSpeechRequest(&schema.AudioSpeechRequest{Input: "hi", Voice: "v", Instruction: tooLong}); err == nil {
		t.Fatal("expected error for instruction over 500 characters")
	}
}

func TestAudioSpeechResponseHonorsRequestedFormat(t *testing.T) {
	a := &Adaptor{speechFormat: "mp3"}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("{\"code\":0,\"data\":\"ZmFrZQ==\"}\n{\"code\":20000000}\n"))
	}))
	defer srv.Close()
	resp, err := http.Get(srv.URL)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	defer resp.Body.Close()
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	result, respErr := a.AudioSpeechResponse(c, resp, &meta.Meta{})
	if respErr != nil {
		t.Fatalf("unexpected response error: %v", respErr)
	}
	if result.ContentType != "audio/mpeg" {
		t.Fatalf("content type mismatch: %q", result.ContentType)
	}
}

func TestAudioSpeechResponseRejectsIncompleteStream(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// 只有音频块，没有 20000000 结束码：模拟连接被中断。
		_, _ = w.Write([]byte(`{"code":0,"data":"UklGRg=="}`))
	}))
	defer srv.Close()
	resp, err := http.Get(srv.URL)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	defer resp.Body.Close()
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	a := &Adaptor{}
	if _, respErr := a.AudioSpeechResponse(c, resp, &meta.Meta{}); respErr == nil {
		t.Fatal("expected error for stream without completion marker")
	}
}

func TestAudioSpeechResponseRejectsNonJSONLine(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("<html>gateway error</html>\n"))
	}))
	defer srv.Close()
	resp, err := http.Get(srv.URL)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	defer resp.Body.Close()
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	a := &Adaptor{}
	_, respErr := a.AudioSpeechResponse(c, resp, &meta.Meta{})
	if respErr == nil || !strings.Contains(respErr.Error.Message, "gateway error") {
		t.Fatalf("expected malformed-line error carrying upstream text, got %#v", respErr)
	}
}

func TestAudioSpeechResponseMapsVoiceErrorTo400(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"code":3050,"message":"音色不存在"}`))
	}))
	defer srv.Close()
	resp, err := http.Get(srv.URL)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	defer resp.Body.Close()
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	a := &Adaptor{}
	_, respErr := a.AudioSpeechResponse(c, resp, &meta.Meta{})
	if respErr == nil {
		t.Fatal("expected voice error")
	}
	if respErr.StatusCode != http.StatusBadRequest {
		t.Fatalf("voice error should map to 400, got %d", respErr.StatusCode)
	}
	if respErr.Error.Message != "音色不存在" {
		t.Fatalf("upstream message must pass through unchanged, got %q", respErr.Error.Message)
	}
}

func TestTranslateAudioSpeechErrorAuthHint(t *testing.T) {
	a := &Adaptor{}
	resp := &http.Response{
		StatusCode: http.StatusUnauthorized,
		Body:       io.NopCloser(strings.NewReader(`{"code":401,"message":"invalid api key"}`)),
	}
	respErr := a.TranslateAudioSpeechError(resp)
	if respErr == nil || respErr.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 translation, got %#v", respErr)
	}
	if !strings.Contains(respErr.Error.Message, "专属 API Key") {
		t.Fatalf("message should hint the speech-only key type: %q", respErr.Error.Message)
	}
}

func TestSetupRequestHeaderUsesResolvedActualModel(t *testing.T) {
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request, _ = http.NewRequest(http.MethodPost, "/v1/audio/speech", nil)
	a := &Adaptor{}
	req, _ := http.NewRequest(http.MethodPost, volcTTSEndpoint, nil)
	// OriginModelName=doubao-tts（别名），ActualModelName=seed-tts-2.0（真实模型）。
	m := &meta.Meta{Mode: relaymode.AudioSpeech, APIKey: "speech-key", OriginModelName: "doubao-tts", ActualModelName: "seed-tts-2.0"}
	if err := a.SetupRequestHeader(c, req, m); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := req.Header.Get("X-Api-Resource-Id"); got != "seed-tts-2.0" {
		t.Fatalf("resource id must use resolved model, got %q", got)
	}
	if got := req.Header.Get("X-Api-Key"); got != "speech-key" {
		t.Fatalf("api key header mismatch: %q", got)
	}
}

func TestVolcTTSEndpointOverride(t *testing.T) {
	if got := volcTTSEndpointFor(""); got != volcTTSEndpoint {
		t.Fatalf("empty base URL should use default endpoint: %q", got)
	}
	if got := volcTTSEndpointFor("https://ark.cn-beijing.volces.com/api/v3"); got != volcTTSEndpoint {
		t.Fatalf("ark base URL should use default TTS endpoint: %q", got)
	}
	if got := volcTTSEndpointFor("https://openspeech.bytedance.com"); got != volcTTSEndpoint {
		t.Fatalf("host override should append V3 path: %q", got)
	}
	custom := "https://tts-proxy.example.com/api/v3/tts/unidirectional"
	if got := volcTTSEndpointFor(custom); got != custom {
		t.Fatalf("full endpoint override should be used as-is: %q", got)
	}
}

func TestGetRequestURLAudioSpeech(t *testing.T) {
	a := &Adaptor{}
	url, err := a.GetRequestURL(&meta.Meta{Mode: relaymode.AudioSpeech, BaseURL: "https://ark.cn-beijing.volces.com/api/plan"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if url != volcTTSEndpoint {
		t.Fatalf("unexpected TTS endpoint: %q", url)
	}
}
