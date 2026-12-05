package controller

import (
	"errors"
	"net/http"
	"regexp"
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

// Only non-secret account aliases are published to native finance sessions.
func GetCorporatePurchaseConfig(c *gin.Context) {
	accounts := make([]string, 0)
	seen := make(map[string]bool)
	valid := regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)
	for value := range strings.SplitSeq(common.GetEnvOrDefaultString("CORPORATE_PURCHASE_ACCOUNTS", ""), ",") {
		account := strings.TrimSpace(value)
		if valid.MatchString(account) && !seen[account] {
			accounts = append(accounts, account)
			seen[account] = true
		}
	}
	group := common.GetEnvOrDefaultString("ENTERPRISE_FORMAL_GROUP", "")
	if group == "" || len(group) > 64 || strings.TrimSpace(group) != group || group == "auto" || !ratio_setting.ContainsGroupRatio(group) {
		group = ""
	}
	common.ApiSuccess(c, gin.H{"receiving_accounts": accounts, "formal_group": group, "payment_ready": operation_setting.IsPaymentComplianceConfirmed()})
}

func CorporatePurchasesEnabled(c *gin.Context) {
	if !common.GetEnvOrDefaultBool("CORPORATE_PURCHASE_ENABLED", false) {
		c.AbortWithStatus(http.StatusNotFound)
		return
	}
	if !common.SessionCookieSecure {
		corporatePurchaseError(c, model.ErrCorporatePurchaseUnavailable)
		c.Abort()
		return
	}
	c.Next()
}

func corporatePurchaseError(c *gin.Context, err error) {
	status, code := http.StatusServiceUnavailable, "CORPORATE_PURCHASE_UNAVAILABLE"
	switch {
	case errors.Is(err, model.ErrCorporatePurchaseInput):
		status, code = http.StatusBadRequest, "CORPORATE_PURCHASE_INVALID_INPUT"
	case errors.Is(err, model.ErrCorporatePurchaseDenied):
		status, code = http.StatusForbidden, "CORPORATE_PURCHASE_DENIED"
	case errors.Is(err, model.ErrCorporatePurchaseConflict):
		status, code = http.StatusConflict, "CORPORATE_PURCHASE_CONFLICT"
	case errors.Is(err, model.ErrTopUpQuotaLimitExceeded):
		status, code = http.StatusConflict, "CORPORATE_PURCHASE_CAPACITY"
	case errors.Is(err, gorm.ErrRecordNotFound):
		status, code = http.StatusNotFound, "CORPORATE_PURCHASE_NOT_FOUND"
	}
	// Raw ORM errors, receipt identifiers and proof headers never enter responses.
	common.ApiErrorStatus(c, status, common.NewMessage("Operation failed"), gin.H{"code": code})
}

func CreateCorporatePurchase(c *gin.Context) {
	if !requirePaymentCompliance(c) {
		return
	}
	var quote model.CorporatePurchaseQuote
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4096)
	if c.ContentType() != "application/json" || common.DecodeJson(c.Request.Body, &quote) != nil {
		corporatePurchaseError(c, model.ErrCorporatePurchaseInput)
		return
	}
	order, err := model.CreateCorporatePurchase(c.GetInt("id"), c.GetHeader("Idempotency-Key"), quote)
	if err != nil {
		corporatePurchaseError(c, err)
		return
	}
	common.ApiSuccess(c, order)
}

func GetCorporatePurchase(c *gin.Context) {
	order, err := model.GetCorporatePurchase(c.Param("id"))
	if err != nil {
		corporatePurchaseError(c, err)
		return
	}
	common.ApiSuccess(c, order)
}

