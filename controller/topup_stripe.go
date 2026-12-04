package controller

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"

	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
	"github.com/stripe/stripe-go/v81"
	"github.com/stripe/stripe-go/v81/client"
	"github.com/stripe/stripe-go/v81/webhook"
	"github.com/thanhpk/randstr"
)

var stripeAdaptor = &StripeAdaptor{}

// StripePayRequest represents a payment request for Stripe checkout.
type StripePayRequest struct {
	// Amount is the quantity of units to purchase.
	Amount                int64  `json:"amount"`
	AmountCNYMinor        *int64 `json:"amount_cny_minor,omitempty"`
	ExpectedExchangeRate  string `json:"expected_exchange_rate,omitempty"`
	ExpectedCreditedQuota *int64 `json:"expected_credited_quota,omitempty"`
	// PaymentMethod specifies the payment method (e.g., "stripe").
	PaymentMethod string `json:"payment_method"`
	// SuccessURL is the optional custom URL to redirect after successful payment.
	// If empty, defaults to the server's console log page.
	SuccessURL string `json:"success_url,omitempty"`
	// CancelURL is the optional custom URL to redirect when payment is canceled.
	// If empty, defaults to the server's console topup page.
	CancelURL string `json:"cancel_url,omitempty"`
}

type StripeAdaptor struct {
}

func stripeWalletFormalGroup(c *gin.Context, user *model.User) (string, bool) {
	if !stripeWalletPilotAllows(user.Id) {
		paymentError(c, common.NewMessage("Unsupported payment channel"))
		return "", false
	}
	managed, err := model.EnterpriseTrialManagedUser(model.DB, user.Id)
	if err == nil && !managed {
		return "", true
	}
	if err == nil && user.Status == common.UserStatusEnabled && user.Role == common.RoleCommonUser {
		group, lookupErr := model.EnterpriseStripeFormalGroup(user.Id)
		err = lookupErr
		if group != "" && err == nil {
			return group, true
		}
	}
	if err != nil {
		common.ApiErrorT(c, "Operation failed")
	} else {
		common.ApiErrorT(c, "Self-service payments are unavailable for enterprise trial accounts.")
	}
	return "", false
}

func (*StripeAdaptor) RequestAmount(c *gin.Context, req *StripePayRequest) {
	id := c.GetInt("id")
	user, err := model.GetUserById(id, false)
	if err != nil || user == nil {
		paymentError(c, common.NewMessage("User does not exist"))
		return
	}
	formalGroup, allowed := stripeWalletFormalGroup(c, user)
	if !allowed {
		return
	}
	quote, err := quoteStripeTopUp(req, cmp.Or(formalGroup, user.Group), setting.CurrentStripeConfig())
	if err != nil {
		paymentError(c, err)
		return
	}
	if rejectInvalidCreditedQuota(c, id, decimal.NewFromInt(int64(quote.CreditedQuota))) {
		return
	}
	body := gin.H{"message": "success", "data": quote.PayAmount.StringFixed(2)}
	if quote.CNY {
		body["credited_quota"] = quote.CreditedQuota
		body["credited_usd"] = quote.CreditedUSD.StringFixed(6)
		body["exchange_rate"] = quote.ExchangeRate
	}
	c.JSON(http.StatusOK, body)
}

