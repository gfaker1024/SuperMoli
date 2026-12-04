package controller

import (
	"context"
	"fmt"
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting"
	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
	"github.com/stripe/stripe-go/v81"
	"github.com/stripe/stripe-go/v81/client"
	"github.com/thanhpk/randstr"
	"net/http"
	"strings"
	"time"
)

type SubscriptionStripePayRequest struct {
	PlanId int `json:"plan_id"`
}

// Persist exact input for safe recovery after an unknown creation outcome.
type stripeSubscriptionCheckoutRequest struct {
	PriceID, CustomerID, Email, ReturnURL string
	AllowPromotionCodes                   bool
}

func SubscriptionRequestStripePay(c *gin.Context) {
	if !requirePaymentCompliance(c) {
		return
	}
	var req SubscriptionStripePayRequest
	if err := c.ShouldBindJSON(&req); err != nil || req.PlanId <= 0 {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	plan, err := model.GetSubscriptionPlanById(req.PlanId)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if !plan.Enabled {
		common.ApiErrorT(c, "Subscription plan is not enabled")
		return
	}
	if plan.StripePriceId == "" {
		common.ApiErrorT(c, "StripePriceId is not configured for this plan")
		return
	}
	config := setting.CurrentStripeConfig()
	if (!strings.HasPrefix(config.APIKey, "sk_") && !strings.HasPrefix(config.APIKey, "rk_")) || !isStripeWebhookEnabled(config) {
		common.ApiErrorT(c, "Stripe is not configured or key is invalid")
		return
	}
	user, err := model.GetUserById(c.GetInt("id"), true)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), stripeRequestTimeout)
	defer cancel()
	api := client.New(config.APIKey, nil)
	price, err := api.Prices.Get(plan.StripePriceId, &stripe.PriceParams{Params: stripe.Params{Context: ctx}})
	if err != nil || price == nil || !price.Active || !stripePriceMatchesPlan(price, plan) {
		paymentError(c, common.NewMessage("Failed to start payment"))
		return
	}
	account, err := stripeMerchant(ctx, api)
	if err != nil {
		paymentError(c, common.NewMessage("Failed to start payment"))
		return
	}
	input := stripeSubscriptionCheckoutRequest{PriceID: plan.StripePriceId, CustomerID: user.StripeCustomer, Email: user.Email, ReturnURL: paymentReturnPath("/wallet"), AllowPromotionCodes: config.PromotionCodes}
	snapshot, err := common.Marshal(plan)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	request, err := common.Marshal(input)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	reference := "sub_ref_" + common.Sha1([]byte(fmt.Sprintf("%d-%d-%s", user.Id, time.Now().UnixNano(), randstr.String(12))))
	order := &model.SubscriptionOrder{UserId: user.Id, PlanId: plan.Id, Money: plan.PriceAmount, TradeNo: reference, PaymentMethod: model.PaymentMethodStripe, PaymentProvider: model.PaymentProviderStripe, CreateTime: time.Now().Unix(), Status: common.TopUpStatusPending,
		StripePriceId: price.ID, StripeAccountId: account, StripeSubtotal: price.UnitAmount, StripeAllowDiscount: input.AllowPromotionCodes, StripePlanSnapshot: string(snapshot), StripeCheckoutRequest: string(request), PaymentAmount: price.UnitAmount, PaymentCurrency: string(price.Currency), PaymentEnvironment: "test", StripeCustomerId: user.StripeCustomer}
	if price.Livemode {
		order.PaymentEnvironment = "live"
	}
	if err := model.ReserveStripeSubscriptionOrder(ctx, order, plan); err != nil {
		common.ApiError(c, err)
		return
	}
	session, err := createStripeSubscriptionCheckout(ctx, order)
	if err != nil {
		err = failRejectedStripeCheckout(ctx, order, err)
		logger.LogError(ctx, common.LogText("Stripe subscription Checkout creation failed trade_no=%s", order.TradeNo))
		paymentError(c, common.NewMessage("Failed to start payment"))
		return
	}
	bound := model.DB.WithContext(ctx).Model(&model.SubscriptionOrder{}).Where("id = ? AND status = ?", order.Id, common.TopUpStatusPending).Update("stripe_session_id", session.ID)
	if bound.Error != nil || bound.RowsAffected != 1 {
		// Keep the slot until a worker confirms expiry; never expose an unbound link.
		_, _ = api.CheckoutSessions.Expire(session.ID, &stripe.CheckoutSessionExpireParams{Params: stripe.Params{Context: ctx}})
		paymentError(c, common.NewMessage("Failed to create order"))
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "success", "data": gin.H{"pay_link": session.URL}})
}

