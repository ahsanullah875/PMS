# Architecture

A **modular monolith**: one program, one database file, four layers with a one-way dependency rule.

```
ui  ──►  application  ──►  domain
              │               ▲
              └─► infrastructure (repository, database, backup, receipt, logging)
```

| Layer | Package | Responsibility |
|---|---|---|
| Presentation | `internal/ui` | Fyne screens, forms, tables. **No SQL, no business rules.** |
| Application | `internal/application` | Use cases: create medicine, receive purchase, complete sale, process return, reports, backup. Checks permissions and wraps multi-step work in transactions |
| Domain | `internal/domain`, `internal/money` | Entities and rules that need no database: validation, FEFO allocation, totals, change, refund split, roles/permissions |
| Infrastructure | `internal/infrastructure/*` | SQLite connection and migrations, **all SQL** (`repository`), backup/restore, receipt text, logging |

Entry point: `cmd/pharmacy-pos/main.go` (data folder, logging, pending restore, database, services, window).

## Flutter migration bridge (in progress)

`internal/host` now owns the shared desktop-process lifecycle: data-folder
resolution, a cross-process lock at `.pharmacy-pos.lock`, pending restore before
SQLite opens, application service construction, automatic backups, checkpoint,
and shutdown. Both the existing Fyne command and the new
`cmd/pharmacy-pos-api` sidecar use this host so they cannot open the same data
folder concurrently. The operating-system lock is released on normal shutdown
and does not depend on deleting a stale PID file after a crash.

The sidecar binds to an ephemeral IPv4 loopback address only. Flutter supplies a
fresh 256-bit IPC secret over stdin; the HTTP API checks it in
`X-Pharmacy-IPC`. The user's existing application session is a separate bearer
token, and service-level authorization remains in `internal/application`.
Requests currently use a versioned JSON-RPC endpoint for setup, login, current
user, settings, and Dashboard. `money.Money` is exposed in explicitly named
integer-paisa fields; user responses intentionally omit password hashes. The
API surface will be extended as Flutter screens are migrated. No schema or
database access has been added to the UI or transport packages.

Restore continues to use the existing safe sequence: the application service
verifies and schedules the restore, then the Flutter host requests sidecar
shutdown. The next shared-host startup applies the restore before opening
SQLite.

**Deviations from the suggested folder layout** (kept deliberately simple for a beginner):
the domain is one package instead of one per concept (avoids circular imports and tiny packages);
migrations live in `internal/infrastructure/database/migrations/` because Go's `embed` can only embed files below the package folder;
there is no separate `tests/` folder because Go tests sit next to the code they test.

## Where each business rule is enforced

Rules are enforced in more than one place on purpose: the application layer gives friendly errors, and the database is the safety net.

| Rule | Domain / application | Database |
|---|---|---|
| Stock never negative | `ChangeBatchQuantity` refuses (`quantity + delta >= 0` in the `UPDATE`) | `CHECK (quantity >= 0)` |
| No expired / recalled / quarantined sale | `Batch.IsSellable`, `AllocateFEFO` | |
| FEFO | `AllocateFEFO` sorts by expiry, then id | |
| Sale deducts stock exactly once | `submission_id` idempotency + single transaction | `UNIQUE(submission_id)` |
| Sale + stock + movements atomic | `repository.WithTx` around `CompleteSale` | `BEGIN IMMEDIATE` (`_txlock=immediate`) |
| No overselling under concurrency | Immediate write lock serialises checkouts | `CHECK (quantity >= 0)` |
| Purchase received once | `UPDATE … WHERE status = 'draft'` | `UNIQUE(supplier_id, invoice_number)` |
| Archive, never delete | `active` flags; no delete statements for medicines, suppliers, users, sales | foreign keys |
| No float money | `money.Money` = `int64` paisa | integer columns |
| Return ≤ sold | `AddReturnedQuantity … WHERE returned_quantity + ? <= quantity` | `CHECK (returned_quantity <= quantity)` |
| Supplier return ≤ invoice line and ≤ batch on hand | `ReturnToSupplier` checks both | `CHECK (quantity > 0)` |
| Returned goods quarantined | `processReturn` creates a quarantine batch | `status` check |
| Credit limit enforced | `CompleteSale` re-reads outstanding and available credit | integer money columns |
| Split payments never exceed total | `settlePayments` adds every tender | `CHECK (amount >= 0)` |
| One open cash drawer | `OpenCashSession` checks inside the transaction | unique partial index on open sessions |
| Duplicate active barcode | `checkBarcodeFree` message | partial unique index |
| Permissions | `App.authorize` in every use case, reloads the user each call | |
| Audit | `App.audit` inside the same transaction as the action | |

## Money

