package model

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/schema"
)

func TestStripeSecretFiles(t *testing.T) {
	const apiEnv = "STRIPE_API_SECRET_FILE"
	const webhookEnv = "STRIPE_WEBHOOK_SECRET_FILE"
	const apiKey = "rk_" + "test_fixture"
	const signingKey = "whsec_" + "fixture"
	oldOptions, oldDB := common.OptionMap, DB
	oldAPI, oldSigning, oldPrice := setting.StripeApiSecret, setting.StripeWebhookSecret, setting.StripePriceId
	oldPolicy := CurrentRequestPolicy()
	t.Cleanup(func() {
		require.NoError(t, setting.InitStripeSecretFiles())
		setting.StripeApiSecret, setting.StripeWebhookSecret, setting.StripePriceId = oldAPI, oldSigning, oldPrice
		common.OptionMap = oldOptions
		requestPolicySnapshot.Store(oldPolicy)
		DB = oldDB
	})
	if _, set := os.LookupEnv(apiEnv); set {
		t.Fatal("Stripe secret file paths must be unset for this test")
	}
	if _, set := os.LookupEnv(webhookEnv); set {
		t.Fatal("Stripe secret file paths must be unset for this test")
	}
	t.Setenv(apiEnv, "")
	t.Setenv(webhookEnv, "")
	apiPath := filepath.Join(t.TempDir(), "api-key")
	webhookPath := filepath.Join(t.TempDir(), "signing-key")
	require.NoError(t, os.WriteFile(apiPath, []byte(apiKey+"\r\n"), 0600))
	require.NoError(t, os.Setenv(apiEnv, apiPath))
	assert.ErrorContains(t, setting.InitStripeSecretFiles(), "must both be set")
	require.NoError(t, os.Setenv(webhookEnv, webhookPath))
	assert.ErrorContains(t, setting.InitStripeSecretFiles(), "unable to read file configured by "+webhookEnv)
	require.NoError(t, os.WriteFile(webhookPath, []byte("unexpected\nvalue"), 0600))
	assert.ErrorContains(t, setting.InitStripeSecretFiles(), "invalid Stripe credential in file configured by "+webhookEnv)
	assert.Equal(t, oldAPI, setting.StripeApiSecret, "an invalid pair must not partially apply")
	require.NoError(t, os.WriteFile(webhookPath, []byte(signingKey+"\n"), 0600))

	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			var driver gorm.Dialector
			switch dialect {
			case "sqlite":
				driver = sqlite.Open(":memory:")
			case "mysql":
				dsn := os.Getenv("TEST_MYSQL_DSN")
				if dsn == "" {
					t.Skip("TEST_MYSQL_DSN not configured")
				}
				driver = mysql.Open(dsn)
			case "postgres":
				dsn := os.Getenv("TEST_POSTGRES_DSN")
				if dsn == "" {
					t.Skip("TEST_POSTGRES_DSN not configured")
				}
				driver = postgres.Open(dsn)
			}
			db, err := gorm.Open(driver, &gorm.Config{NamingStrategy: schema.NamingStrategy{TablePrefix: "stripe_secret_test_"}})
			require.NoError(t, err)
			conn, err := db.DB()
			require.NoError(t, err)
			conn.SetMaxOpenConns(1)
			t.Cleanup(func() {
				assert.NoError(t, db.Migrator().DropTable(&Option{}))
				assert.NoError(t, conn.Close())
			})
			DB = db
			require.NoError(t, db.AutoMigrate(&Option{}))
			query := "SELECT version()"
			if dialect == "sqlite" {
				query = "SELECT sqlite_version()"
			}
			var version string
			require.NoError(t, db.Raw(query).Scan(&version).Error)
			t.Logf("database version: %s", version)
			legacy := []Option{{Key: "StripeApiSecret", Value: "legacy-api"}, {Key: "StripeWebhookSecret", Value: "legacy-signing"}}
			require.NoError(t, db.Create(&legacy).Error)
			t.Setenv(apiEnv, "")
			t.Setenv(webhookEnv, "")
			require.NoError(t, os.Unsetenv(apiEnv))
			require.NoError(t, os.Unsetenv(webhookEnv))
			require.NoError(t, setting.InitStripeSecretFiles())
			InitOptionMap()
			assert.Equal(t, legacy[0].Value, setting.StripeApiSecret)
			assert.Equal(t, legacy[1].Value, setting.StripeWebhookSecret)
			t.Setenv(apiEnv, apiPath)
			t.Setenv(webhookEnv, webhookPath)
			require.NoError(t, setting.InitStripeSecretFiles())
			InitOptionMap()
			loadOptionsFromDatabase()
			assert.Equal(t, apiKey, setting.StripeApiSecret)
			assert.Equal(t, signingKey, setting.StripeWebhookSecret)
			assert.NotContains(t, common.OptionMap, "StripeApiSecret")
			assert.NotContains(t, common.OptionMap, "StripeWebhookSecret")
			assert.ErrorContains(t, UpdateOption("StripeApiSecret", "replacement"), "managed by server")
			assert.ErrorContains(t, UpdateOptionsBulk(map[string]string{"StripeWebhookSecret": "replacement", "StripePriceId": "unexpected"}), "managed by server")
			var saved []Option
			require.NoError(t, db.Order("1").Find(&saved).Error)
			assert.ElementsMatch(t, legacy, saved)
			require.NoError(t, UpdateOption("StripePriceId", "price_fixture"))
			assert.Equal(t, "price_fixture", setting.StripePriceId)
		})
	}
}
