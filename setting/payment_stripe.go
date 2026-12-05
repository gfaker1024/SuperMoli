package setting

import (
	"errors"
	"os"
	"strings"
	"unicode"

	"github.com/QuantumNous/new-api/common"
)

var StripeApiSecret = ""
var StripeWebhookSecret = ""
var StripePriceId = ""
var StripeUnitPrice = 8.0
var StripeMinTopUp = 1
var StripePromotionCodesEnabled = false
var StripeCNYTopUpEnabled = false

type StripeConfig struct {
	APIKey, SigningSecret, PriceID string
	UnitPrice                      float64
	MinTopUp                       int
	PromotionCodes, CNYTopUp       bool
}

func CurrentStripeConfig() StripeConfig {
	common.OptionMapRWMutex.RLock()
	defer common.OptionMapRWMutex.RUnlock()
	return StripeConfig{
		APIKey: StripeApiSecret, SigningSecret: StripeWebhookSecret, PriceID: StripePriceId,
		UnitPrice: StripeUnitPrice, MinTopUp: StripeMinTopUp,
		PromotionCodes: StripePromotionCodesEnabled, CNYTopUp: StripeCNYTopUpEnabled,
	}
}

const stripeAPISecretFile = "STRIPE_API_SECRET_FILE"
const stripeWebhookSecretFile = "STRIPE_WEBHOOK_SECRET_FILE"

var stripeSecretsFromFiles bool

// InitStripeSecretFiles runs before the database options are loaded.
func InitStripeSecretFiles() error {
	apiPath, apiSet := os.LookupEnv(stripeAPISecretFile)
	signingPath, signingSet := os.LookupEnv(stripeWebhookSecretFile)
	if !apiSet && !signingSet {
		StripeApiSecret, StripeWebhookSecret = "", ""
		stripeSecretsFromFiles = false
		return nil
	}
	if strings.TrimSpace(apiPath) == "" || strings.TrimSpace(signingPath) == "" {
		return errors.New("STRIPE_API_SECRET_FILE and STRIPE_WEBHOOK_SECRET_FILE must both be set")
	}
	apiKey, err := readStripeSecretFile(strings.TrimSpace(apiPath), stripeAPISecretFile, "rk_live_", "rk_test_", "sk_live_", "sk_test_")
	if err != nil {
		return err
	}
	signingSecret, err := readStripeSecretFile(strings.TrimSpace(signingPath), stripeWebhookSecretFile, "whsec_")
	if err != nil {
		return err
	}
	StripeApiSecret, StripeWebhookSecret = apiKey, signingSecret
	stripeSecretsFromFiles = true
	return nil
}

func StripeSecretsFromFiles() bool {
	return stripeSecretsFromFiles
}

func readStripeSecretFile(path string, envName string, allowedPrefixes ...string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", errors.New("unable to read file configured by " + envName)
	}
	value := strings.TrimSpace(string(data))
	if !strings.ContainsFunc(value, unicode.IsSpace) {
		for _, prefix := range allowedPrefixes {
			if suffix, ok := strings.CutPrefix(value, prefix); ok && suffix != "" {
				return value, nil
			}
		}
	}
	return "", errors.New("invalid Stripe credential in file configured by " + envName)
}
