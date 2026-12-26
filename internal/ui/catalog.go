package ui

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"pharmacy-pos/internal/application"
	"pharmacy-pos/internal/domain"
	"pharmacy-pos/internal/money"
)

func warnMoney(m money.Money) widget.Importance {
	if m > 0 {
		return widget.WarningImportance
	}
	return widget.MediumImportance
}

// ---- dashboard -------------------------------------------------------------

func (u *UI) dashboardScreen() fyne.CanvasObject {
	body := container.NewVBox()
	var load func()
	load = func() {
		d, err := u.app.Dashboard(u.ctx(), u.token)
		if err != nil {
			u.fail(err)
			return
		}
		card := func(titleText, value, note string, imp widget.Importance) fyne.CanvasObject {
			t := widget.NewLabelWithStyle(titleText, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
			t.Wrapping = fyne.TextWrapWord
			v := widget.NewLabelWithStyle(value, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
			v.SizeName = "subHeadingText"
			v.Importance = imp
			content := container.NewVBox(t, v)
			if note != "" {
				n := widget.NewLabel(note)
				n.Wrapping = fyne.TextWrapWord
				content.Add(n)
			}
			return widget.NewCard("", "", content)
		}
		stat := func(titleText, value string, imp widget.Importance) fyne.CanvasObject {
			return card(titleText, value, "", imp)
		}
		alert := func(titleText, value, note string, imp widget.Importance, onTap func()) fyne.CanvasObject {
			return newClickCard(card(titleText, value, note, imp), onTap)
		}
		warn := func(n int) widget.Importance {
			if n > 0 {
				return widget.WarningImportance
			}
			return widget.MediumImportance
		}
		section := func(text string) fyne.CanvasObject {
			return widget.NewLabelWithStyle(text, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
		}

		// Alerts come first so expired and low stock cannot be missed.
		attention := container.NewGridWithColumns(3,
			alert("Expired batches", fmt.Sprintf("%d", d.ExpiredBatches),
				func() string {
					if d.ExpiredBatches > 0 {
						return "Needs attention: click to view"
					}
					return "None expired: click to view"
				}(),
				func() widget.Importance {
					if d.ExpiredBatches > 0 {
						return widget.DangerImportance
					}
					return widget.MediumImportance
				}(), func() {
					u.inventoryInitialFilter = 2
					u.navigate("inventory")
				}),
			alert(fmt.Sprintf("Expiring within %d days", u.settings.NearExpiryDays), fmt.Sprintf("%d", d.NearExpiryBatches),
				func() string {
					if d.NearExpiryBatches > 0 {
						return "Needs attention: click to view"
					}
					return "None expiring soon: click to view"
				}(), warn(d.NearExpiryBatches), func() {
					u.inventoryInitialFilter = 1
					u.navigate("inventory")
				}),
			alert("Low-stock medicines", fmt.Sprintf("%d", d.LowStockCount),
				func() string {
					if d.LowStockCount > 0 {
						return "Needs attention: click to view"
					}
					return "None low: click to view"
				}(), warn(d.LowStockCount), func() {
					u.reportsInitial = "Low-stock medicines"
					u.navigate("reports")
				}),
		)

		todayCards := container.NewGridWithColumns(4,
			stat("Number of sales", fmt.Sprintf("%d", d.TodaySalesCount), widget.MediumImportance),
			stat("Revenue", u.fmtMoney(d.TodayTotal), widget.MediumImportance),
			stat("Refunded today", u.fmtMoney(d.TodayRefunds), widget.MediumImportance),
			stat("Gross profit today", u.fmtMoney(d.TodayProfit), widget.MediumImportance),
			stat("Expenses today", u.fmtMoney(d.TodayExpenses), widget.MediumImportance),
			stat("Customer payments", u.fmtMoney(d.TodayCustomerPayments), widget.MediumImportance),
			stat("Cash / non-cash", u.fmtMoney(d.CashSales)+" / "+u.fmtMoney(d.NonCashSales), widget.MediumImportance),
			stat("Carts on hold", fmt.Sprintf("%d", d.HeldSalesCount), warn(d.HeldSalesCount)),
		)
		balances := container.NewGridWithColumns(3,
			stat("Customer credit outstanding", u.fmtMoney(d.OutstandingCredit), warnMoney(d.OutstandingCredit)),
			stat("Owed to suppliers", u.fmtMoney(d.SupplierPayable), warnMoney(d.SupplierPayable)),
			stat("Active customers", fmt.Sprintf("%d", d.CustomerCount), widget.MediumImportance),
		)

		// Sales trend: a simple text bar per day (scaled to the busiest day).
		var maxTotal int64
		for _, r := range d.Trend {
			if int64(r.Total) > maxTotal {
				maxTotal = int64(r.Total)
			}
		}
		trend := container.NewVBox(widget.NewLabelWithStyle("Last 7 days", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}))
		if maxTotal == 0 {
			trend.Add(hint("No sales recorded in the last 7 days yet. The chart appears once there are sales."))
		} else {
			for _, r := range d.Trend {
				bar := int(float64(r.Total) / float64(maxTotal) * 40)
				lbl := widget.NewLabel(fmt.Sprintf("%s  %s %s", r.Date, strings.Repeat("█", bar), u.fmtMoney(r.Total)))
				lbl.TextStyle = fyne.TextStyle{Monospace: true}
				trend.Add(lbl)
			}
		}

		recent := newDataTable([]string{"Receipt", "Time", "Cashier", "Customer", "Payment", "Total", "Due"}, []float32{110, 140, 120, 160, 90, 100, 90})
		var rows [][]string
		for _, s := range d.Recent {
			customer := s.CustomerName
			if customer == "" {
				customer = "Walk-in"
			}
			rows = append(rows, []string{s.ReceiptNumber, s.CreatedAt.Local().Format("2006-01-02 15:04"), s.CashierName,
				customer, string(s.PaymentStatus), u.fmtMoney(s.Total), u.fmtMoney(s.DueAmount)})
		}
		recent.SetRows(rows)

		topMeds := newDataTable([]string{"Medicine", "Strength", "Units sold", "Units returned", "Revenue at selling price"},
			[]float32{240, 100, 100, 110, 170})
		var mrows [][]string
		for _, m := range d.TopMedicines {
			mrows = append(mrows, []string{m.Name, m.Strength, strconv.FormatInt(m.UnitsSold, 10),
				strconv.FormatInt(m.UnitsReturned, 10), u.fmtMoney(m.GrossRevenue)})
		}
		topMeds.SetRows(mrows)

		returns := newDataTable([]string{"Return", "When", "Kind", "Refund", "Credit applied", "Cash refund", "Reason"},
			[]float32{110, 140, 90, 100, 110, 100, 220})
		var rrows [][]string
		for _, r := range d.RecentReturns {
			rrows = append(rrows, []string{r.ReturnNumber, r.CreatedAt.Local().Format("2006-01-02 15:04"), r.Kind,
				u.fmtMoney(r.RefundAmount), u.fmtMoney(r.CreditApplied), u.fmtMoney(r.CashRefund), r.Reason})
		}
		returns.SetRows(rrows)

		body.Objects = []fyne.CanvasObject{
			section("Needs attention"), attention,
			section("Today"), todayCards,
			section("Balances"), balances,
			trend,
			section("Recent transactions"),
			container.NewGridWrap(fyne.NewSize(780, 260), recent),
			section("Top medicines today"),
			container.NewGridWrap(fyne.NewSize(760, 200), topMeds),
			section("Refunds and returns today"),
			container.NewGridWrap(fyne.NewSize(780, 200), returns),
		}
		body.Refresh()
	}
	load()
	refresh := widget.NewButton("Refresh", load)
	return container.NewBorder(container.NewHBox(title("Dashboard"), spacer(), refresh), nil, nil, nil, container.NewVScroll(body))
}

// ---- medicines -------------------------------------------------------------

type stockLevel int

const (
	stockOK stockLevel = iota
	stockLow
	stockOut
)

func medicineStockLevel(sellable, reorder int64) stockLevel {
	if sellable <= 0 {
		return stockOut
	}
	if reorder > 0 && sellable <= reorder {
		return stockLow
	}
	return stockOK
}

func medicineStatus(active bool, level stockLevel) string {
	base := "Active"
	if !active {
		base = "Archived"
	}
	switch level {
	case stockOut:
		if active {
			return "Out"
		}
		return base + " · Out"
	case stockLow:
		if active {
			return "Low"
		}
		return base + " · Low"
	}
	return base
}

func (u *UI) medicinesScreen() fyne.CanvasObject {
	canManage := u.user.Role.Can(domain.PermMedicinesManage)

	const (
		colName = iota
		colStrength
		colForm
		colGeneric
		colBrand
		colBarcode
		colStock
		colReorder
		colStatus
	)
	cols := []string{"Name", "Strength", "Form", "Generic name", "Brand", "Barcode", "Sellable stock", "Reorder at", "Status"}
	minWidths := []float32{150, 80, 70, 130, 100, 100, 105, 95, 80}
	weights := []float32{3, 0, 0, 2.5, 1, 1, 1, 0, 0}
	aligns := make([]fyne.TextAlign, len(cols))
	aligns[colStock] = fyne.TextAlignTrailing
	aligns[colReorder] = fyne.TextAlignTrailing

	search := widget.NewEntry()
	search.SetPlaceHolder("Search name, generic name, brand or barcode...")
	u.medSearch = search
	showArchived := widget.NewCheck("Show archived", nil)
	table := newDataTable(cols, minWidths)
	table.SetColumnAlignments(aligns)
	table.SetFlexibleColumns(minWidths, weights)

	var meds []domain.Medicine
	var levels []stockLevel
	var reload func()

	table.styleCell = func(row, col int, text string) cellStyle {
		st := cellStyle{text: text}
		if row < 0 || row >= len(levels) {
			return st
		}
		var imp widget.Importance
		var badge fyne.ThemeColorName
		switch levels[row] {
		case stockOut:
			imp, badge = widget.DangerImportance, theme.ColorNameError
		case stockLow:
			imp, badge = widget.WarningImportance, theme.ColorNameWarning
		default:
			return st
		}
		switch col {
		case colStock, colReorder:
			st.bold = true
			st.importance = imp
		case colStatus:
			st.bold = true
			st.importance = imp
			st.badge = badge
		}
		return st
	}

	var editBtn, archiveBtn *widget.Button
	selectedMedicine := func() (domain.Medicine, bool) {
		if table.selected < 0 || table.selected >= len(meds) {
			return domain.Medicine{}, false
		}
		return meds[table.selected], true
	}
	setBtnEnabled := func(b *widget.Button, enabled bool) {
		if b == nil {
			return
		}
		if enabled {
			b.Enable()
		} else {
			b.Disable()
		}
	}
	updateActions := func() {
		m, hasSelection := selectedMedicine()
		setBtnEnabled(editBtn, hasSelection)
		if archiveBtn != nil {
			label := "Archive"
			if hasSelection && !m.Active {
				label = "Restore"
			}
			if archiveBtn.Text != label {
				archiveBtn.SetText(label)
			}
			setBtnEnabled(archiveBtn, hasSelection)
		}
	}

	stateMsg := widget.NewLabel("Loading medicines...")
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

	clearSearch := func() {
		if search.Text == "" {
			return
		}
		search.SetText("")
		u.win.Canvas().Focus(search)
	}
	clearSearchBtn := widget.NewButton("Clear search", clearSearch)
	retryBtn := widget.NewButton("Retry", func() { reload() })
	var emptyAddBtn *widget.Button
	if canManage {
		emptyAddBtn = widget.NewButtonWithIcon("Add medicine", theme.ContentAddIcon(), func() {
			u.medicineForm(domain.Medicine{}, reload)
		})
		emptyAddBtn.Importance = widget.HighImportance
	}

	reload = func() {
		list, err := u.app.ListMedicines(u.ctx(), u.token, search.Text, showArchived.Checked)
		if err != nil {
			if errors.Is(err, domain.ErrUnauthenticated) {
				u.fail(err)
				return
			}
			meds, levels = nil, nil
			table.SetRows(nil)
			updateActions()
			setState("Could not load medicines", application.Friendly(err), retryBtn)
			return
		}
		meds = nil
		levels = nil
		var rows [][]string
		for _, m := range list {
			level := medicineStockLevel(m.SellableQty, m.ReorderThreshold)
			stock := fmt.Sprintf("%d %s", m.SellableQty, m.StockUnit)
			meds = append(meds, m.Medicine)
			levels = append(levels, level)
			rows = append(rows, []string{m.Name, m.Strength, m.DosageForm, m.GenericName, m.Brand,
				m.Barcode, stock, strconv.FormatInt(m.ReorderThreshold, 10), medicineStatus(m.Active, level)})
		}
		table.SetRows(rows)
		updateActions()
		if len(rows) > 0 {
			hideState()
			return
		}
		query := strings.TrimSpace(search.Text)
		if query != "" {
			setState("No medicines match your search",
				fmt.Sprintf("No medicine name, generic name, brand or barcode matches %q.", query), clearSearchBtn)
			return
		}
		if canManage {
			setState("No medicines yet", "Add a medicine to start tracking stock and sales.", emptyAddBtn)
		} else {
			setState("No medicines yet", "Ask an administrator or pharmacist to add the first medicine.")
		}
	}
	search.OnChanged = func(string) { reload() }
	search.OnSubmitted = func(text string) {
		reload()
		// A barcode scanner types the code and presses Enter; select the single
		// match so the item is ready to open.
		if len(meds) == 1 && strings.TrimSpace(text) != "" {
			table.Select(widget.TableCellID{Row: 0, Col: 0})
		}
	}
	showArchived.OnChanged = func(bool) { reload() }

	table.onSelect = func(int) { updateActions() }
	table.onDouble = func(row int) {
		if canManage && row >= 0 && row < len(meds) {
			u.medicineForm(meds[row], reload)
		}
	}
	table.onEnter = func() {
		if !canManage {
			return
		}
		if m, ok := selectedMedicine(); ok {
			u.medicineForm(m, reload)
		}
	}

	bar := container.NewHBox()
	if canManage {
		add := widget.NewButtonWithIcon("Add medicine", theme.ContentAddIcon(), func() {
			u.medicineForm(domain.Medicine{}, reload)
		})
		add.Importance = widget.HighImportance
		editBtn = widget.NewButton("Edit", func() {
			if m, ok := selectedMedicine(); ok {
				u.medicineForm(m, reload)
			}
		})
		archiveBtn = widget.NewButton("Archive", func() {
			m, ok := selectedMedicine()
			if !ok {
				return
			}
			if m.Active {
				u.confirm("Archive medicine",
					fmt.Sprintf("Archive %q?\n\nIt will no longer appear when selling or searching. Past sales and stock history are kept.", m.Name),
					func() {
						if err := u.app.ArchiveMedicine(u.ctx(), u.token, m.ID); err != nil {
							u.fail(err)
							return
						}
						reload()
					})
				return
			}
			if err := u.app.RestoreMedicine(u.ctx(), u.token, m.ID); err != nil {
				u.fail(err)
				return
			}
			reload()
		})
		bar.Objects = []fyne.CanvasObject{add, editBtn, archiveBtn}
	} else {
		bar.Add(hint("View only. Ask an administrator to add or change medicines."))
	}
	updateActions()
	top := container.NewVBox(
		container.NewHBox(title("Medicines"), spacer()),
		container.NewBorder(nil, nil, nil, showArchived, search),
		bar,
	)

	reload()
	return container.NewBorder(top, nil, nil, nil, container.NewStack(table, stateBox))
}

func (u *UI) medicineForm(m domain.Medicine, onSaved func()) {
	editing := m.ID != 0
	name := widget.NewEntry()
	name.SetText(m.Name)
	generic := widget.NewEntry()
	generic.SetText(m.GenericName)
	brand := widget.NewEntry()
	brand.SetText(m.Brand)
	strength := widget.NewEntry()
	strength.SetText(m.Strength)
	strength.SetPlaceHolder("e.g. 500 mg")
	form := widget.NewSelect(domain.DosageForms, nil)
	if m.DosageForm != "" {
		form.SetSelected(m.DosageForm)
	}
	barcode := widget.NewEntry()
	barcode.SetText(m.Barcode)
	barcode.SetPlaceHolder("scan or type (optional)")
	unit := widget.NewEntry()
	unit.SetText(m.StockUnit)
	unit.SetPlaceHolder("tablet, capsule, bottle, vial...")
	perPack := widget.NewEntry()
	if m.UnitsPerPack == 0 {
		m.UnitsPerPack = 1
	}
	perPack.SetText(strconv.FormatInt(m.UnitsPerPack, 10))
	packName := widget.NewEntry()
	packName.SetText(m.PackName)
	packName.SetPlaceHolder("strip, box... (if more than 1 unit per pack)")
	reorder := widget.NewEntry()
	def := m.ReorderThreshold
	if !editing {
		def = u.settings.DefaultReorderThreshold
	}
	reorder.SetText(strconv.FormatInt(def, 10))

	content := container.NewVScroll(widget.NewForm(
		widget.NewFormItem("Name *", name),
		widget.NewFormItem("Generic name", generic),
		widget.NewFormItem("Brand / manufacturer", brand),
		widget.NewFormItem("Strength", strength),
		widget.NewFormItem("Dosage form *", form),
		widget.NewFormItem("Barcode", barcode),
		widget.NewFormItem("Stock unit *", unit),
		widget.NewFormItem("Units per pack", perPack),
		widget.NewFormItem("Pack name", packName),
		widget.NewFormItem("Reorder threshold", reorder),
	))
	heading := "Add medicine"
	if editing {
		heading = "Edit medicine"
	}
	u.formDialog(heading, "Save", content, fyne.NewSize(560, 560), func() error {
		pp, err := parseQty(perPack.Text)
		if err != nil {
			return fmt.Errorf("units per pack: %v", err)
		}
		ro, err := parseQty(reorder.Text)
		if err != nil {
			return fmt.Errorf("reorder threshold: %v", err)
		}
		m.Name, m.GenericName, m.Brand, m.Strength = name.Text, generic.Text, brand.Text, strength.Text
		m.DosageForm, m.Barcode, m.StockUnit = form.Selected, barcode.Text, unit.Text
		m.UnitsPerPack, m.PackName, m.ReorderThreshold = pp, packName.Text, ro
		if editing {
			err = u.app.UpdateMedicine(u.ctx(), u.token, m)
		} else {
			_, err = u.app.CreateMedicine(u.ctx(), u.token, m)
		}
		if err != nil {
			return err
		}
		onSaved()
		return nil
	})
}
