package ui

import (
	"fmt"
	"strconv"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"pharmacy-pos/internal/application"
	"pharmacy-pos/internal/domain"
	"pharmacy-pos/internal/infrastructure/repository"
	"pharmacy-pos/internal/money"
)

func purchaseStatusLabel(status domain.PurchaseStatus) string {
	switch status {
	case domain.PurchaseDraft:
		return "Draft"
	case domain.PurchaseReceived:
		return "Received"
	case domain.PurchaseCancelled:
		return "Cancelled"
	default:
		return string(status)
	}
}

func purchasePaymentLabel(status domain.PaymentStatus) string {
	switch status {
	case domain.PayPaid:
		return "Paid"
	case domain.PayPartial:
		return "Partially paid"
	case domain.PayUnpaid:
		return "Unpaid"
	default:
		return string(status)
	}
}

func newInfoDialog(u *UI, heading string, content fyne.CanvasObject, size fyne.Size) dialog.Dialog {
	d := dialog.NewCustom(heading, "Close", content, u.win)
	d.Resize(size)
	return d
}

func (u *UI) purchasesScreen() fyne.CanvasObject {
	const (
		colStatus  = 4
		colPayment = 9
	)
	purWidths := []float32{85, 90, 96, 100, 110, 96, 70, 72, 96, 130}
	table := newDataTable([]string{"Purchase", "Date", "Supplier", "Invoice", "Status", "Total", "Returned", "Paid", "Balance", "Payment"}, purWidths)
	table.SetColumnAlignments([]fyne.TextAlign{fyne.TextAlignLeading, fyne.TextAlignLeading, fyne.TextAlignLeading, fyne.TextAlignLeading, fyne.TextAlignLeading, fyne.TextAlignTrailing, fyne.TextAlignTrailing, fyne.TextAlignTrailing, fyne.TextAlignTrailing, fyne.TextAlignLeading})
	table.SetFlexibleColumns(purWidths, []float32{1, 0, 2.5, 1, 0, 0, 0, 0, 0, 0})
	var list []domain.Purchase
	table.styleCell = func(row, col int, text string) cellStyle {
		st := cellStyle{text: text}
		if row < 0 || row >= len(list) {
			return st
		}
		switch col {
		case colStatus:
			switch list[row].Status {
			case domain.PurchaseReceived:
				st.importance, st.badge = widget.SuccessImportance, theme.ColorNameSuccess
			case domain.PurchaseCancelled:
				st.importance, st.badge = widget.DangerImportance, theme.ColorNameError
			}
		case colPayment:
			switch list[row].PaymentStatus {
			case domain.PayPaid:
				st.importance, st.badge = widget.SuccessImportance, theme.ColorNameSuccess
			case domain.PayPartial:
				st.importance, st.badge = widget.WarningImportance, theme.ColorNameWarning
			case domain.PayUnpaid:
				st.importance, st.badge = widget.DangerImportance, theme.ColorNameError
			}
		}
		st.bold = st.badge != ""
		return st
	}
	state := emptyState("No purchases yet", "Use New purchase to record a supplier invoice. Receive it after the goods arrive.")
	state.Hide()
	var updateActions func()
	reload := func() {
		ps, err := u.app.ListPurchases(u.ctx(), u.token, repository.PurchaseFilter{})
		if err != nil {
			u.fail(err)
			return
		}
		list = ps
		var rows [][]string
		for _, p := range ps {
			rows = append(rows, []string{p.PurchaseNumber, p.PurchaseDate.Format(domain.DateLayout), p.SupplierName, p.InvoiceNumber,
				purchaseStatusLabel(p.Status), u.fmtMoney(p.Total), u.fmtMoney(p.ReturnedAmount), u.fmtMoney(p.AmountPaid),
				u.fmtMoney(p.Balance()), purchasePaymentLabel(p.PaymentStatus)})
		}
		table.SetRows(rows)
		if len(rows) == 0 {
			table.Hide()
			state.Show()
		} else {
			table.Show()
			state.Hide()
		}
		if updateActions != nil {
			updateActions()
		}
	}
	sel := func() (domain.Purchase, bool) {
		if table.selected < 0 || table.selected >= len(list) {
			u.info("Select a purchase", "Click a row in the table first.")
			return domain.Purchase{}, false
		}
		return list[table.selected], true
	}
	newBtn := widget.NewButton("New purchase", func() { u.purchaseForm(0, reload) })
	newBtn.Importance = widget.HighImportance
	open := widget.NewButton("Open / edit", func() {
		if p, ok := sel(); ok {
			u.purchaseForm(p.ID, reload)
		}
	})
	var openBtn, receiveBtn, payBtn, returnBtn, cancelBtn *widget.Button
	openBtn = open
	receiveBtn = widget.NewButton("Receive stock", func() {
		p, ok := sel()
		if !ok {
			return
		}
		if p.Status != domain.PurchaseDraft {
			u.info("Already processed", fmt.Sprintf("%s is %s. Stock is only added when a draft is received, and only once.", p.PurchaseNumber, p.Status))
			return
		}
		u.confirmAction("Receive stock", fmt.Sprintf("Confirm that the goods on invoice %s from %s have arrived?\n\nThis adds the stock to your inventory and cannot be repeated.", p.InvoiceNumber, p.SupplierName), "Receive stock", func() {
			if _, err := u.app.ReceivePurchase(u.ctx(), u.token, p.ID); err != nil {
				u.fail(err)
				return
			}
			reload()
			u.info("Stock received", "The stock has been added to your inventory.")
		})
	})
	payBtn = widget.NewButton("Record supplier payment", func() {
		p, ok := sel()
		if !ok {
			return
		}
		amt := widget.NewEntry()
		method := widget.NewSelect(methodLabels, nil)
		method.SetSelectedIndex(0)
		ref := widget.NewEntry()
		u.formDialog("Supplier payment", "Record supplier payment", container.New(verticalGapLayout{gap: spaceS},
			widget.NewLabel(fmt.Sprintf("%s: total %s, returned %s, paid %s, balance %s",
				p.PurchaseNumber, u.fmtMoney(p.Total), u.fmtMoney(p.ReturnedAmount), u.fmtMoney(p.AmountPaid), u.fmtMoney(p.Balance()))),
			container.NewVBox(fieldLabel("Amount paid now"), tall(amt)),
			container.NewVBox(fieldLabel("Method"), tall(method)),
			container.NewVBox(fieldLabel("Reference"), tall(ref))),
			fyne.NewSize(480, 300), func() error {
				m, err := parseMoneyField("amount", amt.Text)
				if err != nil {
					return err
				}
				i := method.SelectedIndex()
				if i < 0 || i >= len(methodValues) {
					return fmt.Errorf("choose a payment method")
				}
				if err := u.app.RecordSupplierPaymentDetailed(u.ctx(), u.token, p.ID, m, methodValues[i], ref.Text, ""); err != nil {
					return err
				}
				reload()
				return nil
			})
		u.win.Canvas().Focus(amt)
	})
	returnBtn = widget.NewButton("Return to supplier...", func() {
		if p, ok := sel(); ok {
			u.purchaseReturnDialog(p, reload)
		}
	})
	returnsBtn := widget.NewButton("Supplier returns", u.purchaseReturnsDialog)
	cancelBtn = widget.NewButton("Cancel purchase", func() {
		p, ok := sel()
		if !ok {
			return
		}
		reason := widget.NewMultiLineEntry()
		u.formDialog("Cancel purchase", "Cancel purchase", container.New(verticalGapLayout{gap: spaceS},
			widget.NewLabel(p.PurchaseNumber+" ("+purchaseStatusLabel(p.Status)+")"),
			hint("A received purchase can only be cancelled if none of its stock has been sold or adjusted."),
			container.NewVBox(fieldLabel("Reason"), reason)), fyne.NewSize(460, 300), func() error {
			if err := u.app.CancelPurchase(u.ctx(), u.token, p.ID, reason.Text); err != nil {
				return err
			}
			reload()
			return nil
		})
		u.win.Canvas().Focus(reason)
	})
	updateActions = func() {
		has := table.selected >= 0 && table.selected < len(list)
		var p domain.Purchase
		if has {
			p = list[table.selected]
		}
		openBtn.Enable()
		receiveBtn.Disable()
		payBtn.Disable()
		returnBtn.Disable()
		cancelBtn.Disable()
		if !has {
			openBtn.Disable()
			return
		}
		if p.Status == domain.PurchaseDraft {
			receiveBtn.Enable()
		} else {
			receiveBtn.Disable()
		}
		if p.Status == domain.PurchaseReceived && p.Balance() > 0 {
			payBtn.Enable()
		} else {
			payBtn.Disable()
		}
		if p.Status == domain.PurchaseReceived {
			returnBtn.Enable()
		} else {
			returnBtn.Disable()
		}
		if p.Status == domain.PurchaseCancelled {
			cancelBtn.Disable()
		} else {
			cancelBtn.Enable()
		}
	}
	table.onSelect = func(int) { updateActions() }
	// Supplier returns are a global history view and do not depend on row selection.
	reload()
	updateActions()
	actions := container.NewHBox(tall(openBtn), tall(receiveBtn), tall(payBtn), tall(returnBtn), tall(returnsBtn), tall(cancelBtn))
	filterPanel := surfaceCardWithPadding(container.New(verticalGapLayout{gap: spaceS},
		actions,
		hint("Saving a purchase only records the invoice. Stock changes when you choose \"Receive stock\". A supplier return sends stock back without deleting the original invoice."),
	), spaceL)
	top := container.New(verticalGapLayout{gap: spaceM}, u.pageHeader("Purchases", tall(newBtn)), filterPanel)
	return container.NewBorder(top, nil, nil, nil, container.NewStack(table, state))
}

