package router

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestEnterpriseTrialManagementGate(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	SetApiRouter(engine)
	t.Setenv("ENTERPRISE_TRIAL_ENABLED", "false")
	response := httptest.NewRecorder()
	engine.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/enterprise/trials/users/1", nil))
	assert.Equal(t, http.StatusNotFound, response.Code)
	t.Setenv("ENTERPRISE_TRIAL_ENABLED", "true")
	response = httptest.NewRecorder()
	engine.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/enterprise/trials/users/1", nil))
	assert.Equal(t, http.StatusUnauthorized, response.Code)
}

func seedTrialCustomer(t *testing.T, db *gorm.DB, n int, activated int64) (*model.User, *model.OnboardingInvite) {
	t.Helper()
	user := &model.User{Username: fmt.Sprintf("trial-user-%d", n), AffCode: fmt.Sprintf("trial%03d", n), Email: fmt.Sprintf("trial%d@example.invalid", n),
		Role: common.RoleCommonUser, Status: common.UserStatusEnabled, Group: "default", Quota: 100000, AuthVersion: 1}
	require.NoError(t, db.Create(user).Error)
	invite := &model.OnboardingInvite{PublicId: fmt.Sprintf("%032x", n), TokenDigest: fmt.Sprintf("%064x", n), Email: user.Email, CustomerKind: "enterprise",
		ApprovalRef: fmt.Sprintf("approval-%d", n), SourceId: "trial_fixture", IssuerUserId: 999, OperationId: fmt.Sprintf("%032x", n),
		CreatedAt: activated - 3600, ExpiresAt: activated + 86400, UsedAt: activated, UsedBy: user.Id}
	require.NoError(t, db.Create(invite).Error)
	return user, invite
}

