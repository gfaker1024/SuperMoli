package controller

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/stripe/stripe-go/v81"
	"github.com/stripe/stripe-go/v81/form"
	"github.com/stripe/stripe-go/v81/webhook"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestStripeCheckoutRejectsUnverifiedPayment(t *testing.T) {
	confirmPaymentComplianceForTest(t)
	oldDB, oldLogDB := model.DB, model.LOG_DB
	oldAPI, oldSigning, oldPrice := setting.StripeApiSecret, setting.StripeWebhookSecret, setting.StripePriceId
	oldQuota, oldRedis := common.QuotaPerUnit, common.RedisEnabled
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	model.DB, model.LOG_DB = db, db
	common.QuotaPerUnit, common.RedisEnabled = 500000, false
	setting.StripeApiSecret, setting.StripeWebhookSecret, setting.StripePriceId = "rk_test_fixture", "whsec_fixture", "price_fixture"
	t.Cleanup(func() {
		model.DB, model.LOG_DB = oldDB, oldLogDB
		setting.StripeApiSecret, setting.StripeWebhookSecret, setting.StripePriceId = oldAPI, oldSigning, oldPrice
		common.QuotaPerUnit, common.RedisEnabled = oldQuota, oldRedis
		require.NoError(t, sqlDB.Close())
	})
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.TopUp{}, &model.StripePaymentAudit{}, &model.StripePaymentRisk{}, &model.SubscriptionOrder{}, &model.SubscriptionPlan{}, &model.UserSubscription{}, &model.Log{}, &model.ReferralChannel{}, &model.ReferralRegistration{}, &model.ReferralSettlement{}))
	user := model.User{Username: "stripe_guard", Status: common.UserStatusEnabled, Group: "default"}
	require.NoError(t, db.Create(&user).Error)
	order := model.TopUp{UserId: user.Id, Amount: 1, Money: 1, TradeNo: "stripe-guard-ref", PaymentMethod: model.PaymentMethodStripe, PaymentProvider: model.PaymentProviderStripe, Status: common.TopUpStatusPending}
	require.NoError(t, db.Create(&order).Error)
	// A valid signature is insufficient: this historical order has no verified
	// Checkout receipt, and the event claims the wrong currency and amount.
	payload := []byte(fmt.Sprintf(`{"id":"evt_guard","object":"event","type":"checkout.session.completed","api_version":"2026-10-28.endive","livemode":false,"data":{"object":{"id":"cs_test_other","object":"checkout.session","client_reference_id":%q,"customer":"cus_fixture","status":"complete","payment_status":"paid","amount_total":1,"currency":"usd"}}}`, order.TradeNo))
	signed := webhook.GenerateTestSignedPayload(&webhook.UnsignedPayload{Payload: payload, Secret: setting.StripeWebhookSecret, Timestamp: time.Now()})
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/api/stripe/webhook", strings.NewReader(string(payload)))
	ctx.Request.Header.Set("Stripe-Signature", signed.Header)
	StripeWebhook(ctx)
	var reloaded model.User
	require.NoError(t, db.First(&reloaded, user.Id).Error)
	assert.Zero(t, reloaded.Quota, "a signed event without matching order amount/currency/session must not credit the wallet")
	assert.Equal(t, common.TopUpStatusPending, model.GetTopUpByTradeNo(order.TradeNo).Status)
}

// The released pre-receipt schema is retained as an upgrade fixture.
type stripeLegacyTopUp struct {
	Id              int
	UserId          int `gorm:"index"`
	Amount          int64
	Money           float64
	TradeNo         string `gorm:"unique;type:varchar(255);index"`
	PaymentMethod   string `gorm:"type:varchar(50)"`
	PaymentProvider string `gorm:"type:varchar(50);default:''"`
	CreateTime      int64
	CompleteTime    int64
	Status          string
}

func (stripeLegacyTopUp) TableName() string { return "top_ups" }

func stripeWebhookFixture(t *testing.T, reference, sessionID, currency string, amount int64, live bool, eventType, paymentStatus, secret string, timestamp time.Time) *httptest.ResponseRecorder {
	t.Helper()
	status := "complete"
	if eventType == "checkout.session.expired" {
		status = "expired"
	}
	payload, err := common.Marshal(map[string]any{
		"id": "evt_fixture", "object": "event", "type": eventType, "api_version": "2026-10-28.endive", "livemode": live,
		"data": map[string]any{"object": map[string]any{
			"id": sessionID, "object": "checkout.session", "client_reference_id": reference, "customer": "cus_fixture",
			"status": status, "payment_status": paymentStatus, "amount_total": amount, "currency": currency,
		}},
	})
	require.NoError(t, err)
	signed := webhook.GenerateTestSignedPayload(&webhook.UnsignedPayload{Payload: payload, Secret: secret, Timestamp: timestamp})
	r := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(r)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/stripe/webhook", strings.NewReader(string(payload)))
	c.Request.Header.Set("Stripe-Signature", signed.Header)
	StripeWebhook(c)
	return r
}

func TestStripeCheckoutDatabaseMatrix(t *testing.T) {
	confirmPaymentComplianceForTest(t)
	t.Setenv("REFERRAL_REWARDS_ENABLED", "true")
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			var driver gorm.Dialector
			dbType := common.DatabaseTypeSQLite
			switch dialect {
			case "sqlite":
				driver = sqlite.Open(":memory:")
			case "mysql":
				dsn := os.Getenv("TEST_MYSQL_DSN")
				if dsn == "" {
					t.Skip("TEST_MYSQL_DSN is not configured")
				}
				driver = mysql.Open(dsn)
				dbType = common.DatabaseTypeMySQL
			case "postgres":
				dsn := os.Getenv("TEST_POSTGRES_DSN")
				if dsn == "" {
					t.Skip("TEST_POSTGRES_DSN is not configured")
				}
				driver = postgres.Open(dsn)
				dbType = common.DatabaseTypePostgreSQL
			}
			db, err := gorm.Open(driver, &gorm.Config{})
			require.NoError(t, err)
			sqlDB, err := db.DB()
			require.NoError(t, err)
			sqlDB.SetMaxOpenConns(1)
			oldDB, oldLog := model.DB, model.LOG_DB
			oldMain, oldLogType := common.MainDatabaseType(), common.LogDatabaseType()
			oldAPI, oldSign, oldPrice := setting.StripeApiSecret, setting.StripeWebhookSecret, setting.StripePriceId
			oldQuota, oldRedis := common.QuotaPerUnit, common.RedisEnabled
			model.DB, model.LOG_DB = db, db
			common.SetDatabaseTypes(dbType, dbType)
			common.QuotaPerUnit = 500000
			common.RedisEnabled = false
			setting.StripeApiSecret, setting.StripeWebhookSecret, setting.StripePriceId = "rk_test_fixture", "whsec_fixture", "price_fixture"
			t.Cleanup(func() {
				model.DB, model.LOG_DB = oldDB, oldLog
				common.SetDatabaseTypes(oldMain, oldLogType)
				common.QuotaPerUnit, common.RedisEnabled = oldQuota, oldRedis
				setting.StripeApiSecret, setting.StripeWebhookSecret, setting.StripePriceId = oldAPI, oldSign, oldPrice
				require.NoError(t, sqlDB.Close())
			})
			var version string
			query := "SELECT version()"
			if dialect == "sqlite" {
				query = "SELECT sqlite_version()"
			}
			require.NoError(t, db.Raw(query).Scan(&version).Error)
			t.Logf("database version: %s", version)
			for _, phase := range []string{"fresh", "upgrade"} {
				t.Run(phase, func(t *testing.T) {
					tables := []any{&model.User{}, &model.TopUp{}, &model.StripePaymentAudit{}, &model.StripePaymentRisk{}, &model.SubscriptionOrder{}, &model.SubscriptionPlan{}, &model.UserSubscription{}, &model.Log{}, &model.ReferralChannel{}, &model.ReferralRegistration{}, &model.ReferralSettlement{}}
					for _, table := range tables {
						require.False(t, db.Migrator().HasTable(table), "use a disposable empty test database")
					}
					t.Cleanup(func() {
						for i := len(tables) - 1; i >= 0; i-- {
							require.NoError(t, db.Migrator().DropTable(tables[i]))
						}
					})
					if phase == "upgrade" {
						require.NoError(t, db.AutoMigrate(&stripeLegacyTopUp{}))
						require.NoError(t, db.AutoMigrate(&stripeLegacySubscriptionOrder{}, &stripeLegacyUserSubscription{}))
						for _, reference := range []string{"legacy-sub-1", "legacy-sub-2"} {
							require.NoError(t, db.Create(&stripeLegacySubscriptionOrder{UserId: 99, PlanId: 99, Money: 10, TradeNo: reference, PaymentMethod: "stripe", PaymentProvider: "stripe", Status: "pending"}).Error)
						}
						require.NoError(t, db.Create(&stripeLegacyUserSubscription{UserId: 99, PlanId: 99, AmountTotal: 1000, AmountUsed: 25, StartTime: 100, EndTime: 200, Status: "expired", Source: "order"}).Error)
						require.NoError(t, db.Create(&stripeLegacyTopUp{UserId: 99, Amount: 2, Money: 20, TradeNo: "historical", PaymentMethod: "alipay", PaymentProvider: "epay", Status: common.TopUpStatusSuccess}).Error)
					}
					for range 2 {
						require.NoError(t, db.AutoMigrate(tables...))
					}
					if phase == "upgrade" {
						var legacy model.TopUp
						require.NoError(t, db.Where("trade_no = ?", "historical").First(&legacy).Error)
						assert.Equal(t, 20.0, legacy.Money)
						assert.Equal(t, "epay", legacy.PaymentProvider)
						assert.Empty(t, legacy.StripeSessionId)
						assert.Zero(t, legacy.PaymentAmount)
						var oldOrders []model.SubscriptionOrder
						require.NoError(t, db.Where("user_id = ?", 99).Find(&oldOrders).Error)
						require.Len(t, oldOrders, 2)
						for _, order := range oldOrders {
							assert.Nil(t, order.StripeSubscriptionId)
							assert.Empty(t, order.StripePlanSnapshot)
							assert.Equal(t, 10.0, order.Money)
						}
						var oldGrant model.UserSubscription
						require.NoError(t, db.Where("user_id = ?", 99).First(&oldGrant).Error)
						assert.EqualValues(t, 25, oldGrant.AmountUsed)
						assert.Zero(t, oldGrant.StripeOrderId)
						assert.Error(t, db.Create(&model.TopUp{TradeNo: "historical"}).Error, "historical uniqueness must survive migration")
					}
					inviter := model.User{Username: "stripe_inviter", AffCode: "stripe-inviter", Status: common.UserStatusEnabled, Group: "default"}
					buyer := model.User{Username: "stripe_buyer", AffCode: "stripe-buyer", Status: common.UserStatusEnabled, Group: "default"}
					require.NoError(t, db.Create(&inviter).Error)
					require.NoError(t, db.Create(&buyer).Error)
					require.NoError(t, db.Create(&model.ReferralChannel{UserId: inviter.Id, Enabled: true, RebateBps: 1000}).Error)
					require.NoError(t, db.Create(&model.ReferralRegistration{UserId: buyer.Id, InviterId: inviter.Id, ReferralCode: "fixture"}).Error)
					order := model.TopUp{UserId: buyer.Id, Amount: 1, Money: 1, TradeNo: "stripe-receipt", PaymentMethod: model.PaymentMethodStripe, PaymentProvider: model.PaymentProviderStripe, Status: common.TopUpStatusPending, PaymentAmount: 1000, PaymentCurrency: "cny", PaymentEnvironment: "test", StripeSessionId: "cs_test_fixture", StripePriceId: "price_fixture", StripeAccountId: "acct_fixture", StripeSubtotal: 1000, StripeCreditedQuota: 500000}
					require.NoError(t, db.Create(&order).Error)
					stripeWalletReceiptTestBackend(t, order)
					for _, tc := range []struct {
						name, session, currency, status, secret string
						amount                                  int64
						live                                    bool
						age                                     time.Duration
					}{
						{"wrong amount", "cs_test_fixture", "cny", "paid", "whsec_fixture", 1, false, 0},
						{"wrong currency", "cs_test_fixture", "usd", "paid", "whsec_fixture", 1000, false, 0},
						{"wrong session", "cs_test_other", "cny", "paid", "whsec_fixture", 1000, false, 0},
						{"wrong environment", "cs_test_fixture", "cny", "paid", "whsec_fixture", 1000, true, 0},
						{"unpaid completed", "cs_test_fixture", "cny", "unpaid", "whsec_fixture", 1000, false, 0},
						{"invalid signature", "cs_test_fixture", "cny", "paid", "wrong_secret", 1000, false, 0},
						{"expired signature", "cs_test_fixture", "cny", "paid", "whsec_fixture", 1000, false, -10 * time.Minute},
					} {
						t.Run(tc.name, func(t *testing.T) {
							stripeWebhookFixture(t, order.TradeNo, tc.session, tc.currency, tc.amount, tc.live, "checkout.session.completed", tc.status, tc.secret, time.Now().Add(tc.age))
							var current model.User
							require.NoError(t, db.First(&current, buyer.Id).Error)
							assert.Zero(t, current.Quota)
							assert.Equal(t, common.TopUpStatusPending, model.GetTopUpByTradeNo(order.TradeNo).Status)
						})
					}
					stripeWebhookFixture(t, order.TradeNo, "cs_test_fixture", "cny", 1000, false, "checkout.session.async_payment_succeeded", "unpaid", "whsec_fixture", time.Now())
					assert.Equal(t, common.TopUpStatusPending, model.GetTopUpByTradeNo(order.TradeNo).Status)
					// A transient write error must roll back the order and return 5xx
					// so Stripe retries, rather than acknowledging a lost credit.
					require.NoError(t, db.Callback().Update().Before("gorm:update").Register("stripe-fixture-failure", func(tx *gorm.DB) {
						if tx.Statement.Table == "top_ups" {
							tx.AddError(errors.New("fixture write failure"))
						}
					}))
					r := stripeWebhookFixture(t, order.TradeNo, "cs_test_fixture", "cny", 1000, false, "checkout.session.completed", "paid", "whsec_fixture", time.Now())
					assert.Equal(t, http.StatusInternalServerError, r.Code)
					assert.Equal(t, common.TopUpStatusPending, model.GetTopUpByTradeNo(order.TradeNo).Status)
					require.NoError(t, db.Callback().Update().Remove("stripe-fixture-failure"))
					var wg sync.WaitGroup
					for range 3 {
						wg.Go(func() {
							r := stripeWebhookFixture(t, order.TradeNo, "cs_test_fixture", "cny", 1000, false, "checkout.session.completed", "paid", "whsec_fixture", time.Now())
							assert.Equal(t, http.StatusOK, r.Code)
						})
					}
					wg.Wait()
					r = stripeWebhookFixture(t, order.TradeNo, "cs_test_fixture", "cny", 1000, false, "checkout.session.async_payment_succeeded", "paid", "whsec_fixture", time.Now())
					assert.Equal(t, http.StatusOK, r.Code)
					stripeWebhookFixture(t, order.TradeNo, "cs_test_fixture", "cny", 1000, false, "checkout.session.async_payment_failed", "unpaid", "whsec_fixture", time.Now())
					stripeWebhookFixture(t, order.TradeNo, "cs_test_fixture", "cny", 1000, false, "checkout.session.expired", "unpaid", "whsec_fixture", time.Now())
					require.NoError(t, db.First(&buyer, buyer.Id).Error)
					require.NoError(t, db.First(&inviter, inviter.Id).Error)
					assert.Equal(t, 500000, buyer.Quota)
					assert.Equal(t, 50000, inviter.AffQuota)
					assert.Equal(t, 50000, inviter.AffHistoryQuota)
					var count int64
					require.NoError(t, db.Model(&model.ReferralSettlement{}).Count(&count).Error)
					assert.Equal(t, int64(1), count)
					assert.Equal(t, common.TopUpStatusSuccess, model.GetTopUpByTradeNo(order.TradeNo).Status)
					require.NoError(t, db.Model(&model.Log{}).Where("type = ?", model.LogTypeTopup).Count(&count).Error)
					assert.Equal(t, int64(1), count, "replayed callbacks must not create duplicate recharge logs")
					for _, terminal := range []struct{ event, status string }{
						{"checkout.session.expired", common.TopUpStatusExpired},
						{"checkout.session.async_payment_failed", common.TopUpStatusFailed},
					} {
						closed := order
						closed.Id, closed.TradeNo, closed.StripeSessionId = 0, terminal.event, "cs_test_"+terminal.event
						require.NoError(t, db.Create(&closed).Error)
						stripeWebhookFixture(t, closed.TradeNo, "cs_test_wrong", "cny", 1000, false, terminal.event, "unpaid", "whsec_fixture", time.Now())
						assert.Equal(t, common.TopUpStatusPending, model.GetTopUpByTradeNo(closed.TradeNo).Status)
						stripeWebhookFixture(t, closed.TradeNo, closed.StripeSessionId, "cny", 1000, false, terminal.event, "unpaid", "whsec_fixture", time.Now())
						assert.Equal(t, terminal.status, model.GetTopUpByTradeNo(closed.TradeNo).Status)
						r := stripeWebhookFixture(t, closed.TradeNo, closed.StripeSessionId, "cny", 1000, false, "checkout.session.completed", "paid", "whsec_fixture", time.Now())
						assert.Equal(t, http.StatusBadRequest, r.Code)
					}
					require.NoError(t, db.First(&buyer, buyer.Id).Error)
					assert.Equal(t, 500000, buyer.Quota)
					transferUser := model.User{Username: "stripe_transfer", AffCode: "stripe-transfer", Status: common.UserStatusEnabled, Group: "default", AffQuota: 500000, AffHistoryQuota: 500000}
					require.NoError(t, db.Create(&transferUser).Error)
					for range 2 {
						require.NoError(t, transferUser.TransferAffQuotaToQuota(500000, "0123456789abcdef0123456789abcdef"))
					}
					require.NoError(t, db.First(&transferUser, transferUser.Id).Error)
					assert.Equal(t, 500000, transferUser.Quota)
					assert.Zero(t, transferUser.AffQuota)
					assert.Equal(t, 500000, transferUser.AffHistoryQuota)
				})
			}
		})
	}
}

