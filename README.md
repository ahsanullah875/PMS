# Pharmacy POS

A desktop point-of-sale and inventory program for **one pharmacy at one location**, written in Go with a
[Fyne](https://fyne.io) interface and a local SQLite database. It works fully offline.

> **Status: v1.0.0 release candidate for pilot deployment.** Engineering release gates (tests, CI, packaging, direct printing) are in place, but it is **NOT approved for real pharmacy operations** until legal/regulatory review, real-hardware testing and user acceptance testing are complete. Read [docs/PRODUCTION_READINESS.md](docs/PRODUCTION_READINESS.md) before using it with real stock, money or patients.

## Features

| Area | What it does |
|---|---|
| Dashboard | Grouped cards: needs attention (expired, near-expiry, low stock; click to open the filtered list), today (number of sales, revenue, refunds, estimated gross profit, expenses, customer payments, cash/non-cash, carts on hold) and balances (customer credit, supplier dues, active customers); plus 7-day trend, recent sales, top medicines, recent returns |
| Point of sale | Barcode/keyboard search, cart, FEFO batch choice, discounts (cashier limit), optional tax, **customer accounts with credit limits**, **split payments**, change, **hold/resume carts**, unique receipt numbers, printable text receipt, double-click protection |
| Customers | Credit limits, outstanding balances, statements, oldest-first payment allocation, archive/restore. Walk-in sales cannot leave a balance |
| Medicines | Add, edit, search (name, generic, brand, barcode), archive/restore, duplicate-barcode protection, per-medicine stock unit and optional pack size |
| Inventory | Stock by **batch** with expiry and cost/price, FEFO selling, adjustments with mandatory reason, recall, quarantine release, movement history |
| Suppliers & purchases | Supplier records, purchase drafts, **receive stock once**, duplicate-invoice protection, cancellation/reversal, supplier payments, **supplier returns / credit notes** |
| Returns | Partial returns and whole-sale cancellations. Refunds never exceed what was paid. **On credit sales the debt is reduced first and only the remainder is paid out.** Returned stock goes to **quarantine** until an admin inspects it |
| Expenses | Rent, salaries, utilities and other operating costs with category, date, method and reference. Included in estimated net profit |
| Cash drawer | Open/close a shift, opening float, paid-in/paid-out adjustments, expected vs counted cash, visible difference. Cash sales, refunds, customer payments, supplier payments and cash expenses are reconciled |
| Reports | Daily sales, sales history, sales by medicine, stock on hand + valuation, low stock, near-expiry/expired, purchases, supplier returns, customer balances, supplier balances, expenses, payments by method, stock movements, estimated profit, audit log. CSV export |
| Users & security | First-run admin setup (no default password), bcrypt hashes, **admin/pharmacist/cashier roles**, permission checks inside every service, lock-out after repeated failures, idle log-out, audit log |
| Settings | Pharmacy details, currency (default `Rs` / PKR), receipt footer, reorder level, near-expiry period, cashier discount limit, tax, backup folder, idle timeout |
| Backup | Verified snapshots (`VACUUM INTO` + integrity check), never overwrites, restore with safety copy |

## Technology

Go · Fyne v2.8 · SQLite via `github.com/mattn/go-sqlite3` (needs CGO) · `golang.org/x/crypto/bcrypt`.
Money is stored as **integer paisa** (no floating point anywhere).

*Why `mattn/go-sqlite3` and not a pure-Go driver?* A pure-Go driver (`modernc.org/sqlite`) avoids one C dependency, but
Fyne already needs a C compiler on every platform, so it adds no new requirement here. It could be swapped in later
(only `internal/infrastructure/database` and `backup` import the driver).

## Supported platforms

Windows 10/11 and Linux (Ubuntu, Pop!_OS, Debian-based). macOS should work but was not a target.

## Prerequisites

You need **Go 1.26 or newer** (the build was verified with Go 1.27.3) and a **C compiler** (required by both Fyne and SQLite).

### Linux (Ubuntu / Pop!_OS)

```bash
sudo apt update
sudo apt install -y gcc pkg-config libgl1-mesa-dev xorg-dev libwayland-dev libxkbcommon-dev wayland-protocols
```

Install Go from <https://go.dev/dl/> and check it:

```bash
go version
```

### Windows

1. Install Go from <https://go.dev/dl/>.
2. Install a 64-bit GCC. The simplest way is [MSYS2](https://www.msys2.org/): open the *MSYS2 UCRT64* terminal and run
   `pacman -S mingw-w64-ucrt-x86_64-gcc`, then add `C:\msys64\ucrt64\bin` to your `PATH`.
3. Check in a new PowerShell: `go version` and `gcc --version`.

Always confirm the current requirements in the official Fyne guide: <https://docs.fyne.io/started/>.

## Get the dependencies, run, build

```bash
cd pharmacy-pos
go mod tidy            # downloads dependencies and writes go.sum (needed once)
go run ./cmd/pharmacy-pos
```

The first build compiles Fyne and SQLite and can take several minutes. Later builds are fast.

```bash
# release build
go build -o bin/pharmacy-pos ./cmd/pharmacy-pos            # Linux
go build -ldflags "-H=windowsgui" -o bin/pharmacy-pos.exe ./cmd/pharmacy-pos   # Windows (no console window)
```

For a packaged app with an icon and installer-style bundle, use the Fyne tool
(`go install fyne.io/tools/cmd/fyne@latest`, then `fyne package -os windows|linux`). See the Fyne documentation.

## Build a release

The version lives in `VERSION`; the build scripts inject it into the binary and `--version` prints it.

```bash
make build                 # bin/pharmacy-pos (Linux)
make build-windows         # bin/pharmacy-pos.exe (run on Windows with GCC available)
make release-linux         # dist/pharmacy-pos-<version>-linux-amd64.tar.gz + SHA-256
make release-windows       # run PowerShell script scripts/build-windows-release.ps1 on Windows
```

The Linux archive contains the binary, `resetpw` recovery tool, desktop entry, icons, README, license and user guide.
The Windows archive contains `pharmacy-pos.exe`, `resetpw.exe`, the README, license and user guide. Pushing a `v*` tag runs
`.github/workflows/release.yml`, which builds both archives and attaches them plus checksums to a GitHub release.
Pull requests and pushes to `main` run vet, tests and builds on Linux and Windows through `.github/workflows/ci.yml`.

## Run the tests

```bash
go vet ./...
go test ./...              # all packages
go test -race ./internal/application ./internal/infrastructure/...   # concurrency checks (slow first time)
```

Tests use isolated temporary databases and never touch real data. The GUI tests use Fyne's test driver, so they need no display.
To render every screen to PNG files for a visual check:
`SCREENSHOT_DIR=/tmp/shots go test ./internal/ui -run Screenshots`.

## First run

1. Start the program. Because there are no accounts yet it shows **first-time setup**.
2. Create the administrator (password: 8+ characters with a letter and a digit). **There is no default password.**
3. Log in, then: *Settings* (pharmacy name, currency, tax if your accountant confirms it) → *Suppliers* → *Medicines* →
   *Purchases* (create a draft, then **Receive stock**) → *Users* (add cashiers and pharmacists) → *Point of Sale*.
   Add *Customers* when you want to sell on account, and use *Cash Drawer* at the start and end of each shift.

Try it with sample data without touching your real database:

```bash
go run ./cmd/pharmacy-pos --demo      # uses a SEPARATE database in <data folder>/demo
```

Then log in and press **Load sample medicines and stock** in *Settings*.

## Where your data lives

| OS | Folder |
|---|---|
| Windows | `%AppData%\PharmacyPOS` |
| Linux | `~/.config/PharmacyPOS` |

Override with `--data-dir /some/folder` or the `PHARMACY_POS_DATA_DIR` environment variable. The folder contains
`pharmacy.db` (the database), `logs/`, `backups/` and `receipts/`. The database is created with owner-only permissions.

## Backup and restore

**Back up:** *Backup & Restore → Create backup now*. The copy is written with SQLite's `VACUUM INTO` (safe while the program runs),
verified immediately (integrity check, foreign-key check, schema version) and never overwrites an existing file.
**Copy backups to a USB drive or another computer.** A backup next to the database does not protect you from losing the computer.

**Restore:** *Backup & Restore → select a backup → Restore*. The backup is verified, the restore is scheduled, and when you restart:

1. the backup is verified again,
2. a **safety copy** of the current database is saved as `before-restore-<time>.db` (including uncommitted WAL data),
3. the backup replaces the database atomically.

If the backup fails validation, nothing is changed and you are told why. To restore by hand: close the program, copy a verified backup over
`pharmacy.db` (delete `pharmacy.db-wal` and `pharmacy.db-shm`), and start it again.

## Troubleshooting

| Symptom | Cause / fix |
|---|---|
| `cgo: C compiler "gcc" not found` | Install GCC (see Prerequisites) and reopen the terminal |
| `wayland-client-core.h: No such file` (Linux) | `sudo apt install libwayland-dev libxkbcommon-dev wayland-protocols` |
| `missing go.sum entry` | Run `go mod tidy` once |
| Window does not open on a server / over SSH | Fyne needs a graphical session |
| `Fyne error: failed to watch theme settings … dbus-launch` | Harmless on minimal Linux installs |
| "database is locked" | Another copy of the program is using the same data folder |
| Forgot the admin password | There is no recovery by design. Restore a backup made when you knew a password, or ask the developer to reset it directly in the database |
| Locked out after wrong passwords | Wait 5 minutes |

## Known limitations

* Single computer, single pharmacy; one database file. No multi-till network mode.
* Customer credit is tracked per sale; there is no store-credit balance, so overpayment is refused.
* The cash drawer reconciles recorded cash movements only. It does not open a physical drawer or integrate with a printer.
* Stock is counted in whole stock units. Pack sizes are a convenience for purchase entry; a pack cost that does not divide evenly into units must be entered per unit.
* "Card", "mobile wallet" and "other" only **record** how the customer paid. Nothing is processed online.
* Receipts are plain text. **Print to default printer** uses CUPS `lp` on Linux/macOS and PowerShell `Out-Printer` on Windows; if no printer tool is available, use **Save and open receipt** to print manually. Raw ESC/POS thermal-printer drivers, cash-drawer kick and logo/QR printing are not included.
* No patient records, prescription capture, controlled-drug registers or e-prescription features.
* Selling price is per batch; there is no price-list or promotion engine.
* Reports are operational summaries, not accounting statements.
* Not verified on real Windows hardware, with a real printer, barcode scanner or on Pop!_OS. See [docs/PRODUCTION_READINESS.md](docs/PRODUCTION_READINESS.md).

## More documentation

* [docs/USER_GUIDE.md](docs/USER_GUIDE.md): everyday workflows
* [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md): layers, package map, database diagram, key design decisions
* [docs/PRODUCTION_READINESS.md](docs/PRODUCTION_READINESS.md): security notes and what must be done before real use
