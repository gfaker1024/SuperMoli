package model

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/mail"
	"regexp"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const OnboardingInviteLifetime = 7 * 24 * 60 * 60

var (
	ErrOnboardingInput    = errors.New("invalid onboarding invite input")
	ErrOnboardingConflict = errors.New("onboarding invite operation conflicts")
	ErrOnboardingUsed     = errors.New("onboarding invite already used")

	onboardingSourceID    = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)
	onboardingOperationID = regexp.MustCompile(`^[a-f0-9]{32}$`)
	onboardingApprovalRef = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)
)

// OnboardingInvite has no delete path: source attribution outlives its secret.
// Used fields are reserved for later transactional native-user activation.
type OnboardingInvite struct {
	CustomerKind string `gorm:"type:varchar(16);not null" json:"customer_kind"`
	ApprovalRef  string `gorm:"type:varchar(64);not null;index" json:"approval_ref"`

	Id             int    `gorm:"primaryKey" json:"-"`
	PublicId       string `gorm:"type:varchar(32);not null;uniqueIndex" json:"id"`
	TokenDigest    string `gorm:"type:varchar(64);not null;uniqueIndex" json:"-"`
	Email          string `gorm:"type:varchar(254);not null" json:"email"`
	SourceId       string `gorm:"type:varchar(64);not null;index" json:"source_id"`
	IssuerUserId   int    `gorm:"not null;uniqueIndex:idx_onboarding_invite_operation,priority:1" json:"issuer_user_id"`
	OperationId    string `gorm:"type:varchar(32);not null;uniqueIndex:idx_onboarding_invite_operation,priority:2" json:"-"`
	CreatedAt      int64  `gorm:"not null" json:"created_at"`
	ExpiresAt      int64  `gorm:"not null;index" json:"expires_at"`
	RevokedAt      int64  `gorm:"not null" json:"revoked_at"`
	RevokedBy      int    `gorm:"not null" json:"revoked_by"`
	RevocationCode string `gorm:"type:varchar(32);not null" json:"revocation_code"`
	UsedAt         int64  `gorm:"not null" json:"used_at"`
	UsedBy         int    `gorm:"not null;index" json:"used_by"`
}

// OnboardingInviteEvent is the durable, non-secret attribution trail. It is
// committed with each state change even when the separate audit DB is down.
type OnboardingInviteEvent struct {
	Id          int    `gorm:"primaryKey" json:"id"`
	InviteId    string `gorm:"type:varchar(32);not null;index" json:"invite_id"`
	SourceId    string `gorm:"type:varchar(64);not null" json:"source_id"`
	ActorUserId int    `gorm:"not null" json:"actor_user_id"`
	Action      string `gorm:"type:varchar(16);not null" json:"action"`
	ReasonCode  string `gorm:"type:varchar(32);not null" json:"reason_code"`
	CreatedAt   int64  `gorm:"not null" json:"created_at"`
}

func (invite OnboardingInvite) State(now int64) string {
	if invite.UsedAt > 0 {
		return "used"
	}
	if invite.RevokedAt > 0 {
		return "revoked"
	}
	if invite.ExpiresAt <= now {
		return "expired"
	}
	return "available"
}

// IssueOnboardingInvite returns a usable secret only for the first committed
// issue. A lost response is recovered by revoking and issuing a new operation.
func IssueOnboardingInvite(issuer int, operationID, email, sourceID, customerKind, approvalRef string, now int64) (*OnboardingInvite, string, error) {
	var invite *OnboardingInvite
	var secret string
	err := DB.Transaction(func(tx *gorm.DB) error {
		var err error
		invite, secret, err = issueOnboardingInviteWithTx(tx, issuer, operationID, email, sourceID, customerKind, approvalRef, now)
		return err
	})
	if err != nil {
		return nil, "", err
	}
	return invite, secret, nil
}

