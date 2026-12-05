package controller

import (
	"errors"
	"net/http"
	"net/mail"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"golang.org/x/net/idna"
	"gorm.io/gorm"
)

type referralRegistrationView struct {
	Id          int    `json:"id"`
	MaskedEmail string `json:"masked_email"`
	EarnedQuota int    `json:"earned_quota"`
	CreatedAt   int64  `json:"created_at"`
}

type referralSettlementView struct {
	Id            int    `json:"id"`
	Kind          string `json:"kind"`
	MaskedEmail   string `json:"masked_email"`
	CreditedQuota int    `json:"credited_quota"`
	RateBps       int    `json:"rate_bps"`
	Quota         int    `json:"quota"`
	QuotaPerUnit  string `json:"quota_per_unit"`
	CreatedAt     int64  `json:"created_at"`
}

func maskReferralEmail(email string) string {
	address, err := mail.ParseAddress(email)
	if err != nil || address.Address != email {
		return ""
	}
	local, domain, ok := strings.Cut(email, "@")
	dot := strings.LastIndexByte(domain, '.')
	if !ok || local == "" || dot <= 0 || dot == len(domain)-1 {
		return ""
	}
	asciiDomain, err := idna.Lookup.ToASCII(domain)
	if err != nil || len(asciiDomain) > 253 {
		return ""
	}
	for label := range strings.SplitSeq(asciiDomain, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return ""
		}
		for _, character := range label {
			if !((character >= 'a' && character <= 'z') || (character >= 'A' && character <= 'Z') || (character >= '0' && character <= '9') || character == '-') {
				return ""
			}
		}
	}
	return string([]rune(local)[0]) + "***@" + string([]rune(domain)[0]) + "***" + domain[dot:]
}

