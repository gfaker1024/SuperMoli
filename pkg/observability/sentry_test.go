package observability

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseDSNAndScrubText(t *testing.T) {
	dsn, err := ParseDSN("https://publickey123@o123.ingest.sentry.io/456789")
	require.NoError(t, err)
	assert.Equal(t, "https://o123.ingest.sentry.io/api/456789/store/", dsn.Endpoint)
	assert.Equal(t, "publickey123", dsn.PublicKey)

	_, err = ParseDSN("https://missing-user.sentry.io/456")
	assert.Error(t, err)

	fakeLiveKey := "sk_" + "live_1234567890abcdef"
	fakeWhsec := "whsec_" + "abcdefghij123456"
	raw := "failed auth Bearer eyJhbGciOiJIUzI1NiJ9.abc for user@example.com with " + fakeLiveKey + " and " + fakeWhsec
	scrubbed := ScrubText(raw)
	assert.NotContains(t, scrubbed, "user@example.com")
	assert.NotContains(t, scrubbed, fakeLiveKey)
	assert.NotContains(t, scrubbed, fakeWhsec)
	assert.NotContains(t, scrubbed, "eyJhbGciOiJIUzI1NiJ9")
	assert.Contains(t, scrubbed, "[REDACTED_EMAIL]")
	assert.Contains(t, scrubbed, "[REDACTED_SECRET]")
}

func TestCaptureErrorSendsScrubbedPayloadToSentry(t *testing.T) {
	var receivedBody string
	var receivedAuth string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		receivedAuth = r.Header.Get("X-Sentry-Auth")
		b, _ := io.ReadAll(r.Body)
		receivedBody = string(b)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	dsnURL := strings.Replace(server.URL, "http://", "http://testkey@", 1) + "/42"
	t.Setenv("SENTRY_DSN", dsnURL)
	t.Setenv("SENTRY_ENVIRONMENT", "staging")
	t.Cleanup(func() {
		t.Setenv("SENTRY_DSN", "")
		_ = InitFromEnv("")
	})

	require.NoError(t, InitFromEnv("v1.0.0-rc.47"))
	ctx := context.WithValue(context.Background(), common.RequestIdKey, "req-trace-999")
	fakeSecret := "sk_" + "test_secretvalue123"
	fakeTagSecret := "sk_" + "test_should_drop"
	CaptureError(ctx, "payment", errors.New("webhook failed for buyer@example.com using "+fakeSecret), map[string]string{
		"provider":  "stripe",
		"api_key":   fakeTagSecret,
		"user_mail": "buyer@example.com",
	})
	Flush(2 * time.Second)

	assert.Contains(t, receivedAuth, "sentry_key=testkey")
	assert.Contains(t, receivedBody, "req-trace-999")
	assert.Contains(t, receivedBody, `"provider":"stripe"`)
	assert.NotContains(t, receivedBody, "buyer@example.com")
	assert.NotContains(t, receivedBody, fakeSecret)
	assert.NotContains(t, receivedBody, fakeTagSecret)
}
