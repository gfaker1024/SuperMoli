package router

import (
	"crypto/rand"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/controller"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/system_setting"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	sqlmysql "github.com/go-sql-driver/mysql"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestOnboardingDocumentPolicy(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	SetWebRouter(engine, WebAssets{BuildFS: embed.FS{}, IndexPage: []byte("<html>New API<script data-website-id='fixture-analytics'></script></html>"), ActivationIndexPage: []byte("<html>New API</html>")}, func(c *gin.Context) { c.Next() })
	for _, path := range []string{"/activate", "/activate/", "/sign-in"} {
		t.Run(path, func(t *testing.T) {
			response := httptest.NewRecorder()
			engine.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
			require.Equal(t, http.StatusOK, response.Code)
			assert.Contains(t, response.Body.String(), "New API")
			if strings.HasPrefix(path, "/activate") {
				assert.NotContains(t, response.Body.String(), "fixture-analytics")
				assert.Equal(t, "no-store", response.Header().Get("Cache-Control"))
				assert.Equal(t, "no-referrer", response.Header().Get("Referrer-Policy"))
				assert.Contains(t, response.Header().Get("Content-Security-Policy"), "connect-src 'self'")
				assert.Contains(t, response.Header().Get("Content-Security-Policy"), "frame-ancestors 'none'")
			} else {
				assert.Contains(t, response.Body.String(), "fixture-analytics")
				assert.Equal(t, "no-cache", response.Header().Get("Cache-Control"))
				assert.Empty(t, response.Header().Get("Content-Security-Policy"))
			}
		})
	}
	t.Run("missing_original_document_fails_closed", func(t *testing.T) {
		router := gin.New()
		SetWebRouter(router, WebAssets{BuildFS: embed.FS{}, IndexPage: []byte("<script data-website-id='fixture-analytics'></script>")}, func(c *gin.Context) { c.Next() })
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/activate", nil))
		assert.Equal(t, http.StatusServiceUnavailable, response.Code)
		assert.NotContains(t, response.Body.String(), "fixture-analytics")
	})
}

// Only new disposable databases are written. Ambient application DSNs are never used.
func onboardingTestDB(t *testing.T, kind string) *gorm.DB {
	t.Helper()
	config := &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)}
	var driver gorm.Dialector
	var admin *gorm.DB
	var name string
	if kind == "sqlite" {
		driver = sqlite.Open(filepath.Join(t.TempDir(), "invites.db") + "?_pragma=busy_timeout(30000)&_pragma=journal_mode(WAL)&_txlock=immediate")
	} else {
		dsn := os.Getenv("TEST_" + strings.ToUpper(kind) + "_DSN")
		if dsn == "" {
			t.Skip("owned real database fixture not configured")
		}
		require.Regexp(t, `^mvp02-[a-f0-9]{12}$`, os.Getenv("NATIVE_TEST_FIXTURE_RUN"))
		var random [12]byte
		_, err := rand.Read(random[:])
		require.NoError(t, err)
		name = "mvp03_invites_" + hex.EncodeToString(random[:])
		if kind == "mysql" {
			parsed, err := sqlmysql.ParseDSN(dsn)
			require.NoError(t, err)
			host, _, err := net.SplitHostPort(parsed.Addr)
			require.NoError(t, err)
			require.Equal(t, "tcp", parsed.Net)
			require.True(t, net.ParseIP(host).IsLoopback())
			admin, err = gorm.Open(mysql.Open(dsn), config)
			require.NoError(t, err)
			parsed.DBName = name
			// Protect idempotency even when MySQL reports matched no-op rows.
			parsed.ClientFoundRows = true
			driver = mysql.Open(parsed.FormatDSN())
		} else {
			parsed, err := url.Parse(dsn)
			require.NoError(t, err)
			require.True(t, net.ParseIP(parsed.Hostname()).IsLoopback())
			admin, err = gorm.Open(postgres.Open(dsn), config)
			require.NoError(t, err)
			parsed.Path = "/" + name
			driver = postgres.Open(parsed.String())
		}
		// Identifiers contain a fixed prefix and random lowercase hex only.
		require.NoError(t, admin.Exec("CREATE DATABASE "+name).Error)
		t.Cleanup(func() {
			assert.NoError(t, admin.Exec("DROP DATABASE "+name).Error)
			connection, err := admin.DB()
			require.NoError(t, err)
			assert.NoError(t, connection.Close())
		})
	}
	db, err := gorm.Open(driver, config)
	require.NoError(t, err)
	connection, err := db.DB()
	require.NoError(t, err)
	connection.SetMaxOpenConns(4)
	t.Cleanup(func() { assert.NoError(t, connection.Close()) })
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.UserSession{}, &model.UserAccessToken{}, &model.Option{}, &model.AuthFlow{}, &model.Token{}, &model.AuditLog{}, &model.OnboardingInvite{}, &model.OnboardingInviteEvent{}, &model.EnterpriseTrial{}))
	return db
}

func onboardingRequest(engine *gin.Engine, method, path, body, token, operation, origin string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, "https://example.invalid"+path, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Origin", origin)
	request.Header.Set("Idempotency-Key", operation)
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	response := httptest.NewRecorder()
	engine.ServeHTTP(response, request)
	return response
}

