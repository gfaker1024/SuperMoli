package model

import (
	"context"
	"errors"
	"time"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

// A Stripe invoice owns one paid native entitlement period. The second unique
// key prevents two distinct invoices from granting the same binding's period.
type StripeSubscriptionInvoice struct {
	Id                 int
	InvoiceId          string `gorm:"type:varchar(96);not null;uniqueIndex"`
	OrderId            int    `gorm:"not null;uniqueIndex:idx_stripe_paid_period,priority:1"`
	PeriodStart        int64  `gorm:"not null;uniqueIndex:idx_stripe_paid_period,priority:2"`
	PeriodEnd          int64
	UserSubscriptionId int
	TopUpId            int
	AmountPaid         int64
	Currency           string `gorm:"type:varchar(8)"`
	CreatedAt          int64
}

type StripeInvoicePayment struct {
	InvoiceId, SubscriptionId, CustomerId, AccountId, Environment, Currency, PriceId string
	Subtotal, Discount, Amount, PeriodStart, PeriodEnd                               int64
	RenewalStopped                                                                   bool
	Verified                                                                         bool
}

func FindStripeSubscriptionInvoice(id string) (*StripeSubscriptionInvoice, error) {
	var invoice StripeSubscriptionInvoice
	err := DB.Where("invoice_id = ?", id).First(&invoice).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &invoice, nil
}

func CloseStripeSubscriptionOrder(reference string, payment StripeCheckoutPayment, status string) error {
	if status != common.TopUpStatusExpired && status != common.TopUpStatusFailed {
		return ErrSubscriptionOrderStatusInvalid
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		var order SubscriptionOrder
		err := lockForUpdate(tx).Where("trade_no = ? AND payment_provider = ?", reference, PaymentProviderStripe).First(&order).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrSubscriptionOrderNotFound
		}
		if err != nil {
			return err
		}
		receipt := order.StripeCheckoutReceipt()
		if !receipt.MatchesStripeCheckoutIdentity(payment) {
			return ErrPaymentAmountMismatch
		}
		if order.Status != common.TopUpStatusPending {
			return nil
		}
		return tx.Model(&order).Updates(map[string]any{"status": status, "complete_time": getDBTimestamp(tx)}).Error
	})
}

func countSubscriptionPurchasesTx(tx *gorm.DB, userId, planId int) (int64, error) {
	var native, stripe int64
	if err := tx.Model(&UserSubscription{}).Where("user_id = ? AND plan_id = ? AND (stripe_order_id = 0 OR stripe_order_id IS NULL)", userId, planId).Count(&native).Error; err != nil {
		return 0, err
	}
	err := tx.Model(&SubscriptionOrder{}).Where("user_id = ? AND plan_id = ? AND payment_provider = ? AND (status = ? OR (status = ? AND stripe_plan_snapshot <> ''))", userId, planId, PaymentProviderStripe, common.TopUpStatusPending, common.TopUpStatusSuccess).Count(&stripe).Error
	return native + stripe, err
}

// ReserveStripeSubscriptionOrder serializes purchase slots before an external
// Checkout can be created. A network timeout never releases this reservation.
func ReserveStripeSubscriptionOrder(ctx context.Context, order *SubscriptionOrder, plan *SubscriptionPlan) error {
	if order == nil || plan == nil || order.UserId <= 0 || order.TradeNo == "" || order.StripePlanSnapshot == "" {
		return ErrPaymentAmountMismatch
	}
	return DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var user User
		if err := lockForUpdate(tx).Select("id").First(&user, order.UserId).Error; err != nil {
			return err
		}
		if err := authorizeEnterpriseSubscriptionCreation(tx, order.UserId, plan.Id); err != nil {
			return err
		}
		count, err := countSubscriptionPurchasesTx(tx, order.UserId, plan.Id)
		if err != nil {
			return err
		}
		if plan.MaxPurchasePerUser > 0 && count >= int64(plan.MaxPurchasePerUser) {
			return common.NewMessage("Purchase limit for this plan has been reached")
		}
		order.CreateTime = getDBTimestamp(tx)
		return tx.Create(order).Error
	})
}

func FindStripeSubscriptionOrder(reference, subscriptionID string) (*SubscriptionOrder, error) {
	var order SubscriptionOrder
	query := DB.Where("payment_provider = ?", PaymentProviderStripe)
	if reference != "" {
		query = query.Where("trade_no = ?", reference)
	} else if subscriptionID != "" {
		query = query.Where("stripe_subscription_id = ?", subscriptionID)
	} else {
		return nil, ErrSubscriptionOrderNotFound
	}
	if err := query.First(&order).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrSubscriptionOrderNotFound
		}
		return nil, err
	}
	return &order, nil
}

