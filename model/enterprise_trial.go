package model

import (
	"errors"
	"slices"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const EnterpriseTrialLifetime int64 = 14 * 24 * 60 * 60

var (
	ErrEnterpriseTrialInput          = errors.New("enterprise trial invalid input")
	ErrEnterpriseTrialConflict       = errors.New("enterprise trial operation conflict")
	ErrEnterpriseTrialDenied   error = common.NewMessage("Operation failed")
)

// This is an admission/grant receipt, never a second wallet. Native subscriptions
// own every quota, reservation, settlement and refund. No public deletion API.
type EnterpriseTrial struct {
	Id                  int    `json:"id"`
	UserId              int    `gorm:"not null;uniqueIndex" json:"user_id"`
	CustomerRef         string `gorm:"type:varchar(64);not null;uniqueIndex" json:"customer_ref"`
	InviteId            string `gorm:"type:varchar(32);not null;uniqueIndex" json:"invite_id"`
	SubscriptionId      *int   `gorm:"uniqueIndex" json:"subscription_id"`
	PlanId              int    `gorm:"not null" json:"plan_id"`
	Status              string `gorm:"type:varchar(16);not null" json:"status"`
	ActivatedAt         int64  `gorm:"not null" json:"activated_at"`
	ExpiresAt           int64  `gorm:"not null" json:"expires_at"`
	TrialGroup          string `gorm:"type:varchar(64);not null" json:"trial_group"`
	Models              string `gorm:"type:text;not null" json:"-"`
	GrantOperation      string `gorm:"type:varchar(32);not null" json:"-"`
	GrantedBy           int    `gorm:"not null" json:"granted_by"`
	GrantedAt           int64  `gorm:"not null" json:"granted_at"`
	ConversionOperation string `gorm:"type:varchar(32)" json:"-"`
	ConversionRef       string `gorm:"type:varchar(255)" json:"conversion_ref,omitempty"`
	ConvertedBy         int    `json:"converted_by,omitempty"`
	ConvertedAt         int64  `json:"converted_at,omitempty"`
}

type EnterpriseTrialPolicy struct {
	PlanId int
	Group  string
	Models []string
}

func GetEnterpriseTrial(userId int) (*EnterpriseTrial, error) {
	var trial EnterpriseTrial
	err := DB.Where("user_id = ?", userId).Take(&trial).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &trial, err
}

// A verified enterprise signup is pending even before its first grant. This
// also covers historical invitations, without rewriting accounts on startup.
func EnterpriseTrialManagedUser(tx *gorm.DB, userId int) (bool, error) {
	var trial EnterpriseTrial
	err := tx.Where("user_id = ?", userId).Take(&trial).Error
	if err == nil {
		return trial.Status != "formal", nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return false, err
	}
	var count int64
	err = tx.Model(&OnboardingInvite{}).Where("used_by = ? AND used_at > 0 AND customer_kind = ?", userId, "enterprise").Count(&count).Error
	return count > 0, err
}

// EnterpriseStripeFormalGroup is the checkout destination for a granted trial
// that has ended. Pending invitations still require the regular trial grant.
func EnterpriseStripeFormalGroup(userId int) (string, error) {
	group := common.GetEnvOrDefaultString("ENTERPRISE_FORMAL_GROUP", "")
	if !common.GetEnvOrDefaultBool("ENTERPRISE_TRIAL_ENABLED", false) || group == "" || group == "auto" || len(group) > 64 || !ratio_setting.ContainsGroupRatio(group) {
		return "", nil
	}
	trial, err := GetEnterpriseTrial(userId)
	if err != nil || trial == nil || trial.Status != "trial" || trial.SubscriptionId == nil || trial.TrialGroup == group {
		return "", err
	}
	var sub UserSubscription
	if err := DB.Where("id = ? AND user_id = ? AND plan_id = ?", *trial.SubscriptionId, userId, trial.PlanId).Take(&sub).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return "", nil
		}
		return "", err
	}
	if trial.ExpiresAt <= GetDBTimestamp() || (sub.AmountTotal > 0 && sub.AmountUsed >= sub.AmountTotal) {
		return group, nil
	}
	return "", nil
}

func protectEnterpriseTrialSubscription(tx *gorm.DB, subscriptionId int) error {
	var count int64
	if err := tx.Model(&EnterpriseTrial{}).Where("subscription_id = ?", subscriptionId).Count(&count).Error; err != nil {
		return err
	}
	if count != 0 {
		return ErrEnterpriseTrialDenied
	}
	return nil
}