func TestOnboardingInviteManagement(t *testing.T) {
	require.NoError(t, i18n.Init())
	gin.SetMode(gin.TestMode)
	for _, kind := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(kind, func(t *testing.T) {
			db := onboardingTestDB(t, kind)
			oldDB, oldLog := model.DB, model.LOG_DB
			oldMainType, oldLogType := common.MainDatabaseType(), common.LogDatabaseType()
			oldRedis, oldSecure, oldCritical := common.RedisEnabled, common.SessionCookieSecure, common.CriticalRateLimitEnable
			oldSecret, oldTrusted := common.SessionSecret, common.SessionCookieTrustedURLs
			model.DB, model.LOG_DB = db, db
			common.SetDatabaseTypes(common.DatabaseType(kind), common.DatabaseType(kind))
			common.RedisEnabled, common.SessionCookieSecure, common.CriticalRateLimitEnable = false, true, false
			common.SessionSecret, common.SessionCookieTrustedURLs = "isolated-onboarding-session-secret", nil
			t.Cleanup(func() {
				model.DB, model.LOG_DB = oldDB, oldLog
				common.SetDatabaseTypes(oldMainType, oldLogType)
				common.RedisEnabled, common.SessionCookieSecure, common.CriticalRateLimitEnable = oldRedis, oldSecure, oldCritical
				common.SessionSecret, common.SessionCookieTrustedURLs = oldSecret, oldTrusted
			})
			admin := &model.User{Username: "invite-admin", AffCode: "admfixt1", Role: common.RoleAdminUser, Status: common.UserStatusEnabled, AuthVersion: 1}
			user := &model.User{Username: "invite-user", AffCode: "usrfixt1", Role: common.RoleCommonUser, Status: common.UserStatusEnabled, AuthVersion: 1}
			require.NoError(t, db.Create(admin).Error)
			require.NoError(t, db.Create(user).Error)
			adminSession, err := service.CreateLoginSession(admin.Id, "password", "127.0.0.1", "fixture")
			require.NoError(t, err)
			userSession, err := service.CreateLoginSession(user.Id, "password", "127.0.0.1", "fixture")
			require.NoError(t, err)
			pat := model.AccessTokenPrefix + strings.Repeat("p", 64)
			require.NoError(t, db.Create(&model.UserAccessToken{UserId: admin.Id, Name: "fixture", TokenHash: model.AccessTokenFingerprint(pat), ExpiresAt: time.Now().Add(time.Hour).Unix()}).Error)
			engine := gin.New()
			registerOnboardingInviteRoutes(engine.Group("/api"))
			path := "/api/onboarding/invites"
			origin := "https://example.invalid"
			input := `{"email":"Client@Example.invalid","source_id":"sales_a","customer_kind":"small_b","approval_ref":"SM-2026-001","expires_at":9999999999,"issuer_user_id":999}`
			operation := strings.Repeat("a", 32)
			t.Setenv("ONBOARDING_INVITES_ENABLED", "")
			assert.Equal(t, http.StatusNotFound, onboardingRequest(engine, "POST", path, input, adminSession.AccessToken, operation, origin).Code)
			t.Setenv("ONBOARDING_INVITES_ENABLED", "true")
			for _, credential := range []struct {
				token  string
				status int
			}{{"", 401}, {userSession.AccessToken, 403}, {pat, 403}, {"sk-synthetic-api-key", 401}} {
				assert.Equal(t, credential.status, onboardingRequest(engine, "POST", path, input, credential.token, operation, origin).Code)
				assert.Equal(t, credential.status, onboardingRequest(engine, "GET", path, "", credential.token, "", origin).Code)
			}
			assert.Equal(t, 403, onboardingRequest(engine, "POST", path, input, adminSession.AccessToken, operation, "https://evil.invalid").Code)
			assert.Equal(t, 403, onboardingRequest(engine, "POST", path, input, adminSession.AccessToken, operation, "null").Code)
			for _, invalid := range []struct{ body, key string }{
				{input, ""}, {input, "not-an-operation"}, {strings.ReplaceAll(input, "Client@Example.invalid", "not-mail"), operation},
				{strings.ReplaceAll(input, "sales_a", "sales a"), operation}, {strings.ReplaceAll(input, "small_b", "member"), operation},
				{strings.ReplaceAll(input, "SM-2026-001", ""), operation}, {"{", operation}, {`{"email":"` + strings.Repeat("a", 5000) + `"}`, operation},
			} {
				assert.Equal(t, 400, onboardingRequest(engine, "POST", path, invalid.body, adminSession.AccessToken, invalid.key, origin).Code)
			}
			t.Run("referral_mode_rejects_small_b_invites_at_issue", func(t *testing.T) {
				t.Setenv("ONBOARDING_REFERRAL_ENABLED", "true")
				assert.Equal(t, 400, onboardingRequest(engine, "POST", path, input, adminSession.AccessToken, fmt.Sprintf("%032x", 2001), origin).Code)
				enterprise := strings.Replace(input, `"small_b"`, `"enterprise"`, 1)
				assert.Equal(t, 201, onboardingRequest(engine, "POST", path, enterprise, adminSession.AccessToken, fmt.Sprintf("%032x", 2002), origin).Code)
			})
			t.Run("issue_uses_the_activation_email_policy", func(t *testing.T) {
				domain, alias, whitelist := common.EmailDomainRestrictionEnabled, common.EmailAliasRestrictionEnabled, common.EmailDomainWhitelist
				t.Cleanup(func() {
					common.EmailDomainRestrictionEnabled, common.EmailAliasRestrictionEnabled, common.EmailDomainWhitelist = domain, alias, whitelist
				})
				common.EmailDomainRestrictionEnabled, common.EmailAliasRestrictionEnabled = true, true
				common.EmailDomainWhitelist = []string{"example.invalid"}
				for i, email := range []string{"buyer@blocked.invalid", "buyer+alias@example.invalid", "buyer.alias@example.invalid"} {
					body := strings.Replace(input, "Client@Example.invalid", email, 1)
					assert.Equal(t, 400, onboardingRequest(engine, "POST", path, body, adminSession.AccessToken, fmt.Sprintf("%032x", 100+i), origin).Code, email)
				}
			})
			issued := onboardingRequest(engine, "POST", path, input, adminSession.AccessToken, operation, origin)
			require.Equal(t, 201, issued.Code, issued.Body.String())
			var result struct {
				Data struct {
					Invite              model.OnboardingInvite `json:"invite"`
					Code                string                 `json:"code"`
					ActivationAvailable bool                   `json:"activation_available"`
				} `json:"data"`
			}
			require.NoError(t, common.Unmarshal(issued.Body.Bytes(), &result))
			invite, secret := result.Data.Invite, result.Data.Code
			assert.Regexp(t, `^smi_[A-Za-z0-9_-]{43}$`, secret)
			assert.Equal(t, "client@example.invalid", invite.Email)
			assert.Equal(t, int64(model.OnboardingInviteLifetime), invite.ExpiresAt-invite.CreatedAt)
			assert.Equal(t, admin.Id, invite.IssuerUserId)
			assert.False(t, result.Data.ActivationAvailable)
			assert.Contains(t, issued.Header().Get("Cache-Control"), "no-store")
			var stored model.OnboardingInvite
			require.NoError(t, db.Where("public_id = ?", invite.PublicId).Take(&stored).Error)
			digest := sha256.Sum256([]byte(secret))
			assert.Equal(t, hex.EncodeToString(digest[:]), stored.TokenDigest)
			replayed := onboardingRequest(engine, "POST", path, input, adminSession.AccessToken, operation, origin)
			require.Equal(t, 200, replayed.Code)
			assert.NotContains(t, replayed.Body.String(), secret)
			for _, field := range []string{"client@example.invalid", "sales_a", "small_b", "SM-2026-001"} {
				changed := strings.ReplaceAll(strings.ToLower(input), strings.ToLower(field), "changed")
				// Use valid alternate bindings so conflict, rather than validation, is exercised.
				switch field {
				case "client@example.invalid":
					changed = strings.ReplaceAll(input, "Client@Example.invalid", "other@example.invalid")
				case "sales_a":
					changed = strings.ReplaceAll(input, field, "sales_b")
				case "small_b":
					changed = strings.ReplaceAll(input, field, "enterprise")
				case "SM-2026-001":
					changed = strings.ReplaceAll(input, field, "SM-2026-002")
				}
				assert.Equal(t, 409, onboardingRequest(engine, "POST", path, changed, adminSession.AccessToken, operation, origin).Code)
			}
			for _, endpoint := range []string{path, path + "/" + invite.PublicId} {
				response := onboardingRequest(engine, "GET", endpoint, "", adminSession.AccessToken, "", origin)
				require.Equal(t, 200, response.Code)
				assert.NotContains(t, response.Body.String(), secret)
				assert.NotContains(t, response.Body.String(), stored.TokenDigest)
			}
			assert.Equal(t, 400, onboardingRequest(engine, "GET", path+"?state=bad", "", adminSession.AccessToken, "", origin).Code)
			assert.Equal(t, 400, onboardingRequest(engine, "GET", path+"?p=-1", "", adminSession.AccessToken, "", origin).Code)
			assert.Equal(t, 404, onboardingRequest(engine, "GET", path+"/invalid-id", "", adminSession.AccessToken, "", origin).Code)
			assert.Equal(t, 404, onboardingRequest(engine, "DELETE", path+"/"+invite.PublicId, "", adminSession.AccessToken, "", origin).Code)
			var eventCount int64
			require.NoError(t, db.Model(&model.OnboardingInviteEvent{}).Where("invite_id = ?", invite.PublicId).Count(&eventCount).Error)
			assert.EqualValues(t, 1, eventCount)

			t.Run("concurrent_issue", func(t *testing.T) {
				start := make(chan struct{})
				responses := make(chan *httptest.ResponseRecorder, 2)
				var group sync.WaitGroup
				for range 2 {
					group.Go(func() {
						<-start
						responses <- onboardingRequest(engine, "POST", path, input, adminSession.AccessToken, strings.Repeat("b", 32), origin)
					})
				}
				close(start)
				group.Wait()
				close(responses)
				created := 0
				for response := range responses {
					assert.Contains(t, []int{200, 201, 503}, response.Code)
					if response.Code == 201 {
						created++
					}
				}
				assert.Equal(t, 1, created)
				assert.Equal(t, 200, onboardingRequest(engine, "POST", path, input, adminSession.AccessToken, strings.Repeat("b", 32), origin).Code)
				var count int64
				require.NoError(t, db.Model(&model.OnboardingInvite{}).Where("operation_id = ?", strings.Repeat("b", 32)).Count(&count).Error)
				assert.EqualValues(t, 1, count)
			})
			t.Run("event_failure_rolls_back_issue_and_revoke", func(t *testing.T) {
				failEvent := func(tx *gorm.DB) {
					if tx.Statement.Table == "onboarding_invite_events" {
						tx.AddError(errors.New("synthetic event write failure"))
					}
				}
				require.NoError(t, db.Callback().Create().Before("gorm:create").Register("onboarding_event_failure", failEvent))
				t.Cleanup(func() { _ = db.Callback().Create().Remove("onboarding_event_failure") })
				response := onboardingRequest(engine, "POST", path, input, adminSession.AccessToken, strings.Repeat("c", 32), origin)
				assert.Equal(t, 503, response.Code)
				assert.NotContains(t, response.Body.String(), "synthetic")
				var count int64
				require.NoError(t, db.Model(&model.OnboardingInvite{}).Where("operation_id = ?", strings.Repeat("c", 32)).Count(&count).Error)
				assert.Zero(t, count)
				assert.Equal(t, 503, onboardingRequest(engine, "POST", path+"/"+invite.PublicId+"/revoke", `{"reason_code":"security"}`, adminSession.AccessToken, "", origin).Code)
				require.NoError(t, db.Where("public_id = ?", invite.PublicId).Take(&stored).Error)
				assert.Zero(t, stored.RevokedAt)
			})
			t.Run("concurrent_enterprise_revocation_has_one_event", func(t *testing.T) {
				enterpriseInput := strings.ReplaceAll(input, "small_b", "enterprise")
				require.Equal(t, 201, onboardingRequest(engine, "POST", path, enterpriseInput, adminSession.AccessToken, strings.Repeat("e", 32), origin).Code)
				var enterprise model.OnboardingInvite
				require.NoError(t, db.Where("operation_id = ?", strings.Repeat("e", 32)).Take(&enterprise).Error)
				assert.Equal(t, "enterprise", enterprise.CustomerKind)
				start := make(chan struct{})
				responses := make(chan *httptest.ResponseRecorder, 2)
				var group sync.WaitGroup
				for _, reason := range []string{"security", "other"} {
					group.Go(func() {
						<-start
						responses <- onboardingRequest(engine, "POST", path+"/"+enterprise.PublicId+"/revoke", `{"reason_code":"`+reason+`"}`, adminSession.AccessToken, "", origin)
					})
				}
				close(start)
				group.Wait()
				close(responses)
				for response := range responses {
					assert.Equal(t, 200, response.Code)
				}
				var count int64
				require.NoError(t, db.Model(&model.OnboardingInviteEvent{}).Where("invite_id = ? AND action = ?", enterprise.PublicId, "revoked").Count(&count).Error)
				assert.EqualValues(t, 1, count)
			})
			revoked := onboardingRequest(engine, "POST", path+"/"+invite.PublicId+"/revoke", `{"reason_code":"security"}`, adminSession.AccessToken, "", origin)
			require.Equal(t, 200, revoked.Code)
			assert.Contains(t, revoked.Body.String(), `"state":"revoked"`)
			again := onboardingRequest(engine, "POST", path+"/"+invite.PublicId+"/revoke", `{"reason_code":"other"}`, adminSession.AccessToken, "", origin)
			assert.JSONEq(t, revoked.Body.String(), again.Body.String())
			require.NoError(t, db.Model(&model.OnboardingInviteEvent{}).Where("invite_id = ?", invite.PublicId).Count(&eventCount).Error)
			assert.EqualValues(t, 2, eventCount)
			require.NoError(t, db.Model(&stored).Updates(map[string]any{"used_at": time.Now().Unix(), "used_by": user.Id, "revoked_at": 0}).Error)
			assert.Equal(t, 409, onboardingRequest(engine, "POST", path+"/"+invite.PublicId+"/revoke", `{"reason_code":"security"}`, adminSession.AccessToken, "", origin).Code)
			require.NoError(t, db.Model(&stored).Updates(map[string]any{"used_at": 0, "used_by": 0, "expires_at": time.Now().Unix() - 1}).Error)
			assert.Contains(t, onboardingRequest(engine, "GET", path+"/"+invite.PublicId, "", adminSession.AccessToken, "", origin).Body.String(), `"state":"expired"`)
			t.Run("secondary_audit_outage_preserves_primary_event", func(t *testing.T) {
				model.LOG_DB = nil
				t.Cleanup(func() { model.LOG_DB = db })
				response := onboardingRequest(engine, "POST", path, input, adminSession.AccessToken, strings.Repeat("d", 32), origin)
				require.Equal(t, 201, response.Code)
				var row model.OnboardingInvite
				require.NoError(t, db.Where("operation_id = ?", strings.Repeat("d", 32)).Take(&row).Error)
				require.NoError(t, db.Model(&model.OnboardingInviteEvent{}).Where("invite_id = ?", row.PublicId).Count(&eventCount).Error)
				assert.EqualValues(t, 1, eventCount)
			})
			var audits []model.AuditLog
			require.NoError(t, db.Find(&audits).Error)
			auditJSON, err := common.Marshal(audits)
			require.NoError(t, err)
			assert.NotContains(t, string(auditJSON), secret)
			assert.NotContains(t, string(auditJSON), stored.TokenDigest)
			assert.NotContains(t, string(auditJSON), adminSession.AccessToken)
			var users int64
			require.NoError(t, db.Model(&model.User{}).Count(&users).Error)
			assert.EqualValues(t, 2, users)
			require.NoError(t, db.Model(&model.UserSession{}).Where("sid = ?", adminSession.Session.SID).Update("expires_at", time.Now().Unix()-1).Error)
			assert.Equal(t, 401, onboardingRequest(engine, "GET", path, "", adminSession.AccessToken, "", origin).Code)
			revokedSession, err := service.CreateLoginSession(admin.Id, "password", "127.0.0.1", "revocation-fixture")
			require.NoError(t, err)
			_, err = model.RevokeUserSession(admin.Id, revokedSession.Session.SID, "fixture")
			require.NoError(t, err)
			assert.Equal(t, 401, onboardingRequest(engine, "GET", path, "", revokedSession.AccessToken, "", origin).Code)
		})
	}
}