func TestStripeQuoteMatchesFixedPriceQuantity(t *testing.T) {
	oldPrice := setting.StripeUnitPrice
	oldDiscount := operation_setting.GetPaymentSetting().AmountDiscount
	oldRatio := common.TopupGroupRatio2JSONString()
	t.Cleanup(func() {
		setting.StripeUnitPrice = oldPrice
		operation_setting.GetPaymentSetting().AmountDiscount = oldDiscount
		require.NoError(t, common.UpdateTopupGroupRatioByJSONString(oldRatio))
	})
	setting.StripeUnitPrice = 10
	operation_setting.GetPaymentSetting().AmountDiscount = map[int]float64{1: .9}
	require.NoError(t, common.UpdateTopupGroupRatioByJSONString(`{"bonus":2}`))
	assert.Equal(t, 10.0, getStripePayMoney(1, "bonus"))
	assert.Equal(t, 20.0, getStripePayMoney(2, "default"))
}

func stripePaymentTestFixture(t *testing.T) (*gorm.DB, model.User, model.TopUp) {
	t.Helper()
	confirmPaymentComplianceForTest(t)
	oldDB, oldLog := model.DB, model.LOG_DB
	oldAPI, oldSecret, oldPrice := setting.StripeApiSecret, setting.StripeWebhookSecret, setting.StripePriceId
	oldQuota, oldRedis, oldPromo := common.QuotaPerUnit, common.RedisEnabled, setting.StripePromotionCodesEnabled
	oldMode, oldRate := setting.StripeCNYTopUpEnabled, setting.StripeUnitPrice
	setting.StripeCNYTopUpEnabled, setting.StripeUnitPrice = false, 10
	oldMainType, oldLogType := common.MainDatabaseType(), common.LogDatabaseType()
	var driver gorm.Dialector = sqlite.Open("file:" + strings.ReplaceAll(t.Name(), "/", "-") + "?mode=memory&cache=shared")
	dbType := common.DatabaseTypeSQLite
	switch os.Getenv("STRIPE_PAYMENT_TEST_DIALECT") {
	case "mysql":
		driver = mysql.Open(os.Getenv("TEST_MYSQL_DSN"))
		dbType = common.DatabaseTypeMySQL
	case "postgres":
		driver = postgres.Open(os.Getenv("TEST_POSTGRES_DSN"))
		dbType = common.DatabaseTypePostgreSQL
	}
	db, err := gorm.Open(driver, &gorm.Config{})
	require.NoError(t, err)
	common.SetDatabaseTypes(dbType, dbType)
	model.DB, model.LOG_DB = db, db
	common.QuotaPerUnit, common.RedisEnabled = 500000, false
	setting.StripeApiSecret, setting.StripeWebhookSecret, setting.StripePriceId = "rk_test_fixture", "whsec_fixture", "price_fixture"
	t.Cleanup(func() {
		model.DB, model.LOG_DB = oldDB, oldLog
		common.SetDatabaseTypes(oldMainType, oldLogType)
		setting.StripeApiSecret, setting.StripeWebhookSecret, setting.StripePriceId = oldAPI, oldSecret, oldPrice
		common.QuotaPerUnit, common.RedisEnabled = oldQuota, oldRedis
		setting.StripePromotionCodesEnabled = oldPromo
		setting.StripeCNYTopUpEnabled, setting.StripeUnitPrice = oldMode, oldRate
		sqlDB, err := db.DB()
		require.NoError(t, err)
		require.NoError(t, sqlDB.Close())
	})
	tables := []any{&model.User{}, &model.Token{}, &model.TopUp{}, &model.StripePaymentAudit{}, &model.StripePaymentRisk{}, &model.SubscriptionOrder{}, &model.StripeSubscriptionInvoice{}, &model.SubscriptionPlan{}, &model.UserSubscription{}, &model.Log{}, &model.ReferralChannel{}, &model.ReferralRegistration{}, &model.ReferralSettlement{}, &model.EnterpriseTrial{}, &model.OnboardingInvite{}, &model.OnboardingInviteEvent{}}
	for _, table := range tables {
		require.False(t, db.Migrator().HasTable(table), "only disposable empty test stores may be initialized")
	}
	t.Cleanup(func() {
		for i := len(tables) - 1; i >= 0; i-- {
			require.NoError(t, db.Migrator().DropTable(tables[i]))
		}
	})
	for range 2 {
		require.NoError(t, db.AutoMigrate(tables...))
	}
	user := model.User{Username: "review_buyer", Status: common.UserStatusEnabled, Group: "default"}
	require.NoError(t, db.Create(&user).Error)
	fixtureID := common.Sha1([]byte(t.Name()))[:12]
	order := model.TopUp{UserId: user.Id, Amount: 1, Money: 1, TradeNo: "review-order-" + fixtureID, PaymentMethod: "stripe", PaymentProvider: "stripe", Status: "pending", PaymentAmount: 1000, PaymentCurrency: "cny", PaymentEnvironment: "test", StripeSessionId: "cs_test_review_" + fixtureID, StripePriceId: "price_fixture", StripeAccountId: "acct_fixture", StripeSubtotal: 1000, StripeCreditedQuota: 500000}
	require.NoError(t, db.Create(&order).Error)
	stripeWalletReceiptTestBackend(t, order)
	return db, user, order
}

func TestStripePaymentDatabaseContracts(t *testing.T) {
	for _, dialect := range []struct{ name, env string }{{"mysql", "TEST_MYSQL_DSN"}, {"postgres", "TEST_POSTGRES_DSN"}} {
		t.Run(dialect.name, func(t *testing.T) {
			if os.Getenv(dialect.env) == "" {
				t.Skip("disposable native test database DSN not configured")
			}
			t.Setenv("STRIPE_PAYMENT_TEST_DIALECT", dialect.name)
			t.Run("wallet", TestStripeWalletDiscountReceipt)
			t.Run("CNY wallet", TestStripeCNYWalletQuoteAndReceipt)
			t.Run("wallet configuration boundaries", TestStripeWalletConfigurationBoundaries)
			t.Run("periods", TestStripeSubscriptionPaidPeriods)
			t.Run("invoice provenance", TestStripeSubscriptionInvoiceProvenance)
			t.Run("pending purchase", TestStripeSubscriptionPendingPurchaseReservesLimit)
			t.Run("atomic purchase slot", TestStripePurchaseSlotIsAtomic)
			t.Run("checkout closure", TestStripeSubscriptionCheckoutClosure)
			t.Run("audit retry", TestStripeAuditRecoversAfterLogFailure)
			t.Run("audit split commit", TestStripeAuditRepairsSeparateLogCommitGap)
			t.Run("audit uncertain write", TestStripeAuditDoesNotReinsertUncertainWrite)
			t.Run("checkout recovery", TestStripeUnlinkedCheckoutIsRecoveredWithoutAnotherPurchase)
			t.Run("risk review", TestStripeRiskEventCreatesReviewRecord)
			t.Run("legacy review", TestStripeLegacyPendingReceiptRequiresReconciliation)
			t.Run("admin receipt", TestStripeAdminCompletionUsesCanonicalReceipt)
			t.Run("overlap", TestStripeSubscriptionRejectsOverlappingPaidPeriod)
			t.Run("paid before cancellation", TestStripeSubscriptionPaidBeforeCancellationStillGrants)
			t.Run("known create rejection", TestStripeKnownCreateFailureReleasesReservation)
			t.Run("scheduled cancellation", TestStripeSubscriptionScheduledCancellationUsesActualEnd)
			t.Run("unavailable future period", TestStripeSubscriptionUnavailableCannotGrantFutureFreePeriod)
			t.Run("orphaned rejection", TestStripeOrphanedRejectedCheckoutReleasesReservation)
			t.Run("missed paid periods", TestStripeReconciliationRecoversEveryMissedPaidPeriod)
			t.Run("rejected invoice history", TestStripeReconciliationReportsRejectedInvoicesWithoutBlockingHistory)
		})
	}
}

func TestStripePurchaseSlotIsAtomic(t *testing.T) {
	db, user, _ := stripePaymentTestFixture(t)
	plan := model.SubscriptionPlan{Title: "single purchase", MaxPurchasePerUser: 1, DurationUnit: model.SubscriptionDurationDay, DurationValue: 1, Enabled: true}
	require.NoError(t, db.Create(&plan).Error)
	snapshot, err := common.Marshal(plan)
	require.NoError(t, err)
	results := make(chan error, 2)
	var wg sync.WaitGroup
	for _, reference := range []string{"slot-one", "slot-two"} {
		wg.Go(func() {
			order := model.SubscriptionOrder{UserId: user.Id, PlanId: plan.Id, TradeNo: reference, PaymentProvider: model.PaymentProviderStripe, PaymentMethod: model.PaymentMethodStripe, Status: common.TopUpStatusPending, StripePlanSnapshot: string(snapshot)}
			results <- model.ReserveStripeSubscriptionOrder(context.Background(), &order, &plan)
		})
	}
	wg.Wait()
	close(results)
	succeeded := 0
	for err := range results {
		if err == nil {
			succeeded++
		}
	}
	assert.LessOrEqual(t, succeeded, 1, "one limit slot cannot authorize two independently payable orders")
	if succeeded == 0 {
		// SQLite can abort both contenders with a retryable busy error; once
		// contention ends, a single retry must recover without overselling.
		retry := model.SubscriptionOrder{UserId: user.Id, PlanId: plan.Id, TradeNo: "slot-retry", PaymentProvider: model.PaymentProviderStripe, Status: common.TopUpStatusPending, StripePlanSnapshot: string(snapshot)}
		require.NoError(t, model.ReserveStripeSubscriptionOrder(context.Background(), &retry, &plan))
	}
	var count int64
	require.NoError(t, db.Model(&model.SubscriptionOrder{}).Where("user_id = ? AND status = ?", user.Id, common.TopUpStatusPending).Count(&count).Error)
	assert.EqualValues(t, 1, count)
}

