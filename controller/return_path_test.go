package controller

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/system_setting"
	"github.com/stretchr/testify/assert"
)

func TestPaymentReturnPathUsesDefaultDashboardRoutes(t *testing.T) {
	previousAddress := system_setting.ServerAddress
	system_setting.ServerAddress = "https://dashboard.example.com/"
	t.Cleanup(func() { system_setting.ServerAddress = previousAddress })

	assert.Equal(
		t,
		"https://dashboard.example.com/wallet?pay=success",
		paymentReturnPath("/wallet?pay=success"),
	)
	assert.Equal(
		t,
		"https://dashboard.example.com/usage-logs",
		paymentReturnPath("/usage-logs"),
	)
}

func TestStripeWalletReturnURLsUseTrustedCheckoutOrigin(t *testing.T) {
	previousOrigins := common.SessionCookieTrustedURLs
	common.SessionCookieTrustedURLs = []string{"https://pay.example.com", "https://www.pay.example.com"}
	t.Cleanup(func() { common.SessionCookieTrustedURLs = previousOrigins })

	for _, tc := range []struct {
		name        string
		host        string
		origins     []string
		success     string
		cancel      string
		wantSuccess string
		wantCancel  string
	}{
		{
			name: "main dashboard", host: "pay.example.com", origins: []string{"https://pay.example.com"},
			wantSuccess: "https://pay.example.com/wallet?show_history=true", wantCancel: "https://pay.example.com/wallet",
		},
		{
			name: "www dashboard", host: "www.pay.example.com", origins: []string{"https://www.pay.example.com"},
			wantSuccess: "https://www.pay.example.com/wallet?show_history=true", wantCancel: "https://www.pay.example.com/wallet",
		},
		{
			name: "custom callback", host: "www.pay.example.com", origins: []string{"https://www.pay.example.com"},
			success: "https://pay.example.com/custom", wantSuccess: "https://pay.example.com/custom",
			wantCancel: "https://www.pay.example.com/wallet",
		},
		{name: "API client", host: "www.pay.example.com"},
		{name: "untrusted origin", host: "unlisted.pay.example.com", origins: []string{"https://unlisted.pay.example.com"}},
		{name: "trusted origin for the other host", host: "pay.example.com", origins: []string{"https://www.pay.example.com"}},
		{name: "cleartext origin", host: "pay.example.com", origins: []string{"http://pay.example.com"}},
		{name: "malformed origin", host: "pay.example.com", origins: []string{"https://pay.example.com/elsewhere"}},
		{name: "ambiguous origin", host: "pay.example.com", origins: []string{"https://pay.example.com", "https://www.pay.example.com"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodPost, "/api/user/stripe/pay", nil)
			request.Host = tc.host
			for _, origin := range tc.origins {
				request.Header.Add("Origin", origin)
			}
			success, cancel := stripeWalletReturnURLs(request, tc.success, tc.cancel)
			assert.Equal(t, tc.wantSuccess, success)
			assert.Equal(t, tc.wantCancel, cancel)
		})
	}
}
