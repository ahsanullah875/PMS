package ui

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"

	"pharmacy-pos/internal/domain"
)

// ---- users -----------------------------------------------------------------

func (u *UI) usersScreen() fyne.CanvasObject {
	table := newDataTable([]string{"Username", "Full name", "Role", "Status", "Last login"}, []float32{150, 220, 100, 100, 170})
	var users []domain.User
	reload := func() {
		list, err := u.app.ListUsers(u.ctx(), u.token)
		if err != nil {
			u.fail(err)
			return
		}
		users = list
		var rows [][]string
		for _, x := range list {
			st, last := "Active", "never"
			if !x.Active {
				st = "Deactivated"
			}
			if !x.LastLoginAt.IsZero() {
				last = x.LastLoginAt.Local().Format("2006-01-02 15:04")
			}
			rows = append(rows, []string{x.Username, x.FullName, string(x.Role), st, last})
		}
		table.SetRows(rows)
	}
	sel := func() (domain.User, bool) {
		if table.selected < 0 || table.selected >= len(users) {
			u.info("Select a user", "Click a row in the table first.")
			return domain.User{}, false
		}
		return users[table.selected], true
	}
	add := widget.NewButton("Add user", func() { u.userForm(domain.User{}, reload) })
	add.Importance = widget.HighImportance
	edit := widget.NewButton("Edit / deactivate", func() {
		if x, ok := sel(); ok {
			u.userForm(x, reload)
		}
	})
	reset := widget.NewButton("Reset password", func() {
		x, ok := sel()
		if !ok {
			return
		}
		pw := widget.NewPasswordEntry()
		u.formDialog("Reset password for "+x.Username, "Reset", widget.NewForm(widget.NewFormItem("New password", pw)), fyne.NewSize(420, 180), func() error {
			if err := u.app.ResetPassword(u.ctx(), u.token, x.ID, pw.Text); err != nil {
				return err
			}
			u.info("Password reset", "Tell "+x.FullName+" the new password and ask them to change it after logging in.")
			return nil
		})
	})
	reload()
	top := container.NewVBox(u.pageHeader("Users", add), container.NewHBox(edit, reset),
		hint("Administrators manage everything. Pharmacists manage medicines, stock, purchases, returns and customer accounts but cannot manage users, settings, backups or expenses. Cashiers sell, take customer payments and open/close the cash drawer. Users are deactivated, never deleted, so history stays intact."))
	return container.NewBorder(top, nil, nil, nil, table)
}

func (u *UI) userForm(x domain.User, onSaved func()) {
	editing := x.ID != 0
	username := widget.NewEntry()
	username.SetText(x.Username)
	fullName := widget.NewEntry()
	fullName.SetText(x.FullName)
	role := widget.NewSelect([]string{string(domain.RoleCashier), string(domain.RolePharmacist), string(domain.RoleAdmin)}, nil)
	if x.Role != "" {
		role.SetSelected(string(x.Role))
	} else {
		role.SetSelected(string(domain.RoleCashier))
	}
	active := widget.NewCheck("Account is active", nil)
	active.SetChecked(!editing || x.Active)
	pw := widget.NewPasswordEntry()
	items := []*widget.FormItem{widget.NewFormItem("Username *", username), widget.NewFormItem("Full name *", fullName), widget.NewFormItem("Role", role)}
	if editing {
		username.Disable()
		items = append(items, widget.NewFormItem("", active))
	} else {
		items = append(items, widget.NewFormItem("Password *", pw))
	}
	heading := "Add user"
	if editing {
		heading = "Edit user"
	}
	u.formDialog(heading, "Save", widget.NewForm(items...), fyne.NewSize(460, 320), func() error {
		var err error
		if editing {
			err = u.app.UpdateUser(u.ctx(), u.token, x.ID, fullName.Text, domain.Role(role.Selected), active.Checked)
		} else {
			_, err = u.app.CreateUser(u.ctx(), u.token, username.Text, fullName.Text, pw.Text, domain.Role(role.Selected))
		}
		if err != nil {
			return err
		}
		onSaved()
		return nil
	})
}

// ---- settings --------------------------------------------------------------

