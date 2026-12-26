package ui

import (
	"fmt"
	"strconv"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"

	"pharmacy-pos/internal/application"
	"pharmacy-pos/internal/domain"
	"pharmacy-pos/internal/infrastructure/repository"
	"pharmacy-pos/internal/money"
)

func newInfoDialog(u *UI, heading string, content fyne.CanvasObject, size fyne.Size) dialog.Dialog {
	d := dialog.NewCustom(heading, "Close", content, u.win)
	d.Resize(size)
	return d
}

func (u *UI) purchasesScreen() fyne.CanvasObject {
	table := newDataTable([]string{"Purchase", "Date", "Supplier", "Invoice", "Status", "Total", "Returned", "Paid", "Balance", "Payment"},
		[]float32{110, 100, 190, 130, 100, 110, 100, 100, 100, 100})
	var list []domain.Purchase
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
				string(p.Status), u.fmtMoney(p.Total), u.fmtMoney(p.ReturnedAmount), u.fmtMoney(p.AmountPaid),
				u.fmtMoney(p.Balance()), string(p.PaymentStatus)})
		}
		table.SetRows(rows)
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
	receive := widget.NewButton("Receive stock", func() {
		p, ok := sel()
		if !ok {
			return
		}
		if p.Status != domain.PurchaseDraft {
			u.info("Already processed", fmt.Sprintf("%s is %s. Stock is only added when a draft is received, and only once.", p.PurchaseNumber, p.Status))
			return
		}
		u.confirm("Receive stock", fmt.Sprintf("Confirm that the goods on invoice %s from %s have arrived?\n\nThis adds the stock to your inventory and cannot be repeated.", p.InvoiceNumber, p.SupplierName), func() {
			if _, err := u.app.ReceivePurchase(u.ctx(), u.token, p.ID); err != nil {
				u.fail(err)
				return
			}
			reload()
			u.info("Stock received", "The stock has been added to your inventory.")
		})
	})
	pay := widget.NewButton("Record supplier payment", func() {
		p, ok := sel()
		if !ok {
			return
		}
		amt := widget.NewEntry()
		method := widget.NewSelect(methodLabels, nil)
		method.SetSelectedIndex(0)
		ref := widget.NewEntry()
		u.formDialog("Supplier payment", "Record", container.NewVBox(
			widget.NewLabel(fmt.Sprintf("%s: total %s, returned %s, paid %s, balance %s",
				p.PurchaseNumber, u.fmtMoney(p.Total), u.fmtMoney(p.ReturnedAmount), u.fmtMoney(p.AmountPaid), u.fmtMoney(p.Balance()))),
			widget.NewForm(widget.NewFormItem("Amount paid now", amt), widget.NewFormItem("Method", method), widget.NewFormItem("Reference", ref))),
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
	})
	returnBtn := widget.NewButton("Return to supplier...", func() {
		if p, ok := sel(); ok {
			u.purchaseReturnDialog(p, reload)
		}
	})
	returnsBtn := widget.NewButton("Supplier returns", u.purchaseReturnsDialog)
	cancel := widget.NewButton("Cancel purchase", func() {
		p, ok := sel()
		if !ok {
			return
		}
		reason := widget.NewMultiLineEntry()
		u.formDialog("Cancel purchase", "Cancel purchase", container.NewVBox(
			widget.NewLabel(p.PurchaseNumber+" ("+string(p.Status)+")"),
			hint("A received purchase can only be cancelled if none of its stock has been sold or adjusted."),
			widget.NewLabel("Reason:"), reason), fyne.NewSize(460, 300), func() error {
			if err := u.app.CancelPurchase(u.ctx(), u.token, p.ID, reason.Text); err != nil {
				return err
			}
			reload()
			return nil
		})
	})
	reload()
	top := container.NewVBox(title("Purchases"),
		container.NewHBox(newBtn, open, receive, pay),
		container.NewHBox(returnBtn, returnsBtn, cancel),
		hint("Saving a purchase only records the invoice. Stock changes when you choose \"Receive stock\". A supplier return sends stock back without deleting the original invoice."))
	return container.NewBorder(top, nil, nil, nil, table)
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
	refresh := func() {
		var rows [][]string
		var sub money.Money
		for _, it := range items {
			lt, _ := it.UnitCost.Mul(it.Quantity)
			sub += lt
			rows = append(rows, []string{it.MedicineName, it.BatchNo, it.ExpiryDate.Format(domain.DateLayout), strconv.FormatInt(it.Quantity, 10),
				it.UnitCost.String(), it.UnitPrice.String(), lt.String()})
		}
		itemTable.SetRows(rows)
		totalLbl.SetText("Items subtotal: " + u.fmtMoney(sub) + "  (discount and extra costs are applied when saved)")
	}
	refresh()
	addItem := widget.NewButton("Add item", func() {
		u.pickMedicine(func(m domain.Medicine) {
			u.purchaseItemForm(m, func(it domain.PurchaseItem) { items = append(items, it); refresh() })
		})
	})
	removeItem := widget.NewButton("Remove selected item", func() {
		if itemTable.selected >= 0 && itemTable.selected < len(items) {
			items = append(items[:itemTable.selected], items[itemTable.selected+1:]...)
			refresh()
		}
	})
	head := widget.NewForm(
		widget.NewFormItem("Supplier *", supplier), widget.NewFormItem("Invoice number *", invoice), widget.NewFormItem("Purchase date *", dateEntry),
		widget.NewFormItem("Discount", discount), widget.NewFormItem("Additional costs", extra), widget.NewFormItem("Notes", notes))
	content := container.NewBorder(head, container.NewVBox(totalLbl), nil, nil,
		container.NewBorder(container.NewHBox(addItem, removeItem), nil, nil, nil, itemTable))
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
}

