package ui

import (
	"fmt"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"pharmacy-pos/internal/domain"
	"pharmacy-pos/internal/infrastructure/repository"
)

// ---- inventory -------------------------------------------------------------

func inventoryBatchStatus(b domain.Batch, today time.Time) string {
	if b.Status == domain.BatchAvailable && b.IsExpired(today) {
		return "Expired"
	}
	switch b.Status {
	case domain.BatchAvailable:
		return "Available"
	case domain.BatchQuarantine:
		return "Quarantined"
	case domain.BatchRecalled:
		return "Recalled"
	default:
		return string(b.Status)
	}
}

func inventoryBatchAlert(b domain.Batch, today time.Time, nearExpiryDays int) (string, widget.Importance) {
	switch {
	case b.Status == domain.BatchRecalled:
		return "Recalled: not sellable", widget.DangerImportance
	case b.Status == domain.BatchQuarantine:
		return "Quarantined: inspect", widget.WarningImportance
	case b.IsExpired(today):
		return "Expired: not sellable", widget.DangerImportance
	case b.NearExpiry(today, nearExpiryDays):
		return "Expires soon", widget.WarningImportance
	default:
		return "", widget.MediumImportance
	}
}

func (u *UI) inventoryScreen() fyne.CanvasObject {
	canManage := u.user.Role.Can(domain.PermInventoryManage)
	search := widget.NewEntry()
	search.SetPlaceHolder("Search medicine, batch number or barcode...")
	filters := []string{"All stock on hand", "Expiring soon", "Expired", "Quarantine (returns awaiting inspection)", "Recalled"}
	filter := widget.NewSelect(filters, nil)
	filter.SetSelectedIndex(0)
	if u.inventoryInitialFilter > 0 && u.inventoryInitialFilter < len(filters) {
		filter.SetSelectedIndex(u.inventoryInitialFilter)
	}
	u.inventoryInitialFilter = 0
	invWidths := []float32{125, 75, 92, 70, 42, 132, 66, 72, 150}
	table := newDataTable([]string{"Medicine", "Batch", "Expiry", "Days left", "Qty", "Status", "Cost", "Price", "Alert"}, invWidths)
	aligns := make([]fyne.TextAlign, 9)
	for _, c := range []int{3, 4, 6, 7} {
		aligns[c] = fyne.TextAlignTrailing
	}
	table.SetColumnAlignments(aligns)
	table.SetFlexibleColumns(invWidths, []float32{3, 1, 0, 0, 0, 0, 0, 0, 1.5})
	var batches []domain.Batch
	table.styleCell = func(row, col int, text string) cellStyle {
		st := cellStyle{text: text}
		if row < 0 || row >= len(batches) {
			return st
		}
		b := batches[row]
		switch col {
		case 5:
			switch {
			case b.Status == domain.BatchRecalled:
				st.importance, st.badge = widget.DangerImportance, theme.ColorNameError
			case b.Status == domain.BatchQuarantine:
				st.importance, st.badge = widget.WarningImportance, theme.ColorNameWarning
			case b.Status == domain.BatchAvailable && b.IsExpired(u.app.Today()):
				st.importance, st.badge = widget.DangerImportance, theme.ColorNameError
			case b.Status == domain.BatchAvailable:
				st.importance, st.badge = widget.SuccessImportance, theme.ColorNameSuccess
			}
			st.bold = true
		case 8:
			_, importance := inventoryBatchAlert(b, u.app.Today(), u.settings.NearExpiryDays)
			switch importance {
			case widget.DangerImportance:
				st.importance, st.badge = importance, theme.ColorNameError
			case widget.WarningImportance:
				st.importance, st.badge = importance, theme.ColorNameWarning
			}
			st.bold = st.badge != ""
		}
		return st
	}

	stateMsg := widget.NewLabel("Loading stock...")
	stateMsg.Alignment = fyne.TextAlignCenter
	stateMsg.Wrapping = fyne.TextWrapWord
	stateMsg.Importance = widget.MediumImportance
	stateDetail := widget.NewLabel("")
	stateDetail.Alignment = fyne.TextAlignCenter
	stateDetail.Wrapping = fyne.TextWrapWord
	stateActions := container.NewHBox()
	stateContent := container.NewVBox(stateMsg, stateDetail, container.NewCenter(stateActions))
	stateBox := container.NewCenter(container.NewGridWrap(fyne.NewSize(460, 140), stateContent))
	setState := func(msg, detail string, actions ...fyne.CanvasObject) {
		stateMsg.SetText(msg)
		stateDetail.SetText(detail)
		stateActions.Objects = actions
		stateActions.Refresh()
		stateBox.Refresh()
		table.Hide()
		stateBox.Show()
	}
	hideState := func() {
		stateMsg.SetText("")
		stateDetail.SetText("")
		stateActions.Objects = nil
		stateActions.Refresh()
		table.Show()
		stateBox.Hide()
	}
	clearFilters := func() {
		if search.Text == "" && filter.SelectedIndex() == 0 {
			return
		}
		search.SetText("")
		filter.SetSelectedIndex(0)
	}
	clearBtn := widget.NewButton("Clear filters", func() { clearFilters() })

	var adjustBtn, releaseBtn, recallBtn, priceBtn, historyBtn *widget.Button
	updateActions := func() {
		selected := table.selected >= 0 && table.selected < len(batches)
		for _, button := range []*widget.Button{adjustBtn, releaseBtn, recallBtn, priceBtn, historyBtn} {
			if button == nil {
				continue
			}
			if selected {
				button.Enable()
			} else {
				button.Disable()
			}
		}
	}

	reload := func() {
		f := repository.BatchFilter{Search: search.Text}
		switch filter.SelectedIndex() {
		case 1:
			f.NearExpiryDays = u.settings.NearExpiryDays
		case 2:
			f.ExpiredOnly = true
		case 3:
			f.Status = domain.BatchQuarantine
		case 4:
			f.Status = domain.BatchRecalled
		}
		list, err := u.app.ListBatches(u.ctx(), u.token, f)
		if err != nil {
			u.fail(err)
			return
		}
		batches = list
		table.SetRows(nil)
		now := u.app.Today()
		var rows [][]string
		for _, b := range list {
			days := int(b.ExpiryDate.Sub(now).Hours() / 24)
			alert, _ := inventoryBatchAlert(b, now, u.settings.NearExpiryDays)
			rows = append(rows, []string{b.MedicineName, b.BatchNo, b.ExpiryDate.Format(domain.DateLayout), fmt.Sprintf("%d", days),
				fmt.Sprintf("%d", b.Quantity), inventoryBatchStatus(b, now), u.fmtMoney(b.UnitCost), u.fmtMoney(b.UnitPrice), alert})
		}
		table.SetRows(rows)
		updateActions()
		if len(rows) == 0 {
			setState("No stock matches these filters", "Change the search or filter, or receive a purchase.", tall(clearBtn))
		} else {
			hideState()
		}
	}
	table.onSelect = func(int) { updateActions() }
	search.OnChanged = func(string) { reload() }
	filter.OnChanged = func(string) { reload() }

	selected := func() (domain.Batch, bool) {
		if table.selected < 0 || table.selected >= len(batches) {
			u.info("Select a batch", "Click a row in the table first.")
			return domain.Batch{}, false
		}
		return batches[table.selected], true
	}

	bar := container.NewHBox()
	if canManage {
		adjustBtn = widget.NewButton("Adjust stock", func() {
			if b, ok := selected(); ok {
				u.adjustDialog(b, reload)
			}
		})
		releaseBtn = widget.NewButton("Release quarantine", func() {
			b, ok := selected()
			if !ok {
				return
			}
			note := widget.NewMultiLineEntry()
			note.SetPlaceHolder("e.g. packaging intact, stored correctly")
			u.formDialog("Release quarantined stock", "Release for sale",
				container.New(verticalGapLayout{gap: spaceS},
					widget.NewLabel(fmt.Sprintf("%s, batch %s, %d units", b.MedicineName, b.BatchNo, b.Quantity)),
					hint("Only release returned stock after it has been inspected and found safe to sell again."),
					container.NewVBox(fieldLabel("Inspection result"), note)),
				fyne.NewSize(460, 300), func() error {
					if err := u.app.ApproveRestock(u.ctx(), u.token, b.ID, note.Text); err != nil {
						return err
					}
					reload()
					return nil
				})
			u.win.Canvas().Focus(note)
		})
		recallBtn = widget.NewButton("Recall batch", func() {
			b, ok := selected()
			if !ok {
				return
			}
			reason := widget.NewMultiLineEntry()
			u.formDialog("Recall batch", "Recall",
				container.New(verticalGapLayout{gap: spaceS},
					widget.NewLabel(fmt.Sprintf("%s, batch %s", b.MedicineName, b.BatchNo)),
					hint("A recalled batch can never be sold."),
					container.NewVBox(fieldLabel("Reason"), reason)),
				fyne.NewSize(460, 280), func() error {
					if err := u.app.RecallBatch(u.ctx(), u.token, b.ID, reason.Text); err != nil {
						return err
					}
					reload()
					return nil
				})
			u.win.Canvas().Focus(reason)
		})
		priceBtn = widget.NewButton("Change price", func() {
			b, ok := selected()
			if !ok {
				return
			}
			p := widget.NewEntry()
			p.SetText(b.UnitPrice.String())
			u.formDialog("Change selling price", "Save",
				container.NewVBox(fieldLabel("Price per unit"), tall(p)), fyne.NewSize(380, 180), func() error {
					m, err := parseMoneyField("price", p.Text)
					if err != nil {
						return err
					}
					if err := u.app.SetBatchPrice(u.ctx(), u.token, b.ID, m); err != nil {
						return err
					}
					reload()
					return nil
				})
			u.win.Canvas().Focus(p)
		})
		bar.Objects = []fyne.CanvasObject{tall(adjustBtn), tall(releaseBtn), tall(recallBtn), tall(priceBtn)}
	}
	historyBtn = widget.NewButton("Stock movements for batch", func() {
		b, ok := selected()
		if !ok {
			return
		}
		moves, err := u.app.BatchMovements(u.ctx(), u.token, b.ID)
		if err != nil {
			u.fail(err)
			return
		}
		t := newDataTable([]string{"When", "Type", "Change", "After", "Reason", "User"}, []float32{150, 150, 70, 70, 300, 100})
		var rows [][]string
		for _, m := range moves {
			rows = append(rows, []string{m.CreatedAt.Local().Format("2006-01-02 15:04"), string(m.Kind), fmt.Sprintf("%+d", m.QuantityDelta),
				fmt.Sprintf("%d", m.QuantityAfter), m.Reason, m.Username})
		}
		t.SetRows(rows)
		showTable(u, fmt.Sprintf("Movements: %s, batch %s", b.MedicineName, b.BatchNo), t, fyne.NewSize(900, 420))
	})
	bar.Add(tall(historyBtn))
	updateActions()
	reload()
	filterPanel := surfaceCardWithPadding(container.New(verticalGapLayout{gap: spaceS},
		container.NewBorder(nil, nil, nil,
			container.NewVBox(fieldLabel("Filter"), container.NewGridWrap(fyne.NewSize(340, 44), tall(filter))),
			container.NewVBox(fieldLabel("Search stock"), tall(search))),
		bar,
		hint("Sales always use the batch that expires first (FEFO). Expired, recalled and quarantined stock is never sold."),
	), spaceL)
	top := container.New(verticalGapLayout{gap: spaceM}, u.pageHeader("Inventory"), filterPanel)
	return container.NewBorder(top, nil, nil, nil, container.NewStack(table, stateBox))
}

