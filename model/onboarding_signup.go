package model

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"gorm.io/gorm"
)

const OnboardingSignup = "onboarding_signup"
const onboardingMailTTL = 10 * time.Minute

var ErrOnboardingRejected = errors.New("onboarding request rejected")
var ErrOnboardingRateLimit = errors.New("onboarding rate limit")

type onboardingEmailBinding struct {
	Email        string `json:"email"`
	InviteID     string `json:"invite_id"`
	ReferralCode string `json:"referral_code,omitempty"`
	InviterId    int    `json:"inviter_id,omitempty"`
}
type OnboardingEmailDelivery struct {
	Token  string `json:"-"`
	Email  string `json:"-"`
	FlowID int64  `json:"-"`
}
type OnboardingRegistration struct {
	Email    string `json:"-"`
	Username string `json:"-"`
	Password string `json:"-"`
}
type OnboardingRegistrationResult struct {
	UserID   int
	InviteID string
	SourceID string
}

// Uses the native durable assertion table so restart/instances do not reset quotas.
func ReserveOnboardingMail(email string, now time.Time) error {
	return DB.Transaction(func(tx *gorm.DB) error {
		if err := ClaimExternalAuthAssertionWithTx(tx, "onboarding_send", fmt.Sprintf("%s:minute:%d", email, now.Unix()/60), now.Add(2*time.Hour)); err != nil {
			if errors.Is(err, ErrAuthFlowConsumed) {
				return ErrOnboardingRateLimit
			}
			return err
		}
		for slot := range 5 {
			err := ClaimExternalAuthAssertionWithTx(tx, "onboarding_send", fmt.Sprintf("%s:hour:%d:%d", email, now.Unix()/3600, slot), now.Add(2*time.Hour))
			if err == nil {
				return nil
			}
			if !errors.Is(err, ErrAuthFlowConsumed) {
				return err
			}
		}
		return ErrOnboardingRateLimit
	})
}

// Delivery is internal only; unknown or terminal invites yield the same public receipt.
func IssueOnboardingEmail(code, rawEmail string) (*OnboardingEmailDelivery, error) {
	email := NormalizeEmail(rawEmail)
	if common.ReferralRegistrationEnabled() && !strings.HasPrefix(code, "smi_") {
		if common.Validate.Var(email, "required,email,max=50") != nil {
			return nil, nil
		}
		user, err := referralInviter(DB, code, false)
		if errors.Is(err, gorm.ErrRecordNotFound) || errors.Is(err, ErrOnboardingRejected) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		payload, err := common.Marshal(onboardingEmailBinding{Email: email, ReferralCode: code, InviterId: user.Id})
		if err != nil {
			return nil, err
		}
		token, flow, err := CreateAuthFlow(AuthFlowCreate{Purpose: OnboardingSignup, Provider: "supermoli", Intent: "verify", Payload: string(payload), ExpiresAt: time.Now().Add(onboardingMailTTL)})
		if err != nil {
			return nil, err
		}
		return &OnboardingEmailDelivery{Token: token, Email: email, FlowID: flow.Id}, nil
	}
	address, err := mail.ParseAddress(email)
	encoded, ok := strings.CutPrefix(code, "smi_")
	decoded, decodeErr := base64.RawURLEncoding.Strict().DecodeString(encoded)
	if err != nil || address.Address != email || common.Validate.Var(email, "max=50") != nil || !ok || len(code) != 47 || decodeErr != nil || len(decoded) != 32 {
		return nil, nil
	}
	digest := sha256.Sum256([]byte(code))
	var invite OnboardingInvite
	err = DB.Where("token_digest = ? AND email = ? AND used_at = 0 AND revoked_at = 0 AND expires_at > ?", hex.EncodeToString(digest[:]), email, common.GetTimestamp()).Take(&invite).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if common.ReferralRegistrationEnabled() && invite.CustomerKind != "enterprise" {
		return nil, nil
	}
	payload, err := common.Marshal(onboardingEmailBinding{Email: email, InviteID: invite.PublicId})
	if err != nil {
		return nil, err
	}
	token, flow, err := CreateAuthFlow(AuthFlowCreate{Purpose: OnboardingSignup, Provider: "supermoli", Intent: "verify", Payload: string(payload), ExpiresAt: time.Now().Add(onboardingMailTTL)})
	if err != nil {
		return nil, err
	}
	return &OnboardingEmailDelivery{Token: token, Email: email, FlowID: flow.Id}, nil
}

func RevokeOnboardingEmail(flowID int64) error {
	return DB.Model(&AuthFlow{}).Where("id = ? AND purpose = ? AND consumed_at IS NULL", flowID, OnboardingSignup).Update("consumed_at", time.Now()).Error
}

