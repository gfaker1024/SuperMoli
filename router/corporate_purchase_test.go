package router

import (
	"errors"
	"fmt"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/controller"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

type corporateFixture struct {
	db       *gorm.DB
	engine   *gin.Engine
	admins   []service.AuthIdentity
	tokens   []string
	owners   []int
	password string
}

func newCorporateFixture(t *testing.T, kind string) *corporateFixture {
	t.Helper()
	db := onboardingTestDB(t, kind)
	require.NoError(t, db.AutoMigrate(&model.CorporatePurchase{}, &model.TopUp{}, &model.Log{}, &model.TwoFA{}, &model.PasskeyCredential{}))
	previousDB, previousLog := model.DB, model.LOG_DB
	mainType, logType := common.MainDatabaseType(), common.LogDatabaseType()
	redis, secure, critical := common.RedisEnabled, common.SessionCookieSecure, common.CriticalRateLimitEnable
	secret, trusted := common.SessionSecret, common.SessionCookieTrustedURLs
	quotaUnit, passwordLogin, encryption := common.QuotaPerUnit, common.PasswordLoginEnabled, common.PasswordLoginEncryptionEnabled
	payment := operation_setting.GetPaymentSetting()
	previousPayment := *payment
	model.DB, model.LOG_DB = db, db
	common.SetDatabaseTypes(common.DatabaseType(kind), common.DatabaseType(kind))
	common.RedisEnabled, common.SessionCookieSecure, common.CriticalRateLimitEnable = false, true, false
	common.SessionSecret, common.SessionCookieTrustedURLs = "corporate-fixture-session-secret", nil
	common.QuotaPerUnit, common.PasswordLoginEnabled, common.PasswordLoginEncryptionEnabled = 500000, true, false
	payment.ComplianceConfirmed, payment.ComplianceTermsVersion = true, operation_setting.CurrentComplianceTermsVersion
	t.Cleanup(func() {
		model.DB, model.LOG_DB = previousDB, previousLog
		common.SetDatabaseTypes(mainType, logType)
		common.RedisEnabled, common.SessionCookieSecure, common.CriticalRateLimitEnable = redis, secure, critical
		common.SessionSecret, common.SessionCookieTrustedURLs = secret, trusted
		common.QuotaPerUnit, common.PasswordLoginEnabled, common.PasswordLoginEncryptionEnabled = quotaUnit, passwordLogin, encryption
		*payment = previousPayment
	})
	t.Setenv("CORPORATE_PURCHASE_ENABLED", "true")
	t.Setenv("CORPORATE_PURCHASE_ACCOUNTS", "corp-cny-01")
	f := &corporateFixture{db: db, engine: gin.New(), password: "Synthetic corporate phrase 246!"}
	registerOnboardingInviteRoutes(f.engine.Group("/api"))
	f.engine.POST("/api/user/topup/complete", middleware.AdminAuth(), controller.AdminCompleteTopUp)
	for n := range 2 {
		hash, err := common.Password2Hash(f.password)
		require.NoError(t, err)
		admin := &model.User{Username: fmt.Sprintf("finance-admin-%d", n), AffCode: fmt.Sprintf("finadm%d", n), Password: hash,
			Role: common.RoleAdminUser, Status: common.UserStatusEnabled, AuthVersion: 1}
		require.NoError(t, db.Create(admin).Error)
		login, err := service.CreateLoginSession(admin.Id, "password", "127.0.0.1", "fixture")
		require.NoError(t, err)
		identity, _, err := service.ParseDashboardAccessToken(login.AccessToken)
		require.NoError(t, err)
		f.admins, f.tokens = append(f.admins, identity), append(f.tokens, login.AccessToken)
		owner, _ := seedTrialCustomer(t, db, 71+n, time.Now().Unix())
		f.owners = append(f.owners, owner.Id)
	}
	return f
}

func (f *corporateFixture) quote(t *testing.T, n, owner int) *model.CorporatePurchase {
	t.Helper()
	result, err := model.CreateCorporatePurchase(f.admins[0].UserID, fmt.Sprintf("%032x", n), model.CorporatePurchaseQuote{
		BusinessNo: fmt.Sprintf("BUY-%d", n), UserId: owner, CNYFen: 73001, NativeUnits: 100,
		QuoteVersion: "CONTRACT-V1", ReceivingAccount: "corp-cny-01"})
	require.NoError(t, err)
	return result
}

func corporateConfirmation(order *model.CorporatePurchase, n int) model.CorporatePurchaseConfirmation {
	return model.CorporatePurchaseConfirmation{PurchaseId: order.PublicId, OperationId: fmt.Sprintf("%032x", n),
		PaidCNYFen: order.CNYFen, ReceivingAccount: order.ReceivingAccount, ReceiptReference: fmt.Sprintf("BANK-%d", n)}
}

func (f *corporateFixture) quota(t *testing.T, id int) int {
	t.Helper()
	var user model.User
	require.NoError(t, f.db.First(&user, id).Error)
	return user.Quota
}

func (f *corporateFixture) proof(t *testing.T, input any, scope string) string {
	t.Helper()
	context, err := common.Marshal(input)
	require.NoError(t, err)
	proof, err := service.VerifySecurityInput(f.admins[0], service.VerificationInput{
		Scope: scope, Context: context, Method: service.VerificationMethodPassword, Password: f.password})
	require.NoError(t, err)
	return proof.ProofToken
}

func (f *corporateFixture) request(t *testing.T, method, path string, input any, token, operation, proof string) *httptest.ResponseRecorder {
	t.Helper()
	body, err := common.Marshal(input)
	require.NoError(t, err)
	request := httptest.NewRequest(method, "https://example.invalid"+path, strings.NewReader(string(body)))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Origin", "https://example.invalid")
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("Idempotency-Key", operation)
	request.Header.Set("X-Security-Proof", proof)
	response := httptest.NewRecorder()
	f.engine.ServeHTTP(response, request)
	return response
}

func TestCorporatePurchaseAPIContracts(t *testing.T) {
	gin.SetMode(gin.TestMode)
	require.NoError(t, i18n.Init())
	for _, kind := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(kind, func(t *testing.T) {
			f := newCorporateFixture(t, kind)
			path := "/api/corporate/purchases"
			quote := model.CorporatePurchaseQuote{BusinessNo: "CONTRACT-001", UserId: f.owners[0], CNYFen: 73001,
				NativeUnits: 100, QuoteVersion: "PRICE-V1", ReceivingAccount: "corp-cny-01"}
			op := strings.Repeat("a", 32)
			t.Setenv("CORPORATE_PURCHASE_ENABLED", "false")
			assert.Equal(t, 404, f.request(t, "GET", path+"/config", nil, f.tokens[0], "", "").Code)
			assert.Equal(t, 404, f.request(t, "POST", path, quote, f.tokens[0], op, "").Code)
			t.Setenv("CORPORATE_PURCHASE_ENABLED", "true")
			common.SessionCookieSecure = false
			assert.Equal(t, 503, f.request(t, "GET", path+"/config", nil, f.tokens[0], "", "").Code)
			assert.Equal(t, 503, f.request(t, "POST", path, quote, f.tokens[0], op, "").Code)
			var created int64
			require.NoError(t, f.db.Model(&model.CorporatePurchase{}).Count(&created).Error)
			assert.Zero(t, created, "A failed configuration gate must stop every downstream handler")
			common.SessionCookieSecure = true
			ownerLogin, err := service.CreateLoginSession(f.owners[0], "password", "127.0.0.1", "fixture")
			require.NoError(t, err)
			pat := model.AccessTokenPrefix + strings.Repeat("p", 64)
			require.NoError(t, f.db.Create(&model.UserAccessToken{UserId: f.admins[0].UserID, Name: "fixture", TokenHash: model.AccessTokenFingerprint(pat), ExpiresAt: time.Now().Add(time.Hour).Unix(), Scopes: `["billing:write"]`}).Error)
			for _, credential := range []struct {
				token  string
				status int
			}{{"", 401}, {ownerLogin.AccessToken, 403}, {pat, 403}, {"sk-invalid", 401}} {
				assert.Equal(t, credential.status, f.request(t, "POST", path, quote, credential.token, op, "").Code)
				assert.Equal(t, credential.status, f.request(t, "GET", path, nil, credential.token, "", "").Code)
				assert.Equal(t, credential.status, f.request(t, "GET", path+"/config", nil, credential.token, "", "").Code)
			}
			t.Setenv("CORPORATE_PURCHASE_ACCOUNTS", "corp-cny-01, corp-cny-01,https://secret.invalid,corp-cny-02,INVALID")
			t.Setenv("ENTERPRISE_FORMAL_GROUP", "auto")
			config := f.request(t, "GET", path+"/config", nil, f.tokens[0], "", "")
			require.Equal(t, 200, config.Code)
			var configuration struct {
				Data struct {
					Accounts     []string `json:"receiving_accounts"`
					Group        string   `json:"formal_group"`
					PaymentReady bool     `json:"payment_ready"`
				} `json:"data"`
			}
			require.NoError(t, common.Unmarshal(config.Body.Bytes(), &configuration))
			assert.Equal(t, []string{"corp-cny-01", "corp-cny-02"}, configuration.Data.Accounts)
			assert.Empty(t, configuration.Data.Group)
			assert.True(t, configuration.Data.PaymentReady)
			assert.Contains(t, config.Header().Get("Cache-Control"), "no-store")
			t.Setenv("ENTERPRISE_FORMAL_GROUP", "default")
			paymentConfig := operation_setting.GetPaymentSetting()
			paymentConfig.ComplianceConfirmed = false
			config = f.request(t, "GET", path+"/config", nil, f.tokens[0], "", "")
			require.Equal(t, 200, config.Code, "Read-only configuration does not confirm payment compliance")
			require.NoError(t, common.Unmarshal(config.Body.Bytes(), &configuration))
			assert.Equal(t, "default", configuration.Data.Group)
			assert.False(t, configuration.Data.PaymentReady)
			paymentConfig.ComplianceConfirmed = true
			t.Setenv("CORPORATE_PURCHASE_ACCOUNTS", "corp-cny-01")
			payload, err := common.Marshal(quote)
			require.NoError(t, err)
			for _, origin := range []string{"https://evil.invalid", "null", ""} {
				assert.Equal(t, 403, onboardingRequest(f.engine, "POST", path, string(payload), f.tokens[0], op, origin).Code)
			}
			for _, mutate := range []func(*model.CorporatePurchaseQuote){
				func(q *model.CorporatePurchaseQuote) { q.NativeUnits = 0 },
				func(q *model.CorporatePurchaseQuote) { q.NativeUnits = -1 },
				func(q *model.CorporatePurchaseQuote) { q.NativeUnits = common.MaxWalletQuota },
				func(q *model.CorporatePurchaseQuote) { q.CNYFen = 0 },
				func(q *model.CorporatePurchaseQuote) { q.CNYFen = common.MaxWalletQuota + 1 },
				func(q *model.CorporatePurchaseQuote) { q.QuoteVersion = "" },
			} {
				invalid := quote
				mutate(&invalid)
				response := f.request(t, "POST", path, invalid, f.tokens[0], op, "")
				assert.Equal(t, 400, response.Code, "invalid quote: %+v; response: %s", invalid, response.Body.String())
			}
			assert.Equal(t, 400, f.request(t, "POST", path, quote, f.tokens[0], "", "").Code)
			response := f.request(t, "POST", path, quote, f.tokens[0], op, "")
			require.Equal(t, 200, response.Code, response.Body.String())
			var decoded struct{ Data model.CorporatePurchase }
			require.NoError(t, common.Unmarshal(response.Body.Bytes(), &decoded))
			order := decoded.Data
			assert.Equal(t, 50000000, order.NativeQuota)
			assert.Nil(t, model.GetTopUpByTradeNo(order.TradeNo))
			blocked := f.request(t, "POST", "/api/user/topup/complete", map[string]string{"trade_no": order.TradeNo}, f.tokens[0], "", "")
			assert.Contains(t, blocked.Body.String(), `"success":false`)
			assert.Equal(t, 100000, f.quota(t, order.UserId))
			assert.Equal(t, 200, f.request(t, "POST", path, quote, f.tokens[0], op, "").Code)
			changed := quote
			changed.CNYFen++
			assert.Equal(t, 409, f.request(t, "POST", path, changed, f.tokens[0], op, "").Code)
			assert.Equal(t, 409, f.request(t, "POST", path, quote, f.tokens[0], strings.Repeat("b", 32), "").Code)
			payment := corporateConfirmation(&order, 101)
			confirmPath := path + "/" + order.PublicId + "/confirm"
			assert.Equal(t, 403, f.request(t, "POST", confirmPath, payment, f.tokens[0], payment.OperationId, "").Code)
			proof := f.proof(t, payment, service.VerificationScopeCorporatePurchaseConfirm)
			wrong := payment
			wrong.PaidCNYFen--
			assert.Equal(t, 403, f.request(t, "POST", confirmPath, wrong, f.tokens[0], payment.OperationId, proof).Code)
			partialProof := f.proof(t, wrong, service.VerificationScopeCorporatePurchaseConfirm)
			assert.Equal(t, 409, f.request(t, "POST", confirmPath, wrong, f.tokens[0], payment.OperationId, partialProof).Code)
			common.QuotaPerUnit = 250000 // Quote must keep its original conversion snapshot.
			confirmed := f.request(t, "POST", confirmPath, payment, f.tokens[0], payment.OperationId, proof)
			require.Equal(t, 200, confirmed.Code, confirmed.Body.String())
			common.QuotaPerUnit = 500000
			assert.Equal(t, 50100000, f.quota(t, order.UserId))
			assert.Equal(t, 403, f.request(t, "POST", confirmPath, payment, f.tokens[0], payment.OperationId, proof).Code)
			assert.Equal(t, 200, f.request(t, "POST", confirmPath, payment, f.tokens[0], payment.OperationId, f.proof(t, payment, service.VerificationScopeCorporatePurchaseConfirm)).Code)
			receipt := model.GetTopUpByTradeNo(order.TradeNo)
			require.NotNil(t, receipt)
			assert.Equal(t, model.PaymentProviderBankTransfer, receipt.PaymentProvider)
			assert.Equal(t, int64(100), receipt.Amount)
			assert.InDelta(t, 730.01, receipt.Money, 0.000001)
			assert.Equal(t, "success", receipt.Status)
			assert.Equal(t, 409, f.request(t, "POST", path+"/"+order.PublicId+"/cancel", nil, f.tokens[0], op, "").Code)
			assert.Equal(t, 200, f.request(t, "GET", path+"?operation_id="+op, nil, f.tokens[0], "", "").Code)
			assert.Equal(t, 403, f.request(t, "GET", path+"/"+order.PublicId, nil, ownerLogin.AccessToken, "", "").Code)
			// Repeated migrations must preserve the confirmed receipt and nullable unique fields.
			pending := f.quote(t, 203, f.owners[1])
			for range 2 {
				require.NoError(t, f.db.AutoMigrate(&model.CorporatePurchase{}))
			}
			stored, err := model.GetCorporatePurchase(order.PublicId)
			require.NoError(t, err)
			assert.Equal(t, "confirmed", stored.Status)
			assert.Equal(t, "BANK-101", stored.ReceiptReference)
			cancelled, err := model.CancelCorporatePurchase(f.admins[0].UserID, pending.PublicId, op)
			require.NoError(t, err)
			assert.Equal(t, "cancelled", cancelled.Status)
			_, err = model.ConfirmCorporatePurchase(f.admins[0], corporateConfirmation(pending, 204), "fixture")
			assert.ErrorIs(t, err, model.ErrCorporatePurchaseConflict)
			expiring := f.quote(t, 205, f.owners[1])
			expiringInput := corporateConfirmation(expiring, 206)
			expiredProof := f.proof(t, expiringInput, service.VerificationScopeCorporatePurchaseConfirm)
			require.NoError(t, f.db.Model(&model.AuthFlow{}).Where("purpose = ? AND consumed_at IS NULL", model.AuthFlowPurposeSecurityProof).Update("expires_at", time.Now().Add(-time.Hour)).Error)
			assert.Equal(t, 403, f.request(t, "POST", path+"/"+expiring.PublicId+"/confirm", expiringInput, f.tokens[0], expiringInput.OperationId, expiredProof).Code)
			context, err := common.Marshal(service.AdminUserManageContext{UserID: f.owners[1], Action: "disable"})
			require.NoError(t, err)
			wrongScope, err := service.VerifySecurityInput(f.admins[0], service.VerificationInput{Method: service.VerificationMethodPassword,
				Password: f.password, Scope: service.VerificationScopeAdminUserManage, Context: context})
			require.NoError(t, err)
			assert.Equal(t, 403, f.request(t, "POST", path+"/"+expiring.PublicId+"/confirm", expiringInput, f.tokens[0], expiringInput.OperationId, wrongScope.ProofToken).Code)
			assert.Equal(t, 100000, f.quota(t, f.owners[1]))
			require.NoError(t, f.db.Create(&model.TwoFA{UserId: f.admins[0].UserID, Secret: "owned-fixture-only", IsEnabled: true}).Error)
			_, err = service.RequireVerificationMethod(f.admins[0], service.VerificationScopeCorporatePurchaseConfirm, service.VerificationMethodPassword)
			assert.ErrorIs(t, err, service.ErrProofMethod, "Enrolled factors must not fall back to password")
		})
	}
}

