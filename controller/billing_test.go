// billing_test.go 覆盖 OpenAI 兼容计费端点在「令牌级 / 账户级」两种口径下的额度计算。
// Covers the OpenAI-compatible billing endpoints under the token-level and account-level quota modes.
//
// 版本: v0.0.29
// 日期: 2026-11-30
// 作者: opencode
package controller

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/modelbus/one-api-pro/common/config"
	"github.com/modelbus/one-api-pro/common/ctxkey"
	"github.com/modelbus/one-api-pro/model"
)

// runSubscriptionHandler 驱动 GetSubscription，返回 OpenAI 兼容的订阅额度结构。
// Drives GetSubscription and returns the OpenAI-compatible subscription payload.
func runSubscriptionHandler(t *testing.T, userId, tokenId int) OpenAISubscriptionResponse {
	t.Helper()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/dashboard/billing/subscription", nil)
	c.Set(ctxkey.Id, userId)
	c.Set(ctxkey.TokenId, tokenId)
	GetSubscription(c)

	if w.Code != http.StatusOK {
		t.Fatalf("handler status = %d, want 200; body=%s", w.Code, w.Body.String())
	}
	var resp OpenAISubscriptionResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v; body=%s", err, w.Body.String())
	}
	return resp
}

// TestGetSubscription_TokenLevelQuota 校验令牌级口径：额度 = 令牌剩余 + 令牌已用。
func TestGetSubscription_TokenLevelQuota(t *testing.T) {
	ensureTokenTable(t)
	old := config.DisplayTokenStatEnabled
	config.DisplayTokenStatEnabled = true
	defer func() { config.DisplayTokenStatEnabled = old }()

	user := seedCleanUser(t, "billing-token-user", model.RoleCommonUser, "billing-token-user-token")
	token := &model.Token{
		UserId:      user.Id,
		Key:         "billingtokenkey",
		Name:        "billing",
		Status:      model.TokenStatusEnabled,
		RemainQuota: 3_000_000,
		UsedQuota:   1_000_000,
		ExpiredTime: -1,
	}
	if err := model.DB.Create(token).Error; err != nil {
		t.Fatalf("create token: %v", err)
	}

	resp := runSubscriptionHandler(t, user.Id, token.Id)
	if resp.HardLimitUSD != 4 {
		t.Fatalf("hard_limit_usd = %v, want 4（剩余 3 元 + 已用 1 元）", resp.HardLimitUSD)
	}
}

// TestGetSubscription_AccountLevelQuota 校验账户级口径：额度 = 账户剩余 + 账户已用。
// 回归用例：此前该分支的错误判断写反，usedQuota 永远取不到，
// hard limit 只剩剩余额度（5 元而非 7 元）。
func TestGetSubscription_AccountLevelQuota(t *testing.T) {
	old := config.DisplayTokenStatEnabled
	config.DisplayTokenStatEnabled = false
	defer func() { config.DisplayTokenStatEnabled = old }()

	user := seedCleanUser(t, "billing-user", model.RoleCommonUser, "billing-user-token")
	user.Quota = 5_000_000
	user.UsedQuota = 2_000_000
	if err := model.DB.Save(user).Error; err != nil {
		t.Fatalf("save user: %v", err)
	}

	resp := runSubscriptionHandler(t, user.Id, 0)
	if resp.HardLimitUSD != 7 {
		t.Fatalf("hard_limit_usd = %v, want 7（剩余 5 元 + 已用 2 元）", resp.HardLimitUSD)
	}
}
