package application

import (
	"context"
	"fmt"
	"strings"

	"pharmacy-pos/internal/domain"
	"pharmacy-pos/internal/infrastructure/repository"
	"pharmacy-pos/internal/money"
)

// SaveDraftPurchase creates (ID == 0) or updates a draft purchase. Saving a
// draft NEVER changes stock; stock changes only in ReceivePurchase.
func (a *App) SaveDraftPurchase(ctx context.Context, token string, p domain.Purchase) (domain.Purchase, error) {
	actor, err := a.authorize(ctx, token, domain.PermPurchasesManage)
	if err != nil {
		return domain.Purchase{}, err
	}
	p.InvoiceNumber = strings.TrimSpace(p.InvoiceNumber)
	p.Notes = strings.TrimSpace(p.Notes)
	p.PurchaseDate = domain.Date(p.PurchaseDate)
	for i := range p.Items {
		p.Items[i].BatchNo = strings.TrimSpace(p.Items[i].BatchNo)
	}
	if err := p.Validate(a.today()); err != nil {
		return domain.Purchase{}, err
	}
	if err := p.CalcTotals(); err != nil {
		return domain.Purchase{}, err
	}
	p.Status, p.PaymentStatus = domain.PurchaseDraft, domain.PayUnpaid
	err = repository.WithTx(ctx, a.db, func(tx repoTx) error {
		sup, err := repository.GetSupplier(ctx, tx, p.SupplierID)
		if err != nil {
			return err
		}
		if !sup.Active {
			return newValidation("supplier %q is archived", sup.Name)
		}
		for _, it := range p.Items {
			m, err := repository.GetMedicine(ctx, tx, it.MedicineID)
			if err != nil {
				return err
			}
			if !m.Active {
				return newValidation("medicine %q is archived and cannot be purchased", m.Name)
			}
		}
		if p.ID == 0 {
			n, err := repository.NextNumber(ctx, tx, "purchase")
			if err != nil {
				return err
			}
			p.PurchaseNumber = fmt.Sprintf("PUR-%06d", n)
			p.CreatedBy = actor.ID
			if err := repository.InsertPurchase(ctx, tx, &p, a.now()); err != nil {
				return err
			}
			return a.audit(ctx, tx, actor.ID, "purchase.draft_created", "purchase", p.ID, p.PurchaseNumber)
		}
		if err := repository.UpdateDraftPurchase(ctx, tx, &p, a.now()); err != nil {
			return err
		}
		return a.audit(ctx, tx, actor.ID, "purchase.draft_updated", "purchase", p.ID, p.PurchaseNumber)
	})
	if err != nil {
		return domain.Purchase{}, err
	}
	return repository.GetPurchase(ctx, a.db, p.ID)
}

// ReceivePurchase confirms a draft: it creates one stock batch per item,
// records stock movements and marks the purchase received, all in ONE
// transaction. The status check makes receiving the same purchase twice
// impossible, and any failure leaves stock untouched.
func (a *App) ReceivePurchase(ctx context.Context, token string, purchaseID int64) (domain.Purchase, error) {
	actor, err := a.authorize(ctx, token, domain.PermPurchasesManage)
	if err != nil {
		return domain.Purchase{}, err
	}
	err = repository.WithTx(ctx, a.db, func(tx repoTx) error {
		p, err := repository.GetPurchase(ctx, tx, purchaseID)
		if err != nil {
			return err
		}
		if p.Status != domain.PurchaseDraft {
			return fmt.Errorf("%w: purchase %s is already %s", domain.ErrConflict, p.PurchaseNumber, p.Status)
		}
		// Re-validate: an expiry date that was fine when typed may have passed.
		if err := p.Validate(a.today()); err != nil {
			return err
		}
		if err := repository.MarkPurchaseReceived(ctx, tx, purchaseID, actor.ID, a.now()); err != nil {
			return err
		}
		for _, it := range p.Items {
			b := domain.Batch{
				MedicineID: it.MedicineID, BatchNo: it.BatchNo, ExpiryDate: it.ExpiryDate,
				UnitCost: it.UnitCost, UnitPrice: it.UnitPrice, Quantity: it.Quantity,
				Status: domain.BatchAvailable, SupplierID: p.SupplierID, PurchaseID: p.ID,
			}
			if err := repository.InsertBatch(ctx, tx, &b, a.now()); err != nil {
				return err
			}
			if err := repository.SetPurchaseItemBatch(ctx, tx, it.ID, b.ID); err != nil {
				return err
			}
			if err := repository.InsertMovement(ctx, tx, domain.StockMovement{
				BatchID: b.ID, MedicineID: b.MedicineID, Kind: domain.MovePurchaseReceipt, QuantityDelta: it.Quantity,
				QuantityAfter: it.Quantity, RefType: "purchase", RefID: p.ID, Reason: "purchase " + p.PurchaseNumber, UserID: actor.ID,
			}, a.now()); err != nil {
				return err
			}
			if err := a.hook("after_receive_item"); err != nil {
				return err
			}
		}
		return a.audit(ctx, tx, actor.ID, "purchase.received", "purchase", p.ID,
			fmt.Sprintf("%s invoice %s total %s", p.PurchaseNumber, p.InvoiceNumber, p.Total))
	})
	if err != nil {
		return domain.Purchase{}, err
	}
	return repository.GetPurchase(ctx, a.db, purchaseID)
}