func stripeWalletReceiptTestBackend(t *testing.T, order model.TopUp) *stripeTestBackend {
	t.Helper()
	old := stripe.GetBackend(stripe.APIBackend)
	session := &stripe.CheckoutSession{ID: order.StripeSessionId, ClientReferenceID: order.TradeNo, Mode: stripe.CheckoutSessionModePayment, Currency: stripe.Currency(order.PaymentCurrency), AmountSubtotal: order.StripeSubtotal, AmountTotal: order.PaymentAmount,
		Status: stripe.CheckoutSessionStatusComplete, PaymentStatus: stripe.CheckoutSessionPaymentStatusPaid, TotalDetails: &stripe.CheckoutSessionTotalDetails{},
		PaymentIntent: &stripe.PaymentIntent{ID: "pi_fixture", LatestCharge: &stripe.Charge{ID: "ch_paid"}, Status: stripe.PaymentIntentStatusSucceeded, Amount: order.PaymentAmount, AmountReceived: order.PaymentAmount, Currency: stripe.Currency(order.PaymentCurrency)},
		LineItems:     &stripe.LineItemList{Data: []*stripe.LineItem{{Price: &stripe.Price{ID: order.StripePriceId, Currency: stripe.Currency(order.PaymentCurrency)}, Quantity: order.Amount, Currency: stripe.Currency(order.PaymentCurrency), AmountSubtotal: order.StripeSubtotal, AmountTotal: order.PaymentAmount}}}}
	fake := &stripeTestBackend{Backend: old, session: session}
	stripe.SetBackend(stripe.APIBackend, fake)
	t.Cleanup(func() { stripe.SetBackend(stripe.APIBackend, old) })
	return fake
}

type stripeTestBackend struct {
	mutex sync.Mutex
	stripe.Backend
	calls           int
	session         *stripe.CheckoutSession
	failure         error
	checkoutFailure error
	accountID       string
	invoice         *stripe.Invoice
	invoices        map[string]*stripe.Invoice
	invoicePages    map[string]*stripe.InvoiceList
	subscription    *stripe.Subscription
	price           *stripe.Price
	charge          *stripe.Charge
	expiredIDs      []string
	onCheckout      func()
	checkoutSuccess string
	checkoutCancel  string
}

func (b *stripeTestBackend) Call(method, path, key string, params stripe.ParamsContainer, v stripe.LastResponseSetter) error {
	b.mutex.Lock()
	defer b.mutex.Unlock()
	b.calls++
	if method == http.MethodPost && path == "/v1/checkout/sessions" && b.checkoutFailure != nil {
		return b.checkoutFailure
	}
	if b.failure != nil {
		return b.failure
	}
	if account, ok := v.(*stripe.Account); ok {
		account.ID = "acct_fixture"
		if b.accountID != "" {
			account.ID = b.accountID
		}
		return nil
	}
	if invoice, ok := v.(*stripe.Invoice); ok && b.invoice != nil {
		if row := b.invoices[strings.TrimPrefix(path, "/v1/invoices/")]; row != nil {
			*invoice = *row
			return nil
		}
		*invoice = *b.invoice
		return nil
	}
	if subscription, ok := v.(*stripe.Subscription); ok && b.subscription != nil {
		*subscription = *b.subscription
		return nil
	}
	if price, ok := v.(*stripe.Price); ok && b.price != nil {
		*price = *b.price
		return nil
	}
	if charge, ok := v.(*stripe.Charge); ok && b.charge != nil {
		*charge = *b.charge
		return nil
	}
	if dispute, ok := v.(*stripe.Dispute); ok && b.charge != nil {
		*dispute = stripe.Dispute{ID: "dp_fixture", Charge: b.charge}
		return nil
	}
	if warning, ok := v.(*stripe.RadarEarlyFraudWarning); ok && b.charge != nil {
		*warning = stripe.RadarEarlyFraudWarning{ID: "issfr_fixture", Charge: b.charge}
		return nil
	}
	output, ok := v.(*stripe.CheckoutSession)
	if !ok {
		return errors.New("review unexpected API")
	}
	if b.session != nil {
		*output = *b.session
		if strings.HasSuffix(path, "/expire") {
			output.Status = stripe.CheckoutSessionStatusExpired
			b.session.Status = stripe.CheckoutSessionStatusExpired
			b.expiredIDs = append(b.expiredIDs, output.ID)
			return nil
		}
		if method == http.MethodPost && path == "/v1/checkout/sessions" {
			if b.onCheckout != nil {
				b.onCheckout()
			}
			p := params.(*stripe.CheckoutSessionParams)
			b.checkoutSuccess = stripe.StringValue(p.SuccessURL)
			b.checkoutCancel = stripe.StringValue(p.CancelURL)
			b.session.ClientReferenceID = *p.ClientReferenceID
			output.ClientReferenceID = *p.ClientReferenceID
			output.AmountTotal = output.AmountSubtotal
			output.Status = stripe.CheckoutSessionStatusOpen
		}
		return nil
	}
	*output = stripe.CheckoutSession{ID: "cs_test_new_review", URL: "https://checkout.stripe.com/review-fixture", Currency: "cny", AmountTotal: 1000, Livemode: false}
	return nil
}

func (b *stripeTestBackend) CallRaw(method, path, key string, body *form.Values, params *stripe.Params, v stripe.LastResponseSetter) error {
	if b.failure != nil {
		return b.failure
	}
	if list, ok := v.(*stripe.CheckoutSessionList); ok && b.session != nil {
		list.Data = []*stripe.CheckoutSession{b.session}
		return nil
	}
	if list, ok := v.(*stripe.InvoiceList); ok && b.invoicePages != nil {
		cursor := ""
		if values := body.Get("starting_after"); len(values) > 0 {
			cursor = values[0]
		}
		page := b.invoicePages[cursor]
		if page == nil {
			return errors.New("unexpected invoice page cursor")
		}
		*list = *page
		return nil
	}
	return errors.New("unexpected list API")
}

func stripeMissedPaidPeriodsFixture(t *testing.T, missed int) (*gorm.DB, model.User, *stripeTestBackend) {
	t.Helper()
	db, user, fake := stripeSubscriptionTestFixture(t, 1000, false)
	now := model.GetDBTimestamp()
	fake.invoice.Lines.Data[0].Period = &stripe.Period{Start: now - int64(missed)*86400 - 60, End: now - int64(missed-1)*86400 - 60}
	require.Equal(t, 200, stripeObjectEventFixture(t, "invoice.paid", fake.invoice.ID).Code)
	first := fake.invoice
	fake.invoices = map[string]*stripe.Invoice{first.ID: first}
	ids := []string{"in_missed_older", "in_missed_latest"}
	if missed == 3 {
		ids = append([]string{"in_missed_earliest"}, ids...)
	}
	for i, id := range ids {
		data, err := common.Marshal(first)
		require.NoError(t, err)
		var invoice stripe.Invoice
		require.NoError(t, common.Unmarshal(data, &invoice))
		invoice.ID, invoice.BillingReason = id, stripe.InvoiceBillingReasonSubscriptionCycle
		invoice.Lines.Data[0].Period = &stripe.Period{Start: now - int64(missed-1-i)*86400 - 60, End: now - int64(missed-2-i)*86400 - 60}
		fake.invoices[id] = &invoice
	}
	latest := fake.invoices["in_missed_latest"]
	history := []*stripe.Invoice{}
	for i := len(ids) - 2; i >= 0; i-- {
		history = append(history, fake.invoices[ids[i]])
	}
	history = append(history, first)
	fake.invoice = latest
	fake.subscription.LatestInvoice = latest
	fake.invoicePages = map[string]*stripe.InvoiceList{
		"":        {ListMeta: stripe.ListMeta{HasMore: true}, Data: []*stripe.Invoice{latest}},
		latest.ID: {Data: history},
	}
	return db, user, fake
}

func TestStripeReconciliationRecoversEveryMissedPaidPeriod(t *testing.T) {
	db, user, fake := stripeMissedPaidPeriodsFixture(t, 2)
	older := fake.invoices["in_missed_older"]
	for attempt := range 4 {
		var order model.SubscriptionOrder
		require.NoError(t, db.Where("stripe_subscription_id = ?", fake.subscription.ID).First(&order).Error)
		if attempt == 1 {
			fake.failure = errors.New("temporary Stripe outage")
			assert.Error(t, reconcileStripeSubscriptionOrder(context.Background(), &order, model.GetDBTimestamp()))
			fake.failure = nil
			require.NoError(t, db.First(&order, order.Id).Error)
			assert.Equal(t, fake.invoice.ID, order.StripeInvoiceScanAfter, "transient failures must retain the checkpoint for retry")
			continue
		}
		require.NoError(t, reconcileStripeSubscriptionOrder(context.Background(), &order, model.GetDBTimestamp()))
		if attempt == 0 {
			require.NoError(t, db.First(&order, order.Id).Error)
			assert.Equal(t, fake.invoice.ID, order.StripeInvoiceScanAfter, "one short page must checkpoint for the next worker run, without fetching the next page")
		}
	}
	var invoices, audits int64
	require.NoError(t, db.Model(&model.StripeSubscriptionInvoice{}).Count(&invoices).Error)
	require.NoError(t, db.Model(&model.StripePaymentAudit{}).Count(&audits).Error)
	assert.EqualValues(t, 3, invoices)
	assert.EqualValues(t, 3, audits)
	var historical model.UserSubscription
	require.NoError(t, db.Where("user_id = ? AND start_time = ?", user.Id, older.Lines.Data[0].Period.Start).First(&historical).Error)
	assert.Equal(t, "expired", historical.Status)
	assert.Equal(t, older.Lines.Data[0].Period.End, historical.EndTime)
}

func TestStripeReconciliationReportsRejectedInvoicesWithoutBlockingHistory(t *testing.T) {
	for _, rejectedID := range []string{"in_missed_latest", "in_missed_older"} {
		t.Run(rejectedID, func(t *testing.T) {
			db, _, fake := stripeMissedPaidPeriodsFixture(t, 3)
			fake.invoices[rejectedID].PaymentIntent.LatestCharge.Refunded = true
			reported := false
			for range 3 {
				var order model.SubscriptionOrder
				require.NoError(t, db.Where("stripe_subscription_id = ?", fake.subscription.ID).First(&order).Error)
				err := reconcileStripeSubscriptionOrder(context.Background(), &order, model.GetDBTimestamp())
				if err != nil {
					assert.Contains(t, err.Error(), rejectedID)
					reported = true
				}
			}
			assert.True(t, reported, "ineligible invoices need an actionable operator review rather than a success claim")
			var invoices, audits, rejected int64
			require.NoError(t, db.Model(&model.StripeSubscriptionInvoice{}).Count(&invoices).Error)
			require.NoError(t, db.Model(&model.StripePaymentAudit{}).Count(&audits).Error)
			require.NoError(t, db.Model(&model.StripeSubscriptionInvoice{}).Where("invoice_id = ?", rejectedID).Count(&rejected).Error)
			assert.EqualValues(t, 3, invoices, "other valid history must recover exactly once")
			assert.EqualValues(t, 3, audits)
			assert.Zero(t, rejected)
		})
	}
}

func stripeObjectEventFixture(t *testing.T, kind, id string) *httptest.ResponseRecorder {
	t.Helper()
	payload, err := common.Marshal(map[string]any{"id": "evt_" + id, "type": kind, "object": "event", "api_version": "2026-10-28.endive", "livemode": false, "data": map[string]any{"object": map[string]any{"id": id}}})
	require.NoError(t, err)
	signed := webhook.GenerateTestSignedPayload(&webhook.UnsignedPayload{Payload: payload, Secret: setting.StripeWebhookSecret, Timestamp: time.Now()})
	r := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(r)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/stripe/webhook", strings.NewReader(string(payload)))
	c.Request.Header.Set("Stripe-Signature", signed.Header)
	StripeWebhook(c)
	return r
}

func stripeSubscriptionTestFixture(t *testing.T, amount int64, promotion bool) (*gorm.DB, model.User, *stripeTestBackend) {
	t.Helper()
	db, user, _ := stripePaymentTestFixture(t)
	setting.StripePromotionCodesEnabled = promotion
	now := time.Now().Unix()
	plan := model.SubscriptionPlan{Title: "daily", PriceAmount: 10, Currency: "CNY", DurationUnit: model.SubscriptionDurationDay, DurationValue: 1, Enabled: true, TotalAmount: 500000, QuotaResetPeriod: model.SubscriptionResetNever, MaxPurchasePerUser: 1, StripePriceId: "price_daily", UpgradeGroup: "pro"}
	require.NoError(t, db.Create(&plan).Error)
	model.InvalidateSubscriptionPlanCache(plan.Id)
	price := &stripe.Price{ID: "price_daily", Active: true, Type: stripe.PriceTypeRecurring, Currency: "cny", UnitAmount: 1000, Recurring: &stripe.PriceRecurring{Interval: stripe.PriceRecurringIntervalDay, IntervalCount: 1}}
	sub := &stripe.Subscription{ID: "sub_fixture", Status: stripe.SubscriptionStatusActive, Customer: &stripe.Customer{ID: "cus_fixture"}, Currency: "cny", CurrentPeriodStart: now - 60, CurrentPeriodEnd: now + 86340, Items: &stripe.SubscriptionItemList{Data: []*stripe.SubscriptionItem{{ID: "si_fixture", Price: price, Quantity: 1}}}}
	invoice := &stripe.Invoice{ID: "in_first", Subscription: sub, Customer: sub.Customer, Status: stripe.InvoiceStatusPaid, Paid: true, CollectionMethod: stripe.InvoiceCollectionMethodChargeAutomatically, BillingReason: stripe.InvoiceBillingReasonSubscriptionCreate, Currency: "cny", Subtotal: 1000, Total: 1000, AmountDue: 1000, AmountPaid: 1000,
		PaymentIntent: &stripe.PaymentIntent{ID: "pi_sub", Status: stripe.PaymentIntentStatusSucceeded, Currency: "cny", Amount: 1000, AmountReceived: 1000},
		Lines:         &stripe.InvoiceLineItemList{Data: []*stripe.InvoiceLineItem{{ID: "il_fixture", Type: stripe.InvoiceLineItemTypeSubscription, Subscription: sub, Price: price, Quantity: 1, Currency: "cny", Amount: 1000, Period: &stripe.Period{Start: sub.CurrentPeriodStart, End: sub.CurrentPeriodEnd}}}},
	}
	session := &stripe.CheckoutSession{ID: "cs_test_sub", URL: "https://checkout.stripe.com/fixture", Mode: stripe.CheckoutSessionModeSubscription, Status: stripe.CheckoutSessionStatusComplete, PaymentStatus: stripe.CheckoutSessionPaymentStatusPaid, Customer: sub.Customer, Subscription: sub, Invoice: invoice, Currency: "cny", AmountSubtotal: 1000, AmountTotal: 1000, TotalDetails: &stripe.CheckoutSessionTotalDetails{}, LineItems: &stripe.LineItemList{Data: []*stripe.LineItem{{Price: price, Quantity: 1, Currency: "cny", AmountSubtotal: 1000, AmountTotal: 1000}}}}
	invoice.Total, invoice.AmountPaid, invoice.AmountDue = amount, amount, amount
	invoice.PaymentIntent.Amount, invoice.PaymentIntent.AmountReceived = amount, amount
	invoice.PaymentIntent.LatestCharge = &stripe.Charge{ID: "ch_paid"}
	session.AllowPromotionCodes = promotion
	session.AmountTotal = amount
	session.TotalDetails.AmountDiscount = 1000 - amount
	session.LineItems.Data[0].AmountTotal = amount
	session.LineItems.Data[0].AmountDiscount = 1000 - amount
	if amount < 1000 {
		invoice.TotalDiscountAmounts = []*stripe.InvoiceTotalDiscountAmount{{Amount: 1000 - amount}}
	}
	if amount == 0 {
		invoice.PaymentIntent = nil
		session.PaymentStatus = stripe.CheckoutSessionPaymentStatusNoPaymentRequired
	}
	old := stripe.GetBackend(stripe.APIBackend)
	fake := &stripeTestBackend{Backend: old, session: session, invoice: invoice, subscription: sub, price: price}
	stripe.SetBackend(stripe.APIBackend, fake)
	t.Cleanup(func() { stripe.SetBackend(stripe.APIBackend, old) })
	r := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(r)
	c.Set("id", user.Id)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/subscription/stripe/pay", strings.NewReader(fmt.Sprintf(`{"plan_id":%d}`, plan.Id)))
	c.Request.Header.Set("Content-Type", "application/json")
	SubscriptionRequestStripePay(c)
	require.Contains(t, r.Body.String(), "pay_link")
	return db, user, fake
}