func orZero(s string) string {
	if s == "" {
		return "0"
	}
	return s
}

func (u *UI) showPurchaseDetails(p domain.Purchase) {
	t := newDataTable([]string{"Medicine", "Batch", "Expiry", "Qty", "Returned", "Unit cost", "Line total"}, []float32{210, 100, 100, 70, 80, 100, 110})
	var rows [][]string
	for _, it := range p.Items {
		rows = append(rows, []string{it.MedicineName, it.BatchNo, it.ExpiryDate.Format(domain.DateLayout), strconv.FormatInt(it.Quantity, 10),
			strconv.FormatInt(it.ReturnedQuantity, 10), it.UnitCost.String(), it.LineTotal.String()})
	}
	t.SetRows(rows)
	head := widget.NewLabel(fmt.Sprintf("%s, %s, invoice %s, %s. Total %s (discount %s, extra %s), returned %s, paid %s, balance %s.",
		p.PurchaseNumber, p.SupplierName, p.InvoiceNumber, p.Status, u.fmtMoney(p.Total), u.fmtMoney(p.Discount),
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
	form := widget.NewForm()
	for _, it := range full.Items {
		remaining := it.Quantity - it.ReturnedQuantity
		if remaining <= 0 {
			continue
		}
		batchQty := int64(0)
		if batches, err := u.app.ListBatches(u.ctx(), u.token, repositoryBatchFilter(it.MedicineID)); err == nil {
			for _, b := range batches {
				if b.ID == it.BatchID {
					batchQty = b.Quantity
					break
				}
			}
		}
		e := widget.NewEntry()
		e.SetPlaceHolder("0")
		entries[it.ID] = e
		form.Append(fmt.Sprintf("%s (batch %s, up to %d, in stock %d, %s each)",
			it.MedicineName, it.BatchNo, remaining, batchQty, u.fmtMoney(it.UnitCost)), e)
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
	content := container.NewVScroll(container.NewVBox(
		widget.NewLabel(fmt.Sprintf("%s, %s, total %s, already returned %s.", full.PurchaseNumber, full.SupplierName,
			u.fmtMoney(full.Total), u.fmtMoney(full.ReturnedAmount))),
		hint("Enter the quantity going back. The app refuses more than the batch still has on hand, because sold stock cannot be returned to the supplier."),
		form,
		widget.NewForm(widget.NewFormItem("Refund method", method), widget.NewFormItem("Reference", ref), widget.NewFormItem("Reason *", reason))))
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
}

func (u *UI) purchaseReturnsDialog() {
	list, err := u.app.ListPurchaseReturns(u.ctx(), u.token, repository.PurchaseReturnFilter{})
	if err != nil {
		u.fail(err)
		return
	}
	table := newDataTable([]string{"Return", "When", "Purchase", "Supplier", "Amount", "Method", "Reference", "Reason"},
		[]float32{110, 140, 110, 190, 110, 100, 150, 240})
	var rows [][]string
	for _, r := range list {
		rows = append(rows, []string{r.ReturnNumber, r.CreatedAt.Local().Format("2006-01-02 15:04"), r.PurchaseNumber,
			r.SupplierName, u.fmtMoney(r.RefundAmount), r.RefundMethod, r.Reference, r.Reason})
	}
	table.SetRows(rows)
	showTable(u, "Supplier returns", container.NewBorder(
		hint("Each return reduces the batch quantity and the amount owed on the invoice. The original purchase is never deleted."),
		nil, nil, nil, table), fyne.NewSize(940, 500))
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
	rows := []*widget.FormItem{
		widget.NewFormItem("Batch / lot number *", batch), widget.NewFormItem("Expiry date *", expiry),
	}
	if m.UnitsPerPack > 1 {
		packInfo = fmt.Sprintf("1 %s = %d %ss", m.PackName, m.UnitsPerPack, m.StockUnit)
		rows = append(rows, widget.NewFormItem("Enter quantity and cost per "+m.PackName, inPacks))
	}
	rows = append(rows,
		widget.NewFormItem("Quantity *", qty),
		widget.NewFormItem("Purchase cost *", cost),
		widget.NewFormItem("Selling price per "+m.StockUnit+" *", price))
	content := container.NewVBox(widget.NewLabel(m.Name+" "+m.Strength), hint(packInfo+"\nQuantities are stored in "+m.StockUnit+"s."), widget.NewForm(rows...))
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
