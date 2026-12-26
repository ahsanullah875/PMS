-- Pharmacy POS schema, version 2.
--
-- This migration is ADDITIVE. Every existing sale, purchase, stock row and
-- audit record is preserved. Money columns are integer paisa, dates are
-- YYYY-MM-DD and timestamps are ISO-8601 UTC, exactly as in version 1.
--
-- The application treats this file as part of a single transaction; if any
-- statement fails, SQLite rolls the whole migration back.

-- ---------------------------------------------------------------------------
-- Staff roles
-- ---------------------------------------------------------------------------
-- Version 1 constrained users.role to admin/cashier. Rebuilding the users
-- table would mean rebuilding every foreign key that points at it, so the
-- effective role is stored separately. The legacy column keeps a value its
-- old CHECK constraint accepts; the repository reads job_role first.
ALTER TABLE users ADD COLUMN job_role TEXT NOT NULL DEFAULT '';
UPDATE users SET job_role = role WHERE job_role = '';

-- ---------------------------------------------------------------------------
-- Customers and credit accounts
-- ---------------------------------------------------------------------------
CREATE TABLE customers (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    name         TEXT    NOT NULL CHECK (length(trim(name)) > 0),
    phone        TEXT    NOT NULL DEFAULT '',
    address      TEXT    NOT NULL DEFAULT '',
    notes        TEXT    NOT NULL DEFAULT '',
    credit_limit INTEGER NOT NULL DEFAULT 0 CHECK (credit_limit >= 0),
    active       INTEGER NOT NULL DEFAULT 1 CHECK (active IN (0, 1)),
    created_at   TEXT    NOT NULL,
    updated_at   TEXT    NOT NULL
);
CREATE INDEX ix_customers_name ON customers (name COLLATE NOCASE);
CREATE INDEX ix_customers_phone ON customers (phone);

-- A sale may be linked to a customer. amount_paid/due_amount make partial
-- payment and credit sales explicit; older rows are marked fully paid.
ALTER TABLE sales ADD COLUMN customer_id INTEGER REFERENCES customers (id);
ALTER TABLE sales ADD COLUMN amount_paid INTEGER NOT NULL DEFAULT 0 CHECK (amount_paid >= 0);
ALTER TABLE sales ADD COLUMN due_amount INTEGER NOT NULL DEFAULT 0 CHECK (due_amount >= 0);
ALTER TABLE sales ADD COLUMN payment_status TEXT NOT NULL DEFAULT 'paid'
    CHECK (payment_status IN ('paid', 'partial', 'due', 'refunded'));
UPDATE sales SET amount_paid = total, due_amount = 0, payment_status = 'paid';
CREATE INDEX ix_sales_customer_created ON sales (customer_id, created_at);
CREATE INDEX ix_sales_payment_status ON sales (payment_status);

-- Rebuild payments so a sale can be settled by more than one method. The old
-- one-row-per-sale table is copied across unchanged. 'credit' is only used as
-- a label when a customer account is charged; no online payment is processed.
CREATE TABLE payments_new (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    sale_id      INTEGER NOT NULL REFERENCES sales (id),
    method       TEXT    NOT NULL CHECK (method IN ('cash', 'card', 'mobile_wallet', 'other', 'credit')),
    amount       INTEGER NOT NULL CHECK (amount >= 0),
    tendered     INTEGER NOT NULL DEFAULT 0 CHECK (tendered >= 0),
    change_given INTEGER NOT NULL DEFAULT 0 CHECK (change_given >= 0),
    reference    TEXT    NOT NULL DEFAULT '',
    notes        TEXT    NOT NULL DEFAULT '',
    created_at   TEXT    NOT NULL
);
INSERT INTO payments_new (id, sale_id, method, amount, tendered, change_given, created_at)
SELECT id, sale_id, method, amount, tendered, change_given, created_at FROM payments;
DROP TABLE payments;
ALTER TABLE payments_new RENAME TO payments;
CREATE INDEX ix_payments_sale ON payments (sale_id);
CREATE INDEX ix_payments_method_created ON payments (method, created_at);

CREATE TABLE customer_payments (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    customer_id INTEGER NOT NULL REFERENCES customers (id),
    amount      INTEGER NOT NULL CHECK (amount > 0),
    method      TEXT    NOT NULL CHECK (method IN ('cash', 'card', 'mobile_wallet', 'other')),
    reference   TEXT    NOT NULL DEFAULT '',
    notes       TEXT    NOT NULL DEFAULT '',
    created_by  INTEGER NOT NULL REFERENCES users (id),
    created_at  TEXT    NOT NULL
);
CREATE INDEX ix_customer_payments_customer ON customer_payments (customer_id, created_at);
CREATE INDEX ix_customer_payments_created ON customer_payments (created_at);

-- Each customer payment is allocated to the oldest outstanding sale(s). This
-- keeps per-sale due amounts accurate and makes the customer statement easy.
CREATE TABLE customer_payment_allocations (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    payment_id  INTEGER NOT NULL REFERENCES customer_payments (id),
    sale_id     INTEGER NOT NULL REFERENCES sales (id),
    amount      INTEGER NOT NULL CHECK (amount > 0)
);
CREATE INDEX ix_customer_alloc_payment ON customer_payment_allocations (payment_id);
CREATE INDEX ix_customer_alloc_sale ON customer_payment_allocations (sale_id);