func TestOnboardingRoutesRegisterWithNativeAPI(t *testing.T) {
	gin.SetMode(gin.TestMode)
	require.NotPanics(t, func() { SetApiRouter(gin.New()) })
}

// The native assertion primitive also backs durable mail throttling. MySQL's
// found-rows option must never turn a repeated assertion into a second claim.
func TestOnboardingAssertionReplay(t *testing.T) {
	for _, kind := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(kind, func(t *testing.T) {
			db := onboardingTestDB(t, kind)
			previous := model.DB
			model.DB = db
			t.Cleanup(func() { model.DB = previous })
			deadline := time.Now().Add(time.Hour)
			require.NoError(t, model.ClaimExternalAuthAssertion("onboarding_fixture", "same-assertion", deadline))
			require.ErrorIs(t, model.ClaimExternalAuthAssertion("onboarding_fixture", "same-assertion", deadline), model.ErrAuthFlowConsumed)
			require.NoError(t, model.ReserveOnboardingMail("throttle@example.invalid", time.Now()))
			require.ErrorIs(t, model.ReserveOnboardingMail("throttle@example.invalid", time.Now()), model.ErrOnboardingRateLimit)
			// Fixed time windows, no sleeps: five distinct minutes fit, the sixth
			// is rejected, and the next hour grants a fresh window on every DB.
			hour := time.Now().UTC().Truncate(time.Hour).Add(time.Hour)
			for minute := range 5 {
				require.NoError(t, model.ReserveOnboardingMail("hour-limit@example.invalid", hour.Add(time.Duration(minute)*time.Minute)))
			}
			require.ErrorIs(t, model.ReserveOnboardingMail("hour-limit@example.invalid", hour.Add(5*time.Minute)), model.ErrOnboardingRateLimit)
			require.NoError(t, model.ReserveOnboardingMail("hour-limit@example.invalid", hour.Add(time.Hour)))
			require.ErrorIs(t, model.ReserveOnboardingMail("hour-limit@example.invalid", hour.Add(time.Hour+30*time.Second)), model.ErrOnboardingRateLimit)
		})
	}
}

