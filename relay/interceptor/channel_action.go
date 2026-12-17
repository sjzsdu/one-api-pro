package interceptor

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/modelbus/one-api-pro/channelrouter"
	"github.com/modelbus/one-api-pro/common/config"
	dbmodel "github.com/modelbus/one-api-pro/model"
	"github.com/modelbus/one-api-pro/monitor"
	"github.com/modelbus/one-api-pro/relay/errcode"
	relaymodel "github.com/modelbus/one-api-pro/relay/schema"
)

type ChannelActionHandler struct {
	Router *channelrouter.ChannelRouter
}

func (h *ChannelActionHandler) Name() string {
	return "channel_action"
}

func (h *ChannelActionHandler) Handle(ctx *ErrorContext) bool {
	effectiveCfg := getEffectiveConfig(ctx.StatusCode)

	errMsg := h.buildErrorMessage(ctx)
	dbmodel.UpdateChannelLastError(ctx.ChannelId, errMsg)

	// 传输层失败（超时 / 连接被拒）说明渠道本身暂时不可用。这类错误的 status
	// 走的是 retry 分支（outcome_unknown 还禁止跨渠道重放），若不单独处理，
	// 慢渠道永远不会被隔离，下次请求仍会等概率抽中它（2026-12 反馈）。
	// Transport failures must cool the channel down even though no upstream
	// status code says "cooldown".
	if IsTransportFailure(ctx.OriginalError) {
		h.applyCooldown(ctx, config.ChannelTimeoutCooldownSeconds, "transport_failure")
	}

	switch effectiveCfg.Action {
	case errcode.ActionDisable:
		if config.AutomaticDisableChannelEnabled {
			monitor.DisableChannel(ctx.ChannelId, ctx.ChannelName, h.getDisableReason(ctx))
		} else {
			// 自动禁用关闭时不能什么都不做：401/402/403 渠道若不隔离，每次请求
			// 仍会等概率抽中它。降级为冷却——只隔离一段时间，不改渠道状态，
			// 尊重「关闭自动禁用」的配置意图。
			// Fall back to cooldown when auto-disable is off, so a bad channel is
			// at least isolated instead of staying fully eligible forever.
			h.applyCooldown(ctx, effectiveCfg.CooldownSeconds, fmt.Sprintf("upstream_%d", ctx.StatusCode))
		}
	case errcode.ActionCooldown:
		h.applyCooldown(ctx, effectiveCfg.CooldownSeconds, fmt.Sprintf("upstream_%d", ctx.StatusCode))
	}

	if ctx.StatusCode == http.StatusUnauthorized && config.AutomaticDisableChannelEnabled {
		monitor.DisableChannel(ctx.ChannelId, ctx.ChannelName, h.getDisableReason(ctx))
		return true
	}

	if h.shouldDisableBasedOnErrorContent(ctx) {
		monitor.DisableChannel(ctx.ChannelId, ctx.ChannelName, h.getDisableReasonFromContent(ctx))
	}

	return true
}

// applyCooldown 按统一规则给渠道加冷却：优先用调用方给的秒数，其次渠道自己的
// 冷却配置，最后落到全局默认，并受 ChannelMaxCooldownSeconds 上限约束。
// Applies a cooldown preferring the caller's seconds, then the channel setting,
// then the global default, always capped by ChannelMaxCooldownSeconds.
func (h *ChannelActionHandler) applyCooldown(ctx *ErrorContext, seconds int, reason string) {
	if seconds <= 0 {
		seconds = ctx.CooldownSeconds
	}
	if seconds <= 0 {
		seconds = config.ChannelDefaultCooldownSeconds
	}
	if maxSec := config.ChannelMaxCooldownSeconds; maxSec > 0 && seconds > maxSec {
		seconds = maxSec
	}
	if h.Router != nil {
		h.Router.SetCooldown(ctx.ChannelId, seconds, reason, ctx.StatusCode)
	}
}

// transportFailureKeywords 覆盖 Go http 客户端与自定义拨号器常见的失败文案。
// Keywords that identify a Go http transport-level failure.
var transportFailureKeywords = []string{
	"timeout",
	"timed out",
	"deadline exceeded",
	"connection refused",
	"connection reset",
	"broken pipe",
	"no such host",
	"i/o timeout",
}

// IsTransportFailure 判断错误是否来自传输层（超时 / 连接被拒 / 连接被重置），
// 即网关根本没拿到上游响应，而不是上游返回了某个状态码。
// Reports whether the failure happened before any upstream status was received.
//
// - do_request_failed / new_request_failed 只包装 DoRequest 阶段的错误，
//   本身就是传输层；
// - outcome_unknown 是「执行结果未知」的统一出口，只有文案确实像传输失败时
//   才认定为渠道问题（避免把本地记账失败误算到渠道头上）。
// 版本: v0.0.29
// 日期: 2026-12-16
func IsTransportFailure(err *relaymodel.ErrorWithStatusCode) bool {
	if err == nil {
		return false
	}
	code, _ := err.Code.(string)
	switch code {
	case "do_request_failed", "new_request_failed":
		return true
	case "outcome_unknown":
		message := strings.ToLower(err.Message)
		for _, keyword := range transportFailureKeywords {
			if strings.Contains(message, keyword) {
				return true
			}
		}
	}
	return false
}

func (h *ChannelActionHandler) buildErrorMessage(ctx *ErrorContext) string {
	if ctx.OriginalError != nil && ctx.OriginalError.Error.Message != "" {
		msg := ctx.OriginalError.Error.Message
		if len(msg) > 500 {
			msg = msg[:500]
		}
		return fmt.Sprintf("[%d] %s", ctx.StatusCode, msg)
	}
	return fmt.Sprintf("upstream returned %d", ctx.StatusCode)
}

func (h *ChannelActionHandler) shouldDisableBasedOnErrorContent(ctx *ErrorContext) bool {
	if !config.AutomaticDisableChannelEnabled {
		return false
	}
	if ctx.OriginalError == nil {
		return false
	}
	err := &ctx.OriginalError.Error
	switch err.Type {
	case "insufficient_quota", "authentication_error", "permission_error", "forbidden":
		return true
	}
	if err.Code == "invalid_api_key" || err.Code == "account_deactivated" {
		return true
	}
	lowerMessage := strings.ToLower(err.Message)
	disabledKeywords := []string{
		"your access was terminated",
		"violation of our policies",
		"your credit balance is too low",
		"organization has been disabled",
		"permission denied",
		"organization has been restricted",
		"api key not valid",
		"api key expired",
		"已欠费",
	}
	for _, keyword := range disabledKeywords {
		if strings.Contains(lowerMessage, keyword) {
			return true
		}
	}
	if strings.Contains(lowerMessage, "credit") || strings.Contains(lowerMessage, "balance") {
		return true
	}
	return false
}

func (h *ChannelActionHandler) getDisableReason(ctx *ErrorContext) string {
	return fmt.Sprintf("upstream returned %d (auto-disabled by error policy)", ctx.StatusCode)
}

func (h *ChannelActionHandler) getDisableReasonFromContent(ctx *ErrorContext) string {
	if ctx.OriginalError != nil && ctx.OriginalError.Error.Message != "" {
		return ctx.OriginalError.Error.Message
	}
	return fmt.Sprintf("upstream error (status %d)", ctx.StatusCode)
}