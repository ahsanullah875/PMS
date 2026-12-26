package application

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"pharmacy-pos/internal/domain"
	"pharmacy-pos/internal/infrastructure/repository"
	"pharmacy-pos/internal/money"
)

// CartLine is one medicine and quantity (in stock units) in the cart.
type CartLine struct {
	MedicineID int64
	Quantity   int64
}

// PaymentRequest is one tender in a (possibly split) payment. Amount is the
// part applied to the sale; Tendered is what the customer handed over. For
// non-cash methods Tendered should equal Amount.
type PaymentRequest struct {
	Method    domain.PaymentMethod
	Amount    money.Money
	Tendered  money.Money
	Reference string
}

// CompleteSaleRequest is what the POS screen submits at checkout.
type CompleteSaleRequest struct {
	// SubmissionID is generated once per checkout attempt. If the cashier
	// double-clicks "Complete sale", the second request carries the same id
	// and returns the first sale instead of selling (and deducting) twice.
	SubmissionID string
	Lines        []CartLine
	Discount     money.Money // absolute discount on the whole sale
	CustomerID   int64       // 0 = walk-in customer
	Method       domain.PaymentMethod
	Tendered     money.Money // cash handed over, or the exact total for non-cash
	Payments     []PaymentRequest
	Notes        string
}

// SaleResult is the outcome of CompleteSale.
type SaleResult struct {
	Sale      domain.Sale
	Duplicate bool // true when this submission had already been completed
}

// SalePreview is a priced cart that has NOT been saved.
type SalePreview struct {
	Totals domain.Totals
	Items  []domain.SaleItem // one per batch allocation, in cart order
}

// PreviewSale prices a cart WITHOUT saving anything, so the POS screen can show
// totals while the cashier works. CompleteSale recalculates everything again.
func (a *App) PreviewSale(ctx context.Context, token string, lines []CartLine, discount money.Money) (SalePreview, error) {
	if _, err := a.authorize(ctx, token, domain.PermSalesCreate); err != nil {
		return SalePreview{}, err
	}
	settings, err := repository.LoadSettings(ctx, a.db)
	if err != nil {
		return SalePreview{}, err
	}
	items, err := a.allocateCart(ctx, a.db, lines)
	if err != nil {
		return SalePreview{}, err
	}
	var sub money.Money
	for _, it := range items {
		if sub, err = sub.Add(it.LineTotal); err != nil {
			return SalePreview{}, newValidation("the sale total is too large")
		}
	}
	totals, err := domain.CalcTotals(sub, discount, settings.EffectiveTaxBP())
	if err != nil {
		return SalePreview{Items: items}, err
	}
	return SalePreview{Totals: totals, Items: items}, nil
}

// allocateCart merges duplicate lines, validates each medicine and chooses
// batches with FEFO. It only reads; callers inside a transaction pass `tx`.
func (a *App) allocateCart(ctx context.Context, q repository.DBTX, lines []CartLine) ([]domain.SaleItem, error) {
	if len(lines) == 0 {
		return nil, newValidation("the cart is empty")
	}
	merged := map[int64]int64{}
	var order []int64
	for _, l := range lines {
		if l.Quantity <= 0 {
			return nil, newValidation("quantities must be greater than zero")
		}
		if l.Quantity > 1_000_000 {
			return nil, newValidation("quantity is unreasonably large")
		}
		if _, seen := merged[l.MedicineID]; !seen {
			order = append(order, l.MedicineID)
		}
		merged[l.MedicineID] += l.Quantity
	}
	var items []domain.SaleItem
	for _, medID := range order {
		qty := merged[medID]
		med, err := repository.GetMedicine(ctx, q, medID)
		if err != nil {
			return nil, err
		}
		if !med.Active {
			return nil, newValidation("%q is archived and cannot be sold", med.Name)
		}
		batches, err := repository.ListBatches(ctx, q, repository.BatchFilter{MedicineID: medID, Today: a.today()})
		if err != nil {
			return nil, err
		}
		allocs, err := domain.AllocateFEFO(batches, qty, a.today())
		if err != nil {
			if errors.Is(err, domain.ErrInsufficientStock) {
				return nil, fmt.Errorf("%w for %s (%s)", domain.ErrInsufficientStock, med.Name, strings.TrimPrefix(err.Error(), "insufficient stock: "))
			}
			return nil, err
		}
		for _, al := range allocs {
			lt, err := al.UnitPrice.Mul(al.Quantity)
			if err != nil {
				return nil, newValidation("a line total is too large")
			}
			items = append(items, domain.SaleItem{
				MedicineID: medID, BatchID: al.BatchID, Quantity: al.Quantity, UnitPrice: al.UnitPrice,
				UnitCost: al.UnitCost, LineTotal: lt, MedicineName: med.Name, BatchNo: al.BatchNo, ExpiryDate: al.Expiry,
			})
		}
	}
	return items, nil
}

