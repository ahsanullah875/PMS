package ui

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"pharmacy-pos/internal/application"
	"pharmacy-pos/internal/domain"
	"pharmacy-pos/internal/money"
)

// ---- dashboard -------------------------------------------------------------

func (u *UI) dashboardScreen() fyne.CanvasObject {
	body := container.New(verticalGapLayout{gap: spaceL})
	var load func()
	load = func() {
		d, err := u.app.Dashboard(u.ctx(), u.token)
		if err != nil {
			u.fail(err)
			return
		}

		revValue := widget.NewLabelWithStyle(u.fmtMoney(d.TodayTotal), fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
		revValue.SizeName = SizeNameKeyFigure
		revValue.Importance = widget.HighImportance
		revValue.Wrapping = fyne.TextWrapWord
		revenueTile := dashboardKPITile("Today's revenue", revValue)

		gpValue := widget.NewLabelWithStyle(u.fmtMoney(d.TodayProfit), fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
		gpValue.SizeName = SizeNameKeyFigure
		gpValue.Wrapping = fyne.TextWrapWord
		profitTile := dashboardKPITile("Gross profit", gpValue)

		scValue := widget.NewLabelWithStyle(fmt.Sprintf("%d", d.TodaySalesCount), fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
		scValue.SizeName = SizeNameKeyFigure
		salesTile := dashboardKPITile("Sales count", scValue)

		cashRow := func(label string, m money.Money) fyne.CanvasObject {
			l := widget.NewLabel(label)
			l.Importance = widget.MediumImportance
			v := widget.NewLabelWithStyle(u.fmtMoney(m), fyne.TextAlignTrailing, fyne.TextStyle{Bold: true})
			v.SizeName = theme.SizeNameCaptionText
			return container.NewHBox(l, layout.NewSpacer(), v)
		}
		cashTile := dashboardKPITile("Cash / non-cash", container.NewVBox(
			cashRow("Cash", d.CashSales),
			cashRow("Non-cash", d.NonCashSales),
		))
		summary := container.New(weightedLayout{
			weights: []float32{1, 1, 1, 1},
			gap:     spaceL,
		}, revenueTile, profitTile, salesTile, cashTile)

		inventoryReview := func(filter int) fyne.CanvasObject {
			if u.navBtns["inventory"] == nil {
				return nil
			}
			b := widget.NewButton("Review", func() {
				u.inventoryInitialFilter = filter
				u.navigate("inventory")
			})
			b.Importance = widget.LowImportance
			return b
		}
		reportsReview := func() fyne.CanvasObject {
			if u.navBtns["reports"] == nil {
				return nil
			}
			b := widget.NewButton("Review", func() {
				u.reportsInitial = "Low-stock medicines"
				u.navigate("reports")
			})
			b.Importance = widget.LowImportance
			return b
		}()

		stockPanel := surfaceCardWithPadding(container.NewVBox(
			dashboardSectionTitle("Stock alerts"),
			dashboardAlertRow("Expired batches", d.ExpiredBatches, widget.DangerImportance, inventoryReview(2)),
			dashboardAlertRow(fmt.Sprintf("Expiring within %d days", u.settings.NearExpiryDays), d.NearExpiryBatches, widget.WarningImportance, inventoryReview(1)),
			dashboardAlertRow("Low-stock medicines", d.LowStockCount, widget.WarningImportance, reportsReview),
		), spaceL)

		// Revenue chart.
		chartBox := container.NewVBox(dashboardSectionTitle("Revenue, last 7 days"))
		var maxTotal int64
		for _, r := range d.Trend {
			if int64(r.Total) > maxTotal {
				maxTotal = int64(r.Total)
			}
		}
		if maxTotal == 0 {
			var actions []fyne.CanvasObject
			if u.navBtns["pos"] != nil {
				b := widget.NewButton("New sale", u.newSale)
				b.Importance = widget.HighImportance
				actions = append(actions, tall(b))
			}
			empty := fullWidthEmptyState("No sales yet", "Sales will appear here once recorded.", actions...)
			chartBox.Add(minHeight(empty, 120))
		} else {
			const trackH float32 = 120
			barW := float32(28)
			cols := make([]fyne.CanvasObject, 0, len(d.Trend))
			for _, r := range d.Trend {
				day := r.Date
				if t, err := time.Parse("2006-01-02", r.Date); err == nil {
					day = t.Format("Mon 02")
				}
				h := float32(r.Total) / float32(maxTotal) * trackH
				if h < 2 && r.Total > 0 {
					h = 2
				}
				bar := canvas.NewRectangle(ChartBarColor())
				bar.CornerRadius = radiusS
				bar.SetMinSize(fyne.NewSize(barW, h))
				if r.Date == u.app.Today().Format("2006-01-02") {
					bar.FillColor = ChartTodayColor()
				}
				amount := widget.NewLabel(u.fmtMoney(r.Total))
				amount.Alignment = fyne.TextAlignCenter
				amount.SizeName = theme.SizeNameCaptionText
				dayL := widget.NewLabel(day)
				dayL.Alignment = fyne.TextAlignCenter
				dayL.SizeName = theme.SizeNameCaptionText
				col := container.NewBorder(amount, dayL, nil, nil, container.NewVBox(layout.NewSpacer(), bar))
				cols = append(cols, col)
			}
			chartRow := container.NewHBox(cols...)
			chartBox.Add(chartRow)
		}
		chartPanel := surfaceCardWithPadding(chartBox, spaceL)

		middle := container.New(weightedLayout{weights: []float32{2, 1}, gap: spaceL}, chartPanel, stockPanel)

		// Recent sales.
		recent := newDataTable([]string{"Receipt", "Time", "Customer", "Payment", "Total"}, []float32{100, 150, 110, 72, 120})
		recent.SetFlexibleColumns(
			[]float32{100, 150, 110, 72, 120},
			[]float32{0, 0, 1, 0, 1},
		)
		var rows [][]string
		for _, s := range d.Recent {
			customer := s.CustomerName
			if customer == "" {
				customer = "Walk-in"
			}
			rows = append(rows, []string{s.ReceiptNumber, s.CreatedAt.Local().Format("2006-01-02 15:04"), customer, string(s.PaymentStatus), u.fmtMoney(s.Total)})
		}
		recent.SetColumnAlignments([]fyne.TextAlign{fyne.TextAlignLeading, fyne.TextAlignLeading, fyne.TextAlignLeading, fyne.TextAlignLeading, fyne.TextAlignTrailing})
		recent.SetRows(rows)
		recentContent := fyne.CanvasObject(minHeight(recent, 176))
		if len(rows) == 0 {
			var actions []fyne.CanvasObject
			if u.navBtns["pos"] != nil {
				b := widget.NewButton("New sale", u.newSale)
				b.Importance = widget.HighImportance
				actions = append(actions, tall(b))
			}
			recentContent = minHeight(fullWidthEmptyState("No sales yet", "Complete a sale to see its receipt here.", actions...), 144)
		}
		recentPanel := surfaceCardWithPadding(container.NewVBox(dashboardSectionTitle("Recent sales"), recentContent), spaceL)

		moneyList := container.NewVBox()
		moneyLine := func(label string, value string) {
			l := widget.NewLabel(label)
			l.Importance = widget.MediumImportance
			l.Wrapping = fyne.TextWrapWord
			v := widget.NewLabelWithStyle(value, fyne.TextAlignTrailing, fyne.TextStyle{Bold: true})
			v.SizeName = theme.SizeNameCaptionText
			moneyList.Add(container.NewHBox(l, layout.NewSpacer(), v))
		}
		moneyLine("Refunds today", u.fmtMoney(d.TodayRefunds))
		moneyLine("Expenses today", u.fmtMoney(d.TodayExpenses))
		moneyLine("Customer payments", u.fmtMoney(d.TodayCustomerPayments))
		moneyLine("Credit to collect", u.fmtMoney(d.OutstandingCredit))
		moneyLine("Owed to suppliers", u.fmtMoney(d.SupplierPayable))
		moneyLine("Carts on hold", fmt.Sprintf("%d", d.HeldSalesCount))
		moneyLine("Active customers", fmt.Sprintf("%d", d.CustomerCount))
		moneyPanel := surfaceCardWithPadding(container.NewVBox(dashboardSectionTitle("Money and accounts"), moneyList), spaceL)

		bottom := container.New(weightedLayout{weights: []float32{2, 1}, gap: spaceL}, recentPanel, moneyPanel)

		body.Objects = []fyne.CanvasObject{
			u.dashboardPageHeader("Dashboard", widget.NewLabel(u.app.Today().Format("Monday, 2 January 2006")), tall(widget.NewButton("Refresh", load))),
			summary,
			middle,
			bottom,
		}
		body.Refresh()
	}
	load()
	scrollContent := container.New(layout.NewCustomPaddedLayout(0, 0, 0, spaceS), body)
	return container.NewVScroll(scrollContent)
}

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
		return "Archived"
	}
	switch level {
	case stockOut:
		return "Out of stock"
	case stockLow:
		return "Low stock"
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
	minWidths := []float32{150, 80, 70, 130, 100, 100, 105, 95, 132}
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
		if col == colStatus && !meds[row].Active {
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
			if col != colStatus {
				return st
			}
			imp, badge = widget.SuccessImportance, theme.ColorNameSuccess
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
			setState("Could not load medicines", application.Friendly(err), tall(retryBtn))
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
				fmt.Sprintf("No medicine name, generic name, brand or barcode matches %q.", query), tall(clearSearchBtn))
			return
		}
		if canManage {
			setState("No medicines yet", "Add a medicine to start tracking stock and sales.", tall(emptyAddBtn))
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
	var addTopBtn *widget.Button
	if canManage {
		addTopBtn = widget.NewButtonWithIcon("Add medicine", theme.ContentAddIcon(), func() {
			u.medicineForm(domain.Medicine{}, reload)
		})
		addTopBtn.Importance = widget.HighImportance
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
				u.confirmAction("Archive medicine",
					fmt.Sprintf("Archive %q?\n\nIt will no longer appear when selling or searching. Past sales and stock history are kept.", m.Name),
					"Archive medicine",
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
		bar.Objects = []fyne.CanvasObject{tall(editBtn), tall(archiveBtn)}
	} else {
		bar.Add(hint("View only. Ask an administrator to add or change medicines."))
	}
	updateActions()
	var headerActions []fyne.CanvasObject
	if addTopBtn != nil {
		headerActions = append(headerActions, tall(addTopBtn))
	}
	filterPanel := surfaceCardWithPadding(container.New(verticalGapLayout{gap: spaceS},
		container.NewBorder(nil, nil, nil,
			container.NewGridWrap(fyne.NewSize(145, 44), container.NewCenter(showArchived)),
			container.NewVBox(fieldLabel("Search medicines"), tall(search))),
		bar,
	), spaceL)
	top := container.New(verticalGapLayout{gap: spaceM},
		u.pageHeader("Medicines", headerActions...),
		filterPanel,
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

	content := container.NewVScroll(container.New(verticalGapLayout{gap: spaceM},
		container.NewVBox(fieldLabel("Name *"), tall(name)),
		container.NewVBox(fieldLabel("Generic name"), tall(generic)),
		container.NewVBox(fieldLabel("Brand / manufacturer"), tall(brand)),
		container.NewVBox(fieldLabel("Strength"), tall(strength)),
		container.NewVBox(fieldLabel("Dosage form *"), tall(form)),
		container.NewVBox(fieldLabel("Barcode"), tall(barcode)),
		container.NewVBox(fieldLabel("Stock unit *"), tall(unit)),
		container.NewVBox(fieldLabel("Units per pack"), tall(perPack)),
		container.NewVBox(fieldLabel("Pack name"), tall(packName)),
		container.NewVBox(fieldLabel("Reorder threshold"), tall(reorder)),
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
	u.win.Canvas().Focus(name)
}