func ListCorporatePurchases(c *gin.Context) {
	userId := 0
	var err error
	if value := c.Query("user_id"); value != "" {
		userId, err = strconv.Atoi(value)
		if err != nil || userId <= 0 {
			corporatePurchaseError(c, model.ErrCorporatePurchaseInput)
			return
		}
	}
	page := common.GetPageQuery(c)
	if page.GetPage() < 1 || page.GetPage() > 1_000_000 || page.GetPageSize() < 1 || page.GetPageSize() > 100 {
		corporatePurchaseError(c, model.ErrCorporatePurchaseInput)
		return
	}
	items, total, err := model.ListCorporatePurchases(userId, c.Query("operation_id"), page)
	if err != nil {
		corporatePurchaseError(c, err)
		return
	}
	page.SetItems(items)
	page.SetTotal(int(total))
	common.ApiSuccess(c, page)
}

func ConfirmCorporatePurchase(c *gin.Context) {
	if !requirePaymentCompliance(c) {
		return
	}
	var input model.CorporatePurchaseConfirmation
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4096)
	if c.ContentType() != "application/json" || common.DecodeJson(c.Request.Body, &input) != nil {
		corporatePurchaseError(c, model.ErrCorporatePurchaseInput)
		return
	}
	input.PurchaseId, input.OperationId = c.Param("id"), c.GetHeader("Idempotency-Key")
	input, err := model.NormalizeCorporatePurchaseConfirmation(input)
	if err != nil {
		corporatePurchaseError(c, err)
		return
	}
	context, err := common.Marshal(input)
	if err != nil {
		corporatePurchaseError(c, err)
		return
	}
	proof := middleware.RequireSecurityProof(c, service.VerificationOperation{Scope: service.VerificationScopeCorporatePurchaseConfirm, Context: context})
	if proof == nil {
		return
	}
	order, err := model.ConfirmCorporatePurchase(proof.AuthSessionIdentity, input, c.ClientIP())
	if err != nil {
		corporatePurchaseError(c, err)
		return
	}
	common.ApiSuccess(c, order)
}

func CancelCorporatePurchase(c *gin.Context) {
	order, err := model.CancelCorporatePurchase(c.GetInt("id"), c.Param("id"), c.GetHeader("Idempotency-Key"))
	if err != nil {
		corporatePurchaseError(c, err)
		return
	}
	common.ApiSuccess(c, order)
}

func ActivateCorporatePurchase(c *gin.Context) {
	if !requirePaymentCompliance(c) {
		return
	}
	var input model.EnterpriseFormalActivation
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4096)
	if c.ContentType() != "application/json" || common.DecodeJson(c.Request.Body, &input) != nil {
		enterpriseTrialError(c, model.ErrEnterpriseTrialInput)
		return
	}
	input.PurchaseId, input.OperationId = c.Param("id"), c.GetHeader("Idempotency-Key")
	input, err := model.NormalizeEnterpriseFormalActivation(input)
	if err != nil || input.FormalGroup != common.GetEnvOrDefaultString("ENTERPRISE_FORMAL_GROUP", "") || !ratio_setting.ContainsGroupRatio(input.FormalGroup) {
		enterpriseTrialError(c, model.ErrEnterpriseTrialInput)
		return
	}
	context, err := common.Marshal(input)
	if err != nil {
		enterpriseTrialError(c, err)
		return
	}
	proof := middleware.RequireSecurityProof(c, service.VerificationOperation{Scope: service.VerificationScopeCorporatePurchaseActivate, Context: context})
	if proof == nil {
		return
	}
	result, err := model.ActivateEnterpriseFormal(proof.AuthSessionIdentity, input)
	if err != nil {
		enterpriseTrialError(c, err)
		return
	}
	common.ApiSuccess(c, result)
}

// Admission remains readable when trial issuance is disabled. The purchase
// group already requires the same native administrator session as its details.
func GetCorporatePurchaseAdmission(c *gin.Context) {
	order, err := model.GetCorporatePurchase(c.Param("id"))
	if err != nil {
		corporatePurchaseError(c, err)
		return
	}
	admission, err := model.GetEnterpriseTrialOverview(order.UserId)
	if err != nil {
		enterpriseTrialError(c, err)
		return
	}
	common.ApiSuccess(c, gin.H{"purchase_id": order.PublicId, "user_id": order.UserId, "admission": admission})
}