func (*StripeAdaptor) RequestPay(c *gin.Context, req *StripePayRequest) {
	if !requirePaymentTerms(c) {
		return
	}
	id := c.GetInt("id")
	user, err := model.GetUserById(id, false)
	if err != nil || user == nil {
		paymentError(c, common.NewMessage("User does not exist"))
		return
	}
	formalGroup, allowed := stripeWalletFormalGroup(c, user)
	if !allowed {
		return
	}
	config := setting.CurrentStripeConfig()
	if !isStripeTopUpEnabled(config) {
		paymentError(c, common.NewMessage("Stripe is not configured or key is invalid"))
		return
	}
	if req.PaymentMethod != model.PaymentMethodStripe {
		paymentError(c, common.NewMessage("Unsupported payment channel"))
		return
	}

	if req.SuccessURL != "" && common.ValidateRedirectURL(req.SuccessURL) != nil {
		common.ApiErrorStatus(c, http.StatusBadRequest, common.NewMessage("Payment success redirect URL is not in the trusted domain list"), gin.H{"data": ""})
		return
	}

	if req.CancelURL != "" && common.ValidateRedirectURL(req.CancelURL) != nil {
		common.ApiErrorStatus(c, http.StatusBadRequest, common.NewMessage("Payment cancel redirect URL is not in the trusted domain list"), gin.H{"data": ""})
		return
	}

	quote, err := quoteStripeTopUp(req, cmp.Or(formalGroup, user.Group), config)
	if err != nil {
		paymentError(c, err)
		return
	}
	if rejectInvalidCreditedQuota(c, id, decimal.NewFromInt(int64(quote.CreditedQuota))) {
		return
	}
	quote.RequiresRealPayment = formalGroup != ""
	chargedMoney := quote.CreditedUSD.InexactFloat64()
	if quote.CNY && (req.ExpectedCreditedQuota == nil || *req.ExpectedCreditedQuota != int64(quote.CreditedQuota)) {
		paymentError(c, common.NewMessage("The top-up rate has changed. Refresh the page and try again"))
		return
	}

	reference := fmt.Sprintf("new-api-ref-%d-%d-%s", user.Id, time.Now().UnixMilli(), randstr.String(4))
	referenceId := "ref_" + common.Sha1([]byte(reference))

	successURL, cancelURL := stripeWalletReturnURLs(c.Request, req.SuccessURL, req.CancelURL)
	checkout, err := genStripeCheckout(c.Request.Context(), referenceId, user.StripeCustomer, user.Email, quote, successURL, cancelURL, config)
	if err != nil {
		logger.LogError(c.Request.Context(), common.LogText("Stripe failed to create Checkout Session user_id=%d trade_no=%s amount=%d", id, referenceId, quote.Quantity))
		paymentError(c, common.NewMessage("Failed to start payment"))
		return
	}

	topUp := &model.TopUp{
		UserId:             id,
		Amount:             quote.Quantity,
		Money:              chargedMoney,
		TradeNo:            referenceId,
		PaymentMethod:      model.PaymentMethodStripe,
		PaymentProvider:    model.PaymentProviderStripe,
		CreateTime:         time.Now().Unix(),
		Status:             common.TopUpStatusPending,
		PaymentAmount:      checkout.AmountTotal,
		PaymentCurrency:    string(checkout.Currency),
		PaymentEnvironment: "test",
		StripeSessionId:    checkout.ID,
	}
	if formalGroup != "" {
		topUp.StripeFormalGroup = &formalGroup
	}
	if checkout.Livemode {
		topUp.PaymentEnvironment = "live"
	}
	if checkout.LineItems == nil || checkout.LineItems.HasMore || len(checkout.LineItems.Data) != 1 || checkout.LineItems.Data[0].Price == nil {
		paymentError(c, common.NewMessage("Failed to start payment"))
		return
	}
	line := checkout.LineItems.Data[0]
	topUp.StripePriceId = line.Price.ID
	topUp.StripeAccountId = checkout.Metadata["supermoli_account"]
	topUp.StripeSubtotal = checkout.AmountSubtotal
	topUp.StripeAllowDiscount = checkout.AllowPromotionCodes
	topUp.StripeCreditedQuota = quote.CreditedQuota
	if line.Quantity != quote.Quantity || topUp.StripeAccountId == "" || topUp.StripePriceId == "" || topUp.StripeSubtotal <= 0 {
		paymentError(c, common.NewMessage("Failed to start payment"))
		return
	}

	if topUp.PaymentAmount <= 0 || topUp.PaymentCurrency == "" || topUp.StripeSessionId == "" ||
		checkout.Livemode != (strings.HasPrefix(config.APIKey, "sk_live_") || strings.HasPrefix(config.APIKey, "rk_live_")) {
		paymentError(c, common.NewMessage("Failed to start payment"))
		return
	}
	err = topUp.Insert()
	if err != nil {
		stripeClient := client.New(config.APIKey, nil)
		_, _ = stripeClient.CheckoutSessions.Expire(checkout.ID, nil)
		logger.LogError(c.Request.Context(), common.LogText("Stripe failed to create top-up order user_id=%d trade_no=%s amount=%d error=%q", id, referenceId, quote.Quantity, err.Error()))
		paymentError(c, common.NewMessage("Failed to create order"))
		return
	}
	logger.LogInfo(c.Request.Context(), common.LogText("Stripe top-up order created user_id=%d trade_no=%s amount=%d money=%.2f", id, referenceId, quote.Quantity, chargedMoney))
	c.JSON(http.StatusOK, gin.H{
		"message": "success",
		"data": gin.H{
			"pay_link": checkout.URL,
		},
	})
}

