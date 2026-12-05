package controller

import (
	"context"
	"errors"
	"fmt"
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting"
	"github.com/stripe/stripe-go/v81"
	"github.com/stripe/stripe-go/v81/client"
	"time"
)

func reconcileStripeSubscriptionOrders(ctx context.Context, limit int) (int, error) {
	if limit <= 0 {
		return 0, nil
	}
	now := model.GetDBTimestamp()
	var orders []model.SubscriptionOrder
	err := model.DB.WithContext(ctx).Where("payment_provider = ? AND stripe_plan_snapshot <> '' AND status IN ? AND create_time <= ? AND (stripe_checked_at IS NULL OR stripe_checked_at <= ?)", model.PaymentProviderStripe, []string{common.TopUpStatusPending, common.TopUpStatusSuccess}, now-60, now-60).Order("stripe_checked_at, id").Limit(limit).Find(&orders).Error
	if err != nil {
		return 0, err
	}
	var firstErr error
	for _, order := range orders {
		// A failed merchant must not indefinitely starve other payment recoveries.
		if err := model.DB.WithContext(ctx).Model(&order).Update("stripe_checked_at", now).Error; err != nil {
			return 0, err
		}
		if err := reconcileStripeSubscriptionOrder(ctx, &order, now); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return len(orders), firstErr
}

func reconcileStripeSubscriptionOrder(ctx context.Context, order *model.SubscriptionOrder, now int64) error {
	ctx, cancel := context.WithTimeout(ctx, stripeRequestTimeout)
	defer cancel()
	api := client.New(setting.CurrentStripeConfig().APIKey, nil)
	merchant, err := stripeMerchant(ctx, api)
	if err != nil {
		return err
	}
	if merchant != order.StripeAccountId {
		return model.ErrPaymentAmountMismatch
	}
	if order.Status == common.TopUpStatusSuccess {
		var reviewErrors []error
		if order.StripeSubscriptionId == nil {
			return model.ErrPaymentAmountMismatch
		}
		if err := stripeSubscriptionChanged(ctx, *order.StripeSubscriptionId, order.PaymentEnvironment == "live"); err != nil {
			return err
		}
		sub, err := api.Subscriptions.Get(*order.StripeSubscriptionId, &stripe.SubscriptionParams{Params: stripe.Params{Context: ctx}})
		if err != nil {
			return err
		}
		if sub.LatestInvoice != nil {
			invoice, err := api.Invoices.Get(sub.LatestInvoice.ID, &stripe.InvoiceParams{Params: stripe.Params{Context: ctx}})
			if err != nil {
				return err
			}
			if invoice.Paid {
				if err := stripePaidInvoice(ctx, sub.LatestInvoice.ID, sub.Livemode); err != nil {
					if !errors.Is(err, model.ErrPaymentAmountMismatch) {
						return err
					}
					reviewErrors = append(reviewErrors, fmt.Errorf("Stripe invoice %s requires review: %w", sub.LatestInvoice.ID, err))
				}
			}
		}
		// Always catch the latest period first, then advance one bounded history
		// page. A persisted cursor prevents multiple missed renewals being lost.
		params := &stripe.InvoiceListParams{Subscription: stripe.String(*order.StripeSubscriptionId), Status: stripe.String("paid")}
		params.Context, params.Limit = ctx, stripe.Int64(10)
		params.Single = true
		if order.StripeInvoiceScanAfter != "" {
			params.StartingAfter = stripe.String(order.StripeInvoiceScanAfter)
		}
		invoices := api.Invoices.List(params)
		cursor := ""
		count := 0
		for invoices.Next() {
			invoice := invoices.Invoice()
			if invoice.ID == "" || invoice.Subscription == nil || invoice.Subscription.ID != *order.StripeSubscriptionId || invoice.Livemode != sub.Livemode {
				return model.ErrPaymentAmountMismatch
			}
			existing, err := model.FindStripeSubscriptionInvoice(invoice.ID)
			if err != nil {
				return err
			}
			if existing != nil && existing.OrderId != order.Id {
				return model.ErrPaymentAmountMismatch
			}
			if existing == nil {
				if err := stripePaidInvoice(ctx, invoice.ID, sub.Livemode); err != nil {
					if !errors.Is(err, model.ErrPaymentAmountMismatch) {
						return err
					}
					reviewErrors = append(reviewErrors, fmt.Errorf("Stripe invoice %s requires review: %w", invoice.ID, err))
				}
			}
			cursor = invoice.ID
			count++
			if count == 10 {
				break
			}
		}
		if err := invoices.Err(); err != nil {
			return err
		}
		if !invoices.InvoiceList().HasMore {
			cursor = ""
		} else if cursor == "" {
			return model.ErrPaymentAmountMismatch
		}
		if err := model.DB.WithContext(ctx).Model(&model.SubscriptionOrder{}).Where("id = ?", order.Id).Update("stripe_invoice_scan_after", cursor).Error; err != nil {
			return err
		}
		return errors.Join(reviewErrors...)
	}
	unlinked := order.StripeSessionId == ""
	var session *stripe.CheckoutSession
	if unlinked {
		// Stripe guarantees idempotency retention for at least 24h. Beyond this
		// safety window do not create another session; retain an actionable review.
		if now-order.CreateTime >= 23*3600 {
			return errors.New("Stripe unlinked Checkout exceeded idempotency recovery window; reconcile the pending order manually")
		}
		session, err = createStripeSubscriptionCheckout(ctx, order)
		if err != nil {
			return failRejectedStripeCheckout(ctx, order, err)
		}
		result := model.DB.WithContext(ctx).Model(&model.SubscriptionOrder{}).Where("id = ? AND status = ? AND stripe_session_id = ?", order.Id, common.TopUpStatusPending, "").Update("stripe_session_id", session.ID)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return nil
		}
		order.StripeSessionId = session.ID
	} else {
		params := &stripe.CheckoutSessionParams{Params: stripe.Params{Context: ctx}}
		params.AddExpand("subscription")
		params.AddExpand("invoice")
		session, err = api.CheckoutSessions.Get(order.StripeSessionId, params)
		if err != nil {
			return err
		}
	}
	if session.ID != order.StripeSessionId || session.ClientReferenceID != order.TradeNo || string(session.Currency) != order.PaymentCurrency || session.Livemode != (order.PaymentEnvironment == "live") {
		return model.ErrPaymentAmountMismatch
	}
	if unlinked && session.Status == stripe.CheckoutSessionStatusOpen {
		session, err = api.CheckoutSessions.Expire(session.ID, &stripe.CheckoutSessionExpireParams{Params: stripe.Params{Context: ctx}})
		if err != nil {
			return err
		}
		if session.ID != order.StripeSessionId || session.Status != stripe.CheckoutSessionStatusExpired {
			return model.ErrPaymentAmountMismatch
		}
	}
	proof := model.StripeCheckoutPayment{SessionId: order.StripeSessionId, Amount: session.AmountTotal, Currency: order.PaymentCurrency, Environment: order.PaymentEnvironment}
	if session.Status == stripe.CheckoutSessionStatusExpired {
		return model.CloseStripeSubscriptionOrder(order.TradeNo, proof, common.TopUpStatusExpired)
	}
	if session.Status == stripe.CheckoutSessionStatusComplete {
		if session.Invoice != nil && (session.PaymentStatus == stripe.CheckoutSessionPaymentStatusPaid || session.PaymentStatus == stripe.CheckoutSessionPaymentStatusNoPaymentRequired) {
			return stripePaidInvoice(ctx, session.Invoice.ID, session.Livemode)
		}
		if session.Subscription != nil {
			sub, err := api.Subscriptions.Get(session.Subscription.ID, &stripe.SubscriptionParams{Params: stripe.Params{Context: ctx}})
			if err != nil {
				return err
			}
			if sub.Status == stripe.SubscriptionStatusIncompleteExpired || sub.Status == stripe.SubscriptionStatusCanceled {
				if session.Invoice == nil {
					return model.ErrPaymentAmountMismatch
				}
				invoice, err := api.Invoices.Get(session.Invoice.ID, &stripe.InvoiceParams{Params: stripe.Params{Context: ctx}})
				if err != nil {
					return err
				}
				if !invoice.Paid {
					return model.CloseStripeSubscriptionOrder(order.TradeNo, proof, common.TopUpStatusFailed)
				}
			}
		}
	}
	return nil
}