-- ---------------------------------------------------------------------------
-- Expenses
-- ---------------------------------------------------------------------------
CREATE TABLE expenses (
    id             INTEGER PRIMARY KEY AUTOINCREMENT,
    category       TEXT    NOT NULL CHECK (length(trim(category)) > 0),
    description    TEXT    NOT NULL DEFAULT '',
    amount         INTEGER NOT NULL CHECK (amount > 0),
    expense_date   TEXT    NOT NULL,
    payment_method TEXT    NOT NULL DEFAULT 'cash' CHECK (payment_method IN ('cash', 'card', 'mobile_wallet', 'other')),
    reference      TEXT    NOT NULL DEFAULT '',
    created_by     INTEGER NOT NULL REFERENCES users (id),
    created_at     TEXT    NOT NULL,
    updated_at     TEXT    NOT NULL
);
CREATE INDEX ix_expenses_date ON expenses (expense_date);
CREATE INDEX ix_expenses_category ON expenses (category);

-- ---------------------------------------------------------------------------
-- Supplier payment ledger
-- ---------------------------------------------------------------------------
-- amount is signed: a positive row is money paid TO the supplier, a negative
-- row is a refund/credit received FROM the supplier. purchase_id is optional
-- so a payment can be made against the supplier account as a whole.
CREATE TABLE supplier_payments (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    supplier_id INTEGER NOT NULL REFERENCES suppliers (id),
    purchase_id INTEGER REFERENCES purchases (id),
    amount      INTEGER NOT NULL CHECK (amount <> 0),
    kind        TEXT    NOT NULL DEFAULT 'payment' CHECK (kind IN ('payment', 'refund')),
    method      TEXT    NOT NULL DEFAULT 'cash' CHECK (method IN ('cash', 'card', 'mobile_wallet', 'other')),
    reference   TEXT    NOT NULL DEFAULT '',
    notes       TEXT    NOT NULL DEFAULT '',
    created_by  INTEGER NOT NULL REFERENCES users (id),
    created_at  TEXT    NOT NULL
);
CREATE INDEX ix_supplier_payments_supplier ON supplier_payments (supplier_id, created_at);
CREATE INDEX ix_supplier_payments_purchase ON supplier_payments (purchase_id);
CREATE INDEX ix_supplier_payments_created ON supplier_payments (created_at);

-- Preserve the payment amounts that version 1 stored on the purchase row.
INSERT INTO supplier_payments (supplier_id, purchase_id, amount, kind, method, reference, notes, created_by, created_at)
SELECT supplier_id, id, amount_paid, 'payment', 'cash', '', 'recorded before payment history was introduced', created_by, updated_at
FROM purchases WHERE amount_paid > 0;

-- A purchase can be partly sent back to the supplier without deleting the
-- original invoice. total - returned_amount - amount_paid is the balance.
ALTER TABLE purchases ADD COLUMN returned_amount INTEGER NOT NULL DEFAULT 0 CHECK (returned_amount >= 0);
ALTER TABLE purchase_items ADD COLUMN returned_quantity INTEGER NOT NULL DEFAULT 0 CHECK (returned_quantity >= 0);
CREATE INDEX ix_purchases_status_date ON purchases (status, purchase_date);

-- ---------------------------------------------------------------------------
-- Purchase returns (supplier credit notes)
-- ---------------------------------------------------------------------------
CREATE TABLE purchase_returns (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    return_number TEXT    NOT NULL UNIQUE,
    purchase_id   INTEGER NOT NULL REFERENCES purchases (id),
    supplier_id   INTEGER NOT NULL REFERENCES suppliers (id),
    reason        TEXT    NOT NULL CHECK (length(trim(reason)) > 0),
    refund_amount INTEGER NOT NULL CHECK (refund_amount >= 0),
    refund_method TEXT    NOT NULL DEFAULT 'credit' CHECK (refund_method IN ('credit', 'cash', 'card', 'mobile_wallet', 'other')),
    reference     TEXT    NOT NULL DEFAULT '',
    created_by    INTEGER NOT NULL REFERENCES users (id),
    created_at    TEXT    NOT NULL
);
CREATE INDEX ix_purchase_returns_purchase ON purchase_returns (purchase_id);
CREATE INDEX ix_purchase_returns_supplier ON purchase_returns (supplier_id, created_at);

CREATE TABLE purchase_return_items (
    id                 INTEGER PRIMARY KEY AUTOINCREMENT,
    purchase_return_id INTEGER NOT NULL REFERENCES purchase_returns (id),
    purchase_item_id   INTEGER NOT NULL REFERENCES purchase_items (id),
    batch_id           INTEGER NOT NULL REFERENCES batches (id),
    quantity           INTEGER NOT NULL CHECK (quantity > 0),
    unit_cost          INTEGER NOT NULL CHECK (unit_cost >= 0),
    line_total         INTEGER NOT NULL CHECK (line_total >= 0)
);
CREATE INDEX ix_purchase_return_items_return ON purchase_return_items (purchase_return_id);
CREATE INDEX ix_purchase_return_items_item ON purchase_return_items (purchase_item_id);

