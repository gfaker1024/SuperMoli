package model

import (
	"errors"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const ReferralCodeLength = 12

var ErrReferralCodeUnavailable = errors.New("Referral code is invalid or disabled. Check the code and try again.")

// Separate from account roles: being a customer never grants recruitment rights.
type ReferralChannel struct {
	RebateBps int   `gorm:"not null;default:200" json:"rebate_bps"`
	UserId    int   `gorm:"primaryKey;autoIncrement:false" json:"user_id"`
	Enabled   bool  `gorm:"not null" json:"enabled"`
	UpdatedBy int   `gorm:"not null" json:"updated_by"`
	UpdatedAt int64 `gorm:"not null" json:"updated_at"`
}

// Append-only attribution survives deletion of either native account. No foreign
// key cascade or public update/delete endpoint may rewrite commercial history.
type ReferralRegistration struct {
	Id           int    `json:"id"`
	UserId       int    `gorm:"not null;uniqueIndex" json:"user_id"`
	InviterId    int    `gorm:"not null;index" json:"inviter_id"`
	ReferralCode string `gorm:"type:varchar(32);not null" json:"-"`
	CreatedAt    int64  `gorm:"not null;index" json:"created_at"`
}

func GetReferralChannel(userId int) (*ReferralChannel, error) {
	result := ReferralChannel{UserId: userId, RebateBps: 200}
	err := DB.Where("user_id = ?", userId).Take(&result).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return &result, nil
	}
	return &result, err
}

// Both grant/revoke and signup lock the same user before its channel row.
func SetReferralChannel(identity AuthSessionIdentity, userId int, enabled bool) error {
	action := "revoke_referral"
	if enabled {
		action = "grant_referral"
	}
	return ManageReferralChannel(identity, userId, action, nil)
}

func ManageReferralChannel(identity AuthSessionIdentity, userId int, action string, rateBps *int) error {
	if (action != "grant_referral" && action != "revoke_referral" && action != "set_referral_rate") || (rateBps != nil && (*rateBps < 0 || *rateBps > 10000)) || (action == "set_referral_rate" && rateBps == nil) || (action == "revoke_referral" && rateBps != nil) {
		return ErrOnboardingRejected
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		if _, pat := ParseAccessTokenSessionID(identity.SessionID); pat || userId <= 0 {
			return ErrOnboardingRejected
		}
		if err := tx.Model(&User{}).Where("id = ?", identity.UserID).UpdateColumn("id", gorm.Expr("id")).Error; err != nil {
			return err
		}
		if err := ValidateAuthSessionWithTx(tx, identity); err != nil {
			return ErrOnboardingRejected
		}
		var actor User
		if err := lockForUpdate(tx).Where("id = ?", identity.UserID).Take(&actor).Error; err != nil {
			return err
		}
		if actor.Role != common.RoleRootUser || actor.Status != common.UserStatusEnabled {
			return ErrOnboardingRejected
		}
		if err := tx.Model(&User{}).Where("id = ?", userId).UpdateColumn("id", gorm.Expr("id")).Error; err != nil {
			return err
		}
		var user User
		if err := lockForUpdate(tx).Where("id = ?", userId).Take(&user).Error; err != nil {
			return err
		}
		if action != "revoke_referral" && user.Status != common.UserStatusEnabled {
			return ErrOnboardingRejected
		}
		if !validReferralCode(user.AffCode) && action == "grant_referral" {
			code := ""
			for range 5 {
				candidate, err := common.GenerateRandomCharsKey(ReferralCodeLength)
				if err != nil {
					return err
				}
				var count int64
				if err := tx.Unscoped().Model(&User{}).Where("aff_code = ?", candidate).Count(&count).Error; err != nil {
					return err
				}
				if count == 0 {
					code = candidate
					break
				}
			}
			if code == "" {
				return ErrOnboardingRejected
			}
			// The native unique index also rejects a concurrent allocation collision.
			if err := tx.Model(&user).Update("aff_code", code).Error; err != nil {
				return err
			}
			user.AffCode = code
		}
		var grant ReferralChannel
		err := lockForUpdate(tx).Where("user_id = ?", userId).Take(&grant).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if errors.Is(err, gorm.ErrRecordNotFound) {
			if action == "set_referral_rate" {
				return ErrOnboardingRejected
			}
			grant.RebateBps = 200
		}
		if action != "set_referral_rate" {
			grant.Enabled = action == "grant_referral"
		}
		if rateBps != nil {
			grant.RebateBps = *rateBps
		}
		values := map[string]any{"user_id": userId, "enabled": grant.Enabled, "rebate_bps": grant.RebateBps, "updated_by": actor.Id, "updated_at": common.GetTimestamp()}
		return tx.Model(&ReferralChannel{}).Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "user_id"}}, DoUpdates: clause.Assignments(values)}).Create(values).Error
	})
}

func referralInviter(tx *gorm.DB, code string, locked bool) (*User, error) {
	if !validReferralCode(code) {
		return nil, ErrOnboardingRejected
	}
	var user User
	query := tx
	if locked {
		query = lockForUpdate(tx)
	}
	if err := query.Where("aff_code = ? AND status = ?", code, common.UserStatusEnabled).Take(&user).Error; err != nil {
		return nil, err
	}
	if user.AffCode != code {
		return nil, ErrOnboardingRejected
	}
	var grant ReferralChannel
	grantQuery := tx
	if locked {
		grantQuery = lockForUpdate(tx)
	}
	if err := grantQuery.Where("user_id = ? AND enabled = ?", user.Id, true).Take(&grant).Error; err != nil {
		return nil, err
	}
	return &user, nil
}

func validReferralCode(code string) bool {
	if len(code) != ReferralCodeLength {
		return false
	}
	for _, character := range code {
		if !((character >= '0' && character <= '9') || (character >= 'a' && character <= 'z') || (character >= 'A' && character <= 'Z')) {
			return false
		}
	}
	return true
}

// ValidateReferralCode exposes no account identity or email eligibility.
// Delivery and activation still recheck the same eligibility to handle revocation.
func ValidateReferralCode(code string) error {
	_, err := referralInviter(DB, code, false)
	if errors.Is(err, gorm.ErrRecordNotFound) || errors.Is(err, ErrOnboardingRejected) {
		return ErrReferralCodeUnavailable
	}
	return err
}
