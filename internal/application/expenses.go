package application

import (
	"context"
	"fmt"

	"pharmacy-pos/internal/domain"
	"pharmacy-pos/internal/infrastructure/repository"
)

func (a *App) CreateExpense(ctx context.Context, token string, e domain.Expense) (domain.Expense, error) {
	actor, err := a.authorize(ctx, token, domain.PermExpensesManage)
	if err != nil {
		return domain.Expense{}, err
	}
	e.Normalize()
	e.ExpenseDate = domain.Date(e.ExpenseDate)
	if err := e.Validate(); err != nil {
		return domain.Expense{}, err
	}
	e.CreatedBy = actor.ID
	err = repository.WithTx(ctx, a.db, func(tx repoTx) error {
		e.CashSessionID = 0
		if e.PaymentMethod == domain.PayCash && e.ExpenseDate.Equal(a.today()) {
			sid, err := repository.OpenCashSessionID(ctx, tx)
			if err != nil {
				return err
			}
			e.CashSessionID = sid
		}
		if err := repository.InsertExpense(ctx, tx, &e, a.now()); err != nil {
			return err
		}
		return a.audit(ctx, tx, actor.ID, "expense.created", "expense", e.ID,
			fmt.Sprintf("%s %s via %s", e.Category, e.Amount, e.PaymentMethod))
	})
	return e, err
}

func (a *App) UpdateExpense(ctx context.Context, token string, e domain.Expense) (domain.Expense, error) {
	actor, err := a.authorize(ctx, token, domain.PermExpensesManage)
	if err != nil {
		return domain.Expense{}, err
	}
	e.Normalize()
	e.ExpenseDate = domain.Date(e.ExpenseDate)
	if err := e.Validate(); err != nil {
		return domain.Expense{}, err
	}
	err = repository.WithTx(ctx, a.db, func(tx repoTx) error {
		cur, err := repository.GetExpense(ctx, tx, e.ID)
		if err != nil {
			return err
		}
		if cur.CashSessionID > 0 {
			sess, err := repository.GetCashSession(ctx, tx, cur.CashSessionID)
			if err != nil {
				return err
			}
			if !sess.ClosedAt.IsZero() {
				return newValidation("cash expenses recorded in a closed cash drawer shift cannot be edited")
			}
		}
		if e.PaymentMethod == domain.PayCash && e.ExpenseDate.Equal(a.today()) {
			if cur.CashSessionID > 0 {
				e.CashSessionID = cur.CashSessionID
			} else {
				sid, err := repository.OpenCashSessionID(ctx, tx)
				if err != nil {
					return err
				}
				e.CashSessionID = sid
			}
		} else {
			e.CashSessionID = 0
		}
		if err := repository.UpdateExpense(ctx, tx, e, a.now()); err != nil {
			return err
		}
		return a.audit(ctx, tx, actor.ID, "expense.updated", "expense", e.ID,
			fmt.Sprintf("%s %s (%s) -> %s %s (%s)", cur.Category, cur.Amount, cur.PaymentMethod, e.Category, e.Amount, e.PaymentMethod))
	})
	if err != nil {
		return domain.Expense{}, err
	}
	return repository.GetExpense(ctx, a.db, e.ID)
}

func (a *App) DeleteExpense(ctx context.Context, token string, id int64) error {
	actor, err := a.authorize(ctx, token, domain.PermExpensesManage)
	if err != nil {
		return err
	}
	return repository.WithTx(ctx, a.db, func(tx repoTx) error {
		e, err := repository.GetExpense(ctx, tx, id)
		if err != nil {
			return err
		}
		if e.CashSessionID > 0 {
			sess, err := repository.GetCashSession(ctx, tx, e.CashSessionID)
			if err != nil {
				return err
			}
			if !sess.ClosedAt.IsZero() {
				return newValidation("cash expenses recorded in a closed cash drawer shift cannot be deleted")
			}
		}
		if err := repository.DeleteExpense(ctx, tx, id); err != nil {
			return err
		}
		return a.audit(ctx, tx, actor.ID, "expense.deleted", "expense", id,
			fmt.Sprintf("%s %s via %s (%s)", e.Category, e.Amount, e.PaymentMethod, e.ExpenseDate.Format(domain.DateLayout)))
	})
}

func (a *App) ListExpenses(ctx context.Context, token string, f repository.ExpenseFilter) ([]domain.Expense, error) {
	if _, err := a.authorize(ctx, token, domain.PermExpensesManage); err != nil {
		return nil, err
	}
	return repository.ListExpenses(ctx, a.db, f)
}