func RequestStripeAmount(c *gin.Context) {
	var req StripePayRequest
	err := c.ShouldBindJSON(&req)
	if err != nil {
		paymentError(c, common.NewMessage("Invalid parameters"))
		return
	}
	stripeAdaptor.RequestAmount(c, &req)
}

func RequestStripePay(c *gin.Context) {
	var req StripePayRequest
	err := c.ShouldBindJSON(&req)
	if err != nil {
		paymentError(c, common.NewMessage("Invalid parameters"))
		return
	}
	stripeAdaptor.RequestPay(c, &req)
}

func StripeWebhook(c *gin.Context) {
	ctx := c.Request.Context()
	config := setting.CurrentStripeConfig()
	if !isStripeWebhookEnabled(config) {
		logger.LogWarn(ctx, common.LogText("Stripe webhook rejected reason=webhook_disabled path=%q client_ip=%s", c.Request.URL.Path, c.ClientIP()))
		c.AbortWithStatus(http.StatusForbidden)
		return
	}

	payload, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, 256*1024))
	if err != nil {
		logger.LogError(ctx, common.LogText("Stripe webhook failed to read request body path=%q client_ip=%s error=%q", c.Request.URL.Path, c.ClientIP(), err.Error()))
		c.AbortWithStatus(http.StatusRequestEntityTooLarge)
		return
	}

	signature := c.GetHeader("Stripe-Signature")
	event, err := webhook.ConstructEventWithOptions(payload, signature, config.SigningSecret, webhook.ConstructEventOptions{
		IgnoreAPIVersionMismatch: true,
	})

	if err != nil {
		logger.LogWarn(ctx, common.LogText("Stripe webhook signature verification failed path=%q client_ip=%s", c.Request.URL.Path, c.ClientIP()))
		c.AbortWithStatus(http.StatusBadRequest)
		return
	}
	if event.Data == nil || event.Data.Object == nil {
		c.AbortWithStatus(http.StatusBadRequest)
		return
	}

	callerIp := c.ClientIP()
	logger.LogInfo(ctx, common.LogText("Stripe webhook signature verified event_type=%s client_ip=%s path=%q", string(event.Type), callerIp, c.Request.URL.Path))
	switch event.Type {
	case stripe.EventTypeCheckoutSessionCompleted:
		err = sessionCompleted(ctx, event, callerIp)
	case stripe.EventTypeCheckoutSessionExpired:
		err = sessionExpired(ctx, event)
	case stripe.EventTypeCheckoutSessionAsyncPaymentSucceeded:
		err = sessionCompleted(ctx, event, callerIp)
	case stripe.EventTypeCheckoutSessionAsyncPaymentFailed:
		err = sessionAsyncPaymentFailed(ctx, event, callerIp)
	case stripe.EventTypeInvoicePaid:
		err = stripePaidInvoice(ctx, event.GetObjectValue("id"), event.Livemode)
	case stripe.EventTypeInvoicePaymentFailed, stripe.EventTypeInvoicePaymentActionRequired, stripe.EventTypeInvoiceFinalizationFailed:
		err = stripeInvoiceFailure(ctx, event.GetObjectValue("id"), event.Livemode)
	case stripe.EventTypeCustomerSubscriptionCreated, stripe.EventTypeCustomerSubscriptionUpdated, stripe.EventTypeCustomerSubscriptionDeleted, stripe.EventTypeCustomerSubscriptionPaused, stripe.EventTypeCustomerSubscriptionResumed:
		err = stripeSubscriptionChanged(ctx, event.GetObjectValue("id"), event.Livemode)
	case stripe.EventTypeChargeRefunded, stripe.EventTypeChargeDisputeCreated, stripe.EventTypeRadarEarlyFraudWarningCreated:
		err = stripeRiskEvent(ctx, event)
	default:
		logger.LogInfo(ctx, common.LogText("Stripe webhook ignored event event_type=%s client_ip=%s", string(event.Type), callerIp))
	}
	if err != nil {
		logger.LogError(ctx, common.LogText("Stripe webhook fulfillment failed event_id=%s event_type=%s", event.ID, string(event.Type)))
		if errors.Is(err, model.ErrPaymentAmountMismatch) || errors.Is(err, model.ErrPaymentMethodMismatch) || errors.Is(err, model.ErrTopUpStatusInvalid) {
			c.AbortWithStatus(http.StatusBadRequest)
			return
		}
		c.AbortWithStatus(http.StatusInternalServerError)
		return
	}

	c.Status(http.StatusOK)
}