func TestStripeSubscriptionPendingPurchaseReservesLimit(t *testing.T) {
	db, user, fake := stripeSubscriptionTestFixture(t, 1000, false)
	var order model.SubscriptionOrder
	require.NoError(t, db.Where("trade_no = ?", fake.session.ClientReferenceID).First(&order).Error)
	r := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(r)
	c.Set("id", user.Id)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/subscription/stripe/pay", strings.NewReader(fmt.Sprintf(`{"plan_id":%d}`, order.PlanId)))
	c.Request.Header.Set("Content-Type", "application/json")
	SubscriptionRequestStripePay(c)
	assert.NotContains(t, r.Body.String(), "pay_link")
	var count int64
	require.NoError(t, db.Model(&model.SubscriptionOrder{}).Where("user_id = ?", user.Id).Count(&count).Error)
	assert.EqualValues(t, 1, count)
	assert.Equal(t, 200, stripeWebhookFixture(t, order.TradeNo, fake.session.ID, "cny", 1000, false, "checkout.session.expired", "unpaid", "whsec_fixture", time.Now()).Code)
	fake.session.ID = "cs_test_next"
	r = httptest.NewRecorder()
	c, _ = gin.CreateTestContext(r)
	c.Set("id", user.Id)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/subscription/stripe/pay", strings.NewReader(fmt.Sprintf(`{"plan_id":%d}`, order.PlanId)))
	c.Request.Header.Set("Content-Type", "application/json")
	SubscriptionRequestStripePay(c)
	assert.Contains(t, r.Body.String(), "pay_link", "confirmed expiry releases the pending purchase slot")
	require.NoError(t, db.Model(&model.SubscriptionOrder{}).Where("user_id = ?", user.Id).Count(&count).Error)
	assert.EqualValues(t, 2, count)
}

func TestStripeSubscriptionPaidPeriods(t *testing.T) {
	db, user, fake := stripeSubscriptionTestFixture(t, 1000, false)
	invoice, sub, session, price := fake.invoice, fake.subscription, fake.session, fake.price
	// Invoice may precede checkout.session.completed: first payment still grants only once.
	r := stripeObjectEventFixture(t, "invoice.paid", invoice.ID)
	require.Equal(t, 200, r.Code)
	var grants []model.UserSubscription
	require.NoError(t, db.Where("user_id = ?", user.Id).Find(&grants).Error)
	require.Len(t, grants, 1)
	assert.EqualValues(t, 500000, grants[0].AmountTotal)
	assert.Equal(t, sub.CurrentPeriodEnd, grants[0].EndTime)
	_, err := model.AdminInvalidateUserSubscription(grants[0].Id)
	require.Error(t, err, "local invalidation must not silently leave recurring collection active")
	for range 2 {
		require.Equal(t, 200, stripeObjectEventFixture(t, "invoice.paid", invoice.ID).Code)
	}
	require.Equal(t, 200, stripeWebhookFixture(t, session.ClientReferenceID, session.ID, "cny", 1000, false, "checkout.session.completed", "paid", "whsec_fixture", time.Now()).Code)
	invoice.ID = "in_duplicate_period"
	stripeObjectEventFixture(t, "invoice.paid", invoice.ID)
	var count int64
	require.NoError(t, db.Model(&model.UserSubscription{}).Where("user_id = ?", user.Id).Count(&count).Error)
	assert.EqualValues(t, 1, count)
	price.Active = false // Retiring a Price must not strand an existing paid subscription.
	invoice.ID = "in_cycle"
	invoice.BillingReason = stripe.InvoiceBillingReasonSubscriptionCycle
	sub.CurrentPeriodStart = sub.CurrentPeriodEnd
	sub.CurrentPeriodEnd += 86400
	invoice.Lines.Data[0].Period = &stripe.Period{Start: sub.CurrentPeriodStart, End: sub.CurrentPeriodEnd}
	require.Equal(t, 200, stripeObjectEventFixture(t, "invoice.paid", invoice.ID).Code)
	require.NoError(t, db.Where("user_id = ?", user.Id).Order("id").Find(&grants).Error)
	require.Len(t, grants, 2)
	purchases, err := model.CountUserSubscriptionsByPlan(user.Id, grants[0].PlanId)
	require.NoError(t, err)
	assert.EqualValues(t, 1, purchases, "renewal periods do not consume new purchase slots")
	assert.Equal(t, "default", grants[1].PrevUserGroup, "renewed periods must retain the original group restoration target")
	active, err := model.GetAllActiveUserSubscriptions(user.Id)
	require.NoError(t, err)
	assert.Len(t, active, 1, "future paid period must not be available early")
	invoice.ID = "in_failed"
	invoice.Paid = false
	invoice.Status = stripe.InvoiceStatusOpen
	sub.Status = stripe.SubscriptionStatusPastDue
	require.Equal(t, 200, stripeObjectEventFixture(t, "invoice.payment_failed", invoice.ID).Code)
	sub.CancelAtPeriodEnd = true
	sub.Status = stripe.SubscriptionStatusActive
	require.Equal(t, 200, stripeObjectEventFixture(t, "customer.subscription.updated", sub.ID).Code)
	require.NoError(t, db.Model(&model.UserSubscription{}).Where("user_id = ?", user.Id).Count(&count).Error)
	assert.EqualValues(t, 2, count)
	_, err = model.AdminInvalidateUserSubscription(grants[0].Id)
	require.NoError(t, err)
	invoice.ID = "in_first"
	invoice.Paid = true
	invoice.Status = stripe.InvoiceStatusPaid
	invoice.Lines.Data[0].Period = &stripe.Period{Start: grants[0].StartTime, End: grants[0].EndTime}
	sub.Status = stripe.SubscriptionStatusCanceled
	require.Equal(t, 200, stripeObjectEventFixture(t, "invoice.paid", invoice.ID).Code, "historical paid replay remains idempotent after cancellation")
	require.NoError(t, db.First(&user, user.Id).Error)
	assert.Zero(t, user.Quota, "subscription payments do not also credit the wallet")
}

func TestStripeSubscriptionRejectsOverlappingPaidPeriod(t *testing.T) {
	db, user, fake := stripeSubscriptionTestFixture(t, 1000, false)
	require.Equal(t, 200, stripeObjectEventFixture(t, "invoice.paid", fake.invoice.ID).Code)
	fake.invoice.ID = "in_overlap"
	fake.invoice.BillingReason = stripe.InvoiceBillingReasonSubscriptionCycle
	fake.invoice.Lines.Data[0].Period.Start += 3600
	fake.invoice.Lines.Data[0].Period.End += 3600
	assert.Equal(t, 400, stripeObjectEventFixture(t, "invoice.paid", fake.invoice.ID).Code)
	var count int64
	require.NoError(t, db.Model(&model.UserSubscription{}).Where("user_id = ?", user.Id).Count(&count).Error)
	assert.EqualValues(t, 1, count)
}

func TestStripeSubscriptionPaidBeforeCancellationStillGrants(t *testing.T) {
	for _, afterStop := range []bool{false, true} {
		t.Run(fmt.Sprint(afterStop), func(t *testing.T) {
			db, user, fake := stripeSubscriptionTestFixture(t, 1000, false)
			fake.subscription.Status = stripe.SubscriptionStatusCanceled
			fake.subscription.CanceledAt = time.Now().Unix() - 10
			paidAt := fake.subscription.CanceledAt - 1
			want := 200
			if afterStop {
				paidAt += 2
				want = 400
			}
			fake.invoice.StatusTransitions = &stripe.InvoiceStatusTransitions{PaidAt: paidAt}
			assert.Equal(t, want, stripeObjectEventFixture(t, "invoice.paid", fake.invoice.ID).Code)
			var count int64
			require.NoError(t, db.Model(&model.UserSubscription{}).Where("user_id = ?", user.Id).Count(&count).Error)
			if afterStop {
				assert.Zero(t, count)
			} else {
				assert.EqualValues(t, 1, count)
			}
		})
	}
}

func TestStripeSubscriptionScheduledCancellationUsesActualEnd(t *testing.T) {
	db, user, fake := stripeSubscriptionTestFixture(t, 1000, false)
	fake.subscription.Status = stripe.SubscriptionStatusCanceled
	fake.subscription.CanceledAt = time.Now().Unix() - 60
	fake.subscription.EndedAt = time.Now().Unix() - 10
	fake.invoice.StatusTransitions = &stripe.InvoiceStatusTransitions{PaidAt: fake.subscription.EndedAt - 1}
	assert.Equal(t, 200, stripeObjectEventFixture(t, "invoice.paid", fake.invoice.ID).Code)
	var count int64
	require.NoError(t, db.Model(&model.UserSubscription{}).Where("user_id = ?", user.Id).Count(&count).Error)
	assert.EqualValues(t, 1, count)
}

func TestStripeSubscriptionUnavailableCannotGrantFutureFreePeriod(t *testing.T) {
	for _, status := range []stripe.SubscriptionStatus{stripe.SubscriptionStatusUnpaid, stripe.SubscriptionStatusPastDue} {
		t.Run(string(status), func(t *testing.T) {
			db, user, fake := stripeSubscriptionTestFixture(t, 0, true)
			fake.subscription.Status = status
			fake.invoice.Lines.Data[0].Period = &stripe.Period{Start: time.Now().Unix() + 60, End: time.Now().Unix() + 86460}
			assert.Equal(t, 400, stripeObjectEventFixture(t, "invoice.paid", fake.invoice.ID).Code)
			var count int64
			require.NoError(t, db.Model(&model.UserSubscription{}).Where("user_id = ?", user.Id).Count(&count).Error)
			assert.Zero(t, count)
		})
	}
}

func TestStripeOrphanedRejectedCheckoutReleasesReservation(t *testing.T) {
	db, _, fake := stripeSubscriptionTestFixture(t, 1000, false)
	var order model.SubscriptionOrder
	require.NoError(t, db.Where("trade_no = ?", fake.session.ClientReferenceID).First(&order).Error)
	require.NoError(t, db.Model(&order).Update("stripe_session_id", "").Error)
	order.StripeSessionId = ""
	fake.checkoutFailure = &stripe.Error{Type: stripe.ErrorTypeInvalidRequest, HTTPStatusCode: 404, Param: "customer", Code: stripe.ErrorCodeResourceMissing}
	assert.Error(t, reconcileStripeSubscriptionOrder(context.Background(), &order, model.GetDBTimestamp()))
	require.NoError(t, db.First(&order, order.Id).Error)
	assert.Equal(t, common.TopUpStatusFailed, order.Status)
}

func TestStripeAdminCompletionUsesCanonicalReceipt(t *testing.T) {
	for _, amount := range []int64{900, 0} {
		t.Run(fmt.Sprint(amount), func(t *testing.T) {
			db, user, order := stripePaymentTestFixture(t)
			require.NoError(t, db.Model(&order).Update("stripe_allow_discount", true).Error)
			fake := stripe.GetBackend(stripe.APIBackend).(*stripeTestBackend)
			fake.session.AmountTotal = amount
			fake.session.TotalDetails.AmountDiscount = 1000 - amount
			fake.session.LineItems.Data[0].AmountTotal = amount
			fake.session.LineItems.Data[0].AmountDiscount = 1000 - amount
			fake.session.PaymentIntent.Amount, fake.session.PaymentIntent.AmountReceived = amount, amount
			if amount == 0 {
				fake.session.PaymentStatus = stripe.CheckoutSessionPaymentStatusNoPaymentRequired
				fake.session.PaymentIntent = nil
			}
			common.QuotaPerUnit = 1000000
			r := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(r)
			c.Request = httptest.NewRequest(http.MethodPost, "/api/user/topup/complete", strings.NewReader(fmt.Sprintf(`{"trade_no":%q}`, order.TradeNo)))
			c.Request.Header.Set("Content-Type", "application/json")
			AdminCompleteTopUp(c)
			require.NoError(t, db.First(&user, user.Id).Error)
			assert.Equal(t, 500000, user.Quota)
			current := model.GetTopUpByTradeNo(order.TradeNo)
			assert.Equal(t, amount, current.PaymentAmount)
			var intent model.StripePaymentAudit
			assert.NoError(t, db.Where("reference = ?", "topup:"+order.TradeNo).First(&intent).Error)
		})
	}
}

