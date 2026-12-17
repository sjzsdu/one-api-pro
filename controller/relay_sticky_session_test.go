// relay_sticky_session_test.go 粘滞会话失败解绑与重试成功重绑
// Unbinds a sticky session when its channel fails and re-pins it to the channel that served.
// 版本: v0.0.29
// 日期: 2026-12-17
// 作者: opencode
package controller

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/modelbus/one-api-pro/channelrouter"
	"github.com/modelbus/one-api-pro/common/client"
	"github.com/modelbus/one-api-pro/common/config"
	"github.com/modelbus/one-api-pro/common/ctxkey"
	"github.com/modelbus/one-api-pro/model"
)

// setupStickyRelayFixture 建两个绑同一模型的 openai 渠道（或只有一个），
// 重置默认路由与错误链，返回本次请求的粘滞会话 key。
// Builds one or two channels bound to the same model and returns the session key.
func setupStickyRelayFixture(t *testing.T, withSecond bool) string {
	t.Helper()
	setupJobFixture(t)

	if err := model.DB.Model(&model.Channel{}).Where("id = ?", 1).Updates(map[string]any{
		"type": 1, "models": "sticky-probe", "group": "default", "key": "first-secret", "base_url": "https://first.example",
	}).Error; err != nil {
		t.Fatal(err)
	}
	if withSecond {
		second := "https://second.example"
		if err := model.DB.Create(&model.Channel{Id: 2, Name: "second", Type: 1, Status: model.ChannelStatusEnabled, Key: "second-secret", BaseURL: &second, Models: "sticky-probe", Group: "default"}).Error; err != nil {
			t.Fatal(err)
		}
	}

	cache := model.GetModelPriceCacheForTest()
	cache.Lock()
	model.SetModelPriceMapForTest(map[string]*model.ModelPrice{"sticky-probe": {ModelName: "sticky-probe", BillingType: model.BillingTypeToken, InputPrice: 2, OutputPrice: 5, Enabled: true}})
	cache.Unlock()
	t.Cleanup(func() { cache.Lock(); model.SetModelPriceMapForTest(nil); cache.Unlock() })

	oldRetries, oldSticky := config.RetryTimes, config.ChannelStickySessionEnabled
	config.RetryTimes = 1
	config.ChannelStickySessionEnabled = true
	t.Cleanup(func() {
		config.RetryTimes = oldRetries
		config.ChannelStickySessionEnabled = oldSticky
	})

	// 错误链在首次 Relay 时按当时的 DefaultRouter 固化，这里重建一次。
	// The error chain captures the router on first use; rebuild it for this test.
	oldRouter := channelrouter.DefaultRouter
	channelrouter.DefaultRouter = channelrouter.NewChannelRouter()
	oldChain := errorHandlerChain
	errorHandlerChain = nil
	t.Cleanup(func() {
		channelrouter.DefaultRouter = oldRouter
		errorHandlerChain = oldChain
	})

	return channelrouter.MakeSessionKey(1, "sticky-probe")
}

