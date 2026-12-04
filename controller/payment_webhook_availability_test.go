package controller

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/Calcium-Ion/go-epay/epay"
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/system_setting"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func confirmPaymentComplianceForTest(t *testing.T) {
	t.Helper()
	paymentSetting := operation_setting.GetPaymentSetting()
	originalConfirmed := paymentSetting.ComplianceConfirmed
	originalTermsVersion := paymentSetting.ComplianceTermsVersion
	t.Cleanup(func() {
		paymentSetting.ComplianceConfirmed = originalConfirmed
		paymentSetting.ComplianceTermsVersion = originalTermsVersion
	})
	paymentSetting.ComplianceConfirmed = true
	paymentSetting.ComplianceTermsVersion = operation_setting.CurrentComplianceTermsVersion
}

func TestStripeWebhookRemainsAvailableForIssuedOrders(t *testing.T) {
	confirmPaymentComplianceForTest(t)
	originalAPISecret := setting.StripeApiSecret
	originalWebhookSecret := setting.StripeWebhookSecret
	originalPriceID := setting.StripePriceId
	t.Cleanup(func() {
		setting.StripeApiSecret = originalAPISecret
		setting.StripeWebhookSecret = originalWebhookSecret
		setting.StripePriceId = originalPriceID
	})

	setting.StripeWebhookSecret = ""
	setting.StripeApiSecret = "sk_test_123"
	setting.StripePriceId = "price_123"
	require.False(t, isStripeWebhookEnabled(setting.CurrentStripeConfig()))

	setting.StripeWebhookSecret = "whsec_test"
	require.True(t, isStripeWebhookEnabled(setting.CurrentStripeConfig()))

	setting.StripePriceId = ""
	require.True(t, isStripeWebhookEnabled(setting.CurrentStripeConfig()))
	operation_setting.GetPaymentSetting().ComplianceConfirmed = false
	require.True(t, isStripeWebhookEnabled(setting.CurrentStripeConfig()))
}

func TestCreemWebhookEnabledRequiresTopUpAndWebhookConfig(t *testing.T) {
	confirmPaymentComplianceForTest(t)
	originalAPIKey := setting.CreemApiKey
	originalProducts := setting.CreemProducts
	originalWebhookSecret := setting.CreemWebhookSecret
	t.Cleanup(func() {
		setting.CreemApiKey = originalAPIKey
		setting.CreemProducts = originalProducts
		setting.CreemWebhookSecret = originalWebhookSecret
	})

	setting.CreemWebhookSecret = ""
	setting.CreemApiKey = "creem_api_key"
	setting.CreemProducts = `[{"productId":"prod_123"}]`
	require.False(t, isCreemWebhookEnabled())

	setting.CreemWebhookSecret = "creem_secret"
	require.True(t, isCreemWebhookEnabled())
	require.True(t, isCreemTopUpEnabled())

	// Clearing wallet products disables wallet top-up, but subscription webhooks remain active.
	setting.CreemProducts = "[]"
	require.False(t, isCreemTopUpEnabled())
	require.True(t, isCreemWebhookEnabled())

	setting.CreemApiKey = ""
	require.False(t, isCreemWebhookEnabled())
}

func TestWaffoWebhookEnabledRequiresTopUpAndWebhookConfig(t *testing.T) {
	confirmPaymentComplianceForTest(t)
	originalEnabled := setting.WaffoEnabled
	originalSandbox := setting.WaffoSandbox
	originalAPIKey := setting.WaffoApiKey
	originalPrivateKey := setting.WaffoPrivateKey
	originalPublicCert := setting.WaffoPublicCert
	originalSandboxAPIKey := setting.WaffoSandboxApiKey
	originalSandboxPrivateKey := setting.WaffoSandboxPrivateKey
	originalSandboxPublicCert := setting.WaffoSandboxPublicCert
	t.Cleanup(func() {
		setting.WaffoEnabled = originalEnabled
		setting.WaffoSandbox = originalSandbox
		setting.WaffoApiKey = originalAPIKey
		setting.WaffoPrivateKey = originalPrivateKey
		setting.WaffoPublicCert = originalPublicCert
		setting.WaffoSandboxApiKey = originalSandboxAPIKey
		setting.WaffoSandboxPrivateKey = originalSandboxPrivateKey
		setting.WaffoSandboxPublicCert = originalSandboxPublicCert
	})

	setting.WaffoEnabled = true
	setting.WaffoSandbox = false
	setting.WaffoApiKey = ""
	setting.WaffoPrivateKey = "private"
	setting.WaffoPublicCert = "public"
	require.False(t, isWaffoWebhookEnabled())

	setting.WaffoApiKey = "api"
	require.True(t, isWaffoWebhookEnabled())

	setting.WaffoEnabled = false
	require.False(t, isWaffoWebhookEnabled())

	setting.WaffoEnabled = true
	setting.WaffoSandbox = true
	setting.WaffoSandboxApiKey = ""
	setting.WaffoSandboxPrivateKey = "sandbox_private"
	setting.WaffoSandboxPublicCert = "sandbox_public"
	require.False(t, isWaffoWebhookEnabled())

	setting.WaffoSandboxApiKey = "sandbox_api"
	require.True(t, isWaffoWebhookEnabled())
}

