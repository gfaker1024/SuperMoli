package controller

import (
	"math"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting"
	"github.com/shopspring/decimal"
)

const stripeCNYMinMinor int64 = 1000
const stripeCNYMaxMinor int64 = 200000

type stripeTopUpQuote struct {
	RequiresRealPayment bool
	CNY                 bool
	ExchangeRate        string
	Quantity            int64
	CreditedQuota       int
	CreditedUSD         decimal.Decimal
	PayAmount           decimal.Decimal
}

// quoteStripeTopUp uses explicit request units and freezes the credited quota.
// CNY uses a one-fen Stripe Price; legacy requests keep their USD-unit contract.
func quoteStripeTopUp(req *StripePayRequest, group string, config setting.StripeConfig) (stripeTopUpQuote, error) {
	quote := stripeTopUpQuote{CNY: config.CNYTopUp}
	unitPrice := config.UnitPrice
	ratio := common.GetTopupGroupRatio(group)
	if ratio == 0 {
		ratio = 1
	}
	if ratio < 0 || math.IsNaN(ratio) || math.IsInf(ratio, 0) || unitPrice <= 0 || math.IsNaN(unitPrice) || math.IsInf(unitPrice, 0) {
		return quote, common.NewMessage("Invalid parameters")
	}
	if quote.CNY {
		if req.AmountCNYMinor == nil || req.Amount != 0 || *req.AmountCNYMinor < stripeCNYMinMinor || *req.AmountCNYMinor > stripeCNYMaxMinor {
			return quote, common.NewMessage("CNY top-up must be between 10 and 2000 yuan, with at most two decimal places")
		}
		rate := decimal.NewFromFloat(unitPrice)
		quote.ExchangeRate = rate.String()
		// Compare the bounded server-generated string; parsing attacker-chosen
		// decimal exponents can force arbitrarily large rescaling allocations.
		if req.ExpectedExchangeRate != quote.ExchangeRate {
			return quote, common.NewMessage("The top-up rate has changed. Refresh the page and try again")
		}
		quote.Quantity = *req.AmountCNYMinor
		quote.PayAmount = decimal.NewFromInt(quote.Quantity).Div(decimal.NewFromInt(100))
		quote.CreditedUSD = quote.PayAmount.Div(rate).Mul(decimal.NewFromFloat(ratio))
	} else {
		if req.AmountCNYMinor != nil || req.ExpectedExchangeRate != "" {
			return quote, common.NewMessage("Invalid parameters")
		}
		minTopup := getStripeMinTopup(config.MinTopUp)
		if req.Amount < minTopup {
			return quote, common.NewMessage("Top-up amount cannot be less than {{min}}", map[string]any{"min": minTopup})
		}
		if req.Amount > 10000 {
			return quote, common.NewMessage("Top-up amount cannot exceed {{max}}", map[string]any{"max": 10000})
		}
		quote.Quantity = req.Amount
		quote.PayAmount = decimal.NewFromInt(req.Amount).Mul(decimal.NewFromFloat(unitPrice))
		quote.CreditedUSD = decimal.NewFromInt(req.Amount).Mul(decimal.NewFromFloat(ratio))
	}
	if quote.PayAmount.LessThanOrEqual(decimal.NewFromFloat(.01)) {
		return quote, common.NewMessage("Payment amount is too low")
	}
	var err error
	quote.CreditedQuota, err = common.WalletQuotaFromDecimalStrict(quote.CreditedUSD.Mul(decimal.NewFromFloat(common.QuotaPerUnit)))
	if err != nil || quote.CreditedQuota <= 0 {
		return quote, common.NewMessage("Invalid parameters")
	}
	quote.CreditedUSD = decimal.NewFromInt(int64(quote.CreditedQuota)).Div(decimal.NewFromFloat(common.QuotaPerUnit))
	return quote, nil
}