func showTable(u *UI, heading string, t fyne.CanvasObject, size fyne.Size) {
	d := newInfoDialog(u, heading, t, size)
	d.Show()
}

func (u *UI) adjustDialog(b domain.Batch, onDone func()) {
	delta := widget.NewEntry()
	delta.SetPlaceHolder("e.g. -3 to remove, 5 to add")
	reason := widget.NewMultiLineEntry()
	reason.SetPlaceHolder("e.g. damaged, expired and discarded, count correction")
	u.formDialog("Adjust stock", "Apply adjustment", container.NewVBox(
		widget.NewLabel(fmt.Sprintf("%s, batch %s (currently %d)", b.MedicineName, b.BatchNo, b.Quantity)),
		container.New(verticalGapLayout{gap: spaceS},
			container.NewVBox(fieldLabel("Change (+/-)"), tall(delta)),
			container.NewVBox(fieldLabel("Reason *"), reason)),
		hint("Stock can never go below zero. Every adjustment is recorded with your name."),
	), fyne.NewSize(480, 340), func() error {
		n, err := parseQty(strings.TrimPrefix(delta.Text, "+"))
		if err != nil {
			return fmt.Errorf("change: %v", err)
		}
		if err := u.app.AdjustStock(u.ctx(), u.token, b.ID, n, reason.Text); err != nil {
			return err
		}
		onDone()
		return nil
	})
	u.win.Canvas().Focus(delta)
}

