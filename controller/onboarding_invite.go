package controller

import (
	"errors"
	"net/http"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func onboardingInviteError(c *gin.Context, err error) {
	status, code := http.StatusServiceUnavailable, "ONBOARDING_UNAVAILABLE"
	switch {
	case errors.Is(err, model.ErrOnboardingInput):
		status, code = http.StatusBadRequest, "ONBOARDING_INVALID_INPUT"
	case errors.Is(err, model.ErrOnboardingConflict):
		status, code = http.StatusConflict, "ONBOARDING_OPERATION_CONFLICT"
	case errors.Is(err, model.ErrOnboardingUsed):
		status, code = http.StatusConflict, "ONBOARDING_ALREADY_USED"
	case errors.Is(err, gorm.ErrRecordNotFound):
		status, code = http.StatusNotFound, "ONBOARDING_NOT_FOUND"
	}
	// Never return raw ORM errors or request bodies: both may contain PII.
	common.ApiErrorStatus(c, status, common.NewMessage("Operation failed"), gin.H{"code": code})
}

func IssueOnboardingInvite(c *gin.Context) {
	var input struct {
		Email        string `json:"email"`
		SourceId     string `json:"source_id"`
		CustomerKind string `json:"customer_kind"`
		ApprovalRef  string `json:"approval_ref"`
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4096)
	if err := common.DecodeJson(c.Request.Body, &input); err != nil {
		onboardingInviteError(c, model.ErrOnboardingInput)
		return
	}
	if _, err := service.ValidateAccountEmail(input.Email); err != nil {
		common.ApiErrorStatus(c, http.StatusBadRequest, common.NewMessage(err.Error()), gin.H{"code": "ONBOARDING_INVALID_INPUT"})
		return
	}
	now := common.GetTimestamp()
	invite, secret, err := model.IssueOnboardingInvite(c.GetInt("id"), c.GetHeader("Idempotency-Key"), input.Email, input.SourceId, input.CustomerKind, input.ApprovalRef, now)
	if err != nil {
		onboardingInviteError(c, err)
		return
	}
	status := http.StatusOK
	if secret != "" {
		status = http.StatusCreated
	}
	recordManageAudit(c, "onboarding.invite.issue", map[string]any{"invite_id": invite.PublicId, "source_id": invite.SourceId, "created": secret != ""})
	c.JSON(status, gin.H{"success": true, "message": "", "data": gin.H{
		"invite": invite, "state": invite.State(now), "code": secret, "created": secret != "", "activation_available": service.OnboardingSignupAvailable(),
	}})
}

func ListOnboardingInvites(c *gin.Context) {
	page := common.GetPageQuery(c)
	if page.Page < 1 || page.Page > 1000000 || page.PageSize < 1 {
		onboardingInviteError(c, model.ErrOnboardingInput)
		return
	}
	now := common.GetTimestamp()
	items, total, err := model.ListOnboardingInvites(page.GetStartIdx(), page.GetPageSize(), c.Query("source_id"), c.Query("state"), now)
	if err != nil {
		onboardingInviteError(c, err)
		return
	}
	data := make([]gin.H, 0, len(items))
	for _, invite := range items {
		data = append(data, gin.H{"invite": invite, "state": invite.State(now)})
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "", "data": gin.H{"items": data, "total": total}})
}

func GetOnboardingInvite(c *gin.Context) {
	invite, err := model.GetOnboardingInvite(c.Param("id"))
	if err != nil {
		onboardingInviteError(c, err)
		return
	}
	events := make([]model.OnboardingInviteEvent, 0)
	if err := model.DB.Where("invite_id = ?", invite.PublicId).Order("id ASC").Limit(100).Find(&events).Error; err != nil {
		onboardingInviteError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "", "data": gin.H{
		"invite": invite, "state": invite.State(common.GetTimestamp()), "events": events,
	}})
}

func RevokeOnboardingInvite(c *gin.Context) {
	var input struct {
		ReasonCode string `json:"reason_code"`
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4096)
	if err := common.DecodeJson(c.Request.Body, &input); err != nil {
		onboardingInviteError(c, model.ErrOnboardingInput)
		return
	}
	invite, err := model.RevokeOnboardingInvite(c.Param("id"), c.GetInt("id"), input.ReasonCode, common.GetTimestamp())
	if err != nil {
		onboardingInviteError(c, err)
		return
	}
	recordManageAudit(c, "onboarding.invite.revoke", map[string]any{"invite_id": invite.PublicId, "source_id": invite.SourceId})
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "", "data": gin.H{
		"invite": invite, "state": invite.State(common.GetTimestamp()),
	}})
}

// OnboardingInvitesEnabled is a process-level launch gate, closed by default.
func OnboardingInvitesEnabled(c *gin.Context) {
	if !common.GetEnvOrDefaultBool("ONBOARDING_INVITES_ENABLED", false) {
		c.AbortWithStatus(http.StatusNotFound)
		return
	}
	c.Next()
}