-- ---------------------------------------------------------------------------
-- Held sales (parked carts)
-- ---------------------------------------------------------------------------
CREATE TABLE held_sales (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    hold_number  TEXT    NOT NULL UNIQUE,
    cashier_id   INTEGER NOT NULL REFERENCES users (id),
    customer_id  INTEGER REFERENCES customers (id),
    cart_json    TEXT    NOT NULL,
    discount     INTEGER NOT NULL DEFAULT 0 CHECK (discount >= 0),
    notes        TEXT    NOT NULL DEFAULT '',
    created_at   TEXT    NOT NULL
);
CREATE INDEX ix_held_sales_cashier ON held_sales (cashier_id, created_at);

-- ---------------------------------------------------------------------------
-- Cash drawer sessions and adjustments
-- ---------------------------------------------------------------------------
CREATE TABLE cash_sessions (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    opened_at     TEXT    NOT NULL,
    opening_cash  INTEGER NOT NULL DEFAULT 0 CHECK (opening_cash >= 0),
    opened_by     INTEGER NOT NULL REFERENCES users (id),
    closed_at     TEXT,
    closing_cash  INTEGER,
    expected_cash INTEGER,
    difference    INTEGER,
    notes         TEXT    NOT NULL DEFAULT '',
    closed_by     INTEGER REFERENCES users (id)
);
CREATE INDEX ix_cash_sessions_opened ON cash_sessions (opened_at);
CREATE UNIQUE INDEX ux_cash_sessions_one_open ON cash_sessions ((closed_at IS NULL)) WHERE closed_at IS NULL;

CREATE TABLE cash_adjustments (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    session_id INTEGER REFERENCES cash_sessions (id),
    amount     INTEGER NOT NULL CHECK (amount <> 0),
    reason     TEXT    NOT NULL CHECK (length(trim(reason)) > 0),
    created_by INTEGER NOT NULL REFERENCES users (id),
    created_at TEXT    NOT NULL
);
CREATE INDEX ix_cash_adjustments_session ON cash_adjustments (session_id, created_at);

-- ---------------------------------------------------------------------------
-- Returns: how much of a refund reduced customer debt vs. cash paid out.
-- ---------------------------------------------------------------------------
ALTER TABLE returns ADD COLUMN credit_applied INTEGER NOT NULL DEFAULT 0 CHECK (credit_applied >= 0);
ALTER TABLE returns ADD COLUMN cash_refund INTEGER NOT NULL DEFAULT 0 CHECK (cash_refund >= 0);
UPDATE returns SET cash_refund = refund_amount WHERE cash_refund = 0;
CREATE INDEX ix_returns_created ON returns (created_at);

-- ---------------------------------------------------------------------------
-- Extend stock movement kinds for supplier returns.
-- SQLite cannot alter a CHECK constraint, so rebuild the movement table while
-- preserving every existing row.
-- ---------------------------------------------------------------------------
CREATE TABLE stock_movements_new (
    id             INTEGER PRIMARY KEY AUTOINCREMENT,
    batch_id       INTEGER NOT NULL REFERENCES batches (id),
    medicine_id    INTEGER NOT NULL REFERENCES medicines (id),
    kind           TEXT    NOT NULL CHECK (kind IN ('purchase_receipt', 'sale', 'return_quarantine',
                                                     'adjustment', 'restock_approved', 'recall',
                                                     'purchase_reversal', 'purchase_return')),
    quantity_delta INTEGER NOT NULL CHECK (quantity_delta <> 0),
    quantity_after INTEGER NOT NULL CHECK (quantity_after >= 0),
    ref_type       TEXT    NOT NULL DEFAULT '',
    ref_id         INTEGER NOT NULL DEFAULT 0,
    reason         TEXT    NOT NULL DEFAULT '',
    user_id        INTEGER NOT NULL REFERENCES users (id),
    created_at     TEXT    NOT NULL
);
INSERT INTO stock_movements_new (id, batch_id, medicine_id, kind, quantity_delta, quantity_after,
                                 ref_type, ref_id, reason, user_id, created_at)
SELECT id, batch_id, medicine_id, kind, quantity_delta, quantity_after,
       ref_type, ref_id, reason, user_id, created_at
FROM stock_movements;
DROP TABLE stock_movements;
ALTER TABLE stock_movements_new RENAME TO stock_movements;
CREATE INDEX ix_movements_batch ON stock_movements (batch_id);
CREATE INDEX ix_movements_created ON stock_movements (created_at);
CREATE INDEX ix_movements_medicine_created ON stock_movements (medicine_id, created_at);

-- ---------------------------------------------------------------------------
-- Indexes that make the new list/report screens fast.
-- ---------------------------------------------------------------------------
CREATE INDEX ix_purchase_items_medicine ON purchase_items (medicine_id);