func TestStripeKnownCreateFailureReleasesReservation(t *testing.T) {
	db, user, fake := stripeSubscriptionTestFixture(t, 1000, false)
	var order model.SubscriptionOrder
	require.NoError(t, db.Where("trade_no = ?", fake.session.ClientReferenceID).First(&order).Error)
	require.Equal(t, 200, stripeWebhookFixture(t, order.TradeNo, fake.session.ID, "cny", 1000, false, "checkout.session.expired", "unpaid", "whsec_fixture", time.Now()).Code)
	fake.checkoutFailure = &stripe.Error{Type: stripe.ErrorTypeInvalidRequest, HTTPStatusCode: 404, Param: "customer", Code: stripe.ErrorCodeResourceMissing}
	for attempt := range 2 {
		if attempt == 1 {
			fake.checkoutFailure = nil
			fake.session.ID = "cs_test_retry"
		}
		r := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(r)
		c.Set("id", user.Id)
		c.Request = httptest.NewRequest(http.MethodPost, "/api/subscription/stripe/pay", strings.NewReader(fmt.Sprintf(`{"plan_id":%d}`, order.PlanId)))
		c.Request.Header.Set("Content-Type", "application/json")
		SubscriptionRequestStripePay(c)
		if attempt == 0 {
			assert.NotContains(t, r.Body.String(), "pay_link")
		} else {
			assert.Contains(t, r.Body.String(), "pay_link", "a definite pre-execution rejection must not permanently reserve the purchase slot")
		}
	}
}

func TestStripeSubscriptionInvoiceProvenance(t *testing.T) {
	for _, tc := range []struct {
		name   string
		amount int64
		status int
		grants int
	}{
		{"discount", 900, 200, 1}, {"free promotion", 0, 200, 1}, {"out of band", 1000, 400, 0}, {"customer credit", 1000, 400, 0}, {"manual invoice", 1000, 400, 0}, {"proration", 1000, 400, 0}, {"wrong price", 1000, 400, 0}, {"refunded payment", 1000, 400, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, user, fake := stripeSubscriptionTestFixture(t, tc.amount, true)
			switch tc.name {
			case "out of band":
				fake.invoice.PaidOutOfBand = true
			case "customer credit":
				fake.invoice.StartingBalance = -100
			case "manual invoice":
				fake.invoice.BillingReason = stripe.InvoiceBillingReasonManual
			case "proration":
				fake.invoice.Lines.Data[0].Proration = true
			case "wrong price":
				fake.invoice.Lines.Data[0].Price = &stripe.Price{ID: "price_other"}
			case "refunded payment":
				fake.invoice.PaymentIntent.LatestCharge = &stripe.Charge{ID: "ch_refunded", Refunded: true, AmountRefunded: 1000}
			}
			r := stripeObjectEventFixture(t, "invoice.paid", fake.invoice.ID)
			assert.Equal(t, tc.status, r.Code)
			var count int64
			require.NoError(t, db.Model(&model.UserSubscription{}).Where("user_id = ?", user.Id).Count(&count).Error)
			assert.EqualValues(t, tc.grants, count)
			require.NoError(t, db.First(&user, user.Id).Error)
			assert.Zero(t, user.Quota)
			assert.Zero(t, user.AffQuota)
		})
	}
}

func TestStripeSubscriptionCheckoutClosure(t *testing.T) {
	for _, tc := range []struct{ event, status string }{{"checkout.session.expired", common.TopUpStatusExpired}, {"checkout.session.async_payment_failed", common.TopUpStatusPending}} {
		t.Run(tc.event, func(t *testing.T) {
			db, _, fake := stripeSubscriptionTestFixture(t, 900, true)
			r := stripeWebhookFixture(t, fake.session.ClientReferenceID, fake.session.ID, "cny", 900, false, tc.event, "unpaid", "whsec_fixture", time.Now())
			assert.Equal(t, 200, r.Code)
			var order model.SubscriptionOrder
			require.NoError(t, db.Where("trade_no = ?", fake.session.ClientReferenceID).First(&order).Error)
			assert.Equal(t, tc.status, order.Status)
			if tc.status == common.TopUpStatusPending {
				require.Equal(t, 200, stripeObjectEventFixture(t, "invoice.paid", fake.invoice.ID).Code)
				require.NoError(t, db.First(&order, order.Id).Error)
				assert.Equal(t, common.TopUpStatusSuccess, order.Status)
			}
		})
	}
}

func TestStripeWalletDiscountReceipt(t *testing.T) {
	t.Setenv("REFERRAL_REWARDS_ENABLED", "true")
	for _, tc := range []struct {
		name                  string
		amount                int64
		price                 string
		promotion             bool
		wantStatus, wantQuota int
	}{
		{"paid discount", 900, "price_fixture", true, 200, 500000},
		{"full discount", 0, "price_fixture", true, 200, 500000},
		{"full discount paid status", 0, "price_fixture", true, 200, 500000},
		{"full discount unpaid status", 0, "price_fixture", true, 400, 0},
		{"discount forbidden", 900, "price_fixture", false, 400, 0},
		{"substituted price", 900, "price_other", true, 400, 0},
		{"substituted quantity", 900, "price_fixture", true, 400, 0},
		{"substituted merchant", 900, "price_fixture", true, 400, 0},
		{"unexpected tax", 900, "price_fixture", true, 400, 0},
		{"provider unavailable", 900, "price_fixture", true, 500, 0},
		{"refunded before webhook", 1000, "price_fixture", false, 400, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, user, _ := stripePaymentTestFixture(t)
			inviter := model.User{Username: "receipt_inviter", AffCode: "receipt-inviter", Group: "default", Status: common.UserStatusEnabled}
			require.NoError(t, db.Create(&inviter).Error)
			require.NoError(t, db.Create(&model.ReferralChannel{UserId: inviter.Id, Enabled: true, RebateBps: 1000}).Error)
			require.NoError(t, db.Create(&model.ReferralRegistration{UserId: user.Id, InviterId: inviter.Id, ReferralCode: "fixture"}).Error)
			setting.StripePromotionCodesEnabled = tc.promotion
			canonical := &stripe.CheckoutSession{ID: "cs_test_discount", URL: "https://checkout.stripe.com/fixture", Mode: stripe.CheckoutSessionModePayment, Currency: "cny", AmountSubtotal: 1000, AmountTotal: tc.amount,
				Status: stripe.CheckoutSessionStatusComplete, PaymentStatus: stripe.CheckoutSessionPaymentStatusPaid, AllowPromotionCodes: tc.promotion,
				Customer: &stripe.Customer{ID: "cus_fixture"}, PaymentIntent: &stripe.PaymentIntent{ID: "pi_fixture", LatestCharge: &stripe.Charge{ID: "ch_paid"}, Status: stripe.PaymentIntentStatusSucceeded, Amount: tc.amount, AmountReceived: tc.amount, Currency: "cny"},
				TotalDetails: &stripe.CheckoutSessionTotalDetails{AmountDiscount: 1000 - tc.amount},
				LineItems:    &stripe.LineItemList{Data: []*stripe.LineItem{{Price: &stripe.Price{ID: "price_fixture", Currency: "cny", UnitAmount: 1000}, Quantity: 1, Currency: "cny", AmountSubtotal: 1000, AmountTotal: tc.amount, AmountDiscount: 1000 - tc.amount}}},
			}
			if tc.amount == 0 {
				canonical.PaymentStatus = stripe.CheckoutSessionPaymentStatusNoPaymentRequired
				canonical.PaymentIntent = nil
				if tc.name == "full discount paid status" {
					canonical.PaymentStatus = stripe.CheckoutSessionPaymentStatusPaid
				} else if tc.name == "full discount unpaid status" {
					canonical.PaymentStatus = stripe.CheckoutSessionPaymentStatusUnpaid
				}
			}
			old := stripe.GetBackend(stripe.APIBackend)
			fake := &stripeTestBackend{Backend: old, session: canonical}
			stripe.SetBackend(stripe.APIBackend, fake)
			t.Cleanup(func() { stripe.SetBackend(stripe.APIBackend, old) })
			r := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(r)
			c.Set("id", user.Id)
			c.Request = httptest.NewRequest(http.MethodPost, "/api/user/stripe/pay", strings.NewReader(`{"amount":1,"payment_method":"stripe"}`))
			c.Request.Header.Set("Content-Type", "application/json")
			RequestStripePay(c)
			require.Contains(t, r.Body.String(), "pay_link")
			var order model.TopUp
			require.NoError(t, db.Where("stripe_session_id = ?", canonical.ID).First(&order).Error)
			canonical.LineItems.Data[0].Price.ID = tc.price
			switch tc.name {
			case "substituted quantity":
				canonical.LineItems.Data[0].Quantity = 2
			case "substituted merchant":
				fake.accountID = "acct_other"
			case "unexpected tax":
				canonical.TotalDetails.AmountTax = 10
			case "provider unavailable":
				fake.failure = errors.New("fixture Stripe unavailable")
			case "refunded before webhook":
				canonical.PaymentIntent.LatestCharge = &stripe.Charge{ID: "ch_refunded", Refunded: true, AmountRefunded: 1000}
			}
			paymentStatus := canonical.PaymentStatus
			if tc.name == "full discount unpaid status" {
				paymentStatus = stripe.CheckoutSessionPaymentStatusPaid
			}
			r = stripeWebhookFixture(t, order.TradeNo, canonical.ID, "cny", tc.amount, false, "checkout.session.completed", string(paymentStatus), "whsec_fixture", time.Now())
			assert.Equal(t, tc.wantStatus, r.Code)
			require.NoError(t, db.First(&user, user.Id).Error)
			assert.Equal(t, tc.wantQuota, user.Quota)
			require.NoError(t, db.First(&inviter, inviter.Id).Error)
			wantReward := 0
			if tc.wantQuota > 0 && tc.amount > 0 {
				wantReward = 45000
			}
			assert.Equal(t, wantReward, inviter.AffQuota, "free promotional credit must not create a paid referral reward")
			if tc.wantQuota > 0 {
				assert.Equal(t, "cus_fixture", user.StripeCustomer)
				assert.Equal(t, tc.amount, model.GetTopUpByTradeNo(order.TradeNo).PaymentAmount)
				fake.failure = errors.New("fixture provider unavailable after committed payment")
				for range 2 {
					r = stripeWebhookFixture(t, order.TradeNo, canonical.ID, "cny", tc.amount, false, "checkout.session.completed", string(canonical.PaymentStatus), "whsec_fixture", time.Now())
					assert.Equal(t, 200, r.Code)
				}
				require.NoError(t, db.First(&user, user.Id).Error)
				require.NoError(t, db.First(&inviter, inviter.Id).Error)
				assert.Equal(t, 500000, user.Quota)
				assert.Equal(t, wantReward, inviter.AffQuota)
				var logs int64
				require.NoError(t, db.Model(&model.Log{}).Where("type = ?", model.LogTypeTopup).Count(&logs).Error)
				assert.EqualValues(t, 1, logs)
			}
		})
	}
}