func TestWaffoPancakeWebhookEnabledRequiresTopUpAndWebhookConfig(t *testing.T) {
	confirmPaymentComplianceForTest(t)
	originalMerchantID := setting.WaffoPancakeMerchantID
	originalPrivateKey := setting.WaffoPancakePrivateKey
	originalProductID := setting.WaffoPancakeProductID
	t.Cleanup(func() {
		setting.WaffoPancakeMerchantID = originalMerchantID
		setting.WaffoPancakePrivateKey = originalPrivateKey
		setting.WaffoPancakeProductID = originalProductID
	})

	// Presence of all three credentials enables the gateway. Webhook public
	// keys are bundled in the SDK and there is no separate Enabled toggle —
	// clear any of the three fields to disable.
	setting.WaffoPancakeMerchantID = ""
	setting.WaffoPancakePrivateKey = "private"
	setting.WaffoPancakeProductID = "product"
	require.False(t, isWaffoPancakeWebhookEnabled())

	setting.WaffoPancakeMerchantID = "merchant"
	require.True(t, isWaffoPancakeWebhookEnabled())
	require.True(t, isWaffoPancakeTopUpEnabled())

	// Clearing wallet product ID disables wallet top-up, but subscription webhooks remain active.
	setting.WaffoPancakeProductID = ""
	require.False(t, isWaffoPancakeTopUpEnabled())
	require.True(t, isWaffoPancakeWebhookEnabled())

	setting.WaffoPancakeProductID = "product"
	setting.WaffoPancakePrivateKey = ""
	require.False(t, isWaffoPancakeWebhookEnabled())
}

func TestEpayWebhookEnabledRequiresTopUpAndWebhookConfig(t *testing.T) {
	confirmPaymentComplianceForTest(t)
	originalPayAddress := operation_setting.PayAddress
	originalEpayID := operation_setting.EpayId
	originalEpayKey := operation_setting.EpayKey
	originalPayMethods := operation_setting.PayMethods
	t.Cleanup(func() {
		operation_setting.PayAddress = originalPayAddress
		operation_setting.EpayId = originalEpayID
		operation_setting.EpayKey = originalEpayKey
		operation_setting.PayMethods = originalPayMethods
	})

	operation_setting.PayAddress = "https://pay.example.com"
	operation_setting.EpayId = "epay_id"
	operation_setting.EpayKey = ""
	operation_setting.PayMethods = []map[string]string{{"type": "alipay"}}
	require.False(t, isEpayWebhookEnabled())

	operation_setting.EpayKey = "epay_key"
	require.True(t, isEpayWebhookEnabled())

	operation_setting.PayMethods = nil
	require.False(t, isEpayWebhookEnabled())
}

