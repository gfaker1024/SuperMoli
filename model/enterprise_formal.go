package model

import (
	"errors"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

// Formal admission has its own operation: funding must never be retried here.
type EnterpriseFormalActivation struct {
	PurchaseId  string `json:"purchase_id"`
	UserId      int    `json:"user_id"`
	CustomerRef string `json:"customer_ref"`
	OperationId string `json:"operation_id"`
	FormalGroup string `json:"formal_group"`
}

func NormalizeEnterpriseFormalActivation(input EnterpriseFormalActivation) (EnterpriseFormalActivation, error) {
	if !onboardingOperationID.MatchString(input.PurchaseId) || !onboardingOperationID.MatchString(input.OperationId) || input.UserId <= 0 ||
		!onboardingSourceID.MatchString(input.CustomerRef) || input.FormalGroup == "" || input.FormalGroup == "auto" ||
		len(input.FormalGroup) > 64 || strings.TrimSpace(input.FormalGroup) != input.FormalGroup {
		return input, ErrEnterpriseTrialInput
	}
	return input, nil
}

func ActivateEnterpriseFormal(identity AuthSessionIdentity, input EnterpriseFormalActivation) (*EnterpriseTrial, error) {
	input, err := NormalizeEnterpriseFormalActivation(input)
	if err != nil {
		return nil, err
	}
	if _, pat := ParseAccessTokenSessionID(identity.SessionID); pat || identity.UserID <= 0 {
		return nil, ErrEnterpriseTrialDenied
	}
	var result EnterpriseTrial
	creating := false
	err = DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&User{}).Where("id = ?", identity.UserID).UpdateColumn("id", gorm.Expr("id")).Error; err != nil {
			return err
		}
		if err := ValidateAuthSessionWithTx(tx, identity); err != nil {
			return ErrEnterpriseTrialDenied
		}
		var actor User
		if err := tx.Where("id = ?", identity.UserID).Take(&actor).Error; err != nil {
			return err
		}
		if actor.Role < common.RoleAdminUser {
			return ErrEnterpriseTrialDenied
		}
		if err := tx.Model(&User{}).Where("id = ?", input.UserId).UpdateColumn("id", gorm.Expr("id")).Error; err != nil {
			return err
		}
		var user User
		if err := lockForUpdate(tx).Where("id = ?", input.UserId).Take(&user).Error; err != nil {
			return err
		}
		if user.Role != common.RoleCommonUser || user.Status != common.UserStatusEnabled {
			return ErrEnterpriseTrialDenied
		}
		var purchase CorporatePurchase
		if err := lockForUpdate(tx).Where("public_id = ? AND user_id = ? AND status = ?", input.PurchaseId, user.Id, "confirmed").Take(&purchase).Error; err != nil {
			return ErrEnterpriseTrialDenied
		}
		var receipt TopUp
		if err := lockForUpdate(tx).Where("trade_no = ? AND user_id = ? AND status = ?", purchase.TradeNo, user.Id, common.TopUpStatusSuccess).Take(&receipt).Error; err != nil {
			return ErrEnterpriseTrialDenied
		}
		if purchase.NativeQuota <= 0 || purchase.CNYFen <= 0 || purchase.NativeUnits <= 0 || purchase.ConfirmedAt <= 0 ||
			receipt.PaymentProvider != PaymentProviderBankTransfer || receipt.Amount != purchase.NativeUnits || receipt.CompleteTime != purchase.ConfirmedAt ||
			!decimal.NewFromFloat(receipt.Money).Equal(decimal.NewFromInt(purchase.CNYFen).Shift(-2)) {
			return ErrEnterpriseTrialDenied
		}
		var subscriptions int64
		if err := tx.Model(&SubscriptionOrder{}).Where("trade_no = ?", purchase.TradeNo).Count(&subscriptions).Error; err != nil {
			return err
		}
		if subscriptions != 0 {
			return ErrEnterpriseTrialDenied
		}
		err := lockForUpdate(tx).Where("user_id = ?", user.Id).Take(&result).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if err == nil && result.Status == "formal" {
			if result.CustomerRef != input.CustomerRef || result.ConversionOperation != input.OperationId || result.ConversionRef != purchase.TradeNo || user.Group != input.FormalGroup {
				return ErrEnterpriseTrialConflict
			}
			// A finished operation stays queryable after its funds are consumed.
			return nil
		}
		if user.Quota <= 0 {
			return ErrEnterpriseTrialDenied
		}
		if errors.Is(err, gorm.ErrRecordNotFound) {
			var invite OnboardingInvite
			if err := lockForUpdate(tx).Where("used_by = ? AND used_at > 0 AND used_at <= ? AND customer_kind = ?", user.Id, getDBTimestamp(tx), "enterprise").Order("used_at ASC").Take(&invite).Error; err != nil {
				return ErrEnterpriseTrialDenied
			}
			// No trial was issued: keep the actual activation date and zero grant
			// fields. No subscription, fictitious period or trial credit is created.
			result = EnterpriseTrial{UserId: user.Id, CustomerRef: input.CustomerRef, InviteId: invite.PublicId, ActivatedAt: invite.UsedAt, Models: "[]"}
			creating = true
		} else if result.CustomerRef != input.CustomerRef {
			return ErrEnterpriseTrialConflict
		}
		return completeEnterpriseFormalTx(tx, identity.UserID, &user, &result, input.OperationId, purchase.TradeNo, input.FormalGroup)
	})
	if err != nil {
		var existing EnterpriseTrial
		if creating && DB.Where("customer_ref = ?", input.CustomerRef).Take(&existing).Error == nil && existing.UserId != input.UserId {
			return nil, ErrEnterpriseTrialConflict
		}
		return nil, err
	}
	refreshEnterpriseFormalCaches(input.UserId)
	return &result, nil
}

