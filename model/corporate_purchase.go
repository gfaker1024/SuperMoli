package model

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"math"
	"regexp"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

const PaymentProviderBankTransfer = "bank_transfer"

var (
	ErrCorporatePurchaseInput       = errors.New("invalid corporate purchase")
	ErrCorporatePurchaseConflict    = errors.New("corporate purchase conflict")
	ErrCorporatePurchaseDenied      = errors.New("corporate purchase denied")
	ErrCorporatePurchaseUnavailable = errors.New("corporate purchase unavailable")
	corporatePurchaseReference      = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)
	corporatePurchaseAccount        = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)
	corporateReceiptReference       = regexp.MustCompile(`^[A-Z0-9][A-Z0-9_/-]{0,127}$`)
)

// CorporatePurchase is the immutable commercial receipt, never a second wallet.
// No pending native TopUp exists: only confirmed purchases create a success receipt.
type CorporatePurchase struct {
	Id               int     `json:"-"`
	PublicId         string  `gorm:"type:varchar(32);not null;uniqueIndex" json:"id"`
	BusinessNo       string  `gorm:"type:varchar(64);not null;uniqueIndex" json:"business_no"`
	UserId           int     `gorm:"not null;index" json:"user_id"`
	CNYFen           int64   `gorm:"not null" json:"cny_fen"`
	NativeUnits      int64   `gorm:"not null" json:"native_units"`
	NativeQuota      int     `gorm:"not null" json:"native_quota"`
	QuotaPerUnit     string  `gorm:"type:varchar(32);not null" json:"quota_per_unit"`
	QuoteVersion     string  `gorm:"type:varchar(64);not null" json:"quote_version"`
	ReceivingAccount string  `gorm:"type:varchar(32);not null" json:"receiving_account"`
	TradeNo          string  `gorm:"type:varchar(40);not null;uniqueIndex" json:"trade_no"`
	Status           string  `gorm:"type:varchar(16);not null" json:"status"`
	CreateOperation  string  `gorm:"type:varchar(32);not null;uniqueIndex" json:"-"`
	CreatedBy        int     `gorm:"not null" json:"created_by"`
	CreatedAt        int64   `gorm:"not null" json:"created_at"`
	ConfirmOperation *string `gorm:"type:varchar(32);uniqueIndex" json:"-"`
	ReceiptDigest    *string `gorm:"type:varchar(64);uniqueIndex" json:"-"`
	ReceiptReference string  `gorm:"type:varchar(128);not null" json:"receipt_reference"`
	ConfirmedBy      int     `gorm:"not null" json:"confirmed_by"`
	ConfirmedAt      int64   `gorm:"not null" json:"confirmed_at"`
	CancelOperation  string  `gorm:"type:varchar(32);not null" json:"-"`
	CancelledBy      int     `gorm:"not null" json:"cancelled_by"`
	CancelledAt      int64   `gorm:"not null" json:"cancelled_at"`
}

type CorporatePurchaseQuote struct {
	BusinessNo       string `json:"business_no"`
	UserId           int    `json:"user_id"`
	CNYFen           int64  `json:"cny_fen"`
	NativeUnits      int64  `json:"native_units"`
	QuoteVersion     string `json:"quote_version"`
	ReceivingAccount string `json:"receiving_account"`
}

func (order *CorporatePurchase) matchesQuote(actor int, operation string, quote CorporatePurchaseQuote) bool {
	return order.CreateOperation == operation && order.CreatedBy == actor && order.BusinessNo == quote.BusinessNo &&
		order.UserId == quote.UserId && order.CNYFen == quote.CNYFen && order.NativeUnits == quote.NativeUnits &&
		order.QuoteVersion == quote.QuoteVersion && order.ReceivingAccount == quote.ReceivingAccount
}

// This exact context is also bound into native step-up proofs. It contains no
// password or usable credential, and only its HMAC travels in the proof.
type CorporatePurchaseConfirmation struct {
	PurchaseId       string `json:"purchase_id"`
	OperationId      string `json:"operation_id"`
	PaidCNYFen       int64  `json:"paid_cny_fen"`
	ReceivingAccount string `json:"receiving_account"`
	ReceiptReference string `json:"receipt_reference"`
}

