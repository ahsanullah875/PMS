package application

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"pharmacy-pos/internal/domain"
	"pharmacy-pos/internal/infrastructure/repository"
	"pharmacy-pos/internal/money"
)

// HoldSale parks the current cart without touching stock. The cart is stored
// as JSON so it can be resumed exactly, even after a restart.
func (a *App) HoldSale(ctx context.Context, token string, lines []CartLine, discount money.Money, customerID int64, notes string) (domain.HeldSale, error) {
	actor, err := a.authorize(ctx, token, domain.PermSalesCreate)
	if err != nil {
		return domain.HeldSale{}, err
	}
	if len(lines) == 0 {
		return domain.HeldSale{}, newValidation("the cart is empty")
	}
	if discount < 0 {
		return domain.HeldSale{}, newValidation("discount cannot be negative")
	}
	notes = strings.TrimSpace(notes)
	if len(notes) > 250 {
		return domain.HeldSale{}, newValidation("notes must be 250 characters or fewer")
	}
	cart := make([]domain.HeldCartLine, 0, len(lines))
	for _, l := range lines {
		if l.MedicineID <= 0 || l.Quantity <= 0 {
			return domain.HeldSale{}, newValidation("cart quantities must be greater than zero")
		}
		cart = append(cart, domain.HeldCartLine{MedicineID: l.MedicineID, Quantity: l.Quantity})
	}
	data, err := json.Marshal(cart)
	if err != nil {
		return domain.HeldSale{}, err
	}
	var out domain.HeldSale
	err = repository.WithTx(ctx, a.db, func(tx repoTx) error {
		if customerID > 0 {
			c, err := repository.GetCustomer(ctx, tx, customerID)
			if err != nil {
				return err
			}
			if !c.Active {
				return newValidation("customer %q is archived", c.Name)
			}
		}
		n, err := repository.NextNumber(ctx, tx, "hold")
		if err != nil {
			return err
		}
		h := domain.HeldSale{
			HoldNumber: fmt.Sprintf("HOLD-%06d", n), CashierID: actor.ID, CustomerID: customerID,
			Cart: cart, CartJSON: string(data), Discount: discount, Notes: notes,
		}
		if err := repository.InsertHeldSale(ctx, tx, &h, a.now()); err != nil {
			return err
		}
		if err := a.audit(ctx, tx, actor.ID, "sale.held", "held_sale", h.ID, h.HoldNumber); err != nil {
			return err
		}
		out = h
		return nil
	})
	return out, err
}

func (a *App) ListHeldSales(ctx context.Context, token string) ([]domain.HeldSale, error) {
	u, err := a.authorize(ctx, token, domain.PermSalesCreate)
	if err != nil {
		return nil, err
	}
	cashierID := u.ID
	if u.Role.Can(domain.PermSalesViewAll) {
		cashierID = 0
	}
	return repository.ListHeldSales(ctx, a.db, cashierID, 200)
}

// ResumeHeldSale loads a parked cart and removes the hold in one transaction,
// so the same cart cannot be resumed twice and sold twice.
func (a *App) ResumeHeldSale(ctx context.Context, token string, id int64) (domain.HeldSale, error) {
	u, err := a.authorize(ctx, token, domain.PermSalesCreate)
	if err != nil {
		return domain.HeldSale{}, err
	}
	var out domain.HeldSale
	err = repository.WithTx(ctx, a.db, func(tx repoTx) error {
		h, err := repository.GetHeldSale(ctx, tx, id)
		if err != nil {
			return err
		}
		if h.CashierID != u.ID && !u.Role.Can(domain.PermSalesViewAll) {
			return domain.ErrForbidden
		}
		if err := json.Unmarshal([]byte(h.CartJSON), &h.Cart); err != nil {
			return fmt.Errorf("parked cart is damaged: %w", err)
		}
		for _, l := range h.Cart {
			if _, err := repository.GetMedicine(ctx, tx, l.MedicineID); err != nil {
				return fmt.Errorf("parked cart references a missing medicine (#%d): %w", l.MedicineID, err)
			}
		}
		if err := repository.DeleteHeldSale(ctx, tx, id); err != nil {
			return err
		}
		if err := a.audit(ctx, tx, u.ID, "sale.resumed", "held_sale", id, h.HoldNumber); err != nil {
			return err
		}
		out = h
		return nil
	})
	return out, err
}

func (a *App) DeleteHeldSale(ctx context.Context, token string, id int64) error {
	u, err := a.authorize(ctx, token, domain.PermSalesCreate)
	if err != nil {
		return err
	}
	return repository.WithTx(ctx, a.db, func(tx repoTx) error {
		h, err := repository.GetHeldSale(ctx, tx, id)
		if err != nil {
			return err
		}
		if h.CashierID != u.ID && !u.Role.Can(domain.PermSalesViewAll) {
			return domain.ErrForbidden
		}
		if err := repository.DeleteHeldSale(ctx, tx, id); err != nil {
			return err
		}
		return a.audit(ctx, tx, u.ID, "sale.hold_deleted", "held_sale", id, h.HoldNumber)
	})
}
