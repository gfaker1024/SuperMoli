package observability

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/gin-gonic/gin"
)

type sentryDSN struct {
	Endpoint  string
	PublicKey string
}

type client struct {
	dsn         sentryDSN
	environment string
	release     string
	httpClient  *http.Client
	wg          sync.WaitGroup
}

var (
	mu            sync.RWMutex
	activeClient  *client
	secretPattern = regexp.MustCompile(`(?i)\b(sk-[A-Za-z0-9_-]{8,}|sk_(live|test)_[A-Za-z0-9]{8,}|rk_(live|test)_[A-Za-z0-9]{8,}|pk_(live|test)_[A-Za-z0-9]{8,}|whsec_[A-Za-z0-9]{8,}|ghp_[A-Za-z0-9]{20,}|Bearer\s+[A-Za-z0-9._-]{8,})\b`)
	emailPattern  = regexp.MustCompile(`[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}`)
)

// ParseDSN validates and parses a standard Sentry DSN
// (https://<public_key>@<host>/<project_id>).
func ParseDSN(raw string) (sentryDSN, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return sentryDSN{}, fmt.Errorf("empty sentry DSN")
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return sentryDSN{}, fmt.Errorf("invalid sentry DSN: %w", err)
	}
	if u.Scheme != "https" && u.Scheme != "http" {
		return sentryDSN{}, fmt.Errorf("unsupported sentry DSN scheme: %s", u.Scheme)
	}
	if u.User == nil || strings.TrimSpace(u.User.Username()) == "" {
		return sentryDSN{}, fmt.Errorf("missing sentry public key in DSN")
	}
	projectID := strings.Trim(u.Path, "/")
	if projectID == "" || strings.Contains(projectID, "/") {
		return sentryDSN{}, fmt.Errorf("invalid sentry project id in DSN")
	}
	endpoint := fmt.Sprintf("%s://%s/api/%s/store/", u.Scheme, u.Host, projectID)
	return sentryDSN{
		Endpoint:  endpoint,
		PublicKey: u.User.Username(),
	}, nil
}

// InitFromEnv initializes optional Sentry error reporting when SENTRY_DSN is set.
// Leaving SENTRY_DSN empty disables reporting with zero runtime overhead.
func InitFromEnv(release string) error {
	rawDSN := strings.TrimSpace(os.Getenv("SENTRY_DSN"))
	if rawDSN == "" {
		mu.Lock()
		activeClient = nil
		mu.Unlock()
		return nil
	}
	parsed, err := ParseDSN(rawDSN)
	if err != nil {
		return err
	}
	env := strings.TrimSpace(os.Getenv("SENTRY_ENVIRONMENT"))
	if env == "" {
		env = "production"
	}
	mu.Lock()
	activeClient = &client{
		dsn:         parsed,
		environment: env,
		release:     strings.TrimSpace(release),
		httpClient:  &http.Client{Timeout: 3 * time.Second},
	}
	mu.Unlock()
	return nil
}

// Flush waits for in-flight Sentry events up to timeout.
func Flush(timeout time.Duration) {
	mu.RLock()
	c := activeClient
	mu.RUnlock()
	if c == nil {
		return
	}
	done := make(chan struct{})
	go func() {
		c.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(timeout):
	}
}

// ScrubText removes API keys, Stripe secrets, Bearer tokens, and email addresses
// before any diagnostic text is sent to Sentry.
func ScrubText(input string) string {
	scrubbed := secretPattern.ReplaceAllString(input, "[REDACTED_SECRET]")
	scrubbed = emailPattern.ReplaceAllString(scrubbed, "[REDACTED_EMAIL]")
	return scrubbed
}

func randomEventID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("%032x", time.Now().UnixNano())
	}
	return hex.EncodeToString(b[:])
}

// CapturePanic reports a recovered HTTP panic to Sentry with strict PII/secret scrubbing.
func CapturePanic(ginCtx *gin.Context, recovered any, stack []byte) {
	mu.RLock()
	c := activeClient
	mu.RUnlock()
	if c == nil {
		return
	}
	var reqID, method, route string
	if ginCtx != nil {
		reqID = ginCtx.GetString(common.RequestIdKey)
		if ginCtx.Request != nil {
			method = ginCtx.Request.Method
			route = ginCtx.FullPath()
			if route == "" {
				route = ginCtx.Request.URL.Path
			}
		}
	}
	msg := ScrubText(fmt.Sprintf("panic: %v", recovered))
	stackText := ScrubText(string(stack))
	if len(stackText) > 4096 {
		stackText = stackText[:4096]
	}
	c.sendAsync(map[string]any{
		"event_id":    randomEventID(),
		"timestamp":   time.Now().UTC().Format(time.RFC3339),
		"platform":    "go",
		"level":       "fatal",
		"logger":      "supermoli.recover",
		"environment": c.environment,
		"release":     c.release,
		"message":     msg,
		"tags": map[string]string{
			"request_id": reqID,
			"method":     method,
			"route":      ScrubText(route),
			"go_version": runtime.Version(),
		},
		"extra": map[string]any{
			"stack": stackText,
		},
	})
}

// CaptureError reports an operational backend error (e.g., payment webhook failure)
// to Sentry after scrubbing secrets and personal data.
func CaptureError(ctx context.Context, component string, err error, tags map[string]string) {
	if err == nil {
		return
	}
	mu.RLock()
	c := activeClient
	mu.RUnlock()
	if c == nil {
		return
	}
	safeTags := map[string]string{
		"component": component,
	}
	if ctx != nil {
		if reqID, ok := ctx.Value(common.RequestIdKey).(string); ok && reqID != "" {
			safeTags["request_id"] = reqID
		}
	}
	for k, v := range tags {
		lower := strings.ToLower(k)
		if strings.Contains(lower, "secret") || strings.Contains(lower, "token") || strings.Contains(lower, "key") || strings.Contains(lower, "password") || strings.Contains(lower, "email") {
			continue
		}
		safeTags[k] = ScrubText(v)
	}
	c.sendAsync(map[string]any{
		"event_id":    randomEventID(),
		"timestamp":   time.Now().UTC().Format(time.RFC3339),
		"platform":    "go",
		"level":       "error",
		"logger":      "supermoli." + component,
		"environment": c.environment,
		"release":     c.release,
		"message":     ScrubText(err.Error()),
		"tags":        safeTags,
	})
}

func (c *client) sendAsync(payload map[string]any) {
	body, err := common.Marshal(payload)
	if err != nil {
		return
	}
	c.wg.Go(func() {
		req, err := http.NewRequest(http.MethodPost, c.dsn.Endpoint, bytes.NewReader(body))
		if err != nil {
			return
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Sentry-Auth", fmt.Sprintf("Sentry sentry_version=7, sentry_key=%s, sentry_client=supermoli-go/1.0", c.dsn.PublicKey))
		resp, err := c.httpClient.Do(req)
		if err != nil {
			return
		}
		_ = resp.Body.Close()
	})
}