func sessionCompleted(ctx context.Context, event stripe.Event, callerIp string) error {
	customerId := event.GetObjectValue("customer")
	referenceId := event.GetObjectValue("client_reference_id")
	status := event.GetObjectValue("status")
	if "complete" != status {
		logger.LogWarn(ctx, common.LogText("Stripe checkout.completed has unexpected status, ignored trade_no=%s status=%s client_ip=%s", referenceId, status, callerIp))
		return nil
	}

	paymentStatus := event.GetObjectValue("payment_status")
	if paymentStatus != "paid" && paymentStatus != "no_payment_required" {
		logger.LogInfo(ctx, common.LogText("Stripe Checkout payment not completed, waiting for async result trade_no=%s payment_status=%s client_ip=%s", referenceId, paymentStatus, callerIp))
		return nil
	}

	return fulfillOrder(ctx, event, referenceId, customerId, callerIp)
}

// sessionAsyncPaymentFailed marks orders as failed when delayed payment methods
// ultimately fail (e.g. bank transfer not received, SEPA rejected).
func sessionAsyncPaymentFailed(ctx context.Context, event stripe.Event, callerIp string) error {
	referenceId := event.GetObjectValue("client_reference_id")
	logger.LogWarn(ctx, common.LogText("Stripe async payment failed trade_no=%s client_ip=%s", referenceId, callerIp))

	if len(referenceId) == 0 {
		logger.LogWarn(ctx, common.LogText("Stripe async payment failed event missing order number client_ip=%s", callerIp))
		return nil
	}

	LockOrder(referenceId)
	defer UnlockOrder(referenceId)
	payment, err := stripeCheckoutPayment(event)
	if err != nil {
		return err
	}
	subscription, err := model.FindStripeSubscriptionOrder(referenceId, "")
	if err == nil {
		receipt := subscription.StripeCheckoutReceipt()
		if !receipt.MatchesStripeCheckoutIdentity(payment) {
			return model.ErrPaymentAmountMismatch
		}
		// The invoice can still be paid. Reconciliation closes the order only
		// after Stripe confirms that the subscription ended without payment.
		return nil
	} else if !errors.Is(err, model.ErrSubscriptionOrderNotFound) {
		return err
	}

	topUp, lookupErr := model.FindTopUpByTradeNo(referenceId)
	if lookupErr != nil && !errors.Is(lookupErr, model.ErrTopUpNotFound) {
		return lookupErr
	}
	if topUp == nil {
		logger.LogWarn(ctx, common.LogText("Stripe async payment failed but local order not found trade_no=%s client_ip=%s", referenceId, callerIp))
		return nil
	}

	if topUp.PaymentProvider != model.PaymentProviderStripe {
		logger.LogWarn(ctx, common.LogText("Stripe async payment failed but order payment gateway mismatch trade_no=%s payment_provider=%s client_ip=%s", referenceId, topUp.PaymentProvider, callerIp))
		return nil
	}
	if !topUp.MatchesStripeCheckoutIdentity(payment) {
		logger.LogWarn(ctx, common.LogText("Stripe failed event does not match Checkout receipt trade_no=%s", referenceId))
		return nil
	}

	if topUp.Status != common.TopUpStatusPending {
		logger.LogInfo(ctx, common.LogText("Stripe async payment failed but order not pending, ignored trade_no=%s status=%s client_ip=%s", referenceId, topUp.Status, callerIp))
		return nil
	}

	if err := model.UpdatePendingTopUpStatus(referenceId, model.PaymentProviderStripe, common.TopUpStatusFailed); err != nil {
		logger.LogError(ctx, common.LogText("Stripe failed to mark top-up order as failed trade_no=%s client_ip=%s error=%q", referenceId, callerIp, err.Error()))
		return err
	}
	logger.LogInfo(ctx, common.LogText("Stripe top-up order marked as failed trade_no=%s client_ip=%s", referenceId, callerIp))
	return nil
}

