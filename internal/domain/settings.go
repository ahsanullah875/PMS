package domain

import (
	"strings"
	"time"
)

// Settings are the pharmacy's configurable options. Validation ensures no
// setting can weaken inventory or financial integrity.
type Settings struct {
	PharmacyName            string
	Address                 string
	Phone                   string
	CurrencySymbol          string
	ReceiptFooter           string
	DefaultReorderThreshold int64
	NearExpiryDays          int
	CashierMaxDiscountBP    int64 // basis points of the subtotal a cashier may discount
	TaxEnabled              bool
	TaxName                 string
	TaxRateBP               int64 // basis points; 1700 = 17%
	BackupDir               string
	SessionTimeoutMinutes   int
	AutoBackupEnabled       bool
	AutoBackupKeep          int
}

// DefaultSettings are used on first run. Tax is OFF by default because the
// correct treatment must be confirmed with a qualified accountant.
func DefaultSettings() Settings {
	return Settings{
		PharmacyName:            "My Pharmacy",
		CurrencySymbol:          "Rs",
		ReceiptFooter:           "Thank you. Please keep this receipt for returns.",
		DefaultReorderThreshold: 10,
		NearExpiryDays:          90,
		CashierMaxDiscountBP:    500, // 5%
		TaxName:                 "Sales Tax",
		SessionTimeoutMinutes:   30,
		AutoBackupEnabled:       true,
		AutoBackupKeep:          7,
	}
}

func (s *Settings) Normalize() {
	s.PharmacyName = strings.TrimSpace(s.PharmacyName)
	s.Address = strings.TrimSpace(s.Address)
	s.Phone = strings.TrimSpace(s.Phone)
	s.CurrencySymbol = strings.TrimSpace(s.CurrencySymbol)
	s.ReceiptFooter = strings.TrimSpace(s.ReceiptFooter)
	s.TaxName = strings.TrimSpace(s.TaxName)
	s.BackupDir = strings.TrimSpace(s.BackupDir)
}

func (s Settings) Validate() error {
	var v validator
	v.check(s.PharmacyName != "", "pharmacy name is required")
	v.check(len(s.PharmacyName) <= 120, "pharmacy name must be 120 characters or fewer")
	v.check(len(s.CurrencySymbol) <= 8, "currency symbol must be 8 characters or fewer")
	v.check(len(s.ReceiptFooter) <= 300, "receipt footer must be 300 characters or fewer")
	v.check(s.DefaultReorderThreshold >= 0 && s.DefaultReorderThreshold <= 1_000_000, "default reorder threshold is out of range")
	v.check(s.NearExpiryDays >= 1 && s.NearExpiryDays <= 730, "near-expiry period must be between 1 and 730 days")
	v.check(s.CashierMaxDiscountBP >= 0 && s.CashierMaxDiscountBP <= 10000, "cashier discount limit must be between 0% and 100%")
	v.check(s.TaxRateBP >= 0 && s.TaxRateBP <= 10000, "tax rate must be between 0% and 100%")
	v.check(!s.TaxEnabled || s.TaxName != "", "tax name is required when tax is enabled")
	v.check(s.SessionTimeoutMinutes >= 1 && s.SessionTimeoutMinutes <= 480, "session timeout must be between 1 and 480 minutes")
	v.check(s.AutoBackupKeep >= 1 && s.AutoBackupKeep <= 365, "automatic backups to keep must be between 1 and 365")
	return v.err()
}

// EffectiveTaxBP is the tax rate actually applied to sales.
func (s Settings) EffectiveTaxBP() int64 {
	if !s.TaxEnabled {
		return 0
	}
	return s.TaxRateBP
}

// MovementKind classifies stock movements for the history report.
type MovementKind string

const (
	MovePurchaseReceipt  MovementKind = "purchase_receipt"
	MoveSale             MovementKind = "sale"
	MoveReturnQuarantine MovementKind = "return_quarantine"
	MoveAdjustment       MovementKind = "adjustment"
	MoveRestockApproved  MovementKind = "restock_approved"
	MoveRecall           MovementKind = "recall"
	MovePurchaseReversal MovementKind = "purchase_reversal"
	MovePurchaseReturn   MovementKind = "purchase_return"
)

// StockMovement is one immutable line of the stock history. Positive changes
// add stock to a batch, negative changes remove it.
type StockMovement struct {
	ID            int64
	BatchID       int64
	MedicineID    int64
	Kind          MovementKind
	QuantityDelta int64
	QuantityAfter int64
	RefType       string
	RefID         int64
	Reason        string
	UserID        int64
	Username      string
	CreatedAt     time.Time

	MedicineName string
	BatchNo      string
}

// AuditLog is a record of an important action.
type AuditLog struct {
	ID         int64
	CreatedAt  time.Time
	UserID     int64
	Username   string
	Action     string
	EntityType string
	EntityID   int64
	Details    string
}
