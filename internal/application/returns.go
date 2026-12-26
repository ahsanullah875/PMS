package application

import (
	"context"
	"fmt"
	"strings"

	"pharmacy-pos/internal/domain"
	"pharmacy-pos/internal/infrastructure/repository"
	"pharmacy-pos/internal/money"
)

// ReturnLine is a quantity to take back from one sale line.
type ReturnLine struct {
	SaleItemID int64
	Quantity   int64
}

// ReturnRequest describes a customer return.
type ReturnRequest struct {
	SaleID       int64
	Reason       string
	Lines        []ReturnLine
	RefundMethod domain.PaymentMethod // empty = the method the customer originally paid with
}

// ProcessReturn takes back part (or all) of a sale. It never deletes the sale:
//
//   - the returned quantity is recorded on the sale line (and can never exceed
//     what was sold),
//   - the refund is a fair share of what the customer actually paid,
//   - the returned units go into a NEW quarantine batch (not sellable) with a
//     stock movement, until an admin inspects and releases them.
func (a *App) ProcessReturn(ctx context.Context, token string, req ReturnRequest) (domain.Return, error) {
	return a.processReturn(ctx, token, req, "return")
}

// CancelSale reverses an entire sale that has had no returns yet.
func (a *App) CancelSale(ctx context.Context, token string, saleID int64, reason string) (domain.Return, error) {
	return a.CancelSaleWithMethod(ctx, token, saleID, reason, "")
}

// CancelSaleWithMethod reverses an entire sale using the specified refund
// method (required when cancelling a split-payment sale with cash refunded).
func (a *App) CancelSaleWithMethod(ctx context.Context, token string, saleID int64, reason string, refundMethod domain.PaymentMethod) (domain.Return, error) {
	if _, err := a.authorize(ctx, token, domain.PermReturnsProcess); err != nil {
		return domain.Return{}, err
	}
	sale, err := repository.GetSale(ctx, a.db, saleID)
	if err != nil {
		return domain.Return{}, err
	}
	if sale.Status != domain.SaleCompleted {
		return domain.Return{}, newValidation("only a sale with no returns can be cancelled; use a return for the remaining items")
	}
	lines := make([]ReturnLine, 0, len(sale.Items))
	for _, it := range sale.Items {
		lines = append(lines, ReturnLine{SaleItemID: it.ID, Quantity: it.Quantity})
	}
	return a.processReturn(ctx, token, ReturnRequest{SaleID: saleID, Reason: reason, Lines: lines, RefundMethod: refundMethod}, "cancellation")
}