// Only a definite parameter rejection proves that no payable Checkout exists.
// The same transition is retried after a crash or a failed status write.
func failRejectedStripeCheckout(ctx context.Context, order *model.SubscriptionOrder, cause error) error {
	var stripeErr *stripe.Error
	if !errors.As(cause, &stripeErr) || stripeErr.Type != stripe.ErrorTypeInvalidRequest || stripeErr.Param == "" || (stripeErr.HTTPStatusCode != 400 && stripeErr.HTTPStatusCode != 404) {
		return cause
	}
	if err := model.DB.WithContext(ctx).Model(&model.SubscriptionOrder{}).Where("id = ? AND status = ? AND stripe_session_id = ?", order.Id, common.TopUpStatusPending, "").Update("status", common.TopUpStatusFailed).Error; err != nil {
		return err
	}
	return cause
}

type stripePaymentMaintenanceHandler struct{}

func (stripePaymentMaintenanceHandler) Type() string {
	return model.SystemTaskTypeStripePaymentReconcile
}
func (stripePaymentMaintenanceHandler) Enabled() bool           { return true }
func (stripePaymentMaintenanceHandler) Interval() time.Duration { return time.Minute }
func (stripePaymentMaintenanceHandler) NewPayload() any         { return nil }
func (stripePaymentMaintenanceHandler) Run(ctx context.Context, task *model.SystemTask, runnerID string) {
	audits, auditErr := model.RecoverStripePaymentAudits(ctx, 25)
	orders, orderErr := reconcileStripeSubscriptionOrders(ctx, 5)
	err := errors.Join(auditErr, orderErr)
	status := model.SystemTaskStatusSucceeded
	if err != nil {
		status = model.SystemTaskStatusFailed
	}
	finishSystemTaskHandler(task, runnerID, status, map[string]any{"audits_checked": audits, "orders_checked": orders}, err)
}
