package application

import (
	"context"
	"errors"
	"strings"

	"pharmacy-pos/internal/domain"
	"pharmacy-pos/internal/infrastructure/repository"
	"pharmacy-pos/internal/money"
)

// OpenCashSession starts a drawer shift. Only one shift may be open at a time.
func (a *App) OpenCashSession(ctx context.Context, token string, openingCash money.Money, notes string) (domain.CashSession, error) {
	actor, err := a.authorize(ctx, token, domain.PermCashManage)
	if err != nil {
		return domain.CashSession{}, err
	}
	if openingCash < 0 {
		return domain.CashSession{}, newValidation("opening cash cannot be negative")
	}
	notes = strings.TrimSpace(notes)
	var out domain.CashSession
	err = repository.WithTx(ctx, a.db, func(tx repoTx) error {
		if _, err := repository.GetOpenCashSession(ctx, tx); err == nil {
			return newValidation("a cash drawer session is already open; close it first")
		} else if !errors.Is(err, domain.ErrNotFound) {
			return err
		}
		s := domain.CashSession{OpeningCash: openingCash, OpenedBy: actor.ID, Notes: notes}
		if err := repository.InsertCashSession(ctx, tx, &s, a.now()); err != nil {
			return err
		}
		if err := a.audit(ctx, tx, actor.ID, "cash.opened", "cash_session", s.ID, "opening "+openingCash.String()); err != nil {
			return err
		}
		out = s
		return nil
	})
	return out, err
}

// CurrentCashSession returns the open drawer, if any. The bool is false when
// no session is open (this is not an error).
func (a *App) CurrentCashSession(ctx context.Context, token string) (domain.CashSession, bool, error) {
	if _, err := a.authorize(ctx, token, domain.PermCashManage); err != nil {
		return domain.CashSession{}, false, err
	}
	s, err := repository.GetOpenCashSession(ctx, a.db)
	if errors.Is(err, domain.ErrNotFound) {
		return domain.CashSession{}, false, nil
	}
	return s, err == nil, err
}

func (a *App) ListCashSessions(ctx context.Context, token string) ([]domain.CashSession, error) {
	if _, err := a.authorize(ctx, token, domain.PermCashManage); err != nil {
		return nil, err
	}
	return repository.ListCashSessions(ctx, a.db, 100)
}

// CashSummaryForSession explains the expected drawer total for a session.
func (a *App) CashSummaryForSession(ctx context.Context, token string, id int64) (domain.CashSummary, error) {
	if _, err := a.authorize(ctx, token, domain.PermCashManage); err != nil {
		return domain.CashSummary{}, err
	}
	s, err := repository.GetCashSession(ctx, a.db, id)
	if err != nil {
		return domain.CashSummary{}, err
	}
	end := a.now()
	if !s.ClosedAt.IsZero() {
		end = s.ClosedAt
	}
	fromDate := s.OpenedAt.In(a.opts.Location).Format(domain.DateLayout)
	toDate := end.In(a.opts.Location).Format(domain.DateLayout)
	summary, err := repository.CashSummaryForSessionID(ctx, a.db, s, end, fromDate, toDate)
	summary.OpeningCash = s.OpeningCash
	summary.ExpectedCash += s.OpeningCash
	return summary, err
}

// CloseCashSession counts the drawer, compares it with the expected amount and
// stores the difference. A non-zero difference is a warning sign, not an error:
// the manager still needs to close the shift and record it.
func (a *App) CloseCashSession(ctx context.Context, token string, closingCash money.Money, notes string) (domain.CashSession, error) {
	actor, err := a.authorize(ctx, token, domain.PermCashManage)
	if err != nil {
		return domain.CashSession{}, err
	}
	if closingCash < 0 {
		return domain.CashSession{}, newValidation("closing cash cannot be negative")
	}
	notes = strings.TrimSpace(notes)
	var out domain.CashSession
	err = repository.WithTx(ctx, a.db, func(tx repoTx) error {
		s, err := repository.GetOpenCashSession(ctx, tx)
		if err != nil {
			if errors.Is(err, domain.ErrNotFound) {
				return newValidation("there is no open cash drawer session")
			}
			return err
		}
		now := a.now()
		fromDate := s.OpenedAt.In(a.opts.Location).Format(domain.DateLayout)
		toDate := now.In(a.opts.Location).Format(domain.DateLayout)
		summary, err := repository.CashSummaryForSessionID(ctx, tx, s, now, fromDate, toDate)
		if err != nil {
			return err
		}
		expected := s.OpeningCash + summary.ExpectedCash
		difference := closingCash - expected
		if err := repository.CloseCashSession(ctx, tx, s.ID, closingCash, expected, difference, notes, actor.ID, now); err != nil {
			return err
		}
		if err := a.audit(ctx, tx, actor.ID, "cash.closed", "cash_session", s.ID,
			"expected "+expected.String()+", counted "+closingCash.String()+", difference "+difference.String()); err != nil {
			return err
		}
		out, err = repository.GetCashSession(ctx, tx, s.ID)
		return err
	})
	return out, err
}

func (a *App) AddCashAdjustment(ctx context.Context, token string, amount money.Money, reason string) (domain.CashAdjustment, error) {
	actor, err := a.authorize(ctx, token, domain.PermCashManage)
	if err != nil {
		return domain.CashAdjustment{}, err
	}
	if amount == 0 {
		return domain.CashAdjustment{}, newValidation("adjustment amount cannot be zero")
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return domain.CashAdjustment{}, newValidation("a reason is required")
	}
	var out domain.CashAdjustment
	err = repository.WithTx(ctx, a.db, func(tx repoTx) error {
		s, err := repository.GetOpenCashSession(ctx, tx)
		if err != nil {
			if errors.Is(err, domain.ErrNotFound) {
				return newValidation("open a cash drawer session first")
			}
			return err
		}
		adj := domain.CashAdjustment{SessionID: s.ID, Amount: amount, Reason: reason, CreatedBy: actor.ID}
		if err := repository.InsertCashAdjustment(ctx, tx, &adj, a.now()); err != nil {
			return err
		}
		if err := a.audit(ctx, tx, actor.ID, "cash.adjustment", "cash_session", s.ID,
			amount.String()+" - "+reason); err != nil {
			return err
		}
		out = adj
		return nil
	})
	return out, err
}

func (a *App) ListCashAdjustments(ctx context.Context, token string, sessionID int64) ([]domain.CashAdjustment, error) {
	if _, err := a.authorize(ctx, token, domain.PermCashManage); err != nil {
		return nil, err
	}
	return repository.ListCashAdjustments(ctx, a.db, sessionID)
}
