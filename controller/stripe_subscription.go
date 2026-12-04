package controller

import (
	"context"
	"errors"
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting"
	"github.com/stripe/stripe-go/v81"
	"github.com/stripe/stripe-go/v81/client"
)

// Resolve through Stripe's subscription->Checkout graph. Metadata never grants
// an invoice ownership of an arbitrary local account or purchase reference.
func stripeOrderForSubscription(ctx context.Context, api *client.API, id string, live bool) (*model.SubscriptionOrder, error) {
	order, err := model.FindStripeSubscriptionOrder("", id)
	if err == nil {
		return order, nil
	}
	if !errors.Is(err, model.ErrSubscriptionOrderNotFound) {
		return nil, err
	}
	params := &stripe.CheckoutSessionListParams{Subscription: stripe.String(id)}
	params.Context = ctx
	params.Limit = stripe.Int64(10)
	it := api.CheckoutSessions.List(params)
	for it.Next() {
		candidate := it.CheckoutSession()
		order, err = model.FindStripeSubscriptionOrder(candidate.ClientReferenceID, "")
		if errors.Is(err, model.ErrSubscriptionOrderNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if order.StripeSessionId != candidate.ID || order.StripePlanSnapshot == "" {
			return nil, model.ErrPaymentAmountMismatch
		}
		session, proof, err := readStripeCheckout(ctx, order.TradeNo, order.StripeSessionId, order.StripeAccountId, stripe.CheckoutSessionModeSubscription, live)
		if err != nil {
			return nil, err
		}
		receipt := order.StripeCheckoutReceipt()
		if !receipt.MatchesStripeCheckout(proof) || session.Subscription == nil || session.Subscription.ID != id || session.Customer == nil {
			return nil, model.ErrPaymentAmountMismatch
		}
		if order.StripeCustomerId != "" && order.StripeCustomerId != session.Customer.ID {
			return nil, model.ErrPaymentAmountMismatch
		}
		order.StripeCustomerId = session.Customer.ID
		return order, nil
	}
	if err := it.Err(); err != nil {
		return nil, err
	}
	return nil, model.ErrSubscriptionOrderNotFound
}

func stripePaidInvoice(ctx context.Context, id string, live bool) error {
	ctx, cancel := context.WithTimeout(ctx, stripeRequestTimeout)
	defer cancel()
	api := client.New(setting.CurrentStripeConfig().APIKey, nil)
	params := &stripe.InvoiceParams{Params: stripe.Params{Context: ctx}}
	params.AddExpand("lines.data.price")
	params.AddExpand("payment_intent")
	params.AddExpand("payment_intent.latest_charge")
	invoice, err := api.Invoices.Get(id, params)
	if err != nil {
		return err
	}
	if invoice.ID != id || invoice.Subscription == nil || invoice.Subscription.ID == "" {
		return nil
	}
	order, err := stripeOrderForSubscription(ctx, api, invoice.Subscription.ID, live)
	if errors.Is(err, model.ErrSubscriptionOrderNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	merchant, err := stripeMerchant(ctx, api)
	if err != nil {
		return err
	}
	if merchant != order.StripeAccountId {
		return model.ErrPaymentAmountMismatch
	}
	subParams := &stripe.SubscriptionParams{Params: stripe.Params{Context: ctx}}
	subParams.AddExpand("items.data.price")
	sub, err := api.Subscriptions.Get(invoice.Subscription.ID, subParams)
	if err != nil {
		return err
	}
	if sub.ID != invoice.Subscription.ID || invoice.Livemode != live || sub.Livemode != live || live != (order.PaymentEnvironment == "live") || invoice.Customer == nil || sub.Customer == nil || invoice.Customer.ID != sub.Customer.ID || (order.StripeCustomerId != "" && order.StripeCustomerId != invoice.Customer.ID) {
		return model.ErrPaymentAmountMismatch
	}
	existing, err := model.FindStripeSubscriptionInvoice(invoice.ID)
	if err != nil {
		return err
	}
	if existing != nil {
		if existing.OrderId != order.Id || existing.AmountPaid != invoice.AmountPaid || existing.Currency != string(invoice.Currency) {
			return model.ErrPaymentAmountMismatch
		}
		if err := model.DeliverStripePaymentAudit(ctx, "invoice:"+existing.InvoiceId); err != nil {
			common.SysError(common.LogText("Stripe subscription audit delivery pending: %v", err))
		}
		return nil
	}
	cancellationTime := sub.EndedAt
	if cancellationTime == 0 {
		cancellationTime = sub.CanceledAt
	}
	paidBeforeCancellation := sub.Status == stripe.SubscriptionStatusCanceled && cancellationTime > 0 && invoice.StatusTransitions != nil && invoice.StatusTransitions.PaidAt > 0 && invoice.StatusTransitions.PaidAt <= cancellationTime
	if sub.Items == nil || sub.Items.HasMore || len(sub.Items.Data) != 1 || sub.Items.Data[0].Price == nil || sub.Items.Data[0].Price.ID != order.StripePriceId || sub.Items.Data[0].Quantity != 1 {
		return model.ErrPaymentAmountMismatch
	}
	var plan model.SubscriptionPlan
	if err := common.UnmarshalJsonStr(order.StripePlanSnapshot, &plan); err != nil {
		return err
	}
	if !stripePriceMatchesPlan(sub.Items.Data[0].Price, &plan) {
		return model.ErrPaymentAmountMismatch
	}
	if !invoice.Paid || invoice.PaidOutOfBand || invoice.Status != stripe.InvoiceStatusPaid || invoice.CollectionMethod != stripe.InvoiceCollectionMethodChargeAutomatically ||
		(invoice.BillingReason != stripe.InvoiceBillingReasonSubscriptionCreate && invoice.BillingReason != stripe.InvoiceBillingReasonSubscriptionCycle) ||
		string(invoice.Currency) != order.PaymentCurrency || invoice.Subtotal != order.StripeSubtotal || invoice.StartingBalance != 0 || invoice.EndingBalance != 0 || invoice.PrePaymentCreditNotesAmount != 0 || invoice.PostPaymentCreditNotesAmount != 0 ||
		invoice.Lines == nil || invoice.Lines.HasMore || len(invoice.Lines.Data) != 1 || invoice.AmountRemaining != 0 {
		return model.ErrPaymentAmountMismatch
	}
	line := invoice.Lines.Data[0]
	if line == nil || line.Price == nil || line.Price.ID != order.StripePriceId || line.Quantity != 1 || line.Type != stripe.InvoiceLineItemTypeSubscription || line.Proration || line.Period == nil || line.Period.Start <= 0 || line.Period.End <= line.Period.Start || line.Amount != order.StripeSubtotal || line.Currency != invoice.Currency || line.Subscription == nil || line.Subscription.ID != sub.ID {
		return model.ErrPaymentAmountMismatch
	}
	paidHistoricalPeriod := (sub.Status == stripe.SubscriptionStatusPastDue || sub.Status == stripe.SubscriptionStatusUnpaid) && invoice.StatusTransitions != nil && invoice.StatusTransitions.PaidAt > 0 && line.Period.End <= sub.CurrentPeriodStart
	if sub.Status != stripe.SubscriptionStatusActive && !paidBeforeCancellation && !paidHistoricalPeriod {
		return model.ErrPaymentAmountMismatch
	}
	discount := int64(0)
	for _, d := range invoice.TotalDiscountAmounts {
		if d == nil || d.Amount < 0 || d.Amount > invoice.Subtotal-discount {
			return model.ErrPaymentAmountMismatch
		}
		discount += d.Amount
	}
	for _, tax := range invoice.TotalTaxAmounts {
		if tax != nil && tax.Amount != 0 {
			return model.ErrPaymentAmountMismatch
		}
	}
	if (discount > 0 && !order.StripeAllowDiscount) || invoice.Total != invoice.Subtotal-discount || invoice.AmountPaid != invoice.Total || invoice.AmountDue != invoice.Total {
		return model.ErrPaymentAmountMismatch
	}
	if invoice.Total > 0 {
		pi := invoice.PaymentIntent
		if pi == nil || pi.Status != stripe.PaymentIntentStatusSucceeded || pi.Amount != invoice.Total || pi.AmountReceived != invoice.Total || pi.Currency != invoice.Currency || pi.Livemode != live || pi.LatestCharge == nil || pi.LatestCharge.Refunded || pi.LatestCharge.AmountRefunded > 0 || pi.LatestCharge.Disputed {
			return model.ErrPaymentAmountMismatch
		}
	} else if discount != invoice.Subtotal || !order.StripeAllowDiscount {
		return model.ErrPaymentAmountMismatch
	}
	if err := model.CompleteStripeSubscriptionInvoice(order.Id, model.StripeInvoicePayment{InvoiceId: invoice.ID, SubscriptionId: sub.ID, CustomerId: invoice.Customer.ID, AccountId: merchant, Environment: order.PaymentEnvironment, Currency: string(invoice.Currency), PriceId: line.Price.ID, Subtotal: invoice.Subtotal, Discount: discount, Amount: invoice.Total, PeriodStart: line.Period.Start, PeriodEnd: line.Period.End, RenewalStopped: sub.CancelAtPeriodEnd || paidBeforeCancellation, Verified: true}); err != nil {
		return err
	}
	return model.UpdateStripeSubscriptionState(order.Id, sub.ID, string(sub.Status), sub.CancelAtPeriodEnd || paidBeforeCancellation)
}

func stripeSubscriptionChanged(ctx context.Context, id string, live bool) error {
	ctx, cancel := context.WithTimeout(ctx, stripeRequestTimeout)
	defer cancel()
	api := client.New(setting.CurrentStripeConfig().APIKey, nil)
	sub, err := api.Subscriptions.Get(id, &stripe.SubscriptionParams{Params: stripe.Params{Context: ctx}})
	if err != nil {
		return err
	}
	order, err := model.FindStripeSubscriptionOrder("", id)
	if errors.Is(err, model.ErrSubscriptionOrderNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	merchant, err := stripeMerchant(ctx, api)
	if err != nil {
		return err
	}
	if sub.ID != id || merchant != order.StripeAccountId || sub.Livemode != live || live != (order.PaymentEnvironment == "live") || sub.Customer == nil || sub.Customer.ID != order.StripeCustomerId {
		return model.ErrPaymentAmountMismatch
	}
	return model.UpdateStripeSubscriptionState(order.Id, id, string(sub.Status), sub.CancelAtPeriodEnd || sub.Status == stripe.SubscriptionStatusCanceled)
}

func stripeInvoiceFailure(ctx context.Context, id string, live bool) error {
	ctx, cancel := context.WithTimeout(ctx, stripeRequestTimeout)
	defer cancel()
	api := client.New(setting.CurrentStripeConfig().APIKey, nil)
	invoice, err := api.Invoices.Get(id, &stripe.InvoiceParams{Params: stripe.Params{Context: ctx}})
	if err != nil {
		return err
	}
	if invoice.Subscription == nil {
		return nil
	}
	return stripeSubscriptionChanged(ctx, invoice.Subscription.ID, live)
}
