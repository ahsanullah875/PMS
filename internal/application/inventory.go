package application

import (
	"context"
	"fmt"
	"strings"

	"pharmacy-pos/internal/domain"
	"pharmacy-pos/internal/infrastructure/repository"
	"pharmacy-pos/internal/money"
)

// ListBatches lists stock batches. Filters mirror the inventory screen.
func (a *App) ListBatches(ctx context.Context, token string, f repository.BatchFilter) ([]domain.Batch, error) {
	if _, err := a.authorize(ctx, token, domain.PermInventoryView); err != nil {
		return nil, err
	}
	f.Today = a.today()
	return repository.ListBatches(ctx, a.db, f)
}

// AdjustStock changes a batch's quantity by `delta` for a recorded reason
// (damage, count correction...). It cannot take stock below zero, and the
// movement and audit record are committed with the change.
func (a *App) AdjustStock(ctx context.Context, token string, batchID, delta int64, reason string) error {
	actor, err := a.authorize(ctx, token, domain.PermInventoryManage)
	if err != nil {
		return err
	}
	reason = strings.TrimSpace(reason)
	if delta == 0 {
		return newValidation("adjustment cannot be zero")
	}
	if reason == "" {
		return newValidation("a reason is required for every stock adjustment")
	}
	if delta > 10_000_000 || delta < -10_000_000 {
		return newValidation("adjustment is unreasonably large")
	}
	return repository.WithTx(ctx, a.db, func(tx repoTx) error {
		b, err := repository.GetBatch(ctx, tx, batchID)
		if err != nil {
			return err
		}
		after, err := repository.ChangeBatchQuantity(ctx, tx, batchID, delta, a.now())
		if err != nil {
			return err
		}
		if err := repository.InsertMovement(ctx, tx, domain.StockMovement{
			BatchID: batchID, MedicineID: b.MedicineID, Kind: domain.MoveAdjustment, QuantityDelta: delta,
			QuantityAfter: after, RefType: "adjustment", Reason: reason, UserID: actor.ID,
		}, a.now()); err != nil {
			return err
		}
		return a.audit(ctx, tx, actor.ID, "stock.adjusted", "batch", batchID,
			fmt.Sprintf("%s batch %s: %+d (now %d) - %s", b.MedicineName, b.BatchNo, delta, after, reason))
	})
}

// RecallBatch marks a batch recalled so it can never be sold. Stock stays on
// the books (it still physically exists) until adjusted or returned.
func (a *App) RecallBatch(ctx context.Context, token string, batchID int64, reason string) error {
	actor, err := a.authorize(ctx, token, domain.PermInventoryManage)
	if err != nil {
		return err
	}
	if strings.TrimSpace(reason) == "" {
		return newValidation("a reason is required to recall a batch")
	}
	return repository.WithTx(ctx, a.db, func(tx repoTx) error {
		b, err := repository.GetBatch(ctx, tx, batchID)
		if err != nil {
			return err
		}
		if err := repository.SetBatchStatus(ctx, tx, batchID, domain.BatchRecalled, a.now()); err != nil {
			return err
		}
		return a.audit(ctx, tx, actor.ID, "batch.recalled", "batch", batchID,
			fmt.Sprintf("%s batch %s - %s", b.MedicineName, b.BatchNo, strings.TrimSpace(reason)))
	})
}

// ApproveRestock releases a quarantined batch (for example returned stock
// that has been inspected) for sale. Expired and recalled batches are refused.
func (a *App) ApproveRestock(ctx context.Context, token string, batchID int64, inspectionNote string) error {
	actor, err := a.authorize(ctx, token, domain.PermInventoryManage)
	if err != nil {
		return err
	}
	if strings.TrimSpace(inspectionNote) == "" {
		return newValidation("record the inspection result before releasing quarantined stock")
	}
	return repository.WithTx(ctx, a.db, func(tx repoTx) error {
		b, err := repository.GetBatch(ctx, tx, batchID)
		if err != nil {
			return err
		}
		if b.Status != domain.BatchQuarantine {
			return newValidation("only quarantined batches can be released for sale")
		}
		if b.IsExpired(a.today()) {
			return newValidation("this batch has expired and cannot be restocked")
		}
		if err := repository.SetBatchStatus(ctx, tx, batchID, domain.BatchAvailable, a.now()); err != nil {
			return err
		}
		return a.audit(ctx, tx, actor.ID, "batch.restock_approved", "batch", batchID,
			fmt.Sprintf("%s batch %s x%d released - %s", b.MedicineName, b.BatchNo, b.Quantity, strings.TrimSpace(inspectionNote)))
	})
}

// SetBatchPrice changes the selling price of one batch (future sales only).
func (a *App) SetBatchPrice(ctx context.Context, token string, batchID int64, price money.Money) error {
	actor, err := a.authorize(ctx, token, domain.PermInventoryManage)
	if err != nil {
		return err
	}
	if price < 0 || price > money.Max {
		return newValidation("price is not valid")
	}
	return repository.WithTx(ctx, a.db, func(tx repoTx) error {
		b, err := repository.GetBatch(ctx, tx, batchID)
		if err != nil {
			return err
		}
		if err := repository.SetBatchPrice(ctx, tx, batchID, price, a.now()); err != nil {
			return err
		}
		return a.audit(ctx, tx, actor.ID, "batch.price_changed", "batch", batchID,
			fmt.Sprintf("%s batch %s: %s -> %s", b.MedicineName, b.BatchNo, b.UnitPrice, price))
	})
}
