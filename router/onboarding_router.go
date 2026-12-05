package router

import (
	"github.com/QuantumNous/new-api/controller"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/gin-gonic/gin"
)

// Native invitation management and separately gated verified-email activation.
func registerOnboardingInviteRoutes(api *gin.RouterGroup) {
	api.GET("/referrals/self", middleware.DisableCache(), middleware.UserAuth(), middleware.EnterpriseTrialSessionOnly, controller.GetReferralOverview)
	referrals := api.Group("/referrals", middleware.DisableCache(), middleware.RootAuth(), middleware.EnterpriseTrialSessionOnly)
	referrals.GET("/users/:id", controller.GetReferralOverview)
	referrals.POST("/permission", middleware.SessionCookieOriginGuard(), middleware.CriticalRateLimit(), controller.SetReferralPermission)
	purchases := api.Group("/corporate/purchases", middleware.DisableCache(), controller.CorporatePurchasesEnabled, middleware.AdminAuth(), middleware.EnterpriseTrialSessionOnly)
	purchases.GET("", controller.ListCorporatePurchases)
	purchases.GET("/config", controller.GetCorporatePurchaseConfig)
	purchases.GET("/:id", controller.GetCorporatePurchase)
	purchases.GET("/:id/admission", controller.GetCorporatePurchaseAdmission)
	purchases.POST("", middleware.SessionCookieOriginGuard(), middleware.CriticalRateLimit(), controller.CreateCorporatePurchase)
	purchases.POST("/:id/confirm", middleware.SessionCookieOriginGuard(), middleware.CriticalRateLimit(), controller.ConfirmCorporatePurchase)
	purchases.POST("/:id/cancel", middleware.SessionCookieOriginGuard(), middleware.CriticalRateLimit(), controller.CancelCorporatePurchase)
	purchases.POST("/:id/activate", middleware.SessionCookieOriginGuard(), middleware.CriticalRateLimit(), controller.ActivateCorporatePurchase)

	api.GET("/enterprise/trials/self", middleware.DisableCache(), controller.EnterpriseTrialsEnabled, middleware.UserAuth(), middleware.EnterpriseTrialSessionOnly, controller.GetEnterpriseTrialSelf)
	trials := api.Group("/enterprise/trials", middleware.DisableCache(), controller.EnterpriseTrialsEnabled, middleware.AdminAuth(), middleware.EnterpriseTrialSessionOnly)
	trials.GET("/users/:id", controller.GetEnterpriseTrial)
	trials.GET("/users/:id/overview", controller.GetEnterpriseTrialOverview)
	trials.POST("/grant", middleware.SessionCookieOriginGuard(), middleware.CriticalRateLimit(), controller.GrantEnterpriseTrial)
	trials.POST("/convert", middleware.SessionCookieOriginGuard(), middleware.CriticalRateLimit(), controller.ConvertEnterpriseTrial)
	signup := api.Group("/onboarding/signup", middleware.DisableCache(), controller.OnboardingSignupGate, middleware.SessionCookieOriginGuard(), middleware.CriticalRateLimit())
	signup.POST("/email", controller.RequestOnboardingEmail)
	signup.POST("/complete", controller.CompleteOnboardingSignup)
	invites := api.Group("/onboarding/invites")
	invites.Use(middleware.DisableCache(), controller.OnboardingInvitesEnabled, middleware.AdminAuth())
	invites.GET("", controller.ListOnboardingInvites)
	invites.GET("/:id", controller.GetOnboardingInvite)
	invites.POST("", middleware.SessionCookieOriginGuard(), middleware.CriticalRateLimit(), controller.IssueOnboardingInvite)
	invites.POST("/:id/revoke", middleware.SessionCookieOriginGuard(), middleware.CriticalRateLimit(), controller.RevokeOnboardingInvite)
}