// CancelPurchase discards a draft, or reverses a received purchase provided
// none of its stock has been sold or adjusted yet. Otherwise the stock has
// already moved on and must be handled with stock adjustments.
func (a *App) CancelPurchase(ctx context.Context, token string, purchaseID int64, reason string) error {
	actor, err := a.authorize(ctx, token, domain.PermPurchasesManage)
	if err != nil {
		return err
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return newValidation("a reason is required to cancel a purchase")
	}
	return repository.WithTx(ctx, a.db, func(tx repoTx) error {
		p, err := repository.GetPurchase(ctx, tx, purchaseID)
		if err != nil {
			return err
		}
		switch p.Status {
		case domain.PurchaseCancelled:
			return fmt.Errorf("%w: purchase %s is already cancelled", domain.ErrConflict, p.PurchaseNumber)
		case domain.PurchaseDraft:
			// nothing to reverse
		case domain.PurchaseReceived:
			if p.AmountPaid > 0 {
				return newValidation("this purchase already has payments (%s) recorded; handle the supplier refund or credit before cancelling", p.AmountPaid)
			}
			if p.ReturnedAmount > 0 {
				return newValidation("this purchase already has supplier returns (%s) recorded and cannot be cancelled", p.ReturnedAmount)
			}
			for _, it := range p.Items {
				b, err := repository.GetBatch(ctx, tx, it.BatchID)
				if err != nil {
					return err
				}
				if b.Quantity != it.Quantity {
					return newValidation("stock from this purchase (%s, batch %s) has already been sold or adjusted; use a stock adjustment instead",
						b.MedicineName, b.BatchNo)
				}
			}
			for _, it := range p.Items {
				after, err := repository.ChangeBatchQuantity(ctx, tx, it.BatchID, -it.Quantity, a.now())
				if err != nil {
					return err
				}
				if err := repository.InsertMovement(ctx, tx, domain.StockMovement{
					BatchID: it.BatchID, MedicineID: it.MedicineID, Kind: domain.MovePurchaseReversal, QuantityDelta: -it.Quantity,
					QuantityAfter: after, RefType: "purchase", RefID: p.ID, Reason: "cancelled: " + reason, UserID: actor.ID,
				}, a.now()); err != nil {
					return err
				}
				if err := repository.SetBatchStatus(ctx, tx, it.BatchID, domain.BatchRecalled, a.now()); err != nil {
					return err
				}
			}
		}
		if err := repository.ChangePurchaseStatus(ctx, tx, purchaseID, p.Status, domain.PurchaseCancelled, a.now()); err != nil {
			return err
		}
		return a.audit(ctx, tx, actor.ID, "purchase.cancelled", "purchase", p.ID, p.PurchaseNumber+" - "+reason)
	})
}