func TestCorporatePurchaseAtomicityAndConcurrency(t *testing.T) {
	gin.SetMode(gin.TestMode)
	require.NoError(t, i18n.Init())
	for _, kind := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(kind, func(t *testing.T) {
			f := newCorporateFixture(t, kind)
			for n, table := range []string{"corporate_purchases", "top_ups", "users"} {
				t.Run(table+"_rollback", func(t *testing.T) {
					order := f.quote(t, 300+n, f.owners[0])
					input := corporateConfirmation(order, 400+n)
					before := f.quota(t, order.UserId)
					fault := func(tx *gorm.DB) {
						if tx.Statement.Table != table {
							return
						}
						if table == "users" {
							fields, ok := tx.Statement.Dest.(map[string]any)
							if !ok || fields["quota"] == nil {
								return
							}
						}
						tx.AddError(errors.New("owned corporate settlement fault"))
					}
					require.NoError(t, f.db.Callback().Create().Before("gorm:create").Register("corporate_fault", fault))
					require.NoError(t, f.db.Callback().Update().Before("gorm:update").Register("corporate_fault", fault))
					_, err := model.ConfirmCorporatePurchase(f.admins[0], input, "fixture")
					require.Error(t, err)
					require.NoError(t, f.db.Callback().Create().Remove("corporate_fault"))
					require.NoError(t, f.db.Callback().Update().Remove("corporate_fault"))
					assert.Equal(t, before, f.quota(t, order.UserId))
					assert.Nil(t, model.GetTopUpByTradeNo(order.TradeNo))
					stored, err := model.GetCorporatePurchase(order.PublicId)
					require.NoError(t, err)
					assert.Equal(t, "pending", stored.Status)
					assert.Nil(t, stored.ReceiptDigest)
					_, err = model.ConfirmCorporatePurchase(f.admins[0], input, "fixture")
					require.NoError(t, err)
					_, err = model.ConfirmCorporatePurchase(f.admins[0], input, "fixture")
					require.NoError(t, err)
					assert.Equal(t, before+order.NativeQuota, f.quota(t, order.UserId))
				})
			}
			orders := []*model.CorporatePurchase{f.quote(t, 501, f.owners[0]), f.quote(t, 502, f.owners[1])}
			before := f.quota(t, f.owners[0]) + f.quota(t, f.owners[1])
			results := make(chan error, 2)
			var group sync.WaitGroup
			for n := range 2 {
				group.Go(func() {
					input := corporateConfirmation(orders[n], 600+n)
					input.ReceiptReference = "SAME-BANK-RECEIPT"
					_, err := model.ConfirmCorporatePurchase(f.admins[n], input, "fixture")
					results <- err
				})
			}
			group.Wait()
			close(results)
			var succeeded, conflicted int
			for err := range results {
				if err == nil {
					succeeded++
				} else if errors.Is(err, model.ErrCorporatePurchaseConflict) {
					conflicted++
				} else {
					t.Errorf("unexpected settlement result: %v", err)
				}
			}
			assert.Equal(t, 1, succeeded)
			assert.Equal(t, 1, conflicted)
			assert.Equal(t, before+orders[0].NativeQuota, f.quota(t, f.owners[0])+f.quota(t, f.owners[1]))
			// Distinct invoices for the same customer cannot lose a credit.
			sameOwner := []*model.CorporatePurchase{f.quote(t, 651, f.owners[1]), f.quote(t, 652, f.owners[1])}
			ownerBefore := f.quota(t, f.owners[1])
			credits := make(chan error, 2)
			for n := range 2 {
				group.Go(func() {
					_, err := model.ConfirmCorporatePurchase(f.admins[n], corporateConfirmation(sameOwner[n], 660+n), "fixture")
					credits <- err
				})
			}
			group.Wait()
			for range 2 {
				require.NoError(t, <-credits)
			}
			assert.Equal(t, ownerBefore+sameOwner[0].NativeQuota+sameOwner[1].NativeQuota, f.quota(t, f.owners[1]))
			// Capacity failure leaves both the bank reference and native receipt unclaimed.
			capacity := f.quote(t, 670, f.owners[1])
			require.NoError(t, f.db.Model(&model.User{}).Where("id = ?", capacity.UserId).Update("quota", common.MaxWalletQuota).Error)
			_, err := model.ConfirmCorporatePurchase(f.admins[0], corporateConfirmation(capacity, 671), "fixture")
			assert.ErrorIs(t, err, model.ErrTopUpQuotaLimitExceeded)
			assert.Nil(t, model.GetTopUpByTradeNo(capacity.TradeNo))
			stored, err := model.GetCorporatePurchase(capacity.PublicId)
			require.NoError(t, err)
			assert.Equal(t, "pending", stored.Status)
			assert.Nil(t, stored.ReceiptDigest)
			require.NoError(t, f.db.Model(&model.User{}).Where("id = ?", capacity.UserId).Update("quota", 100000).Error)
			// Cancellation and confirmation share one state transition, never a refund.
			racing := f.quote(t, 680, f.owners[1])
			outcomes := make(chan error, 2)
			group.Go(func() {
				_, err := model.CancelCorporatePurchase(f.admins[0].UserID, racing.PublicId, fmt.Sprintf("%032x", 681))
				outcomes <- err
			})
			group.Go(func() {
				_, err := model.ConfirmCorporatePurchase(f.admins[1], corporateConfirmation(racing, 682), "fixture")
				outcomes <- err
			})
			group.Wait()
			var winners int
			for range 2 {
				if err := <-outcomes; err == nil {
					winners++
				} else {
					assert.ErrorIs(t, err, model.ErrCorporatePurchaseConflict)
				}
			}
			assert.Equal(t, 1, winners)
			stored, err = model.GetCorporatePurchase(racing.PublicId)
			require.NoError(t, err)
			if stored.Status == "confirmed" {
				assert.Equal(t, 100000+racing.NativeQuota, f.quota(t, racing.UserId))
				require.NotNil(t, model.GetTopUpByTradeNo(racing.TradeNo))
			} else {
				assert.Equal(t, "cancelled", stored.Status)
				assert.Equal(t, 100000, f.quota(t, racing.UserId))
				assert.Nil(t, model.GetTopUpByTradeNo(racing.TradeNo))
			}
			// Financial authority must be rechecked inside the settlement transaction.
			denied := f.quote(t, 701, f.owners[0])
			require.NoError(t, f.db.Model(&model.User{}).Where("id = ?", f.admins[0].UserID).Update("auth_version", 2).Error)
			_, err = model.ConfirmCorporatePurchase(f.admins[0], corporateConfirmation(denied, 702), "fixture")
			assert.ErrorIs(t, err, model.ErrCorporatePurchaseDenied)
			// An unavailable audit database cannot turn a committed credit into a failed payment.
			broken, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
			require.NoError(t, err)
			connection, err := broken.DB()
			require.NoError(t, err)
			require.NoError(t, connection.Close())
			model.LOG_DB = broken
			paid, err := model.ConfirmCorporatePurchase(f.admins[1], corporateConfirmation(denied, 703), "fixture")
			model.LOG_DB = f.db
			require.NoError(t, err)
			assert.Equal(t, "confirmed", paid.Status)
		})
	}
}

