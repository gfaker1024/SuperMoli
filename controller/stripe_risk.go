package controller

import (
	"context"
	"errors"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting"
	"github.com/stripe/stripe-go/v81"
	"github.com/stripe/stripe-go/v81/client"
)

// Risk signals are mapped through Charge->Invoice/PaymentIntent->Subscription/
// Checkout ownership. They create durable review facts, never automatic debits.
func stripeRiskEvent(ctx context.Context, event stripe.Event) error {
	ctx, cancel := context.WithTimeout(ctx, stripeRequestTimeout)
	defer cancel()
	api := client.New(setting.CurrentStripeConfig().APIKey, nil)
	objectID := event.GetObjectValue("id")
	chargeID := objectID
	switch event.Type {
	case stripe.EventTypeChargeDisputeCreated:
		dispute, err := api.Disputes.Get(objectID, &stripe.DisputeParams{Params: stripe.Params{Context: ctx}})
		if err != nil {
			return err
		}
		if dispute.ID != objectID || dispute.Charge == nil {
			return model.ErrPaymentAmountMismatch
		}
		chargeID = dispute.Charge.ID
	case stripe.EventTypeRadarEarlyFraudWarningCreated:
		warning, err := api.RadarEarlyFraudWarnings.Get(objectID, &stripe.RadarEarlyFraudWarningParams{Params: stripe.Params{Context: ctx}})
		if err != nil {
			return err
		}
		if warning.ID != objectID || warning.Charge == nil {
			return model.ErrPaymentAmountMismatch
		}
		chargeID = warning.Charge.ID
	}
	charge, err := api.Charges.Get(chargeID, &stripe.ChargeParams{Params: stripe.Params{Context: ctx}})
	if err != nil {
		return err
	}
	if charge.ID != chargeID || charge.Livemode != event.Livemode {
		return model.ErrPaymentAmountMismatch
	}
	account, err := stripeMerchant(ctx, api)
	if err != nil {
		return err
	}
	risk := model.StripePaymentRisk{EventId: event.ID, Type: string(event.Type), ChargeId: charge.ID, AccountId: account, Environment: "test"}
	if event.Livemode {
		risk.Environment = "live"
	}
	if charge.Invoice != nil {
		invoice, err := api.Invoices.Get(charge.Invoice.ID, &stripe.InvoiceParams{Params: stripe.Params{Context: ctx}})
		if err != nil {
			return err
		}
		if invoice.ID != charge.Invoice.ID || invoice.Livemode != event.Livemode || invoice.Subscription == nil {
			return nil
		}
		order, err := model.FindStripeSubscriptionOrder("", invoice.Subscription.ID)
		if errors.Is(err, model.ErrSubscriptionOrderNotFound) {
			// The signal may precede invoice.paid; find its persisted Checkout binding
			// without demanding that a refunded payment still qualifies for fulfillment.
			params := &stripe.CheckoutSessionListParams{Subscription: stripe.String(invoice.Subscription.ID)}
			params.Context = ctx
			params.Limit = stripe.Int64(10)
			it := api.CheckoutSessions.List(params)
			for it.Next() {
				session := it.CheckoutSession()
				candidate, lookupErr := model.FindStripeSubscriptionOrder(session.ClientReferenceID, "")
				if errors.Is(lookupErr, model.ErrSubscriptionOrderNotFound) {
					continue
				}
				if lookupErr != nil {
					return lookupErr
				}
				if candidate.StripeSessionId == session.ID {
					order = candidate
					break
				}
			}
			if err := it.Err(); err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
		if order == nil {
			return nil
		}
		if order.StripeAccountId != account || order.PaymentEnvironment != risk.Environment {
			return model.ErrPaymentAmountMismatch
		}
		risk.Reference, risk.UserId, risk.InvoiceId = order.TradeNo, order.UserId, invoice.ID
	} else {
		if charge.PaymentIntent == nil || charge.PaymentIntent.ID == "" {
			return nil
		}
		params := &stripe.CheckoutSessionListParams{PaymentIntent: stripe.String(charge.PaymentIntent.ID)}
		params.Context = ctx
		params.Limit = stripe.Int64(10)
		it := api.CheckoutSessions.List(params)
		for it.Next() {
			session := it.CheckoutSession()
			order, err := model.FindTopUpByTradeNo(session.ClientReferenceID)
			if errors.Is(err, model.ErrTopUpNotFound) {
				continue
			}
			if err != nil {
				return err
			}
			if order.PaymentProvider != model.PaymentProviderStripe || order.StripeSessionId != session.ID {
				continue
			}
			if order.PaymentEnvironment != risk.Environment || (order.StripeAccountId != "" && order.StripeAccountId != account) {
				return model.ErrPaymentAmountMismatch
			}
			risk.Reference, risk.UserId = order.TradeNo, order.UserId
			break
		}
		if err := it.Err(); err != nil {
			return err
		}
	}
	if risk.Reference == "" {
		return nil
	}
	return model.RecordStripePaymentRisk(risk)
}
