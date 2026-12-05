package model

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	"gorm.io/gorm"
)

// StripePaymentAudit is a durable payment-specific delivery intent, not a
// financial ledger. Main-DB transactions own money and these immutable facts.
type StripePaymentAudit struct {
	Id        int
	Reference string `gorm:"type:varchar(128);not null;uniqueIndex"`
	Payload   string `gorm:"type:text;not null"`
	State     string `gorm:"type:varchar(16);not null;index"`
	UpdatedAt int64  `gorm:"index"`
}

type StripePaymentRisk struct {
	Id          int
	EventId     string `gorm:"type:varchar(96);not null;uniqueIndex"`
	Type        string `gorm:"type:varchar(64)"`
	ChargeId    string `gorm:"type:varchar(96)"`
	InvoiceId   string `gorm:"type:varchar(96);index"`
	Reference   string `gorm:"type:varchar(255);index"`
	UserId      int
	AccountId   string `gorm:"type:varchar(64)"`
	Environment string `gorm:"type:varchar(8)"`
	Status      string `gorm:"type:varchar(32);index"`
	CreatedAt   int64
}

func queueStripePaymentAuditTx(tx *gorm.DB, reference string, userID int, content *common.Message, callerIP string, kind int) error {
	username := "Stripe"
	if userID > 0 {
		var user User
		if err := tx.Select("username").First(&user, userID).Error; err != nil {
			return err
		}
		username = user.Username
	}
	other := NewLogOther()
	other.MergeAdmin(map[string]any{"payment_method": PaymentMethodStripe, "callback_payment_method": PaymentMethodStripe, "caller_ip": callerIP, "node_name": common.NodeName, "version": common.Version})
	row := Log{UserId: userID, Username: username, CreatedAt: getDBTimestamp(tx), Type: kind, RequestId: "stripe:" + common.Sha1([]byte(reference)), Ip: callerIP, Content: other.setContent([]*common.Message{content}), Other: other.JSONString()}
	payload, err := common.Marshal(row)
	if err != nil {
		return err
	}
	return tx.Create(&StripePaymentAudit{Reference: reference, Payload: string(payload), State: "pending", UpdatedAt: row.CreatedAt}).Error
}

// DeliverStripePaymentAudit serializes on the durable intent. A shared store
// commits log and marker atomically. Across stores an uncertain write is only
// reconciled by its stable ID; it is never blindly inserted again.
func DeliverStripePaymentAudit(ctx context.Context, reference string) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if LOG_DB == nil {
		return errors.New("Stripe audit log database unavailable")
	}
	if LOG_DB == DB {
		return DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			var intent StripePaymentAudit
			err := lockForUpdate(tx).Where("reference = ?", reference).First(&intent).Error
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil
			}
			if err != nil {
				return err
			}
			if intent.State == "delivered" {
				return nil
			}
			var row Log
			if err := common.UnmarshalJsonStr(intent.Payload, &row); err != nil {
				return err
			}
			var count int64
			if err := tx.Model(&Log{}).Where("request_id = ?", row.RequestId).Count(&count).Error; err != nil {
				return err
			}
			if count == 0 {
				if err := tx.Create(&row).Error; err != nil {
					return err
				}
			}
			return tx.Model(&intent).Updates(map[string]any{"state": "delivered", "updated_at": getDBTimestamp(tx)}).Error
		})
	}
	var intent StripePaymentAudit
	var mayWrite, claimed bool
	now := common.GetTimestamp()
	err := DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		err := lockForUpdate(tx).Where("reference = ?", reference).First(&intent).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		if intent.State == "delivered" || (intent.State == "writing" && now-intent.UpdatedAt < 30) {
			return nil
		}
		mayWrite = intent.State == "pending"
		if err := tx.Model(&intent).Updates(map[string]any{"state": "writing", "updated_at": now}).Error; err != nil {
			return err
		}
		claimed = true
		return nil
	})
	if err != nil || !claimed {
		return err
	}
	var row Log
	if err := common.UnmarshalJsonStr(intent.Payload, &row); err != nil {
		return err
	}
	state := "uncertain"
	var count int64
	logDB := LOG_DB.WithContext(ctx)
	err = logDB.Model(&Log{}).Where("request_id = ?", row.RequestId).Count(&count).Error
	if err != nil {
		if mayWrite {
			state = "pending"
		} // The read failed before any insertion attempt.
	} else if count > 0 {
		state = "delivered"
	} else if mayWrite {
		err = logDB.Create(&row).Error
		if err == nil {
			err = logDB.Model(&Log{}).Where("request_id = ?", row.RequestId).Count(&count).Error
			if err == nil && count > 0 {
				state = "delivered"
			}
		}
	}
	// A new bounded context records the outcome even if the log operation timed out.
	markerCtx, markerCancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer markerCancel()
	markerErr := DB.WithContext(markerCtx).Model(&StripePaymentAudit{}).Where("id = ? AND state = ? AND updated_at = ?", intent.Id, "writing", now).Updates(map[string]any{"state": state, "updated_at": common.GetTimestamp()}).Error
	if markerErr != nil {
		return markerErr
	}
	if err != nil {
		return err
	}
	if state == "uncertain" {
		return fmt.Errorf("Stripe audit %d has an uncertain log write; reconcile request_id=%s before retrying insertion", intent.Id, row.RequestId)
	}
	return nil
}