// 重试成功必须把粘滞会话改绑到真正服务的渠道：否则会话会重新钉回首试的坏渠道，
// 下一次请求的首试必然再撞一次（2026-12 反馈）。
func TestRelay_RetrySuccessRebindsStickyToServingChannel(t *testing.T) {
	sessionKey := setupStickyRelayFixture(t, true)
	channelrouter.DefaultRouter.SetStickySession(sessionKey, 1)

	var hosts []string
	client.HTTPClient = &http.Client{Transport: jobRoundTrip(func(r *http.Request) (*http.Response, error) {
		hosts = append(hosts, r.URL.Host)
		if r.URL.Host == "second.example" {
			return &http.Response{StatusCode: 200, Header: make(http.Header), Request: r,
				Body: io.NopCloser(strings.NewReader(`{"choices":[{"message":{"role":"assistant","content":"generated answer"}}],"usage":{"prompt_tokens":10,"completion_tokens":4,"total_tokens":14}}`))}, nil
		}
		return &http.Response{StatusCode: 429, Header: make(http.Header), Request: r,
			Body: io.NopCloser(strings.NewReader(`{"error":{"message":"rate limited","type":"rate_limit_error"}}`))}, nil
	})}

	c, w := jobContext(`{"model":"sticky-probe","messages":[{"role":"user","content":"hello"}]}`, 1)
	c.Request.URL.Path = "/v1/chat/completions"
	c.Set(ctxkey.ChannelID, "openai")
	c.Set(ctxkey.RequestModel, "sticky-probe")
	c.Set(ctxkey.OriginalModel, "sticky-probe")
	c.Set(ctxkey.SessionKey, sessionKey)
	Relay(c)

	if w.Code != 200 || !strings.Contains(w.Body.String(), "generated answer") {
		t.Fatalf("status=%d body=%s hosts=%v", w.Code, w.Body.String(), hosts)
	}
	if len(hosts) != 2 || hosts[0] != "workspace.example" || hosts[1] != "second.example" {
		t.Fatalf("upstream hosts = %v, want first attempt then the retry on the second channel", hosts)
	}
	if got := channelrouter.DefaultRouter.GetStickySession(sessionKey); got != 2 {
		t.Fatalf("sticky session points at #%d, want #%d that actually served the request", got, 2)
	}
}

// 所有渠道都失败时必须解除粘滞：继续钉在失败渠道上会让下一次请求首试再撞一次。
func TestRelay_AllChannelsFailedUnbindsStickySession(t *testing.T) {
	sessionKey := setupStickyRelayFixture(t, true)
	channelrouter.DefaultRouter.SetStickySession(sessionKey, 1)

	calls := 0
	client.HTTPClient = &http.Client{Transport: jobRoundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: 429, Header: make(http.Header), Request: r,
			Body: io.NopCloser(strings.NewReader(`{"error":{"message":"rate limited","type":"rate_limit_error"}}`))}, nil
	})}

	c, w := jobContext(`{"model":"sticky-probe","messages":[{"role":"user","content":"hello"}]}`, 1)
	c.Request.URL.Path = "/v1/chat/completions"
	c.Set(ctxkey.ChannelID, "openai")
	c.Set(ctxkey.RequestModel, "sticky-probe")
	c.Set(ctxkey.OriginalModel, "sticky-probe")
	c.Set(ctxkey.SessionKey, sessionKey)
	Relay(c)

	if calls != 2 {
		t.Fatalf("upstream called %d times, want both channels attempted", calls)
	}
	if w.Code != 429 {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	if got := channelrouter.DefaultRouter.GetStickySession(sessionKey); got != 0 {
		t.Fatalf("sticky session still pinned to #%d after every channel failed", got)
	}
}

// 传输层失败（结果未知、禁止重放）同样要解除粘滞，否则慢渠道会被一直钉住。
func TestRelay_TransportFailureUnbindsStickySession(t *testing.T) {
	sessionKey := setupStickyRelayFixture(t, false)
	channelrouter.DefaultRouter.SetStickySession(sessionKey, 1)

	client.HTTPClient = &http.Client{Transport: jobRoundTrip(func(r *http.Request) (*http.Response, error) {
		return nil, fmt.Errorf("Post %q: %w", r.URL.String(), context.DeadlineExceeded)
	})}

	c, w := jobContext(`{"model":"sticky-probe","messages":[{"role":"user","content":"hello"}]}`, 1)
	c.Request.URL.Path = "/v1/chat/completions"
	c.Set(ctxkey.ChannelID, "openai")
	c.Set(ctxkey.RequestModel, "sticky-probe")
	c.Set(ctxkey.OriginalModel, "sticky-probe")
	c.Set(ctxkey.SessionKey, sessionKey)
	Relay(c)

	if w.Code != 502 || !strings.Contains(w.Body.String(), "outcome_unknown") {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	if got := channelrouter.DefaultRouter.GetStickySession(sessionKey); got != 0 {
		t.Fatalf("sticky session still pinned to #%d after a transport failure", got)
	}
}
