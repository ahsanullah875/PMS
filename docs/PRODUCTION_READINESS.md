# Production readiness, security and remaining work

**This program passing its own tests does not make it safe or lawful to run a real pharmacy.** No claim of regulatory compliance is made.

## What is implemented for safety

* Passwords stored only as bcrypt hashes; no default account or password; minimum password policy; 5 failed logins lock the account for 5 minutes; idle log-out (default 30 min).
* Permission check in every application service (not just hidden buttons), re-reading the user from the database on every call.
* Parameterised SQL everywhere; foreign keys, CHECK and UNIQUE constraints as a second line of defence.
* All multi-step operations in one transaction; stock cannot go negative even under concurrent checkouts.
* Audit log written inside the same transaction as the action it records (who, what, when).
* Database, logs, receipts and backups are created readable by the owning OS user only (`0600` / `0700`).
* Logs contain usernames and receipt numbers, never passwords or hashes.
* CSV export neutralises spreadsheet-formula injection.
* Backups are verified, never overwrite, and restores keep a self-contained safety copy including uncheckpointed WAL data (falling back to raw database/WAL/SHM files if the live database is unreadable).
* Duplicate sale submission IDs are actor-scoped, and receipt printing has a 15-second timeout and runs without blocking the UI.
* Supplier return credits are proportional to the net invoice value after discounts and additional costs; customer payment statements retain their cash-session reference.

## Release engineering in place (v1.0.0)

* **Automated CI** (`.github/workflows/ci.yml`) runs `go vet ./...`, `go test -count=1 ./...` and `go build ./...` on Linux and Windows for every push and pull request.
* **Automated release** (`.github/workflows/release.yml`) builds versioned Linux `.tar.gz` and Windows `.zip` archives with SHA-256 checksums on `v*` tags and attaches them to a GitHub release.
* **Local build/release**: `Makefile`, `scripts/build-linux-release.sh` and `scripts/build-windows-release.ps1`; version comes from `VERSION` and is injected with `-X main.version=...`.
* **Direct receipt printing**: `internal/infrastructure/printing` sends saved receipts to the OS default printer via `lp` or PowerShell `Out-Printer`, with a 15-second timeout and fallback to the saved text file.
* **License**: MIT (`LICENSE`). Replace with a commercial EULA if required by your distribution model.
* **Tests**: the two stale tests (receipt wording and demo-mode UI fixture) are fixed; package tests pass in the sandboxes recorded below.

Passing CI is a necessary engineering gate, not proof of pharmacy compliance. The items in the next section still require human action.

## Limits of access control on a local database

The SQLite file is on the same computer as the program. Anyone who can log in to the operating system as the same user (or an administrator) can open
`pharmacy.db` directly with another tool, read all data, or change it, **bypassing every rule in this program**, including permissions and the audit log.
Application permissions only protect against people who use the program itself. To reduce the risk:

* give each person their own operating-system account and lock the screen;
* enable full-disk encryption (BitLocker on Windows, LUKS on Linux) and keep the OS patched;
* restrict physical access to the computer; keep offline copies of backups;
* the audit log is not tamper-proof: a person with file access can edit it.

Database contents are **not encrypted at rest** by the application.

## Must be decided or done before real use

1. **Legal and regulatory review** for your location (pharmacy licensing, prescription-only and controlled-drug rules, record keeping and retention, receipt/invoice
   format and fiscal requirements, patient-data protection). The program has **no** prescription capture, patient records, controlled-substance register,
   pharmacist sign-off or fiscal-printer integration.
2. **Tax**: tax is off by default and is a single flat rate. Confirm the correct treatment of each product category with a qualified accountant.
3. **Accounting**: reports are operational. The "gross profit" figure is an estimate from recorded cost and price, not a financial statement.
4. **Verification on your real equipment**: Windows machines, your barcode scanner (it must behave like a keyboard and send Enter), your printer
   (receipts are plain text opened in the default program), screen sizes and fonts. See the table below.
5. **User acceptance testing** with real workflows (a parallel run beside the current system before switching), and training.
6. **Backup routine**: a written daily procedure, off-site copies, and a *practised* restore on a spare computer.
7. **Operational controls**: OS patching, anti-malware, power protection (UPS), disk health monitoring, a named person responsible for the system.
8. **Data migration** plan for existing stock (enter opening stock as purchases/adjustments with real batch numbers and expiry dates).
9. **Disaster plan**: what the pharmacy does when the computer is unavailable.
10. **Security review** by someone independent, especially if network access, remote support or cloud sync is ever added (none exists today).

## What was verified and what was not

An earlier full build was verified in the development sandbox (Windows, Go 1.27.1, Fyne 2.8.2, CGO/GCC):

| Check | Result |
|---|---|
| `go vet ./...` | clean |
| `go test -count=1 ./...` | all packages pass (domain, money, database, backup, application, UI) |
| Race detector (`go test -race`) on domain, money, application and infrastructure tests | pass (the UI package was not run under the race detector) |
| `go build ./...` | succeeds |
| GUI tests with Fyne's test driver: first-run, weak password refused, login, all 14 screens open, cashier menus restricted, barcode scan → cash sale → stock deducted → receipt shown | yes |
| Every screen's minimum size measured against a 1000 × 560 content area | pass |
| Every screen rendered to images and inspected | yes (dashboard, till, inventory looked at closely) |

A subsequent hardening pass was verified in a Linux sandbox (Go 1.26.8, Fyne 2.8.2 test driver):

| Check | Result |
|---|---|
| `gofmt -l .` | no files listed |
| `go vet ./internal/... ./tools/...` | clean |
| `go test -count=1 ./internal/...` | all buildable packages pass, including restore-with-WAL, corrupt-database restore, print timeout, cross-cashier idempotency, supplier net-credit and statement cash-session tests |
| `go test -race -count=1 ./internal/application ./internal/domain ./internal/money ./internal/infrastructure/...` | pass |
| `go test -count=1 -cover ./internal/...` | passes; repository package has no tests (0% measured), UI 37.8%, application 73.6% |
| `go build ./...` / `go vet ./...` including `cmd/pharmacy-pos` | not runnable in this sandbox: Fyne native GL/Wayland development libraries are missing; CI or a build machine with the documented dependencies must verify this |

**Not verified**: the final hardening build of `cmd/pharmacy-pos` with Fyne's native libraries, any Windows build or packaged installer; real printers; real barcode scanners; high-DPI scaling; very large catalogues (thousands of medicines: lists are capped at 1,000 rows per screen);
long-running behaviour over months; the program's own installation as a packaged app/installer; the GitHub Actions workflows have not yet run on a hosted runner; real Windows hardware.
Clicking through every form with a real mouse was not done: forms were exercised through the service layer and a subset through the GUI test driver.

## Known functional gaps

* No stock-take (physical count) workflow beyond manual adjustments.
* No purchase-order generation or automatic reorder suggestions beyond the low-stock list.
* No editing of a received purchase (cancel/reverse or adjust instead).
* Customer credit is tracked per sale. There is no store-credit balance, so an overpayment is refused rather than kept for next time.
* One cash drawer session at a time; no multi-till or multi-branch support.
* Expenses are simple operational records, not a double-entry accounting ledger.
* Single flat tax rate; no per-product tax, price lists or promotions.
* Receipt printing sends plain text to the default printer via `lp` / PowerShell `Out-Printer`; raw ESC/POS thermal commands, cash-drawer kick and logo/QR printing are not included. If the print tool is unavailable, receipts are saved as text to open manually.
* No prescription capture, patient records, controlled-drug register or pharmacist clinical sign-off.