// purchaseForm creates or edits a draft purchase. id == 0 means a new one.
func (u *UI) purchaseForm(id int64, onSaved func()) {
	var p domain.Purchase
	if id != 0 {
		var err error
		p, err = u.app.GetPurchase(u.ctx(), u.token, id)
		if err != nil {
			u.fail(err)
			return
		}
		if p.Status != domain.PurchaseDraft {
			u.showPurchaseDetails(p)
			return
		}
	}
	sups, err := u.app.ListSuppliers(u.ctx(), u.token, "", false)
	if err != nil {
		u.fail(err)
		return
	}
	if len(sups) == 0 {
		u.info("Add a supplier first", "Create at least one supplier on the Suppliers screen before recording a purchase.")
		return
	}
	var names []string
	supByName := map[string]int64{}
	seenSup := map[string]int{}
	for _, s := range sups {
		label := s.Name
		seenSup[label]++
		if seenSup[label] > 1 {
			label = fmt.Sprintf("%s #%d", label, s.ID)
		}
		names = append(names, label)
		supByName[label] = s.ID
	}
	supplier := widget.NewSelect(names, nil)
	for label, sid := range supByName {
		if sid == p.SupplierID {
			supplier.SetSelected(label)
			break
		}
	}
	invoice := widget.NewEntry()
	invoice.SetText(p.InvoiceNumber)
	invoice.SetPlaceHolder("supplier's invoice number")
	pdate := u.app.Today()
	if !p.PurchaseDate.IsZero() {
		pdate = p.PurchaseDate
	}
	dateEntry := newDateEntry(pdate)
	discount := widget.NewEntry()
	discount.SetText(p.Discount.String())
	extra := widget.NewEntry()
	extra.SetText(p.AdditionalCosts.String())
	notes := widget.NewEntry()
	notes.SetText(p.Notes)
	items := append([]domain.PurchaseItem(nil), p.Items...)

	itemTable := newDataTable([]string{"Medicine", "Batch", "Expiry", "Qty", "Unit cost", "Unit price", "Line total"}, []float32{210, 90, 100, 70, 90, 90, 100})
	totalLbl := widget.NewLabelWithStyle("", fyne.TextAlignTrailing, fyne.TextStyle{Bold: true})
	var removeItem *widget.Button
	refresh := func() {
		var rows [][]string
		var sub money.Money
		for _, it := range items {
			lt, _ := it.UnitCost.Mul(it.Quantity)
			sub += lt
			rows = append(rows, []string{it.MedicineName, it.BatchNo, it.ExpiryDate.Format(domain.DateLayout), strconv.FormatInt(it.Quantity, 10),
				u.fmtMoney(it.UnitCost), u.fmtMoney(it.UnitPrice), u.fmtMoney(lt)})
		}
		itemTable.SetRows(rows)
		if removeItem != nil {
			removeItem.Disable()
		}
		totalLbl.SetText("Items subtotal: " + u.fmtMoney(sub) + "  (discount and extra costs are applied when saved)")
	}
	refresh()
	addItem := widget.NewButton("Add item", func() {
		u.pickMedicine(func(m domain.Medicine) {
			u.purchaseItemForm(m, func(it domain.PurchaseItem) { items = append(items, it); refresh() })
		})
	})
	removeItem = widget.NewButton("Remove selected item", func() {
		if itemTable.selected >= 0 && itemTable.selected < len(items) {
			items = append(items[:itemTable.selected], items[itemTable.selected+1:]...)
			refresh()
		}
	})
	removeItem.Disable()
	itemTable.onSelect = func(row int) {
		if row >= 0 && row < len(items) {
			removeItem.Enable()
		} else {
			removeItem.Disable()
		}
	}
	head := container.New(verticalGapLayout{gap: spaceS},
		container.NewVBox(fieldLabel("Supplier *"), tall(supplier)),
		container.NewVBox(fieldLabel("Invoice number *"), tall(invoice)),
		container.NewVBox(fieldLabel("Purchase date *"), tall(dateEntry)),
		container.NewVBox(fieldLabel("Discount"), tall(discount)),
		container.NewVBox(fieldLabel("Additional costs"), tall(extra)),
		container.NewVBox(fieldLabel("Notes"), tall(notes)),
	)
	content := container.NewBorder(head, container.NewVBox(totalLbl), nil, nil,
		container.NewBorder(container.NewHBox(tall(addItem), tall(removeItem)), nil, nil, nil, itemTable))
	heading := "New purchase (draft)"
	if id != 0 {
		heading = "Edit " + p.PurchaseNumber + " (draft)"
	}
	u.formDialog(heading, "Save draft", content, fyne.NewSize(900, 640), func() error {
		sid, ok := supByName[supplier.Selected]
		if !ok {
			return fmt.Errorf("choose a supplier")
		}
		d, err := dateValue(dateEntry, "purchase date")
		if err != nil {
			return err
		}
		disc, err := parseMoneyField("discount", orZero(discount.Text))
		if err != nil {
			return err
		}
		ex, err := parseMoneyField("additional costs", orZero(extra.Text))
		if err != nil {
			return err
		}
		p.SupplierID, p.InvoiceNumber, p.PurchaseDate = sid, invoice.Text, d
		p.Discount, p.AdditionalCosts, p.Notes, p.Items = disc, ex, notes.Text, items
		if _, err := u.app.SaveDraftPurchase(u.ctx(), u.token, p); err != nil {
			return err
		}
		onSaved()
		return nil
	})
	u.win.Canvas().Focus(supplier)
}

