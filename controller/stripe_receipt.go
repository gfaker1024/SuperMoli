package controller

import (
	"context"
	"net/http"
	"time"

	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting"
	"github.com/stripe/stripe-go/v81"
	"github.com/stripe/stripe-go/v81/client"
)

const stripeRequestTimeout = 15 * time.Second

// stripeMerchant resolves the account owning the credential, independent of event metadata.
func stripeMerchant(ctx context.Context, api *client.API) (string, error) {
	var account stripe.Account
	err := api.Accounts.B.Call(http.MethodGet, "/v1/account", api.Accounts.Key, &stripe.Params{Context: ctx}, &account)
	if err != nil {
		return "", err
	}
	if account.ID == "" {
		return "", model.ErrPaymentAmountMismatch
	}
	return account.ID, nil
}

// verifiedStripeCheckout reads the canonical object before entering any DB transaction.
func verifiedStripeCheckout(ctx context.Context, event stripe.Event, reference, sessionID, accountID string, mode stripe.CheckoutSessionMode) (*stripe.CheckoutSession, model.StripeCheckoutPayment, error) {
	if event.GetObjectValue("id") != sessionID {
		return nil, model.StripeCheckoutPayment{}, model.ErrPaymentAmountMismatch
	}
	session, proof, err := readStripeCheckout(ctx, reference, sessionID, accountID, mode, event.Livemode)
	if err != nil {
		return nil, proof, err
	}
	eventProof, err := stripeCheckoutPayment(event)
	if err != nil || eventProof.Amount != proof.Amount || eventProof.Currency != proof.Currency {
		return nil, model.StripeCheckoutPayment{}, model.ErrPaymentAmountMismatch
	}
	return session, proof, nil
}

func readStripeCheckout(ctx context.Context, reference, sessionID, accountID string, mode stripe.CheckoutSessionMode, live bool) (*stripe.CheckoutSession, model.StripeCheckoutPayment, error) {
	var proof model.StripeCheckoutPayment
	if sessionID == "" || accountID == "" {
		return nil, proof, model.ErrPaymentAmountMismatch
	}
	ctx, cancel := context.WithTimeout(ctx, stripeRequestTimeout)
	defer cancel()
	api := client.New(setting.CurrentStripeConfig().APIKey, nil)
	merchant, err := stripeMerchant(ctx, api)
	if err != nil {
		return nil, proof, err
	}
	if merchant != accountID {
		return nil, proof, model.ErrPaymentAmountMismatch
	}
	params := &stripe.CheckoutSessionParams{Params: stripe.Params{Context: ctx}}
	params.AddExpand("line_items.data.price")
	params.AddExpand("payment_intent")
	params.AddExpand("payment_intent.latest_charge")
	session, err := api.CheckoutSessions.Get(sessionID, params)
	if err != nil {
		return nil, proof, err
	}
	if session.ID != sessionID || session.ClientReferenceID != reference || session.Mode != mode || session.Livemode != live ||
		session.Status != stripe.CheckoutSessionStatusComplete || session.Currency == "" || session.AmountSubtotal <= 0 ||
		session.TotalDetails == nil || session.TotalDetails.AmountTax != 0 || session.TotalDetails.AmountShipping != 0 ||
		session.TotalDetails.AmountDiscount < 0 || session.TotalDetails.AmountDiscount > session.AmountSubtotal ||
		session.AmountTotal != session.AmountSubtotal-session.TotalDetails.AmountDiscount ||
		session.LineItems == nil || session.LineItems.HasMore || len(session.LineItems.Data) != 1 {
		return nil, proof, model.ErrPaymentAmountMismatch
	}
	line := session.LineItems.Data[0]
	if line == nil || line.Price == nil || line.Price.ID == "" || line.Quantity <= 0 || line.Currency != session.Currency ||
		line.Price.Currency != session.Currency || line.AmountSubtotal != session.AmountSubtotal || line.AmountTotal != session.AmountTotal ||
		line.AmountTax != 0 || line.AmountDiscount != session.TotalDetails.AmountDiscount {
		return nil, proof, model.ErrPaymentAmountMismatch
	}
	if session.AmountTotal == 0 {
		// Stripe also reports fully discounted payment-mode Sessions as paid.
		if (session.PaymentStatus != stripe.CheckoutSessionPaymentStatusNoPaymentRequired && session.PaymentStatus != stripe.CheckoutSessionPaymentStatusPaid) || session.TotalDetails.AmountDiscount != session.AmountSubtotal {
			return nil, proof, model.ErrPaymentAmountMismatch
		}
	} else if session.PaymentStatus != stripe.CheckoutSessionPaymentStatusPaid {
		return nil, proof, model.ErrPaymentAmountMismatch
	}
	if mode == stripe.CheckoutSessionModePayment && session.AmountTotal > 0 {
		pi := session.PaymentIntent
		if pi == nil || pi.Status != stripe.PaymentIntentStatusSucceeded || pi.Amount != session.AmountTotal || pi.AmountReceived != session.AmountTotal || pi.Currency != session.Currency || pi.Livemode != session.Livemode || pi.LatestCharge == nil || pi.LatestCharge.Refunded || pi.LatestCharge.AmountRefunded > 0 || pi.LatestCharge.Disputed {
			return nil, proof, model.ErrPaymentAmountMismatch
		}
	}
	proof = model.StripeCheckoutPayment{SessionId: sessionID, Amount: session.AmountTotal, Currency: string(session.Currency), Environment: "test",
		AccountId: merchant, PriceId: line.Price.ID, Quantity: line.Quantity, Subtotal: session.AmountSubtotal, Discount: session.TotalDetails.AmountDiscount, Verified: true}
	if session.Livemode {
		proof.Environment = "live"
	}
	return session, proof, nil
}