func TestEnterpriseFormalPurchaseLifecycle(t *testing.T) {
	gin.SetMode(gin.TestMode)
	require.NoError(t, i18n.Init())
	for _, kind := range []string{"sqlite", "mysql", "postgres"} {
		for _, state := range []string{"ungranted", "ungranted_expired", "trial", "trial_expired"} {
			t.Run(kind+"/"+state, func(t *testing.T) {
				f := newCorporateFixture(t, kind)
				require.NoError(t, f.db.AutoMigrate(&model.SubscriptionPlan{}, &model.UserSubscription{}, &model.SubscriptionPreConsumeRecord{}, &model.SubscriptionOrder{}))
				previous := ratio_setting.GroupRatio2JSONString()
				require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(`{"default":1,"trial":1,"paid":1}`))
				t.Cleanup(func() { require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(previous)) })
				t.Setenv("ENTERPRISE_FORMAL_GROUP", "paid")
				t.Setenv("ENTERPRISE_TRIAL_ENABLED", "false")
				var invite model.OnboardingInvite
				require.NoError(t, f.db.Where("used_by = ?", f.owners[0]).Take(&invite).Error)
				if state == "ungranted_expired" {
					invite.UsedAt = time.Now().Unix() - 15*86400
					require.NoError(t, f.db.Model(&invite).Update("used_at", invite.UsedAt).Error)
				}
				var trial *model.EnterpriseTrial
				if strings.HasPrefix(state, "trial") {
					t.Setenv("ENTERPRISE_TRIAL_ENABLED", "true")
					plan := &model.SubscriptionPlan{Title: "owned trial", DurationUnit: "day", DurationValue: 14, TotalAmount: 50000, QuotaResetPeriod: "never", MaxPurchasePerUser: 1, UpgradeGroup: "trial", AllowWalletOverflow: common.GetPointer(false), AllowBalancePay: common.GetPointer(false)}
					require.NoError(t, f.db.Create(plan).Error)
					require.NoError(t, f.db.Model(plan).Update("enabled", false).Error)
					var err error
					trial, err = model.GrantEnterpriseTrial(f.admins[0].UserID, f.owners[0], invite.PublicId, "formal-company", strings.Repeat("f", 32), model.EnterpriseTrialPolicy{PlanId: plan.Id, Group: "trial", Models: []string{"fixture-text"}})
					require.NoError(t, err)
					require.NoError(t, f.db.Model(&model.UserSubscription{}).Where("id = ?", *trial.SubscriptionId).Update("amount_used", 123).Error)
					if state == "trial_expired" {
						require.NoError(t, f.db.Model(trial).Update("expires_at", 1).Error)
						require.NoError(t, f.db.Model(&model.UserSubscription{}).Where("id = ?", *trial.SubscriptionId).Update("end_time", 1).Error)
					}
				}
				order := f.quote(t, 800, f.owners[0])
				input := model.EnterpriseFormalActivation{PurchaseId: order.PublicId, UserId: order.UserId, CustomerRef: "formal-company", OperationId: strings.Repeat("a", 32), FormalGroup: "paid"}
				path := "/api/corporate/purchases/" + order.PublicId + "/activate"
				assert.Equal(t, 401, f.request(t, "POST", path, input, "", input.OperationId, "").Code)
				login, err := service.CreateLoginSession(order.UserId, "password", "fixture", "fixture")
				require.NoError(t, err)
				assert.Equal(t, 403, f.request(t, "POST", path, input, login.AccessToken, input.OperationId, "").Code)
				assert.Equal(t, 200, f.request(t, "GET", path[:len(path)-len("activate")]+"admission", nil, f.tokens[0], "", "").Code)
				assert.Equal(t, 403, f.request(t, "GET", path[:len(path)-len("activate")]+"admission", nil, login.AccessToken, "", "").Code)
				assert.Equal(t, 403, f.request(t, "POST", path, input, f.tokens[0], input.OperationId, "").Code)
				assert.Equal(t, 403, f.request(t, "POST", path, input, f.tokens[0], input.OperationId, f.proof(t, input, service.VerificationScopeCorporatePurchaseActivate)).Code, "pending procurement cannot grant admission")
				_, err = model.ConfirmCorporatePurchase(f.admins[0], corporateConfirmation(order, 801), "fixture")
				require.NoError(t, err)
				paid := f.quota(t, order.UserId)
				var other model.EnterpriseFormalActivation = input
				other.UserId = f.owners[1]
				assert.Equal(t, 403, f.request(t, "POST", path, other, f.tokens[0], input.OperationId, f.proof(t, other, service.VerificationScopeCorporatePurchaseActivate)).Code)
				expiredProof := f.proof(t, input, service.VerificationScopeCorporatePurchaseActivate)
				require.NoError(t, f.db.Model(&model.AuthFlow{}).Where("purpose = ? AND consumed_at IS NULL", model.AuthFlowPurposeSecurityProof).Update("expires_at", time.Now().Add(-time.Hour)).Error)
				assert.Equal(t, 403, f.request(t, "POST", path, input, f.tokens[0], input.OperationId, expiredProof).Code)
				wrongProof := f.proof(t, corporateConfirmation(order, 803), service.VerificationScopeCorporatePurchaseConfirm)
				assert.Equal(t, 403, f.request(t, "POST", path, input, f.tokens[0], input.OperationId, wrongProof).Code)
				token := f.proof(t, input, service.VerificationScopeCorporatePurchaseActivate)
				other = input
				other.CustomerRef = "other-company"
				assert.Equal(t, 403, f.request(t, "POST", path, other, f.tokens[0], input.OperationId, token).Code)
				response := f.request(t, "POST", path, input, f.tokens[0], input.OperationId, token)
				require.Equal(t, 200, response.Code, response.Body.String())
				assert.Equal(t, 403, f.request(t, "POST", path, input, f.tokens[0], input.OperationId, token).Code)
				assert.Equal(t, 200, f.request(t, "POST", path, input, f.tokens[0], input.OperationId, f.proof(t, input, service.VerificationScopeCorporatePurchaseActivate)).Code)
				other = input
				other.OperationId = strings.Repeat("b", 32)
				assert.Equal(t, 409, f.request(t, "POST", path, other, f.tokens[0], other.OperationId, f.proof(t, other, service.VerificationScopeCorporatePurchaseActivate)).Code)
				assert.Equal(t, paid, f.quota(t, order.UserId), "formal admission never adds funds")
				state := f.request(t, "GET", path[:len(path)-len("activate")]+"admission", nil, f.tokens[0], "", "")
				require.Equal(t, 200, state.Code)
				assert.Contains(t, state.Body.String(), `"state":"formal"`)
				stored, err := model.GetEnterpriseTrial(order.UserId)
				require.NoError(t, err)
				require.NotNil(t, stored)
				assert.Equal(t, "formal", stored.Status)
				assert.Equal(t, invite.UsedAt, stored.ActivatedAt)
				assert.Equal(t, order.TradeNo, stored.ConversionRef)
				if trial == nil {
					assert.Nil(t, stored.SubscriptionId)
					assert.Zero(t, stored.PlanId)
					assert.Zero(t, stored.GrantedAt)
					assert.Zero(t, stored.ExpiresAt)
					var count int64
					require.NoError(t, f.db.Model(&model.UserSubscription{}).Where("user_id = ?", order.UserId).Count(&count).Error)
					assert.Zero(t, count)
				} else {
					var sub model.UserSubscription
					require.NoError(t, f.db.First(&sub, *trial.SubscriptionId).Error)
					assert.Equal(t, "cancelled", sub.Status)
					assert.Equal(t, int64(123), sub.AmountUsed)
					assert.Equal(t, int64(50000), sub.AmountTotal)
				}
				_, err = model.ValidateEnterpriseTrialAccess(order.UserId)
				require.NoError(t, err)
				var user model.User
				require.NoError(t, f.db.First(&user, order.UserId).Error)
				assert.Equal(t, "paid", user.Group)
				var receipts int64
				require.NoError(t, f.db.Model(&model.TopUp{}).Where("trade_no = ?", order.TradeNo).Count(&receipts).Error)
				assert.Equal(t, int64(1), receipts)
				require.NoError(t, f.db.Model(&user).Update("quota", 0).Error)
				_, err = model.ActivateEnterpriseFormal(f.admins[0], input)
				require.NoError(t, err, "already-finished admission can be queried after funds are spent")
			})
		}
	}
}

