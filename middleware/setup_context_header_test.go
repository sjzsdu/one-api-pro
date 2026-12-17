// setup_context_header_test.go 响应头暴露实际服务渠道
// Asserts X-Channel-Id / X-Provider are exposed so provider hops are diagnosable.
// 版本: v0.0.29
// 日期: 2026-12-17
// 作者: opencode
package middleware

import (
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/modelbus/one-api-pro/model"
)

func TestSetupContextForSelectedChannel_ExposesServingChannel(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("POST", "/v1/chat/completions", nil)

	channel := &model.Channel{Id: 42, Name: "openai-main", Type: 1, Key: "secret", Models: "m", Group: "default"}
	SetupContextForSelectedChannel(c, channel, "m")

	if got := w.Header().Get("X-Channel-Id"); got != "42" {
		t.Fatalf("X-Channel-Id = %q, want 42", got)
	}
	if got := w.Header().Get("X-Provider"); got != "openai" {
		t.Fatalf("X-Provider = %q, want openai", got)
	}
}
