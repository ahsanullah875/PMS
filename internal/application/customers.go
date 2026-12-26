package application

import (
	"context"
	"errors"
	"strings"

	"pharmacy-pos/internal/domain"
	"pharmacy-pos/internal/infrastructure/repository"
	"pharmacy-pos/internal/money"
)

// CreateCustomer adds a customer account.
func (a *App) CreateCustomer(ctx context.Context, token string, c domain.Customer) (domain.Customer, error) {
	actor, err := a.authorize(ctx, token, domain.PermCustomersManage)
	if err != nil {
		return domain.Customer{}, err
	}
	c.Normalize()
	c.Active = true
	if err := c.Validate(); err != nil {
		return domain.Customer{}, err
	}
	err = repository.WithTx(ctx, a.db, func(tx repoTx) error {
		if err := repository.InsertCustomer(ctx, tx, &c, a.now()); err != nil {
			return err
		}
		return a.audit(ctx, tx, actor.ID, "customer.created", "customer", c.ID, c.Name)
	})
	return c, err
}

// UpdateCustomer changes a customer's details, credit limit or active flag.
func (a *App) UpdateCustomer(ctx context.Context, token string, c domain.Customer) (domain.Customer, error) {
	actor, err := a.authorize(ctx, token, domain.PermCustomersManage)
	if err != nil {
		return domain.Customer{}, err
	}
	c.Normalize()
	if err := c.Validate(); err != nil {
		return domain.Customer{}, err
	}
	err = repository.WithTx(ctx, a.db, func(tx repoTx) error {
		cur, err := repository.GetCustomer(ctx, tx, c.ID)
		if err != nil {
			return err
		}
		if cur.Active && !c.Active {
			outstanding, err := repository.CustomerOutstanding(ctx, tx, c.ID)
			if err != nil {
				return err
			}
			if outstanding > 0 {
				return newValidation("customer %q still owes %s; settle the balance before archiving", cur.Name, outstanding)
			}
		}
		if c.CreditLimit > 0 {
			outstanding, err := repository.CustomerOutstanding(ctx, tx, c.ID)
			if err != nil {
				return err
			}
			if outstanding > c.CreditLimit {
				return newValidation("the new credit limit (%s) is below the customer's outstanding balance (%s)", c.CreditLimit, outstanding)
			}
		}
		if err := repository.UpdateCustomer(ctx, tx, c, a.now()); err != nil {
			return err
		}
		return a.audit(ctx, tx, actor.ID, "customer.updated", "customer", c.ID, c.Name)
	})
	if err != nil {
		return domain.Customer{}, err
	}
	return repository.GetCustomer(ctx, a.db, c.ID)
}

// ArchiveCustomer deactivates an account without deleting its history. It
// refuses while money is still owed so the debt cannot disappear from view.
func (a *App) ArchiveCustomer(ctx context.Context, token string, id int64) error {
	actor, err := a.authorize(ctx, token, domain.PermCustomersManage)
	if err != nil {
		return err
	}
	return repository.WithTx(ctx, a.db, func(tx repoTx) error {
		c, err := repository.GetCustomer(ctx, tx, id)
		if err != nil {
			return err
		}
		outstanding, err := repository.CustomerOutstanding(ctx, tx, id)
		if err != nil {
			return err
		}
		if outstanding > 0 {
			return newValidation("customer %q still owes %s; settle the balance before archiving", c.Name, outstanding)
		}
		c.Active = false
		if err := repository.UpdateCustomer(ctx, tx, c, a.now()); err != nil {
			return err
		}
		return a.audit(ctx, tx, actor.ID, "customer.archived", "customer", c.ID, c.Name)
	})
}

func (a *App) ListCustomers(ctx context.Context, token, search string, includeInactive bool) ([]domain.Customer, error) {
	if _, err := a.authorize(ctx, token, domain.PermCustomersView); err != nil {
		return nil, err
	}
	return repository.ListCustomers(ctx, a.db, search, includeInactive)
}