// CompleteSale performs the whole checkout atomically:
//
//  1. validate the request            6. record the sale, items and payment
//  2. choose batches (FEFO)           7. deduct stock batch by batch
//  3. verify stock                    8. write stock movements
//  4. calculate totals again          9. write the audit record
//  5. validate payment                   ...all inside ONE transaction.
//
// If any step fails, the transaction rolls back and nothing is saved.
func (a *App) CompleteSale(ctx context.Context, token string, req CompleteSaleRequest) (SaleResult, error) {
	actor, err := a.authorize(ctx, token, domain.PermSalesCreate)
	if err != nil {
		return SaleResult{}, err
	}
	req.SubmissionID = strings.TrimSpace(req.SubmissionID)
	if req.SubmissionID == "" || len(req.SubmissionID) > 64 {
		return SaleResult{}, newValidation("internal error: the sale has no submission id")
	}
	var result SaleResult
	err = repository.WithTx(ctx, a.db, func(tx repoTx) error {
		// Duplicate submission? Return the sale that already exists, but never
		// expose another cashier's sale if a submission id is reused.
		if existing, err := repository.GetSaleBySubmissionID(ctx, tx, req.SubmissionID); err == nil {
			if existing.CashierID != actor.ID {
				return newValidation("this checkout submission id was already used by another user; start a new sale")
			}
			result = SaleResult{Sale: existing, Duplicate: true}
			return nil
		} else if !errors.Is(err, domain.ErrNotFound) {
			return err
		}
		settings, err := repository.LoadSettings(ctx, tx)
		if err != nil {
			return err
		}
		items, err := a.allocateCart(ctx, tx, req.Lines)
		if err != nil {
			return err
		}
		var subtotal money.Money
		for _, it := range items {
			if subtotal, err = subtotal.Add(it.LineTotal); err != nil {
				return newValidation("the sale total is too large")
			}
		}
		// Discount authorization: cashiers may only discount up to the limit.
		if req.Discount < 0 {
			return newValidation("discount cannot be negative")
		}
		if req.Discount > 0 && !actor.Role.Can(domain.PermDiscountLarge) {
			limit := subtotal.BasisPoints(settings.CashierMaxDiscountBP)
			if req.Discount > limit {
				return fmt.Errorf("%w: your discount limit is %s (%s of this sale)", domain.ErrForbidden,
					limit, bpText(settings.CashierMaxDiscountBP))
			}
		}
		totals, err := domain.CalcTotals(subtotal, req.Discount, settings.EffectiveTaxBP())
		if err != nil {
			return err
		}
		payments, paid, due, payStatus, err := a.settlePayments(req, totals.Total)
		if err != nil {
			return err
		}
		openSessionID, err := repository.OpenCashSessionID(ctx, tx)
		if err != nil {
			return err
		}
		for i := range payments {
			payments[i].CashSessionID = openSessionID
		}
		// Credit sales need a real customer and enough available credit. This is
		// enforced here, not only in the UI.
		customerName := ""
		if req.CustomerID > 0 {
			cust, err := repository.GetCustomer(ctx, tx, req.CustomerID)
			if err != nil {
				return err
			}
			if !cust.Active {
				return newValidation("customer %q is archived", cust.Name)
			}
			customerName = cust.Name
			if due > 0 {
				outstanding, err := repository.CustomerOutstanding(ctx, tx, cust.ID)
				if err != nil {
					return err
				}
				available := cust.CreditLimit - outstanding
				if cust.CreditLimit <= 0 || due > available {
					return newValidation("credit limit exceeded for %s: limit %s, outstanding %s, this sale needs %s",
						cust.Name, cust.CreditLimit, outstanding, due)
				}
			}
		} else if due > 0 {
			return newValidation("select a customer before charging an unpaid balance to an account")
		}
		n, err := repository.NextNumber(ctx, tx, "receipt")
		if err != nil {
			return err
		}
		sale := domain.Sale{
			ReceiptNumber: fmt.Sprintf("RCT-%06d", n), SubmissionID: req.SubmissionID, CashierID: actor.ID,
			CustomerID: req.CustomerID, CustomerName: customerName, Status: domain.SaleCompleted,
			Subtotal: totals.Subtotal, Discount: totals.Discount, Tax: totals.Tax, Total: totals.Total,
			AmountPaid: paid, DueAmount: due, PaymentStatus: payStatus, Notes: strings.TrimSpace(req.Notes),
			CreatedAt: a.now(), Items: items, Payments: payments,
		}
		if len(payments) > 0 {
			sale.Payment = payments[0]
		}
		if err := repository.InsertSale(ctx, tx, &sale); err != nil {
			return err
		}
		for _, it := range sale.Items {
			after, err := repository.ChangeBatchQuantity(ctx, tx, it.BatchID, -it.Quantity, a.now())
			if err != nil {
				return err // includes ErrInsufficientStock if something changed underneath us
			}
			if err := repository.InsertMovement(ctx, tx, domain.StockMovement{
				BatchID: it.BatchID, MedicineID: it.MedicineID, Kind: domain.MoveSale, QuantityDelta: -it.Quantity,
				QuantityAfter: after, RefType: "sale", RefID: sale.ID, Reason: sale.ReceiptNumber, UserID: actor.ID,
			}, a.now()); err != nil {
				return err
			}
			if err := a.hook("after_deduct_item"); err != nil {
				return err
			}
		}
		detail := fmt.Sprintf("%s total %s paid %s", sale.ReceiptNumber, sale.Total, sale.AmountPaid)
		if sale.DueAmount > 0 {
			detail += " due " + sale.DueAmount.String() + " on customer account"
		}
		if err := a.audit(ctx, tx, actor.ID, "sale.completed", "sale", sale.ID, detail); err != nil {
			return err
		}
		result = SaleResult{Sale: sale}
		return nil
	})
	if err != nil {
		a.log.Warn("sale failed", "user", actor.Username, "error", err.Error())
		return SaleResult{}, err
	}
	// Reload from the database so the returned sale is exactly what was stored.
	full, err := repository.GetSale(ctx, a.db, result.Sale.ID)
	if err != nil {
		return SaleResult{}, err
	}
	result.Sale = full
	if !result.Duplicate {
		a.log.Info("sale completed", "receipt", full.ReceiptNumber, "total", full.Total.String(), "cashier", actor.Username)
	}
	return result, nil
}

