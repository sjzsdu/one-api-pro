package controller

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/modelbus/one-api-pro/channelrouter"
	"github.com/modelbus/one-api-pro/common"
	"github.com/modelbus/one-api-pro/common/config"
	"github.com/modelbus/one-api-pro/common/ctxkey"
	"github.com/modelbus/one-api-pro/common/helper"
	"github.com/modelbus/one-api-pro/common/logger"
	"github.com/modelbus/one-api-pro/middleware"
	dbmodel "github.com/modelbus/one-api-pro/model"
	"github.com/modelbus/one-api-pro/modelrouter"
	"github.com/modelbus/one-api-pro/monitor"
	"github.com/modelbus/one-api-pro/relay/handler"
	"github.com/modelbus/one-api-pro/relay/interceptor"
	"github.com/modelbus/one-api-pro/relay/relaymode"
	"github.com/modelbus/one-api-pro/relay/schema"
)

var errorHandlerChain *interceptor.ErrorHandlerChain

func initErrorInterceptorChain() {
	actionHandler := &interceptor.ChannelActionHandler{
		Router: channelrouter.DefaultRouter,
	}
	errorHandlerChain = interceptor.NewErrorHandlerChain(
		&interceptor.ResponseMapperHandler{},
		&interceptor.RetryHandler{},
		actionHandler,
	)
}

func relayHelper(c *gin.Context, relayMode int) *model.ErrorWithStatusCode {
	var err *model.ErrorWithStatusCode
	switch relayMode {
	case relaymode.ImagesGenerations:
		err = controller.RelayImageHelper(c, relayMode)
	case relaymode.MultimodalEmbeddings:
		// Native DashScope multimodal embedding payload cannot be decoded into
		// GeneralOpenAIRequest (input.contents / parameters would be lost), so it
		// has its own helper with byte-exact request/response passthrough.
		err = controller.RelayMultimodalEmbeddingHelper(c)
	case relaymode.AudioSpeech:
		fallthrough
	case relaymode.AudioTranslation:
		fallthrough
	case relaymode.AudioTranscription:
		err = controller.RelayAudioHelper(c, relayMode)
	default:
		err = controller.RelayTextHelper(c)
	}
	return err
}