func (a *App) processReturn(ctx context.Context, token string, req ReturnRequest, kind string) (domain.Return, error) {
	actor, err := a.authorize(ctx, token, domain.PermReturnsProcess)
	if err != nil {
		return domain.Return{}, err
	}
	req.Reason = strings.TrimSpace(req.Reason)
	if req.Reason == "" {
		return domain.Return{}, newValidation("a reason is required")
	}
	if len(req.Lines) == 0 {
		return domain.Return{}, newValidation("select at least one item to return")
	}
	var out domain.Return
	err = repository.WithTx(ctx, a.db, func(tx repoTx) error {
		sale, err := repository.GetSale(ctx, tx, req.SaleID)
		if err != nil {
			return err
		}
		if sale.Status == domain.SaleCancelled || sale.Status == domain.SaleReturned {
			return newValidation("this sale has already been fully returned or cancelled")
		}
		items := map[int64]*domain.SaleItem{}
		for i := range sale.Items {
			items[sale.Items[i].ID] = &sale.Items[i]
		}
		// Merge repeated lines and validate quantities against what can still be returned.
		want := map[int64]int64{}
		var order []int64
		for _, l := range req.Lines {
			it, ok := items[l.SaleItemID]
			if !ok {
				return newValidation("one of the selected items does not belong to this sale")
			}
			if l.Quantity <= 0 {
				return newValidation("return quantities must be greater than zero")
			}
			if _, seen := want[l.SaleItemID]; !seen {
				order = append(order, l.SaleItemID)
			}
			want[l.SaleItemID] += l.Quantity
			if want[l.SaleItemID] > it.ReturnableQuantity() {
				return newValidation("cannot return %d of %s (batch %s): only %d can still be returned",
					want[l.SaleItemID], it.MedicineName, it.BatchNo, it.ReturnableQuantity())
			}
		}
		// Work out the refund from cumulative returned value.
		var cumGross money.Money
		allReturned := true
		for _, it := range sale.Items {
			newReturned := it.ReturnedQuantity + want[it.ID]
			v, err := it.UnitPrice.Mul(newReturned)
			if err != nil {
				return err
			}
			cumGross += v
			if newReturned != it.Quantity {
				allReturned = false
			}
		}
		alreadyGross, alreadyNet, err := repository.SumRefunds(ctx, tx, sale.ID)
		if err != nil {
			return err
		}
		refund := domain.RefundFor(cumGross, sale.Subtotal, sale.Total, alreadyGross, allReturned)
		refundNet := domain.RefundFor(cumGross, sale.Subtotal, sale.Subtotal-sale.Discount, alreadyNet, allReturned)
		// If the customer still owes money on this sale, the return first
		// reduces that debt. Only the remainder is paid back in cash/card.
		creditApplied := money.Money(0)
		if sale.CustomerID > 0 && sale.DueAmount > 0 {
			creditApplied = refund
			if creditApplied > sale.DueAmount {
				creditApplied = sale.DueAmount
			}
		}
		cashRefund := refund - creditApplied
		method := req.RefundMethod
		if method == "" {
			if len(sale.Payments) > 1 && cashRefund > 0 {
				return newValidation("this sale used split payments; choose the refund method explicitly")
			}
			method = sale.Payment.Method
			if method == "" {
				method = domain.PayCash
			}
		}
		if !method.Valid() {
			return newValidation("choose a valid refund method")
		}
		openSessionID, err := repository.OpenCashSessionID(ctx, tx)
		if err != nil {
			return err
		}
		n, err := repository.NextNumber(ctx, tx, "return")
		if err != nil {
			return err
		}
		ret := domain.Return{
			ReturnNumber: fmt.Sprintf("RET-%06d", n), SaleID: sale.ID, ReceiptNumber: sale.ReceiptNumber, Kind: kind,
			Reason: req.Reason, RefundMethod: method, RefundAmount: refund, RefundNetAmount: refundNet,
			CreditApplied: creditApplied, CashRefund: cashRefund, CashSessionID: openSessionID, CreatedBy: actor.ID,
		}
		if err := repository.InsertReturn(ctx, tx, &ret, a.now()); err != nil {
			return err
		}
		for _, id := range order {
			it, qty := items[id], want[id]
			if err := repository.AddReturnedQuantity(ctx, tx, id, qty); err != nil {
				return err
			}
			orig, err := repository.GetBatch(ctx, tx, it.BatchID)
			if err != nil {
				return err
			}
			// Returned goods are NOT put back on the shelf automatically.
			qb := domain.Batch{
				MedicineID: it.MedicineID, BatchNo: orig.BatchNo, ExpiryDate: orig.ExpiryDate, UnitCost: it.UnitCost,
				UnitPrice: it.UnitPrice, Quantity: qty, Status: domain.BatchQuarantine, SupplierID: orig.SupplierID,
				PurchaseID: orig.PurchaseID, SourceReturnID: ret.ID, Notes: "returned from " + sale.ReceiptNumber,
			}
			if err := repository.InsertBatch(ctx, tx, &qb, a.now()); err != nil {
				return err
			}
			if err := repository.InsertMovement(ctx, tx, domain.StockMovement{
				BatchID: qb.ID, MedicineID: it.MedicineID, Kind: domain.MoveReturnQuarantine, QuantityDelta: qty,
				QuantityAfter: qty, RefType: "return", RefID: ret.ID, Reason: ret.ReturnNumber + ": " + req.Reason, UserID: actor.ID,
			}, a.now()); err != nil {
				return err
			}
			ri := domain.ReturnItem{ReturnID: ret.ID, SaleItemID: id, Quantity: qty, QuarantineBatchID: qb.ID}
			if err := repository.InsertReturnItem(ctx, tx, &ri); err != nil {
				return err
			}
			ret.Items = append(ret.Items, ri)
			if err := a.hook("after_return_item"); err != nil {
				return err
			}
		}
		newStatus := domain.SalePartiallyReturned
		if allReturned {
			newStatus = domain.SaleReturned
			if kind == "cancellation" {
				newStatus = domain.SaleCancelled
			}
		}
		if err := repository.UpdateSaleStatus(ctx, tx, sale.ID, newStatus); err != nil {
			return err
		}
		// Keep the customer's outstanding balance in step with the credit note.
		newDue := sale.DueAmount - creditApplied
		if newDue < 0 {
			newDue = 0
		}
		payStatus := domain.SalePaid
		switch {
		case newDue > 0 && sale.AmountPaid == 0:
			payStatus = domain.SaleDue
		case newDue > 0 || sale.AmountPaid+creditApplied < sale.Total:
			payStatus = domain.SalePartial
		}
		if err := repository.UpdateSalePayment(ctx, tx, sale.ID, sale.AmountPaid, newDue, payStatus); err != nil {
			return err
		}
		auditDetail := fmt.Sprintf("%s on %s refund %s via %s", ret.ReturnNumber, sale.ReceiptNumber, refund, method)
		if creditApplied > 0 {
			auditDetail += fmt.Sprintf(" (credit %s, cash %s)", creditApplied, cashRefund)
		}
		auditDetail += " - " + req.Reason
		if err := a.audit(ctx, tx, actor.ID, "sale."+kind, "sale", sale.ID, auditDetail); err != nil {
			return err
		}
		out = ret
		return nil
	})
	if err != nil {
		a.log.Warn("return failed", "user", actor.Username, "error", err.Error())
		return domain.Return{}, err
	}
	return out, nil
}
