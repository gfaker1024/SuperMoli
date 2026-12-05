package service

import (
	"fmt"
	"html"
	"net/mail"
	"net/url"
	"slices"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/system_setting"
)

var onboardingMailSlots = make(chan struct{}, 4)

// Mail readiness is server-owned. A feature flag alone cannot open collection
// or credential writes without verified TLS and a configured canonical origin.
func OnboardingSignupAvailable() bool {
	common.OptionMapRWMutex.RLock()
	defer common.OptionMapRWMutex.RUnlock()

	if !common.InviteOnlyRegistration() || !common.GetEnvOrDefaultBool("ONBOARDING_SIGNUP_ENABLED", false) || !common.SessionCookieSecure {
		return false
	}
	base, err := url.Parse(system_setting.ServerAddress)
	if err != nil || base.Scheme != "https" || base.Host == "" || base.User != nil || base.RawQuery != "" || base.Fragment != "" || (base.Path != "" && base.Path != "/") {
		return false
	}
	origin, err := common.NormalizeOrigin(system_setting.ServerAddress)
	if err != nil || !slices.Contains(common.SessionCookieTrustedURLs, origin) {
		return false
	}
	provider := common.OptionMap["EmailProvider"]
	from, err := mail.ParseAddress(common.SMTPFrom)
	return (provider == "" || provider == "smtp") && err == nil && from.Address == common.SMTPFrom && common.SMTPServer != "" && !strings.ContainsAny(common.SMTPServer, "\r\n") && common.SMTPPort > 0 && common.SMTPPort <= 65535 && !common.SMTPInsecureSkipVerify && (common.SMTPSSLEnabled || common.SMTPStartTLSEnabled || common.SMTPPort == 465)
}

// Queueing is bounded, non-blocking and independent of account eligibility.
// Accepted is conditional; it is never a claim of successful mail delivery.
func QueueOnboardingEmail(code, email, lang string) bool {
	select {
	case onboardingMailSlots <- struct{}{}:
	default:
		return false
	}
	go func() {
		defer func() {
			<-onboardingMailSlots
			if recover() != nil {
				common.SysError("onboarding mail worker failed")
			}
		}()
		delivery, err := model.IssueOnboardingEmail(code, email)
		if err != nil {
			common.SysError("onboarding mail proof unavailable")
			return
		}
		if delivery == nil {
			return
		}
		path, title := "/activate", i18n.MsgOnboardingSubject
		link := strings.TrimSuffix(system_setting.ServerAddress, "/") + path + "#proof=" + url.QueryEscape(delivery.Token)
		content := fmt.Sprintf("<p>%s</p><p><a href=\"%s\">%s</a></p><p>%s</p>", html.EscapeString(i18n.Translate(lang, i18n.MsgOnboardingInstruction)), html.EscapeString(link), html.EscapeString(i18n.Translate(lang, i18n.MsgOnboardingContinue)), html.EscapeString(i18n.Translate(lang, i18n.MsgOnboardingExpiry)))
		if err := common.SendEmail(i18n.Translate(lang, title), delivery.Email, content); err != nil {
			// SMTP text can echo the entire message or credentials. Log only IDs.
			common.SysError(fmt.Sprintf("onboarding mail failed flow_id=%d", delivery.FlowID))
			if model.RevokeOnboardingEmail(delivery.FlowID) != nil {
				common.SysError("onboarding mail proof revocation failed")
			}
		}
	}()
	return true
}
