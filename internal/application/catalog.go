package application

import (
	"context"
	"database/sql"
	"errors"

	"pharmacy-pos/internal/domain"
	"pharmacy-pos/internal/infrastructure/repository"
	"pharmacy-pos/internal/money"
)

// repoTx is the transaction type handed to repository functions.
type repoTx = *sql.Tx

// ---- medicines -------------------------------------------------------------

// CreateMedicine validates and saves a new medicine.
func (a *App) CreateMedicine(ctx context.Context, token string, m domain.Medicine) (domain.Medicine, error) {
	actor, err := a.authorize(ctx, token, domain.PermMedicinesManage)
	if err != nil {
		return domain.Medicine{}, err
	}
	m.Normalize()
	m.Active = true
	if err := m.Validate(); err != nil {
		return domain.Medicine{}, err
	}
	err = repository.WithTx(ctx, a.db, func(tx repoTx) error {
		if err := a.checkBarcodeFree(ctx, tx, m.Barcode, 0); err != nil {
			return err
		}
		if err := repository.InsertMedicine(ctx, tx, &m, a.now()); err != nil {
			return err
		}
		return a.audit(ctx, tx, actor.ID, "medicine.created", "medicine", m.ID, m.Name)
	})
	return m, err
}

// checkBarcodeFree gives a friendly message before the database's unique
// index (the real safety net) would reject the barcode.
func (a *App) checkBarcodeFree(ctx context.Context, q repository.DBTX, barcode string, selfID int64) error {
	if barcode == "" {
		return nil
	}
	other, err := repository.GetActiveMedicineByBarcode(ctx, q, barcode)
	if errors.Is(err, domain.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if other.ID != selfID {
		return newValidation("barcode %q is already used by the active medicine %q", barcode, other.Name)
	}
	return nil
}

// UpdateMedicine edits an existing medicine. Its history is unaffected.
func (a *App) UpdateMedicine(ctx context.Context, token string, m domain.Medicine) error {
	actor, err := a.authorize(ctx, token, domain.PermMedicinesManage)
	if err != nil {
		return err
	}
	m.Normalize()
	if err := m.Validate(); err != nil {
		return err
	}
	return repository.WithTx(ctx, a.db, func(tx repoTx) error {
		cur, err := repository.GetMedicine(ctx, tx, m.ID)
		if err != nil {
			return err
		}
		if cur.Active {
			if err := a.checkBarcodeFree(ctx, tx, m.Barcode, m.ID); err != nil {
				return err
			}
		}
		if err := repository.UpdateMedicine(ctx, tx, m, a.now()); err != nil {
			return err
		}
		return a.audit(ctx, tx, actor.ID, "medicine.updated", "medicine", m.ID, m.Name)
	})
}

// ArchiveMedicine hides a medicine from selling and searching. The row is
// kept so old sales, purchases and stock movements still make sense.
func (a *App) ArchiveMedicine(ctx context.Context, token string, id int64) error {
	return a.setMedicineActive(ctx, token, id, false)
}

// RestoreMedicine makes an archived medicine active again.
func (a *App) RestoreMedicine(ctx context.Context, token string, id int64) error {
	return a.setMedicineActive(ctx, token, id, true)
}

func (a *App) setMedicineActive(ctx context.Context, token string, id int64, active bool) error {
	actor, err := a.authorize(ctx, token, domain.PermMedicinesManage)
	if err != nil {
		return err
	}
	return repository.WithTx(ctx, a.db, func(tx repoTx) error {
		m, err := repository.GetMedicine(ctx, tx, id)
		if err != nil {
			return err
		}
		if active {
			if err := a.checkBarcodeFree(ctx, tx, m.Barcode, id); err != nil {
				return err
			}
		}
		if err := repository.SetMedicineActive(ctx, tx, id, active, a.now()); err != nil {
			return err
		}
		action := "medicine.archived"
		if active {
			action = "medicine.restored"
		}
		return a.audit(ctx, tx, actor.ID, action, "medicine", id, m.Name)
	})
}

// GetMedicine returns one medicine.
func (a *App) GetMedicine(ctx context.Context, token string, id int64) (domain.Medicine, error) {
	if _, err := a.authorize(ctx, token, domain.PermMedicinesView); err != nil {
		return domain.Medicine{}, err
	}
	return repository.GetMedicine(ctx, a.db, id)
}

// ListMedicines searches by name, generic name, brand or barcode and includes
// current stock figures.
func (a *App) ListMedicines(ctx context.Context, token, search string, includeArchived bool) ([]repository.MedicineStock, error) {
	if _, err := a.authorize(ctx, token, domain.PermMedicinesView); err != nil {
		return nil, err
	}
	return repository.ListMedicines(ctx, a.db, repository.MedicineFilter{Search: search, IncludeArchived: includeArchived}, a.today())
}

// POSSearchResult pairs a medicine with its current sellable quantity and
// FEFO unit selling price for fast till search without N+1 queries.
type POSSearchResult struct {
	Medicine    domain.Medicine
	SellableQty int64
	HasPrice    bool
	UnitPrice   money.Money
}

// SearchMedicinesForPOS returns active medicines matching search along with
// their sellable stock and next FEFO selling price in two queries total.
func (a *App) SearchMedicinesForPOS(ctx context.Context, token, search string, limit int) ([]POSSearchResult, error) {
	if _, err := a.authorize(ctx, token, domain.PermMedicinesView); err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 40
	}
	today := a.today()
	list, err := repository.ListMedicines(ctx, a.db, repository.MedicineFilter{Search: search, Limit: limit}, today)
	if err != nil {
		return nil, err
	}
	ids := make([]int64, len(list))
	for i, m := range list {
		ids[i] = m.ID
	}
	prices, err := repository.FirstSellablePrices(ctx, a.db, ids, today)
	if err != nil {
		return nil, err
	}
	out := make([]POSSearchResult, len(list))
	for i, m := range list {
		p, ok := prices[m.ID]
		out[i] = POSSearchResult{
			Medicine:    m.Medicine,
			SellableQty: m.SellableQty,
			HasPrice:    ok,
			UnitPrice:   p,
		}
	}
	return out, nil
}

