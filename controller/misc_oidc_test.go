package controller

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/system_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGetStatusReturnsEffectiveOIDCDisplayName(t *testing.T) {
	settings := system_setting.GetOIDCSettings()
	originalDisplayName := settings.DisplayName
	originalOptionMap := common.OptionMap
	t.Cleanup(func() {
		settings.DisplayName = originalDisplayName
		common.OptionMap = originalOptionMap
	})
	common.OptionMap = map[string]string{}

	tests := []struct {
		name        string
		displayName string
		want        string
	}{
		{
			name:        "custom name is trimmed",
			displayName: "  Acme SSO  ",
			want:        "Acme SSO",
		},
		{
			name:        "whitespace-only name falls back",
			displayName: "   ",
			want:        "OIDC",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			settings.DisplayName = tt.displayName
			response := httptest.NewRecorder()
			context, _ := gin.CreateTestContext(response)
			context.Request = httptest.NewRequest(http.MethodGet, "/api/status", nil)

			GetStatus(context)

			var payload struct {
				Success bool           `json:"success"`
				Data    map[string]any `json:"data"`
			}
			require.NoError(t, common.Unmarshal(response.Body.Bytes(), &payload))
			require.True(t, payload.Success)
			assert.Equal(t, tt.want, payload.Data["oidc_display_name"])
		})
	}
}

func TestGetStatusOnboardingAvailability(t *testing.T) {
	t.Setenv("ONBOARDING_INVITE_ONLY", "true")
	t.Setenv("ONBOARDING_SIGNUP_ENABLED", "true")
	originalOptions := common.OptionMap
	originalAddress := system_setting.ServerAddress
	originalTrustedURLs := common.SessionCookieTrustedURLs
	originalSecure := common.SessionCookieSecure
	originalFrom, originalServer, originalPort := common.SMTPFrom, common.SMTPServer, common.SMTPPort
	originalSSL, originalTLS, originalInsecure := common.SMTPSSLEnabled, common.SMTPStartTLSEnabled, common.SMTPInsecureSkipVerify
	t.Cleanup(func() {
		common.OptionMap = originalOptions
		system_setting.ServerAddress = originalAddress
		common.SessionCookieTrustedURLs = originalTrustedURLs
		common.SessionCookieSecure = originalSecure
		common.SMTPFrom, common.SMTPServer, common.SMTPPort = originalFrom, originalServer, originalPort
		common.SMTPSSLEnabled, common.SMTPStartTLSEnabled, common.SMTPInsecureSkipVerify = originalSSL, originalTLS, originalInsecure
	})
	common.OptionMap = map[string]string{"EmailProvider": "smtp"}
	system_setting.ServerAddress = "https://console.example.com"
	common.SessionCookieTrustedURLs = []string{system_setting.ServerAddress}
	common.SessionCookieSecure = true
	common.SMTPFrom, common.SMTPServer, common.SMTPPort = "console@example.com", "smtp.example.com", 465
	common.SMTPSSLEnabled, common.SMTPStartTLSEnabled, common.SMTPInsecureSkipVerify = true, false, false

	for _, tc := range []struct {
		name     string
		provider string
		secure   bool
		want     bool
	}{
		{name: "configured TLS email", provider: "smtp", secure: true, want: true},
		{name: "unsupported email provider", provider: "resend", secure: true},
		{name: "insecure session", provider: "smtp"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			common.OptionMap["EmailProvider"] = tc.provider
			common.SessionCookieSecure = tc.secure
			response := httptest.NewRecorder()
			context, _ := gin.CreateTestContext(response)
			context.Request = httptest.NewRequest(http.MethodGet, "/api/status", nil)
			GetStatus(context)
			var payload struct {
				Success bool `json:"success"`
				Data    struct {
					Signup bool `json:"onboarding_signup_enabled"`
				} `json:"data"`
			}
			require.Equal(t, http.StatusOK, response.Code)
			require.NoError(t, common.Unmarshal(response.Body.Bytes(), &payload))
			assert.True(t, payload.Success)
			assert.Equal(t, tc.want, payload.Data.Signup)
		})
	}
}