func Relay(c *gin.Context) {
	if middleware.GetAliasPool(c) != nil {
		relayAliasPool(c, relaymode.GetByPath(c.Request.URL.Path))
		return
	}
	if errorHandlerChain == nil {
		initErrorInterceptorChain()
	}

	ctx := c.Request.Context()
	relayMode := relaymode.GetByPath(c.Request.URL.Path)
	if config.DebugEnabled {
		requestBody, _ := common.GetRequestBody(c)
		logger.Debugf(ctx, "request body: %s", string(requestBody))
	}
	channelId := c.GetInt(ctxkey.ChannelId)
	userId := c.GetInt(ctxkey.Id)
	bizErr := relayHelper(c, relayMode)
	if bizErr == nil {
		markRelaySuccess(c, channelId)
		return
	}

	if c.Writer.Written() {
		return
	}
	if model.ExecutionMayHaveSucceeded(bizErr) {
		feedbackTransportFailure(c, bizErr, channelId)
		c.Header("x-should-retry", "false")
		c.JSON(bizErr.StatusCode, gin.H{"error": bizErr.Error})
		return
	}
	lastFailedChannelId := channelId
	channelName := c.GetString(ctxkey.ChannelName)
	group := c.GetString(ctxkey.Group)
	originalModel := c.GetString(ctxkey.OriginalModel)

	// attempted 记录本次请求已经用过的渠道，重试时整体排除。只排上一个失败渠道
	// 时，池子里有多个坏渠道重试仍会撞上（2026-12 反馈）。
	// Channels already used by this request; retries exclude all of them.
	attempted := map[int]bool{channelId: true}

	cooldownSeconds := getChannelCooldownSeconds(channelId)
	errCtx := interceptor.BuildErrorContext(c, bizErr, channelId, channelName, cooldownSeconds)
	processedErr := errorHandlerChain.Process(errCtx)
	// The native multimodal endpoint promises to preserve the upstream error
	// text verbatim. The shared response mapper replaces 429 messages with a
	// generic friendly string; keep the raw text for this mode only.
	if relayMode == relaymode.MultimodalEmbeddings && processedErr != nil && bizErr != nil &&
		processedErr.Error.Message != bizErr.Error.Message {
		processedErr.Error.Message = bizErr.Error.Message
	}
	fallbackDecision := modelrouter.ClassifyFailure(toFallbackFailure(bizErr), requestFeaturesFromContext(c))

	monitor.Emit(channelId, false)
	// 判定为渠道问题（会重试 / 冷却 / 禁用）时解除粘滞：继续钉在刚失败的渠道上
	// 会让下一次请求的首试必然再撞一次。
	// Unbind sticky when the channel is considered at fault.
	if errCtx.ShouldRetry {
		unbindStickySession(c)
	}

	requestId := c.GetString(helper.RequestIdKey)
	retryTimes := config.RetryTimes
	if !errCtx.ShouldRetry {
		logger.Errorf(ctx, "relay error happen, status code is %d, code: %v, type: %s, message: %s, won't retry in this case", bizErr.StatusCode, bizErr.Error.Code, bizErr.Error.Type, bizErr.Error.Message)
		retryTimes = 0
	}
	if fallbackDecision.RetryProvider && retryTimes < fallbackDecision.MaxProviderRetries {
		retryTimes = fallbackDecision.MaxProviderRetries
		modelrouter.LogFallbackEvent(ctx, modelrouter.FallbackEvent{
			FailedModel: originalModel,
			StatusCode:  bizErr.StatusCode,
			Decision:    fallbackDecision,
			Outcome:     "retry_provider",
		})
	}
	for i := retryTimes; i > 0; i-- {
		ch, err := routeChannel(c, group, originalModel, userId, i != retryTimes, attempted)
		if err != nil {
			logger.Errorf(ctx, "routeChannel failed: %+v", err)
			break
		}
		logger.Infof(ctx, "using channel #%d to retry (remain times %d)", ch.Id, i)
		if ch.Id == lastFailedChannelId {
			continue
		}

		if config.ChannelConcurrencyEnabled && ch.GetMaxConcurrency() > 0 {
			if !channelrouter.DefaultRouter.TryAcquireConcurrency(ch.Id, ch.GetMaxConcurrency()) {
				continue
			}
		}

		attempted[ch.Id] = true
		middleware.SetupContextForSelectedChannel(c, ch, originalModel)
		requestBody, err := common.GetRequestBody(c)
		c.Request.Body = io.NopCloser(bytes.NewBuffer(requestBody))
		bizErr = relayHelper(c, relayMode)
		if bizErr == nil {
			if config.ChannelConcurrencyEnabled && ch.GetMaxConcurrency() > 0 {
				channelrouter.DefaultRouter.ReleaseConcurrency(ch.Id)
			}
			// 重试成功必须按真正服务的渠道记账并重绑粘滞，否则成功率与会话都会
			// 算到已经失败的首试渠道头上，下一次请求又钉回去（2026-12 反馈）。
			markRelaySuccess(c, ch.Id)
			return
		}

		if config.ChannelConcurrencyEnabled && ch.GetMaxConcurrency() > 0 {
			channelrouter.DefaultRouter.ReleaseConcurrency(ch.Id)
		}

		if c.Writer.Written() {
			return
		}
		if model.ExecutionMayHaveSucceeded(bizErr) {
			feedbackTransportFailure(c, bizErr, ch.Id)
			c.Header("x-should-retry", "false")
			c.JSON(bizErr.StatusCode, gin.H{"error": bizErr.Error})
			return
		}
		lastFailedChannelId = ch.Id
		channelName = ch.Name

		retryCooldown := getChannelCooldownSeconds(ch.Id)
		errCtx = interceptor.BuildErrorContext(c, bizErr, ch.Id, channelName, retryCooldown)
		errorHandlerChain.Process(errCtx)

		monitor.Emit(ch.Id, false)
		if errCtx.ShouldRetry {
			unbindStickySession(c)
		}
	}

	// Auto-routed requests may switch models once normal provider bindings for
	// the selected model are exhausted. The fallback selector applies context,
	// vision, and tool capability constraints before choosing a candidate.
	if c.GetString(ctxkey.OriginalRequestModel) == "auto" && bizErr != nil {
		autoErr, attempted := tryAutoModelFallback(c, group, relayMode, bizErr, originalModel, userId)
		if attempted {
			if autoErr == nil {
				return
			}
			bizErr = autoErr
			lastFailedChannelId = c.GetInt(ctxkey.ChannelId)
			channelName = c.GetString(ctxkey.ChannelName)
			retryCooldown := getChannelCooldownSeconds(lastFailedChannelId)
			errCtx = interceptor.BuildErrorContext(c, bizErr, lastFailedChannelId, channelName, retryCooldown)
			processedErr = errorHandlerChain.Process(errCtx)
		}
	}

	// Fallback path: if every normal channel for the requested model failed
	// (and the failure was retryable), attempt a single call on a configured
	// fallback channel. The fallback channel typically advertises a single
	// model in its `models` field — that model is what we substitute into the
	// request body before re-invoking the relay helper.
	if errCtx != nil && errCtx.ShouldRetry && bizErr != nil {
		if fbErr := tryFallbackChannel(c, group, relayMode, bizErr, lastFailedChannelId); fbErr == nil {
			return
		} else if fbErr != bizErr {
			// Fallback returned a *new* error (different status/message than the
			// upstream one). Surface it to the client so we don't silently
			// mask what happened.
			bizErr = fbErr
			processedErr = fbErr
		}
	}

	if processedErr != nil {
		processedErr.Error.Message = helper.MessageWithRequestId(processedErr.Error.Message, requestId)
		c.JSON(processedErr.StatusCode, gin.H{
			"error": processedErr.Error,
		})
	}
}