// FindByBarcode is used when a scanner types a barcode at the till.
func (a *App) FindByBarcode(ctx context.Context, token, barcode string) (domain.Medicine, error) {
	if _, err := a.authorize(ctx, token, domain.PermMedicinesView); err != nil {
		return domain.Medicine{}, err
	}
	return repository.GetActiveMedicineByBarcode(ctx, a.db, barcode)
}

// ---- suppliers -------------------------------------------------------------

func (a *App) CreateSupplier(ctx context.Context, token string, s domain.Supplier) (domain.Supplier, error) {
	actor, err := a.authorize(ctx, token, domain.PermSuppliersManage)
	if err != nil {
		return domain.Supplier{}, err
	}
	s.Normalize()
	s.Active = true
	if err := s.Validate(); err != nil {
		return domain.Supplier{}, err
	}
	err = repository.WithTx(ctx, a.db, func(tx repoTx) error {
		if err := repository.InsertSupplier(ctx, tx, &s, a.now()); err != nil {
			return err
		}
		return a.audit(ctx, tx, actor.ID, "supplier.created", "supplier", s.ID, s.Name)
	})
	return s, err
}

func (a *App) UpdateSupplier(ctx context.Context, token string, s domain.Supplier) error {
	actor, err := a.authorize(ctx, token, domain.PermSuppliersManage)
	if err != nil {
		return err
	}
	s.Normalize()
	if err := s.Validate(); err != nil {
		return err
	}
	return repository.WithTx(ctx, a.db, func(tx repoTx) error {
		if err := repository.UpdateSupplier(ctx, tx, s, a.now()); err != nil {
			return err
		}
		return a.audit(ctx, tx, actor.ID, "supplier.updated", "supplier", s.ID, s.Name)
	})
}

// ArchiveSupplier hides a supplier; suppliers used by purchases are never deleted.
func (a *App) ArchiveSupplier(ctx context.Context, token string, id int64) error {
	return a.setSupplierActive(ctx, token, id, false)
}

func (a *App) RestoreSupplier(ctx context.Context, token string, id int64) error {
	return a.setSupplierActive(ctx, token, id, true)
}

func (a *App) setSupplierActive(ctx context.Context, token string, id int64, active bool) error {
	actor, err := a.authorize(ctx, token, domain.PermSuppliersManage)
	if err != nil {
		return err
	}
	return repository.WithTx(ctx, a.db, func(tx repoTx) error {
		s, err := repository.GetSupplier(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := repository.SetSupplierActive(ctx, tx, id, active, a.now()); err != nil {
			return err
		}
		action := "supplier.archived"
		if active {
			action = "supplier.restored"
		}
		return a.audit(ctx, tx, actor.ID, action, "supplier", id, s.Name)
	})
}

func (a *App) GetSupplier(ctx context.Context, token string, id int64) (domain.Supplier, error) {
	if _, err := a.authorize(ctx, token, domain.PermSuppliersManage); err != nil {
		return domain.Supplier{}, err
	}
	return repository.GetSupplier(ctx, a.db, id)
}

func (a *App) ListSuppliers(ctx context.Context, token, search string, includeArchived bool) ([]domain.Supplier, error) {
	if _, err := a.authorize(ctx, token, domain.PermSuppliersManage); err != nil {
		return nil, err
	}
	return repository.ListSuppliers(ctx, a.db, search, includeArchived)
}

// SupplierPurchases is the purchase history of one supplier.
func (a *App) SupplierPurchases(ctx context.Context, token string, supplierID int64) ([]domain.Purchase, error) {
	if _, err := a.authorize(ctx, token, domain.PermSuppliersManage); err != nil {
		return nil, err
	}
	return repository.ListPurchases(ctx, a.db, repository.PurchaseFilter{SupplierID: supplierID})
}