func (u *UI) settingsScreen() fyne.CanvasObject {
	s, err := u.app.GetSettings(u.ctx(), u.token)
	if err != nil {
		u.fail(err)
		return widget.NewLabel("")
	}
	name, addr, phone, cur, footer := widget.NewEntry(), widget.NewEntry(), widget.NewEntry(), widget.NewEntry(), widget.NewEntry()
	name.SetText(s.PharmacyName)
	addr.SetText(s.Address)
	phone.SetText(s.Phone)
	cur.SetText(s.CurrencySymbol)
	footer.SetText(s.ReceiptFooter)
	reorder := widget.NewEntry()
	reorder.SetText(strconv.FormatInt(s.DefaultReorderThreshold, 10))
	nearDays := widget.NewEntry()
	nearDays.SetText(strconv.Itoa(s.NearExpiryDays))
	discount := widget.NewEntry()
	discount.SetText(pctText(s.CashierMaxDiscountBP))
	taxOn := widget.NewCheck("Charge tax on sales", nil)
	taxOn.SetChecked(s.TaxEnabled)
	taxName := widget.NewEntry()
	taxName.SetText(s.TaxName)
	taxRate := widget.NewEntry()
	taxRate.SetText(pctText(s.TaxRateBP))
	backupDir := widget.NewEntry()
	backupDir.SetText(s.BackupDir)
	backupDir.SetPlaceHolder("Leave empty for default backups folder")
	timeout := widget.NewEntry()
	timeout.SetText(strconv.Itoa(s.SessionTimeoutMinutes))
	autoOn := widget.NewCheck("Make a verified backup automatically once a day", nil)
	autoOn.SetChecked(s.AutoBackupEnabled)
	autoKeep := widget.NewEntry()
	autoKeep.SetText(strconv.Itoa(s.AutoBackupKeep))

	save := widget.NewButton("Save settings", func() {
		ns := s
		ns.PharmacyName, ns.Address, ns.Phone, ns.CurrencySymbol, ns.ReceiptFooter = name.Text, addr.Text, phone.Text, cur.Text, footer.Text
		ns.BackupDir = backupDir.Text
		var err error
		if ns.DefaultReorderThreshold, err = parseQty(reorder.Text); err != nil {
			u.fail(fmt.Errorf("default reorder threshold: %v", err))
			return
		}
		days, err := parseQty(nearDays.Text)
		if err != nil {
			u.fail(fmt.Errorf("near-expiry days: %v", err))
			return
		}
		ns.NearExpiryDays = int(days)
		if ns.CashierMaxDiscountBP, err = parsePercentBP(discount.Text); err != nil {
			u.fail(fmt.Errorf("cashier discount limit: %v", err))
			return
		}
		ns.TaxEnabled, ns.TaxName = taxOn.Checked, taxName.Text
		if ns.TaxRateBP, err = parsePercentBP(taxRate.Text); err != nil {
			u.fail(fmt.Errorf("tax rate: %v", err))
			return
		}
		mins, err := parseQty(timeout.Text)
		if err != nil {
			u.fail(fmt.Errorf("session timeout: %v", err))
			return
		}
		ns.SessionTimeoutMinutes = int(mins)
		keep, err := parseQty(autoKeep.Text)
		if err != nil {
			u.fail(fmt.Errorf("automatic backups to keep: %v", err))
			return
		}
		ns.AutoBackupEnabled, ns.AutoBackupKeep = autoOn.Checked, int(keep)
		if err := u.app.SaveSettings(u.ctx(), u.token, ns); err != nil {
			u.fail(err)
			return
		}
		u.reloadSettings()
		u.info("Saved", "Settings saved.")
	})
	save.Importance = widget.HighImportance
	form := widget.NewForm(
		widget.NewFormItem("Pharmacy name", name), widget.NewFormItem("Address", addr), widget.NewFormItem("Phone", phone),
		widget.NewFormItem("Currency symbol", cur), widget.NewFormItem("Receipt footer", footer),
		widget.NewFormItem("Default reorder threshold", reorder), widget.NewFormItem("Near-expiry alert (days)", nearDays),
		widget.NewFormItem("Cashier max discount (%)", discount),
		widget.NewFormItem("Tax", taxOn), widget.NewFormItem("Tax name", taxName), widget.NewFormItem("Tax rate (%)", taxRate),
		widget.NewFormItem("Backup folder", backupDir),
		widget.NewFormItem("Idle log-out (minutes)", timeout),
		widget.NewFormItem("Automatic backups", autoOn), widget.NewFormItem("Automatic backups to keep", autoKeep))
	taxNote := hint("Tax is off by default. Whether and how tax applies to medicines depends on your location and product type. " +
		"Confirm the correct treatment with a qualified accountant or tax adviser before turning it on. " +
		"Settings cannot disable stock, expiry or payment checks.")
	backupNote := hint("Automatic backups run when the program starts and exits, at most once per day. " +
		"They go to the backup folder with names starting auto-, are verified like manual backups, and only the newest ones are kept. " +
		"Manual backups are never deleted. A backup on this computer does not protect you from disk failure or theft: copy backups to a USB drive or another computer.")
	bottom := container.NewVBox(taxNote, backupNote)
	if u.demo {
		demoBtn := widget.NewButton("Load one year of sample data (demo database only)", func() {
			u.confirm("Load demo data", "Add a complete sample business year to this DEMO database: medicines, stock, suppliers, purchases, customers, sales, returns, expenses, payments and cash sessions.\n(Your real database is separate and is not touched.)", func() {
				if err := u.app.SeedDemoData(u.ctx(), u.token); err != nil {
					u.fail(err)
					return
				}
				u.info("Demo data loaded", "One year of sample data was added. Open Reports, Medicines or Point of Sale to try it.")
			})
		})
		bottom.Add(demoBtn)
	}
	return container.NewBorder(u.pageHeader("Settings", save), bottom, nil, nil, container.NewVScroll(form))
}

