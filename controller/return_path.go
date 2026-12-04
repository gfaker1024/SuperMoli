package controller

import (
	"net/http"
	"slices"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/system_setting"
)

func paymentReturnPath(suffix string) string {
	base := strings.TrimRight(system_setting.ServerAddress, "/")
	return base + suffix
}

func stripeWalletReturnURLs(r *http.Request, successURL, cancelURL string) (string, string) {
	origins := r.Header.Values("Origin")
	if len(origins) != 1 {
		return successURL, cancelURL
	}
	origin, err := common.NormalizeOrigin(origins[0])
	if err != nil || !slices.Contains(common.SessionCookieTrustedURLs, origin) {
		return successURL, cancelURL
	}
	scheme, _, _ := strings.Cut(origin, "://")
	requestOrigin, err := common.NormalizeOrigin(scheme + "://" + r.Host)
	if err != nil || requestOrigin != origin {
		return successURL, cancelURL
	}

	if successURL == "" {
		successURL = origin + "/wallet?show_history=true"
	}
	if cancelURL == "" {
		cancelURL = origin + "/wallet"
	}
	return successURL, cancelURL
}