func RecoverStripePaymentAudits(ctx context.Context, limit int) (int, error) {
	if limit <= 0 {
		return 0, nil
	}
	var intents []StripePaymentAudit
	if err := DB.WithContext(ctx).Where("state <> ?", "delivered").Order("updated_at, id").Limit(limit).Find(&intents).Error; err != nil {
		return 0, err
	}
	repaired := 0
	var firstErr error
	for _, intent := range intents {
		if err := DeliverStripePaymentAudit(ctx, intent.Reference); err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		repaired++
	}
	return repaired, firstErr
}

func RecordStripePaymentRisk(risk StripePaymentRisk) error {
	if risk.EventId == "" || len(risk.EventId) > 96 || risk.ChargeId == "" || risk.Reference == "" {
		return ErrPaymentAmountMismatch
	}
	reference := "risk:" + risk.EventId
	err := DB.Transaction(func(tx *gorm.DB) error {
		var existing StripePaymentRisk
		err := tx.Where("event_id = ?", risk.EventId).First(&existing).Error
		if err == nil {
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		risk.Status = "review_required"
		risk.CreatedAt = getDBTimestamp(tx)
		message := common.NewMessage("Stripe payment requires review: {{type}} ({{reference}})", map[string]any{"type": risk.Type, "reference": risk.Reference})
		if risk.InvoiceId == "" {
			var topUpID int
			if err := lockForUpdate(tx).Model(&TopUp{}).Select("id").Where("trade_no = ? AND payment_provider = ?", risk.Reference, PaymentProviderStripe).Find(&topUpID).Error; err != nil {
				return err
			}
			if topUpID > 0 {
				var reward ReferralSettlement
				query := lockForUpdate(tx).Where("reference = ? AND kind = ? AND quota > 0", fmt.Sprintf("topup:%d", topUpID), "earn").Limit(1).Find(&reward)
				if query.Error != nil {
					return query.Error
				}
				if query.RowsAffected > 0 {
					message = common.NewMessage("Stripe payment requires review: {{type}} ({{reference}}). Check referral reward {{reward}} ({{quota}}) for account #{{inviter}}.", map[string]any{
						"type": risk.Type, "reference": risk.Reference,
						"reward": reward.Reference, "quota": logger.FormatQuota(reward.Quota), "inviter": reward.InviterId,
					})
				}
			}
		}
		if err := tx.Create(&risk).Error; err != nil {
			return err
		}
		return queueStripePaymentAuditTx(tx, reference, 0, message, "", LogTypeSystem)
	})
	if err != nil {
		return err
	}
	// Failure to deliver never drops the main-store risk fact.
	if err := DeliverStripePaymentAudit(context.Background(), reference); err != nil {
		common.SysError(common.LogText("Stripe risk audit delivery pending: %v", err))
	}
	return nil
}