`money.Money` is an `int64` number of paisa (Rs 12.50 = `1250`). Parsing accepts at most two decimals; multiplication and addition check for overflow;
percentages use basis points (`1700` = 17 %) with round-half-up; refunds use 128-bit `ProRate` so they cannot overflow.
Tax is charged on `(subtotal − discount)`. **Customer refunds** are computed from the *cumulative* returned value (rounded down) minus what was already refunded, and
the last return refunds exactly the remainder, so total refunds always equal what was paid. **Supplier returns** use the same
cumulative method against each purchase line's net invoice value, sharing invoice discounts and additional costs across returned units.

## Transactions and concurrency

`database.Open` sets `foreign_keys=on`, `journal_mode=WAL`, `busy_timeout=5000` and `_txlock=immediate`.
Every transaction therefore starts by taking SQLite's single write lock, so two checkouts cannot both read the same stock and both deduct it.
`TestConcurrentSalesCannotOversell` runs 12 simultaneous sales against 5 units and requires exactly 5 successes.

## Sessions and authorization

`Login` returns a random 256-bit token kept in memory. Every use case begins with `authorize(token, permission)`, which checks the token, applies the idle
timeout, **reloads the user from the database** (so a deactivated user loses access immediately) and checks the role's permission.

## Backup and restore design

A running program cannot safely replace its own open database file, so a restore is *scheduled* (a marker file) and applied by `main` **before** the database is opened:
verify backup → copy to a temp file next to the database → verify the copy → keep a safety copy of the current database → remove stale WAL/SHM → atomic rename → verify.
The safety copy is a verified SQLite snapshot (`VACUUM INTO`), so it includes uncheckpointed WAL data; if the live database is unreadable,
the raw database and WAL/SHM files are copied instead so recovery is still possible.

## Database relationships

```mermaid
erDiagram
    users ||--o{ sales : "cashier"
    users ||--o{ stock_movements : "performed by"
    users ||--o{ audit_logs : "performed by"
    users ||--o{ held_sales : "parked by"
    users ||--o{ cash_sessions : "opens/closes"
    suppliers ||--o{ purchases : "supplies"
    suppliers ||--o{ supplier_payments : "ledger"
    purchases ||--|{ purchase_items : "has lines"
    purchase_items }o--|| medicines : "of"
    purchase_items }o--o| batches : "creates"
    purchases ||--o{ purchase_returns : "may return"
    purchase_returns ||--|{ purchase_return_items : "has"
    medicines ||--o{ batches : "has"
    batches ||--o{ stock_movements : "history"
    sales ||--|{ sale_items : "has allocations"
    sale_items }o--|| batches : "taken from"
    sale_items }o--|| medicines : "of"
    sales ||--o{ payments : "settled by"
    customers ||--o{ sales : "buys on credit"
    customers ||--o{ customer_payments : "pays"
    customer_payments ||--o{ customer_payment_allocations : "allocated to"
    sales ||--o{ customer_payment_allocations : "receives"
    sales ||--o{ returns : "may have"
    returns ||--|{ return_items : "has"
    return_items }o--|| sale_items : "returns"
    return_items }o--o| batches : "quarantine batch"
    cash_sessions ||--o{ cash_adjustments : "adjustments"
```

Examples of the relationship types used:

* **One-to-many**: one medicine has many batches; one sale has many sale items; one supplier has many purchases.
* **Many-to-many** is modelled with a link table: medicines and purchases are many-to-many (a medicine appears on many purchases and a purchase lists many medicines) through `purchase_items`; likewise medicines and sales through `sale_items`.
* A sale of 30 tablets that spans two batches becomes **two** `sale_items` (one per batch), so every unit sold is traceable to its batch, cost and price.

## Package map

```
cmd/pharmacy-pos            main.go
cmd/pharmacy-pos-api        main.go (loopback JSON sidecar)
internal/host               shared lifecycle, data-folder lock
internal/transport/httpapi  IPC-authenticated JSON API
internal/money              Money type, parsing, formatting, overflow-safe arithmetic
internal/domain             Medicine, Batch (+FEFO), Supplier, Purchase, Sale/Return/refund math, User/permissions, Settings, report row types
internal/application        app.go (sessions, authorize, audit) · auth.go · catalog.go · inventory.go · purchases.go · purchase_returns.go
                            sales.go · returns.go · customers.go · expenses.go · cash.go · held_sales.go · reports.go (+CSV) · system.go · demo.go
internal/infrastructure/
    database                Open, pragmas, embedded migrations
    repository              all SQL, one file per area
    backup                  Create / Verify / Restore / pending restore
    receipt                 40-column text receipt
    logging                 rotating JSON log file
internal/ui                 shell (login, nav) · pos · sales/returns · customers · catalog · inventory · purchases · expenses · cash · reports · admin
```
