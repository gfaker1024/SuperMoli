package controller

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func EnterpriseTrialsEnabled(c *gin.Context) {
	if !common.GetEnvOrDefaultBool("ENTERPRISE_TRIAL_ENABLED", false) {
		c.AbortWithStatus(http.StatusNotFound)
		return
	}
	c.Next()
}

func enterpriseTrialError(c *gin.Context, err error) {
	status, code := http.StatusServiceUnavailable, "ENTERPRISE_TRIAL_UNAVAILABLE"
	switch {
	case errors.Is(err, model.ErrEnterpriseTrialInput):
		status, code = http.StatusBadRequest, "ENTERPRISE_TRIAL_INVALID_INPUT"
	case errors.Is(err, model.ErrEnterpriseTrialConflict):
		status, code = http.StatusConflict, "ENTERPRISE_TRIAL_CONFLICT"
	case errors.Is(err, model.ErrEnterpriseTrialDenied):
		status, code = http.StatusForbidden, "ENTERPRISE_TRIAL_DENIED"
	case errors.Is(err, gorm.ErrRecordNotFound):
		status, code = http.StatusNotFound, "ENTERPRISE_TRIAL_NOT_FOUND"
	}
	common.ApiErrorStatus(c, status, common.NewMessage("Operation failed"), gin.H{"code": code})
}

func GetEnterpriseTrial(c *gin.Context) {
	userId, err := strconv.Atoi(c.Param("id"))
	if err != nil || userId <= 0 {
		enterpriseTrialError(c, model.ErrEnterpriseTrialInput)
		return
	}
	trial, err := model.GetEnterpriseTrial(userId)
	if err != nil {
		enterpriseTrialError(c, err)
		return
	}
	common.ApiSuccess(c, trial)
}

func GrantEnterpriseTrial(c *gin.Context) {
	if !requirePaymentCompliance(c) {
		return
	}
	var input struct {
		UserId      int    `json:"user_id"`
		InviteId    string `json:"invite_id"`
		CustomerRef string `json:"customer_ref"`
	}
	if c.ContentType() != "application/json" {
		c.AbortWithStatus(http.StatusUnsupportedMediaType)
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4096)
	if err := common.DecodeJson(c.Request.Body, &input); err != nil {
		enterpriseTrialError(c, model.ErrEnterpriseTrialInput)
		return
	}
	policy, err := enterpriseTrialPolicy()
	if err != nil {
		enterpriseTrialError(c, err)
		return
	}
	trial, err := model.GrantEnterpriseTrial(c.GetInt("id"), input.UserId, input.InviteId, input.CustomerRef,
		c.GetHeader("Idempotency-Key"), policy)
	if err != nil {
		enterpriseTrialError(c, err)
		return
	}
	common.ApiSuccess(c, trial)
}

func ConvertEnterpriseTrial(c *gin.Context) {
	if !requirePaymentCompliance(c) {
		return
	}
	var input struct {
		UserId  int    `json:"user_id"`
		TradeNo string `json:"trade_no"`
	}
	if c.ContentType() != "application/json" {
		c.AbortWithStatus(http.StatusUnsupportedMediaType)
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4096)
	if err := common.DecodeJson(c.Request.Body, &input); err != nil {
		enterpriseTrialError(c, model.ErrEnterpriseTrialInput)
		return
	}
	group := common.GetEnvOrDefaultString("ENTERPRISE_FORMAL_GROUP", "")
	if group == "auto" || !ratio_setting.ContainsGroupRatio(group) {
		enterpriseTrialError(c, model.ErrEnterpriseTrialInput)
		return
	}
	conversion, err := model.NormalizeEnterpriseTrialConversion(model.EnterpriseTrialConversion{UserId: input.UserId, TradeNo: input.TradeNo, OperationId: c.GetHeader("Idempotency-Key"), FormalGroup: group})
	if err != nil {
		enterpriseTrialError(c, err)
		return
	}
	context, err := common.Marshal(conversion)
	if err != nil {
		enterpriseTrialError(c, model.ErrEnterpriseTrialInput)
		return
	}
	proof := middleware.RequireSecurityProof(c, service.VerificationOperation{Scope: service.VerificationScopeEnterpriseTrialConvert, Context: context})
	if proof == nil {
		return
	}
	trial, err := model.ConvertEnterpriseTrial(proof.AuthSessionIdentity, input.UserId, conversion.OperationId, input.TradeNo, group)
	if err != nil {
		enterpriseTrialError(c, err)
		return
	}
	common.ApiSuccess(c, trial)
}

func enterpriseTrialPolicy() (model.EnterpriseTrialPolicy, error) {
	planId, err := strconv.Atoi(common.GetEnvOrDefaultString("ENTERPRISE_TRIAL_PLAN_ID", ""))
	group := common.GetEnvOrDefaultString("ENTERPRISE_TRIAL_GROUP", "")
	rawModels := common.GetEnvOrDefaultString("ENTERPRISE_TRIAL_MODELS", "")
	models := strings.Split(rawModels, ",")
	if err != nil || group == "auto" || !ratio_setting.ContainsGroupRatio(group) || rawModels == "" || len(rawModels) > 4096 || len(models) > 128 {
		return model.EnterpriseTrialPolicy{}, model.ErrEnterpriseTrialInput
	}
	for i := range models {
		models[i] = strings.TrimSpace(models[i])
		if models[i] == "" || len(models[i]) > 256 || strings.ContainsAny(models[i], "*\r\n") {
			return model.EnterpriseTrialPolicy{}, model.ErrEnterpriseTrialInput
		}
	}
	return model.EnterpriseTrialPolicy{PlanId: planId, Group: group, Models: models}, nil
}

func GetEnterpriseTrialSelf(c *gin.Context) {
	overview, err := model.GetEnterpriseTrialOverview(c.GetInt("id"))
	if err != nil {
		enterpriseTrialError(c, err)
		return
	}
	common.ApiSuccess(c, overview.EnterpriseTrialStatus)
}

func GetEnterpriseTrialOverview(c *gin.Context) {
	userId, err := strconv.Atoi(c.Param("id"))
	if err != nil || userId <= 0 {
		enterpriseTrialError(c, model.ErrEnterpriseTrialInput)
		return
	}
	result, err := model.GetEnterpriseTrialOverview(userId)
	if err != nil {
		enterpriseTrialError(c, err)
		return
	}
	policy, policyErr := enterpriseTrialPolicy()
	if policyErr == nil && result.State == "pending" && operation_setting.IsPaymentComplianceConfirmed() {
		amount, ready, previewErr := model.PreviewEnterpriseTrialGrant(userId, policy)
		if previewErr != nil {
			enterpriseTrialError(c, previewErr)
			return
		}
		result.GrantReady, result.GrantAmount, result.GrantModels = ready, amount, policy.Models
	}
	group := common.GetEnvOrDefaultString("ENTERPRISE_FORMAL_GROUP", "")
	result.FormalGroup = group
	result.ConvertReady = result.CustomerRef != "" && result.State != "formal" && group != result.Group && group != "auto" &&
		ratio_setting.ContainsGroupRatio(group) && operation_setting.IsPaymentComplianceConfirmed()
	common.ApiSuccess(c, result)
}