func routeChannel(c *gin.Context, group, modelName string, userId int, ignoreFirstPriority bool, excluded map[int]bool) (*dbmodel.Channel, error) {
	candidates := middleware.OperationChannelCandidates(c, group, modelName)
	if len(candidates) == 0 {
		return nil, fmt.Errorf("no channel supports requested operation")
	}
	excludedIds := make([]int, 0, len(excluded))
	for id := range excluded {
		excludedIds = append(excludedIds, id)
	}
	req := &channelrouter.RouteRequest{Group: group, Model: modelName, UserId: userId, IgnoreFirstPriority: ignoreFirstPriority, SessionKey: middleware.RequestSessionKey(c, userId, modelName), ExcludedChannelIds: excludedIds}
	r := channelrouter.DefaultRouter
	if r == nil {
		r = channelrouter.NewChannelRouter()
	}
	return r.Route(c.Request.Context(), req, candidates)
}

// feedbackTransportFailure 为传输层失败的渠道补记健康反馈（last_error / 冷却 /
// 失败计数）。outcome_unknown 类错误计费结果未知、禁止跨渠道重放，但渠道仍要
// 为超时付出代价，否则慢渠道永远不会被隔离，下次请求还会被抽中（2026-12 反馈）。
// Records health feedback for a channel that failed before any upstream status.
//
// 只做反馈，不改变「禁止重放」的语义：调用方拿到的依旧是原始 outcome_unknown。
// 版本: v0.0.29
// 日期: 2026-12-17
func feedbackTransportFailure(c *gin.Context, bizErr *model.ErrorWithStatusCode, channelId int) {
	if errorHandlerChain == nil || !interceptor.IsTransportFailure(bizErr) {
		return
	}
	channelName := c.GetString(ctxkey.ChannelName)
	cooldownSeconds := getChannelCooldownSeconds(channelId)
	errCtx := interceptor.BuildErrorContext(c, bizErr, channelId, channelName, cooldownSeconds)
	errorHandlerChain.Process(errCtx)
	monitor.Emit(channelId, false)
	unbindStickySession(c)
}