func NormalizeCorporatePurchaseConfirmation(input CorporatePurchaseConfirmation) (CorporatePurchaseConfirmation, error) {
	input.ReceivingAccount = strings.ToLower(strings.TrimSpace(input.ReceivingAccount))
	input.ReceiptReference = strings.ToUpper(strings.TrimSpace(input.ReceiptReference))
	if !onboardingOperationID.MatchString(input.PurchaseId) || !onboardingOperationID.MatchString(input.OperationId) ||
		input.PaidCNYFen <= 0 || input.PaidCNYFen > common.MaxWalletQuota ||
		!corporatePurchaseAccount.MatchString(input.ReceivingAccount) || !corporateReceiptReference.MatchString(input.ReceiptReference) {
		return input, ErrCorporatePurchaseInput
	}
	return input, nil
}

func corporateReceivingAccountAllowed(account string) bool {
	for value := range strings.SplitSeq(common.GetEnvOrDefaultString("CORPORATE_PURCHASE_ACCOUNTS", ""), ",") {
		if strings.TrimSpace(value) == account {
			return true
		}
	}
	return false
}

func CreateCorporatePurchase(actor int, operation string, quote CorporatePurchaseQuote) (*CorporatePurchase, error) {
	quote.BusinessNo = strings.ToUpper(strings.TrimSpace(quote.BusinessNo))
	quote.QuoteVersion = strings.ToUpper(strings.TrimSpace(quote.QuoteVersion))
	quote.ReceivingAccount = strings.ToLower(strings.TrimSpace(quote.ReceivingAccount))
	if actor <= 0 || quote.UserId <= 0 || !onboardingOperationID.MatchString(operation) ||
		!corporatePurchaseReference.MatchString(quote.BusinessNo) || !corporatePurchaseReference.MatchString(quote.QuoteVersion) ||
		quote.CNYFen <= 0 || quote.CNYFen > common.MaxWalletQuota || quote.NativeUnits <= 0 ||
		!corporatePurchaseAccount.MatchString(quote.ReceivingAccount) {
		return nil, ErrCorporatePurchaseInput
	}
	var result CorporatePurchase
	err := DB.Transaction(func(tx *gorm.DB) error {
		// Acquire the native user first, matching trial conversion and other funding paths.
		if err := tx.Model(&User{}).Where("id = ?", quote.UserId).UpdateColumn("id", gorm.Expr("id")).Error; err != nil {
			return err
		}
		var user User
		if err := lockForUpdate(tx).Where("id = ?", quote.UserId).Take(&user).Error; err != nil {
			return err
		}
		err := tx.Where("create_operation = ? OR business_no = ?", operation, quote.BusinessNo).Take(&result).Error
		if err == nil {
			if !result.matchesQuote(actor, operation, quote) {
				return ErrCorporatePurchaseConflict
			}
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		var verified int64
		if err := tx.Model(&OnboardingInvite{}).Where("used_by = ? AND used_at > 0 AND customer_kind = ?", user.Id, "enterprise").Count(&verified).Error; err != nil {
			return err
		}
		if user.Role != common.RoleCommonUser || user.Status != common.UserStatusEnabled || verified == 0 {
			return ErrCorporatePurchaseDenied
		}
		if !corporateReceivingAccountAllowed(quote.ReceivingAccount) || math.IsNaN(common.QuotaPerUnit) || math.IsInf(common.QuotaPerUnit, 0) || common.QuotaPerUnit <= 0 {
			return ErrCorporatePurchaseUnavailable
		}
		unit := decimal.NewFromFloat(common.QuotaPerUnit)
		amount := decimal.NewFromInt(quote.NativeUnits).Mul(unit)
		quota, quotaErr := common.WalletQuotaFromDecimalStrict(amount)
		if quotaErr != nil || quota <= 0 || !amount.Equal(decimal.NewFromInt(int64(quota))) {
			return ErrCorporatePurchaseInput
		}
		// Preserve native Money display semantics without losing the authoritative CNY cents.
		money := decimal.NewFromInt(quote.CNYFen).Shift(-2)
		displayed, parseErr := decimal.NewFromString(strconv.FormatFloat(money.InexactFloat64(), 'f', 2, 64))
		if parseErr != nil || !displayed.Equal(money) {
			return ErrCorporatePurchaseInput
		}
		var identifier [16]byte
		if _, err := rand.Read(identifier[:]); err != nil {
			return err
		}
		id := hex.EncodeToString(identifier[:])
		result = CorporatePurchase{PublicId: id, BusinessNo: quote.BusinessNo, UserId: user.Id, CNYFen: quote.CNYFen,
			NativeUnits: quote.NativeUnits, NativeQuota: quota, QuotaPerUnit: unit.String(), QuoteVersion: quote.QuoteVersion,
			ReceivingAccount: quote.ReceivingAccount, TradeNo: "CORP" + id, Status: "pending", CreateOperation: operation,
			CreatedBy: actor, CreatedAt: GetDBTimestamp()}
		return tx.Create(&result).Error
	})
	if err != nil {
		var existing CorporatePurchase
		if DB.Where("create_operation = ? OR business_no = ?", operation, quote.BusinessNo).Take(&existing).Error == nil {
			if existing.matchesQuote(actor, operation, quote) {
				return &existing, nil
			}
			return nil, ErrCorporatePurchaseConflict
		}
		return nil, err
	}
	return &result, nil
}

func GetCorporatePurchase(id string) (*CorporatePurchase, error) {
	if !onboardingOperationID.MatchString(id) {
		return nil, ErrCorporatePurchaseInput
	}
	var result CorporatePurchase
	err := DB.Where("public_id = ?", id).Take(&result).Error
	return &result, err
}

func ListCorporatePurchases(userId int, operation string, page *common.PageInfo) ([]*CorporatePurchase, int64, error) {
	if userId < 0 || (operation != "" && !onboardingOperationID.MatchString(operation)) {
		return nil, 0, ErrCorporatePurchaseInput
	}
	query := DB.Model(&CorporatePurchase{})
	if userId > 0 {
		query = query.Where("user_id = ?", userId)
	}
	if operation != "" {
		query = query.Where("create_operation = ?", operation)
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var items []*CorporatePurchase
	err := query.Order("id DESC").Offset(page.GetStartIdx()).Limit(min(page.GetPageSize(), 100)).Find(&items).Error
	return items, total, err
}

func ConfirmCorporatePurchase(identity AuthSessionIdentity, input CorporatePurchaseConfirmation, callerIp string) (*CorporatePurchase, error) {
	input, err := NormalizeCorporatePurchaseConfirmation(input)
	if err != nil || identity.UserID <= 0 {
		return nil, ErrCorporatePurchaseInput
	}
	if _, pat := ParseAccessTokenSessionID(identity.SessionID); pat {
		return nil, ErrCorporatePurchaseDenied
	}
	previous, err := GetCorporatePurchase(input.PurchaseId)
	if err != nil {
		return nil, err
	}
	var result CorporatePurchase
	var credited bool
	digestBytes := sha256.Sum256([]byte(input.ReceivingAccount + ":" + input.ReceiptReference))
	digest := hex.EncodeToString(digestBytes[:])
	err = DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&User{}).Where("id = ?", identity.UserID).UpdateColumn("id", gorm.Expr("id")).Error; err != nil {
			return err
		}
		if err := ValidateAuthSessionWithTx(tx, identity); err != nil {
			return ErrCorporatePurchaseDenied
		}
		var operator User
		if err := tx.Where("id = ?", identity.UserID).Take(&operator).Error; err != nil {
			return err
		}
		if operator.Role < common.RoleAdminUser {
			return ErrCorporatePurchaseDenied
		}
		if err := tx.Model(&User{}).Where("id = ?", previous.UserId).UpdateColumn("id", gorm.Expr("id")).Error; err != nil {
			return err
		}
		var user User
		if err := lockForUpdate(tx).Where("id = ?", previous.UserId).Take(&user).Error; err != nil {
			return err
		}
		if err := lockForUpdate(tx).Where("public_id = ?", input.PurchaseId).Take(&result).Error; err != nil {
			return err
		}
		if input.PaidCNYFen != result.CNYFen || input.ReceivingAccount != result.ReceivingAccount {
			return ErrCorporatePurchaseConflict
		}
		if result.Status == "confirmed" {
			if result.ConfirmOperation == nil || *result.ConfirmOperation != input.OperationId || result.ReceiptReference != input.ReceiptReference {
				return ErrCorporatePurchaseConflict
			}
			return nil
		}
		if result.Status != "pending" {
			return ErrCorporatePurchaseConflict
		}
		if user.Role != common.RoleCommonUser || user.Status != common.UserStatusEnabled {
			return ErrCorporatePurchaseDenied
		}
		if !corporateReceivingAccountAllowed(result.ReceivingAccount) {
			return ErrCorporatePurchaseUnavailable
		}
		var claimed int64
		if err := tx.Model(&CorporatePurchase{}).Where("receipt_digest = ? OR confirm_operation = ?", digest, input.OperationId).Count(&claimed).Error; err != nil {
			return err
		}
		if claimed > 0 {
			return ErrCorporatePurchaseConflict
		}
		result.Status, result.ConfirmOperation, result.ReceiptDigest = "confirmed", &input.OperationId, &digest
		result.ReceiptReference, result.ConfirmedBy, result.ConfirmedAt = input.ReceiptReference, identity.UserID, GetDBTimestamp()
		if err := tx.Save(&result).Error; err != nil {
			return err
		}
		receipt := TopUp{UserId: result.UserId, Amount: result.NativeUnits, Money: decimal.NewFromInt(result.CNYFen).Shift(-2).InexactFloat64(),
			TradeNo: result.TradeNo, PaymentMethod: PaymentProviderBankTransfer, PaymentProvider: PaymentProviderBankTransfer,
			CreateTime: result.CreatedAt, CompleteTime: result.ConfirmedAt, Status: common.TopUpStatusSuccess}
		if err := tx.Create(&receipt).Error; err != nil {
			return err
		}
		if err := creditPaidTopUpQuota(tx, &receipt, result.NativeQuota, nil); err != nil {
			return err
		}
		credited = true
		return nil
	})
	if err != nil {
		var existing CorporatePurchase
		if DB.Where("receipt_digest = ? OR confirm_operation = ?", digest, input.OperationId).Take(&existing).Error == nil && existing.PublicId != input.PurchaseId {
			return nil, ErrCorporatePurchaseConflict
		}
		return nil, err
	}
	if credited {
		syncCreditUserQuotaCache(result.UserId, result.NativeQuota, common.LogText("manual topup"))
		RecordTopupLog(result.UserId, common.NewMessage("Administrator completed the order, amount added: {{quota}}, payment amount: {{amount}}",
			map[string]any{"quota": logger.FormatQuota(result.NativeQuota), "amount": decimal.NewFromInt(result.CNYFen).Shift(-2).StringFixed(2)}), callerIp, PaymentProviderBankTransfer, "admin")
	}
	return &result, nil
}

func CancelCorporatePurchase(actor int, id, operation string) (*CorporatePurchase, error) {
	if actor <= 0 || !onboardingOperationID.MatchString(id) || !onboardingOperationID.MatchString(operation) {
		return nil, ErrCorporatePurchaseInput
	}
	var result CorporatePurchase
	err := DB.Transaction(func(tx *gorm.DB) error {
		// SQLite also needs a write lock before reading the cancellable state.
		if err := tx.Model(&CorporatePurchase{}).Where("public_id = ?", id).UpdateColumn("public_id", gorm.Expr("public_id")).Error; err != nil {
			return err
		}
		if err := lockForUpdate(tx).Where("public_id = ?", id).Take(&result).Error; err != nil {
			return err
		}
		if result.Status == "cancelled" && result.CancelOperation == operation {
			return nil
		}
		if result.Status != "pending" {
			return ErrCorporatePurchaseConflict
		}
		result.Status, result.CancelOperation, result.CancelledBy, result.CancelledAt = "cancelled", operation, actor, GetDBTimestamp()
		return tx.Save(&result).Error
	})
	return &result, err
}
