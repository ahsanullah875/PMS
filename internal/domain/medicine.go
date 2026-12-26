package domain

import (
	"strings"
	"time"
	"unicode/utf8"
)

// DosageForms are the forms offered in the UI. Tablets, syrups and injections
// are all supported because each medicine chooses its own StockUnit.
var DosageForms = []string{
	"Tablet", "Capsule", "Syrup", "Suspension", "Injection", "Drops",
	"Ointment", "Cream", "Gel", "Inhaler", "Sachet", "Other",
}

// Medicine is a product the pharmacy sells. Stock is always counted in whole
// StockUnits (e.g. 1 tablet, 1 bottle, 1 vial).
type Medicine struct {
	ID               int64
	Name             string
	GenericName      string
	Brand            string // brand or manufacturer
	Strength         string // e.g. "500 mg"
	DosageForm       string
	Barcode          string
	StockUnit        string // what one unit of stock is: "tablet", "bottle"...
	UnitsPerPack     int64  // optional: how many stock units are in one pack (1 = no packs)
	PackName         string // e.g. "strip", "box"
	ReorderThreshold int64  // low-stock alert level, in stock units
	Active           bool
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

// Normalize trims whitespace and applies defaults. Call before Validate.
func (m *Medicine) Normalize() {
	m.Name = strings.TrimSpace(m.Name)
	m.GenericName = strings.TrimSpace(m.GenericName)
	m.Brand = strings.TrimSpace(m.Brand)
	m.Strength = strings.TrimSpace(m.Strength)
	m.DosageForm = strings.TrimSpace(m.DosageForm)
	m.Barcode = strings.TrimSpace(m.Barcode)
	m.StockUnit = strings.TrimSpace(m.StockUnit)
	m.PackName = strings.TrimSpace(m.PackName)
	if m.UnitsPerPack == 0 {
		m.UnitsPerPack = 1
	}
}

// Validate checks every field and reports all problems together.
func (m Medicine) Validate() error {
	var v validator
	v.check(m.Name != "", "medicine name is required")
	v.check(utf8.RuneCountInString(m.Name) <= 120, "medicine name must be 120 characters or fewer")
	v.check(utf8.RuneCountInString(m.GenericName) <= 120, "generic name must be 120 characters or fewer")
	v.check(utf8.RuneCountInString(m.Brand) <= 120, "brand must be 120 characters or fewer")
	v.check(utf8.RuneCountInString(m.Strength) <= 40, "strength must be 40 characters or fewer")
	v.check(m.DosageForm != "", "dosage form is required")
	v.check(m.DosageForm == "" || containsFold(DosageForms, m.DosageForm), "dosage form is not one of the supported forms")
	v.check(m.StockUnit != "", "stock unit is required (for example: tablet, capsule, bottle, vial)")
	v.check(utf8.RuneCountInString(m.StockUnit) <= 30, "stock unit must be 30 characters or fewer")
	v.check(m.UnitsPerPack >= 1 && m.UnitsPerPack <= 100000, "units per pack must be between 1 and 100000")
	v.check(m.UnitsPerPack == 1 || m.PackName != "", "pack name is required when units per pack is more than 1")
	v.check(m.ReorderThreshold >= 0, "reorder threshold cannot be negative")
	if m.Barcode != "" {
		v.check(len(m.Barcode) >= 3 && len(m.Barcode) <= 64, "barcode must be 3 to 64 characters")
		v.check(!strings.ContainsAny(m.Barcode, " \t\r\n"), "barcode must not contain spaces")
	}
	return v.err()
}

func containsFold(list []string, s string) bool {
	for _, x := range list {
		if strings.EqualFold(x, s) {
			return true
		}
	}
	return false
}