// markRelaySuccess 记录成功并把粘滞会话绑定到真正服务本次请求的渠道。
// Records success and pins the sticky session to the channel that actually served.
// 版本: v0.0.29
// 日期: 2026-12-17
func markRelaySuccess(c *gin.Context, channelId int) {
	monitor.Emit(channelId, true)
	sessionKey := c.GetString(ctxkey.SessionKey)
	if sessionKey != "" && channelrouter.DefaultRouter != nil {
		channelrouter.DefaultRouter.SetStickySession(sessionKey, channelId)
	}
}

// unbindStickySession 渠道失败后解除粘滞绑定；下一次请求重新选路，成功后再由
// markRelaySuccess 绑到真正服务的渠道。别名池的绑定有独立生命周期，不在此处理。
// Unbinds the sticky session after a channel failure so the next request re-picks.
// 版本: v0.0.29
// 日期: 2026-12-17
func unbindStickySession(c *gin.Context) {
	sessionKey := c.GetString(ctxkey.SessionKey)
	if sessionKey == "" || channelrouter.DefaultRouter == nil {
		return
	}
	channelrouter.DefaultRouter.DeleteStickySession(sessionKey)
}

func requestFeaturesFromContext(c *gin.Context) *modelrouter.RequestFeatures {
	value, ok := c.Get(ctxkey.ModelRouterRequest)
	if !ok {
		return nil
	}
	request, ok := value.(*modelrouter.ModelSelectRequest)
	if !ok || request == nil {
		return nil
	}
	return request.Features
}

func toFallbackFailure(err *model.ErrorWithStatusCode) modelrouter.FallbackFailure {
	if err == nil {
		return modelrouter.FallbackFailure{}
	}
	return modelrouter.FallbackFailure{
		StatusCode: err.StatusCode,
		Code:       fmt.Sprint(err.Error.Code),
		Message:    err.Error.Message,
	}
}