func TestEpayCallbacksVerifyBeforeSettlement(t *testing.T) {
	confirmPaymentComplianceForTest(t)
	originalPayAddress := operation_setting.PayAddress
	originalEpayID := operation_setting.EpayId
	originalEpayKey := operation_setting.EpayKey
	originalPayMethods := operation_setting.PayMethods
	originalServerAddress := system_setting.ServerAddress
	originalDB := model.DB
	t.Cleanup(func() {
		operation_setting.PayAddress = originalPayAddress
		operation_setting.EpayId = originalEpayID
		operation_setting.EpayKey = originalEpayKey
		operation_setting.PayMethods = originalPayMethods
		system_setting.ServerAddress = originalServerAddress
		model.DB = originalDB
	})
	operation_setting.PayAddress = "https://pay.example.com"
	operation_setting.EpayId = "epay_id"
	operation_setting.EpayKey = "test-key"
	operation_setting.PayMethods = []map[string]string{{"type": "alipay"}}
	system_setting.ServerAddress = "https://dashboard.example.com"
	// Rejected callbacks and valid non-success events must never reach settlement.
	// A nil database makes an accidental attempt to settle fail the test.
	model.DB = nil
	require.True(t, isEpayWebhookEnabled())

	// Both ambiguous maps below had this same valid signing string in v0.0.4.
	// This must fail because of parameter ambiguity, not a mismatched signature.
	ambiguousSign := epay.MD5String("money=1.00&name=item&out_trade_no=other&out_trade_no=order&pid=epay_id&trade_status=TRADE_SUCCESS&type=alipay", "test-key")
	pendingSign := epay.MD5String("money=1.00&name=item%26other&out_trade_no=order&pid=epay_id&trade_status=WAIT_BUYER_PAY&type=alipay", "test-key")
	cases := []struct {
		name         string
		productName  string
		tradeNo      string
		status       string
		sign         string
		validPending bool
	}{
		{"separator in product name", "item&out_trade_no=other", "order", epay.StatusTradeSuccess, ambiguousSign, false},
		{"separator in order number", "item", "other&out_trade_no=order", epay.StatusTradeSuccess, ambiguousSign, false},
		{"invalid signature", "item", "order", epay.StatusTradeSuccess, "invalid", false},
		{"missing signature", "item", "order", epay.StatusTradeSuccess, "", false},
		{"valid pending with literal percent escape", "item%26other", "order", "WAIT_BUYER_PAY", pendingSign, true},
	}
	endpoints := []struct {
		name             string
		path             string
		handler          gin.HandlerFunc
		status           int
		rejectedBody     string
		pendingBody      string
		rejectedLocation string
		pendingLocation  string
	}{
		{
			name: "topup notify", path: "/api/user/epay/notify", handler: EpayNotify,
			status: http.StatusOK, rejectedBody: "fail", pendingBody: "success",
		},
		{
			name: "subscription notify", path: "/api/subscription/epay/notify", handler: SubscriptionEpayNotify,
			status: http.StatusOK, rejectedBody: "fail", pendingBody: "fail",
		},
		{
			name: "subscription return", path: "/api/subscription/epay/return", handler: SubscriptionEpayReturn,
			status:           http.StatusFound,
			rejectedLocation: "https://dashboard.example.com/wallet?pay=fail",
			pendingLocation:  "https://dashboard.example.com/wallet?pay=pending",
		},
	}
	router := gin.New()
	for _, endpoint := range endpoints {
		router.Any(endpoint.path, endpoint.handler)
	}
	for _, endpoint := range endpoints {
		for _, method := range []string{http.MethodGet, http.MethodPost} {
			for _, tc := range cases {
				t.Run(endpoint.name+"/"+method+"/"+tc.name, func(t *testing.T) {
					params := url.Values{
						"pid": {"epay_id"}, "type": {"alipay"}, "money": {"1.00"},
						"name": {tc.productName}, "out_trade_no": {tc.tradeNo},
						"trade_status": {tc.status}, "sign_type": {"MD5"},
					}
					if tc.sign != "" {
						params.Set("sign", tc.sign)
					}
					request := httptest.NewRequest(method, endpoint.path+"?"+params.Encode(), nil)
					if method == http.MethodPost {
						request = httptest.NewRequest(method, endpoint.path, strings.NewReader(params.Encode()))
						request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
					}
					recorder := httptest.NewRecorder()
					require.NotPanics(t, func() { router.ServeHTTP(recorder, request) })
					assert.Equal(t, endpoint.status, recorder.Code)
					wantBody, wantLocation := endpoint.rejectedBody, endpoint.rejectedLocation
					if tc.validPending {
						wantBody, wantLocation = endpoint.pendingBody, endpoint.pendingLocation
					}
					if wantBody != "" {
						assert.Equal(t, wantBody, recorder.Body.String())
					}
					assert.Equal(t, wantLocation, recorder.Header().Get("Location"))
				})
			}
		}
	}
}