func issueOnboardingInviteWithTx(tx *gorm.DB, issuer int, operationID, email, sourceID, customerKind, approvalRef string, now int64) (*OnboardingInvite, string, error) {
	if common.ReferralRegistrationEnabled() && customerKind != "enterprise" {
		return nil, "", ErrOnboardingInput
	}
	email = NormalizeEmail(email)
	sourceID = strings.ToLower(strings.TrimSpace(sourceID))
	operationID = strings.ToLower(strings.ReplaceAll(strings.TrimSpace(operationID), "-", ""))
	address, err := mail.ParseAddress(email)
	if issuer <= 0 || (customerKind != "small_b" && customerKind != "enterprise") || !onboardingApprovalRef.MatchString(approvalRef) || now <= 0 || len(email) > 254 || err != nil || address.Address != email ||
		!onboardingSourceID.MatchString(sourceID) || !onboardingOperationID.MatchString(operationID) || common.Validate.Var(email, "max=50") != nil {
		return nil, "", ErrOnboardingInput
	}
	secretBytes := make([]byte, 32)
	publicBytes := make([]byte, 16)
	if _, err := rand.Read(secretBytes); err != nil {
		return nil, "", err
	}
	if _, err := rand.Read(publicBytes); err != nil {
		return nil, "", err
	}
	secret := "smi_" + base64.RawURLEncoding.EncodeToString(secretBytes)
	digest := sha256.Sum256([]byte(secret))
	invite := OnboardingInvite{
		PublicId: hex.EncodeToString(publicBytes), TokenDigest: hex.EncodeToString(digest[:]), CustomerKind: customerKind, ApprovalRef: approvalRef,
		Email: email, SourceId: sourceID, IssuerUserId: issuer, OperationId: operationID,
		CreatedAt: now, ExpiresAt: now + OnboardingInviteLifetime,
	}
	result := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&invite)
	if result.Error != nil {
		return nil, "", result.Error
	}
	// MySQL clientFoundRows reports a no-op ON DUPLICATE KEY UPDATE as one
	// affected row. Read the persisted identity instead of treating that count
	// as proof that this invocation inserted a new secret.
	var existing OnboardingInvite
	if err := lockForUpdate(tx).Where("issuer_user_id = ? AND operation_id = ?", issuer, operationID).Take(&existing).Error; err != nil {
		return nil, "", err
	}
	if existing.Email != email || existing.SourceId != sourceID || existing.CustomerKind != customerKind || existing.ApprovalRef != approvalRef {
		return nil, "", ErrOnboardingConflict
	}
	if existing.PublicId != invite.PublicId || existing.TokenDigest != invite.TokenDigest {
		return &existing, "", nil
	}
	if err := tx.Create(&OnboardingInviteEvent{InviteId: invite.PublicId, SourceId: sourceID, ActorUserId: issuer, Action: "issued", CreatedAt: now}).Error; err != nil {
		return nil, "", err
	}
	return &invite, secret, nil
}

func GetOnboardingInvite(publicID string) (*OnboardingInvite, error) {
	if !onboardingOperationID.MatchString(publicID) {
		return nil, gorm.ErrRecordNotFound
	}
	var invite OnboardingInvite
	err := DB.Where("public_id = ?", publicID).Take(&invite).Error
	return &invite, err
}

func ListOnboardingInvites(offset, limit int, sourceID, state string, now int64) ([]OnboardingInvite, int64, error) {
	if sourceID != "" && !onboardingSourceID.MatchString(sourceID) {
		return nil, 0, ErrOnboardingInput
	}
	query := DB.Model(&OnboardingInvite{})
	if sourceID != "" {
		query = query.Where("source_id = ?", sourceID)
	}
	switch state {
	case "":
	case "used":
		query = query.Where("used_at > 0")
	case "revoked":
		query = query.Where("used_at = 0 AND revoked_at > 0")
	case "expired":
		query = query.Where("used_at = 0 AND revoked_at = 0 AND expires_at <= ?", now)
	case "available":
		query = query.Where("used_at = 0 AND revoked_at = 0 AND expires_at > ?", now)
	default:
		return nil, 0, ErrOnboardingInput
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	items := make([]OnboardingInvite, 0)
	err := query.Order("id DESC").Offset(max(0, offset)).Limit(min(100, max(1, limit))).Find(&items).Error
	return items, total, err
}

// RevokeOnboardingInvite uses a conditional update, so revoke and future
// consumption cannot both win. A repeated revoke never rewrites its audit trail.
func RevokeOnboardingInvite(publicID string, actor int, reasonCode string, now int64) (*OnboardingInvite, error) {
	if !onboardingOperationID.MatchString(publicID) || actor <= 0 || now <= 0 {
		return nil, ErrOnboardingInput
	}
	switch reasonCode {
	case "issued_in_error", "recipient_changed", "delivery_lost", "security", "other":
	default:
		return nil, ErrOnboardingInput
	}
	var invite OnboardingInvite
	err := DB.Transaction(func(tx *gorm.DB) error {
		result := tx.Model(&OnboardingInvite{}).Where("public_id = ? AND used_at = 0 AND revoked_at = 0", publicID).
			Updates(map[string]any{"revoked_at": now, "revoked_by": actor, "revocation_code": reasonCode})
		if result.Error != nil {
			return result.Error
		}
		if err := tx.Where("public_id = ?", publicID).Take(&invite).Error; err != nil {
			return err
		}
		if invite.UsedAt != 0 {
			return ErrOnboardingUsed
		}
		if result.RowsAffected == 0 {
			return nil
		}
		return tx.Create(&OnboardingInviteEvent{
			InviteId: publicID, SourceId: invite.SourceId, ActorUserId: actor,
			Action: "revoked", ReasonCode: reasonCode, CreatedAt: now,
		}).Error
	})
	return &invite, err
}