func orZero(s string) string {
	if s == "" {
		return "0"
	}
	return s
}

func (u *UI) showPurchaseDetails(p domain.Purchase) {
	t := newDataTable([]string{"Medicine", "Batch", "Expiry", "Qty", "Returned", "Unit cost", "Line total"}, []float32{210, 100, 100, 70, 80, 100, 110})
	t.SetColumnAlignments([]fyne.TextAlign{fyne.TextAlignLeading, fyne.TextAlignLeading, fyne.TextAlignLeading, fyne.TextAlignTrailing, fyne.TextAlignTrailing, fyne.TextAlignTrailing, fyne.TextAlignTrailing})
	var rows [][]string
	for _, it := range p.Items {
		rows = append(rows, []string{it.MedicineName, it.BatchNo, it.ExpiryDate.Format(domain.DateLayout), strconv.FormatInt(it.Quantity, 10),
			strconv.FormatInt(it.ReturnedQuantity, 10), u.fmtMoney(it.UnitCost), u.fmtMoney(it.LineTotal)})
	}
	t.SetRows(rows)
	head := widget.NewLabel(fmt.Sprintf("%s, %s, invoice %s, %s. Total %s (discount %s, extra %s), returned %s, paid %s, balance %s.",
		p.PurchaseNumber, p.SupplierName, p.InvoiceNumber, purchaseStatusLabel(p.Status), u.fmtMoney(p.Total), u.fmtMoney(p.Discount),
		u.fmtMoney(p.AdditionalCosts), u.fmtMoney(p.ReturnedAmount), u.fmtMoney(p.AmountPaid), u.fmtMoney(p.Balance())))
	head.Wrapping = fyne.TextWrapWord
	showTable(u, "Purchase "+p.PurchaseNumber, container.NewBorder(head, nil, nil, nil, t), fyne.NewSize(860, 420))
}