func TestStripeCNYWalletQuoteAndReceipt(t *testing.T) {
	for _, tc := range []struct {
		name, body   string
		minor, quota int64
		valid        bool
	}{
		{"minimum", `{"amount_cny_minor":1000,"expected_exchange_rate":"6.7","payment_method":"stripe"}`, 1000, 746269, true},
		{"formal enterprise", `{"amount_cny_minor":1000,"expected_exchange_rate":"6.7","payment_method":"stripe"}`, 1000, 746269, true},
		{"expired enterprise", `{"amount_cny_minor":1000,"expected_exchange_rate":"6.7","payment_method":"stripe"}`, 1000, 746269, true},
		{"exhausted enterprise", `{"amount_cny_minor":1000,"expected_exchange_rate":"6.7","payment_method":"stripe"}`, 1000, 746269, true},
		{"active enterprise", `{"amount_cny_minor":1000,"expected_exchange_rate":"6.7","payment_method":"stripe"}`, 1000, 0, false},
		{"other pilot user", `{"amount_cny_minor":1000,"expected_exchange_rate":"6.7","payment_method":"stripe"}`, 1000, 0, false},
		{"invalid pilot configuration", `{"amount_cny_minor":1000,"expected_exchange_rate":"6.7","payment_method":"stripe"}`, 1000, 0, false},
		{"decimal yuan", `{"amount_cny_minor":2010,"expected_exchange_rate":"6.7","payment_method":"stripe"}`, 2010, 1500000, true},
		{"group bonus", `{"amount_cny_minor":2010,"expected_exchange_rate":"6.7","payment_method":"stripe"}`, 2010, 3000000, true},
		{"maximum", `{"amount_cny_minor":200000,"expected_exchange_rate":"6.7","payment_method":"stripe"}`, 200000, 149253731, true},
		{"below minimum", `{"amount_cny_minor":999,"expected_exchange_rate":"6.7","payment_method":"stripe"}`, 999, 0, false},
		{"above maximum", `{"amount_cny_minor":200001,"expected_exchange_rate":"6.7","payment_method":"stripe"}`, 200001, 0, false},
		{"negative", `{"amount_cny_minor":-1000,"expected_exchange_rate":"6.7","payment_method":"stripe"}`, -1000, 0, false},
		{"fractional fen", `{"amount_cny_minor":1000.1,"expected_exchange_rate":"6.7","payment_method":"stripe"}`, 0, 0, false},
		{"overflow", `{"amount_cny_minor":9223372036854775808,"expected_exchange_rate":"6.7","payment_method":"stripe"}`, 0, 0, false},
		{"stale rate", `{"amount_cny_minor":1000,"expected_exchange_rate":"6.8","payment_method":"stripe"}`, 1000, 0, false},
		{"missing rate", `{"amount_cny_minor":1000,"payment_method":"stripe"}`, 1000, 0, false},
		{"noncanonical rate", `{"amount_cny_minor":1000,"expected_exchange_rate":"67e-1","payment_method":"stripe"}`, 1000, 0, false},
		{"extreme exponent rate", `{"amount_cny_minor":1000,"expected_exchange_rate":"1e2147483647","payment_method":"stripe"}`, 1000, 0, false},
		{"stale credit", `{"amount_cny_minor":1000,"expected_exchange_rate":"6.7","expected_credited_quota":1492538,"payment_method":"stripe"}`, 1000, 0, false},
		{"legacy units", `{"amount":10,"payment_method":"stripe"}`, 0, 0, false},
		{"ambiguous units", `{"amount":10,"amount_cny_minor":1000,"expected_exchange_rate":"6.7","payment_method":"stripe"}`, 1000, 0, false},
		{"wrong provider price", `{"amount_cny_minor":1000,"expected_exchange_rate":"6.7","payment_method":"stripe"}`, 1000, 0, false},
		{"mode changed during Checkout", `{"amount_cny_minor":1000,"expected_exchange_rate":"6.7","payment_method":"stripe"}`, 1000, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, user, _ := stripePaymentTestFixture(t)
			oldMode, oldRate, oldMin := setting.StripeCNYTopUpEnabled, setting.StripeUnitPrice, setting.StripeMinTopUp
			switch tc.name {
			case "expired enterprise":
				t.Setenv("STRIPE_WALLET_PILOT_USER_ID", fmt.Sprint(user.Id))
			case "other pilot user":
				t.Setenv("STRIPE_WALLET_PILOT_USER_ID", fmt.Sprint(user.Id+1))
			case "invalid pilot configuration":
				t.Setenv("STRIPE_WALLET_PILOT_USER_ID", "invalid")
			}
			if tc.name == "formal enterprise" {
				require.NoError(t, db.Create(&model.EnterpriseTrial{
					UserId: user.Id, Status: "formal", CustomerRef: "formal-wallet-customer",
					InviteId: "formal-wallet-invite", Models: "[]",
				}).Error)
			}
			var trial *model.EnterpriseTrial
			var trialKey, otherKey model.Token
			if tc.name == "expired enterprise" || tc.name == "exhausted enterprise" || tc.name == "active enterprise" {
				t.Setenv("ENTERPRISE_TRIAL_ENABLED", "true")
				t.Setenv("ENTERPRISE_FORMAL_GROUP", "default")
				user.Role, user.Group, user.Quota = common.RoleCommonUser, "trial", 100
				require.NoError(t, db.Save(&user).Error)
				now := time.Now().Unix()
				sub := model.UserSubscription{UserId: user.Id, PlanId: 1, AmountTotal: 1000, Status: "active", StartTime: now - 3600, EndTime: now + 3600}
				if tc.name == "expired enterprise" {
					sub.EndTime, sub.Status = now-60, "expired"
				}
				if tc.name == "exhausted enterprise" {
					sub.AmountUsed = sub.AmountTotal
				}
				require.NoError(t, db.Create(&sub).Error)
				invite := model.OnboardingInvite{PublicId: "enterprise-wallet", SourceId: "fixture", CustomerKind: "enterprise", UsedAt: now - 3600, UsedBy: user.Id}
				require.NoError(t, db.Create(&invite).Error)
				trial = &model.EnterpriseTrial{UserId: user.Id, Status: "trial", SubscriptionId: &sub.Id, PlanId: sub.PlanId,
					CustomerRef: "enterprise-wallet", InviteId: invite.PublicId, Models: "[]", TrialGroup: "trial", ExpiresAt: sub.EndTime}
				require.NoError(t, db.Create(trial).Error)
				if tc.valid {
					trialKey = model.Token{UserId: user.Id, Key: strings.Repeat("t", 48), Group: "trial", Status: common.TokenStatusEnabled, ModelLimitsEnabled: true, ModelLimits: "gpt-6-luna"}
					otherKey = model.Token{UserId: user.Id, Key: strings.Repeat("o", 48), Group: "auto", Status: common.TokenStatusDisabled}
					require.NoError(t, db.Create(&trialKey).Error)
					require.NoError(t, db.Create(&otherKey).Error)
				}
				if tc.valid {
					overview, err := model.GetEnterpriseTrialOverview(user.Id)
					require.NoError(t, err)
					assert.Zero(t, overview.AmountRemaining)
					_, err = model.ValidateEnterpriseTrialAccess(user.Id)
					require.ErrorIs(t, err, model.ErrEnterpriseTrialDenied)
				}
			}
			if tc.name == "group bonus" {
				oldRatios := common.TopupGroupRatio2JSONString()
				t.Cleanup(func() { require.NoError(t, common.UpdateTopupGroupRatioByJSONString(oldRatios)) })
				require.NoError(t, common.UpdateTopupGroupRatioByJSONString(`{"default":2}`))
			}
			setting.StripeCNYTopUpEnabled, setting.StripeUnitPrice, setting.StripeMinTopUp = true, 6.7, 10
			t.Cleanup(func() {
				setting.StripeCNYTopUpEnabled, setting.StripeUnitPrice, setting.StripeMinTopUp = oldMode, oldRate, oldMin
			})
			canonical := &stripe.CheckoutSession{ID: "cs_test_cny_fen", URL: "https://checkout.stripe.com/fixture", Mode: stripe.CheckoutSessionModePayment, Currency: "cny", AmountSubtotal: tc.minor, AmountTotal: tc.minor,
				Customer: &stripe.Customer{ID: "cus_fixture"}, PaymentIntent: &stripe.PaymentIntent{ID: "pi_fixture", LatestCharge: &stripe.Charge{ID: "ch_paid"}, Status: stripe.PaymentIntentStatusSucceeded, Amount: tc.minor, AmountReceived: tc.minor, Currency: "cny"},
				TotalDetails: &stripe.CheckoutSessionTotalDetails{}, LineItems: &stripe.LineItemList{Data: []*stripe.LineItem{{Price: &stripe.Price{ID: "price_fixture", Currency: "cny", UnitAmount: 1}, Quantity: tc.minor, Currency: "cny", AmountSubtotal: tc.minor, AmountTotal: tc.minor}}}}
			old := stripe.GetBackend(stripe.APIBackend)
			fake := &stripeTestBackend{Backend: old, session: canonical}
			if tc.name == "wrong provider price" || tc.name == "mode changed during Checkout" {
				canonical.LineItems.Data[0].Price.UnitAmount = 670
				canonical.AmountSubtotal, canonical.AmountTotal = tc.minor*670, tc.minor*670
				canonical.LineItems.Data[0].AmountSubtotal, canonical.LineItems.Data[0].AmountTotal = tc.minor*670, tc.minor*670
			}
			if tc.name == "mode changed during Checkout" {
				fake.onCheckout = func() { setting.StripeCNYTopUpEnabled = false }
			}
			stripe.SetBackend(stripe.APIBackend, fake)
			t.Cleanup(func() { stripe.SetBackend(stripe.APIBackend, old) })
			if os.Getenv("STRIPE_WALLET_PILOT_USER_ID") != "" {
				info := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(info)
				c.Set("id", user.Id)
				GetTopUpInfo(c)
				var response struct {
					Success bool `json:"success"`
					Data    struct {
						Enabled bool `json:"enable_stripe_topup"`
					} `json:"data"`
				}
				require.NoError(t, common.Unmarshal(info.Body.Bytes(), &response))
				assert.True(t, response.Success)
				assert.Equal(t, tc.valid, response.Data.Enabled)
			}
			quote := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(quote)
			c.Set("id", user.Id)
			c.Request = httptest.NewRequest(http.MethodPost, "/api/user/stripe/amount", strings.NewReader(tc.body))
			c.Request.Header.Set("Content-Type", "application/json")
			RequestStripeAmount(c)
			if tc.name == "other pilot user" || tc.name == "invalid pilot configuration" {
				assert.Contains(t, quote.Body.String(), "Unsupported payment channel")
			}
			if tc.valid {
				var response struct {
					CreditedQuota int64  `json:"credited_quota"`
					ExchangeRate  string `json:"exchange_rate"`
				}
				require.NoError(t, common.Unmarshal(quote.Body.Bytes(), &response))
				assert.Equal(t, tc.quota, response.CreditedQuota)
				assert.Equal(t, "6.7", response.ExchangeRate)
			}
			pay := httptest.NewRecorder()
			var request map[string]any
			require.NoError(t, common.UnmarshalJsonStr(tc.body, &request))
			if tc.name != "stale credit" {
				request["expected_credited_quota"] = max(tc.quota, 746269)
			}
			payBody, err := common.Marshal(request)
			require.NoError(t, err)
			c, _ = gin.CreateTestContext(pay)
			c.Set("id", user.Id)
			c.Request = httptest.NewRequest(http.MethodPost, "/api/user/stripe/pay", bytes.NewReader(payBody))
			c.Request.Header.Set("Content-Type", "application/json")
			oldOrigins := common.SessionCookieTrustedURLs
			common.SessionCookieTrustedURLs = []string{"https://www.wallet.example"}
			t.Cleanup(func() { common.SessionCookieTrustedURLs = oldOrigins })
			c.Request.Host = "www.wallet.example"
			c.Request.Header.Set("Origin", "https://www.wallet.example")
			RequestStripePay(c)
			if tc.name == "other pilot user" || tc.name == "invalid pilot configuration" {
				assert.Contains(t, pay.Body.String(), "Unsupported payment channel")
			}
			if !tc.valid {
				assert.NotContains(t, pay.Body.String(), "pay_link")
				var count int64
				require.NoError(t, db.Model(&model.TopUp{}).Where("stripe_session_id = ?", canonical.ID).Count(&count).Error)
				assert.Zero(t, count)
				return
			}
			require.Contains(t, pay.Body.String(), "pay_link")
			assert.Equal(t, "https://www.wallet.example/wallet?show_history=true", fake.checkoutSuccess)
			assert.Equal(t, "https://www.wallet.example/wallet", fake.checkoutCancel)
			var order model.TopUp
			require.NoError(t, db.Where("stripe_session_id = ?", canonical.ID).First(&order).Error)
			assert.Equal(t, tc.minor, order.Amount)
			assert.EqualValues(t, tc.quota, order.StripeCreditedQuota)
			beforeQuota := user.Quota
			if trial != nil {
				require.NotNil(t, order.StripeFormalGroup)
				assert.Equal(t, "default", *order.StripeFormalGroup)
				unpaid := stripeWebhookFixture(t, order.TradeNo, canonical.ID, "cny", tc.minor, false, "checkout.session.completed", "unpaid", "whsec_fixture", time.Now())
				require.Equal(t, http.StatusOK, unpaid.Code)
				require.NoError(t, db.First(&user, user.Id).Error)
				assert.Equal(t, beforeQuota, user.Quota)
				require.NoError(t, db.First(trial, trial.Id).Error)
				assert.Equal(t, "trial", trial.Status)
				if tc.name == "expired enterprise" {
					// Settlement must complete with only the transaction's connection available.
					sqlDB, err := db.DB()
					require.NoError(t, err)
					sqlDB.SetMaxOpenConns(1)
					ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
					defer cancel()
					model.DB = db.WithContext(ctx)
					defer func() { model.DB = db }()
				}
			}
			// Rate/mode changes after Checkout creation cannot reprice the order.
			setting.StripeCNYTopUpEnabled, setting.StripeUnitPrice = false, 99
			canonical.Status, canonical.PaymentStatus = stripe.CheckoutSessionStatusComplete, stripe.CheckoutSessionPaymentStatusPaid
			for range 2 {
				r := stripeWebhookFixture(t, order.TradeNo, canonical.ID, "cny", tc.minor, false, "checkout.session.completed", "paid", "whsec_fixture", time.Now())
				assert.Equal(t, http.StatusOK, r.Code)
			}
			require.NoError(t, db.First(&user, user.Id).Error)
			assert.EqualValues(t, tc.quota+int64(beforeQuota), user.Quota)
			if trial != nil {
				require.NoError(t, db.First(trial, trial.Id).Error)
				assert.Equal(t, "formal", trial.Status)
				assert.Equal(t, order.TradeNo, trial.ConversionRef)
				assert.Equal(t, "default", user.Group)
				var storedKey model.Token
				require.NoError(t, db.Take(&storedKey, trialKey.Id).Error)
				assert.Empty(t, storedKey.Group)
				assert.True(t, storedKey.ModelLimitsEnabled)
				assert.Equal(t, trialKey.ModelLimits, storedKey.ModelLimits)
				storedKey = model.Token{}
				require.NoError(t, db.Take(&storedKey, otherKey.Id).Error)
				assert.Equal(t, "auto", storedKey.Group)
				assert.Equal(t, common.TokenStatusDisabled, storedKey.Status)
				var events int64
				require.NoError(t, db.Model(&model.OnboardingInviteEvent{}).Where("invite_id = ? AND reason_code = ?", trial.InviteId, "stripe_checkout").Count(&events).Error)
				assert.EqualValues(t, 1, events)
				_, err = model.ValidateEnterpriseTrialAccess(user.Id)
				require.NoError(t, err)
			}
		})
	}
}