func TestReusableReferralRegistration(t *testing.T) {
	require.NoError(t, i18n.Init())
	gin.SetMode(gin.TestMode)
	for _, kind := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(kind, func(t *testing.T) {
			db := onboardingTestDB(t, kind)
			require.NoError(t, db.AutoMigrate(&model.ReferralChannel{}, &model.ReferralRegistration{}, &model.ReferralSettlement{}, &model.TwoFA{}, &model.PasskeyCredential{}))
			oldDB := model.DB
			oldMain, oldLogType := common.MainDatabaseType(), common.LogDatabaseType()
			common.SetDatabaseTypes(common.DatabaseType(kind), common.DatabaseType(kind))
			model.DB = db
			t.Cleanup(func() { model.DB = oldDB; common.SetDatabaseTypes(oldMain, oldLogType) })
			t.Setenv("ONBOARDING_REFERRAL_ENABLED", "true")
			t.Setenv("ACCOUNT_PASSWORD_HASH_ALGORITHM", "argon2id")
			channel := model.User{Username: "referrer", Email: "referrer@example.invalid", AffCode: "legacy_code_", Role: common.RoleCommonUser, Status: common.UserStatusEnabled}
			require.NoError(t, db.Create(&channel).Error)
			delivery, err := model.IssueOnboardingEmail(channel.AffCode, "first@example.invalid")
			require.NoError(t, err)
			require.Nil(t, delivery, "unapproved account codes cannot grant admission")
			oldLog, oldSecret, oldRedis := model.LOG_DB, common.SessionSecret, common.RedisEnabled
			model.LOG_DB, common.SessionSecret, common.RedisEnabled = db, "referral-test-secret", false
			t.Cleanup(func() { model.LOG_DB, common.SessionSecret, common.RedisEnabled = oldLog, oldSecret, oldRedis })
			hash, err := common.Password2Hash("Referral root test password 25!")
			require.NoError(t, err)
			root := model.User{Password: hash, Username: "ref-root", AffCode: "ref-root", Role: common.RoleRootUser, Status: common.UserStatusEnabled, AuthVersion: 1}
			require.NoError(t, db.Create(&root).Error)
			admin := model.User{Username: "ref-admin", AffCode: "ref-admin", Role: common.RoleAdminUser, Status: common.UserStatusEnabled, AuthVersion: 1}
			require.NoError(t, db.Create(&admin).Error)
			rootSession, err := service.CreateLoginSession(root.Id, "password", "127.0.0.1", "fixture")
			require.NoError(t, err)
			identity, _, err := service.ParseDashboardAccessToken(rootSession.AccessToken)
			require.NoError(t, err)
			adminSession, err := service.CreateLoginSession(admin.Id, "password", "127.0.0.1", "fixture")
			require.NoError(t, err)
			engine := gin.New()
			registerOnboardingInviteRoutes(engine.Group("/api"))
			body := fmt.Sprintf(`{"user_id":%d,"action":"grant_referral"}`, channel.Id)
			assert.Equal(t, 403, onboardingRequest(engine, "POST", "/api/referrals/permission", body, adminSession.AccessToken, "", "https://example.invalid").Code)
			assert.Equal(t, 403, onboardingRequest(engine, "POST", "/api/referrals/permission", body, rootSession.AccessToken, "", "https://example.invalid").Code)
			binding, err := service.BindVerificationOperation(service.VerificationOperation{Scope: service.VerificationScopeAdminUserManage, Context: []byte(body)})
			require.NoError(t, err)
			proof, _, err := service.IssueSecurityProof(identity, "password", binding)
			require.NoError(t, err)
			request := httptest.NewRequest("POST", "https://example.invalid/api/referrals/permission", strings.NewReader(body))
			request.Header.Set("Content-Type", "application/json")
			request.Header.Set("Origin", "https://example.invalid")
			request.Header.Set("Authorization", "Bearer "+rootSession.AccessToken)
			request.Header.Set("X-Security-Proof", proof)
			for _, wrongBody := range []string{fmt.Sprintf(`{"user_id":%d,"action":"revoke_referral"}`, channel.Id), fmt.Sprintf(`{"user_id":%d,"action":"grant_referral"}`, admin.Id)} {
				wrong := request.Clone(request.Context())
				wrong.Body = io.NopCloser(strings.NewReader(wrongBody))
				denied := httptest.NewRecorder()
				engine.ServeHTTP(denied, wrong)
				assert.Equal(t, 403, denied.Code, "proof must bind both target and action")
			}
			response := httptest.NewRecorder()
			engine.ServeHTTP(response, request)
			require.Equal(t, 200, response.Code, response.Body.String())
			replay := httptest.NewRecorder()
			repeated := request.Clone(request.Context())
			repeated.Body = io.NopCloser(strings.NewReader(body))
			engine.ServeHTTP(replay, repeated)
			assert.Equal(t, 403, replay.Code)

			require.NoError(t, db.First(&channel, channel.Id).Error)
			assert.Regexp(t, `^[A-Za-z0-9]{12}$`, channel.AffCode)
			issuedCode := channel.AffCode
			require.NoError(t, model.SetReferralChannel(identity, channel.Id, true))
			require.NoError(t, db.First(&channel, channel.Id).Error)
			assert.Equal(t, issuedCode, channel.AffCode, "regranting a current code does not rotate it")
			rateBody := fmt.Sprintf(`{"user_id":%d,"action":"set_referral_rate","rebate_bps":350}`, channel.Id)
			rateBinding, err := service.BindVerificationOperation(service.VerificationOperation{Scope: service.VerificationScopeAdminUserManage, Context: []byte(rateBody)})
			require.NoError(t, err)
			rateProof, _, err := service.IssueSecurityProof(identity, "password", rateBinding)
			require.NoError(t, err)
			for _, amount := range []int{400, 350} {
				request := httptest.NewRequest("POST", "https://example.invalid/api/referrals/permission", strings.NewReader(fmt.Sprintf(`{"user_id":%d,"action":"set_referral_rate","rebate_bps":%d}`, channel.Id, amount)))
				request.Header.Set("Content-Type", "application/json")
				request.Header.Set("Origin", "https://example.invalid")
				request.Header.Set("Authorization", "Bearer "+rootSession.AccessToken)
				request.Header.Set("X-Security-Proof", rateProof)
				response := httptest.NewRecorder()
				engine.ServeHTTP(response, request)
				if amount == 350 {
					assert.Equal(t, 200, response.Code, response.Body.String())
				} else {
					assert.Equal(t, 403, response.Code)
				}
			}
			for _, context := range []string{fmt.Sprintf(`{"user_id":%d,"action":"set_referral_rate","rebate_bps":10001}`, channel.Id), fmt.Sprintf(`{"user_id":%d,"action":"grant_referral","unrecognized":1}`, channel.Id)} {
				_, err := service.BindVerificationOperation(service.VerificationOperation{Scope: service.VerificationScopeAdminUserManage, Context: []byte(context)})
				require.Error(t, err)
			}
			grant, err := model.GetReferralChannel(channel.Id)
			require.NoError(t, err)
			assert.Equal(t, 350, grant.RebateBps)
			assert.True(t, grant.Enabled)
			for i, email := range []string{"first@example.invalid", "second@example.invalid"} {
				delivery, err = model.IssueOnboardingEmail(channel.AffCode, email)
				require.NoError(t, err)
				require.NotNil(t, delivery)
				input := model.OnboardingRegistration{Email: email, Username: fmt.Sprintf("referred-%d", i), Password: "A new referred customer password 25!"}
				result, err := model.RegisterOnboardingUserWithProof(delivery.Token, input)
				require.NoError(t, err)
				var user model.User
				require.NoError(t, db.First(&user, result.UserID).Error)
				assert.Equal(t, channel.Id, user.InviterId)
				assert.Zero(t, user.Quota)
				newcomer, err := model.GetReferralChannel(user.Id)
				require.NoError(t, err)
				assert.False(t, newcomer.Enabled)
				user.InviterId = root.Id
				require.NoError(t, user.Update(false))
				var unchanged model.User
				require.NoError(t, db.First(&unchanged, user.Id).Error)
				assert.Equal(t, channel.Id, unchanged.InviterId)
				var receipt model.ReferralRegistration
				require.NoError(t, db.Where("user_id = ?", user.Id).Take(&receipt).Error)
				assert.Equal(t, channel.Id, receipt.InviterId)
				assert.Equal(t, channel.AffCode, receipt.ReferralCode)
				_, err = model.RegisterOnboardingUserWithProof(delivery.Token, input)
				require.Error(t, err)
			}

			// A legacy code is replaced without rewriting existing commercial attribution.
			legacyCode := strings.Repeat("d", 32)
			require.NoError(t, db.Model(&channel).Update("aff_code", legacyCode).Error)
			legacyPayload, err := common.Marshal(map[string]any{"email": "legacy@example.invalid", "referral_code": legacyCode, "inviter_id": channel.Id})
			require.NoError(t, err)
			legacyProof, _, err := model.CreateAuthFlow(model.AuthFlowCreate{Purpose: model.OnboardingSignup, Provider: "supermoli", Intent: "verify", Payload: string(legacyPayload), ExpiresAt: time.Now().Add(10 * time.Minute)})
			require.NoError(t, err)
			require.NoError(t, model.SetReferralChannel(identity, channel.Id, true))
			require.NoError(t, db.First(&channel, channel.Id).Error)
			assert.Regexp(t, `^[A-Za-z0-9]{12}$`, channel.AffCode)
			assert.NotEqual(t, legacyCode, channel.AffCode)
			_, err = model.RegisterOnboardingUserWithProof(legacyProof, model.OnboardingRegistration{Email: "legacy@example.invalid", Username: "legacy-rejected", Password: "Legacy signup password 25!"})
			require.Error(t, err)
			var historical []model.ReferralRegistration
			require.NoError(t, db.Where("inviter_id = ?", channel.Id).Find(&historical).Error)
			require.Len(t, historical, 2)
			for _, row := range historical {
				assert.Equal(t, issuedCode, row.ReferralCode)
				var referred model.User
				require.NoError(t, db.First(&referred, row.UserId).Error)
				assert.Equal(t, channel.Id, referred.InviterId)
			}
			unchangedGrant, err := model.GetReferralChannel(channel.Id)
			require.NoError(t, err)
			assert.Equal(t, 350, unchangedGrant.RebateBps)
			assert.True(t, unchangedGrant.Enabled)
			occupied := model.User{Username: "occupied-code", AffCode: strings.Repeat("0", 12), Status: common.UserStatusEnabled}
			require.NoError(t, db.Create(&occupied).Error)
			require.NoError(t, db.Model(&channel).Update("aff_code", legacyCode).Error)
			func() {
				oldReader := rand.Reader
				rand.Reader = strings.NewReader(strings.Repeat("\x00", 12) + strings.Repeat("\x01", 12))
				defer func() { rand.Reader = oldReader }()
				require.NoError(t, model.SetReferralChannel(identity, channel.Id, true))
			}()
			require.NoError(t, db.First(&channel, channel.Id).Error)
			assert.Equal(t, strings.Repeat("1", 12), channel.AffCode, "an existing candidate is skipped")
			currentCode := channel.AffCode
			require.NoError(t, db.Model(&channel).Update("aff_code", legacyCode).Error)
			func() {
				oldReader := rand.Reader
				rand.Reader = strings.NewReader(strings.Repeat("\x00", 60))
				defer func() { rand.Reader = oldReader }()
				require.Error(t, model.SetReferralChannel(identity, channel.Id, true), "allocation is bounded when all candidates exist")
			}()
			var afterFailure model.User
			require.NoError(t, db.First(&afterFailure, channel.Id).Error)
			assert.Equal(t, legacyCode, afterFailure.AffCode, "failed rotation does not partially change the code")
			require.NoError(t, db.Model(&channel).Update("aff_code", currentCode).Error)
			require.NoError(t, db.First(&channel, channel.Id).Error)
			unapproved := model.User{Username: "not-a-channel", AffCode: "NoGrant12345", Status: common.UserStatusEnabled}
			require.NoError(t, db.Create(&unapproved).Error)

			// Exercise the existing email handler without sending any valid-code mail.
			public := gin.New()
			public.POST("/email", controller.RequestOnboardingEmail)
			for _, invalid := range []string{"", "Bad", strings.Repeat("Z", 12), legacyCode, unapproved.AffCode} {
				payload, err := common.Marshal(map[string]string{"code": invalid, "email": "fix-code@example.invalid"})
				require.NoError(t, err)
				response := onboardingRequest(public, "POST", "/email", string(payload), "", "", "https://example.invalid")
				assert.Equal(t, 400, response.Code)
				assert.Contains(t, response.Body.String(), `"code":"ONBOARDING_REFERRAL_INVALID"`)
			}
			require.NoError(t, db.Model(&model.ReferralChannel{}).Where("user_id = ?", channel.Id).Update("enabled", false).Error)
			payload, err := common.Marshal(map[string]string{"code": channel.AffCode, "email": "fix-code@example.invalid"})
			require.NoError(t, err)
			response = onboardingRequest(public, "POST", "/email", string(payload), "", "", "https://example.invalid")
			assert.Equal(t, 400, response.Code)
			assert.Contains(t, response.Body.String(), `"code":"ONBOARDING_REFERRAL_INVALID"`)
			require.NoError(t, db.Model(&model.ReferralChannel{}).Where("user_id = ?", channel.Id).Update("enabled", true).Error)
			require.NoError(t, db.Model(&channel).Update("status", common.UserStatusDisabled).Error)
			response = onboardingRequest(public, "POST", "/email", string(payload), "", "", "https://example.invalid")
			assert.Equal(t, 400, response.Code)
			assert.Contains(t, response.Body.String(), `"code":"ONBOARDING_REFERRAL_INVALID"`)
			require.NoError(t, db.Model(&channel).Update("status", common.UserStatusEnabled).Error)
			require.NoError(t, db.Callback().Query().Before("gorm:query").Register("referral_lookup_unavailable", func(tx *gorm.DB) {
				if tx.Statement.Table == "users" {
					tx.AddError(errors.New("fixture lookup unavailable"))
				}
			}))
			response = onboardingRequest(public, "POST", "/email", string(payload), "", "", "https://example.invalid")
			assert.Equal(t, 503, response.Code)
			assert.NotContains(t, response.Body.String(), "ONBOARDING_REFERRAL_INVALID")
			require.NoError(t, db.Callback().Query().Remove("referral_lookup_unavailable"))
			assert.NoError(t, model.ReserveOnboardingMail("fix-code@example.invalid", time.Now()), "invalid codes must not consume the email send slot")
			corrected, err := model.IssueOnboardingEmail(channel.AffCode, "fix-code@example.invalid")
			require.NoError(t, err)
			require.NotNil(t, corrected)
			duplicate := model.User{Username: "duplicate-code", AffCode: channel.AffCode}
			assert.Error(t, db.Create(&duplicate).Error, "native unique index still prevents code reuse")

			blocked, err := model.IssueOnboardingEmail(channel.AffCode, "rollback@example.invalid")
			require.NoError(t, err)
			require.NotNil(t, blocked)
			require.NoError(t, db.Callback().Create().Before("gorm:create").Register("referral_failure", func(tx *gorm.DB) {
				if tx.Statement.Table == "referral_registrations" {
					tx.AddError(errors.New("injected attribution failure"))
				}
			}))
			failedInput := model.OnboardingRegistration{Email: blocked.Email, Username: "rolled-back", Password: "A new referred customer password 25!"}
			_, err = model.RegisterOnboardingUserWithProof(blocked.Token, failedInput)
			require.Error(t, err)
			var rolledBack int64
			require.NoError(t, db.Model(&model.User{}).Where("username = ?", failedInput.Username).Count(&rolledBack).Error)
			assert.Zero(t, rolledBack)
			require.NoError(t, db.Callback().Create().Remove("referral_failure"))
			// The proof was not consumed by a rolled-back attribution write.
			// Expiry and revocation are still rechecked on a later attempt.
			require.NoError(t, db.Model(&model.AuthFlow{}).Where("id = ?", blocked.FlowID).Update("expires_at", time.Now().Add(-time.Second)).Error)
			_, err = model.RegisterOnboardingUserWithProof(blocked.Token, failedInput)
			require.Error(t, err)

			disabledProof, err := model.IssueOnboardingEmail(channel.AffCode, "disabled@example.invalid")
			require.NoError(t, err)
			require.NotNil(t, disabledProof)
			require.NoError(t, db.Model(&channel).Update("status", common.UserStatusDisabled).Error)
			_, err = model.RegisterOnboardingUserWithProof(disabledProof.Token, model.OnboardingRegistration{Email: disabledProof.Email, Username: "disabled-channel", Password: "A new referred customer password 25!"})
			require.Error(t, err)
			require.NoError(t, db.Model(&channel).Update("status", common.UserStatusEnabled).Error)
			pending, err := model.IssueOnboardingEmail(channel.AffCode, "revoked@example.invalid")
			require.NoError(t, err)
			require.NotNil(t, pending)
			require.NoError(t, model.SetReferralChannel(identity, channel.Id, false))
			_, err = model.RegisterOnboardingUserWithProof(pending.Token, model.OnboardingRegistration{Email: pending.Email, Username: "revoked", Password: "A new referred customer password 25!"})
			require.Error(t, err)
			var count int64
			require.NoError(t, db.Model(&model.ReferralRegistration{}).Count(&count).Error)
			assert.EqualValues(t, 2, count)

			require.NoError(t, model.SetReferralChannel(identity, channel.Id, true))
			raceProof, err := model.IssueOnboardingEmail(channel.AffCode, "concurrent@example.invalid")
			require.NoError(t, err)
			require.NotNil(t, raceProof)
			start := make(chan struct{})
			signupResult, revokeResult := make(chan error, 1), make(chan error, 1)
			var workers sync.WaitGroup
			workers.Go(func() {
				<-start
				_, err := model.RegisterOnboardingUserWithProof(raceProof.Token, model.OnboardingRegistration{Email: raceProof.Email, Username: "concurrent-ref", Password: "A new referred customer password 25!"})
				signupResult <- err
			})
			workers.Go(func() { <-start; revokeResult <- model.SetReferralChannel(identity, channel.Id, false) })
			close(start)
			workers.Wait()
			require.NoError(t, <-revokeResult)
			expectedRecords := int64(2)
			if <-signupResult == nil {
				expectedRecords++
			}
			_, err = model.RegisterOnboardingUserWithProof(raceProof.Token, model.OnboardingRegistration{Email: raceProof.Email, Username: "late-ref", Password: "A new referred customer password 25!"})
			require.Error(t, err, "no signup can succeed after revocation commits")
			require.NoError(t, db.Unscoped().Delete(&channel).Error)
			require.NoError(t, db.Model(&model.ReferralRegistration{}).Count(&count).Error)
			assert.EqualValues(t, expectedRecords, count, "history survives channel deletion")
		})
	}
}