func tryAutoModelFallback(c *gin.Context, group string, relayMode int, prevErr *model.ErrorWithStatusCode, failedModel string, userId int) (*model.ErrorWithStatusCode, bool) {
	router, ok := modelrouter.DefaultRouter.(modelrouter.FallbackModelRouter)
	if !ok {
		return prevErr, false
	}
	value, ok := c.Get(ctxkey.ModelRouterRequest)
	if !ok {
		return prevErr, false
	}
	request, ok := value.(*modelrouter.ModelSelectRequest)
	if !ok || request == nil {
		return prevErr, false
	}

	failure := toFallbackFailure(prevErr)
	selected, decision, err := router.SelectFallbackModel(c.Request.Context(), group, failedModel, request, failure)
	if err != nil {
		modelrouter.LogFallbackEvent(c.Request.Context(), modelrouter.FallbackEvent{
			FailedModel: failedModel,
			StatusCode:  failure.StatusCode,
			Decision:    decision,
			Outcome:     "no_compatible_model",
		})
		return prevErr, false
	}
	channel, err := routeChannel(c, group, selected, userId, false, nil)
	if err != nil {
		modelrouter.LogFallbackEvent(c.Request.Context(), modelrouter.FallbackEvent{
			FailedModel:   failedModel,
			SelectedModel: selected,
			StatusCode:    failure.StatusCode,
			Decision:      decision,
			Outcome:       "no_provider",
		})
		return prevErr, false
	}
	if err := rewriteRequestModel(c, selected); err != nil {
		logger.Errorf(c.Request.Context(), "auto model fallback rewrite failed: %+v", err)
		return prevErr, false
	}

	middleware.SetupContextForSelectedChannel(c, channel, selected)
	if config.ChannelConcurrencyEnabled && channelrouter.DefaultRouter != nil && channel.GetMaxConcurrency() > 0 {
		if !channelrouter.DefaultRouter.TryAcquireConcurrency(channel.Id, channel.GetMaxConcurrency()) {
			return prevErr, false
		}
		defer channelrouter.DefaultRouter.ReleaseConcurrency(channel.Id)
	}
	requestBody, _ := common.GetRequestBody(c)
	c.Request.Body = io.NopCloser(bytes.NewBuffer(requestBody))
	modelrouter.LogFallbackEvent(c.Request.Context(), modelrouter.FallbackEvent{
		FailedModel:   failedModel,
		SelectedModel: selected,
		StatusCode:    failure.StatusCode,
		Decision:      decision,
		Outcome:       "attempt_model",
	})
	fallbackErr := relayHelper(c, relayMode)
	if fallbackErr != nil {
		monitor.Emit(channel.Id, false)
		modelrouter.LogFallbackEvent(c.Request.Context(), modelrouter.FallbackEvent{
			FailedModel:   failedModel,
			SelectedModel: selected,
			StatusCode:    fallbackErr.StatusCode,
			Decision:      decision,
			Outcome:       "model_failed",
		})
		return fallbackErr, true
	}
	monitor.Emit(channel.Id, true)
	if !request.DisableSessionPin && config.ChannelStickySessionEnabled && channelrouter.DefaultRouter != nil && userId > 0 {
		sessionKey := channelrouter.MakeSessionKey(userId, selected)
		channelrouter.DefaultRouter.SetStickySession(sessionKey, channel.Id)
	}
	modelrouter.LogFallbackEvent(c.Request.Context(), modelrouter.FallbackEvent{
		FailedModel:   failedModel,
		SelectedModel: selected,
		StatusCode:    failure.StatusCode,
		Decision:      decision,
		Outcome:       "success",
	})
	return nil, true
}

func getChannelCooldownSeconds(channelId int) int {
	if ch, ok := dbmodel.CacheGetChannelById(channelId); ok {
		cooldownSeconds := ch.CooldownSeconds
		if cooldownSeconds <= 0 {
			cooldownSeconds = config.ChannelDefaultCooldownSeconds
		}
		return cooldownSeconds
	}
	ch, err := dbmodel.GetChannelById(channelId, false)
	if err != nil {
		return config.ChannelDefaultCooldownSeconds
	}
	cooldownSeconds := ch.CooldownSeconds
	if cooldownSeconds <= 0 {
		cooldownSeconds = config.ChannelDefaultCooldownSeconds
	}
	return cooldownSeconds
}

