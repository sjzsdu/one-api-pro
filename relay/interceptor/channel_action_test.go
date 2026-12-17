// channel_action_test.go 渠道失败处置回归：超时冷却与 401 降级冷却
// Regression tests for transport-failure cooldown and the auto-disable-off fallback.
// 版本: v0.0.29
// 日期: 2026-12-16
// 作者: opencode
package interceptor

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/modelbus/one-api-pro/channelrouter"
	"github.com/modelbus/one-api-pro/common/config"
	dbmodel "github.com/modelbus/one-api-pro/model"
	relaymodel "github.com/modelbus/one-api-pro/relay/schema"
	"gorm.io/gorm"
)

// newChannelActionFixture 建内存库 + 单渠道 + 带 Router 的 handler。
// Builds an in-memory channel row and a handler wired to a fresh router.
func newChannelActionFixture(t *testing.T) (*ChannelActionHandler, *channelrouter.ChannelRouter) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { sqlDB.Close() })
	if err := db.AutoMigrate(&dbmodel.Channel{}); err != nil {
		t.Fatal(err)
	}
	db.Create(&dbmodel.Channel{Id: 11, Name: "action-test", Type: 1, Status: dbmodel.ChannelStatusEnabled, Models: "m", Group: "default"})
	oldDB := dbmodel.DB
	dbmodel.DB = db
	t.Cleanup(func() { dbmodel.DB = oldDB })
	router := channelrouter.NewChannelRouter()
	return &ChannelActionHandler{Router: router}, router
}

func newActionContext(status int, code any, message string) *ErrorContext {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	return &ErrorContext{
		GinContext: c,
		StatusCode: status,
		OriginalError: &relaymodel.ErrorWithStatusCode{
			Error:      relaymodel.Error{Message: message, Code: code},
			StatusCode: status,
		},
		ChannelId:       11,
		ChannelName:     "action-test",
		CooldownSeconds: 60,
	}
}

// 自动禁用关闭时，401 不能既不禁用也不冷却——否则坏渠道永远留在候选池里，
// 每次请求都等概率抽中它（2026-12 反馈）。
func TestChannelAction_401WithoutAutoDisableCoolsDown(t *testing.T) {
	handler, router := newChannelActionFixture(t)
	oldAuto := config.AutomaticDisableChannelEnabled
	config.AutomaticDisableChannelEnabled = false
	t.Cleanup(func() { config.AutomaticDisableChannelEnabled = oldAuto })

	handler.Handle(newActionContext(http.StatusUnauthorized, "invalid_api_key", "invalid api key"))

	if !router.IsInCooldown(11) {
		t.Fatal("401 channel should cool down when auto-disable is off")
	}
	var channel dbmodel.Channel
	if err := dbmodel.DB.First(&channel, 11).Error; err != nil {
		t.Fatal(err)
	}
	if channel.Status != dbmodel.ChannelStatusEnabled {
		t.Fatalf("channel status = %d, auto-disable is off so status must stay enabled", channel.Status)
	}
	if channel.LastError == "" {
		t.Fatal("last_error should record the upstream 401")
	}
}

// 超时（outcome_unknown + deadline exceeded）用专用的短冷却，而不是默认 60s。
func TestChannelAction_TransportTimeoutUsesShortCooldown(t *testing.T) {
	handler, router := newChannelActionFixture(t)
	oldTimeout := config.ChannelTimeoutCooldownSeconds
	config.ChannelTimeoutCooldownSeconds = 30
	t.Cleanup(func() { config.ChannelTimeoutCooldownSeconds = oldTimeout })

	handler.Handle(newActionContext(http.StatusBadGateway, "outcome_unknown",
		`upstream outcome requires reconciliation (k): do request failed: Post "https://x": context deadline exceeded (Client.Timeout exceeded while awaiting headers)`))

	remaining := router.Cooldown.GetCooldownRemaining(11)
	if remaining <= 0 || remaining > 31*time.Second {
		t.Fatalf("cooldown remaining = %s, want ~30s", remaining)
	}
}

// 普通 5xx 抖动不该冷却整个渠道，避免上游瞬时抖动把渠道全部下架。
func TestChannelAction_Plain500DoesNotCoolDown(t *testing.T) {
	handler, router := newChannelActionFixture(t)
	handler.Handle(newActionContext(http.StatusInternalServerError, "internal_error", "upstream internal error"))
	if router.IsInCooldown(11) {
		t.Fatal("transient 500 must not cool the channel down")
	}
}

// 429 的既有行为不能被这次改动破坏。
func TestChannelAction_429StillCoolsDown(t *testing.T) {
	handler, router := newChannelActionFixture(t)
	handler.Handle(newActionContext(http.StatusTooManyRequests, "rate_limit_exceeded", "rate limit exceeded"))
	if !router.IsInCooldown(11) {
		t.Fatal("429 should cool the channel down")
	}
}

// 本地记账类 outcome_unknown 不能算到渠道头上，否则会误伤好渠道。
func TestChannelAction_LocalAccountingFailureDoesNotCoolDown(t *testing.T) {
	handler, router := newChannelActionFixture(t)
	handler.Handle(newActionContext(http.StatusServiceUnavailable, "outcome_unknown",
		"upstream outcome requires reconciliation (k): provider did not confirm rejection"))
	if router.IsInCooldown(11) {
		t.Fatal("local accounting failure must not cool the channel down")
	}
}

func TestIsTransportFailure(t *testing.T) {
	cases := []struct {
		name string
		err  *relaymodel.ErrorWithStatusCode
		want bool
	}{
		{"nil", nil, false},
		{"timeout", &relaymodel.ErrorWithStatusCode{Error: relaymodel.Error{Code: "outcome_unknown", Message: "do request failed: context deadline exceeded"}}, true},
		{"refused", &relaymodel.ErrorWithStatusCode{Error: relaymodel.Error{Code: "do_request_failed", Message: "dial tcp: connection refused"}}, true},
		{"unknown without timeout", &relaymodel.ErrorWithStatusCode{Error: relaymodel.Error{Code: "outcome_unknown", Message: "provider did not confirm rejection"}}, false},
		{"settlement pending", &relaymodel.ErrorWithStatusCode{Error: relaymodel.Error{Code: "settlement_pending", Message: "response settlement failed"}}, false},
		{"401", &relaymodel.ErrorWithStatusCode{Error: relaymodel.Error{Code: "invalid_api_key", Message: "invalid api key"}}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := IsTransportFailure(tc.err); got != tc.want {
				t.Fatalf("IsTransportFailure() = %v, want %v", got, tc.want)
			}
		})
	}
}
