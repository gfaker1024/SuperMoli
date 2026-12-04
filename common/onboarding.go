package common

import (
	"os"
	"strconv"
	"strings"
)

// Deployment-owned admission policy; option edits cannot reopen public signup.
func InviteOnlyRegistration() bool {
	raw := strings.TrimSpace(os.Getenv("ONBOARDING_INVITE_ONLY"))
	if raw == "" {
		return true
	}
	enabled, err := strconv.ParseBool(raw)
	return err != nil || enabled
}

func PublicRegistrationAllowed() bool {
	return RegisterEnabled && !InviteOnlyRegistration()
}

func ReferralRegistrationEnabled() bool {
	return InviteOnlyRegistration() && GetEnvOrDefaultBool("ONBOARDING_REFERRAL_ENABLED", false)
}

// Rewards are independent of whether new referral registrations are open.
func ReferralRewardsEnabled() bool {
	return GetEnvOrDefaultBool("REFERRAL_REWARDS_ENABLED", false)
}

func BusinessContactEmail() string {
	return strings.TrimSpace(os.Getenv("BUSINESS_CONTACT_EMAIL"))
}

func BusinessContactWeChat() string {
	return strings.TrimSpace(os.Getenv("BUSINESS_CONTACT_WECHAT"))
}