func setupPaymentHardeningDB(t *testing.T) *gorm.DB {
	t.Helper()
	oldDB, oldLogDB := model.DB, model.LOG_DB
	oldQuota, oldRedis := common.QuotaPerUnit, common.RedisEnabled
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	model.DB, model.LOG_DB = db, db
	common.QuotaPerUnit, common.RedisEnabled = 500000, false
	t.Cleanup(func() {
		model.DB, model.LOG_DB = oldDB, oldLogDB
		common.QuotaPerUnit, common.RedisEnabled = oldQuota, oldRedis
		require.NoError(t, sqlDB.Close())
	})
	require.NoError(t, db.AutoMigrate(
		&model.User{},
		&model.TopUp{},
		&model.SubscriptionPlan{},
		&model.SubscriptionOrder{},
		&model.UserSubscription{},
		&model.SubscriptionPreConsumeRecord{},
		&model.Log{},
		&model.ReferralChannel{},
		&model.ReferralRegistration{},
		&model.ReferralSettlement{},
	))
	return db
}

func TestManualCompleteCreemDoesNotMultiplyQuotaPerUnit(t *testing.T) {
	db := setupPaymentHardeningDB(t)
	user := model.User{Username: "creem_manual_user", Status: common.UserStatusEnabled, Group: "default"}
	require.NoError(t, db.Create(&user).Error)

	// Creem stores raw quota units (5,000,000 = $10), never currency units.
	const rawQuota int64 = 5_000_000
	order := model.TopUp{
		UserId:          user.Id,
		Amount:          rawQuota,
		Money:           10.0,
		TradeNo:         "creem_manual_trade_1",
		PaymentMethod:   model.PaymentMethodCreem,
		PaymentProvider: model.PaymentProviderCreem,
		Status:          common.TopUpStatusPending,
	}
	require.NoError(t, db.Create(&order).Error)

	require.NoError(t, model.ManualCompleteTopUp(order.TradeNo, "127.0.0.1"))

	var refreshed model.User
	require.NoError(t, db.First(&refreshed, user.Id).Error)
	assert.Equal(t, int(rawQuota), refreshed.Quota)
}

func TestWaffoPancakeHardeningRejectsTestModeAmountMismatchAndQueryKey(t *testing.T) {
	confirmPaymentComplianceForTest(t)
	db := setupPaymentHardeningDB(t)
	oldMerchant := setting.WaffoPancakeMerchantID
	oldKey := setting.WaffoPancakePrivateKey
	t.Cleanup(func() {
		setting.WaffoPancakeMerchantID = oldMerchant
		setting.WaffoPancakePrivateKey = oldKey
	})
	setting.WaffoPancakeMerchantID = "merchant_1"
	setting.WaffoPancakePrivateKey = "private_key_1"
	t.Setenv("WAFFO_PANCAKE_TEST_MODE", "false")

	user := model.User{Username: "pancake_user", Status: common.UserStatusEnabled, Group: "default"}
	require.NoError(t, db.Create(&user).Error)
	order := model.TopUp{
		UserId:             user.Id,
		Amount:             10,
		Money:              10.0,
		PaymentAmount:      1000,
		PaymentCurrency:    "USD",
		PaymentEnvironment: "prod",
		TradeNo:            "WAFFO_PANCAKE-1-test",
		PaymentMethod:      model.PaymentMethodWaffoPancake,
		PaymentProvider:    model.PaymentProviderWaffoPancake,
		Status:             common.TopUpStatusPending,
	}
	require.NoError(t, db.Create(&order).Error)

	// Production deployment rejects /webhook/test outright.
	router := gin.New()
	router.POST("/api/waffo-pancake/webhook/:env", WaffoPancakeWebhook)
	router.GET("/api/waffo-pancake/catalog", ListWaffoPancakeCatalog)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/waffo-pancake/webhook/test", strings.NewReader(`{}`))
	router.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusForbidden, rec.Code)

	// Reject private_key in GET query params.
	recQuery := httptest.NewRecorder()
	reqQuery := httptest.NewRequest(http.MethodGet, "/api/waffo-pancake/catalog?private_key=secret_leak", nil)
	router.ServeHTTP(recQuery, reqQuery)
	assert.Contains(t, recQuery.Body.String(), "Private keys cannot be sent in query parameters")

	// Reject test-mode event or amount/currency mismatch in resolver.
	baseEvt := func() *service.WaffoPancakeWebhookEvent {
		return &service.WaffoPancakeWebhookEvent{
			ID:        "evt_1",
			EventType: "order.completed",
			Mode:      "prod",
			Data: service.WaffoPancakeWebhookData{
				OrderID:                       "ORD_1",
				OrderMerchantExternalID:       order.TradeNo,
				Currency:                      "USD",
				Amount:                        "10.00",
				MerchantProvidedBuyerIdentity: service.WaffoPancakeBuyerIdentityFromUserID(user.Id),
			},
		}
	}
	tradeNo, err := service.ResolveWaffoPancakeTradeNo(baseEvt())
	require.NoError(t, err)
	assert.Equal(t, order.TradeNo, tradeNo)

	testModeEvt := baseEvt()
	testModeEvt.Mode = "test"
	_, err = service.ResolveWaffoPancakeTradeNo(testModeEvt)
	assert.Error(t, err)

	wrongAmtEvt := baseEvt()
	wrongAmtEvt.Data.Amount = "0.01"
	_, err = service.ResolveWaffoPancakeTradeNo(wrongAmtEvt)
	assert.Error(t, err)

	wrongCurrEvt := baseEvt()
	wrongCurrEvt.Data.Currency = "EUR"
	_, err = service.ResolveWaffoPancakeTradeNo(wrongCurrEvt)
	assert.Error(t, err)
}

