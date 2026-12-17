// relay_transport_feedback_test.go 传输层超时要给渠道冷却反馈且不重放
// A timed-out channel must cool down while the unknown outcome still forbids replay.
// 版本: v0.0.29
// 日期: 2026-12-16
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

// 超时后渠道必须进冷却，否则慢渠道会一直留在候选池里被反复抽中；
// 同时 outcome_unknown 依旧禁止跨渠道重放（只尝试 1 次）。
func TestRelay_TransportTimeoutCoolsDownChannelWithoutReplay(t *testing.T) {
	setupJobFixture(t)
	cache := model.GetModelPriceCacheForTest()
	cache.Lock()
	model.SetModelPriceMapForTest(map[string]*model.ModelPrice{"uncertain-model": {ModelName: "uncertain-model", BillingType: model.BillingTypeToken, InputPrice: 2, OutputPrice: 5, Enabled: true}})
	cache.Unlock()
	t.Cleanup(func() { cache.Lock(); model.SetModelPriceMapForTest(nil); cache.Unlock() })

	oldRetries := config.RetryTimes
	config.RetryTimes = 3
	t.Cleanup(func() { config.RetryTimes = oldRetries })

	// 错误链在首次 Relay 时按当时的 DefaultRouter 固化，这里重建一次，
	// 保证 ChannelActionHandler 拿到非 nil 的 Router。
	oldRouter := channelrouter.DefaultRouter
	channelrouter.DefaultRouter = channelrouter.NewChannelRouter()
	oldChain := errorHandlerChain
	errorHandlerChain = nil
	t.Cleanup(func() {
		channelrouter.DefaultRouter = oldRouter
		errorHandlerChain = oldChain
	})

	calls := 0
	client.HTTPClient = &http.Client{Transport: jobRoundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		return nil, fmt.Errorf("Post %q: %w", r.URL.String(), context.DeadlineExceeded)
	})}

	c, w := jobContext(`{"model":"uncertain-model","messages":[{"role":"user","content":"hello"}]}`, 1)
	c.Request.URL.Path = "/v1/chat/completions"
	c.Set(ctxkey.ChannelID, "openai")
	c.Set(ctxkey.RequestModel, "uncertain-model")
	c.Set(ctxkey.OriginalModel, "uncertain-model")
	Relay(c)

	if calls != 1 {
		t.Fatalf("transport failure replayed %d times, unknown outcome must not retry", calls)
	}
	if w.Code != 502 || !strings.Contains(w.Body.String(), "outcome_unknown") || w.Header().Get("x-should-retry") != "false" {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	if !channelrouter.DefaultRouter.IsInCooldown(1) {
		t.Fatal("timed-out channel should cool down so the next request does not re-roll it")
	}
	var channel model.Channel
	if err := model.DB.First(&channel, 1).Error; err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(channel.LastError, "502") {
		t.Fatalf("last_error = %q, want the upstream failure recorded", channel.LastError)
	}
}

// 上游 5xx 在本项目里按「执行结果未知」处理（禁止重放），但它不带传输层
// 特征，因此不能给渠道降温，否则会误伤抖动中的好渠道。
func TestRelay_Upstream500DoesNotCoolChannel(t *testing.T) {
	setupJobFixture(t)
	cache := model.GetModelPriceCacheForTest()
	cache.Lock()
	model.SetModelPriceMapForTest(map[string]*model.ModelPrice{"uncertain-model": {ModelName: "uncertain-model", BillingType: model.BillingTypeToken, InputPrice: 2, OutputPrice: 5, Enabled: true}})
	cache.Unlock()
	t.Cleanup(func() { cache.Lock(); model.SetModelPriceMapForTest(nil); cache.Unlock() })

	oldRetries := config.RetryTimes
	config.RetryTimes = 3
	t.Cleanup(func() { config.RetryTimes = oldRetries })

	oldRouter := channelrouter.DefaultRouter
	channelrouter.DefaultRouter = channelrouter.NewChannelRouter()
	oldChain := errorHandlerChain
	errorHandlerChain = nil
	t.Cleanup(func() {
		channelrouter.DefaultRouter = oldRouter
		errorHandlerChain = oldChain
	})

	calls := 0
	client.HTTPClient = &http.Client{Transport: jobRoundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: 500, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"error":{"message":"upstream internal error"}}`))}, nil
	})}

	c, w := jobContext(`{"model":"uncertain-model","messages":[{"role":"user","content":"hello"}]}`, 1)
	c.Request.URL.Path = "/v1/chat/completions"
	c.Set(ctxkey.ChannelID, "openai")
	c.Set(ctxkey.RequestModel, "uncertain-model")
	c.Set(ctxkey.OriginalModel, "uncertain-model")
	Relay(c)

	if calls != 1 {
		t.Fatalf("5xx executed %d times, unknown outcome must not retry", calls)
	}
	if w.Code != 502 || !strings.Contains(w.Body.String(), "outcome_unknown") {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	if channelrouter.DefaultRouter.IsInCooldown(1) {
		t.Fatal("non-transport failure must not cool the channel down")
	}
}