// The Stripe wallet transaction has already matched the paid Checkout and
// locked the buyer through the wallet credit before asking for formal access.
func activateStripeEnterpriseFormalTx(tx *gorm.DB, topUp *TopUp) error {
	var trial EnterpriseTrial
	if err := lockForUpdate(tx).Where("user_id = ?", topUp.UserId).Take(&trial).Error; err != nil {
		return err
	}
	if trial.Status == "formal" {
		return nil
	}
	var user User
	if err := tx.Where("id = ?", topUp.UserId).Take(&user).Error; err != nil {
		return err
	}
	if user.Status != common.UserStatusEnabled || user.Role != common.RoleCommonUser {
		return ErrEnterpriseTrialDenied
	}
	return completeEnterpriseFormalTx(tx, 0, &user, &trial, common.Sha1([]byte(topUp.TradeNo))[:32], topUp.TradeNo, *topUp.StripeFormalGroup)
}

// Both the historical receipt conversion and purchase-backed admission use the
// same native cancellation/group transaction. Neither path changes wallet quota.
func completeEnterpriseFormalTx(tx *gorm.DB, actor int, user *User, result *EnterpriseTrial, operation, tradeNo, formalGroup string) error {
	now := getDBTimestamp(tx)
	direct := result.Id == 0
	if !direct {
		if result.Status != "trial" || result.SubscriptionId == nil || formalGroup == result.TrialGroup {
			return ErrEnterpriseTrialDenied
		}
		var sub UserSubscription
		if err := lockForUpdate(tx).Where("id = ? AND user_id = ? AND plan_id = ?", *result.SubscriptionId, user.Id, result.PlanId).Take(&sub).Error; err != nil {
			return ErrEnterpriseTrialDenied
		}
		if err := tx.Model(&sub).Updates(map[string]any{"status": "cancelled", "end_time": now, "updated_at": now}).Error; err != nil {
			return err
		}
		// Explicit trial keys follow the new account group while retaining their limits.
		if err := tx.Model(&Token{}).Where(map[string]any{"user_id": user.Id, "group": result.TrialGroup}).Update("group", "").Error; err != nil {
			return err
		}
	}
	if err := tx.Model(user).Update("group", formalGroup).Error; err != nil {
		return err
	}
	result.Status, result.ConversionOperation, result.ConversionRef = "formal", operation, tradeNo
	result.ConvertedAt, result.ConvertedBy = now, actor
	if err := tx.Save(result).Error; err != nil {
		return err
	}
	var invite OnboardingInvite
	if err := tx.Where("public_id = ?", result.InviteId).Take(&invite).Error; err != nil {
		return err
	}
	action := "trial_converted"
	if direct {
		action = "formal_activated"
	}
	event := OnboardingInviteEvent{InviteId: result.InviteId, SourceId: invite.SourceId, ActorUserId: actor, Action: action, CreatedAt: now}
	if actor == 0 {
		event.ReasonCode = "stripe_checkout"
	}
	return tx.Create(&event).Error
}

func refreshEnterpriseFormalCaches(userId int) {
	refreshSubscriptionUserGroupCache(userId, "enterprise formal activation")
	if err := InvalidateUserTokensCache(userId); err != nil {
		common.SysError(common.LogText("failed to invalidate enterprise token cache: %s", err.Error()))
	}
}