func (a *App) GetCustomer(ctx context.Context, token string, id int64) (domain.Customer, error) {
	if _, err := a.authorize(ctx, token, domain.PermCustomersView); err != nil {
		return domain.Customer{}, err
	}
	return repository.GetCustomer(ctx, a.db, id)
}

// CustomerStatement returns the account history used by the customer screen.
func (a *App) CustomerStatement(ctx context.Context, token string, id int64) (domain.CustomerStatement, error) {
	if _, err := a.authorize(ctx, token, domain.PermCustomersView); err != nil {
		return domain.CustomerStatement{}, err
	}
	c, err := repository.GetCustomer(ctx, a.db, id)
	if err != nil {
		return domain.CustomerStatement{}, err
	}
	sales, err := repository.CustomerSales(ctx, a.db, id, 500)
	if err != nil {
		return domain.CustomerStatement{}, err
	}
	payments, err := repository.ListCustomerPayments(ctx, a.db, id, 500)
	if err != nil {
		return domain.CustomerStatement{}, err
	}
	return domain.CustomerStatement{Customer: c, Sales: sales, Payments: payments}, nil
}

// RecordCustomerPayment receives money against an account and allocates it to
// the oldest unpaid sales first. Overpayment is refused because this version
// does not keep store credit.
func (a *App) RecordCustomerPayment(ctx context.Context, token string, customerID int64, amount money.Money, method domain.PaymentMethod, reference, notes string) (domain.CustomerPayment, error) {
	actor, err := a.authorize(ctx, token, domain.PermCustomerPayments)
	if err != nil {
		return domain.CustomerPayment{}, err
	}
	if amount <= 0 {
		return domain.CustomerPayment{}, newValidation("payment amount must be greater than zero")
	}
	if !method.Valid() {
		return domain.CustomerPayment{}, newValidation("choose a valid payment method")
	}
	reference, notes = strings.TrimSpace(reference), strings.TrimSpace(notes)
	if len(reference) > 80 {
		return domain.CustomerPayment{}, newValidation("reference must be 80 characters or fewer")
	}
	var out domain.CustomerPayment
	err = repository.WithTx(ctx, a.db, func(tx repoTx) error {
		c, err := repository.GetCustomer(ctx, tx, customerID)
		if err != nil {
			return err
		}
		if !c.Active {
			return newValidation("customer %q is archived", c.Name)
		}
		outstanding, err := repository.CustomerOutstanding(ctx, tx, customerID)
		if err != nil {
			return err
		}
		if amount > outstanding {
			return newValidation("payment (%s) is more than the outstanding balance (%s); store credit is not supported", amount, outstanding)
		}
		openSessionID, err := repository.OpenCashSessionID(ctx, tx)
		if err != nil {
			return err
		}
		p := domain.CustomerPayment{CustomerID: customerID, Amount: amount, Method: method, Reference: reference, Notes: notes, CashSessionID: openSessionID, CreatedBy: actor.ID}
		if err := repository.InsertCustomerPayment(ctx, tx, &p, a.now()); err != nil {
			return err
		}
		sales, err := repository.ListOutstandingSales(ctx, tx, customerID)
		if err != nil {
			return err
		}
		remaining := amount
		for _, s := range sales {
			if remaining == 0 {
				break
			}
			take := s.DueAmount
			if take > remaining {
				take = remaining
			}
			newDue := s.DueAmount - take
			newPaid := s.AmountPaid + take
			status := domain.SalePartial
			if newDue == 0 {
				status = domain.SalePaid
			}
			if err := repository.UpdateSalePayment(ctx, tx, s.ID, newPaid, newDue, status); err != nil {
				return err
			}
			if err := repository.InsertCustomerAllocation(ctx, tx, p.ID, s.ID, take); err != nil {
				return err
			}
			remaining -= take
		}
		if remaining != 0 {
			return errors.New("could not allocate the whole payment; please retry")
		}
		if err := a.audit(ctx, tx, actor.ID, "customer.payment", "customer", customerID,
			amount.String()+" via "+string(method)+" - "+c.Name); err != nil {
			return err
		}
		out = p
		return nil
	})
	return out, err
}