// settlePayments validates one or more tenders and returns the stored payment
// rows plus the paid/due split. Existing callers that only set Method/Tendered
// keep the original one-payment behaviour. If a cash payment is less than the
// total, the rest is left due (the caller then insists on a customer account).
func (a *App) settlePayments(req CompleteSaleRequest, total money.Money) ([]domain.Payment, money.Money, money.Money, domain.SalePaymentStatus, error) {
	if len(req.Payments) == 0 {
		if !req.Method.Valid() {
			if req.CustomerID > 0 && req.Tendered == 0 {
				return nil, 0, total, domain.SaleDue, nil
			}
			return nil, 0, 0, "", newValidation("choose a payment method")
		}
		if req.Tendered < 0 {
			return nil, 0, 0, "", newValidation("payment amount cannot be negative")
		}
		applied := total
		var change money.Money
		if req.Method == domain.PayCash {
			if req.Tendered < total {
				applied = req.Tendered
			} else {
				change = req.Tendered - total
			}
		} else if req.Tendered != total {
			return nil, 0, 0, "", newValidation("for non-cash payments the amount must equal the total")
		}
		if applied == 0 {
			return nil, 0, total, domain.SaleDue, nil
		}
		due := total - applied
		status := domain.SalePaid
		if due > 0 {
			status = domain.SalePartial
		}
		p := domain.Payment{Method: req.Method, Amount: applied, Tendered: req.Tendered, Change: change}
		return []domain.Payment{p}, applied, due, status, nil
	}
	var out []domain.Payment
	var paid money.Money
	for i, pr := range req.Payments {
		if !pr.Method.Valid() {
			return nil, 0, 0, "", newValidation("payment %d: choose a valid method", i+1)
		}
		if pr.Amount < 0 {
			return nil, 0, 0, "", newValidation("payment %d: amount cannot be negative", i+1)
		}
		if pr.Amount == 0 {
			continue
		}
		tendered := pr.Tendered
		if tendered == 0 {
			tendered = pr.Amount
		}
		var change money.Money
		if pr.Method == domain.PayCash {
			if tendered < pr.Amount {
				return nil, 0, 0, "", newValidation("payment %d: cash received is less than the amount applied", i+1)
			}
			change = tendered - pr.Amount
		} else if tendered != pr.Amount {
			return nil, 0, 0, "", newValidation("payment %d: for non-cash payments the amount must equal the amount applied", i+1)
		}
		next, err := paid.Add(pr.Amount)
		if err != nil {
			return nil, 0, 0, "", newValidation("the paid amount is too large")
		}
		paid = next
		out = append(out, domain.Payment{Method: pr.Method, Amount: pr.Amount, Tendered: tendered, Change: change, Reference: strings.TrimSpace(pr.Reference)})
	}
	if paid > total {
		return nil, 0, 0, "", newValidation("payments (%s) exceed the sale total (%s)", paid, total)
	}
	due := total - paid
	status := domain.SalePaid
	if paid == 0 {
		status = domain.SaleDue
	} else if due > 0 {
		status = domain.SalePartial
	}
	return out, paid, due, status, nil
}

