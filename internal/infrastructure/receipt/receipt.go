// Package receipt renders a sale as plain text. Plain text prints on any
// receipt printer or ordinary printer and works on Windows and Linux, so the
// app does not depend on a particular printer driver.
package receipt

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"pharmacy-pos/internal/domain"
	"pharmacy-pos/internal/money"
)

// Width is the number of characters per line (typical 80 mm thermal paper).
const Width = 40

// Render builds the receipt text for a sale. `loc` is the pharmacy time zone.
func Render(s domain.Settings, sale domain.Sale, loc *time.Location) string {
	var b strings.Builder
	line := func(text string) { b.WriteString(text + "\n") }
	center := func(text string) {
		for _, l := range wrap(text, Width) {
			pad := (Width - len([]rune(l))) / 2
			if pad < 0 {
				pad = 0
			}
			line(strings.Repeat(" ", pad) + l)
		}
	}
	rule := strings.Repeat("-", Width)
	sym := s.CurrencySymbol

	center(s.PharmacyName)
	if s.Address != "" {
		center(s.Address)
	}
	if s.Phone != "" {
		center("Tel: " + s.Phone)
	}
	line(rule)
	line("Receipt: " + sale.ReceiptNumber)
	line("Date:    " + sale.CreatedAt.In(loc).Format("2006-01-02 15:04"))
	if sale.CashierName != "" {
		line("Cashier: " + sale.CashierName)
	}
	if sale.CustomerName != "" {
		line("Customer: " + sale.CustomerName)
	}
	line(rule)

	// One printed line per medicine (batch allocations are merged).
	type row struct {
		name   string
		qty    int64
		total  money.Money
		prices map[money.Money]int64
	}
	var rows []*row
	idx := map[int64]*row{}
	for _, it := range sale.Items {
		r, ok := idx[it.MedicineID]
		if !ok {
			r = &row{name: it.MedicineName, prices: map[money.Money]int64{}}
			idx[it.MedicineID] = r
			rows = append(rows, r)
		}
		r.qty += it.Quantity
		r.total += it.LineTotal
		r.prices[it.UnitPrice] += it.Quantity
	}
	for _, r := range rows {
		for _, l := range wrap(r.name, Width) {
			line(l)
		}
		if len(r.prices) == 1 {
			for p := range r.prices {
				detail := fmt.Sprintf("  %d x %s", r.qty, p.String())
				line(twoCol(detail, r.total.String(), Width))
			}
			continue
		}
		// Multiple batches had different prices: show every price tier so the
		// customer can verify the exact line total.
		prices := make([]money.Money, 0, len(r.prices))
		for p := range r.prices {
			prices = append(prices, p)
		}
		sort.Slice(prices, func(i, j int) bool { return prices[i] < prices[j] })
		for _, p := range prices {
			q := r.prices[p]
			sub, _ := p.Mul(q)
			line(twoCol(fmt.Sprintf("  %d x %s", q, p.String()), sub.String(), Width))
		}
	}
	line(rule)
	line(twoCol("Subtotal", sale.Subtotal.String(), Width))
	if sale.Discount > 0 {
		line(twoCol("Discount", "-"+sale.Discount.String(), Width))
	}
	if sale.Tax > 0 {
		line(twoCol("Tax", sale.Tax.String(), Width))
	}
	line(twoCol("TOTAL ("+sym+")", sale.Total.String(), Width))
	line(rule)
	payments := sale.Payments
	if len(payments) == 0 && sale.Payment.Method != "" {
		payments = []domain.Payment{sale.Payment}
	}
	if len(payments) == 0 {
		line(twoCol("Paid", "0.00", Width))
	} else {
		for _, p := range payments {
			line(twoCol("Paid by "+methodLabel(p.Method), p.Amount.String(), Width))
			if p.Method == domain.PayCash && p.Change > 0 {
				line(twoCol("  cash received", p.Tendered.String(), Width))
				line(twoCol("  change", p.Change.String(), Width))
			}
		}
	}
	if sale.DueAmount > 0 {
		line(twoCol("BALANCE DUE", sale.DueAmount.String(), Width))
	}
	line(rule)
	if sale.Status != domain.SaleCompleted {
		center("** " + strings.ToUpper(strings.ReplaceAll(string(sale.Status), "_", " ")) + " **")
	}
	if s.ReceiptFooter != "" {
		center(s.ReceiptFooter)
	}
	return b.String()
}

func methodLabel(m domain.PaymentMethod) string {
	switch m {
	case domain.PayCash:
		return "cash"
	case domain.PayCard:
		return "card"
	case domain.PayMobileWallet:
		return "wallet"
	}
	return "other"
}

func twoCol(left, right string, width int) string {
	space := width - len([]rune(left)) - len([]rune(right))
	if space < 1 {
		space = 1
	}
	return left + strings.Repeat(" ", space) + right
}

// wrap breaks text into lines of at most `width` runes at word boundaries.
func wrap(text string, width int) []string {
	words := strings.Fields(text)
	if len(words) == 0 {
		return nil
	}
	var lines []string
	cur := ""
	for _, w := range words {
		for len([]rune(w)) > width { // a single very long word
			r := []rune(w)
			if cur != "" {
				lines = append(lines, cur)
				cur = ""
			}
			lines = append(lines, string(r[:width]))
			w = string(r[width:])
		}
		switch {
		case cur == "":
			cur = w
		case len([]rune(cur))+1+len([]rune(w)) <= width:
			cur += " " + w
		default:
			lines = append(lines, cur)
			cur = w
		}
	}
	if cur != "" {
		lines = append(lines, cur)
	}
	return lines
}
