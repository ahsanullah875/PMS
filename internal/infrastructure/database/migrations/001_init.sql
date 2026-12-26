-- Pharmacy POS schema, version 1.
-- Money columns hold integer paisa. Quantities are whole stock units.
-- Dates are ISO text (YYYY-MM-DD); timestamps are ISO-8601 UTC text.

CREATE TABLE users (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    username      TEXT    NOT NULL COLLATE NOCASE UNIQUE,
    full_name     TEXT    NOT NULL,
    password_hash TEXT    NOT NULL,
    role          TEXT    NOT NULL CHECK (role IN ('admin', 'cashier')),
    active        INTEGER NOT NULL DEFAULT 1 CHECK (active IN (0, 1)),
    created_at    TEXT    NOT NULL,
    updated_at    TEXT    NOT NULL,
    last_login_at TEXT
);

CREATE TABLE medicines (
    id                INTEGER PRIMARY KEY AUTOINCREMENT,
    name              TEXT    NOT NULL CHECK (length(trim(name)) > 0),
    generic_name      TEXT    NOT NULL DEFAULT '',
    brand             TEXT    NOT NULL DEFAULT '',
    strength          TEXT    NOT NULL DEFAULT '',
    dosage_form       TEXT    NOT NULL,
    barcode           TEXT    NOT NULL DEFAULT '',
    stock_unit        TEXT    NOT NULL,
    units_per_pack    INTEGER NOT NULL DEFAULT 1 CHECK (units_per_pack >= 1),
    pack_name         TEXT    NOT NULL DEFAULT '',
    reorder_threshold INTEGER NOT NULL DEFAULT 0 CHECK (reorder_threshold >= 0),
    active            INTEGER NOT NULL DEFAULT 1 CHECK (active IN (0, 1)),
    created_at        TEXT    NOT NULL,
    updated_at        TEXT    NOT NULL
);
-- Two ACTIVE medicines may not share a barcode. Archived ones free their barcode.
CREATE UNIQUE INDEX ux_medicines_active_barcode ON medicines (barcode) WHERE barcode <> '' AND active = 1;
CREATE INDEX ix_medicines_name ON medicines (name COLLATE NOCASE);
CREATE INDEX ix_medicines_generic ON medicines (generic_name COLLATE NOCASE);

CREATE TABLE suppliers (
    id             INTEGER PRIMARY KEY AUTOINCREMENT,
    name           TEXT    NOT NULL CHECK (length(trim(name)) > 0),
    contact_person TEXT    NOT NULL DEFAULT '',
    phone          TEXT    NOT NULL DEFAULT '',
    email          TEXT    NOT NULL DEFAULT '',
    address        TEXT    NOT NULL DEFAULT '',
    notes          TEXT    NOT NULL DEFAULT '',
    active         INTEGER NOT NULL DEFAULT 1 CHECK (active IN (0, 1)),
    created_at     TEXT    NOT NULL,
    updated_at     TEXT    NOT NULL
);

CREATE TABLE purchases (
    id               INTEGER PRIMARY KEY AUTOINCREMENT,
    purchase_number  TEXT    NOT NULL UNIQUE,
    supplier_id      INTEGER NOT NULL REFERENCES suppliers (id),
    invoice_number   TEXT    NOT NULL,
    purchase_date    TEXT    NOT NULL,
    status           TEXT    NOT NULL CHECK (status IN ('draft', 'received', 'cancelled')),
    subtotal         INTEGER NOT NULL CHECK (subtotal >= 0),
    discount         INTEGER NOT NULL DEFAULT 0 CHECK (discount >= 0),
    additional_costs INTEGER NOT NULL DEFAULT 0 CHECK (additional_costs >= 0),
    total            INTEGER NOT NULL CHECK (total >= 0),
    payment_status   TEXT    NOT NULL DEFAULT 'unpaid' CHECK (payment_status IN ('unpaid', 'partial', 'paid')),
    amount_paid      INTEGER NOT NULL DEFAULT 0 CHECK (amount_paid >= 0),
    notes            TEXT    NOT NULL DEFAULT '',
    created_by       INTEGER NOT NULL REFERENCES users (id),
    received_by      INTEGER REFERENCES users (id),
    received_at      TEXT,
    created_at       TEXT    NOT NULL,
    updated_at       TEXT    NOT NULL
);
-- The same supplier invoice number can only be recorded once (cancelled ones excepted).
CREATE UNIQUE INDEX ux_purchases_supplier_invoice ON purchases (supplier_id, invoice_number) WHERE status <> 'cancelled';
CREATE INDEX ix_purchases_date ON purchases (purchase_date);