func TestReferralOverviewPrivacy(t *testing.T) {
	require.NoError(t, i18n.Init())
	gin.SetMode(gin.TestMode)
	for _, kind := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(kind, func(t *testing.T) {
			db := onboardingTestDB(t, kind)
			require.NoError(t, db.AutoMigrate(&model.ReferralChannel{}, &model.ReferralRegistration{}, &model.ReferralSettlement{}))
			oldDB, oldLog := model.DB, model.LOG_DB
			oldMain, oldLogType := common.MainDatabaseType(), common.LogDatabaseType()
			oldSecret, oldRedis, oldMemory := common.SessionSecret, common.RedisEnabled, common.MemoryCacheEnabled
			model.DB, model.LOG_DB = db, db
			common.SetDatabaseTypes(common.DatabaseType(kind), common.DatabaseType(kind))
			common.SessionSecret, common.RedisEnabled, common.MemoryCacheEnabled = "referral-overview-fixture", false, false
			t.Cleanup(func() {
				model.DB, model.LOG_DB = oldDB, oldLog
				common.SetDatabaseTypes(oldMain, oldLogType)
				common.SessionSecret, common.RedisEnabled, common.MemoryCacheEnabled = oldSecret, oldRedis, oldMemory
			})
			t.Setenv("ONBOARDING_REFERRAL_ENABLED", "true")
			channel := model.User{Username: "overview-channel", AffCode: "Overview1234", Role: common.RoleCommonUser, Status: common.UserStatusEnabled, AuthVersion: 1}
			other := model.User{Username: "other-channel", AffCode: "OtherCode123", Role: common.RoleCommonUser, Status: common.UserStatusEnabled, AuthVersion: 1}
			root := model.User{Username: "overview-root", AffCode: "OverviewRoot", Role: common.RoleRootUser, Status: common.UserStatusEnabled, AuthVersion: 1}
			for _, user := range []*model.User{&channel, &other, &root} {
				require.NoError(t, db.Create(user).Error)
			}
			require.NoError(t, db.Create(&model.ReferralChannel{UserId: channel.Id, Enabled: true, RebateBps: 1000}).Error)
			cases := []struct {
				email, masked string
				deleted       bool
			}{
				{"123456@qq.com", "1***@q***.com", false},
				{"a@b.co", "a***@b***.co", false},
				{"张三@例子.公司", "张***@例***.公司", false},
				{"x@service.example.com", "x***@s***.com", false},
				{"broken-email", "", false},
				{"a***@b***.com", "", false},
				{"bad@ex_ample.com", "", false},
				{"bad@-example.com", "", false},
				{"bad@example..com", "", false},
				{"", "", false},
				{"deleted@private.invalid", "", true},
			}
			customerIDs := make([]int, len(cases))
			for index, tc := range cases {
				customer := model.User{Username: fmt.Sprintf("private-customer-%d", index), Email: tc.email, AffCode: fmt.Sprintf("customer%d", index), Status: common.UserStatusEnabled}
				require.NoError(t, db.Create(&customer).Error)
				customerIDs[index] = customer.Id
				require.NoError(t, db.Create(&model.ReferralRegistration{UserId: customer.Id, InviterId: channel.Id, ReferralCode: channel.AffCode, CreatedAt: int64(100 + index)}).Error)
				if tc.deleted {
					require.NoError(t, db.Delete(&customer).Error)
				}
			}
			for _, receipt := range []model.ReferralSettlement{
				{Reference: "first", Kind: "earn", InviterId: channel.Id, UserId: customerIDs[0], Quota: 1500},
				{Reference: "second", Kind: "earn", InviterId: channel.Id, UserId: customerIDs[0], Quota: 2500},
				{Reference: "transfer", Kind: "transfer", InviterId: channel.Id, UserId: channel.Id, Quota: 3000},
				{Reference: "unrelated", Kind: "earn", InviterId: other.Id, UserId: customerIDs[0], Quota: 99999},
			} {
				require.NoError(t, db.Create(&receipt).Error)
			}
			channelSession, err := service.CreateLoginSession(channel.Id, "password", "127.0.0.1", "privacy-fixture")
			require.NoError(t, err)
			otherSession, err := service.CreateLoginSession(other.Id, "password", "127.0.0.1", "privacy-fixture")
			require.NoError(t, err)
			rootSession, err := service.CreateLoginSession(root.Id, "password", "127.0.0.1", "privacy-fixture")
			require.NoError(t, err)
			engine := gin.New()
			registerOnboardingInviteRoutes(engine.Group("/api"))
			for index, tc := range cases {
				response := onboardingRequest(engine, "GET", fmt.Sprintf("/api/referrals/self?p=%d&page_size=1", len(cases)-index), "", channelSession.AccessToken, "", "")
				require.Equal(t, http.StatusOK, response.Code, response.Body.String())
				var body struct {
					Data struct {
						Items []map[string]any `json:"items"`
						Total int              `json:"total"`
					} `json:"data"`
				}
				require.NoError(t, common.Unmarshal(response.Body.Bytes(), &body))
				require.Len(t, body.Data.Items, 1)
				item := body.Data.Items[0]
				assert.Equal(t, tc.masked, item["masked_email"], tc.email)
				expected := float64(0)
				if index == 0 {
					expected = 4000
				}
				assert.Equal(t, expected, item["earned_quota"], "all earned receipts must count regardless of pagination or current rate")
				assert.Equal(t, len(cases), body.Data.Total)
				for _, field := range []string{"user_id", "inviter_id", "username", "email", "referral_code"} {
					assert.NotContains(t, item, field)
				}
				assert.NotContains(t, response.Body.String(), "private-customer-")
				assert.NotContains(t, response.Body.String(), "123456@qq.com")
			}
			response := onboardingRequest(engine, "GET", "/api/referrals/self", "", channelSession.AccessToken, "", "")
			var body struct {
				Data struct {
					Settlements []map[string]any `json:"settlements"`
				} `json:"data"`
			}
			require.NoError(t, common.Unmarshal(response.Body.Bytes(), &body))
			require.Len(t, body.Data.Settlements, 3)
			for _, item := range body.Data.Settlements {
				assert.NotContains(t, item, "user_id")
				assert.NotContains(t, item, "inviter_id")
				if item["kind"] == "earn" {
					assert.Equal(t, "1***@q***.com", item["masked_email"])
				} else {
					assert.Empty(t, item["masked_email"])
				}
			}
			response = onboardingRequest(engine, "GET", "/api/referrals/self", "", otherSession.AccessToken, "", "")
			assert.NotContains(t, response.Body.String(), "1***@q***.com", "an unrelated settlement must not expose a customer without direct attribution")
			assert.Equal(t, http.StatusForbidden, onboardingRequest(engine, "GET", fmt.Sprintf("/api/referrals/users/%d", channel.Id), "", otherSession.AccessToken, "", "").Code)
			response = onboardingRequest(engine, "GET", fmt.Sprintf("/api/referrals/users/%d", channel.Id), "", rootSession.AccessToken, "", "")
			assert.Equal(t, http.StatusOK, response.Code)
			assert.Contains(t, response.Body.String(), `"user_id":`)
			require.NoError(t, db.Callback().Query().Before("gorm:query").Register("privacy_query_failure", func(tx *gorm.DB) {
				if tx.Statement.Table == "referral_registrations" {
					tx.AddError(errors.New("privacy fixture database unavailable"))
				}
			}))
			assert.Equal(t, http.StatusServiceUnavailable, onboardingRequest(engine, "GET", "/api/referrals/self", "", channelSession.AccessToken, "", "").Code)
			require.NoError(t, db.Callback().Query().Remove("privacy_query_failure"))
		})
	}
}