// ---- suppliers -------------------------------------------------------------

func (u *UI) suppliersScreen() fyne.CanvasObject {
	search := widget.NewEntry()
	search.SetPlaceHolder("Search suppliers...")
	showArchived := widget.NewCheck("Show archived", nil)
	const colStatus = 5
	supWidths := []float32{150, 110, 100, 140, 170, 70}
	table := newDataTable([]string{"Name", "Contact person", "Phone", "Email", "Address", "Status"}, supWidths)
	table.SetFlexibleColumns(supWidths, []float32{3, 1.5, 1, 2, 2.5, 0})
	var sups []domain.Supplier
	table.styleCell = func(row, col int, text string) cellStyle {
		st := cellStyle{text: text}
		if col != colStatus || row < 0 || row >= len(sups) {
			return st
		}
		st.bold = true
		if sups[row].Active {
			st.importance, st.badge = widget.SuccessImportance, theme.ColorNameSuccess
		} else {
			st.importance, st.badge = widget.WarningImportance, theme.ColorNameWarning
		}
		return st
	}

	stateMsg := widget.NewLabel("Loading suppliers...")
	stateMsg.Alignment = fyne.TextAlignCenter
	stateMsg.Wrapping = fyne.TextWrapWord
	stateMsg.Importance = widget.MediumImportance
	stateDetail := widget.NewLabel("")
	stateDetail.Alignment = fyne.TextAlignCenter
	stateDetail.Wrapping = fyne.TextWrapWord
	stateActions := container.NewHBox()
	stateContent := container.New(verticalGapLayout{gap: spaceS}, stateMsg, stateDetail, container.NewCenter(stateActions))
	stateBox := container.NewCenter(container.NewGridWrap(fyne.NewSize(460, 140), stateContent))
	setState := func(msg, detail string, actions ...fyne.CanvasObject) {
		stateMsg.SetText(msg)
		stateDetail.SetText(detail)
		stateActions.Objects = actions
		stateActions.Refresh()
		stateBox.Refresh()
		table.Hide()
		stateBox.Show()
	}
	hideState := func() {
		stateMsg.SetText("")
		stateDetail.SetText("")
		stateActions.Objects = nil
		stateActions.Refresh()
		table.Show()
		stateBox.Hide()
	}
	clearBtn := widget.NewButton("Clear search", func() {
		if search.Text != "" {
			search.SetText("")
		}
	})

	var reload func()
	addSupplier := func() *widget.Button {
		button := widget.NewButtonWithIcon("Add supplier", theme.ContentAddIcon(), func() {
			u.supplierForm(domain.Supplier{}, reload)
		})
		button.Importance = widget.HighImportance
		return button
	}
	add := addSupplier()
	emptyAddBtn := addSupplier()

	var editBtn, archiveBtn, historyBtn *widget.Button
	updateActions := func() {
		selected := table.selected >= 0 && table.selected < len(sups)
		if editBtn != nil {
			if selected {
				editBtn.Enable()
			} else {
				editBtn.Disable()
			}
		}
		if historyBtn != nil {
			if selected {
				historyBtn.Enable()
			} else {
				historyBtn.Disable()
			}
		}
		if archiveBtn != nil {
			label := "Archive"
			if selected && !sups[table.selected].Active {
				label = "Restore"
			}
			if archiveBtn.Text != label {
				archiveBtn.SetText(label)
			}
			if selected {
				archiveBtn.Enable()
			} else {
				archiveBtn.Disable()
			}
		}
	}

	reload = func() {
		list, err := u.app.ListSuppliers(u.ctx(), u.token, search.Text, showArchived.Checked)
		if err != nil {
			u.fail(err)
			return
		}
		sups = list
		table.SetRows(nil)
		var rows [][]string
		for _, s := range list {
			st := "Active"
			if !s.Active {
				st = "Archived"
			}
			rows = append(rows, []string{s.Name, s.ContactPerson, s.Phone, s.Email, s.Address, st})
		}
		table.SetRows(rows)
		updateActions()
		if len(rows) == 0 {
			if strings.TrimSpace(search.Text) != "" {
				setState("No suppliers match your search", fmt.Sprintf("No supplier matches %q.", strings.TrimSpace(search.Text)), tall(clearBtn))
			} else {
				setState("No suppliers yet", "Add a supplier to start recording purchases.", tall(emptyAddBtn))
			}
		} else {
			hideState()
		}
	}
	search.OnChanged = func(string) { reload() }
	showArchived.OnChanged = func(bool) { reload() }
	table.onSelect = func(int) { updateActions() }
	sel := func() (domain.Supplier, bool) {
		if table.selected < 0 || table.selected >= len(sups) {
			u.info("Select a supplier", "Click a row in the table first.")
			return domain.Supplier{}, false
		}
		return sups[table.selected], true
	}
	editBtn = widget.NewButton("Edit", func() {
		if s, ok := sel(); ok {
			u.supplierForm(s, reload)
		}
	})
	archiveBtn = widget.NewButton("Archive", func() {
		s, ok := sel()
		if !ok {
			return
		}
		do := func() {
			var err error
			if s.Active {
				err = u.app.ArchiveSupplier(u.ctx(), u.token, s.ID)
			} else {
				err = u.app.RestoreSupplier(u.ctx(), u.token, s.ID)
			}
			if err != nil {
				u.fail(err)
				return
			}
			reload()
		}
		if s.Active {
			u.confirmAction("Archive supplier", fmt.Sprintf("Archive %q? Their purchase history is kept.", s.Name), "Archive supplier", do)
		} else {
			do()
		}
	})
	historyBtn = widget.NewButton("Purchase history", func() {
		s, ok := sel()
		if !ok {
			return
		}
		ps, err := u.app.SupplierPurchases(u.ctx(), u.token, s.ID)
		if err != nil {
			u.fail(err)
			return
		}
		t := newDataTable([]string{"Purchase", "Date", "Invoice", "Status", "Total", "Paid", "Payment"}, []float32{110, 100, 130, 100, 110, 110, 100})
		var rows [][]string
		for _, p := range ps {
			rows = append(rows, []string{p.PurchaseNumber, p.PurchaseDate.Format(domain.DateLayout), p.InvoiceNumber, string(p.Status),
				u.fmtMoney(p.Total), u.fmtMoney(p.AmountPaid), string(p.PaymentStatus)})
		}
		t.SetRows(rows)
		showTable(u, "Purchases from "+s.Name, t, fyne.NewSize(860, 420))
	})
	reload()
	updateActions()
	filterPanel := surfaceCardWithPadding(container.New(verticalGapLayout{gap: spaceS},
		container.NewBorder(nil, nil, nil,
			container.NewGridWrap(fyne.NewSize(145, 44), container.NewCenter(showArchived)),
			container.NewVBox(fieldLabel("Search suppliers"), tall(search))),
		container.NewHBox(tall(editBtn), tall(archiveBtn), tall(historyBtn)),
	), spaceL)
	top := container.New(verticalGapLayout{gap: spaceM},
		u.pageHeader("Suppliers", tall(add)),
		filterPanel,
	)
	return container.NewBorder(top, nil, nil, nil, container.NewStack(table, stateBox))
}