func pctText(bp int64) string {
	if bp%100 == 0 {
		return strconv.FormatInt(bp/100, 10)
	}
	return fmt.Sprintf("%d.%02d", bp/100, bp%100)
}

// parsePercentBP turns "17" or "17.5" into basis points (1750).
func parsePercentBP(s string) (int64, error) {
	m, err := moneyParse(s)
	if err != nil {
		return 0, errors.New("enter a percentage such as 5 or 17.5")
	}
	return int64(m), nil // "17.5" parses as 1750 (hundredths), which is exactly basis points
}

// ---- backup and restore ----------------------------------------------------

func (u *UI) backupScreen() fyne.CanvasObject {
	dir, _ := u.app.BackupDir(u.ctx())
	dirLbl := widget.NewLabel("Backup folder: " + dir)
	dirLbl.Wrapping = fyne.TextWrapWord
	autoText := "Automatic backup: off (change it in Settings)"
	if s, err := u.app.GetSettings(u.ctx(), u.token); err == nil && s.AutoBackupEnabled {
		autoText = fmt.Sprintf("Automatic backup: on (once a day at start and exit, keeping the newest %d)", s.AutoBackupKeep)
	}
	autoLbl := widget.NewLabel(autoText)
	autoLbl.Wrapping = fyne.TextWrapWord
	table := newDataTable([]string{"Backup file", "Size", "Created"}, []float32{360, 100, 170})
	var files []string
	reload := func() {
		list, err := u.app.ListBackups(u.ctx(), u.token)
		if err != nil {
			u.fail(err)
			return
		}
		files = list
		var rows [][]string
		for _, f := range list {
			size, mod := "?", "?"
			if st, err := os.Stat(f); err == nil {
				size = fmt.Sprintf("%.1f MB", float64(st.Size())/1048576)
				mod = st.ModTime().Format("2006-01-02 15:04")
			}
			rows = append(rows, []string{filepath.Base(f), size, mod})
		}
		table.SetRows(rows)
	}

	status := widget.NewLabel("")
	status.Wrapping = fyne.TextWrapWord
	backupBtn := widget.NewButton("Create backup now", nil)
	backupBtn.Importance = widget.HighImportance
	backupBtn.OnTapped = func() {
		backupBtn.Disable()
		prog := dialog.NewProgressInfinite("Backup", "Creating and verifying the backup...", u.win)
		prog.Show()
		go func() { // keep the window responsive while the copy is written and verified
			path, err := u.app.CreateBackup(u.ctx(), u.token)
			fyne.Do(func() {
				prog.Hide()
				backupBtn.Enable()
				if err != nil {
					u.fail(err)
					return
				}
				status.SetText("Backup created and verified: " + path)
				reload()
			})
		}()
	}
	restoreBtn := widget.NewButton("Restore selected backup...", func() {
		if table.selected < 0 || table.selected >= len(files) {
			u.info("Select a backup", "Click a backup file in the list first.")
			return
		}
		path := files[table.selected]
		u.confirm("Restore backup", "Restore "+filepath.Base(path)+"?\n\n"+
			"The backup is checked first. The restore happens when the program restarts. Everything entered after this backup was made will be replaced, "+
			"but a safety copy of your current data is kept in the data folder.\n\nContinue?", func() {
			if err := u.app.ScheduleRestore(u.ctx(), u.token, path); err != nil {
				u.fail(err)
				return
			}
			d := dialog.NewInformation("Restart required", "The backup is verified and will be restored when the program starts next.\nClose the program now and open it again.", u.win)
			d.SetOnClosed(func() { u.fyneApp.Quit() })
			d.Show()
		})
	})
	reload()
	help := hint("Make a backup regularly (for example at the end of each day) and copy the files to a USB drive or another computer. " +
		"A backup on the same computer does not protect you if the computer is lost or its disk fails. Backups are never overwritten, and each one is checked right after it is written. " +
		"Automatic backups (auto-...) and manual backups (pharmacy-pos-...) can both be restored from this list.")
	top := container.NewVBox(u.pageHeader("Backup & Restore", backupBtn), dirLbl, autoLbl, container.NewHBox(restoreBtn), status, help)
	return container.NewBorder(top, nil, nil, nil, table)
}