func TestStripeWalletConfigurationBoundaries(t *testing.T) {
	t.Run("self-service eligibility", func(t *testing.T) {
		db, user, _ := stripePaymentTestFixture(t)
		setting.StripeCNYTopUpEnabled = true
		type availability struct {
			Restricted bool                `json:"enterprise_topup_restricted"`
			Stripe     bool                `json:"enable_stripe_topup"`
			CNY        bool                `json:"stripe_cny_topup_enabled"`
			Redemption bool                `json:"enable_redemption"`
			Methods    []map[string]string `json:"pay_methods"`
		}
		getAvailability := func() availability {
			r := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(r)
			c.Set("id", user.Id)
			GetTopUpInfo(c)
			var body struct {
				Success bool         `json:"success"`
				Data    availability `json:"data"`
			}
			require.NoError(t, common.Unmarshal(r.Body.Bytes(), &body))
			require.True(t, body.Success, r.Body.String())
			return body.Data
		}
		baseline := getAvailability()
		require.False(t, baseline.Restricted)
		require.True(t, baseline.Stripe && baseline.CNY && baseline.Redemption)
		require.NotEmpty(t, baseline.Methods)

		invite := model.OnboardingInvite{
			PublicId: "wallet-test-invite", TokenDigest: "wallet-test-digest",
			CustomerKind: "enterprise", UsedAt: time.Now().Unix(), UsedBy: user.Id,
		}
		require.NoError(t, db.Create(&invite).Error)
		assert.Equal(t, availability{Restricted: true, Methods: []map[string]string{}}, getAvailability())

		trial := model.EnterpriseTrial{
			UserId: user.Id, CustomerRef: "wallet-test-customer", InviteId: invite.PublicId,
			Status: "trial", ExpiresAt: time.Now().Add(-time.Hour).Unix(), Models: "[]",
		}
		require.NoError(t, db.Create(&trial).Error)
		assert.Equal(t, availability{Restricted: true, Methods: []map[string]string{}}, getAvailability())

		postWallet := func(path, body string, handler gin.HandlerFunc) string {
			r := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(r)
			c.Set("id", user.Id)
			c.Request = httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
			c.Request.Header.Set("Content-Type", "application/json")
			handler(c)
			return r.Body.String()
		}
		for _, tc := range []struct {
			path    string
			handler gin.HandlerFunc
		}{
			{"/api/user/pay", RequestEpay},
			{"/api/user/stripe/pay", RequestStripePay},
			{"/api/user/creem/pay", RequestCreemPay},
			{"/api/user/waffo/pay", RequestWaffoPay},
			{"/api/user/waffo-pancake/pay", RequestWaffoPancakePay},
		} {
			assert.Contains(t, postWallet(tc.path, "{}", tc.handler),
				"Self-service payments are unavailable for enterprise trial accounts.", tc.path)
		}

		require.NoError(t, db.AutoMigrate(&model.Redemption{}))
		t.Cleanup(func() { require.NoError(t, db.Migrator().DropTable(&model.Redemption{})) })
		code := model.Redemption{Key: strings.Repeat("e", 32), Quota: 10000, Status: common.RedemptionCodeStatusEnabled}
		require.NoError(t, db.Create(&code).Error)
		redeemBody, err := common.Marshal(gin.H{"key": code.Key})
		require.NoError(t, err)
		assert.Contains(t, postWallet("/api/user/topup", string(redeemBody), TopUp),
			"Self-service payments are unavailable for enterprise trial accounts.")
		require.NoError(t, db.First(&code, code.Id).Error)
		assert.Equal(t, common.RedemptionCodeStatusEnabled, code.Status)
		require.NoError(t, db.First(&user, user.Id).Error)
		assert.Zero(t, user.Quota)

		require.NoError(t, db.Model(&trial).Update("status", "formal").Error)
		assert.Equal(t, baseline, getAvailability())
		var redeemed struct {
			Success bool
			Data    int
		}
		require.NoError(t, common.Unmarshal([]byte(postWallet("/api/user/topup", string(redeemBody), TopUp)), &redeemed))
		assert.True(t, redeemed.Success)
		assert.Equal(t, code.Quota, redeemed.Data)
		require.NoError(t, db.First(&user, user.Id).Error)
		assert.Equal(t, code.Quota, user.Quota)
		require.NoError(t, db.First(&code, code.Id).Error)
		assert.Equal(t, user.Id, code.UsedUserId)
	})

	t.Run("legacy price cannot use the CNY cent price", func(t *testing.T) {
		_, user, _ := stripePaymentTestFixture(t)
		oldMode, oldRate := setting.StripeCNYTopUpEnabled, setting.StripeUnitPrice
		setting.StripeCNYTopUpEnabled, setting.StripeUnitPrice = false, 6.7
		t.Cleanup(func() { setting.StripeCNYTopUpEnabled, setting.StripeUnitPrice = oldMode, oldRate })
		for _, flip := range []bool{false, true} {
			setting.StripeCNYTopUpEnabled = false
			config := setting.CurrentStripeConfig()
			quote, err := quoteStripeTopUp(&StripePayRequest{Amount: 1000}, user.Group, config)
			require.NoError(t, err)
			fake := stripe.GetBackend(stripe.APIBackend).(*stripeTestBackend)
			fake.session = &stripe.CheckoutSession{ID: "cs_test_wrong_cent", URL: "https://checkout.stripe.com/fixture", Currency: "cny", AmountSubtotal: 1000, AmountTotal: 1000, LineItems: &stripe.LineItemList{Data: []*stripe.LineItem{{Price: &stripe.Price{ID: "price_fixture", Currency: "cny", UnitAmount: 1}, Quantity: 1000, AmountSubtotal: 1000}}}}
			if flip {
				fake.onCheckout = func() { setting.StripeCNYTopUpEnabled = true }
			}
			checkout, err := genStripeCheckout(context.Background(), "wrong-cent", "", "", quote, "", "", config)
			assert.Error(t, err)
			assert.Nil(t, checkout)
		}
	})
	t.Run("read-only methods and response maps", func(t *testing.T) {
		_, user, _ := stripePaymentTestFixture(t)
		oldMode, oldMethods, oldAPI := setting.StripeCNYTopUpEnabled, operation_setting.PayMethods, setting.StripeApiSecret
		t.Cleanup(func() {
			setting.StripeCNYTopUpEnabled, operation_setting.PayMethods, setting.StripeApiSecret = oldMode, oldMethods, oldAPI
		})
		setting.StripeCNYTopUpEnabled = true
		operation_setting.PayMethods = []map[string]string{{"type": "stripe", "name": "Stripe", "min_topup": "99"}}
		r := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(r)
		c.Set("id", user.Id)
		GetTopUpInfo(c)
		assert.Equal(t, "99", operation_setting.PayMethods[0]["min_topup"])
		setting.StripeApiSecret = ""
		r = httptest.NewRecorder()
		c, _ = gin.CreateTestContext(r)
		c.Set("id", user.Id)
		GetTopUpInfo(c)
		var body struct {
			Data struct {
				Methods []map[string]string `json:"pay_methods"`
				Mode    bool                `json:"stripe_cny_topup_enabled"`
			} `json:"data"`
		}
		require.NoError(t, common.Unmarshal(r.Body.Bytes(), &body))
		assert.True(t, body.Data.Mode)
		assert.Empty(t, body.Data.Methods)
	})
}

func TestStripeReceiptLogUsesCurrencyMinorUnits(t *testing.T) {
	for _, tc := range []struct{ currency, want string }{{"cny", "CNY 10.00"}, {"jpy", "JPY 1000"}, {"kwd", "KWD 1.000"}} {
		t.Run(tc.currency, func(t *testing.T) {
			db, _, order := stripePaymentTestFixture(t)
			require.NoError(t, db.Model(&order).Update("payment_currency", tc.currency).Error)
			order.PaymentCurrency = tc.currency
			stripeWalletReceiptTestBackend(t, order)
			r := stripeWebhookFixture(t, order.TradeNo, order.StripeSessionId, tc.currency, 1000, false, "checkout.session.completed", "paid", "whsec_fixture", time.Now())
			require.Equal(t, 200, r.Code)
			var log model.Log
			require.NoError(t, db.Where("type = ?", model.LogTypeTopup).First(&log).Error)
			assert.Contains(t, log.Content, tc.want)
		})
	}
}

func TestStripeLargeMinorAmountRemainsExact(t *testing.T) {
	db, user, order := stripePaymentTestFixture(t)
	require.NoError(t, db.Model(&order).Updates(map[string]any{"payment_amount": 10000000, "stripe_subtotal": 10000000}).Error)
	order.PaymentAmount, order.StripeSubtotal = 10000000, 10000000
	stripeWalletReceiptTestBackend(t, order)
	r := stripeWebhookFixture(t, order.TradeNo, order.StripeSessionId, "cny", 10000000, false, "checkout.session.completed", "paid", "whsec_fixture", time.Now())
	assert.Equal(t, 200, r.Code, "integer payment units must not be parsed through a float's scientific notation")
	require.NoError(t, db.First(&user, user.Id).Error)
	assert.Equal(t, 500000, user.Quota)
}

func TestStripeLegacyPendingReceiptRequiresReconciliation(t *testing.T) {
	db, user, order := stripePaymentTestFixture(t)
	require.NoError(t, db.Model(&order).Updates(map[string]any{"stripe_price_id": "", "stripe_account_id": "", "stripe_credited_quota": 0}).Error)
	common.QuotaPerUnit = 1000000
	r := stripeWebhookFixture(t, order.TradeNo, order.StripeSessionId, "cny", 1000, false, "checkout.session.completed", "paid", "whsec_fixture", time.Now())
	assert.Equal(t, http.StatusBadRequest, r.Code)
	require.NoError(t, db.First(&user, user.Id).Error)
	assert.Zero(t, user.Quota, "an old receipt cannot reconstruct the purchased quota from current settings")
	assert.Equal(t, common.TopUpStatusPending, model.GetTopUpByTradeNo(order.TradeNo).Status)
}

func TestStripePaymentSafety(t *testing.T) {
	t.Run("unrelated checkout without reference", func(t *testing.T) {
		db, user, _ := stripePaymentTestFixture(t)
		r := stripeWebhookFixture(t, "", "cs_test_unrelated", "cny", 1000, false, "checkout.session.completed", "paid", "whsec_fixture", time.Now())
		assert.Equal(t, 200, r.Code)
		require.NoError(t, db.First(&user, user.Id).Error)
		assert.Zero(t, user.Quota)
	})
	t.Run("declaration_closed_still_creates_checkout", func(t *testing.T) {
		db, user, _ := stripePaymentTestFixture(t)
		operation_setting.GetPaymentSetting().ComplianceConfirmed = false
		oldBackend := stripe.GetBackend(stripe.APIBackend)
		fake := &stripeTestBackend{Backend: oldBackend}
		stripe.SetBackend(stripe.APIBackend, fake)
		t.Cleanup(func() { stripe.SetBackend(stripe.APIBackend, oldBackend) })
		r := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(r)
		c.Set("id", user.Id)
		c.Request = httptest.NewRequest(http.MethodPost, "/api/user/stripe/pay", strings.NewReader(`{"amount":1,"payment_method":"stripe"}`))
		c.Request.Header.Set("Content-Type", "application/json")
		RequestStripePay(c)
		var count int64
		require.NoError(t, db.Model(&model.TopUp{}).Count(&count).Error)
		assert.NotContains(t, r.Body.String(), "pay_link")
		assert.Equal(t, int64(1), count)
		assert.Zero(t, fake.calls, "business payment gate must execute before contacting Stripe")
	})
	t.Run("price_removed_strands_existing_payment", func(t *testing.T) {
		db, user, order := stripePaymentTestFixture(t)
		setting.StripePriceId = ""
		operation_setting.GetPaymentSetting().ComplianceConfirmed = false
		r := stripeWebhookFixture(t, order.TradeNo, order.StripeSessionId, "cny", 1000, false, "checkout.session.completed", "paid", "whsec_fixture", time.Now())
		require.NoError(t, db.First(&user, user.Id).Error)
		t.Logf("OBSERVED existing pending order correct paid receipt after PriceId removal HTTP=%d quota=%d", r.Code, user.Quota)
		assert.Equal(t, http.StatusOK, r.Code, "stopping new checkout must not strand already-issued valid payments")
		assert.Equal(t, 500000, user.Quota)
	})
	t.Run("subscription_unbound_paid_receipt", func(t *testing.T) {
		db, user, _ := stripePaymentTestFixture(t)
		plan := model.SubscriptionPlan{Title: "review expensive plan", PriceAmount: 100, Currency: "USD", DurationUnit: model.SubscriptionDurationMonth, DurationValue: 1, Enabled: true, TotalAmount: 500000, QuotaResetPeriod: model.SubscriptionResetNever}
		require.NoError(t, db.Create(&plan).Error)
		model.InvalidateSubscriptionPlanCache(plan.Id)
		order := model.SubscriptionOrder{UserId: user.Id, PlanId: plan.Id, Money: 100, TradeNo: "review-subscription", PaymentMethod: "stripe", PaymentProvider: "stripe", Status: "pending"}
		require.NoError(t, db.Create(&order).Error)
		r := stripeWebhookFixture(t, order.TradeNo, "cs_test_unrelated", "cny", 1, false, "checkout.session.completed", "paid", "whsec_fixture", time.Now())
		var count int64
		require.NoError(t, db.Model(&model.UserSubscription{}).Where("user_id = ?", user.Id).Count(&count).Error)
		t.Logf("OBSERVED subscription expected=USD100 unrelated receipt=CNY0.01 HTTP=%d granted=%d", r.Code, count)
		assert.Equal(t, http.StatusBadRequest, r.Code)
		assert.Zero(t, count, "mismatched payment must not grant a subscription")
	})
	t.Run("expired_read_error_acknowledged", func(t *testing.T) {
		db, _, order := stripePaymentTestFixture(t)
		require.NoError(t, db.Callback().Query().Before("gorm:query").Register("review-topup-read-error", func(tx *gorm.DB) {
			if tx.Statement.Table == "top_ups" {
				tx.AddError(errors.New("review database temporarily unavailable"))
			}
		}))
		r := stripeWebhookFixture(t, order.TradeNo, order.StripeSessionId, "cny", 1000, false, "checkout.session.expired", "unpaid", "whsec_fixture", time.Now())
		require.NoError(t, db.Callback().Query().Remove("review-topup-read-error"))
		t.Logf("OBSERVED expiration read-error HTTP=%d order=%s", r.Code, model.GetTopUpByTradeNo(order.TradeNo).Status)
		assert.GreaterOrEqual(t, r.Code, 500, "storage failure must remain retryable")
	})
}

func TestStripeWebhookRejectsMalformedSignedEvent(t *testing.T) {
	stripePaymentTestFixture(t)
	payload := []byte(`{"id":"evt_malformed","type":"checkout.session.completed","api_version":"2026-10-28.endive"}`)
	signed := webhook.GenerateTestSignedPayload(&webhook.UnsignedPayload{Payload: payload, Secret: setting.StripeWebhookSecret, Timestamp: time.Now()})
	r := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(r)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/stripe/webhook", strings.NewReader(string(payload)))
	c.Request.Header.Set("Stripe-Signature", signed.Header)
	assert.NotPanics(t, func() { StripeWebhook(c) })
	assert.Equal(t, 400, r.Code)
}

func TestStripeAuditRecoversAfterLogFailure(t *testing.T) {
	db, user, order := stripePaymentTestFixture(t)
	require.NoError(t, db.Callback().Create().Before("gorm:create").Register("stripe-log-failure", func(tx *gorm.DB) {
		if tx.Statement.Table == "logs" {
			tx.AddError(errors.New("fixture log storage unavailable"))
		}
	}))
	r := stripeWebhookFixture(t, order.TradeNo, order.StripeSessionId, "cny", 1000, false, "checkout.session.completed", "paid", "whsec_fixture", time.Now())
	require.Equal(t, 200, r.Code)
	require.NoError(t, db.Callback().Create().Remove("stripe-log-failure"))
	r = stripeWebhookFixture(t, order.TradeNo, order.StripeSessionId, "cny", 1000, false, "checkout.session.completed", "paid", "whsec_fixture", time.Now())
	require.Equal(t, 200, r.Code)
	var count int64
	require.NoError(t, db.Model(&model.Log{}).Where("type = ?", model.LogTypeTopup).Count(&count).Error)
	assert.EqualValues(t, 1, count)
	require.NoError(t, db.First(&user, user.Id).Error)
	assert.Equal(t, 500000, user.Quota, "audit repair must not repeat the wallet credit")
}