// RecordSupplierPayment records money paid to the supplier against a received purchase.
func (a *App) RecordSupplierPayment(ctx context.Context, token string, purchaseID int64, amount money.Money) error {
	return a.RecordSupplierPaymentDetailed(ctx, token, purchaseID, amount, domain.PayCash, "", "")
}

// RecordSupplierPaymentDetailed records a supplier payment with its method and
// reference, and writes a permanent ledger row.
func (a *App) RecordSupplierPaymentDetailed(ctx context.Context, token string, purchaseID int64, amount money.Money, method domain.PaymentMethod, reference, notes string) error {
	actor, err := a.authorize(ctx, token, domain.PermPurchasesManage)
	if err != nil {
		return err
	}
	if amount <= 0 {
		return newValidation("payment amount must be greater than zero")
	}
	if !method.Valid() {
		return newValidation("choose a valid payment method")
	}
	reference, notes = strings.TrimSpace(reference), strings.TrimSpace(notes)
	return repository.WithTx(ctx, a.db, func(tx repoTx) error {
		p, err := repository.GetPurchase(ctx, tx, purchaseID)
		if err != nil {
			return err
		}
		if p.Status != domain.PurchaseReceived {
			return newValidation("payments can only be recorded for received purchases")
		}
		outstanding := p.Total - p.ReturnedAmount - p.AmountPaid
		if outstanding < 0 {
			outstanding = 0
		}
		paid, err := p.AmountPaid.Add(amount)
		if err != nil || paid > p.Total-p.ReturnedAmount {
			return newValidation("payment would exceed the outstanding balance (%s)", outstanding)
		}
		status := domain.PayPartial
		if paid == p.Total-p.ReturnedAmount {
			status = domain.PayPaid
		}
		if err := repository.UpdatePurchasePayment(ctx, tx, purchaseID, paid, status, a.now()); err != nil {
			return err
		}
		openSessionID, err := repository.OpenCashSessionID(ctx, tx)
		if err != nil {
			return err
		}
		sp := domain.SupplierPayment{
			SupplierID: p.SupplierID, PurchaseID: p.ID, Amount: amount, Kind: "payment",
			Method: method, Reference: reference, Notes: notes, CashSessionID: openSessionID, CreatedBy: actor.ID,
		}
		if err := repository.InsertSupplierPayment(ctx, tx, &sp, a.now()); err != nil {
			return err
		}
		return a.audit(ctx, tx, actor.ID, "purchase.payment", "purchase", purchaseID,
			fmt.Sprintf("%s paid via %s, total paid %s", amount, method, paid))
	})
}

// ListSupplierPayments returns the supplier payment/refund ledger.
func (a *App) ListSupplierPayments(ctx context.Context, token string, f repository.SupplierPaymentFilter) ([]domain.SupplierPayment, error) {
	if _, err := a.authorize(ctx, token, domain.PermPurchasesManage); err != nil {
		return nil, err
	}
	return repository.ListSupplierPayments(ctx, a.db, f)
}

// SupplierBalances returns what is owed to each supplier.
func (a *App) SupplierBalances(ctx context.Context, token string) ([]domain.SupplierBalanceRow, error) {
	if _, err := a.authorize(ctx, token, domain.PermReportsView); err != nil {
		return nil, err
	}
	return repository.SupplierBalances(ctx, a.db)
}

// GetPurchase returns a purchase with its items.
func (a *App) GetPurchase(ctx context.Context, token string, id int64) (domain.Purchase, error) {
	if _, err := a.authorize(ctx, token, domain.PermPurchasesManage); err != nil {
		return domain.Purchase{}, err
	}
	return repository.GetPurchase(ctx, a.db, id)
}

// ListPurchases returns purchase headers, newest first.
func (a *App) ListPurchases(ctx context.Context, token string, f repository.PurchaseFilter) ([]domain.Purchase, error) {
	if _, err := a.authorize(ctx, token, domain.PermPurchasesManage); err != nil {
		return nil, err
	}
	return repository.ListPurchases(ctx, a.db, f)
}