CREATE TABLE batches (
    id               INTEGER PRIMARY KEY AUTOINCREMENT,
    medicine_id      INTEGER NOT NULL REFERENCES medicines (id),
    batch_no         TEXT    NOT NULL,
    expiry_date      TEXT    NOT NULL,
    unit_cost        INTEGER NOT NULL CHECK (unit_cost >= 0),
    unit_price       INTEGER NOT NULL CHECK (unit_price >= 0),
    quantity         INTEGER NOT NULL CHECK (quantity >= 0), -- stock can never go negative
    status           TEXT    NOT NULL DEFAULT 'available' CHECK (status IN ('available', 'quarantine', 'recalled')),
    supplier_id      INTEGER REFERENCES suppliers (id),
    purchase_id      INTEGER REFERENCES purchases (id),
    source_return_id INTEGER,
    notes            TEXT    NOT NULL DEFAULT '',
    created_at       TEXT    NOT NULL,
    updated_at       TEXT    NOT NULL
);
CREATE INDEX ix_batches_medicine_expiry ON batches (medicine_id, expiry_date);
CREATE INDEX ix_batches_expiry ON batches (expiry_date);

CREATE TABLE purchase_items (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    purchase_id INTEGER NOT NULL REFERENCES purchases (id) ON DELETE CASCADE,
    medicine_id INTEGER NOT NULL REFERENCES medicines (id),
    batch_no    TEXT    NOT NULL,
    expiry_date TEXT    NOT NULL,
    quantity    INTEGER NOT NULL CHECK (quantity > 0),
    unit_cost   INTEGER NOT NULL CHECK (unit_cost >= 0),
    unit_price  INTEGER NOT NULL CHECK (unit_price >= 0),
    line_total  INTEGER NOT NULL CHECK (line_total >= 0),
    batch_id    INTEGER REFERENCES batches (id)
);
CREATE INDEX ix_purchase_items_purchase ON purchase_items (purchase_id);

CREATE TABLE sales (
    id             INTEGER PRIMARY KEY AUTOINCREMENT,
    receipt_number TEXT    NOT NULL UNIQUE,
    submission_id  TEXT    NOT NULL UNIQUE, -- blocks duplicate submission of the same checkout
    cashier_id     INTEGER NOT NULL REFERENCES users (id),
    status         TEXT    NOT NULL CHECK (status IN ('completed', 'partially_returned', 'returned', 'cancelled')),
    subtotal       INTEGER NOT NULL CHECK (subtotal >= 0),
    discount       INTEGER NOT NULL DEFAULT 0 CHECK (discount >= 0 AND discount <= subtotal),
    tax            INTEGER NOT NULL DEFAULT 0 CHECK (tax >= 0),
    total          INTEGER NOT NULL CHECK (total >= 0),
    notes          TEXT    NOT NULL DEFAULT '',
    created_at     TEXT    NOT NULL
);
CREATE INDEX ix_sales_created ON sales (created_at);
CREATE INDEX ix_sales_cashier ON sales (cashier_id, created_at);

CREATE TABLE sale_items (
    id                INTEGER PRIMARY KEY AUTOINCREMENT,
    sale_id           INTEGER NOT NULL REFERENCES sales (id),
    medicine_id       INTEGER NOT NULL REFERENCES medicines (id),
    batch_id          INTEGER NOT NULL REFERENCES batches (id),
    quantity          INTEGER NOT NULL CHECK (quantity > 0),
    unit_price        INTEGER NOT NULL CHECK (unit_price >= 0),
    unit_cost         INTEGER NOT NULL CHECK (unit_cost >= 0),
    line_total        INTEGER NOT NULL CHECK (line_total >= 0),
    returned_quantity INTEGER NOT NULL DEFAULT 0,
    CHECK (returned_quantity >= 0 AND returned_quantity <= quantity)
);
CREATE INDEX ix_sale_items_sale ON sale_items (sale_id);
CREATE INDEX ix_sale_items_medicine ON sale_items (medicine_id);