// tryFallbackChannel is invoked after the normal retry loop has been exhausted
// with a retryable error. It attempts a single call on a configured fallback
// channel (channels.is_fallback = 1) in the user's group, rewriting the
// request body's `model` field to the fallback channel's primary model.
//
// Returns:
//   - nil on success (the response was written to the client)
//   - the same `prevErr` (or a new error) when no fallback applies / fallback
//     itself failed; caller should surface the returned error to the client.
func tryFallbackChannel(c *gin.Context, group string, relayMode int, prevErr *model.ErrorWithStatusCode, lastFailedChannelId int) *model.ErrorWithStatusCode {
	// A user alias promises a fixed target; only same-model channel retries apply.
	if c.GetString(ctxkey.UserModelAlias) != "" {
		return prevErr
	}
	fb, err := dbmodel.GetFallbackChannel(group)
	if err != nil {
		logger.Errorf(c.Request.Context(), "GetFallbackChannel error: %+v", err)
		return prevErr
	}
	if fb == nil {
		return prevErr
	}
	if fb.Id == lastFailedChannelId {
		// Don't re-attempt a channel that just failed as a "fallback" — pick
		// another one if available.
		logger.Debugf(c.Request.Context(), "fallback channel #%d equals lastFailedChannelId, skipping", fb.Id)
		return prevErr
	}

	fbModel := pickFallbackModel(fb)
	if fbModel == "" {
		logger.Debugf(c.Request.Context(), "fallback channel #%d has no models configured, skipping", fb.Id)
		return prevErr
	}

	// Rewrite request body to swap the model name for the fallback channel.
	if rerr := rewriteRequestModel(c, fbModel); rerr != nil {
		logger.Errorf(c.Request.Context(), "rewriteRequestModel failed: %+v", rerr)
		return prevErr
	}

	// Re-bind gin context for the fallback channel (auth headers, base URL,
	// model mapping, etc.). We pass the fallback model name so RequestModel /
	// OriginalModel in the context reflect the actually-sent model.
	middleware.SetupContextForSelectedChannel(c, fb, fbModel)

	// Restore the request body so the helper re-reads it.
	requestBody, _ := common.GetRequestBody(c)
	c.Request.Body = io.NopCloser(bytes.NewBuffer(requestBody))

	logger.Infof(c.Request.Context(), "fallback: using channel #%d model=%s after original model failure", fb.Id, fbModel)

	fbErr := relayHelper(c, relayMode)
	if fbErr == nil {
		monitor.Emit(fb.Id, true)
		return nil
	}
	monitor.Emit(fb.Id, false)
	logger.Errorf(c.Request.Context(), "fallback channel #%d also failed: status=%d code=%v type=%s message=%s",
		fb.Id, fbErr.StatusCode, fbErr.Error.Code, fbErr.Error.Type, fbErr.Error.Message)
	return fbErr
}

// pickFallbackModel returns the first non-empty model from a fallback channel's
// `models` field (comma-separated). Returns "" if no model is configured.
func pickFallbackModel(ch *dbmodel.Channel) string {
	parts := strings.Split(ch.Models, ",")
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			return p
		}
	}
	return ""
}

// rewriteRequestModel rewrites the JSON `model` field in the cached request
// body. It also updates ctxkey.RequestModel so downstream code reads the new
// value consistently.
func rewriteRequestModel(c *gin.Context, newModel string) error {
	body, err := common.GetRequestBody(c)
	if err != nil {
		return err
	}
	contentType := c.Request.Header.Get("Content-Type")
	if !strings.HasPrefix(contentType, "application/json") {
		// Non-JSON payloads: only safe option is to leave the body alone and
		// rely on channel-side model_mapping to translate. Bail out so the
		// caller knows no rewrite happened.
		c.Set(ctxkey.RequestModel, newModel)
		return nil
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(body, &m); err != nil {
		return fmt.Errorf("request body is not a JSON object: %w", err)
	}
	modelJSON, _ := json.Marshal(newModel)
	m["model"] = modelJSON
	newBody, err := json.Marshal(m)
	if err != nil {
		return err
	}
	c.Set(ctxkey.KeyRequestBody, newBody)
	c.Set(ctxkey.RequestModel, newModel)
	c.Request.Body = io.NopCloser(bytes.NewBuffer(newBody))
	return nil
}

func RelayNotImplemented(c *gin.Context) {
	err := model.Error{
		Message: "API not implemented",
		Type:    "one_api_error",
		Param:   "",
		Code:    "api_not_implemented",
	}
	c.JSON(http.StatusNotImplemented, gin.H{
		"error": err,
	})
}

func RelayNotFound(c *gin.Context) {
	err := model.Error{
		Message: fmt.Sprintf("Invalid URL (%s %s)", c.Request.Method, c.Request.URL.Path),
		Type:    "invalid_request_error",
		Param:   "",
		Code:    "",
	}
	c.JSON(http.StatusNotFound, gin.H{
		"error": err,
	})
}
