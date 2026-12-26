package application

import (
	"context"
	"fmt"
	"strings"

	"pharmacy-pos/internal/domain"
	"pharmacy-pos/internal/infrastructure/repository"
	"pharmacy-pos/internal/money"
)

// PurchaseReturnRequest asks to send stock back to a supplier. RefundMethod is
// "credit" (reduce what we owe) or a payment method (the supplier refunds us).
type PurchaseReturnRequest struct {
	PurchaseID   int64
	Reason       string
	RefundMethod string
	Reference    string
	Lines        []domain.PurchaseReturnLine
}

// ReturnToSupplier reverses part of a received purchase without deleting the
// original invoice. Stock leaves the batch and a supplier credit note is
// recorded, all in one transaction.
func (a *App) ReturnToSupplier(ctx context.Context, token string, req PurchaseReturnRequest) (domain.PurchaseReturn, error) {
	actor, err := a.authorize(ctx, token, domain.PermPurchasesManage)
	if err != nil {
		return domain.PurchaseReturn{}, err
	}
	req.Reason = strings.TrimSpace(req.Reason)
	req.Reference = strings.TrimSpace(req.Reference)
	if req.Reason == "" {
		return domain.PurchaseReturn{}, newValidation("a reason is required")
	}
	if len(req.Lines) == 0 {
		return domain.PurchaseReturn{}, newValidation("select at least one item to return")
	}
	switch req.RefundMethod {
	case "credit", "cash", "card", "mobile_wallet", "other":
	default:
		return domain.PurchaseReturn{}, newValidation("choose a valid refund method")
	}
	var out domain.PurchaseReturn
	err = repository.WithTx(ctx, a.db, func(tx repoTx) error {
		p, err := repository.GetPurchase(ctx, tx, req.PurchaseID)
		if err != nil {
			return err
		}
		if p.Status != domain.PurchaseReceived {
			return newValidation("only a received purchase can be returned to the supplier")
		}
		items := map[int64]*domain.PurchaseItem{}
		for i := range p.Items {
			items[p.Items[i].ID] = &p.Items[i]
		}
		want := map[int64]int64{}
		var order []int64
		for _, l := range req.Lines {
			it, ok := items[l.PurchaseItemID]
			if !ok {
				return newValidation("one of the selected items does not belong to this purchase")
			}
			if l.Quantity <= 0 {
				return newValidation("return quantities must be greater than zero")
			}
			if _, seen := want[l.PurchaseItemID]; !seen {
				order = append(order, l.PurchaseItemID)
			}
			want[l.PurchaseItemID] += l.Quantity
			if want[l.PurchaseItemID] > it.Quantity-it.ReturnedQuantity {
				return newValidation("cannot return %d of %s: only %d can still be returned",
					want[l.PurchaseItemID], it.MedicineName, it.Quantity-it.ReturnedQuantity)
			}
		}
		lineTotals := make(map[int64]money.Money, len(order))
		for _, id := range order {
			it, qty := items[id], want[id]
			b, err := repository.GetBatch(ctx, tx, it.BatchID)
			if err != nil {
				return err
			}
			if b.Quantity < qty {
				return newValidation("batch %s has only %d units left; %d were sold or adjusted and cannot be returned to the supplier",
					b.BatchNo, b.Quantity, qty-b.Quantity)
			}
			lt, err := it.UnitCost.Mul(qty)
			if err != nil {
				return newValidation("the supplier return total is too large")
			}
			lineTotals[id] = lt
		}
		// Credit notes follow the invoice's net value, so purchase-level
		// discounts and additional costs are apportioned across returned lines.
		var cumGross money.Money
		allReturned := true
		for i := range p.Items {
			it := &p.Items[i]
			newReturned := it.ReturnedQuantity + want[it.ID]
			line, err := it.UnitCost.Mul(newReturned)
			if err != nil {
				return newValidation("the supplier return total is too large")
			}
			if cumGross, err = cumGross.Add(line); err != nil {
				return newValidation("the supplier return total is too large")
			}
			if newReturned != it.Quantity {
				allReturned = false
			}
		}
		refund := domain.RefundFor(cumGross, p.Subtotal, p.Total, p.ReturnedAmount, allReturned)
		n, err := repository.NextNumber(ctx, tx, "purchase_return")
		if err != nil {
			return err
		}
		pr := domain.PurchaseReturn{
			ReturnNumber: fmt.Sprintf("PRT-%06d", n), PurchaseID: p.ID, PurchaseNumber: p.PurchaseNumber,
			SupplierID: p.SupplierID, SupplierName: p.SupplierName, Reason: req.Reason,
			RefundAmount: refund, RefundMethod: req.RefundMethod, Reference: req.Reference, CreatedBy: actor.ID,
		}
		for _, id := range order {
			it, qty := items[id], want[id]
			pr.Items = append(pr.Items, domain.PurchaseReturnItem{
				PurchaseItemID: it.ID, MedicineID: it.MedicineID, MedicineName: it.MedicineName,
				BatchID: it.BatchID, BatchNo: it.BatchNo, Quantity: qty, UnitCost: it.UnitCost, LineTotal: lineTotals[id],
			})
		}
		if err := repository.InsertPurchaseReturn(ctx, tx, &pr, a.now()); err != nil {
			return err
		}
		for i := range pr.Items {
			it := &pr.Items[i]
			after, err := repository.ChangeBatchQuantity(ctx, tx, it.BatchID, -it.Quantity, a.now())
			if err != nil {
				return err
			}
			if err := repository.InsertMovement(ctx, tx, domain.StockMovement{
				BatchID: it.BatchID, MedicineID: it.MedicineID, Kind: domain.MovePurchaseReturn, QuantityDelta: -it.Quantity,
				QuantityAfter: after, RefType: "purchase_return", RefID: pr.ID,
				Reason: pr.ReturnNumber + ": " + req.Reason, UserID: actor.ID,
			}, a.now()); err != nil {
				return err
			}
			if err := repository.AddPurchaseItemReturned(ctx, tx, it.PurchaseItemID, it.Quantity); err != nil {
				return err
			}
		}
		newReturned := p.ReturnedAmount + refund
		newPaid := p.AmountPaid
		if req.RefundMethod != "credit" {
			if refund > p.AmountPaid {
				return newValidation("refund (%s) via %s exceeds the amount paid on this invoice (%s); choose 'credit' to reduce what you owe",
					refund, req.RefundMethod, p.AmountPaid)
			}
			openSessionID, err := repository.OpenCashSessionID(ctx, tx)
			if err != nil {
				return err
			}
			// The supplier paid the refund back; reduce the net amount paid.
			newPaid -= refund
			sp := domain.SupplierPayment{
				SupplierID: p.SupplierID, PurchaseID: p.ID, Amount: -refund, Kind: "refund",
				Method: domain.PaymentMethod(req.RefundMethod), Reference: req.Reference,
				Notes: "refund for " + pr.ReturnNumber, CashSessionID: openSessionID, CreatedBy: actor.ID,
			}
			if err := repository.InsertSupplierPayment(ctx, tx, &sp, a.now()); err != nil {
				return err
			}
		}
		netTotal := p.Total - newReturned
		status := domain.PayUnpaid
		switch {
		case newPaid >= netTotal:
			status = domain.PayPaid
		case newPaid > 0:
			status = domain.PayPartial
		}
		if err := repository.UpdatePurchaseAfterReturn(ctx, tx, p.ID, newReturned, newPaid, status, a.now()); err != nil {
			return err
		}
		if err := a.audit(ctx, tx, actor.ID, "purchase.returned", "purchase", p.ID,
			fmt.Sprintf("%s returned %s via %s - %s", pr.ReturnNumber, refund, req.RefundMethod, req.Reason)); err != nil {
			return err
		}
		out = pr
		return nil
	})
	if err != nil {
		return domain.PurchaseReturn{}, err
	}
	return repository.GetPurchaseReturn(ctx, a.db, out.ID)
}

func (a *App) ListPurchaseReturns(ctx context.Context, token string, f repository.PurchaseReturnFilter) ([]domain.PurchaseReturn, error) {
	if _, err := a.authorize(ctx, token, domain.PermPurchasesManage); err != nil {
		return nil, err
	}
	return repository.ListPurchaseReturns(ctx, a.db, f)
}

func (a *App) GetPurchaseReturn(ctx context.Context, token string, id int64) (domain.PurchaseReturn, error) {
	if _, err := a.authorize(ctx, token, domain.PermPurchasesManage); err != nil {
		return domain.PurchaseReturn{}, err
	}
	return repository.GetPurchaseReturn(ctx, a.db, id)
}