func subscriptionSnapshotTx(tx *gorm.DB, sub *UserSubscription) (*SubscriptionPlan, error) {
	if sub.StripeOrderId == 0 {
		return getSubscriptionPlanByIdTx(tx, sub.PlanId)
	}
	if tx == nil {
		tx = DB
	}
	var order SubscriptionOrder
	if err := tx.First(&order, sub.StripeOrderId).Error; err != nil {
		return nil, err
	}
	var plan SubscriptionPlan
	if err := common.UnmarshalJsonStr(order.StripePlanSnapshot, &plan); err != nil {
		return nil, err
	}
	if plan.Id != sub.PlanId {
		return nil, ErrPaymentAmountMismatch
	}
	return &plan, nil
}

// CompleteStripeSubscriptionInvoice accepts only a canonical provider proof.
// The binding, invoice, native period and purchase receipt commit together.
func CompleteStripeSubscriptionInvoice(orderID int, payment StripeInvoicePayment) error {
	if !payment.Verified || payment.InvoiceId == "" || payment.SubscriptionId == "" || len(payment.InvoiceId) > 96 || len(payment.SubscriptionId) > 96 ||
		payment.PeriodStart <= 0 || payment.PeriodEnd <= payment.PeriodStart {
		return ErrPaymentAmountMismatch
	}
	var cacheUser int
	var auditReference string
	err := DB.Transaction(func(tx *gorm.DB) error {
		var order SubscriptionOrder
		if err := lockForUpdate(tx).First(&order, orderID).Error; err != nil {
			return err
		}
		if order.PaymentProvider != PaymentProviderStripe || order.StripeSessionId == "" || order.StripePlanSnapshot == "" ||
			order.StripeAccountId != payment.AccountId || order.PaymentEnvironment != payment.Environment || order.PaymentCurrency != payment.Currency ||
			order.StripePriceId != payment.PriceId || order.StripeSubtotal != payment.Subtotal || payment.Discount < 0 || payment.Discount > payment.Subtotal ||
			payment.Amount != payment.Subtotal-payment.Discount || (payment.Discount > 0 && !order.StripeAllowDiscount) ||
			(order.StripeSubscriptionId != nil && *order.StripeSubscriptionId != payment.SubscriptionId) ||
			(order.StripeCustomerId != "" && order.StripeCustomerId != payment.CustomerId) {
			return ErrPaymentAmountMismatch
		}
		var existing StripeSubscriptionInvoice
		err := tx.Where("invoice_id = ?", payment.InvoiceId).First(&existing).Error
		if err == nil {
			if existing.OrderId != order.Id || existing.AmountPaid != payment.Amount || existing.PeriodStart != payment.PeriodStart || existing.PeriodEnd != payment.PeriodEnd {
				return ErrPaymentAmountMismatch
			}
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if order.Status != common.TopUpStatusPending && order.Status != common.TopUpStatusSuccess {
			return ErrSubscriptionOrderStatusInvalid
		}
		var duplicate int64
		if err := tx.Model(&StripeSubscriptionInvoice{}).Where("order_id = ? AND period_start < ? AND period_end > ?", order.Id, payment.PeriodEnd, payment.PeriodStart).Count(&duplicate).Error; err != nil {
			return err
		}
		if duplicate != 0 {
			return ErrPaymentAmountMismatch
		}
		var risks int64
		if err := tx.Model(&StripePaymentRisk{}).Where("invoice_id = ? AND status = ?", payment.InvoiceId, "review_required").Count(&risks).Error; err != nil {
			return err
		}
		if risks > 0 {
			return ErrPaymentAmountMismatch
		}
		var plan SubscriptionPlan
		if err := common.UnmarshalJsonStr(order.StripePlanSnapshot, &plan); err != nil {
			return err
		}
		if plan.Id != order.PlanId {
			return ErrPaymentAmountMismatch
		}
		var user User
		if err := lockForUpdate(tx).First(&user, order.UserId).Error; err != nil {
			return err
		}
		now := getDBTimestamp(tx)
		grantPlan := plan
		grantPlan.MaxPurchasePerUser = 0 // The original binding already owns its reserved purchase slot.
		if payment.PeriodStart > now || payment.PeriodEnd <= now {
			grantPlan.UpgradeGroup = ""
		}
		grant, err := CreateUserSubscriptionFromPlanTx(tx, order.UserId, &grantPlan, "stripe")
		if err != nil {
			return err
		}
		grant.StripeOrderId = order.Id
		grant.StartTime, grant.EndTime = payment.PeriodStart, payment.PeriodEnd
		grant.UpgradeGroup = plan.UpgradeGroup
		if grant.PrevUserGroup == "" && plan.UpgradeGroup != "" {
			var previous UserSubscription
			err := tx.Where("stripe_order_id = ? AND prev_user_group <> ''", order.Id).Order("id").First(&previous).Error
			if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
			if err == nil {
				grant.PrevUserGroup = previous.PrevUserGroup
			}
		}
		grant.NextResetTime = calcNextResetTime(time.Unix(payment.PeriodStart, 0), &plan, payment.PeriodEnd)
		if grant.NextResetTime > 0 {
			grant.LastResetTime = payment.PeriodStart
		}
		if payment.PeriodStart > now {
			grant.Status = "pending"
		} else if payment.PeriodEnd <= now {
			grant.Status = "expired"
		}
		if err := tx.Save(grant).Error; err != nil {
			return err
		}
		tradeNo := "stripe_invoice_" + common.Sha1([]byte(payment.InvoiceId))
		if order.Status == common.TopUpStatusPending {
			tradeNo = order.TradeNo
			order.PaymentAmount = payment.Amount
		}
		topup := TopUp{UserId: order.UserId, TradeNo: tradeNo, PaymentProvider: PaymentProviderStripe, PaymentMethod: PaymentMethodStripe, CreateTime: now, CompleteTime: now, Status: common.TopUpStatusSuccess, PaymentAmount: payment.Amount, PaymentCurrency: payment.Currency, PaymentEnvironment: payment.Environment, StripeSessionId: order.StripeSessionId}
		if err := tx.Create(&topup).Error; err != nil {
			return err
		}
		invoice := StripeSubscriptionInvoice{InvoiceId: payment.InvoiceId, OrderId: order.Id, PeriodStart: payment.PeriodStart, PeriodEnd: payment.PeriodEnd, UserSubscriptionId: grant.Id, TopUpId: topup.Id, AmountPaid: payment.Amount, Currency: payment.Currency, CreatedAt: now}
		if err := tx.Create(&invoice).Error; err != nil {
			return err
		}
		auditReference = "invoice:" + payment.InvoiceId
		if err := queueStripePaymentAuditTx(tx, auditReference, order.UserId, common.NewMessage("Subscription purchased, plan: {{plan}}, payment amount: {{amount}}, payment method: {{method}}", map[string]any{"plan": plan.Title, "amount": FormatStripeAmount(payment.Amount, payment.Currency), "method": PaymentMethodStripe}), "", LogTypeTopup); err != nil {
			return err
		}
		order.StripeSubscriptionId = &payment.SubscriptionId
		order.StripeCustomerId = payment.CustomerId
		order.StripeStatus = "active"
		order.StripeRenewalStopped = payment.RenewalStopped
		order.Status = common.TopUpStatusSuccess
		if order.CompleteTime == 0 {
			order.CompleteTime = now
		}
		if err := tx.Save(&order).Error; err != nil {
			return err
		}
		cacheUser = order.UserId
		return nil
	})
	if err == nil && cacheUser > 0 {
		refreshSubscriptionUserGroupCache(cacheUser, "Stripe paid period")
	}
	if err == nil && auditReference != "" {
		if auditErr := DeliverStripePaymentAudit(context.Background(), auditReference); auditErr != nil {
			common.SysError(common.LogText("Stripe subscription audit delivery pending: %v", auditErr))
		}
	}
	return err
}

func UpdateStripeSubscriptionState(orderID int, subscriptionID, status string, stopped bool) error {
	return DB.Model(&SubscriptionOrder{}).Where("id = ? AND stripe_subscription_id = ? AND payment_provider = ?", orderID, subscriptionID, PaymentProviderStripe).Updates(map[string]any{"stripe_status": status, "stripe_renewal_stopped": stopped}).Error
}

func protectStripeSubscriptionTx(tx *gorm.DB, sub *UserSubscription) error {
	if sub.StripeOrderId == 0 {
		return nil
	}
	var order SubscriptionOrder
	if err := lockForUpdate(tx).First(&order, sub.StripeOrderId).Error; err != nil {
		return err
	}
	if !order.StripeRenewalStopped {
		return common.NewMessage("Stop automatic renewal in Stripe before invalidating or deleting this subscription.")
	}
	return nil
}

// ActivateDueStripeSubscriptions reuses subscription maintenance; future paid
// periods never change group permissions until their actual start.
func ActivateDueStripeSubscriptions(limit int) (int, error) {
	if limit <= 0 {
		return 0, nil
	}
	now := GetDBTimestamp()
	var pending []UserSubscription
	if err := DB.Where("stripe_order_id > 0 AND status = ? AND start_time <= ?", "pending", now).Order("id").Limit(limit).Find(&pending).Error; err != nil {
		return 0, err
	}
	for _, candidate := range pending {
		err := DB.Transaction(func(tx *gorm.DB) error {
			var sub UserSubscription
			if err := lockForUpdate(tx).First(&sub, candidate.Id).Error; err != nil {
				return err
			}
			if sub.Status != "pending" || sub.StartTime > now {
				return nil
			}
			if sub.EndTime <= now {
				sub.Status = "expired"
				return tx.Save(&sub).Error
			}
			if sub.UpgradeGroup != "" {
				group, err := getUserGroupByIdTx(tx, sub.UserId)
				if err != nil {
					return err
				}
				if group != sub.UpgradeGroup {
					sub.PrevUserGroup = group
					if err := tx.Model(&User{}).Where("id = ?", sub.UserId).Update("group", sub.UpgradeGroup).Error; err != nil {
						return err
					}
				}
			}
			sub.Status = "active"
			return tx.Save(&sub).Error
		})
		if err != nil {
			return 0, err
		}
		refreshSubscriptionUserGroupCache(candidate.UserId, "Stripe period activation")
	}
	return len(pending), nil
}