func TestEnterpriseFormalAtomicity(t *testing.T) {
	for _, kind := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(kind, func(t *testing.T) {
			f := newCorporateFixture(t, kind)
			require.NoError(t, f.db.AutoMigrate(&model.SubscriptionPlan{}, &model.UserSubscription{}, &model.SubscriptionOrder{}))
			order := f.quote(t, 900, f.owners[0])
			_, err := model.ConfirmCorporatePurchase(f.admins[0], corporateConfirmation(order, 901), "fixture")
			require.NoError(t, err)
			paid := f.quota(t, order.UserId)
			input := model.EnterpriseFormalActivation{PurchaseId: order.PublicId, UserId: order.UserId, CustomerRef: "atomic-company", OperationId: strings.Repeat("c", 32), FormalGroup: "paid"}
			for _, table := range []string{"users", "enterprise_trials", "onboarding_invite_events"} {
				fault := func(tx *gorm.DB) {
					if tx.Statement.Table != table {
						return
					}
					if table == "users" {
						fields, ok := tx.Statement.Dest.(map[string]any)
						if !ok || fields["group"] == nil {
							return
						}
					}
					tx.AddError(errors.New("owned formal admission fault"))
				}
				require.NoError(t, f.db.Callback().Create().Before("gorm:create").Register("formal_fault", fault))
				require.NoError(t, f.db.Callback().Update().Before("gorm:update").Register("formal_fault", fault))
				_, err = model.ActivateEnterpriseFormal(f.admins[0], input)
				require.Error(t, err)
				require.NoError(t, f.db.Callback().Create().Remove("formal_fault"))
				require.NoError(t, f.db.Callback().Update().Remove("formal_fault"))
				trial, err := model.GetEnterpriseTrial(order.UserId)
				require.NoError(t, err)
				assert.Nil(t, trial)
				assert.Equal(t, paid, f.quota(t, order.UserId))
				stored, err := model.GetCorporatePurchase(order.PublicId)
				require.NoError(t, err)
				assert.Equal(t, "confirmed", stored.Status)
				var user model.User
				require.NoError(t, f.db.First(&user, order.UserId).Error)
				assert.Equal(t, "default", user.Group)
			}
			var group sync.WaitGroup
			results := make(chan error, 2)
			for n := range 2 {
				group.Go(func() {
					candidate := input
					candidate.OperationId = fmt.Sprintf("%032x", 950+n)
					_, err := model.ActivateEnterpriseFormal(f.admins[n], candidate)
					results <- err
				})
			}
			group.Wait()
			close(results)
			succeeded, conflict := 0, 0
			for err := range results {
				if err == nil {
					succeeded++
				} else if errors.Is(err, model.ErrEnterpriseTrialConflict) {
					conflict++
				} else {
					t.Error(err)
				}
			}
			assert.Equal(t, 1, succeeded)
			assert.Equal(t, 1, conflict)
			assert.Equal(t, paid, f.quota(t, order.UserId))
			var events int64
			require.NoError(t, f.db.Model(&model.OnboardingInviteEvent{}).Where("action = ?", "formal_activated").Count(&events).Error)
			assert.Equal(t, int64(1), events)
			other := f.quote(t, 960, f.owners[1])
			_, err = model.ConfirmCorporatePurchase(f.admins[0], corporateConfirmation(other, 961), "fixture")
			require.NoError(t, err)
			input.PurchaseId, input.UserId = other.PublicId, other.UserId
			_, err = model.ActivateEnterpriseFormal(f.admins[0], input)
			assert.ErrorIs(t, err, model.ErrEnterpriseTrialConflict, "a company reference cannot open another enterprise")
			plan := &model.SubscriptionPlan{Title: "rollback trial", DurationUnit: "day", DurationValue: 14, TotalAmount: 50000, QuotaResetPeriod: "never", MaxPurchasePerUser: 1, UpgradeGroup: "trial", AllowWalletOverflow: common.GetPointer(false), AllowBalancePay: common.GetPointer(false)}
			require.NoError(t, f.db.Create(plan).Error)
			require.NoError(t, f.db.Model(plan).Update("enabled", false).Error)
			var invite model.OnboardingInvite
			require.NoError(t, f.db.Where("used_by = ?", other.UserId).Take(&invite).Error)
			trial, err := model.GrantEnterpriseTrial(f.admins[0].UserID, other.UserId, invite.PublicId, "second-trial", strings.Repeat("d", 32), model.EnterpriseTrialPolicy{PlanId: plan.Id, Group: "trial", Models: []string{"fixture-text"}})
			require.NoError(t, err)
			input.CustomerRef = "second-trial"
			funded := f.quota(t, other.UserId)
			require.NoError(t, f.db.Callback().Update().Before("gorm:update").Register("subscription_cancel_fault", func(tx *gorm.DB) {
				if tx.Statement.Table == "user_subscriptions" {
					tx.AddError(errors.New("owned cancellation fault"))
				}
			}))
			_, err = model.ActivateEnterpriseFormal(f.admins[0], input)
			require.Error(t, err)
			require.NoError(t, f.db.Callback().Update().Remove("subscription_cancel_fault"))
			storedTrial, err := model.GetEnterpriseTrial(other.UserId)
			require.NoError(t, err)
			assert.Equal(t, "trial", storedTrial.Status)
			var sub model.UserSubscription
			require.NoError(t, f.db.First(&sub, *trial.SubscriptionId).Error)
			assert.Equal(t, "active", sub.Status)
			assert.Equal(t, funded, f.quota(t, other.UserId))
			require.NoError(t, f.db.Model(&model.User{}).Where("id = ?", other.UserId).Update("quota", 0).Error)
			_, err = model.ActivateEnterpriseFormal(f.admins[0], input)
			assert.ErrorIs(t, err, model.ErrEnterpriseTrialDenied)
			require.NoError(t, f.db.Model(&model.User{}).Where("id = ?", other.UserId).Update("quota", funded).Error)
			_, err = model.ActivateEnterpriseFormal(f.admins[0], input)
			require.NoError(t, err)
			assert.Equal(t, funded, f.quota(t, other.UserId))
			require.NoError(t, f.db.Model(&model.User{}).Where("id = ?", f.admins[0].UserID).Update("auth_version", gorm.Expr("auth_version + 1")).Error)
			_, err = model.ActivateEnterpriseFormal(f.admins[0], input)
			assert.ErrorIs(t, err, model.ErrEnterpriseTrialDenied)
		})
	}
}