func TestEpaySubscriptionEnforcesComplianceAndMoneyMatch(t *testing.T) {
	confirmPaymentComplianceForTest(t)
	db := setupPaymentHardeningDB(t)
	oldAddr, oldID, oldKey, oldMethods := operation_setting.PayAddress, operation_setting.EpayId, operation_setting.EpayKey, operation_setting.PayMethods
	t.Cleanup(func() {
		operation_setting.PayAddress = oldAddr
		operation_setting.EpayId = oldID
		operation_setting.EpayKey = oldKey
		operation_setting.PayMethods = oldMethods
	})
	operation_setting.PayAddress = "https://pay.example.com"
	operation_setting.EpayId = "epay_id"
	operation_setting.EpayKey = "test-key"
	operation_setting.PayMethods = []map[string]string{{"type": "alipay"}}

	order := model.SubscriptionOrder{
		UserId:          1,
		PlanId:          1,
		Money:           99.0,
		TradeNo:         "EPAY_SUB_1",
		PaymentMethod:   "alipay",
		PaymentProvider: model.PaymentProviderEpay,
		Status:          common.TopUpStatusPending,
	}
	require.NoError(t, db.Create(&order).Error)

	assert.Error(t, verifyEpaySubscriptionOrderMoney(order.TradeNo, "0.01"))
	assert.Error(t, verifyEpaySubscriptionOrderMoney(order.TradeNo, "0"))
	assert.NoError(t, verifyEpaySubscriptionOrderMoney(order.TradeNo, "99.00"))

	// Disabling compliance blocks SubscriptionEpayNotify before signature verification.
	operation_setting.GetPaymentSetting().ComplianceConfirmed = false
	router := gin.New()
	router.POST("/api/subscription/epay/notify", SubscriptionEpayNotify)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/subscription/epay/notify", strings.NewReader("out_trade_no=EPAY_SUB_1"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	router.ServeHTTP(rec, req)
	assert.Equal(t, "fail", rec.Body.String())
}

