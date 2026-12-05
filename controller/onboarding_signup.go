package controller

import (
	"errors"
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"mime"
	"net/http"
	"strings"
	"time"
)

func OnboardingSignupGate(c *gin.Context) {
	if !service.OnboardingSignupAvailable() {
		c.AbortWithStatus(http.StatusServiceUnavailable)
		return
	}
	media, _, err := mime.ParseMediaType(c.GetHeader("Content-Type"))
	if err != nil || media != "application/json" {
		c.AbortWithStatus(http.StatusUnsupportedMediaType)
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4096)
	c.Next()
}
func onboardingSignupError(c *gin.Context, status int) {
	common.ApiErrorStatus(c, status, common.NewMessage("Operation failed"), gin.H{"code": "ONBOARDING_REJECTED"})
}
func RequestOnboardingEmail(c *gin.Context) {
	var input struct {
		Code  string `json:"code"`
		Email string `json:"email"`
	}
	if common.DecodeJson(c.Request.Body, &input) != nil || len(input.Code) > 128 || len(input.Email) > 254 {
		onboardingSignupError(c, http.StatusBadRequest)
		return
	}
	if common.ReferralRegistrationEnabled() && !strings.HasPrefix(input.Code, "smi_") {
		if err := model.ValidateReferralCode(input.Code); err != nil {
			if errors.Is(err, model.ErrReferralCodeUnavailable) {
				common.ApiErrorStatus(c, http.StatusBadRequest, common.NewMessage(model.ErrReferralCodeUnavailable.Error()), gin.H{"code": "ONBOARDING_REFERRAL_INVALID"})
			} else {
				onboardingSignupError(c, http.StatusServiceUnavailable)
			}
			return
		}
	}
	email := model.NormalizeEmail(input.Email)
	validated, validationErr := service.ValidateAccountEmail(email)
	if err := model.ReserveOnboardingMail(email, time.Now()); err != nil {
		status := http.StatusServiceUnavailable
		if errors.Is(err, model.ErrOnboardingRateLimit) {
			status = http.StatusTooManyRequests
			c.Header("Retry-After", "60")
		}
		onboardingSignupError(c, status)
		return
	}
	code := input.Code
	if validationErr != nil {
		code = ""
	} else {
		email = validated
	}
	if !service.QueueOnboardingEmail(code, email, i18n.StatedLang(c)) {
		onboardingSignupError(c, http.StatusServiceUnavailable)
		return
	}
	c.JSON(http.StatusAccepted, gin.H{"success": true, "message": "", "data": gin.H{"accepted": true}})
}
func CompleteOnboardingSignup(c *gin.Context) {
	var input struct {
		Proof    string `json:"proof"`
		Email    string `json:"email"`
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if common.DecodeJson(c.Request.Body, &input) != nil {
		onboardingSignupError(c, http.StatusBadRequest)
		return
	}
	if _, err := service.ValidateAccountEmail(input.Email); err != nil {
		onboardingSignupError(c, http.StatusBadRequest)
		return
	}
	result, err := model.RegisterOnboardingUserWithProof(input.Proof, model.OnboardingRegistration{Email: input.Email, Username: input.Username, Password: input.Password})
	if err != nil {
		if errors.Is(err, common.ErrAccountPasswordLength) {
			common.ApiErrorStatus(c, http.StatusBadRequest, common.NewMessage(common.ErrAccountPasswordLength.Error()), gin.H{"code": "ONBOARDING_PASSWORD_INVALID"})
			return
		}
		onboardingSignupError(c, http.StatusBadRequest)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"success": true, "message": ""})
	model.RecordOperationAuditLog(result.UserID, common.RoleCommonUser, "Account activation completed", c.ClientIP(), "onboarding.signup", map[string]any{"invite_id": result.InviteID, "source_id": result.SourceID}, nil, nil, c)
}