func RegisterOnboardingUserWithProof(token string, input OnboardingRegistration) (*OnboardingRegistrationResult, error) {
	email, username := NormalizeEmail(input.Email), strings.TrimSpace(input.Username)
	decoded, err := base64.RawURLEncoding.Strict().DecodeString(token)
	if err != nil || len(token) != 43 || len(decoded) != 32 || common.Validate.Var(email, "required,email,max=50") != nil || !utf8.ValidString(username) || username == "" || utf8.RuneCountInString(username) > UserNameMaxLength || strings.ContainsFunc(username, unicode.IsControl) {
		return nil, ErrOnboardingRejected
	}
	if err := common.ValidateNewAccountPassword(input.Password); err != nil {
		return nil, err
	}
	var registered *OnboardingRegistrationResult
	_, err = ConsumeAuthFlowWithAction(token, AuthFlowMatch{Purpose: OnboardingSignup, Provider: "supermoli", Intent: "verify"}, func(tx *gorm.DB, flow *AuthFlow) error {
		var binding onboardingEmailBinding
		if common.UnmarshalJsonStr(flow.Payload, &binding) != nil || binding.Email != email || flow.UserId != 0 {
			return ErrOnboardingRejected
		}
		if binding.ReferralCode != "" {
			if !common.ReferralRegistrationEnabled() || binding.InviteID != "" || binding.InviterId <= 0 {
				return ErrOnboardingRejected
			}
			// Serialize with revocation even on SQLite before reading eligibility.
			if err := tx.Model(&User{}).Where("id = ?", binding.InviterId).UpdateColumn("id", gorm.Expr("id")).Error; err != nil {
				return err
			}
			inviter, err := referralInviter(tx, binding.ReferralCode, true)
			if err != nil || inviter.Id != binding.InviterId {
				return ErrOnboardingRejected
			}
			if err := lockNormalizedEmail(tx, email); err != nil {
				return err
			}
			var count int64
			if err := tx.Unscoped().Model(&User{}).Where("username = ?", username).Count(&count).Error; err != nil {
				return err
			}
			if count != 0 {
				return ErrOnboardingRejected
			}
			user := User{Username: username, Password: input.Password, Email: email, DisplayName: username, Role: common.RoleCommonUser, Status: common.UserStatusEnabled, Group: "default", InviterId: inviter.Id}
			user.SetSetting(dto.UserSetting{SidebarModules: generateDefaultSidebarConfigForRole(user.Role)})
			if err := user.insertWithInitialQuota(tx, 0); err != nil {
				return err
			}
			if !strings.HasPrefix(user.Password, "$argon2id$") || !flow.ExpiresAt.After(time.Now()) {
				return ErrOnboardingRejected
			}
			if err := tx.Create(&ReferralRegistration{UserId: user.Id, InviterId: inviter.Id, ReferralCode: binding.ReferralCode, CreatedAt: common.GetTimestamp()}).Error; err != nil {
				return err
			}
			if err := tx.Model(inviter).UpdateColumn("aff_count", gorm.Expr("aff_count + ?", 1)).Error; err != nil {
				return err
			}
			registered = &OnboardingRegistrationResult{UserID: user.Id, SourceID: fmt.Sprintf("referral_%d", inviter.Id)}
			return nil
		}
		if binding.InviteID == "" || binding.InviterId != 0 {
			return ErrOnboardingRejected
		}
		// A first write claims the invite, including on SQLite; stale reads cannot win.
		now := getDBTimestamp(tx)
		claim := tx.Model(&OnboardingInvite{}).Where("public_id = ? AND email = ? AND used_at = 0 AND revoked_at = 0 AND expires_at > ?", binding.InviteID, email, now).Update("used_at", now)
		if claim.Error != nil {
			return claim.Error
		}
		if claim.RowsAffected != 1 {
			return ErrOnboardingRejected
		}
		if err := lockNormalizedEmail(tx, email); err != nil {
			return err
		}
		var invite OnboardingInvite
		if err := lockForUpdate(tx).Where("public_id = ?", binding.InviteID).Take(&invite).Error; err != nil {
			return err
		}
		if common.ReferralRegistrationEnabled() && invite.CustomerKind != "enterprise" {
			return ErrOnboardingRejected
		}
		var count int64
		if err := tx.Unscoped().Model(&User{}).Where("username = ?", username).Count(&count).Error; err != nil {
			return err
		}
		if count != 0 {
			return ErrOnboardingRejected
		}
		user := User{Username: username, Password: input.Password, Email: email, DisplayName: username, Role: common.RoleCommonUser, Status: common.UserStatusEnabled, Group: "default"}
		user.SetSetting(dto.UserSetting{SidebarModules: generateDefaultSidebarConfigForRole(user.Role)})
		if err := user.insertWithInitialQuota(tx, 0); err != nil {
			return err
		}
		if !strings.HasPrefix(user.Password, "$argon2id$") {
			return ErrOnboardingRejected
		}
		now = getDBTimestamp(tx)
		finish := tx.Model(&OnboardingInvite{}).Where("id = ? AND expires_at > ?", invite.Id, now).Updates(map[string]any{"used_at": now, "used_by": user.Id})
		if finish.Error != nil {
			return finish.Error
		}
		if finish.RowsAffected != 1 || !flow.ExpiresAt.After(time.Now()) {
			return ErrOnboardingRejected
		}
		if err := tx.Create(&OnboardingInviteEvent{InviteId: invite.PublicId, SourceId: invite.SourceId, ActorUserId: user.Id, Action: "used", CreatedAt: now}).Error; err != nil {
			return err
		}
		registered = &OnboardingRegistrationResult{UserID: user.Id, InviteID: invite.PublicId, SourceID: invite.SourceId}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return registered, nil
}