func (u *UI) supplierForm(s domain.Supplier, onSaved func()) {
	editing := s.ID != 0
	name, contact, phone, email, address := widget.NewEntry(), widget.NewEntry(), widget.NewEntry(), widget.NewEntry(), widget.NewEntry()
	notes := widget.NewMultiLineEntry()
	name.SetText(s.Name)
	contact.SetText(s.ContactPerson)
	phone.SetText(s.Phone)
	email.SetText(s.Email)
	address.SetText(s.Address)
	notes.SetText(s.Notes)
	heading := "Add supplier"
	if editing {
		heading = "Edit supplier"
	}
	content := container.NewVScroll(container.New(verticalGapLayout{gap: spaceM},
		container.NewVBox(fieldLabel("Name *"), tall(name)),
		container.NewVBox(fieldLabel("Contact person"), tall(contact)),
		container.NewVBox(fieldLabel("Phone"), tall(phone)),
		container.NewVBox(fieldLabel("Email"), tall(email)),
		container.NewVBox(fieldLabel("Address"), tall(address)),
		container.NewVBox(fieldLabel("Notes"), notes),
	))
	u.formDialog(heading, "Save", content, fyne.NewSize(520, 440), func() error {
		s.Name, s.ContactPerson, s.Phone, s.Email, s.Address, s.Notes = name.Text, contact.Text, phone.Text, email.Text, address.Text, notes.Text
		var err error
		if editing {
			err = u.app.UpdateSupplier(u.ctx(), u.token, s)
		} else {
			_, err = u.app.CreateSupplier(u.ctx(), u.token, s)
		}
		if err != nil {
			return err
		}
		onSaved()
		return nil
	})
	u.win.Canvas().Focus(name)
}

func repositoryBatchFilter(medicineID int64) repository.BatchFilter {
	return repository.BatchFilter{MedicineID: medicineID}
}