// fulfillOrder is the shared logic for crediting quota after payment is confirmed.
func fulfillOrder(ctx context.Context, event stripe.Event, referenceId string, customerId string, callerIp string) error {
	if len(referenceId) == 0 {
		logger.LogWarn(ctx, common.LogText("Stripe order completion missing order number client_ip=%s", callerIp))
		return nil
	}

	LockOrder(referenceId)
	defer UnlockOrder(referenceId)
	payment, err := stripeCheckoutPayment(event)
	if err != nil {
		return err
	}
	subscription, lookupErr := model.FindStripeSubscriptionOrder(referenceId, "")
	if lookupErr == nil {
		if subscription.StripePlanSnapshot == "" {
			return model.ErrPaymentAmountMismatch
		}
		session, _, err := verifiedStripeCheckout(ctx, event, referenceId, subscription.StripeSessionId, subscription.StripeAccountId, stripe.CheckoutSessionModeSubscription)
		if err != nil {
			return err
		}
		if session.Invoice == nil || session.Subscription == nil {
			return model.ErrPaymentAmountMismatch
		}
		return stripePaidInvoice(ctx, session.Invoice.ID, event.Livemode)
	}
	if !errors.Is(lookupErr, model.ErrSubscriptionOrderNotFound) {
		return lookupErr
	}
	order, lookupErr := model.FindTopUpByTradeNo(referenceId)
	if errors.Is(lookupErr, model.ErrTopUpNotFound) {
		return nil
	}
	if lookupErr != nil {
		return lookupErr
	}
	if order.Status == common.TopUpStatusSuccess {
		if !order.MatchesStripeCheckoutIdentity(payment) || payment.Amount != order.PaymentAmount {
			return model.ErrPaymentAmountMismatch
		}
		if err := model.DeliverStripePaymentAudit(ctx, "topup:"+order.TradeNo); err != nil {
			common.SysError(common.LogText("Stripe top-up audit delivery pending: %v", err))
		}
		return nil
	}
	if order.StripePriceId != "" {
		session, proof, err := verifiedStripeCheckout(ctx, event, referenceId, order.StripeSessionId, order.StripeAccountId, stripe.CheckoutSessionModePayment)
		if err != nil {
			return err
		}
		payment = proof
		if session.Customer != nil {
			customerId = session.Customer.ID
		}
	}
	err = model.Recharge(referenceId, customerId, callerIp, payment)
	if err != nil {
		logger.LogError(ctx, common.LogText("Stripe top-up processing failed trade_no=%s event_type=%s client_ip=%s error=%q", referenceId, string(event.Type), callerIp, err.Error()))
		return err
	}

	logger.LogInfo(ctx, common.LogText("Stripe top-up succeeded trade_no=%s amount=%s event_type=%s client_ip=%s", referenceId, model.FormatStripeAmount(payment.Amount, payment.Currency), string(event.Type), callerIp))
	return nil
}