// purchaseReturnDialog sends some or all of a received invoice back to the
// supplier. Stock leaves the batch; the invoice history is preserved.
func (u *UI) purchaseReturnDialog(p domain.Purchase, onSaved func()) {
	full, err := u.app.GetPurchase(u.ctx(), u.token, p.ID)
	if err != nil {
		u.fail(err)
		return
	}
	if full.Status != domain.PurchaseReceived {
		u.info("Cannot return yet", "Only a received purchase can be returned to the supplier.")
		return
	}
	entries := map[int64]*widget.Entry{}
	itemFields := []fyne.CanvasObject{}
	var firstEntry *widget.Entry
	for _, it := range full.Items {
		remaining := it.Quantity - it.ReturnedQuantity
		if remaining <= 0 {
			continue
		}
		batchQty := int64(0)
		batches, err := u.app.ListBatches(u.ctx(), u.token, repositoryBatchFilter(it.MedicineID))
		if err != nil {
			u.fail(err)
			return
		}
		for _, b := range batches {
			if b.ID == it.BatchID {
				batchQty = b.Quantity
				break
			}
		}
		e := widget.NewEntry()
		e.SetPlaceHolder("0")
		entries[it.ID] = e
		if firstEntry == nil {
			firstEntry = e
		}
		itemFields = append(itemFields, container.NewVBox(
			fieldLabel(fmt.Sprintf("%s (batch %s, up to %d, in stock %d, %s each)",
				it.MedicineName, it.BatchNo, remaining, batchQty, u.fmtMoney(it.UnitCost))),
			tall(e)))
	}
	if len(entries) == 0 {
		u.info("Nothing to return", "Every line of this purchase has already been returned to the supplier.")
		return
	}
	reason := widget.NewMultiLineEntry()
	reason.SetPlaceHolder("Why is the stock going back?")
	method := widget.NewSelect([]string{
		"Credit note (reduce what we owe)",
		"Cash refund",
		"Card refund",
		"Mobile wallet refund",
		"Other refund",
	}, nil)
	method.SetSelectedIndex(0)
	ref := widget.NewEntry()
	ref.SetPlaceHolder("credit note / refund reference (optional)")
	formContent := []fyne.CanvasObject{
		widget.NewLabel(fmt.Sprintf("%s, %s, total %s, already returned %s.", full.PurchaseNumber, full.SupplierName,
			u.fmtMoney(full.Total), u.fmtMoney(full.ReturnedAmount))),
		hint("Enter the quantity going back. The app refuses more than the batch still has on hand, because sold stock cannot be returned to the supplier."),
	}
	formContent = append(formContent, itemFields...)
	formContent = append(formContent,
		container.NewVBox(fieldLabel("Refund method"), tall(method)),
		container.NewVBox(fieldLabel("Reference"), tall(ref)),
		container.NewVBox(fieldLabel("Reason *"), reason))
	content := container.NewVScroll(container.New(verticalGapLayout{gap: spaceS}, formContent...))
	u.formDialog("Return stock to supplier", "Record return", content, fyne.NewSize(680, 560), func() error {
		var lines []domain.PurchaseReturnLine
		for id, e := range entries {
			if strings.TrimSpace(e.Text) == "" {
				continue
			}
			n, err := parseQty(e.Text)
			if err != nil {
				return err
			}
			if n == 0 {
				continue
			}
			lines = append(lines, domain.PurchaseReturnLine{PurchaseItemID: id, Quantity: n})
		}
		if len(lines) == 0 {
			return fmt.Errorf("enter at least one quantity to return")
		}
		methods := []string{"credit", "cash", "card", "mobile_wallet", "other"}
		i := method.SelectedIndex()
		if i < 0 || i >= len(methods) {
			return fmt.Errorf("choose a refund method")
		}
		pr, err := u.app.ReturnToSupplier(u.ctx(), u.token, application.PurchaseReturnRequest{
			PurchaseID: full.ID, Reason: reason.Text, RefundMethod: methods[i], Reference: ref.Text, Lines: lines,
		})
		if err != nil {
			return err
		}
		onSaved()
		u.info("Supplier return recorded", fmt.Sprintf("%s: %s via %s.", pr.ReturnNumber, u.fmtMoney(pr.RefundAmount), methods[i]))
		return nil
	})
	if firstEntry != nil {
		u.win.Canvas().Focus(firstEntry)
	}
}

