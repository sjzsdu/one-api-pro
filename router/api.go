package router

import (
	"github.com/modelbus/one-api-pro/controller"
	"github.com/modelbus/one-api-pro/controller/admin"
	"github.com/modelbus/one-api-pro/controller/auth"
	"github.com/modelbus/one-api-pro/middleware"

	"github.com/gin-contrib/gzip"
	"github.com/gin-gonic/gin"
)

func SetApiRouter(router *gin.Engine) {
	apiRouter := router.Group("/api")
	apiRouter.Use(gzip.Gzip(gzip.DefaultCompression))
	apiRouter.Use(middleware.GlobalAPIRateLimit())
	{
		apiRouter.GET("/status", controller.GetStatus)
		apiRouter.GET("/models", middleware.UserAuth(), controller.DashboardListModels)
		apiRouter.GET("/model/options", middleware.UserAuth(), controller.ListModelOptions)
		apiRouter.PUT("/model/capabilities", middleware.AdminAuth(), controller.UpdateModelCapabilities)
		apiRouter.POST("/realtime/session/:id/reconcile", middleware.AdminAuth(), controller.ReconcileRealtimeSession)
		apiRouter.GET("/realtime/session/:id", middleware.AdminAuth(), controller.InspectRealtimeSession)
		apiRouter.POST("/inference/jobs/:id/reconcile", middleware.AdminAuth(), controller.ReconcileMediaJob)
		apiRouter.GET("/inference/settlements/:id", middleware.AdminAuth(), controller.InspectInferenceSettlement)
		apiRouter.POST("/inference/settlements/:id/reconcile", middleware.AdminAuth(), controller.ReconcileInferenceSettlement)
		apiRouter.GET("/notice", controller.GetNotice)
		apiRouter.GET("/about", controller.GetAbout)
		apiRouter.GET("/home_page_content", controller.GetHomePageContent)
		apiRouter.GET("/verification", middleware.CriticalRateLimit(), middleware.TurnstileCheck(), controller.SendEmailVerification)
		apiRouter.GET("/reset_password", middleware.CriticalRateLimit(), middleware.TurnstileCheck(), controller.SendPasswordResetEmail)
		apiRouter.POST("/user/reset", middleware.CriticalRateLimit(), controller.ResetPassword)
		apiRouter.GET("/oauth/github", middleware.CriticalRateLimit(), auth.GitHubOAuth)
		apiRouter.GET("/oauth/oidc", middleware.CriticalRateLimit(), auth.OidcAuth)
		apiRouter.GET("/oauth/lark", middleware.CriticalRateLimit(), auth.LarkOAuth)
		apiRouter.GET("/oauth/state", middleware.CriticalRateLimit(), auth.GenerateOAuthCode)
		apiRouter.POST("/oauth/openai/login", middleware.AdminAuth(), controller.StartOpenAIOAuth)
		apiRouter.GET("/oauth/openai/flows/:id", middleware.AdminAuth(), controller.GetOpenAIOAuthFlow)
		apiRouter.POST("/oauth/openai/flows/:id/poll", middleware.AdminAuth(), controller.PollOpenAIOAuthFlow)
		apiRouter.GET("/oauth/openai/callback", controller.OpenAIOAuthCallback)
		apiRouter.GET("/oauth/wechat", middleware.CriticalRateLimit(), auth.WeChatAuth)
		apiRouter.GET("/oauth/wechat/bind", middleware.CriticalRateLimit(), middleware.UserAuth(), auth.WeChatBind)
		apiRouter.GET("/oauth/email/bind", middleware.CriticalRateLimit(), middleware.UserAuth(), controller.EmailBind)
		apiRouter.POST("/topup", middleware.AdminAuth(), controller.AdminTopUp)

		userRoute := apiRouter.Group("/user")
		{
			userRoute.POST("/register", middleware.CriticalRateLimit(), middleware.TurnstileCheck(), controller.Register)
			userRoute.POST("/login", middleware.CriticalRateLimit(), controller.Login)
			userRoute.GET("/logout", controller.Logout)

			selfRoute := userRoute.Group("/")
			selfRoute.Use(middleware.UserAuth())
			{
				selfRoute.GET("/dashboard", controller.GetUserDashboard)
				// 用户侧供应商用量：按真实渠道归属统计，不再靠模型名猜测。
				// User-side provider usage: attributed by the real channel, not guessed from model names.
				// 版本: v0.0.28
				selfRoute.GET("/provider-usage", controller.GetUserProviderUsage)
				selfRoute.GET("/self", controller.GetSelf)
				selfRoute.PUT("/self", controller.UpdateSelf)
				selfRoute.DELETE("/self", controller.DeleteSelf)
				selfRoute.GET("/token", controller.GenerateAccessToken)
				selfRoute.GET("/aff", controller.GetAffCode)
				selfRoute.POST("/topup", controller.TopUp)
				selfRoute.GET("/available_models", controller.GetUserAvailableModels)
				selfRoute.GET("/model_aliases", controller.GetUserModelAliases)
				selfRoute.GET("/model_aliases/effective", controller.GetEffectiveModelAliases)
				selfRoute.PUT("/model_aliases", controller.UpdateUserModelAliases)
				selfRoute.GET("/model_alias_targets", controller.GetUserAliasTargets)
				selfRoute.GET("/subscription", controller.GetUserSubscriptionInfo)
			}

			adminRoute := userRoute.Group("/")
			adminRoute.Use(middleware.AdminAuth())
			{
				adminRoute.GET("/", controller.GetAllUsers)
				adminRoute.GET("/search", controller.SearchUsers)
				adminRoute.GET("/:id", controller.GetUser)
				adminRoute.POST("/", controller.CreateUser)
				adminRoute.POST("/manage", controller.ManageUser)
				adminRoute.PUT("/", controller.UpdateUser)
				adminRoute.DELETE("/:id", controller.DeleteUser)
			}
		}
		globalAliasRoute := apiRouter.Group("/model_alias/global")
		globalAliasRoute.Use(middleware.RootAuth())
		globalAliasRoute.GET("", controller.GetGlobalModelAliases)
		globalAliasRoute.PUT("", controller.UpdateGlobalModelAliases)
		globalAliasRoute.GET("/targets", controller.GetGlobalAliasTargets)
		optionRoute := apiRouter.Group("/option")
		optionRoute.Use(middleware.RootAuth())
		{
			optionRoute.GET("/", controller.GetOptions)
			optionRoute.PUT("/", controller.UpdateOption)
		}
		channelRoute := apiRouter.Group("/channel")
		channelRoute.Use(middleware.AdminAuth())
		{
			channelRoute.GET("/", controller.GetAllChannels)
			channelRoute.GET("/search", controller.SearchChannels)
			channelRoute.GET("/models", controller.ListAllModels)
			channelRoute.GET("/defaults", controller.ListChannelDefaults)
			channelRoute.GET("/model_catalog", controller.ListConfiguredModels)
			channelRoute.POST("/models/refresh", controller.RefreshChannelModels)
			channelRoute.POST("/models/validate", controller.ValidateChannelModels)
			channelRoute.GET("/:id", controller.GetChannel)
			channelRoute.GET("/test", controller.TestChannels)
			channelRoute.GET("/test/:id", controller.TestChannel)
			channelRoute.POST("/test_operation/:id", controller.OperationProbe)
			channelRoute.GET("/update_balance", controller.UpdateAllChannelsBalance)
			channelRoute.GET("/update_balance/:id", controller.UpdateChannelBalance)
			channelRoute.POST("/", controller.AddChannel)
			channelRoute.PUT("/", controller.UpdateChannel)
			channelRoute.DELETE("/disabled", controller.DeleteDisabledChannel)
			channelRoute.DELETE("/:id", controller.DeleteChannel)
		}
		tokenRoute := apiRouter.Group("/token")
		tokenRoute.Use(middleware.UserAuth())
		{
			tokenRoute.GET("/", controller.GetAllTokens)
			tokenRoute.GET("/search", controller.SearchTokens)
			tokenRoute.GET("/:id", controller.GetToken)
			tokenRoute.POST("/", controller.AddToken)
			tokenRoute.PUT("/", controller.UpdateToken)
			tokenRoute.DELETE("/:id", controller.DeleteToken)
		}
		// 管理员代发令牌：为指定用户创建令牌并直接返回 sk 密钥。
		// 供第三方应用在「用户注册」后自动开户，不必让用户本人登录建令牌。
		// Admin token minting: create a token for a given user and return its sk key.
		// 版本: v0.0.29
		adminTokenRoute := apiRouter.Group("/token")
		adminTokenRoute.Use(middleware.AdminAuth())
		{
			adminTokenRoute.POST("/user", controller.CreateUserToken)
			adminTokenRoute.PUT("/user", controller.UpdateUserToken)
			adminTokenRoute.DELETE("/user/:id", controller.DeleteUserToken)
		}
		redemptionRoute := apiRouter.Group("/redemption")
		redemptionRoute.Use(middleware.AdminAuth())
		{
			redemptionRoute.GET("/", controller.GetAllRedemptions)
			redemptionRoute.GET("/search", controller.SearchRedemptions)
			redemptionRoute.GET("/:id", controller.GetRedemption)
			redemptionRoute.POST("/", controller.AddRedemption)
			redemptionRoute.PUT("/", controller.UpdateRedemption)
			redemptionRoute.DELETE("/:id", controller.DeleteRedemption)
		}
		logRoute := apiRouter.Group("/log")
		logRoute.GET("/", middleware.AdminAuth(), controller.GetAllLogs)
		logRoute.DELETE("/", middleware.AdminAuth(), controller.DeleteHistoryLogs)
		logRoute.GET("/stat", middleware.AdminAuth(), controller.GetLogsStat)
		logRoute.GET("/self/stat", middleware.UserAuth(), controller.GetLogsSelfStat)
		logRoute.GET("/search", middleware.AdminAuth(), controller.SearchAllLogs)
		logRoute.GET("/self", middleware.UserAuth(), controller.GetUserLogs)
		logRoute.GET("/self/search", middleware.UserAuth(), controller.SearchUserLogs)
		groupRoute := apiRouter.Group("/group")
		groupRoute.Use(middleware.AdminAuth())
		{
			groupRoute.GET("/", controller.GetGroups)
		}
		modelRouterRoute := apiRouter.Group("/model_router")
		modelRouterRoute.Use(middleware.AdminAuth())
		{
			modelRouterRoute.GET("/decisions", controller.GetRoutingDecisions)
			modelRouterRoute.GET("/manifest", controller.GetEmbeddingManifest)
			modelRouterRoute.POST("/manifest/reload", controller.ReloadEmbeddingManifest)
		}
		apiRouter.POST("/model_router/quiz", middleware.UserAuth(), controller.ModelRouterQuiz)
		modelPriceRoute := apiRouter.Group("/model_price")
		modelPriceRoute.Use(middleware.RootAuth())
		{
			modelPriceRoute.GET("/", controller.GetAllModelPrices)
			modelPriceRoute.POST("/", controller.AddModelPrice)
			modelPriceRoute.PUT("/", controller.UpdateModelPrice)
			modelPriceRoute.DELETE("/:id", controller.DeleteModelPrice)
			// 兜底价（总兜底）：未登记定价的模型按此计费，独立于普通模型定价列表。
			modelPriceRoute.GET("/fallback", controller.GetFallbackPrice)
			modelPriceRoute.PUT("/fallback", controller.UpdateFallbackPrice)
		}
		// 模型下拉候选（前端渠道编辑弹窗用）：AdminAuth 即可访问，只返 model_name。
		// 挂在 apiRouter 上而非 modelPriceRoute 内，避免被 RootAuth 拦截。
		apiRouter.GET("/model_price/options", middleware.AdminAuth(), controller.ListModelPriceOptions)
		groupPriceRoute := apiRouter.Group("/group_price")
		groupPriceRoute.Use(middleware.RootAuth())
		{
			groupPriceRoute.GET("/", controller.GetAllGroupPrices)
			groupPriceRoute.POST("/", controller.AddGroupPrice)
			groupPriceRoute.PUT("/", controller.UpdateGroupPrice)
			groupPriceRoute.DELETE("/:id", controller.DeleteGroupPrice)
		}
		planRoute := apiRouter.Group("/plan")
		{
			// Public (user-facing) endpoints — no auth.
			planRoute.GET("/list", controller.GetPublicPlans)
			planRoute.GET("/detail/:id", controller.GetPublicPlanDetail)
			// Admin endpoints
			planRoute.GET("/", middleware.AdminAuth(), controller.GetAllPlans)
			planRoute.GET("/search", middleware.AdminAuth(), controller.SearchPlans)
			planRoute.GET("/:id", middleware.AdminAuth(), controller.GetPlan)
			planRoute.POST("/", middleware.RootAuth(), controller.AddPlan)
			planRoute.PUT("/", middleware.RootAuth(), controller.UpdatePlan)
			planRoute.DELETE("/:id", middleware.RootAuth(), controller.DeletePlan)
		}
		// /api/plan/current — authenticated user reads own active plan.
		apiRouter.GET("/plan/current", middleware.UserAuth(), controller.GetCurrentPlan)

		// Orders: /api/order/plan (user self-service) + /api/order/self/:id (user)
		// + /api/order (admin).
		orderSelfRoute := apiRouter.Group("/order/self")
		orderSelfRoute.Use(middleware.UserAuth())
		{
			orderSelfRoute.GET("", controller.GetMyOrders)
			orderSelfRoute.GET("/", controller.GetMyOrders)
			orderSelfRoute.GET("/:id", controller.GetMyOrder)
			orderSelfRoute.POST("/:id/cancel", controller.CancelMyOrder)
			orderSelfRoute.POST("/:id/pay", controller.PayMyOrder)
		}
		apiRouter.POST("/order/plan", middleware.UserAuth(), controller.CreatePlanOrder)
		orderAdminRoute := apiRouter.Group("/order")
		{
			orderAdminRoute.GET("", middleware.AdminAuth(), controller.GetAllOrders)
			orderAdminRoute.GET("/", middleware.AdminAuth(), controller.GetAllOrders)
			orderAdminRoute.GET("/search", middleware.AdminAuth(), controller.SearchOrders)
			orderAdminRoute.GET("/:id", middleware.AdminAuth(), controller.GetOrder)
			orderAdminRoute.PUT("/:id", middleware.AdminAuth(), controller.MarkOrderPaid)
			orderAdminRoute.DELETE("/:id", middleware.RootAuth(), controller.DeleteOrder)
		}

		// Payment callbacks (no auth; signature-verified) + admin mock.
		apiRouter.POST("/payment/wechat/notify", controller.WechatNotify)
		apiRouter.POST("/payment/alipay/notify", controller.AlipayNotify)
		apiRouter.POST("/payment/mock/notify", middleware.RootAuth(), controller.MockPay)
		// Public payment-status endpoint so user-facing pages can decide
		// whether to show the purchase UI.
		apiRouter.GET("/payment/status", controller.GetPaymentStatus)

		// 在线充值（topup）：用户自助下单 + 管理员设置
		// 版本 v0.0.10  2026-09-06  新增
		topupSelfRoute := apiRouter.Group("/topup")
		topupSelfRoute.Use(middleware.UserAuth())
		{
			topupSelfRoute.POST("/order", controller.CreateTopupOrder)
		}
		apiRouter.GET("/setting/topup", middleware.RootAuth(), controller.GetTopupSettings)
		apiRouter.PUT("/setting/topup", middleware.RootAuth(), controller.PutTopupSettings)

		// Settings: payment + plan-operations.
		settingRoute := apiRouter.Group("/setting")
		{
			settingRoute.GET("/payment", middleware.RootAuth(), controller.GetPaymentSettings)
			settingRoute.PUT("/payment/:method", middleware.RootAuth(), controller.PutPaymentMethod)
			settingRoute.GET("/plan", middleware.RootAuth(), controller.GetPlanSettings)
			settingRoute.PUT("/plan", middleware.RootAuth(), controller.PutPlanSettings)
		}

		subscriptionRoute := apiRouter.Group("/subscription")
		{
			subscriptionRoute.GET("/self", middleware.UserAuth(), controller.GetUserSubscriptions)
			subscriptionRoute.GET("/", middleware.AdminAuth(), controller.GetAllSubscriptions)
			subscriptionRoute.GET("/search", middleware.AdminAuth(), controller.SearchSubscriptions)
			subscriptionRoute.GET("/:id", middleware.AdminAuth(), controller.GetSubscriptionDetail)
			subscriptionRoute.GET("/:id/usage", middleware.UserAuth(), controller.GetSubscriptionUsage)
			subscriptionRoute.POST("/", middleware.AdminAuth(), controller.AddSubscription)
			subscriptionRoute.PUT("/", middleware.AdminAuth(), controller.UpdateSubscription)
			subscriptionRoute.DELETE("/:id", middleware.AdminAuth(), controller.DeleteSubscription)
		}

		// Admin-only 诊断端点。用于排查 plan_id 显示 0 等问题。
		// Admin-only diagnostics. Used to debug "plan_id shows 0" and similar.
		// 版本: v0.0.13
		diagRoute := apiRouter.Group("/diag")
		diagRoute.Use(middleware.AdminAuth())
		{
			diagRoute.GET("/subscriptions", controller.DiagSubscriptions)
		}
		// 管理员仪表盘：聚合 KPI + 排行榜，仅管理员可见。
		// Admin operations dashboard: aggregate KPIs + leaderboard, admin only.
		// 版本: v0.0.16
		adminDashRoute := apiRouter.Group("/admin/dashboard")
		adminDashRoute.Use(middleware.AdminAuth())
		{
			adminDashRoute.GET("/overview", admin.GetOverview)
			adminDashRoute.GET("/charts", admin.GetCharts)
			adminDashRoute.GET("/top-users", admin.GetTopUsers)
		}
		// 供应商（渠道商）统计与目录：用量归属、渠道概况、免费模型清单。
		// Provider statistics and catalogue: usage attribution, channel overview, free model list.
		// 版本: v0.0.28
		providerRoute := apiRouter.Group("/admin/providers")
		providerRoute.Use(middleware.AdminAuth())
		{
			providerRoute.GET("/", admin.GetProviders)
			providerRoute.GET("/:id", admin.GetProviderDetail)
			providerRoute.PUT("/:id/profile", admin.SaveProviderProfile)
		}
		// 免费模型清单：独立路由，避免与 /:id 通配冲突。
		// Free model catalogue: separate group to avoid conflicting with the /:id wildcard.
		// 版本: v0.0.28
		freeModelRoute := apiRouter.Group("/admin/free-models")
		freeModelRoute.Use(middleware.AdminAuth())
		{
			freeModelRoute.GET("/", admin.ListFreeModels)
			freeModelRoute.PUT("/", admin.SaveFreeModel)
			freeModelRoute.DELETE("/", admin.DeleteFreeModel)
			freeModelRoute.POST("/detect", admin.DetectFreeModels)
		}
		clusterNodeRoute := apiRouter.Group("/cluster_node")
		clusterNodeRoute.Use(middleware.RootAuth())
		{
			clusterNodeRoute.GET("/", controller.GetAllClusterNodes)
			clusterNodeRoute.GET("/:id", controller.GetClusterNode)
			clusterNodeRoute.POST("/", controller.AddClusterNode)
			clusterNodeRoute.PUT("/", controller.UpdateClusterNode)
			clusterNodeRoute.DELETE("/:id", controller.DeleteClusterNode)
			clusterNodeRoute.POST("/:id/enable", controller.EnableClusterNode)
			clusterNodeRoute.GET("/ping/:id", controller.PingClusterNode)
		}
	}
}