func TestStripeUnlinkedCheckoutIsRecoveredWithoutAnotherPurchase(t *testing.T) {
	db, user, fake := stripeSubscriptionTestFixture(t, 1000, false)
	var order model.SubscriptionOrder
	require.NoError(t, db.Where("trade_no = ?", fake.session.ClientReferenceID).First(&order).Error)
	// Crash after Stripe creation, before persisting its ID or returning a URL.
	require.NoError(t, db.Model(&order).Updates(map[string]any{"stripe_session_id": "", "create_time": model.GetDBTimestamp() - 61}).Error)
	fake.session.Status = stripe.CheckoutSessionStatusOpen
	fake.session.PaymentStatus = stripe.CheckoutSessionPaymentStatusUnpaid
	_, err := reconcileStripeSubscriptionOrders(context.Background(), 5)
	require.NoError(t, err)
	require.NoError(t, db.First(&order, order.Id).Error)
	assert.Equal(t, common.TopUpStatusExpired, order.Status)
	assert.Equal(t, fake.session.ID, order.StripeSessionId)
	assert.Equal(t, []string{fake.session.ID}, fake.expiredIDs)
	var count int64
	require.NoError(t, db.Model(&model.SubscriptionOrder{}).Where("user_id = ?", user.Id).Count(&count).Error)
	assert.EqualValues(t, 1, count)
}

func TestStripeAuditRepairsSeparateLogCommitGap(t *testing.T) {
	db, user, order := stripePaymentTestFixture(t)
	logDB := stripeSeparateLogTestFixture(t, db)
	require.NoError(t, db.Callback().Update().Before("gorm:update").Register("stripe-marker-failure", func(tx *gorm.DB) {
		if tx.Statement.Table != "stripe_payment_audits" {
			return
		}
		if values, ok := tx.Statement.Dest.(map[string]any); ok && values["state"] == "delivered" {
			tx.AddError(errors.New("fixture commit marker unavailable"))
		}
	}))
	require.Equal(t, 200, stripeWebhookFixture(t, order.TradeNo, order.StripeSessionId, "cny", 1000, false, "checkout.session.completed", "paid", "whsec_fixture", time.Now()).Code)
	require.NoError(t, db.Callback().Update().Remove("stripe-marker-failure"))
	require.NoError(t, db.Model(&model.StripePaymentAudit{}).Where("reference = ?", "topup:"+order.TradeNo).Update("updated_at", model.GetDBTimestamp()-31).Error)
	_, err := model.RecoverStripePaymentAudits(context.Background(), 10)
	require.NoError(t, err)
	var count int64
	var intent model.StripePaymentAudit
	require.NoError(t, db.First(&intent).Error)
	var expected model.Log
	require.NoError(t, common.UnmarshalJsonStr(intent.Payload, &expected))
	require.NoError(t, logDB.Model(&model.Log{}).Where("request_id = ?", expected.RequestId).Count(&count).Error)
	assert.EqualValues(t, 1, count)
	assert.Equal(t, "delivered", intent.State)
	require.NoError(t, db.First(&user, user.Id).Error)
	assert.Equal(t, 500000, user.Quota)
}

func stripeSeparateLogTestFixture(t *testing.T, mainDB *gorm.DB) *gorm.DB {
	t.Helper()
	var driver gorm.Dialector = sqlite.Open("file:" + strings.ReplaceAll(t.Name(), "/", "-") + "-log?mode=memory&cache=shared")
	oldType := common.LogDatabaseType()
	logType := common.DatabaseTypeSQLite
	switch os.Getenv("STRIPE_PAYMENT_TEST_DIALECT") {
	case "mysql":
		require.NotEmpty(t, os.Getenv("TEST_MYSQL_LOG_DSN"))
		driver = mysql.Open(os.Getenv("TEST_MYSQL_LOG_DSN"))
		logType = common.DatabaseTypeMySQL
	case "postgres":
		require.NotEmpty(t, os.Getenv("TEST_POSTGRES_LOG_DSN"))
		driver = postgres.Open(os.Getenv("TEST_POSTGRES_LOG_DSN"))
		logType = common.DatabaseTypePostgreSQL
	}
	var logDB *gorm.DB
	ownedTable := true
	if dsn := os.Getenv("TEST_STRIPE_CLICKHOUSE_DSN"); dsn != "" {
		t.Setenv("LOG_SQL_DSN", dsn)
		oldMaster := common.IsMasterNode
		common.IsMasterNode = true
		t.Cleanup(func() { common.IsMasterNode = oldMaster })
		for i := range 2 {
			require.NoError(t, model.InitLogDB())
			logDB = model.LOG_DB
			if i == 0 {
				connection, err := logDB.DB()
				require.NoError(t, err)
				require.NoError(t, connection.Close())
			}
		}
		logType = common.DatabaseTypeClickHouse
	} else {
		var err error
		logDB, err = gorm.Open(driver, &gorm.Config{})
		require.NoError(t, err)
		ownedTable = !logDB.Migrator().HasTable(&model.Log{})
		require.NoError(t, logDB.AutoMigrate(&model.Log{}))
	}
	model.LOG_DB = logDB
	common.SetLogDatabaseType(logType)
	t.Cleanup(func() {
		if ownedTable {
			require.NoError(t, logDB.Migrator().DropTable(&model.Log{}))
		} else {
			var intents []model.StripePaymentAudit
			require.NoError(t, mainDB.Find(&intents).Error)
			for _, intent := range intents {
				var row model.Log
				require.NoError(t, common.UnmarshalJsonStr(intent.Payload, &row))
				require.NoError(t, logDB.Where("request_id = ?", row.RequestId).Delete(&model.Log{}).Error)
			}
		}
		model.LOG_DB = mainDB
		common.SetLogDatabaseType(oldType)
		sqlDB, err := logDB.DB()
		require.NoError(t, err)
		require.NoError(t, sqlDB.Close())
	})
	return logDB
}

func TestStripePaymentClickHouseContracts(t *testing.T) {
	if os.Getenv("TEST_STRIPE_CLICKHOUSE_DSN") == "" {
		t.Skip("isolated ClickHouse fixture not configured")
	}
	t.Run("committed_log_marker_recovery", TestStripeAuditRepairsSeparateLogCommitGap)
	t.Run("uncertain_write_is_not_reinserted", TestStripeAuditDoesNotReinsertUncertainWrite)
}

func TestStripeAuditDoesNotReinsertUncertainWrite(t *testing.T) {
	db, user, order := stripePaymentTestFixture(t)
	logDB := stripeSeparateLogTestFixture(t, db)
	insertAttempts := 0
	require.NoError(t, logDB.Callback().Create().Replace("gorm:create", func(tx *gorm.DB) { insertAttempts++; tx.Statement.RowsAffected = 1 }))
	require.Equal(t, 200, stripeWebhookFixture(t, order.TradeNo, order.StripeSessionId, "cny", 1000, false, "checkout.session.completed", "paid", "whsec_fixture", time.Now()).Code)
	_, err := model.RecoverStripePaymentAudits(context.Background(), 10)
	require.Error(t, err)
	assert.Equal(t, 1, insertAttempts, "a successful but invisible insert must not be retried blindly")
	var intent model.StripePaymentAudit
	require.NoError(t, db.First(&intent).Error)
	assert.Equal(t, "uncertain", intent.State)
	require.NoError(t, db.First(&user, user.Id).Error)
	assert.Equal(t, 500000, user.Quota)
}

func TestStripeAuditIdentitySurvivesLocalOrderIDReuse(t *testing.T) {
	logDB, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, logDB.AutoMigrate(&model.Log{}))
	t.Cleanup(func() { sqlDB, err := logDB.DB(); require.NoError(t, err); require.NoError(t, sqlDB.Close()) })
	for _, reference := range []string{"payment-before-restore", "payment-after-restore"} {
		t.Run(reference, func(t *testing.T) {
			db, user, order := stripePaymentTestFixture(t)
			require.NoError(t, db.Model(&order).Update("trade_no", reference).Error)
			order.TradeNo = reference
			stripeWalletReceiptTestBackend(t, order)
			model.LOG_DB = logDB
			t.Cleanup(func() { model.LOG_DB = db })
			require.Equal(t, 200, stripeWebhookFixture(t, reference, order.StripeSessionId, "cny", 1000, false, "checkout.session.completed", "paid", "whsec_fixture", time.Now()).Code)
			require.NoError(t, db.First(&user, user.Id).Error)
			assert.Equal(t, 500000, user.Quota)
		})
	}
	var count int64
	require.NoError(t, logDB.Model(&model.Log{}).Count(&count).Error)
	assert.EqualValues(t, 2, count, "different merchant payments must retain separate audits even after a local database restore reuses row IDs")
}

func TestStripeRiskEventCreatesReviewRecord(t *testing.T) {
	for _, tc := range []struct{ kind, id string }{{"charge.refunded", "ch_fixture"}, {"charge.dispute.created", "dp_fixture"}, {"radar.early_fraud_warning.created", "issfr_fixture"}} {
		t.Run(tc.kind, func(t *testing.T) {
			db, user, order := stripePaymentTestFixture(t)
			wantQuota, wantStatus := 0, common.TopUpStatusPending
			if tc.kind == "charge.refunded" {
				t.Setenv("REFERRAL_REWARDS_ENABLED", "true")
				inviter := model.User{Username: "risk_inviter", AffCode: "risk-inviter", Status: common.UserStatusEnabled}
				require.NoError(t, db.Create(&inviter).Error)
				require.NoError(t, db.Create(&model.ReferralChannel{UserId: inviter.Id, Enabled: true, RebateBps: 1000}).Error)
				require.NoError(t, db.Create(&model.ReferralRegistration{UserId: user.Id, InviterId: inviter.Id, ReferralCode: "fixture"}).Error)
				require.Equal(t, 200, stripeWebhookFixture(t, order.TradeNo, order.StripeSessionId, "cny", 1000, false, "checkout.session.completed", "paid", "whsec_fixture", time.Now()).Code)
				wantQuota, wantStatus = 500000, common.TopUpStatusSuccess
			}
			old := stripe.GetBackend(stripe.APIBackend)
			fake := &stripeTestBackend{Backend: old, charge: &stripe.Charge{ID: "ch_fixture", PaymentIntent: &stripe.PaymentIntent{ID: "pi_fixture"}, Refunded: true, AmountRefunded: 1000}, session: &stripe.CheckoutSession{ID: order.StripeSessionId, ClientReferenceID: order.TradeNo}}
			stripe.SetBackend(stripe.APIBackend, fake)
			t.Cleanup(func() { stripe.SetBackend(stripe.APIBackend, old) })
			for range 2 {
				assert.Equal(t, 200, stripeObjectEventFixture(t, tc.kind, tc.id).Code)
			}
			var count int64
			require.NoError(t, db.Model(&model.Log{}).Where("type = ?", model.LogTypeSystem).Count(&count).Error)
			assert.EqualValues(t, 1, count, "risk notification must persist once for administrator review")
			if tc.kind == "charge.refunded" {
				var audit model.Log
				require.NoError(t, db.Where("type = ?", model.LogTypeSystem).Take(&audit).Error)
				assert.Contains(t, audit.Content, fmt.Sprintf("topup:%d", order.Id))
			}
			require.NoError(t, db.First(&user, user.Id).Error)
			assert.Equal(t, wantQuota, user.Quota)
			assert.Equal(t, wantStatus, model.GetTopUpByTradeNo(order.TradeNo).Status)
		})
	}
}

type stripeLegacySubscriptionOrder struct {
	Id     int     `json:"id"`
	UserId int     `json:"user_id" gorm:"index"`
	PlanId int     `json:"plan_id" gorm:"index"`
	Money  float64 `json:"money"`

	TradeNo         string `json:"trade_no" gorm:"unique;type:varchar(255);index"`
	PaymentMethod   string `json:"payment_method" gorm:"type:varchar(50)"`
	PaymentProvider string `json:"payment_provider" gorm:"type:varchar(50);default:''"`
	Status          string `json:"status"`
	CreateTime      int64  `json:"create_time"`
	CompleteTime    int64  `json:"complete_time"`

	ProviderPayload string `json:"provider_payload" gorm:"type:text"`
}

func (stripeLegacySubscriptionOrder) TableName() string { return "subscription_orders" }

type stripeLegacyUserSubscription struct {
	Id     int `json:"id"`
	UserId int `json:"user_id" gorm:"index;index:idx_user_sub_active,priority:1"`
	PlanId int `json:"plan_id" gorm:"index"`

	AmountTotal int64 `json:"amount_total" gorm:"type:bigint;not null;default:0"`
	AmountUsed  int64 `json:"amount_used" gorm:"type:bigint;not null;default:0"`

	StartTime int64  `json:"start_time" gorm:"bigint"`
	EndTime   int64  `json:"end_time" gorm:"bigint;index;index:idx_user_sub_active,priority:3"`
	Status    string `json:"status" gorm:"type:varchar(32);index;index:idx_user_sub_active,priority:2"` // active/expired/cancelled

	Source string `json:"source" gorm:"type:varchar(32);default:'order'"` // order/admin

	LastResetTime int64 `json:"last_reset_time" gorm:"type:bigint;default:0"`
	NextResetTime int64 `json:"next_reset_time" gorm:"type:bigint;default:0;index"`

	UpgradeGroup  string `json:"upgrade_group" gorm:"type:varchar(64);default:''"`
	PrevUserGroup string `json:"prev_user_group" gorm:"type:varchar(64);default:''"`

	// Downgrade target group on expiry (snapshot from plan; empty = revert to PrevUserGroup)
	DowngradeGroup string `json:"downgrade_group" gorm:"type:varchar(64);default:''"`

	// Whether wallet fallback is allowed after this subscription's quota is exhausted (snapshot from plan)
	AllowWalletOverflow bool `json:"allow_wallet_overflow"`

	CreatedAt int64 `json:"created_at" gorm:"bigint"`
	UpdatedAt int64 `json:"updated_at" gorm:"bigint"`
}

func (stripeLegacyUserSubscription) TableName() string { return "user_subscriptions" }