func sessionExpired(ctx context.Context, event stripe.Event) error {
	referenceId := event.GetObjectValue("client_reference_id")
	status := event.GetObjectValue("status")
	if "expired" != status {
		logger.LogWarn(ctx, common.LogText("Stripe checkout.expired has unexpected status, ignored trade_no=%s status=%s", referenceId, status))
		return nil
	}

	if len(referenceId) == 0 {
		logger.LogWarn(ctx, common.LogText("Stripe checkout.expired missing order number"))
		return nil
	}

	// Subscription order expiration
	LockOrder(referenceId)
	defer UnlockOrder(referenceId)
	payment, paymentErr := stripeCheckoutPayment(event)
	if paymentErr != nil {
		return paymentErr
	}
	if err := model.ExpireSubscriptionOrder(referenceId, model.PaymentProviderStripe, payment); err == nil {
		logger.LogInfo(ctx, common.LogText("Stripe subscription order expired trade_no=%s", referenceId))
		return nil
	} else if err != nil && !errors.Is(err, model.ErrSubscriptionOrderNotFound) {
		logger.LogError(ctx, common.LogText("Stripe subscription order expiry processing failed trade_no=%s error=%q", referenceId, err.Error()))
		return err
	}

	topUp, lookupErr := model.FindTopUpByTradeNo(referenceId)
	if lookupErr != nil && !errors.Is(lookupErr, model.ErrTopUpNotFound) {
		return lookupErr
	}
	if topUp == nil || !topUp.MatchesStripeCheckoutIdentity(payment) {
		logger.LogWarn(ctx, common.LogText("Stripe expired event does not match Checkout receipt trade_no=%s", referenceId))
		return nil
	}
	if topUp.Status != common.TopUpStatusPending {
		return nil
	}
	err := model.UpdatePendingTopUpStatus(referenceId, model.PaymentProviderStripe, common.TopUpStatusExpired)
	if errors.Is(err, model.ErrTopUpNotFound) {
		logger.LogWarn(ctx, common.LogText("Stripe top-up order not found, cannot mark as expired trade_no=%s", referenceId))
		return nil
	}
	if err != nil {
		logger.LogError(ctx, common.LogText("Stripe top-up order expiry processing failed trade_no=%s error=%q", referenceId, err.Error()))
		return err
	}

	logger.LogInfo(ctx, common.LogText("Stripe top-up order expired trade_no=%s", referenceId))
	return nil
}

func stripeCheckoutPayment(event stripe.Event) (model.StripeCheckoutPayment, error) {
	var receipt struct {
		ID       string `json:"id"`
		Amount   *int64 `json:"amount_total"`
		Currency string `json:"currency"`
	}
	if event.Data == nil || common.Unmarshal(event.Data.Raw, &receipt) != nil || receipt.Amount == nil || *receipt.Amount < 0 || receipt.ID == "" || receipt.Currency == "" {
		return model.StripeCheckoutPayment{}, model.ErrPaymentAmountMismatch
	}
	payment := model.StripeCheckoutPayment{
		SessionId: receipt.ID, Amount: *receipt.Amount,
		Currency: receipt.Currency, Environment: "test",
	}
	if event.Livemode {
		payment.Environment = "live"
	}
	return payment, nil
}