func (u *UI) purchaseReturnsDialog() {
	list, err := u.app.ListPurchaseReturns(u.ctx(), u.token, repository.PurchaseReturnFilter{})
	if err != nil {
		u.fail(err)
		return
	}
	table := newDataTable([]string{"Return", "When", "Purchase", "Supplier", "Amount", "Method", "Reference", "Reason"},
		[]float32{110, 140, 110, 190, 110, 100, 150, 240})
	table.SetColumnAlignments([]fyne.TextAlign{fyne.TextAlignLeading, fyne.TextAlignLeading, fyne.TextAlignLeading, fyne.TextAlignLeading,
		fyne.TextAlignTrailing, fyne.TextAlignLeading, fyne.TextAlignLeading, fyne.TextAlignLeading})
	var rows [][]string
	for _, r := range list {
		rows = append(rows, []string{r.ReturnNumber, r.CreatedAt.Local().Format("2006-01-02 15:04"), r.PurchaseNumber,
			r.SupplierName, u.fmtMoney(r.RefundAmount), r.RefundMethod, r.Reference, r.Reason})
	}
	table.SetRows(rows)
	content := fyne.CanvasObject(table)
	if len(rows) == 0 {
		content = emptyState("No supplier returns yet", "Supplier returns will appear here after stock is sent back.")
	}
	showTable(u, "Supplier returns", container.NewBorder(
		hint("Each return reduces the batch quantity and the amount owed on the invoice. The original purchase is never deleted."),
		nil, nil, nil, content), fyne.NewSize(940, 500))
}