func TestEnterpriseTrialLifecycle(t *testing.T) {
	gin.SetMode(gin.TestMode)
	require.NoError(t, i18n.Init())
	for _, kind := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(kind, func(t *testing.T) {
			db := onboardingTestDB(t, kind)
			require.NoError(t, db.AutoMigrate(&model.SubscriptionPlan{}, &model.UserSubscription{}, &model.SubscriptionPreConsumeRecord{}, &model.TopUp{}, &model.SubscriptionOrder{}, &model.CorporatePurchase{}, &model.TwoFA{}, &model.PasskeyCredential{}))
			previousDB, previousLog := model.DB, model.LOG_DB
			previousMainType, previousLogType := common.MainDatabaseType(), common.LogDatabaseType()
			previousRedis, previousSecure, previousCritical := common.RedisEnabled, common.SessionCookieSecure, common.CriticalRateLimitEnable
			previousSecret, previousTrusted := common.SessionSecret, common.SessionCookieTrustedURLs
			payment := operation_setting.GetPaymentSetting()
			previousPayment := *payment
			previousGroups := ratio_setting.GroupRatio2JSONString()
			model.DB, model.LOG_DB = db, db
			common.SetDatabaseTypes(common.DatabaseType(kind), common.DatabaseType(kind))
			common.RedisEnabled, common.SessionCookieSecure, common.CriticalRateLimitEnable = false, true, false
			common.SessionSecret, common.SessionCookieTrustedURLs = "isolated-trial-fixture-secret", nil
			payment.ComplianceConfirmed, payment.ComplianceTermsVersion = true, operation_setting.CurrentComplianceTermsVersion
			require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(`{"default":1,"trial":1,"paid":1}`))
			t.Cleanup(func() {
				model.DB, model.LOG_DB = previousDB, previousLog
				common.SetDatabaseTypes(previousMainType, previousLogType)
				common.RedisEnabled, common.SessionCookieSecure, common.CriticalRateLimitEnable = previousRedis, previousSecure, previousCritical
				common.SessionSecret, common.SessionCookieTrustedURLs = previousSecret, previousTrusted
				*payment = previousPayment
				require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(previousGroups))
			})
			t.Setenv("ENTERPRISE_TRIAL_ENABLED", "true")
			now := time.Now().Unix()
			admin := &model.User{Username: "trial-admin", Password: "fixture-password-hash", AffCode: "trialadm", Role: common.RoleRootUser, Status: common.UserStatusEnabled, AuthVersion: 1}
			require.NoError(t, db.Create(admin).Error)
			user, invite := seedTrialCustomer(t, db, 1, now-3600)
			managed, err := model.EnterpriseTrialManagedUser(db, user.Id)
			require.NoError(t, err)
			require.True(t, managed)
			_, err = model.ValidateEnterpriseTrialAccess(user.Id)
			require.ErrorIs(t, err, model.ErrEnterpriseTrialDenied)
			plan := &model.SubscriptionPlan{Title: "private native trial", DurationUnit: "day", DurationValue: 14, TotalAmount: 50000,
				QuotaResetPeriod: "never", MaxPurchasePerUser: 1, UpgradeGroup: "trial", AllowWalletOverflow: common.GetPointer(false), AllowBalancePay: common.GetPointer(false)}
			require.NoError(t, db.Create(plan).Error)
			require.NoError(t, db.Model(plan).Update("enabled", false).Error)
			t.Setenv("ENTERPRISE_TRIAL_PLAN_ID", fmt.Sprint(plan.Id))
			t.Setenv("ENTERPRISE_TRIAL_GROUP", "trial")
			t.Setenv("ENTERPRISE_TRIAL_MODELS", "fixture-text")
			t.Setenv("ENTERPRISE_FORMAL_GROUP", "paid")
			policy := model.EnterpriseTrialPolicy{PlanId: plan.Id, Group: "trial", Models: []string{"fixture-text"}}
			adminSession, err := service.CreateLoginSession(admin.Id, "password", "127.0.0.1", "fixture")
			require.NoError(t, err)
			adminIdentity, _, err := service.ParseDashboardAccessToken(adminSession.AccessToken)
			require.NoError(t, err)
			userSession, err := service.CreateLoginSession(user.Id, "password", "127.0.0.1", "fixture")
			require.NoError(t, err)
			engine := gin.New()
			registerOnboardingInviteRoutes(engine.Group("/api"))
			body := fmt.Sprintf(`{"user_id":%d,"invite_id":%q,"customer_ref":"company-one","quota":9999999,"role":100}`, user.Id, invite.PublicId)
			operation := strings.Repeat("a", 32)
			path, origin := "/api/enterprise/trials/grant", "https://example.invalid"
			assert.Equal(t, 401, onboardingRequest(engine, "POST", path, body, "", operation, origin).Code)
			assert.Equal(t, 403, onboardingRequest(engine, "POST", path, body, userSession.AccessToken, operation, origin).Code)
			pat := model.AccessTokenPrefix + strings.Repeat("p", 64)
			require.NoError(t, db.Create(&model.UserAccessToken{UserId: admin.Id, Name: "trial-fixture", TokenHash: model.AccessTokenFingerprint(pat), ExpiresAt: now + 3600}).Error)
			assert.Equal(t, 403, onboardingRequest(engine, "POST", path, body, pat, operation, origin).Code)
			assert.Equal(t, 403, onboardingRequest(engine, "POST", path, body, adminSession.AccessToken, operation, "https://evil.invalid").Code)
			t.Setenv("ENTERPRISE_TRIAL_MODELS", "")
			assert.Equal(t, 400, onboardingRequest(engine, "POST", path, body, adminSession.AccessToken, operation, origin).Code)
			t.Setenv("ENTERPRISE_TRIAL_MODELS", "fixture-text")
			require.NoError(t, db.Model(plan).Update("total_amount", 0).Error)
			assert.Equal(t, 400, onboardingRequest(engine, "POST", path, body, adminSession.AccessToken, operation, origin).Code)
			require.NoError(t, db.Model(plan).Update("total_amount", 50000).Error)
			overviewPath := fmt.Sprintf("/api/enterprise/trials/users/%d/overview", user.Id)
			selfPath := "/api/enterprise/trials/self"
			readState := func(token, endpoint, state string) string {
				t.Helper()
				response := onboardingRequest(engine, "GET", endpoint, "", token, "", origin)
				require.Equal(t, 200, response.Code, response.Body.String())
				assert.Contains(t, response.Body.String(), `"state":"`+state+`"`)
				return response.Body.String()
			}
			assert.Equal(t, 401, onboardingRequest(engine, "GET", selfPath, "", "", "", origin).Code)
			assert.Equal(t, 403, onboardingRequest(engine, "GET", overviewPath, "", userSession.AccessToken, "", origin).Code)
			assert.Equal(t, 403, onboardingRequest(engine, "GET", overviewPath, "", pat, "", origin).Code)
			assert.Equal(t, 403, onboardingRequest(engine, "GET", selfPath, "", pat, "", origin).Code)
			assert.Contains(t, readState(adminSession.AccessToken, overviewPath, "pending"), `"grant_ready":true`)
			self := readState(userSession.AccessToken, selfPath+"?user_id="+fmt.Sprint(admin.Id), "pending")
			for _, private := range []string{"invite_id", "customer_ref", "conversion_ref", "approval_ref", "grant_ready", "granted_by", invite.PublicId} {
				assert.NotContains(t, self, private)
			}
			readState(adminSession.AccessToken, selfPath, "none")
			assert.Equal(t, 404, onboardingRequest(engine, "GET", "/api/enterprise/trials/users/999999/overview", "", adminSession.AccessToken, "", origin).Code)
			require.NoError(t, db.Callback().Query().Before("gorm:query").Register("trial-status-read-failure", func(tx *gorm.DB) {
				if tx.Statement.Table == "enterprise_trials" {
					tx.AddError(errors.New("synthetic private database error"))
				}
			}))
			failedRead := onboardingRequest(engine, "GET", selfPath, "", userSession.AccessToken, "", origin)
			assert.Equal(t, 503, failedRead.Code)
			assert.NotContains(t, failedRead.Body.String(), "synthetic private")
			require.NoError(t, db.Callback().Query().Remove("trial-status-read-failure"))

			t.Setenv("ENTERPRISE_TRIAL_MODELS", "")
			assert.Contains(t, readState(adminSession.AccessToken, overviewPath, "pending"), `"grant_ready":false`)
			t.Setenv("ENTERPRISE_TRIAL_MODELS", "fixture-text")
			require.NoError(t, db.Model(plan).Update("total_amount", 0).Error)
			assert.Contains(t, readState(adminSession.AccessToken, overviewPath, "pending"), `"grant_ready":false`)
			require.NoError(t, db.Model(plan).Update("total_amount", 50000).Error)
			t.Setenv("ENTERPRISE_TRIAL_ENABLED", "false")
			assert.Equal(t, 404, onboardingRequest(engine, "GET", selfPath, "", userSession.AccessToken, "", origin).Code)
			assert.Equal(t, 404, onboardingRequest(engine, "GET", overviewPath, "", adminSession.AccessToken, "", origin).Code)
			t.Setenv("ENTERPRISE_TRIAL_ENABLED", "true")
			response := onboardingRequest(engine, "POST", path, body, adminSession.AccessToken, operation, origin)
			require.Equal(t, 200, response.Code, response.Body.String())
			trial, err := model.GetEnterpriseTrial(user.Id)
			require.NoError(t, err)
			require.NotNil(t, trial.SubscriptionId)
			active := readState(userSession.AccessToken, selfPath, "active")
			assert.Contains(t, active, `"amount_remaining":50000`)
			assert.Contains(t, active, `"models":["fixture-text"]`)
			assert.Contains(t, readState(adminSession.AccessToken, overviewPath, "active"), `"convert_ready":true`)
			require.NoError(t, db.Model(&model.UserSubscription{}).Where("id = ?", *trial.SubscriptionId).Update("amount_used", 50000).Error)
			assert.Contains(t, readState(userSession.AccessToken, selfPath, "exhausted"), `"amount_remaining":0`)
			require.NoError(t, db.Model(&model.UserSubscription{}).Where("id = ?", *trial.SubscriptionId).Update("amount_used", 0).Error)
			require.NoError(t, db.Model(trial).Update("expires_at", now-1).Error)
			readState(userSession.AccessToken, selfPath, "expired")
			require.NoError(t, db.Model(trial).Update("expires_at", invite.UsedAt+model.EnterpriseTrialLifetime).Error)
			require.NoError(t, db.Model(&model.UserSubscription{}).Where("id = ?", *trial.SubscriptionId).Update("status", "cancelled").Error)
			readState(userSession.AccessToken, selfPath, "blocked")
			require.NoError(t, db.Model(&model.UserSubscription{}).Where("id = ?", *trial.SubscriptionId).Update("status", "active").Error)
			assert.Equal(t, invite.UsedAt+model.EnterpriseTrialLifetime, trial.ExpiresAt)
			assert.Equal(t, 200, onboardingRequest(engine, "POST", path, body, adminSession.AccessToken, operation, origin).Code)
			assert.Equal(t, 409, onboardingRequest(engine, "POST", path, body, adminSession.AccessToken, strings.Repeat("b", 32), origin).Code)
			var sub model.UserSubscription
			require.NoError(t, db.First(&sub, *trial.SubscriptionId).Error)
			assert.Equal(t, int64(50000), sub.AmountTotal)
			assert.Equal(t, trial.ExpiresAt, sub.EndTime)
			assert.Equal(t, trial.ActivatedAt, sub.StartTime)
			assert.Zero(t, sub.NextResetTime)
			assert.True(t, trial.AllowsModel("fixture-text", "trial"))
			assert.False(t, trial.AllowsModel("another-model", "trial"))
			assert.False(t, trial.AllowsModel("fixture-text", "default"))
			originalExpiry := trial.ExpiresAt
			require.NoError(t, db.Model(trial).Update("expires_at", 1).Error)
			_, err = model.ValidateEnterpriseTrialAccess(user.Id)
			assert.ErrorIs(t, err, model.ErrEnterpriseTrialDenied)
			require.NoError(t, db.Model(trial).Update("expires_at", originalExpiry).Error)
			// This is a native funding-session contract: a positive wallet and a
			// wallet-only client preference cannot change the selected subscription.
			context, _ := gin.CreateTestContext(httptest.NewRecorder())
			context.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
			common.SetContextKey(context, constant.ContextKeyEnterpriseTrial, trial)
			info := &relaycommon.RelayInfo{UserId: user.Id, IsPlayground: true, RequestId: "trial-funding-" + kind, OriginModelName: "fixture-text", UserSetting: dto.UserSetting{BillingPreference: "wallet_only"}}
			session, apiErr := service.NewBillingSession(context, info, 100)
			require.Nil(t, apiErr)
			require.NoError(t, session.Settle(40))
			assert.Equal(t, *trial.SubscriptionId, info.SubscriptionId)
			require.NoError(t, db.First(&sub, sub.Id).Error)
			assert.Equal(t, int64(40), sub.AmountUsed)
			var actualUser model.User
			require.NoError(t, db.First(&actualUser, user.Id).Error)
			assert.Equal(t, 100000, actualUser.Quota)
			refundRequest := "trial-refund-" + kind
			_, err = model.PreConsumeUserSubscriptionForID(refundRequest, user.Id, "fixture-text", 0, 100, sub.Id)
			require.NoError(t, err)
			require.NoError(t, db.Callback().Update().Before("gorm:update").Register("trial-refund-record-failure", func(tx *gorm.DB) {
				if tx.Statement.Table == "subscription_pre_consume_records" {
					tx.AddError(errors.New("synthetic refund record failure"))
				}
			}))
			require.Error(t, model.RefundSubscriptionPreConsume(refundRequest))
			require.NoError(t, db.First(&sub, sub.Id).Error)
			assert.Equal(t, int64(140), sub.AmountUsed, "refund record failure must roll back the quota update too")
			require.NoError(t, db.Callback().Update().Remove("trial-refund-record-failure"))
			require.NoError(t, db.Callback().Update().Before("gorm:update").Register("trial-refund-quota-failure", func(tx *gorm.DB) {
				if tx.Statement.Table == "user_subscriptions" {
					tx.AddError(errors.New("synthetic refund quota failure"))
				}
			}))
			require.Error(t, model.RefundSubscriptionPreConsume(refundRequest))
			var refundRecord model.SubscriptionPreConsumeRecord
			require.NoError(t, db.Where("request_id = ?", refundRequest).Take(&refundRecord).Error)
			assert.Equal(t, "consumed", refundRecord.Status, "quota failure must roll back the refund claim")
			require.NoError(t, db.Callback().Update().Remove("trial-refund-quota-failure"))
			require.NoError(t, model.RefundSubscriptionPreConsume(refundRequest))
			require.NoError(t, model.RefundSubscriptionPreConsume(refundRequest))
			require.NoError(t, db.First(&sub, sub.Id).Error)
			assert.Equal(t, int64(40), sub.AmountUsed, "retrying a native refund must not refund a second time")
			_, err = model.PreConsumeUserSubscriptionForID(refundRequest+"-concurrent", user.Id, "fixture-text", 0, 100, sub.Id)
			require.NoError(t, err)
			refundErrors := make(chan error, 2)
			var refundWait sync.WaitGroup
			for range 2 {
				refundWait.Go(func() { refundErrors <- model.RefundSubscriptionPreConsume(refundRequest + "-concurrent") })
			}
			refundWait.Wait()
			close(refundErrors)
			for err := range refundErrors {
				require.NoError(t, err)
			}
			require.NoError(t, db.First(&sub, sub.Id).Error)
			assert.Equal(t, int64(40), sub.AmountUsed, "concurrent retries refund a reservation only once")
			_, err = model.AdminResetUserSubscriptionsByPlan(user.Id, plan.Id, true)
			assert.ErrorIs(t, err, model.ErrEnterpriseTrialDenied)
			_, err = model.AdminDeleteUserSubscription(sub.Id)
			assert.ErrorIs(t, err, model.ErrEnterpriseTrialDenied)
			_, err = model.AdminInvalidateUserSubscription(sub.Id)
			assert.ErrorIs(t, err, model.ErrEnterpriseTrialDenied)
			_, err = model.AdminBindSubscription(user.Id, plan.Id, "")
			assert.ErrorIs(t, err, model.ErrEnterpriseTrialDenied)
			other, otherInvite := seedTrialCustomer(t, db, 2, now)
			_, err = model.GrantEnterpriseTrial(admin.Id, other.Id, otherInvite.PublicId, "company-one", strings.Repeat("c", 32), policy)
			assert.ErrorIs(t, err, model.ErrEnterpriseTrialConflict)
			late, lateInvite := seedTrialCustomer(t, db, 3, now-model.EnterpriseTrialLifetime)
			_, err = model.GrantEnterpriseTrial(admin.Id, late.Id, lateInvite.PublicId, "late-company", strings.Repeat("d", 32), policy)
			assert.ErrorIs(t, err, model.ErrEnterpriseTrialDenied)
			require.NoError(t, db.Model(&model.UserSubscription{}).Where("id = ?", sub.Id).Update("amount_used", sub.AmountTotal).Error)
			_, err = model.ValidateEnterpriseTrialAccess(user.Id)
			assert.ErrorIs(t, err, model.ErrEnterpriseTrialDenied)
			require.NoError(t, db.Model(&model.UserSubscription{}).Where("id = ?", sub.Id).Update("amount_used", 40).Error)
			concurrent, concurrentInvite := seedTrialCustomer(t, db, 4, now)
			var wait sync.WaitGroup
			results := make(chan error, 2)
			for _, op := range []string{strings.Repeat("e", 32), strings.Repeat("f", 32)} {
				wait.Go(func() {
					_, err := model.GrantEnterpriseTrial(admin.Id, concurrent.Id, concurrentInvite.PublicId, "concurrent-company", op, policy)
					results <- err
				})
			}
			wait.Wait()
			close(results)
			success := 0
			for err := range results {
				if err == nil {
					success++
				}
			}
			assert.Equal(t, 1, success)
			var count int64
			require.NoError(t, db.Model(&model.UserSubscription{}).Where("user_id = ?", concurrent.Id).Count(&count).Error)
			assert.Equal(t, int64(1), count)
			failed, failedInvite := seedTrialCustomer(t, db, 5, now)
			require.NoError(t, db.Callback().Create().Before("gorm:create").Register("trial-event-failure", func(tx *gorm.DB) {
				if tx.Statement.Table == "onboarding_invite_events" {
					tx.AddError(errors.New("synthetic main event failure"))
				}
			}))
			_, err = model.GrantEnterpriseTrial(admin.Id, failed.Id, failedInvite.PublicId, "failed-company", strings.Repeat("1", 32), policy)
			require.Error(t, err)
			require.NoError(t, db.Model(&model.EnterpriseTrial{}).Where("user_id = ?", failed.Id).Count(&count).Error)
			assert.Zero(t, count)
			require.NoError(t, db.Model(&model.UserSubscription{}).Where("user_id = ?", failed.Id).Count(&count).Error)
			assert.Zero(t, count)
			require.NoError(t, db.Callback().Create().Remove("trial-event-failure"))
			_, err = model.ConvertEnterpriseTrial(adminIdentity, user.Id, strings.Repeat("2", 32), "nonexistent-receipt", "paid")
			assert.ErrorIs(t, err, model.ErrEnterpriseTrialDenied)
			receipt := &model.TopUp{UserId: user.Id, TradeNo: "paid-trial-fixture-" + kind, Money: 1, Amount: 1, Status: common.TopUpStatusSuccess, CompleteTime: now}
			require.NoError(t, db.Create(receipt).Error)
			convertBody := fmt.Sprintf(`{"user_id":%d,"trade_no":%q}`, user.Id, receipt.TradeNo)
			require.Equal(t, 403, onboardingRequest(engine, "POST", "/api/enterprise/trials/convert", convertBody, adminSession.AccessToken, strings.Repeat("2", 32), origin).Code, "conversion requires operation-bound reauthentication")

			_, err = model.ConvertEnterpriseTrial(adminIdentity, user.Id, strings.Repeat("2", 32), receipt.TradeNo, "paid")
			assert.ErrorIs(t, err, model.ErrEnterpriseTrialDenied, "a successful generic top-up is not enterprise purchase approval")
			require.NoError(t, db.Model(receipt).Update("payment_provider", model.PaymentProviderBankTransfer).Error)
			purchase := model.CorporatePurchase{PublicId: strings.Repeat("8", 32), BusinessNo: "CONFIRMED-FIXTURE", UserId: user.Id, CNYFen: 100, NativeUnits: 1, NativeQuota: 500000, QuotaPerUnit: "500000", QuoteVersion: "FIXTURE", ReceivingAccount: "fixture", TradeNo: receipt.TradeNo, Status: "confirmed", CreateOperation: strings.Repeat("9", 32), ConfirmedBy: admin.Id, ConfirmedAt: now}
			require.NoError(t, db.Create(&purchase).Error)
			staleIdentity := adminIdentity
			staleIdentity.UserAuthVersion++
			_, err = model.ConvertEnterpriseTrial(staleIdentity, user.Id, strings.Repeat("2", 32), receipt.TradeNo, "paid")
			assert.ErrorIs(t, err, model.ErrEnterpriseTrialDenied, "the canonical transaction must recheck the administrator session")
			require.NoError(t, db.Callback().Create().Before("gorm:create").Register("trial-conversion-event-failure", func(tx *gorm.DB) {
				if tx.Statement.Table == "onboarding_invite_events" {
					tx.AddError(errors.New("synthetic conversion event failure"))
				}
			}))
			_, err = model.ConvertEnterpriseTrial(adminIdentity, user.Id, strings.Repeat("2", 32), receipt.TradeNo, "paid")
			require.Error(t, err)
			unchanged, err := model.GetEnterpriseTrial(user.Id)
			require.NoError(t, err)
			assert.Equal(t, "trial", unchanged.Status)
			require.NoError(t, db.First(&sub, sub.Id).Error)
			assert.Equal(t, "active", sub.Status)
			require.NoError(t, db.Callback().Create().Remove("trial-conversion-event-failure"))
			bindingInput := model.EnterpriseTrialConversion{UserId: user.Id, TradeNo: receipt.TradeNo, OperationId: strings.Repeat("2", 32), FormalGroup: "paid"}
			boundContext, err := common.Marshal(bindingInput)
			require.NoError(t, err)
			binding, err := service.BindVerificationOperation(service.VerificationOperation{Scope: service.VerificationScopeEnterpriseTrialConvert, Context: boundContext})
			require.NoError(t, err)
			proof, _, err := service.IssueSecurityProof(adminIdentity, "password", binding)
			require.NoError(t, err)
			request := httptest.NewRequest("POST", "https://example.invalid/api/enterprise/trials/convert", strings.NewReader(convertBody))
			request.Header.Set("Content-Type", "application/json")
			request.Header.Set("Origin", origin)
			request.Header.Set("Authorization", "Bearer "+adminSession.AccessToken)
			request.Header.Set("Idempotency-Key", strings.Repeat("2", 32))
			request.Header.Set("X-Security-Proof", proof)
			for _, mutation := range []string{"receipt", "target", "operation", "group"} {
				t.Setenv("ENTERPRISE_FORMAL_GROUP", "paid")
				wrong := request.Clone(request.Context())
				body := convertBody
				if mutation == "receipt" {
					body = strings.Replace(body, receipt.TradeNo, "different-receipt", 1)
				}
				if mutation == "target" {
					body = fmt.Sprintf(`{"user_id":%d,"trade_no":%q}`, user.Id+1, receipt.TradeNo)
				}
				if mutation == "group" {
					t.Setenv("ENTERPRISE_FORMAL_GROUP", "default")
				}
				if mutation == "operation" {
					wrong.Header.Set("Idempotency-Key", strings.Repeat("3", 32))
				}
				wrong.Body = io.NopCloser(strings.NewReader(body))
				denied := httptest.NewRecorder()
				engine.ServeHTTP(denied, wrong)
				require.Equal(t, 403, denied.Code, mutation)
			}
			t.Setenv("ENTERPRISE_FORMAL_GROUP", "paid")
			response = httptest.NewRecorder()
			engine.ServeHTTP(response, request)
			require.Equal(t, 200, response.Code, response.Body.String())
			replay := request.Clone(request.Context())
			replay.Body = io.NopCloser(strings.NewReader(convertBody))
			response = httptest.NewRecorder()
			engine.ServeHTTP(response, replay)
			require.Equal(t, 403, response.Code, "spent proof cannot be replayed even for an idempotent operation")
			converted, err := model.ConvertEnterpriseTrial(adminIdentity, user.Id, strings.Repeat("2", 32), receipt.TradeNo, "paid")
			require.NoError(t, err)
			formalSelf := readState(userSession.AccessToken, selfPath, "formal")
			assert.NotContains(t, formalSelf, receipt.TradeNo)
			assert.Contains(t, formalSelf, `"amount_remaining":0`)

			assert.Equal(t, "formal", converted.Status)
			_, err = model.ConvertEnterpriseTrial(adminIdentity, user.Id, strings.Repeat("2", 32), receipt.TradeNo, "paid")
			require.NoError(t, err)
			require.NoError(t, db.First(&actualUser, user.Id).Error)
			assert.Equal(t, 100000, actualUser.Quota)
			assert.Equal(t, "paid", actualUser.Group)
			require.NoError(t, db.First(&sub, sub.Id).Error)
			assert.Equal(t, "cancelled", sub.Status)
			assert.Equal(t, int64(40), sub.AmountUsed)
			_, err = model.ExpireDueSubscriptions(100)
			require.NoError(t, err)
			require.NoError(t, db.First(&actualUser, user.Id).Error)
			assert.Equal(t, "paid", actualUser.Group)
			t.Setenv("ENTERPRISE_TRIAL_ENABLED", "false")
			_, err = model.ValidateEnterpriseTrialAccess(concurrent.Id)
			assert.ErrorIs(t, err, model.ErrEnterpriseTrialDenied)
			// Check middleware, not just the model's helper: even a free/unsupported
			// request cannot reach its handler after the policy is closed.
			engine.POST("/pg/chat/completions", middleware.UserAuth(), func(c *gin.Context) { c.Status(200) })
			assert.Equal(t, 200, onboardingRequest(engine, "POST", "/pg/chat/completions", `{}`, userSession.AccessToken, "", origin).Code)
			concurrentSession, err := service.CreateLoginSession(concurrent.Id, "password", "127.0.0.1", "fixture")
			require.NoError(t, err)
			assert.Equal(t, 403, onboardingRequest(engine, "POST", "/pg/chat/completions", `{}`, concurrentSession.AccessToken, "", origin).Code)
		})
	}
}
