package model

import (
	"errors"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/shopspring/decimal"
	"golang.org/x/text/currency"
)

// FormatStripeAmount renders charge units, including Stripe's ISO exceptions.
func FormatStripeAmount(amount int64, code string) string {
	code = strings.ToUpper(code)
	digits, err := stripeCurrencyDigits(code)
	if err != nil {
		return code + " " + decimal.NewFromInt(amount).String() + " minor units"
	}
	return code + " " + decimal.NewFromInt(amount).Shift(-int32(digits)).StringFixed(int32(digits))
}

func stripeCurrencyDigits(code string) (int, error) {
	unit, err := currency.ParseISO(strings.ToUpper(code))
	if err != nil {
		return 0, err
	}
	digits, _ := currency.Standard.Rounding(unit)
	switch code {
	case "ISK", "UGX", "HUF", "TWD":
		digits = 2
	case "MGA":
		digits = 0
	}
	return digits, nil
}

func StripeMinorAmount(amount decimal.Decimal, code string) (int64, error) {
	digits, err := stripeCurrencyDigits(strings.ToUpper(code))
	if err != nil {
		return 0, err
	}
	minor := amount.Shift(int32(digits))
	if !minor.IsPositive() || minor.GreaterThan(decimal.NewFromInt(int64(common.MaxWalletQuota))) || !minor.Equal(minor.Truncate(0)) {
		return 0, errors.New("invalid Stripe price amount")
	}
	return minor.IntPart(), nil
}