func stripePriceMatchesPlan(price *stripe.Price, plan *model.SubscriptionPlan) bool {
	if price == nil || plan == nil || price.ID != plan.StripePriceId || price.Type != stripe.PriceTypeRecurring || price.Recurring == nil || !strings.EqualFold(string(price.Currency), plan.Currency) {
		return false
	}
	amount, err := model.StripeMinorAmount(decimal.NewFromFloat(plan.PriceAmount), plan.Currency)
	if err != nil || amount != price.UnitAmount {
		return false
	}
	count := int64(plan.DurationValue)
	switch plan.DurationUnit {
	case model.SubscriptionDurationYear:
		return count > 0 && price.Recurring.Interval == stripe.PriceRecurringIntervalYear && price.Recurring.IntervalCount == count
	case model.SubscriptionDurationMonth:
		return count > 0 && price.Recurring.Interval == stripe.PriceRecurringIntervalMonth && price.Recurring.IntervalCount == count
	case model.SubscriptionDurationDay:
	case model.SubscriptionDurationHour:
		if count%24 != 0 {
			return false
		}
		count /= 24
	case model.SubscriptionDurationCustom:
		if plan.CustomSeconds <= 0 || plan.CustomSeconds%86400 != 0 {
			return false
		}
		count = plan.CustomSeconds / 86400
	default:
		return false
	}
	return count > 0 && ((price.Recurring.Interval == stripe.PriceRecurringIntervalDay && price.Recurring.IntervalCount == count) || (count%7 == 0 && price.Recurring.Interval == stripe.PriceRecurringIntervalWeek && price.Recurring.IntervalCount == count/7))
}

func createStripeSubscriptionCheckout(ctx context.Context, order *model.SubscriptionOrder) (*stripe.CheckoutSession, error) {
	var input stripeSubscriptionCheckoutRequest
	if err := common.UnmarshalJsonStr(order.StripeCheckoutRequest, &input); err != nil {
		return nil, err
	}
	api := client.New(setting.CurrentStripeConfig().APIKey, nil)
	merchant, err := stripeMerchant(ctx, api)
	if err != nil {
		return nil, err
	}
	if merchant != order.StripeAccountId {
		return nil, model.ErrPaymentAmountMismatch
	}
	params := &stripe.CheckoutSessionParams{Params: stripe.Params{Context: ctx}, ClientReferenceID: stripe.String(order.TradeNo), Mode: stripe.String(string(stripe.CheckoutSessionModeSubscription)), SuccessURL: stripe.String(input.ReturnURL), CancelURL: stripe.String(input.ReturnURL), AllowPromotionCodes: stripe.Bool(input.AllowPromotionCodes), LineItems: []*stripe.CheckoutSessionLineItemParams{{Price: stripe.String(input.PriceID), Quantity: stripe.Int64(1)}}, AutomaticTax: &stripe.CheckoutSessionAutomaticTaxParams{Enabled: stripe.Bool(false)}, AdaptivePricing: &stripe.CheckoutSessionAdaptivePricingParams{Enabled: stripe.Bool(false)}}
	params.SetIdempotencyKey(order.TradeNo)
	params.AddExpand("line_items.data.price")
	if input.CustomerID != "" {
		params.Customer = stripe.String(input.CustomerID)
	} else if input.Email != "" {
		params.CustomerEmail = stripe.String(input.Email)
	}
	session, err := api.CheckoutSessions.New(params)
	if err != nil {
		return nil, err
	}
	if session.ID == "" || session.Mode != stripe.CheckoutSessionModeSubscription || session.ClientReferenceID != order.TradeNo || session.AmountSubtotal != order.StripeSubtotal || string(session.Currency) != order.PaymentCurrency ||
		(session.Livemode != (order.PaymentEnvironment == "live")) || session.LineItems == nil || session.LineItems.HasMore || len(session.LineItems.Data) != 1 || session.LineItems.Data[0].Price == nil || session.LineItems.Data[0].Price.ID != order.StripePriceId || session.LineItems.Data[0].Quantity != 1 {
		return nil, model.ErrPaymentAmountMismatch
	}
	return session, nil
}