CREATE TABLE payments (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    sale_id      INTEGER NOT NULL REFERENCES sales (id),
    method       TEXT    NOT NULL CHECK (method IN ('cash', 'card', 'mobile_wallet', 'other')),
    amount       INTEGER NOT NULL CHECK (amount >= 0),
    tendered     INTEGER NOT NULL CHECK (tendered >= amount),
    change_given INTEGER NOT NULL CHECK (change_given >= 0),
    created_at   TEXT    NOT NULL
);
CREATE INDEX ix_payments_sale ON payments (sale_id);

CREATE TABLE returns (
    id                INTEGER PRIMARY KEY AUTOINCREMENT,
    return_number     TEXT    NOT NULL UNIQUE,
    sale_id           INTEGER NOT NULL REFERENCES sales (id),
    kind              TEXT    NOT NULL CHECK (kind IN ('return', 'cancellation')),
    reason            TEXT    NOT NULL CHECK (length(trim(reason)) > 0),
    refund_method     TEXT    NOT NULL CHECK (refund_method IN ('cash', 'card', 'mobile_wallet', 'other')),
    refund_amount     INTEGER NOT NULL CHECK (refund_amount >= 0),
    refund_net_amount INTEGER NOT NULL CHECK (refund_net_amount >= 0),
    created_by        INTEGER NOT NULL REFERENCES users (id),
    created_at        TEXT    NOT NULL
);
CREATE INDEX ix_returns_sale ON returns (sale_id);

CREATE TABLE return_items (
    id                  INTEGER PRIMARY KEY AUTOINCREMENT,
    return_id           INTEGER NOT NULL REFERENCES returns (id),
    sale_item_id        INTEGER NOT NULL REFERENCES sale_items (id),
    quantity            INTEGER NOT NULL CHECK (quantity > 0),
    quarantine_batch_id INTEGER REFERENCES batches (id)
);

CREATE TABLE stock_movements (
    id             INTEGER PRIMARY KEY AUTOINCREMENT,
    batch_id       INTEGER NOT NULL REFERENCES batches (id),
    medicine_id    INTEGER NOT NULL REFERENCES medicines (id),
    kind           TEXT    NOT NULL CHECK (kind IN ('purchase_receipt', 'sale', 'return_quarantine',
                                                     'adjustment', 'restock_approved', 'recall', 'purchase_reversal')),
    quantity_delta INTEGER NOT NULL CHECK (quantity_delta <> 0),
    quantity_after INTEGER NOT NULL CHECK (quantity_after >= 0),
    ref_type       TEXT    NOT NULL DEFAULT '',
    ref_id         INTEGER NOT NULL DEFAULT 0,
    reason         TEXT    NOT NULL DEFAULT '',
    user_id        INTEGER NOT NULL REFERENCES users (id),
    created_at     TEXT    NOT NULL
);
CREATE INDEX ix_movements_batch ON stock_movements (batch_id);
CREATE INDEX ix_movements_created ON stock_movements (created_at);

CREATE TABLE audit_logs (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    created_at  TEXT    NOT NULL,
    user_id     INTEGER REFERENCES users (id),
    action      TEXT    NOT NULL,
    entity_type TEXT    NOT NULL DEFAULT '',
    entity_id   INTEGER NOT NULL DEFAULT 0,
    details     TEXT    NOT NULL DEFAULT ''
);
CREATE INDEX ix_audit_created ON audit_logs (created_at);

CREATE TABLE settings (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
);

-- Sequential counters for receipt, purchase and return numbers.
CREATE TABLE counters (
    name  TEXT PRIMARY KEY,
    value INTEGER NOT NULL
);