// purchaseItemForm collects one invoice line for a chosen medicine.
func (u *UI) purchaseItemForm(m domain.Medicine, add func(domain.PurchaseItem)) {
	batch := widget.NewEntry()
	expiry := newDateEntry(u.app.Today().AddDate(1, 0, 0))
	qty := widget.NewEntry()
	cost := widget.NewEntry()
	price := widget.NewEntry()
	inPacks := widget.NewCheck("", nil)
	packInfo := ""
	fields := []fyne.CanvasObject{
		container.NewVBox(fieldLabel("Batch / lot number *"), tall(batch)),
		container.NewVBox(fieldLabel("Expiry date *"), tall(expiry)),
	}
	if m.UnitsPerPack > 1 {
		packInfo = fmt.Sprintf("1 %s = %d %ss", m.PackName, m.UnitsPerPack, m.StockUnit)
		fields = append(fields, container.NewVBox(fieldLabel("Enter quantity and cost per "+m.PackName), inPacks))
	}
	fields = append(fields,
		container.NewVBox(fieldLabel("Quantity *"), tall(qty)),
		container.NewVBox(fieldLabel("Purchase cost *"), tall(cost)),
		container.NewVBox(fieldLabel("Selling price per "+m.StockUnit+" *"), tall(price)))
	formContent := []fyne.CanvasObject{
		widget.NewLabel(m.Name + " " + m.Strength),
		hint(packInfo + "\nQuantities are stored in " + m.StockUnit + "s."),
	}
	formContent = append(formContent, fields...)
	content := container.NewVScroll(container.New(verticalGapLayout{gap: spaceS}, formContent...))
	u.formDialog("Add purchase item", "Add", content, fyne.NewSize(500, 440), func() error {
		q, err := parseQty(qty.Text)
		if err != nil {
			return fmt.Errorf("quantity: %v", err)
		}
		c, err := parseMoneyField("purchase cost", cost.Text)
		if err != nil {
			return err
		}
		pr, err := parseMoneyField("selling price", price.Text)
		if err != nil {
			return err
		}
		if inPacks.Checked && m.UnitsPerPack > 1 {
			if int64(c)%m.UnitsPerPack != 0 {
				return fmt.Errorf("the pack cost %s cannot be divided exactly into %d units; enter the cost per %s instead", c, m.UnitsPerPack, m.StockUnit)
			}
			q *= m.UnitsPerPack
			c = money.Money(int64(c) / m.UnitsPerPack)
		}
		exp, err := dateValue(expiry, "expiry date")
		if err != nil {
			return err
		}
		it := domain.PurchaseItem{MedicineID: m.ID, MedicineName: m.Name, BatchNo: batch.Text, ExpiryDate: exp, Quantity: q, UnitCost: c, UnitPrice: pr}
		if err := it.Validate(u.app.Today()); err != nil {
			return err
		}
		add(it)
		return nil
	})
	u.win.Canvas().Focus(batch)
}

// pickMedicine shows a searchable list of active medicines.
func (u *UI) pickMedicine(chosen func(domain.Medicine)) {
	search := widget.NewEntry()
	search.SetPlaceHolder("Type to search...")
	table := newDataTable([]string{"Name", "Strength", "Form", "Barcode"}, []float32{240, 100, 100, 130})
	var meds []domain.Medicine
	var dlg dialog.Dialog
	reload := func() {
		list, err := u.app.ListMedicines(u.ctx(), u.token, search.Text, false)
		if err != nil {
			u.fail(err)
			return
		}
		meds = nil
		var rows [][]string
		for _, m := range list {
			meds = append(meds, m.Medicine)
			rows = append(rows, []string{m.Name, m.Strength, m.DosageForm, m.Barcode})
		}
		table.SetRows(rows)
	}
	search.OnChanged = func(string) { reload() }
	table.onSelect = func(row int) {
		if row >= 0 && row < len(meds) {
			m := meds[row]
			dlg.Hide()
			chosen(m)
		}
	}
	reload()
	dlg = newInfoDialog(u, "Choose a medicine", container.NewBorder(search, nil, nil, nil, table), fyne.NewSize(660, 460))
	dlg.Show()
}
