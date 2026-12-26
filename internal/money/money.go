// Package money represents currency amounts as whole minor units.
//
// For Pakistani Rupees one rupee is 100 paisa, so Rs 12.50 is stored as the
// integer 1250. Integers are exact, floating-point numbers are not
// (0.1 + 0.2 != 0.3 in float64), so money must never be a float.
package money

import (
	"errors"
	"fmt"
	"math/bits"
	"strconv"
	"strings"
)

// Money is an amount in minor units (paisa).
type Money int64

// Max is the largest amount we accept (Rs 1,000,000,000,000). It keeps every
// calculation far away from int64 overflow.
const Max Money = 100_000_000_000_000

var (
	ErrInvalid  = errors.New("invalid amount")
	ErrOverflow = errors.New("amount is too large")
)

// Parse converts user text such as "1,250", "12.5" or "12.50" into Money.
// It accepts only non-negative amounts with at most two decimal places.
func Parse(s string) (Money, error) {
	s = strings.TrimSpace(strings.ReplaceAll(s, ",", ""))
	if s == "" {
		return 0, fmt.Errorf("%w: amount is empty", ErrInvalid)
	}
	whole, frac, hasDot := strings.Cut(s, ".")
	if whole == "" && hasDot {
		whole = "0"
	}
	if !allDigits(whole) || (hasDot && frac != "" && !allDigits(frac)) {
		return 0, fmt.Errorf("%w: %q is not a valid amount", ErrInvalid, s)
	}
	if len(frac) > 2 {
		return 0, fmt.Errorf("%w: at most 2 decimal places are allowed", ErrInvalid)
	}
	for len(frac) < 2 {
		frac += "0"
	}
	if len(whole) > 15 {
		return 0, ErrOverflow
	}
	w, err := strconv.ParseInt(whole, 10, 64)
	if err != nil {
		return 0, ErrOverflow
	}
	f, _ := strconv.ParseInt(frac, 10, 64)
	m := Money(w*100 + f)
	if m > Max {
		return 0, ErrOverflow
	}
	return m, nil
}

// ParseSigned converts user text such as "50", "+12.50" or "-25.00" into Money.
// Use Parse for prices and payments that must never be negative.
func ParseSigned(s string) (Money, error) {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return 0, fmt.Errorf("%w: amount is empty", ErrInvalid)
	}
	neg := false
	switch trimmed[0] {
	case '-':
		neg = true
		trimmed = trimmed[1:]
	case '+':
		trimmed = trimmed[1:]
	}
	m, err := Parse(trimmed)
	if err != nil {
		return 0, err
	}
	if neg {
		return -m, nil
	}
	return m, nil
}

func allDigits(s string) bool {
	if s == "" {
		return true
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// String formats the amount with thousands separators, e.g. "1,234.50".
func (m Money) String() string {
	neg := m < 0
	if neg {
		m = -m
	}
	whole := strconv.FormatInt(int64(m)/100, 10)
	var b strings.Builder
	for i, r := range whole {
		if i > 0 && (len(whole)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(r)
	}
	out := fmt.Sprintf("%s.%02d", b.String(), int64(m)%100)
	if neg {
		return "-" + out
	}
	return out
}

// Display formats the amount with a currency symbol, e.g. "Rs 1,234.50".
func (m Money) Display(symbol string) string {
	if symbol == "" {
		return m.String()
	}
	return symbol + " " + m.String()
}

// Mul multiplies by a quantity and reports overflow instead of wrapping.
func (m Money) Mul(qty int64) (Money, error) {
	if qty < 0 || m < 0 {
		return 0, fmt.Errorf("%w: negative multiplication", ErrInvalid)
	}
	if qty == 0 || m == 0 {
		return 0, nil
	}
	if int64(m) > int64(Max)/qty {
		return 0, ErrOverflow
	}
	return m * Money(qty), nil
}

// Add adds two amounts and reports overflow.
func (m Money) Add(o Money) (Money, error) {
	r := m + o
	if r > Max || r < -Max {
		return 0, ErrOverflow
	}
	return r, nil
}

// BasisPoints returns m * bp / 10000 rounded half up. 100 bp = 1%.
// Example: BasisPoints(10050, 1700) is 17% of Rs 100.50 = 1708.5 -> 1709.
func (m Money) BasisPoints(bp int64) Money {
	if m <= 0 || bp <= 0 {
		return 0
	}
	return Money((int64(m)*bp + 5000) / 10000)
}

// ProRate returns m * num / den, rounded down, using 128-bit intermediate
// arithmetic so it cannot overflow. Used to split refunds fairly.
func (m Money) ProRate(num, den int64) Money {
	if den <= 0 || num <= 0 || m <= 0 {
		return 0
	}
	hi, lo := bits.Mul64(uint64(m), uint64(num))
	if hi >= uint64(den) { // quotient would not fit in 64 bits
		return 0
	}
	q, _ := bits.Div64(hi, lo, uint64(den))
	return Money(q)
}