// genStripeCheckout creates the provider receipt before returning a payment link.
// It creates a new checkout session with the specified parameters and returns the payment URL.
//
// Parameters:
//   - referenceId: unique reference identifier for the transaction
//   - customerId: existing Stripe customer ID (empty string if new customer)
//   - email: customer email address for new customer creation
//   - amount: quantity of units to purchase
//   - successURL: custom URL to redirect after successful payment (empty for default)
//   - cancelURL: custom URL to redirect when payment is canceled (empty for default)
//
// Returns the Checkout Session or an error if session creation fails.
func genStripeCheckout(ctx context.Context, referenceId string, customerId string, email string, quote stripeTopUpQuote, successURL string, cancelURL string, config setting.StripeConfig) (*stripe.CheckoutSession, error) {
	ctx, cancel := context.WithTimeout(ctx, stripeRequestTimeout)
	defer cancel()
	if !strings.HasPrefix(config.APIKey, "sk_") && !strings.HasPrefix(config.APIKey, "rk_") {
		return nil, errors.New("invalid Stripe API key")
	}

	stripeClient := client.New(config.APIKey, nil)
	accountID, err := stripeMerchant(ctx, stripeClient)
	if err != nil {
		return nil, err
	}

	// Use custom URLs if provided, otherwise use defaults
	if successURL == "" {
		successURL = paymentReturnPath("/usage-logs")
	}
	if cancelURL == "" {
		cancelURL = paymentReturnPath("/wallet")
	}

	params := &stripe.CheckoutSessionParams{
		ClientReferenceID: stripe.String(referenceId),
		SuccessURL:        stripe.String(successURL),
		CancelURL:         stripe.String(cancelURL),
		LineItems: []*stripe.CheckoutSessionLineItemParams{
			{
				Price:    stripe.String(config.PriceID),
				Quantity: stripe.Int64(quote.Quantity),
			},
		},
		Mode:                stripe.String(string(stripe.CheckoutSessionModePayment)),
		AllowPromotionCodes: stripe.Bool(config.PromotionCodes && !quote.RequiresRealPayment),
	}
	params.Context = ctx
	params.SetIdempotencyKey(referenceId)
	params.AddExpand("line_items.data.price")
	params.AddMetadata("supermoli_account", accountID)
	params.AutomaticTax = &stripe.CheckoutSessionAutomaticTaxParams{Enabled: stripe.Bool(false)}
	params.AdaptivePricing = &stripe.CheckoutSessionAdaptivePricingParams{Enabled: stripe.Bool(false)}

	if "" == customerId {
		if "" != email {
			params.CustomerEmail = stripe.String(email)
		}

		params.CustomerCreation = stripe.String(string(stripe.CheckoutSessionCustomerCreationAlways))
	} else {
		params.Customer = stripe.String(customerId)
	}

	result, err := stripeClient.CheckoutSessions.New(params)
	if err != nil {
		return nil, err
	}
	if result.LineItems == nil || result.LineItems.HasMore || len(result.LineItems.Data) != 1 || result.LineItems.Data[0].Price == nil || result.LineItems.Data[0].Price.ID != *params.LineItems[0].Price {
		_, _ = stripeClient.CheckoutSessions.Expire(result.ID, &stripe.CheckoutSessionExpireParams{Params: stripe.Params{Context: ctx}})
		return nil, model.ErrPaymentAmountMismatch
	}
	if quote.CNY && (result.Currency != stripe.CurrencyCNY || result.AmountSubtotal != quote.Quantity || result.LineItems.Data[0].Price.Currency != stripe.CurrencyCNY || result.LineItems.Data[0].Price.UnitAmount != 1 || result.LineItems.Data[0].Quantity != quote.Quantity) {
		_, _ = stripeClient.CheckoutSessions.Expire(result.ID, &stripe.CheckoutSessionExpireParams{Params: stripe.Params{Context: ctx}})
		return nil, model.ErrPaymentAmountMismatch
	}
	expectedSubtotal, err := model.StripeMinorAmount(quote.PayAmount, string(result.Currency))
	if err != nil || result.AmountSubtotal != expectedSubtotal {
		_, _ = stripeClient.CheckoutSessions.Expire(result.ID, &stripe.CheckoutSessionExpireParams{Params: stripe.Params{Context: ctx}})
		return nil, model.ErrPaymentAmountMismatch
	}
	if result.Metadata == nil {
		result.Metadata = make(map[string]string)
	}
	result.Metadata["supermoli_account"] = accountID

	return result, nil
}

func GetChargedAmount(count float64, user model.User) float64 {
	topUpGroupRatio := common.GetTopupGroupRatio(user.Group)
	if topUpGroupRatio == 0 {
		topUpGroupRatio = 1
	}

	return count * topUpGroupRatio
}

func getStripeCreditedQuota(amount int64, group string) decimal.Decimal {
	topUpGroupRatio := common.GetTopupGroupRatio(group)
	if topUpGroupRatio == 0 {
		topUpGroupRatio = 1
	}
	return decimal.NewFromInt(amount).
		Mul(decimal.NewFromFloat(topUpGroupRatio)).
		Mul(decimal.NewFromFloat(common.QuotaPerUnit))
}

func getStripePayMoney(amount float64, _ string) float64 {
	// Checkout charges the fixed provider Price times quantity. Group ratios
	// affect credited quota, and generic preset discounts are not Stripe coupons.
	return amount * setting.CurrentStripeConfig().UnitPrice
}

func getStripeMinTopup(minTopup int) int64 {
	if operation_setting.GetQuotaDisplayType() == operation_setting.QuotaDisplayTypeTokens {
		minTopup = minTopup * int(common.QuotaPerUnit)
	}
	return int64(minTopup)
}