func authorizeEnterpriseSubscriptionCreation(tx *gorm.DB, userId, planId int) error {
	var trial EnterpriseTrial
	err := tx.Where("user_id = ?", userId).Take(&trial).Error
	if err == nil {
		if trial.Status == "formal" || (trial.Status == "trial" && trial.SubscriptionId == nil && trial.PlanId == planId) {
			return nil
		}
		return ErrEnterpriseTrialDenied
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	managed, err := EnterpriseTrialManagedUser(tx, userId)
	if err != nil {
		return err
	}
	if managed {
		return ErrEnterpriseTrialDenied
	}
	return nil
}

func GrantEnterpriseTrial(actor, userId int, inviteId, customerRef, operation string, policy EnterpriseTrialPolicy) (*EnterpriseTrial, error) {
	if actor <= 0 || userId <= 0 || !onboardingOperationID.MatchString(operation) || !onboardingOperationID.MatchString(inviteId) ||
		!onboardingSourceID.MatchString(customerRef) || policy.PlanId <= 0 || policy.Group == "" || len(policy.Models) == 0 {
		return nil, ErrEnterpriseTrialInput
	}
	for _, name := range policy.Models {
		if name == "" || name != strings.TrimSpace(name) || len(name) > 256 || strings.ContainsAny(name, "*\r\n") {
			return nil, ErrEnterpriseTrialInput
		}
	}
	encoded, err := common.Marshal(policy.Models)
	if err != nil {
		return nil, err
	}
	var result EnterpriseTrial
	err = DB.Transaction(func(tx *gorm.DB) error {
		// First write serializes SQLite too. No affected-row inference (MySQL
		// clientFoundRows); the locked native user is checked explicitly below.
		if err := tx.Model(&User{}).Where("id = ?", userId).UpdateColumn("id", gorm.Expr("id")).Error; err != nil {
			return err
		}
		var user User
		if err := lockForUpdate(tx).Where("id = ?", userId).Take(&user).Error; err != nil {
			return err
		}
		if user.Role != common.RoleCommonUser || user.Status != common.UserStatusEnabled {
			return ErrEnterpriseTrialDenied
		}
		var existing EnterpriseTrial
		err := tx.Where("user_id = ?", userId).Take(&existing).Error
		if err == nil {
			if existing.GrantOperation != operation || existing.CustomerRef != customerRef || existing.InviteId != inviteId {
				return ErrEnterpriseTrialConflict
			}
			result = existing
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		var invite OnboardingInvite
		if err := lockForUpdate(tx).Where("public_id = ? AND used_by = ? AND used_at > 0 AND customer_kind = ?", inviteId, userId, "enterprise").Take(&invite).Error; err != nil {
			return ErrEnterpriseTrialDenied
		}
		now := getDBTimestamp(tx)
		if invite.UsedAt > now || invite.UsedAt <= 0 || now-invite.UsedAt >= EnterpriseTrialLifetime {
			return ErrEnterpriseTrialDenied
		}
		var plan SubscriptionPlan
		if err := tx.Where("id = ?", policy.PlanId).Take(&plan).Error; err != nil {
			return err
		}
		if !validEnterpriseTrialPlan(&plan, policy.Group) {
			return ErrEnterpriseTrialInput
		}
		var otherSubscriptions int64
		if err := tx.Model(&UserSubscription{}).Where("user_id = ?", userId).Count(&otherSubscriptions).Error; err != nil {
			return err
		}
		if otherSubscriptions != 0 {
			return ErrEnterpriseTrialConflict
		}
		result = EnterpriseTrial{UserId: userId, CustomerRef: customerRef, InviteId: inviteId, PlanId: plan.Id, Status: "trial", ActivatedAt: invite.UsedAt,
			ExpiresAt: invite.UsedAt + EnterpriseTrialLifetime, TrialGroup: policy.Group, Models: string(encoded), GrantOperation: operation, GrantedBy: actor, GrantedAt: now}
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&result).Error; err != nil {
			return err
		}
		var persisted EnterpriseTrial
		if err := tx.Where("user_id = ?", userId).Take(&persisted).Error; err != nil {
			return ErrEnterpriseTrialConflict
		}
		if persisted.GrantOperation != operation || persisted.CustomerRef != customerRef || persisted.InviteId != inviteId {
			return ErrEnterpriseTrialConflict
		}
		sub, err := CreateUserSubscriptionFromPlanTx(tx, userId, &plan, "admin")
		if err != nil {
			return err
		}
		if err := tx.Model(sub).Updates(map[string]any{"start_time": result.ActivatedAt, "end_time": result.ExpiresAt}).Error; err != nil {
			return err
		}
		result.Id, result.SubscriptionId = persisted.Id, &sub.Id
		if err := tx.Model(&result).Update("subscription_id", sub.Id).Error; err != nil {
			return err
		}
		return tx.Create(&OnboardingInviteEvent{InviteId: inviteId, SourceId: invite.SourceId, ActorUserId: actor, Action: "trial_granted", CreatedAt: now}).Error
	})
	if err != nil {
		return nil, err
	}
	refreshSubscriptionUserGroupCache(userId, "enterprise trial grant")
	return &result, nil
}

// ValidateEnterpriseTrialAccess never trusts a browser preference or cached
// expiry. The caller is authenticated before this DB-backed admission check.
func ValidateEnterpriseTrialAccess(userId int) (*EnterpriseTrial, error) {
	trial, err := GetEnterpriseTrial(userId)
	if err != nil {
		return nil, err
	}
	if trial == nil {
		managed, err := EnterpriseTrialManagedUser(DB, userId)
		if err != nil {
			return nil, err
		}
		if managed {
			return nil, ErrEnterpriseTrialDenied
		}
		return nil, nil
	}
	if trial.Status == "formal" {
		return nil, nil
	}
	if !common.GetEnvOrDefaultBool("ENTERPRISE_TRIAL_ENABLED", false) || trial.Status != "trial" || trial.ExpiresAt <= GetDBTimestamp() || trial.SubscriptionId == nil {
		return nil, ErrEnterpriseTrialDenied
	}
	var sub UserSubscription
	if err := DB.Where("id = ? AND user_id = ?", *trial.SubscriptionId, userId).Take(&sub).Error; err != nil {
		return nil, err
	}
	if sub.Status != "active" || sub.EndTime != trial.ExpiresAt || sub.AmountTotal <= 0 || sub.AmountUsed >= sub.AmountTotal || sub.NextResetTime != 0 || sub.AllowWalletOverflow {
		return nil, ErrEnterpriseTrialDenied
	}
	var plan SubscriptionPlan
	if err := DB.Where("id = ?", sub.PlanId).Take(&plan).Error; err != nil {
		return nil, err
	}
	if plan.QuotaResetPeriod != SubscriptionResetNever {
		return nil, ErrEnterpriseTrialDenied
	}
	return trial, nil
}

func (trial *EnterpriseTrial) AllowsModel(name, group string) bool {
	var models []string
	return trial.ExpiresAt > GetDBTimestamp() && group == trial.TrialGroup && common.UnmarshalJsonStr(trial.Models, &models) == nil && slices.Contains(models, name)
}

type EnterpriseTrialConversion struct {
	UserId      int    `json:"user_id"`
	TradeNo     string `json:"trade_no"`
	OperationId string `json:"operation_id"`
	FormalGroup string `json:"formal_group"`
}

func NormalizeEnterpriseTrialConversion(input EnterpriseTrialConversion) (EnterpriseTrialConversion, error) {
	if input.UserId <= 0 || !onboardingOperationID.MatchString(input.OperationId) || input.TradeNo == "" || len(input.TradeNo) > 255 || strings.TrimSpace(input.TradeNo) != input.TradeNo || input.FormalGroup == "" || input.FormalGroup == "auto" || len(input.FormalGroup) > 64 || strings.TrimSpace(input.FormalGroup) != input.FormalGroup {
		return input, ErrEnterpriseTrialInput
	}
	return input, nil
}

// Keep the legacy receipt endpoint as a thin adapter to purchase-backed
// admission. The canonical transaction rechecks the purchase, native receipt,
// customer, administrator session, quota and idempotency under its own locks.
func ConvertEnterpriseTrial(identity AuthSessionIdentity, userId int, operation, tradeNo, formalGroup string) (*EnterpriseTrial, error) {
	if _, err := NormalizeEnterpriseTrialConversion(EnterpriseTrialConversion{UserId: userId, TradeNo: tradeNo, OperationId: operation, FormalGroup: formalGroup}); err != nil {
		return nil, err
	}
	var purchase CorporatePurchase
	if err := DB.Where("trade_no = ? AND user_id = ? AND status = ?", tradeNo, userId, "confirmed").Take(&purchase).Error; err != nil {
		return nil, ErrEnterpriseTrialDenied
	}
	trial, err := GetEnterpriseTrial(userId)
	if err != nil || trial == nil {
		return nil, ErrEnterpriseTrialDenied
	}
	return ActivateEnterpriseFormal(identity, EnterpriseFormalActivation{PurchaseId: purchase.PublicId, UserId: userId, CustomerRef: trial.CustomerRef, OperationId: operation, FormalGroup: formalGroup})
}

// Shared by the read-only preview and the transactional grant. The preview is
// informative; GrantEnterpriseTrial always rechecks these rules under its lock.
func validEnterpriseTrialPlan(plan *SubscriptionPlan, group string) bool {
	return !plan.Enabled && plan.DurationUnit == SubscriptionDurationDay && plan.DurationValue == 14 && plan.TotalAmount > 0 && plan.TotalAmount <= int64(common.MaxWalletQuota) &&
		plan.QuotaResetPeriod == SubscriptionResetNever && plan.MaxPurchasePerUser == 1 && plan.UpgradeGroup == group && plan.DowngradeGroup == "" &&
		plan.AllowWalletOverflow != nil && !*plan.AllowWalletOverflow && plan.AllowBalancePay != nil && !*plan.AllowBalancePay
}

// EnterpriseTrialStatus contains only the customer's own display data. Never
// embed EnterpriseTrial: its administrative and commercial fields are private.
type EnterpriseTrialStatus struct {
	State           string   `json:"state"`
	ExpiresAt       int64    `json:"expires_at"`
	AmountTotal     int64    `json:"amount_total"`
	AmountUsed      int64    `json:"amount_used"`
	AmountRemaining int64    `json:"amount_remaining"`
	Models          []string `json:"models"`
	Group           string   `json:"group"`
}

type EnterpriseTrialOverview struct {
	EnterpriseTrialStatus
	InviteId      string   `json:"invite_id"`
	CustomerRef   string   `json:"customer_ref"`
	ConversionRef string   `json:"conversion_ref"`
	GrantReady    bool     `json:"grant_ready"`
	ConvertReady  bool     `json:"convert_ready"`
	GrantAmount   int64    `json:"grant_amount"`
	GrantModels   []string `json:"grant_models"`
	FormalGroup   string   `json:"formal_group"`
}

func GetEnterpriseTrialOverview(userId int) (*EnterpriseTrialOverview, error) {
	var user User
	if err := DB.Where("id = ?", userId).Take(&user).Error; err != nil {
		return nil, err
	}
	result := &EnterpriseTrialOverview{EnterpriseTrialStatus: EnterpriseTrialStatus{State: "none", Models: []string{}}, GrantModels: []string{}}
	trial, err := GetEnterpriseTrial(userId)
	if err != nil {
		return nil, err
	}
	if trial == nil {
		var invite OnboardingInvite
		err := DB.Where("used_by = ? AND used_at > 0 AND customer_kind = ?", userId, "enterprise").Order("used_at ASC").Take(&invite).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return result, nil
		}
		if err != nil {
			return nil, err
		}
		result.State, result.InviteId, result.ExpiresAt = "pending", invite.PublicId, invite.UsedAt+EnterpriseTrialLifetime
		now := GetDBTimestamp()
		if invite.UsedAt > now || result.ExpiresAt <= now {
			result.State = "expired"
		}
	} else {
		result.State, result.ExpiresAt = trial.Status, trial.ExpiresAt
		result.InviteId, result.CustomerRef, result.ConversionRef = trial.InviteId, trial.CustomerRef, trial.ConversionRef
		if trial.Status == "formal" {
			return result, nil
		}
		result.State = "blocked"
		if trial.Status == "trial" && trial.SubscriptionId != nil {
			var sub UserSubscription
			err := DB.Where("id = ? AND user_id = ?", *trial.SubscriptionId, userId).Take(&sub).Error
			if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
				return nil, err
			}
			if err == nil {
				result.AmountTotal, result.AmountUsed = sub.AmountTotal, sub.AmountUsed
				result.AmountRemaining = max(int64(0), sub.AmountTotal-sub.AmountUsed)
			}
			if trial.ExpiresAt <= GetDBTimestamp() {
				result.State = "expired"
				result.AmountRemaining = 0
			} else if err == nil && sub.AmountTotal > 0 && sub.AmountUsed >= sub.AmountTotal {
				result.State = "exhausted"
			} else if _, accessErr := ValidateEnterpriseTrialAccess(userId); accessErr == nil {
				result.State = "active"
			} else if !errors.Is(accessErr, ErrEnterpriseTrialDenied) && !errors.Is(accessErr, gorm.ErrRecordNotFound) {
				return nil, accessErr
			}
		}
		if err := common.UnmarshalJsonStr(trial.Models, &result.Models); err != nil {
			return nil, err
		}
		result.Group = trial.TrialGroup
	}
	if user.Status != common.UserStatusEnabled || user.Role != common.RoleCommonUser {
		result.State = "blocked"
	}
	return result, nil
}

func PreviewEnterpriseTrialGrant(userId int, policy EnterpriseTrialPolicy) (int64, bool, error) {
	var plan SubscriptionPlan
	err := DB.Where("id = ?", policy.PlanId).Take(&plan).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	if !validEnterpriseTrialPlan(&plan, policy.Group) {
		return 0, false, nil
	}
	var count int64
	if err := DB.Model(&UserSubscription{}).Where("user_id = ?", userId).Count(&count).Error; err != nil {
		return 0, false, err
	}
	return plan.TotalAmount, count == 0, nil
}