func TestCreemWebhookHardeningAndEmailProtection(t *testing.T) {
	confirmPaymentComplianceForTest(t)
	db := setupPaymentHardeningDB(t)
	oldKey, oldSecret, oldProducts, oldTest := setting.CreemApiKey, setting.CreemWebhookSecret, setting.CreemProducts, setting.CreemTestMode
	t.Cleanup(func() {
		setting.CreemApiKey = oldKey
		setting.CreemWebhookSecret = oldSecret
		setting.CreemProducts = oldProducts
		setting.CreemTestMode = oldTest
	})
	setting.CreemApiKey = "creem_live_key"
	setting.CreemWebhookSecret = "creem_whsec_test"
	setting.CreemTestMode = false
	setting.CreemProducts = `[{"productId":"prod_10","name":"$10","price":10,"currency":"USD","quota":5000000}]`

	// Empty webhook secret must never pass verification, even in test mode.
	setting.CreemTestMode = true
	assert.False(t, verifyCreemSignature(`{}`, "sig", ""))
	setting.CreemTestMode = false

	user := model.User{Username: "creem_email_guard", Status: common.UserStatusEnabled, Group: "default", Email: ""}
	require.NoError(t, db.Create(&user).Error)
	order := model.TopUp{
		UserId:             user.Id,
		Amount:             5_000_000,
		Money:              10.0,
		PaymentAmount:      1000,
		PaymentCurrency:    "USD",
		PaymentEnvironment: "live",
		TradeNo:            "ref_creem_guard_1",
		PaymentMethod:      model.PaymentMethodCreem,
		PaymentProvider:    model.PaymentProviderCreem,
		Status:             common.TopUpStatusPending,
	}
	require.NoError(t, db.Create(&order).Error)

	router := gin.New()
	router.POST("/api/creem/webhook", CreemWebhook)

	sendCreem := func(body string) *httptest.ResponseRecorder {
		sig := generateCreemSignature(body, setting.CreemWebhookSecret)
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/creem/webhook", bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set(CreemSignatureHeader, sig)
		router.ServeHTTP(rec, req)
		return rec
	}

	// Wrong mode (test event against live instance) rejected.
	testPayload := `{"id":"evt_1","eventType":"checkout.completed","object":{"request_id":"ref_creem_guard_1","mode":"test","order":{"id":"ord_1","status":"paid","type":"onetime","amount_paid":1000,"currency":"USD","mode":"test"},"product":{"id":"prod_10","currency":"USD","mode":"test"},"customer":{"email":"victim@example.com","name":"Attacker"}}}`
	assert.Equal(t, http.StatusForbidden, sendCreem(testPayload).Code)

	// Underpaid event rejected.
	underpaidPayload := `{"id":"evt_2","eventType":"checkout.completed","object":{"request_id":"ref_creem_guard_1","mode":"live","order":{"id":"ord_2","status":"paid","type":"onetime","amount_paid":100,"currency":"USD","mode":"live"},"product":{"id":"prod_10","currency":"USD","mode":"live"},"customer":{"email":"victim@example.com","name":"Attacker"}}}`
	assert.Equal(t, http.StatusBadRequest, sendCreem(underpaidPayload).Code)

	// Valid live event credits quota once and MUST NOT overwrite users.email.
	validPayload := `{"id":"evt_3","eventType":"checkout.completed","object":{"request_id":"ref_creem_guard_1","mode":"live","order":{"id":"ord_3","status":"paid","type":"onetime","amount_paid":1000,"currency":"USD","mode":"live"},"product":{"id":"prod_10","currency":"USD","mode":"live"},"customer":{"email":"victim@example.com","name":"Attacker"}}}`
	assert.Equal(t, http.StatusOK, sendCreem(validPayload).Code)

	var refreshed model.User
	require.NoError(t, db.First(&refreshed, user.Id).Error)
	assert.Equal(t, 5_000_000, refreshed.Quota)
	assert.Equal(t, "", refreshed.Email)

	// Replaying the same completed event is idempotent (200 OK, no double credit).
	assert.Equal(t, http.StatusOK, sendCreem(validPayload).Code)
	require.NoError(t, db.First(&refreshed, user.Id).Error)
	assert.Equal(t, 5_000_000, refreshed.Quota)
}

func TestValidateRedirectURLRejectsUserinfoAndWaffoStatusClassification(t *testing.T) {
	assert.Error(t, common.ValidateRedirectURL("https://evil.com@github.com/callback"))
	assert.False(t, isWaffoTerminalFailureStatus("PENDING"))
	assert.False(t, isWaffoTerminalFailureStatus("PROCESSING"))
	assert.True(t, isWaffoTerminalFailureStatus("PAY_FAIL"))
	assert.True(t, isWaffoTerminalFailureStatus("EXPIRED"))
}