func GetReferralOverview(c *gin.Context) {
	userId := c.GetInt("id")
	if c.Param("id") != "" {
		var err error
		userId, err = strconv.Atoi(c.Param("id"))
		if err != nil || userId <= 0 {
			onboardingSignupError(c, http.StatusBadRequest)
			return
		}
	}
	grant, err := model.GetReferralChannel(userId)
	if err != nil {
		onboardingSignupError(c, http.StatusServiceUnavailable)
		return
	}
	user, err := model.GetUserById(userId, false)
	if err != nil && !(c.Param("id") != "" && errors.Is(err, gorm.ErrRecordNotFound)) {
		onboardingSignupError(c, http.StatusNotFound)
		return
	}
	code := ""
	if err == nil && grant.Enabled && user.Status == common.UserStatusEnabled {
		code = user.AffCode
	}
	page := common.GetPageQuery(c)
	if page.Page < 1 || page.Page > 1000000 || page.PageSize < 1 {
		onboardingSignupError(c, http.StatusBadRequest)
		return
	}
	var rows []model.ReferralRegistration
	query := model.DB.Model(&model.ReferralRegistration{}).Where("inviter_id = ?", userId)
	var total int64
	if err = query.Count(&total).Error; err == nil {
		err = query.Order("id DESC").Offset(page.GetStartIdx()).Limit(page.GetPageSize()).Find(&rows).Error
	}
	if err != nil {
		onboardingSignupError(c, http.StatusServiceUnavailable)
		return
	}
	var settlements []model.ReferralSettlement
	var settlementTotal int64
	ledger := model.DB.Model(&model.ReferralSettlement{}).Where("inviter_id = ?", userId)
	if err = ledger.Count(&settlementTotal).Error; err == nil {
		err = ledger.Order("id DESC").Offset(page.GetStartIdx()).Limit(page.GetPageSize()).Find(&settlements).Error
	}
	if err != nil {
		onboardingSignupError(c, http.StatusServiceUnavailable)
		return
	}
	var items any = rows
	var history any = settlements
	if c.Param("id") == "" {
		customerIDs := make([]int, 0, len(rows)+len(settlements))
		for _, row := range rows {
			customerIDs = append(customerIDs, row.UserId)
		}
		for _, row := range settlements {
			if row.Kind == "earn" {
				customerIDs = append(customerIDs, row.UserId)
			}
		}
		maskedEmails := make(map[int]string)
		earnedQuotas := make(map[int]int)
		if len(customerIDs) > 0 {
			var customers []struct {
				Id    int
				Email string
			}
			err = model.DB.Model(&model.User{}).Select("users.id, users.email").
				Joins("JOIN referral_registrations ON referral_registrations.user_id = users.id").
				Where("referral_registrations.inviter_id = ? AND users.id IN ?", userId, customerIDs).Find(&customers).Error
			if err != nil {
				onboardingSignupError(c, http.StatusServiceUnavailable)
				return
			}
			for _, customer := range customers {
				maskedEmails[customer.Id] = maskReferralEmail(customer.Email)
			}
			var totals []struct {
				UserId int
				Quota  int
			}
			err = model.DB.Model(&model.ReferralSettlement{}).Select("user_id, SUM(quota) AS quota").
				Where("inviter_id = ? AND kind = ? AND user_id IN ?", userId, "earn", customerIDs).
				Group("user_id").Find(&totals).Error
			if err != nil {
				onboardingSignupError(c, http.StatusServiceUnavailable)
				return
			}
			for _, total := range totals {
				earnedQuotas[total.UserId] = total.Quota
			}
		}
		registrations := make([]referralRegistrationView, 0, len(rows))
		for _, row := range rows {
			registrations = append(registrations, referralRegistrationView{Id: row.Id, MaskedEmail: maskedEmails[row.UserId], EarnedQuota: earnedQuotas[row.UserId], CreatedAt: row.CreatedAt})
		}
		receipts := make([]referralSettlementView, 0, len(settlements))
		for _, row := range settlements {
			email := ""
			if row.Kind == "earn" {
				email = maskedEmails[row.UserId]
			}
			receipts = append(receipts, referralSettlementView{Id: row.Id, Kind: row.Kind, MaskedEmail: email, CreditedQuota: row.CreditedQuota, RateBps: row.RateBps, Quota: row.Quota, QuotaPerUnit: row.QuotaPerUnit, CreatedAt: row.CreatedAt})
		}
		items, history = registrations, receipts
	}
	common.ApiSuccess(c, gin.H{"enabled": grant.Enabled, "code": code, "items": items, "total": total, "registration_enabled": common.ReferralRegistrationEnabled(), "rebate_bps": grant.RebateBps, "available_quota": user.AffQuota, "history_quota": user.AffHistoryQuota, "rewards_enabled": common.ReferralRewardsEnabled(), "settlements": history, "settlement_total": settlementTotal})
}

func SetReferralPermission(c *gin.Context) {
	var input service.AdminUserManageContext
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4096)
	if c.ContentType() != "application/json" || common.DecodeJson(c.Request.Body, &input) != nil || input.UserID <= 0 || (input.Action != "grant_referral" && input.Action != "revoke_referral" && input.Action != "set_referral_rate") {
		onboardingSignupError(c, http.StatusBadRequest)
		return
	}
	context, err := common.Marshal(input)
	if err != nil {
		onboardingSignupError(c, http.StatusBadRequest)
		return
	}
	proof := middleware.RequireSecurityProof(c, service.VerificationOperation{Scope: service.VerificationScopeAdminUserManage, Context: context})
	if proof == nil {
		return
	}
	if err = model.ManageReferralChannel(proof.AuthSessionIdentity, input.UserID, input.Action, input.RebateBps); err != nil {
		onboardingSignupError(c, http.StatusForbidden)
		return
	}
	recordManageAudit(c, "referral.permission", map[string]any{"user_id": input.UserID, "action": input.Action, "rebate_bps": input.RebateBps})
	common.ApiSuccess(c, gin.H{"user_id": input.UserID})
}