func TestOnboardingVerifiedSignup(t *testing.T) {
	require.NoError(t, i18n.Init())
	for _, kind := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(kind, func(t *testing.T) {
			db := onboardingTestDB(t, kind)
			oldDB, oldLog := model.DB, model.LOG_DB
			oldMain, oldLogType := common.MainDatabaseType(), common.LogDatabaseType()
			oldRedis := common.RedisEnabled
			oldSecret := common.SessionSecret
			model.DB, model.LOG_DB = db, db
			common.SetDatabaseTypes(common.DatabaseType(kind), common.DatabaseType(kind))
			common.RedisEnabled = false
			common.SessionSecret = "isolated-verified-signup-secret"
			t.Cleanup(func() {
				model.DB, model.LOG_DB = oldDB, oldLog
				common.SetDatabaseTypes(oldMain, oldLogType)
				common.RedisEnabled = oldRedis
				common.SessionSecret = oldSecret
			})
			oldSecure, oldURLs := common.SessionCookieSecure, common.SessionCookieTrustedURLs
			oldAddress := system_setting.ServerAddress
			oldServer, oldPort, oldFrom := common.SMTPServer, common.SMTPPort, common.SMTPFrom
			oldSSL, oldStartTLS, oldInsecure := common.SMTPSSLEnabled, common.SMTPStartTLSEnabled, common.SMTPInsecureSkipVerify
			oldCritical := common.CriticalRateLimitEnable
			common.SessionCookieSecure = true
			common.SessionCookieTrustedURLs = []string{"https://example.invalid"}
			system_setting.ServerAddress = "https://example.invalid"
			common.SMTPServer = "smtp.example.invalid"
			common.SMTPPort = 465
			common.SMTPFrom = "sender@example.invalid"
			common.SMTPSSLEnabled = true
			common.SMTPInsecureSkipVerify = false
			common.CriticalRateLimitEnable = false
			t.Cleanup(func() {
				common.SessionCookieSecure = oldSecure
				common.SessionCookieTrustedURLs = oldURLs
				system_setting.ServerAddress = oldAddress
				common.SMTPServer, common.SMTPPort, common.SMTPFrom = oldServer, oldPort, oldFrom
				common.SMTPSSLEnabled, common.SMTPStartTLSEnabled, common.SMTPInsecureSkipVerify = oldSSL, oldStartTLS, oldInsecure
				common.CriticalRateLimitEnable = oldCritical
			})
			oldQuota, oldDefault := common.QuotaForNewUser, constant.GenerateDefaultToken
			common.QuotaForNewUser = 31
			constant.GenerateDefaultToken = true
			t.Cleanup(func() { common.QuotaForNewUser = oldQuota; constant.GenerateDefaultToken = oldDefault })
			oldRegister, oldPassword := common.RegisterEnabled, common.PasswordRegisterEnabled
			common.RegisterEnabled = true
			common.PasswordRegisterEnabled = true
			t.Cleanup(func() { common.RegisterEnabled = oldRegister; common.PasswordRegisterEnabled = oldPassword })
			t.Setenv("ONBOARDING_INVITE_ONLY", "")
			t.Setenv("ONBOARDING_SIGNUP_ENABLED", "")
			t.Setenv("ACCOUNT_PASSWORD_HASH_ALGORITHM", "argon2id")
			engine := gin.New()
			registerOnboardingInviteRoutes(engine.Group("/api"))
			engine.POST("/api/user/register", controller.Register)
			origin := "https://example.invalid"
			complete := "/api/onboarding/signup/complete"
			assert.Equal(t, 503, onboardingRequest(engine, "POST", complete, `{}`, "", "", origin).Code)
			blocked := onboardingRequest(engine, "POST", "/api/user/register", `{"username":"bypass","password":"A new safe phrase 24!","aff_code":"smi_not_an_invite"}`, "", "", origin)
			assert.Contains(t, blocked.Body.String(), `"success":false`)
			for _, mode := range []string{"true", "mistyped"} {
				t.Setenv("ONBOARDING_INVITE_ONLY", mode)
				assert.False(t, common.PublicRegistrationAllowed())
			}
			t.Setenv("ONBOARDING_INVITE_ONLY", "true")
			t.Setenv("ONBOARDING_SIGNUP_ENABLED", "true")
			assert.True(t, service.OnboardingSignupAvailable())
			assert.Equal(t, 403, onboardingRequest(engine, "POST", complete, `{}`, "", "", "https://evil.invalid").Code)
			common.SMTPInsecureSkipVerify = true
			assert.False(t, service.OnboardingSignupAvailable())
			common.SMTPInsecureSkipVerify = false
			var counter int
			issue := func(email string) (*model.OnboardingInvite, *model.OnboardingEmailDelivery) {
				counter++
				invite, code, err := model.IssueOnboardingInvite(1, fmt.Sprintf("%032x", counter), email, "sales_fixture", "small_b", "APP-TEST-01", time.Now().Unix())
				require.NoError(t, err)
				wrong, err := model.IssueOnboardingEmail(code, "wrong@example.invalid")
				require.NoError(t, err)
				assert.Nil(t, wrong)
				delivery, err := model.IssueOnboardingEmail(code, email)
				require.NoError(t, err)
				require.NotNil(t, delivery)
				var flow model.AuthFlow
				require.NoError(t, db.First(&flow, delivery.FlowID).Error)
				assert.NotContains(t, flow.Payload, code)
				assert.NotContains(t, flow.Payload, delivery.Token)
				assert.NotEqual(t, delivery.Token, flow.TokenHash)
				return invite, delivery
			}
			submit := func(proof, email, username, password string) *httptest.ResponseRecorder {
				data, err := common.Marshal(map[string]any{"proof": proof, "email": email, "username": username, "password": password, "source_id": "tampered", "role": 100, "quota": 9999999})
				require.NoError(t, err)
				return onboardingRequest(engine, "POST", complete, string(data), "", "", origin)
			}
			t.Run("success_zero_funds_no_key_or_session", func(t *testing.T) {
				invite, delivery := issue("customer@example.invalid")
				password := "My customer chosen phrase 25!"
				response := submit(delivery.Token, delivery.Email, "customer", password)
				require.Equal(t, 201, response.Code, response.Body.String())
				assert.Empty(t, response.Header().Values("Set-Cookie"))
				assert.NotContains(t, response.Body.String(), delivery.Token)
				assert.NotContains(t, response.Body.String(), password)
				assert.NotContains(t, response.Body.String(), "access_token")
				var user model.User
				require.NoError(t, db.Where("username = ?", "customer").Take(&user).Error)
				assert.Equal(t, common.RoleCommonUser, user.Role)
				assert.Equal(t, 0, user.Quota)
				assert.Equal(t, 0, user.InviterId)
				assert.True(t, common.ValidatePasswordAndHash(password, user.Password))
				assert.True(t, strings.HasPrefix(user.Password, "$argon2id$"))
				for _, record := range []any{&model.UserSession{}, &model.Token{}} {
					var count int64
					require.NoError(t, db.Model(record).Where("user_id = ?", user.Id).Count(&count).Error)
					assert.Zero(t, count)
				}
				require.NoError(t, db.Where("public_id = ?", invite.PublicId).Take(invite).Error)
				assert.Equal(t, user.Id, invite.UsedBy)
				assert.Equal(t, "sales_fixture", invite.SourceId)
				require.Equal(t, 400, submit(delivery.Token, delivery.Email, "retry_customer", password).Code)
				serviceUser := model.User{Username: "customer", Password: password}
				require.NoError(t, serviceUser.ValidateAndFill())
			})
			for _, condition := range []string{"wrong_email", "expired_proof", "wrong_purpose", "expired_invite", "revoked_invite", "short_password", "username_conflict", "user_write_failure", "event_write_failure"} {
				t.Run(condition, func(t *testing.T) {
					email := fmt.Sprintf("case%d@example.invalid", counter+1)
					invite, delivery := issue(email)
					username := fmt.Sprintf("case%d", counter)
					password := "A chosen safe test phrase 529!"
					sentEmail := email
					switch condition {
					case "wrong_email":
						sentEmail = "other@example.invalid"
					case "expired_proof":
						require.NoError(t, db.Model(&model.AuthFlow{}).Where("id = ?", delivery.FlowID).Update("expires_at", time.Now().Add(-time.Second)).Error)
					case "wrong_purpose":
						require.NoError(t, db.Model(&model.AuthFlow{}).Where("id = ?", delivery.FlowID).Update("purpose", model.AuthFlowPurposeEmailBinding).Error)
					case "expired_invite":
						require.NoError(t, db.Model(invite).Update("expires_at", time.Now().Unix()-1).Error)
					case "revoked_invite":
						_, err := model.RevokeOnboardingInvite(invite.PublicId, 1, "security", time.Now().Unix())
						require.NoError(t, err)
					case "short_password":
						password = "1234567"
					case "username_conflict":
						username = "customer"
					case "user_write_failure", "event_write_failure":
						target := "users"
						if condition == "event_write_failure" {
							target = "onboarding_invite_events"
						}
						require.NoError(t, db.Callback().Create().Before("gorm:create").Register("signup_failure", func(tx *gorm.DB) {
							if tx.Statement.Table == target {
								tx.AddError(errors.New("synthetic create failure"))
							}
						}))
						t.Cleanup(func() { _ = db.Callback().Create().Remove("signup_failure") })
					}
					response := submit(delivery.Token, sentEmail, username, password)
					require.Equal(t, 400, response.Code)
					assert.NotContains(t, response.Body.String(), "synthetic")
					var current model.OnboardingInvite
					require.NoError(t, db.Where("public_id = ?", invite.PublicId).Take(&current).Error)
					assert.Zero(t, current.UsedAt)
					assert.Zero(t, current.UsedBy)
					var flow model.AuthFlow
					require.NoError(t, db.First(&flow, delivery.FlowID).Error)
					assert.Nil(t, flow.ConsumedAt)
					if condition == "short_password" {
						assert.Contains(t, response.Body.String(), "ONBOARDING_PASSWORD_INVALID")
						assert.Contains(t, response.Body.String(), common.ErrAccountPasswordLength.Error())
						assert.NotContains(t, response.Body.String(), password)
						assert.NotContains(t, response.Body.String(), delivery.Token)
						require.Equal(t, 201, submit(delivery.Token, email, username, "12345678").Code)
					}
					if condition == "user_write_failure" || condition == "event_write_failure" {
						require.NoError(t, db.Callback().Create().Remove("signup_failure"))
						require.Equal(t, 201, submit(delivery.Token, email, username, password).Code)
					}
				})
			}
			t.Run("two_proofs_for_one_invite_only_one_wins", func(t *testing.T) {
				invite, first := issue("race@example.invalid")
				// Additional email proofs can target the same server-bound invitation.
				original, err := model.GetAuthFlow(first.Token, model.AuthFlowMatch{Purpose: model.OnboardingSignup})
				require.NoError(t, err)
				second, _, err := model.CreateAuthFlow(model.AuthFlowCreate{Purpose: model.OnboardingSignup, Provider: "supermoli", Intent: "verify", Payload: original.Payload, ExpiresAt: time.Now().Add(time.Minute)})
				require.NoError(t, err)
				start := make(chan struct{})
				results := make(chan *httptest.ResponseRecorder, 2)
				var group sync.WaitGroup
				for i, proof := range []string{first.Token, second} {
					group.Go(func() {
						<-start
						results <- submit(proof, first.Email, fmt.Sprintf("race%d", i), "A concurrent chosen phrase 864!")
					})
				}
				close(start)
				group.Wait()
				close(results)
				created := 0
				for result := range results {
					assert.Contains(t, []int{201, 400}, result.Code)
					if result.Code == 201 {
						created++
					}
				}
				assert.Equal(t, 1, created)
				var count int64
				require.NoError(t, db.Model(&model.OnboardingInviteEvent{}).Where("invite_id = ? AND action = ?", invite.PublicId, "used").Count(&count).Error)
				assert.EqualValues(t, 1, count)
			})
			t.Run("different_invites_share_email_one_account", func(t *testing.T) {
				firstInvite, first := issue("shared@example.invalid")
				secondInvite, second := issue("shared@example.invalid")
				start := make(chan struct{})
				responses := make(chan *httptest.ResponseRecorder, 2)
				var group sync.WaitGroup
				for i, proof := range []string{first.Token, second.Token} {
					group.Go(func() {
						<-start
						responses <- submit(proof, first.Email, fmt.Sprintf("shared%d", i), "One mailbox one chosen phrase 198!")
					})
				}
				close(start)
				group.Wait()
				close(responses)
				created := 0
				for response := range responses {
					assert.Contains(t, []int{201, 400}, response.Code)
					if response.Code == 201 {
						created++
					}
				}
				assert.Equal(t, 1, created)
				var count int64
				require.NoError(t, db.Model(&model.User{}).Where("email = ?", first.Email).Count(&count).Error)
				assert.EqualValues(t, 1, count)
				require.NoError(t, db.Model(&model.OnboardingInvite{}).Where("public_id IN ? AND used_by > 0", []string{firstInvite.PublicId, secondInvite.PublicId}).Count(&count).Error)
				assert.EqualValues(t, 1, count)
			})
			t.Run("native_password_policy_and_legacy_hash_guard", func(t *testing.T) {
				for i, password := range []string{"12345678", "supermoli", "unicode2", strings.Repeat("密", 8), strings.Repeat("密", 128), "正好十五个中文字符的安全长口令"} {
					_, delivery := issue(fmt.Sprintf("unicode%d@example.invalid", i))
					assert.Equal(t, 201, submit(delivery.Token, delivery.Email, fmt.Sprintf("unicode%d", i), password).Code)
				}
				_, tooLong := issue("long@example.invalid")
				response := submit(tooLong.Token, tooLong.Email, "long_case", strings.Repeat("密", 129))
				require.Equal(t, 400, response.Code)
				assert.Contains(t, response.Body.String(), "ONBOARDING_PASSWORD_INVALID")
				require.Equal(t, 201, submit(tooLong.Token, tooLong.Email, "long_case", strings.Repeat("密", 128)).Code)
				_, delivery := issue("bcrypt@example.invalid")
				t.Setenv("ACCOUNT_PASSWORD_HASH_ALGORITHM", "bcrypt")
				assert.Equal(t, 400, submit(delivery.Token, delivery.Email, "bcrypt_case", "A safe passphrase that is long 97!").Code)
			})
			var audit []model.AuditLog
			require.NoError(t, db.Find(&audit).Error)
			encoded, err := common.Marshal(audit)
			require.NoError(t, err)
			assert.NotContains(t, string(encoded), "$argon2id$")
			assert.NotContains(t, string(encoded), "A chosen safe test phrase")
		})
	}
}