func bpText(bp int64) string {
	whole, frac := bp/100, bp%100
	if frac == 0 {
		return fmt.Sprintf("%d%%", whole)
	}
	return fmt.Sprintf("%d.%02d%%", whole, frac)
}

// ---- sales history ---------------------------------------------------------

// ListSales returns sale headers. Cashiers see only their own sales; admins
// see everything. The restriction is applied here, not in the UI.
func (a *App) ListSales(ctx context.Context, token string, f repository.SaleFilter) ([]domain.Sale, error) {
	u, err := a.authorize(ctx, token, domain.PermSalesViewOwn)
	if err != nil {
		return nil, err
	}
	if !u.Role.Can(domain.PermSalesViewAll) {
		f.CashierID = u.ID
	}
	return repository.ListSales(ctx, a.db, f)
}

// GetSale returns a sale with items. A cashier may only open their own sales.
func (a *App) GetSale(ctx context.Context, token string, id int64) (domain.Sale, error) {
	u, err := a.authorize(ctx, token, domain.PermSalesViewOwn)
	if err != nil {
		return domain.Sale{}, err
	}
	s, err := repository.GetSale(ctx, a.db, id)
	if err != nil {
		return s, err
	}
	if !u.Role.Can(domain.PermSalesViewAll) && s.CashierID != u.ID {
		return domain.Sale{}, domain.ErrForbidden
	}
	return s, nil
}

// FindSaleByReceipt looks a sale up by its receipt number (for returns).
func (a *App) FindSaleByReceipt(ctx context.Context, token, receipt string) (domain.Sale, error) {
	u, err := a.authorize(ctx, token, domain.PermSalesViewOwn)
	if err != nil {
		return domain.Sale{}, err
	}
	s, err := repository.GetSaleByReceipt(ctx, a.db, receipt)
	if err != nil {
		return s, err
	}
	if !u.Role.Can(domain.PermSalesViewAll) && s.CashierID != u.ID {
		return domain.Sale{}, domain.ErrForbidden
	}
	return s, nil
}

// SaleReturns lists the returns recorded against a sale.
func (a *App) SaleReturns(ctx context.Context, token string, saleID int64) ([]domain.Return, error) {
	if _, err := a.GetSale(ctx, token, saleID); err != nil {
		return nil, err
	}
	return repository.ListReturnsForSale(ctx, a.db, saleID)
}

// GroupSaleLines merges the per-batch SaleItems of a sale into one display
// line per medicine (for receipts and the sale detail view).
type SaleLine struct {
	MedicineName string
	Quantity     int64
	LineTotal    money.Money
	UnitPrices   []money.Money
}

func GroupSaleLines(items []domain.SaleItem) []SaleLine {
	idx := map[int64]int{}
	var out []SaleLine
	for _, it := range items {
		i, ok := idx[it.MedicineID]
		if !ok {
			i = len(out)
			idx[it.MedicineID] = i
			out = append(out, SaleLine{MedicineName: it.MedicineName})
		}
		out[i].Quantity += it.Quantity
		out[i].LineTotal += it.LineTotal
		out[i].UnitPrices = append(out[i].UnitPrices, it.UnitPrice)
	}
	for i := range out {
		sort.Slice(out[i].UnitPrices, func(a, b int) bool { return out[i].UnitPrices[a] < out[i].UnitPrices[b] })
	}
	return out
}
