package ui

import (
	"fmt"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"

	"pharmacy-pos/internal/domain"
	"pharmacy-pos/internal/infrastructure/repository"
)

// ---- inventory -------------------------------------------------------------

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
	table := newDataTable([]string{"Medicine", "Batch", "Expiry", "Days left", "Qty", "Status", "Cost", "Price", "Alert"},
		[]float32{230, 110, 100, 80, 70, 100, 90, 90, 160})
	aligns := make([]fyne.TextAlign, 9)
	for _, c := range []int{3, 4, 6, 7} {
		aligns[c] = fyne.TextAlignTrailing
	}
	table.SetColumnAlignments(aligns)
	var batches []domain.Batch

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
		now := u.app.Today()
		var rows [][]string
		for _, b := range list {
			alert := ""
			days := int(b.ExpiryDate.Sub(now).Hours() / 24)
			switch {
			case b.Status == domain.BatchRecalled:
				alert = "RECALLED: not sellable"
			case b.Status == domain.BatchQuarantine:
				alert = "Quarantined: inspect"
			case b.IsExpired(now):
				alert = "EXPIRED: not sellable"
			case b.NearExpiry(now, u.settings.NearExpiryDays):
				alert = "Expires soon"
			}
			rows = append(rows, []string{b.MedicineName, b.BatchNo, b.ExpiryDate.Format(domain.DateLayout), fmt.Sprintf("%d", days),
				fmt.Sprintf("%d", b.Quantity), string(b.Status), b.UnitCost.String(), b.UnitPrice.String(), alert})
		}
		table.SetRows(rows)
		if len(rows) == 0 {
			setState("No stock matches these filters", "Change the search or filter, or receive a purchase.", clearBtn)
		} else {
			hideState()
		}
	}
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
		adjust := widget.NewButton("Adjust stock", func() {
			if b, ok := selected(); ok {
				u.adjustDialog(b, reload)
			}
		})
		release := widget.NewButton("Release quarantine", func() {
			b, ok := selected()
			if !ok {
				return
			}
			note := widget.NewMultiLineEntry()
			note.SetPlaceHolder("e.g. packaging intact, stored correctly")
			u.formDialog("Release quarantined stock", "Release for sale",
				container.NewVBox(widget.NewLabel(fmt.Sprintf("%s, batch %s, %d units", b.MedicineName, b.BatchNo, b.Quantity)),
					hint("Only release returned stock after it has been inspected and found safe to sell again."), widget.NewLabel("Inspection result:"), note),
				fyne.NewSize(460, 300), func() error {
					if err := u.app.ApproveRestock(u.ctx(), u.token, b.ID, note.Text); err != nil {
						return err
					}
					reload()
					return nil
				})
		})
		recall := widget.NewButton("Recall batch", func() {
			b, ok := selected()
			if !ok {
				return
			}
			reason := widget.NewMultiLineEntry()
			u.formDialog("Recall batch", "Recall",
				container.NewVBox(widget.NewLabel(fmt.Sprintf("%s, batch %s", b.MedicineName, b.BatchNo)),
					hint("A recalled batch can never be sold."), widget.NewLabel("Reason:"), reason),
				fyne.NewSize(460, 280), func() error {
					if err := u.app.RecallBatch(u.ctx(), u.token, b.ID, reason.Text); err != nil {
						return err
					}
					reload()
					return nil
				})
		})
		price := widget.NewButton("Change price", func() {
			b, ok := selected()
			if !ok {
				return
			}
			p := widget.NewEntry()
			p.SetText(b.UnitPrice.String())
			u.formDialog("Change selling price", "Save",
				widget.NewForm(widget.NewFormItem(fmt.Sprintf("Price per %s", "unit"), p)), fyne.NewSize(380, 180), func() error {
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
		})
		bar.Objects = []fyne.CanvasObject{adjust, release, recall, price}
	}
	history := widget.NewButton("Stock movements for batch", func() {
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
	bar.Add(history)
	reload()
	top := container.NewVBox(pageHeader("Inventory"), container.NewBorder(nil, nil, nil, filter, search), bar,
		hint("Sales always use the batch that expires first (FEFO). Expired, recalled and quarantined stock is never sold."))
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
		widget.NewForm(widget.NewFormItem("Change (+/-)", delta), widget.NewFormItem("Reason *", reason)),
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
}

// ---- suppliers -------------------------------------------------------------

func (u *UI) suppliersScreen() fyne.CanvasObject {
	search := widget.NewEntry()
	search.SetPlaceHolder("Search suppliers...")
	showArchived := widget.NewCheck("Show archived", nil)
	table := newDataTable([]string{"Name", "Contact person", "Phone", "Email", "Address", "Status"}, []float32{220, 150, 130, 180, 260, 90})
	var sups []domain.Supplier

	stateMsg := widget.NewLabel("Loading suppliers...")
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
	clearBtn := widget.NewButton("Clear search", func() {
		if search.Text != "" {
			search.SetText("")
		}
	})

	var reload func()
	add := widget.NewButton("Add supplier", func() { u.supplierForm(domain.Supplier{}, reload) })
	add.Importance = widget.HighImportance
	emptyAddBtn := add

	reload = func() {
		list, err := u.app.ListSuppliers(u.ctx(), u.token, search.Text, showArchived.Checked)
		if err != nil {
			u.fail(err)
			return
		}
		sups = list
		var rows [][]string
		for _, s := range list {
			st := "Active"
			if !s.Active {
				st = "Archived"
			}
			rows = append(rows, []string{s.Name, s.ContactPerson, s.Phone, s.Email, s.Address, st})
		}
		table.SetRows(rows)
		if len(rows) == 0 {
			if strings.TrimSpace(search.Text) != "" {
				setState("No suppliers match your search", fmt.Sprintf("No supplier matches %q.", strings.TrimSpace(search.Text)), clearBtn)
			} else {
				setState("No suppliers yet", "Add a supplier to start recording purchases.", emptyAddBtn)
			}
		} else {
			hideState()
		}
	}
	search.OnChanged = func(string) { reload() }
	showArchived.OnChanged = func(bool) { reload() }
	sel := func() (domain.Supplier, bool) {
		if table.selected < 0 || table.selected >= len(sups) {
			u.info("Select a supplier", "Click a row in the table first.")
			return domain.Supplier{}, false
		}
		return sups[table.selected], true
	}
	edit := widget.NewButton("Edit", func() {
		if s, ok := sel(); ok {
			u.supplierForm(s, reload)
		}
	})
	archive := widget.NewButton("Archive / Restore", func() {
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
			u.confirm("Archive supplier", fmt.Sprintf("Archive %q? Their purchase history is kept.", s.Name), do)
		} else {
			do()
		}
	})
	history := widget.NewButton("Purchase history", func() {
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
	top := container.NewVBox(pageHeader("Suppliers", add), container.NewBorder(nil, nil, nil, showArchived, search), container.NewHBox(edit, archive, history))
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
	u.formDialog(heading, "Save", widget.NewForm(
		widget.NewFormItem("Name *", name), widget.NewFormItem("Contact person", contact), widget.NewFormItem("Phone", phone),
		widget.NewFormItem("Email", email), widget.NewFormItem("Address", address), widget.NewFormItem("Notes", notes),
	), fyne.NewSize(520, 440), func() error {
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
}

func repositoryBatchFilter(medicineID int64) repository.BatchFilter {
	return repository.BatchFilter{MedicineID: medicineID}
}