func TestReferralRechargeRewards(t *testing.T) {
	for _, kind := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(kind, func(t *testing.T) {
			db := onboardingTestDB(t, kind)
			require.NoError(t, db.AutoMigrate(&model.ReferralChannel{}, &model.ReferralRegistration{}, &model.ReferralSettlement{}, &model.TopUp{}, &model.StripePaymentAudit{}, &model.StripePaymentRisk{}, &model.Log{}, &model.Redemption{}, &model.CorporatePurchase{}))
			oldDB, oldLog, oldRedis, oldUnit := model.DB, model.LOG_DB, common.RedisEnabled, common.QuotaPerUnit
			oldMain, oldLogType := common.MainDatabaseType(), common.LogDatabaseType()
			model.DB, model.LOG_DB, common.RedisEnabled, common.QuotaPerUnit = db, db, false, 500000
			common.SetDatabaseTypes(common.DatabaseType(kind), common.DatabaseType(kind))
			t.Cleanup(func() {
				model.DB, model.LOG_DB, common.RedisEnabled, common.QuotaPerUnit = oldDB, oldLog, oldRedis, oldUnit
				common.SetDatabaseTypes(oldMain, oldLogType)
			})
			t.Setenv("REFERRAL_REWARDS_ENABLED", "true")
			t.Setenv("ONBOARDING_REFERRAL_ENABLED", "false")
			promoter := model.User{Username: "rewards-owner", AffCode: "rewards-owner", Role: common.RoleCommonUser, Status: common.UserStatusEnabled}
			customer := model.User{Username: "rewards-customer", AffCode: "rewards-customer", Role: common.RoleCommonUser, Status: common.UserStatusEnabled}
			require.NoError(t, db.Create(&promoter).Error)
			require.NoError(t, db.Create(&customer).Error)
			require.NoError(t, db.Create(&model.ReferralChannel{UserId: promoter.Id, Enabled: true, RebateBps: 200}).Error)
			require.NoError(t, db.Create(&model.ReferralRegistration{UserId: customer.Id, InviterId: promoter.Id, ReferralCode: promoter.AffCode}).Error)
			issue := func(reference string) model.TopUp {
				order := model.TopUp{UserId: customer.Id, Amount: 100, Money: 100, TradeNo: reference, PaymentProvider: model.PaymentProviderEpay, PaymentMethod: "alipay", Status: common.TopUpStatusPending}
				require.NoError(t, db.Create(&order).Error)
				return order
			}
			first := issue("REF-REWARD-01")
			done, err := model.RechargeEpay(first.TradeNo, "alipay", "100.00", "127.0.0.1")
			require.NoError(t, err)
			assert.False(t, done)
			done, err = model.RechargeEpay(first.TradeNo, "alipay", "100.00", "127.0.0.1")
			require.NoError(t, err)
			assert.True(t, done)
			var balance model.User
			require.NoError(t, db.First(&balance, promoter.Id).Error)
			assert.Equal(t, 1000000, balance.AffQuota)
			assert.Equal(t, 1000000, balance.AffHistoryQuota)
			var firstReward model.ReferralSettlement
			require.NoError(t, db.Where("reference = ?", fmt.Sprintf("topup:%d", first.Id)).Take(&firstReward).Error)
			assert.Equal(t, 200, firstReward.RateBps)
			assert.Equal(t, 1000000, firstReward.Quota)
			assert.Equal(t, 50000000, firstReward.CreditedQuota)
			duplicate := firstReward
			duplicate.Id = 0
			require.Error(t, db.Create(&duplicate).Error, "the order reference must remain unique")
			require.NoError(t, db.Model(&model.ReferralChannel{}).Where("user_id = ?", promoter.Id).Update("rebate_bps", 300).Error)
			second := issue("REF-REWARD-02")
			_, err = model.RechargeEpay(second.TradeNo, "alipay", "100.00", "127.0.0.1")
			require.NoError(t, err)
			require.NoError(t, db.First(&balance, promoter.Id).Error)
			assert.Equal(t, 2500000, balance.AffQuota)
			require.NoError(t, db.First(&firstReward, firstReward.Id).Error)
			assert.Equal(t, 200, firstReward.RateBps)
			operation := strings.Repeat("a", 32)
			require.NoError(t, balance.TransferAffQuotaToQuota(1000000, operation))
			require.NoError(t, balance.TransferAffQuotaToQuota(1000000, operation))
			require.Error(t, balance.TransferAffQuotaToQuota(1500000, operation))
			require.NoError(t, db.First(&balance, promoter.Id).Error)
			assert.Equal(t, 1500000, balance.AffQuota)
			assert.Equal(t, 1000000, balance.Quota)
			assert.Equal(t, 2500000, balance.AffHistoryQuota)
			var count int64
			require.NoError(t, db.Model(&model.ReferralSettlement{}).Count(&count).Error)
			assert.EqualValues(t, 3, count)
			require.Error(t, balance.TransferAffQuotaToQuota(-1, strings.Repeat("b", 32)))
			require.Error(t, balance.TransferAffQuotaToQuota(2000000, strings.Repeat("b", 32)))
			require.NoError(t, db.Model(&model.ReferralChannel{}).Where("user_id = ?", promoter.Id).Update("enabled", false).Error)
			// A stale caller must not overwrite a newer auth/profile update.
			require.NoError(t, db.Model(&model.User{}).Where("id = ?", promoter.Id).Updates(map[string]any{"auth_version": 9, "display_name": "Updated elsewhere"}).Error)
			var group sync.WaitGroup
			outcomes := make(chan error, 2)
			for _, op := range []string{strings.Repeat("b", 32), strings.Repeat("c", 32)} {
				group.Go(func() { u := model.User{Id: promoter.Id}; outcomes <- u.TransferAffQuotaToQuota(1000000, op) })
			}
			group.Wait()
			close(outcomes)
			success := 0
			for err := range outcomes {
				if err == nil {
					success++
				}
			}
			assert.Equal(t, 1, success)
			require.NoError(t, db.First(&balance, promoter.Id).Error)
			assert.Equal(t, 500000, balance.AffQuota)
			assert.Equal(t, 2000000, balance.Quota)
			assert.EqualValues(t, 9, balance.AuthVersion)
			assert.Equal(t, "Updated elsewhere", balance.DisplayName)
			third := issue("REF-REWARD-03")
			_, err = model.RechargeEpay(third.TradeNo, "alipay", "100.00", "127.0.0.1")
			require.NoError(t, err)
			require.NoError(t, db.First(&balance, promoter.Id).Error)
			assert.Equal(t, 500000, balance.AffQuota)
			require.NoError(t, db.First(&customer, customer.Id).Error)
			assert.Equal(t, 150000000, customer.Quota)
			require.NoError(t, db.Model(&model.ReferralSettlement{}).Count(&count).Error)
			assert.EqualValues(t, 4, count)
			require.NoError(t, db.Model(&model.ReferralChannel{}).Where("user_id = ?", promoter.Id).Updates(map[string]any{"enabled": true, "rebate_bps": 200}).Error)
			for _, provider := range []string{model.PaymentProviderStripe, model.PaymentProviderCreem, model.PaymentProviderWaffo, model.PaymentProviderWaffoPancake, "manual"} {
				t.Run(provider, func(t *testing.T) {
					before := balance.AffQuota
					order := issue("PROVIDER-" + provider)
					method := provider
					if provider == "manual" {
						method = model.PaymentProviderEpay
					}
					require.NoError(t, db.Model(&order).Updates(map[string]any{"payment_provider": method, "amount": 100, "money": 100}).Error)
					var err error
					switch provider {
					case model.PaymentProviderStripe:
						require.NoError(t, db.Model(&order).Updates(map[string]any{"stripe_session_id": "cs_test_" + order.TradeNo, "payment_amount": 10000, "payment_currency": "cny", "payment_environment": "test", "stripe_price_id": "price_fixture", "stripe_account_id": "acct_fixture", "stripe_subtotal": 10000, "stripe_credited_quota": 50000000}).Error)
						err = model.Recharge(order.TradeNo, "customer-fixture", "127.0.0.1", model.StripeCheckoutPayment{SessionId: "cs_test_" + order.TradeNo, Amount: 10000, Currency: "cny", Environment: "test", Verified: true, PriceId: "price_fixture", AccountId: "acct_fixture", Subtotal: 10000, Quantity: 100})
					case model.PaymentProviderCreem:
						err = model.RechargeCreem(order.TradeNo, "", "", "127.0.0.1")
					case model.PaymentProviderWaffo:
						err = model.RechargeWaffo(order.TradeNo, "127.0.0.1")
					case model.PaymentProviderWaffoPancake:
						err = model.RechargeWaffoPancake(order.TradeNo)
					default:
						err = model.ManualCompleteTopUp(order.TradeNo, "127.0.0.1")
					}
					require.NoError(t, err)
					var event model.ReferralSettlement
					require.NoError(t, db.Where("reference = ?", fmt.Sprintf("topup:%d", order.Id)).Take(&event).Error)
					require.NoError(t, db.First(&balance, promoter.Id).Error)
					assert.Equal(t, before+event.Quota, balance.AffQuota)
					assert.Equal(t, event.CreditedQuota/50, event.Quota)
				})
			}
			// Real native redemption calls the same quota helper without a paid receipt.
			before := balance.AffQuota
			redemption := model.Redemption{Key: strings.Repeat("d", 32), Name: "fixture", Quota: 500000, Status: common.RedemptionCodeStatusEnabled}
			require.NoError(t, db.Create(&redemption).Error)
			_, err = model.Redeem(redemption.Key, customer.Id)
			require.NoError(t, err)
			require.NoError(t, db.First(&balance, promoter.Id).Error)
			assert.Equal(t, before, balance.AffQuota)
			// Exact native credited quota can be fractional in USD; rewards floor to one quota unit.
			fractional := issue("REF-FRACTION")
			require.NoError(t, db.Model(&fractional).Updates(map[string]any{"payment_provider": model.PaymentProviderStripe, "money": 1.000002}).Error)
			require.NoError(t, db.Model(&fractional).Updates(map[string]any{"stripe_session_id": "cs_test_fractional", "payment_amount": 1000, "payment_currency": "cny", "payment_environment": "test", "stripe_price_id": "price_fixture", "stripe_account_id": "acct_fixture", "stripe_subtotal": 1000, "stripe_credited_quota": 500001}).Error)
			require.NoError(t, model.Recharge(fractional.TradeNo, "customer-fixture", "127.0.0.1", model.StripeCheckoutPayment{SessionId: "cs_test_fractional", Amount: 1000, Currency: "cny", Environment: "test", Verified: true, PriceId: "price_fixture", AccountId: "acct_fixture", Subtotal: 1000, Quantity: 100}))
			var floored model.ReferralSettlement
			require.NoError(t, db.Where("reference = ?", fmt.Sprintf("topup:%d", fractional.Id)).Take(&floored).Error)
			assert.Equal(t, 500001, floored.CreditedQuota)
			assert.Equal(t, 10000, floored.Quota)
			// If the reward receipt cannot be saved, the successful payment and customer credit roll back too.
			rollbackOrder := issue("REF-ROLLBACK")
			require.NoError(t, db.First(&customer, customer.Id).Error)
			priorQuota := customer.Quota
			require.NoError(t, db.Callback().Create().Before("gorm:create").Register("referral_failure", func(tx *gorm.DB) {
				if tx.Statement.Table == "referral_settlements" {
					tx.AddError(errors.New("fixture referral receipt failure"))
				}
			}))
			_, err = model.RechargeEpay(rollbackOrder.TradeNo, "alipay", "100.00", "127.0.0.1")
			require.Error(t, err)
			require.NoError(t, db.Callback().Create().Remove("referral_failure"))
			require.NoError(t, db.First(&rollbackOrder, rollbackOrder.Id).Error)
			assert.Equal(t, common.TopUpStatusPending, rollbackOrder.Status)
			require.NoError(t, db.First(&customer, customer.Id).Error)
			assert.Equal(t, priorQuota, customer.Quota)
			// Concurrent callback retries create exactly one reward.
			results := make(chan error, 2)
			for range 2 {
				group.Go(func() {
					_, err := model.RechargeEpay(rollbackOrder.TradeNo, "alipay", "100.00", "127.0.0.1")
					results <- err
				})
			}
			group.Wait()
			close(results)
			for err := range results {
				require.NoError(t, err)
			}
			require.NoError(t, db.Model(&model.ReferralSettlement{}).Where("reference = ?", fmt.Sprintf("topup:%d", rollbackOrder.Id)).Count(&count).Error)
			assert.EqualValues(t, 1, count)
			require.NoError(t, db.First(&customer, customer.Id).Error)
			assert.Equal(t, priorQuota+50000000, customer.Quota)
			// A zero rate is a real configured zero, not the missing-field default.
			require.NoError(t, db.Model(&model.ReferralChannel{}).Where("user_id = ?", promoter.Id).Update("rebate_bps", 0).Error)
			zero := issue("REF-ZERO")
			_, err = model.RechargeEpay(zero.TradeNo, "alipay", "100.00", "127.0.0.1")
			require.NoError(t, err)
			var zeroEvent model.ReferralSettlement
			require.NoError(t, db.Where("reference = ?", fmt.Sprintf("topup:%d", zero.Id)).Take(&zeroEvent).Error)
			assert.Zero(t, zeroEvent.Quota)
			assert.Zero(t, zeroEvent.RateBps)

			// Corporate procurement credits the same native wallet and creates one matching reward.
			t.Setenv("CORPORATE_PURCHASE_ACCOUNTS", "fixture-bank")
			operator := model.User{Username: "rewards-root", AffCode: "rewards-root", Role: common.RoleRootUser, Status: common.UserStatusEnabled, AuthVersion: 1}
			require.NoError(t, db.Create(&operator).Error)
			bundle, err := service.CreateLoginSession(operator.Id, "password", "127.0.0.1", "fixture")
			require.NoError(t, err)
			actor, _, err := service.ParseDashboardAccessToken(bundle.AccessToken)
			require.NoError(t, err)
			rate := 0
			require.NoError(t, model.ManageReferralChannel(actor, promoter.Id, "set_referral_rate", &rate))
			channel, err := model.GetReferralChannel(promoter.Id)
			require.NoError(t, err)
			assert.Zero(t, channel.RebateBps)
			rate = 200
			require.NoError(t, model.ManageReferralChannel(actor, promoter.Id, "set_referral_rate", &rate))
			invite := model.OnboardingInvite{PublicId: strings.Repeat("1", 32), TokenDigest: strings.Repeat("1", 64), OperationId: strings.Repeat("2", 32), Email: "enterprise@example.invalid", SourceId: "fixture", IssuerUserId: operator.Id, CustomerKind: "enterprise", ApprovalRef: "FIXTURE", UsedBy: customer.Id, UsedAt: time.Now().Unix()}
			require.NoError(t, db.Create(&invite).Error)
			purchase, err := model.CreateCorporatePurchase(operator.Id, strings.Repeat("e", 32), model.CorporatePurchaseQuote{BusinessNo: "REWARD-ENTERPRISE-01", UserId: customer.Id, CNYFen: 10000, NativeUnits: 100, QuoteVersion: "FIXTURE-V1", ReceivingAccount: "fixture-bank"})
			require.NoError(t, err)
			confirmation := model.CorporatePurchaseConfirmation{PurchaseId: purchase.PublicId, OperationId: strings.Repeat("f", 32), PaidCNYFen: 10000, ReceivingAccount: "fixture-bank", ReceiptReference: "FIXTURE-RECEIPT-01"}
			_, err = model.ConfirmCorporatePurchase(actor, confirmation, "127.0.0.1")
			require.NoError(t, err)
			_, err = model.ConfirmCorporatePurchase(actor, confirmation, "127.0.0.1")
			require.NoError(t, err)
			var receipt model.TopUp
			require.NoError(t, db.Where("trade_no = ?", purchase.TradeNo).Take(&receipt).Error)
			var corporateReward model.ReferralSettlement
			require.NoError(t, db.Where("reference = ?", fmt.Sprintf("topup:%d", receipt.Id)).Take(&corporateReward).Error)
			assert.Equal(t, 1000000, corporateReward.Quota)
			// Turning off new registrations does not turn off rewards; turning off rewards does.
			require.NoError(t, db.First(&balance, promoter.Id).Error)
			priorReward := balance.AffQuota
			t.Setenv("REFERRAL_REWARDS_ENABLED", "false")
			off := issue("REF-OFF")
			_, err = model.RechargeEpay(off.TradeNo, "alipay", "100.00", "127.0.0.1")
			require.NoError(t, err)
			require.NoError(t, db.First(&balance, promoter.Id).Error)
			assert.Equal(t, priorReward, balance.AffQuota)
			require.NoError(t, db.Model(&model.ReferralSettlement{}).Where("reference = ?", fmt.Sprintf("topup:%d", off.Id)).Count(&count).Error)
			assert.Zero(t, count)
			// The native wallet ceiling is checked before touching reward funds.
			require.NoError(t, db.Model(&model.User{}).Where("id = ?", promoter.Id).Update("quota", common.MaxWalletQuota).Error)
			require.Error(t, balance.TransferAffQuotaToQuota(500000, strings.Repeat("9", 32)))
			require.NoError(t, db.First(&balance, promoter.Id).Error)
			assert.Equal(t, priorReward, balance.AffQuota)
			assert.Equal(t, common.MaxWalletQuota, balance.Quota)

		})
	}
}
