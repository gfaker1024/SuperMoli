package model

import (
	"errors"
	"fmt"
	"strconv"

	"github.com/QuantumNous/new-api/common"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

// Immutable order/transfer receipts. Balances remain the native User fields.
type ReferralSettlement struct {
	Id            int    `json:"id"`
	Reference     string `gorm:"type:varchar(100);not null;uniqueIndex" json:"-"`
	Kind          string `gorm:"type:varchar(16);not null" json:"kind"`
	InviterId     int    `gorm:"not null;index" json:"inviter_id"`
	UserId        int    `gorm:"not null" json:"user_id"`
	CreditedQuota int    `gorm:"type:bigint;not null" json:"credited_quota"`
	RateBps       int    `gorm:"not null" json:"rate_bps"`
	Quota         int    `gorm:"type:bigint;not null" json:"quota"`
	QuotaPerUnit  string `gorm:"type:varchar(32);not null" json:"quota_per_unit"`
	CreatedAt     int64  `gorm:"not null;index" json:"created_at"`
}

// All paid providers reuse native wallet crediting; redemption calls that helper directly.
func creditPaidTopUpQuota(tx *gorm.DB, receipt *TopUp, quota int, updates map[string]any) error {
	if receipt == nil || receipt.Id <= 0 || receipt.Status != common.TopUpStatusSuccess {
		return ErrInvalidTopUpQuota
	}
	if err := creditTopUpQuota(tx, receipt.UserId, quota, updates); err != nil {
		return err
	}
	return awardReferralRecharge(tx, receipt, quota)
}

func awardReferralRecharge(tx *gorm.DB, receipt *TopUp, creditedQuota int) error {
	if !common.ReferralRewardsEnabled() {
		return nil
	}
	if receipt == nil || receipt.Id <= 0 || receipt.UserId <= 0 || receipt.Status != common.TopUpStatusSuccess || creditedQuota <= 0 {
		return ErrInvalidTopUpQuota
	}
	var attribution ReferralRegistration
	err := tx.Where("user_id = ?", receipt.UserId).Take(&attribution).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if attribution.InviterId == receipt.UserId {
		return nil
	}
	// Match permission changes: lock the inviter before its channel row.
	var inviter User
	err = lockForUpdate(tx).Where("id = ? AND status = ?", attribution.InviterId, common.UserStatusEnabled).Take(&inviter).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	var grant ReferralChannel
	err = lockForUpdate(tx).Where("user_id = ?", inviter.Id).Take(&grant).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if !grant.Enabled {
		return nil
	}
	if grant.RebateBps < 0 || grant.RebateBps > 10000 {
		return ErrInvalidTopUpQuota
	}
	reward, err := common.WalletQuotaFromDecimalStrict(decimal.NewFromInt(int64(creditedQuota)).Mul(decimal.NewFromInt(int64(grant.RebateBps))).Div(decimal.NewFromInt(10000)).Truncate(0))
	if err != nil {
		return err
	}
	if reward > 0 {
		updated := tx.Model(&User{}).Where("id = ? AND aff_quota <= ? AND aff_history <= ?", inviter.Id, common.MaxWalletQuota-reward, common.MaxWalletQuota-reward).Updates(map[string]any{"aff_quota": gorm.Expr("aff_quota + ?", reward), "aff_history": gorm.Expr("aff_history + ?", reward)})
		if updated.Error != nil {
			return updated.Error
		}
		if updated.RowsAffected != 1 {
			return ErrWalletQuotaLimitExceeded
		}
	}
	return tx.Create(&ReferralSettlement{Reference: fmt.Sprintf("topup:%d", receipt.Id), Kind: "earn", InviterId: inviter.Id, UserId: receipt.UserId, CreditedQuota: creditedQuota, RateBps: grant.RebateBps, Quota: reward, QuotaPerUnit: strconv.FormatFloat(common.QuotaPerUnit, 'f', -1, 64), CreatedAt: getDBTimestamp(tx)}).Error
}
