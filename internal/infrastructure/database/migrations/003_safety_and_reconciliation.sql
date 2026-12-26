-- Pharmacy POS schema, version 3.
--
-- Additive migration for exact per-shift cash drawer reconciliation.
-- Existing records are preserved; pre-v3 cash sessions keep tracks_session_id = 0
-- so their historical summaries continue to work while new sessions track exact
-- cash_session_id references without double-counting same-day expenses or
-- boundary-second transactions.

ALTER TABLE cash_sessions ADD COLUMN tracks_session_id INTEGER NOT NULL DEFAULT 0 CHECK (tracks_session_id IN (0, 1));

ALTER TABLE payments ADD COLUMN cash_session_id INTEGER REFERENCES cash_sessions (id);
ALTER TABLE returns ADD COLUMN cash_session_id INTEGER REFERENCES cash_sessions (id);
ALTER TABLE customer_payments ADD COLUMN cash_session_id INTEGER REFERENCES cash_sessions (id);
ALTER TABLE supplier_payments ADD COLUMN cash_session_id INTEGER REFERENCES cash_sessions (id);
ALTER TABLE expenses ADD COLUMN cash_session_id INTEGER REFERENCES cash_sessions (id);

CREATE INDEX ix_payments_cash_session ON payments (cash_session_id);
CREATE INDEX ix_returns_cash_session ON returns (cash_session_id);
CREATE INDEX ix_customer_payments_cash_session ON customer_payments (cash_session_id);
CREATE INDEX ix_supplier_payments_cash_session ON supplier_payments (cash_session_id);
CREATE INDEX ix_expenses_cash_session ON expenses (cash_session_id);
