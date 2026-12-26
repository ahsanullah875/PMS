# CLAUDE.md

## Project
Pharmacy POS: an offline desktop point-of-sale and inventory program for one pharmacy at one location, intended for Life Pharmacy.

Status: v1.0.0 release candidate for a pilot. **Not approved for real pharmacy use** until legal/regulatory review, real-hardware testing and user acceptance testing are complete.

Read when relevant:
- `docs/ARCHITECTURE.md` before structural changes
- `docs/PRODUCTION_READINESS.md` before release work
- `docs/USER_GUIDE.md` when workflows change (keep it updated)

## Stack
- Go 1.26+, with a C compiler (CGO)
- UI: Fyne v2.8
- Database: SQLite via `github.com/mattn/go-sqlite3`
- Passwords: `golang.org/x/crypto/bcrypt`
- Targets: Windows 10/11 and Debian-based Linux

## Layout
- `cmd/pharmacy-pos`: entry point
- `internal/application`: application services
- `internal/infrastructure`: database access and other outside concerns
- `internal/ui`: Fyne screens
- `VERSION`, `Makefile`, `scripts/`, `.github/workflows/`: build and release

Only the database and backup packages import the SQLite driver.

## Commands
```bash
go run ./cmd/pharmacy-pos --demo      # separate demo database
go vet ./...
go test ./...
go test -race ./internal/application ./internal/infrastructure/...
SCREENSHOT_DIR=/tmp/shots go test ./internal/ui -run Screenshots
make build                            # Linux
make build-windows                    # on Windows with GCC
make release-linux
make release-windows
```

## Rules that must not break
- Money is integer paisa. No floating point.
- Sell batches FEFO. Expired, recalled or quarantined stock must not be sellable.
- Every service checks permissions itself (admin, pharmacist, cashier). Hiding a button is not enough.
- Walk-in sales cannot leave a balance. Enforce credit limits and cashier discount limits.
- Refunds never exceed what was paid. On credit sales, reduce the debt first.
- Returned stock goes to quarantine until an admin inspects it.
- Stock adjustments need a reason. A purchase is received only once.
- Keep audit logging on sensitive actions.
- No default passwords.
- Backups are verified and never overwrite. Restore takes a safety copy first.
- Schema changes must keep existing databases and backups usable.

## Working rules
- Never test against real data (`%AppData%\PharmacyPOS`, `~/.config/PharmacyPOS`). Use `--demo` or `--data-dir`.
- Add tests for any change to money, stock, returns or permissions.
- Run vet and tests before saying a task is done.
- Ask before adding a dependency.

## Not in scope unless asked
Multi-till networking, online payment processing, patient records, e-prescriptions, price lists or promotions, accounting.

## Roadmap to market launch
Tick a box only when it is done and checked. Reviews, the pilot and sales are done by people.

### 1. Clear the release gates
- [ ] Close the open items in `docs/PRODUCTION_READINESS.md`
- [ ] Resolve the password reset conflict: README says there is no recovery, releases ship `resetpw`
- [ ] Legal review: tax and invoicing (including any FBR integration duty), prescription and controlled-drug records (not in the app today)
- [ ] Test on real Windows hardware (and Pop!_OS if used), with a real printer and barcode scanner
- [ ] User acceptance testing with a pharmacist and a cashier

Done when: all are signed off.

### 2. Pilot
- [ ] If typing in medicines and opening stock is too slow, add CSV import (only export is listed)
- [ ] Install, enter settings, count stock with batch and expiry
- [ ] Copy backups off the computer daily
- [ ] Train staff and run beside the current system

Done when: cash and stock match for 14 days in a row.

### 3. Release
- [ ] Make sure `go.sum` is committed, update `VERSION`, push a `v*` tag
- [ ] Windows installer and code signing
- [ ] Test upgrading a copy of a real database
- [ ] Update the user guide

Done when: a new shop can install without a developer.

### 4. Market launch
- [ ] Own product name and branding
- [ ] License and terms of sale
- [ ] Pricing: setup fee plus support
- [ ] Demo video and landing page using demo data
- [ ] Support process, including how to get logs and backups safely
- [ ] Approach pharmacies, with the pilot as a reference (with permission)

Done when: the first paying customer outside the pilot is live.

### 5. After launch, if customers ask
- [ ] ESC/POS thermal printing and cash drawer opening
- [ ] Multi-till network mode
