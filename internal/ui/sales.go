package ui

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"pharmacy-pos/internal/application"
	"pharmacy-pos/internal/domain"
	"pharmacy-pos/internal/infrastructure/repository"
	"pharmacy-pos/internal/money"
)

var saleStatusLabels = []string{"All statuses", "Completed", "Returned", "Partially returned", "Cancelled"}
var saleStatusValues = []domain.SaleStatus{"", domain.SaleCompleted, domain.SaleReturned, domain.SalePartiallyReturned, domain.SaleCancelled}

func saleStatusBadge(st domain.SaleStatus) (string, widget.Importance, fyne.ThemeColorName) {
	switch st {
	case domain.SaleCompleted:
		return "Completed", widget.SuccessImportance, theme.ColorNameSuccess
	case domain.SaleReturned:
		return "Returned", widget.WarningImportance, theme.ColorNameWarning
	case domain.SalePartiallyReturned:
		return "Partially returned", widget.WarningImportance, theme.ColorNameWarning
	case domain.SaleCancelled:
		return "Cancelled", widget.DangerImportance, theme.ColorNameError
	default:
		return strings.ReplaceAll(string(st), "_", " "), widget.MediumImportance, theme.ColorNameButton
	}
}

func (u *UI) salesScreen() fyne.CanvasObject {
	canReturn := u.user.Role.Can(domain.PermReturnsProcess)
	from := newDateEntry(u.app.Today())
	to := newDateEntry(u.app.Today())
	search := widget.NewEntry()
	search.SetPlaceHolder("Receipt number, e.g. RCT-000012")

	statusSel := widget.NewSelect(saleStatusLabels, nil)
	statusSel.SetSelectedIndex(0)
	payLabels := append([]string{"All payments"}, methodLabels...)
	paySel := widget.NewSelect(payLabels, nil)
	paySel.SetSelectedIndex(0)

	const (
		colReceipt = iota
		colWhen
		colCashier
		colCustomer
		colStatus
		colPayment
		colSubtotal
		colDiscount
		colTax
		colTotal
		colDue
	)
	cols := []string{"Receipt", "Date / time", "Cashier", "Customer", "Status", "Payment", "Subtotal", "Discount", "Tax", "Total", "Due"}
	widths := []float32{94, 130, 56, 78, 90, 72, 82, 68, 62, 82, 76}
	aligns := make([]fyne.TextAlign, len(cols))
	for _, c := range []int{colSubtotal, colDiscount, colTax, colTotal, colDue} {
		aligns[c] = fyne.TextAlignTrailing
	}

	var sales []domain.Sale
	table := newDataTable(cols, widths)
	table.SetColumnAlignments(aligns)
	table.SetFlexibleColumns(widths, []float32{1.5, 1.5, 1, 2, 1.2, 0, 0, 0, 0, 0, 0})
	table.styleCell = func(row, col int, text string) cellStyle {
		st := cellStyle{text: text}
		if col == colStatus && row >= 0 && row < len(sales) {
			label, _, colour := saleStatusBadge(sales[row].Status)
			st.text = label
			st.bold = true
			st.badge = colour
		}
		return st
	}

	var receiptBtn, detailBtn, retBtn, cancelBtn *widget.Button
	var reload func()

	sel := func() (domain.Sale, bool) {
		if table.selected < 0 || table.selected >= len(sales) {
			return domain.Sale{}, false
		}
		return sales[table.selected], true
	}
	setBtn := func(b *widget.Button, on bool) {
		if b == nil {
			return
		}
		if on {
			b.Enable()
		} else {
			b.Disable()
		}
	}
	updateActions := func() {
		has := table.selected >= 0 && table.selected < len(sales)
		setBtn(receiptBtn, has)
		setBtn(detailBtn, has)
		setBtn(retBtn, has)
		if canReturn {
			setBtn(cancelBtn, has && sales[table.selected].Status == domain.SaleCompleted)
		}
	}

	// ---- loading, error and empty states ----------------------------------
	stateMsg := widget.NewLabel("Loading sales...")
	stateMsg.Alignment = fyne.TextAlignCenter
	stateMsg.Wrapping = fyne.TextWrapWord
	stateMsg.Importance = widget.MediumImportance
	stateDetail := widget.NewLabel("")
	stateDetail.Alignment = fyne.TextAlignCenter
	stateDetail.Wrapping = fyne.TextWrapWord
	newSaleBtn := widget.NewButtonWithIcon("New Sale", theme.ContentAddIcon(), u.newSale)
	newSaleBtn.Importance = widget.HighImportance
	retryBtn := widget.NewButton("Retry", func() { reload() })
	stateActions := container.NewHBox()
	stateBox := container.NewCenter(container.NewVBox(stateMsg, stateDetail, stateActions))

	setState := func(msg, detail string, showNewSale, showRetry bool) {
		stateMsg.SetText(msg)
		stateDetail.SetText(detail)
		stateActions.Objects = nil
		if showNewSale {
			stateActions.Objects = append(stateActions.Objects, tall(newSaleBtn))
		}
		if showRetry {
			stateActions.Objects = append(stateActions.Objects, tall(retryBtn))
		}
		stateActions.Refresh()
		stateBox.Refresh()
		table.Hide()
		stateBox.Show()
	}
	hideState := func() {
		table.Show()
		stateBox.Hide()
	}

	showLoadError := func(err error) {
		if errors.Is(err, domain.ErrUnauthenticated) {
			u.fail(err)
			return
		}
		sales = nil
		table.SetRows(nil)
		updateActions()
		setState("Could not load sales", application.Friendly(err), false, true)
	}

	summary := widget.NewLabel("")
	summary.TextStyle = fyne.TextStyle{Bold: true}
	summary.Wrapping = fyne.TextWrapWord

	table.onSelect = func(int) { updateActions() }
	table.onDouble = func(row int) {
		if row >= 0 && row < len(sales) {
			u.showReceipt(sales[row])
		}
	}
	table.onEnter = func() {
		if table.selected >= 0 && table.selected < len(sales) {
			u.showReceipt(sales[table.selected])
		}
	}

	receiptBtn = widget.NewButton("View receipt", func() {
		if s, ok := sel(); ok {
			u.showReceipt(s)
		}
	})
	detailBtn = widget.NewButton("Items and returns", func() {
		if s, ok := sel(); ok {
			u.saleDetail(s)
		}
	})
	leftActions := container.NewHBox(receiptBtn, detailBtn)
	if canReturn {
		retBtn = widget.NewButton("Return items...", func() {
			if s, ok := sel(); ok {
				u.returnDialog(s, reload)
			}
		})
		cancelBtn = widget.NewButton("Cancel whole sale...", func() {
			s, ok := sel()
			if !ok || s.Status != domain.SaleCompleted {
				return
			}
			u.confirmAction("Cancel whole sale",
				fmt.Sprintf("Cancel sale %s for a total of %s?\n\nAll items move into quarantine and the customer is refunded. The sale stays in the records.", s.ReceiptNumber, u.fmtMoney(s.Total)),
				"Cancel sale",
				func() { u.cancelSaleDialog(s, reload) })
		})
		cancelBtn.Importance = widget.DangerImportance
	}
	leftActions.Objects = nil
	actionButtons := []fyne.CanvasObject{tall(receiptBtn), tall(detailBtn)}
	if canReturn {
		actionButtons = append(actionButtons, tall(retBtn))
	}
	leftActions.Objects = actionButtons
	leftActions.Refresh()
	updateActions()

	statusValue := func() domain.SaleStatus {
		i := statusSel.SelectedIndex()
		if i > 0 && i < len(saleStatusValues) {
			return saleStatusValues[i]
		}
		return ""
	}
	payValue := func() domain.PaymentMethod {
		i := paySel.SelectedIndex()
		if i > 0 && i-1 < len(methodValues) {
			return methodValues[i-1]
		}
		return ""
	}

	reload = func() {
		sales = nil
		table.SetRows(nil)
		updateActions()
		hideState()
		setState("Loading sales...", "", false, false)

		searchText := strings.TrimSpace(search.Text)
		statusVal := statusValue()
		payVal := payValue()

		var list []domain.Sale
		var err error
		if searchText != "" {
			// A receipt number search looks through all dates; the date range
			// only applies to browsing.
			list, err = u.app.ListSales(u.ctx(), u.token, repository.SaleFilter{Search: searchText, Status: statusVal, NoLimit: true})
		} else {
			var f, t time.Time
			if f, err = dateValue(from, "from date"); err == nil {
				if t, err = dateValue(to, "to date"); err == nil {
					list, err = u.app.SalesHistoryReport(u.ctx(), u.token, f, t, "")
				}
			}
		}
		if err != nil {
			showLoadError(err)
			return
		}

		var filtered []domain.Sale
		for _, s := range list {
			if statusVal != "" && s.Status != statusVal {
				continue
			}
			if payVal != "" && s.Payment.Method != payVal {
				continue
			}
			filtered = append(filtered, s)
		}

		var count int
		var gross, returns money.Money
		for _, s := range filtered {
			if s.Status == domain.SaleCancelled {
				continue // cancelled sales are excluded from the summary totals
			}
			count++
			gross += s.Total
			if s.Status == domain.SaleReturned || s.Status == domain.SalePartiallyReturned {
				rets, rerr := u.app.SaleReturns(u.ctx(), u.token, s.ID)
				if rerr != nil {
					showLoadError(rerr)
					return
				}
				for _, r := range rets {
					returns += r.RefundAmount
				}
			}
		}
		net := gross - returns
		saleWord := fmt.Sprintf("%d sales", count)
		if count == 1 {
			saleWord = "1 sale"
		}
		summary.SetText(fmt.Sprintf("%s   •   Gross total: %s   •   Returns: %s   •   Net total: %s",
			saleWord, u.fmtMoney(gross), u.fmtMoney(returns), u.fmtMoney(net)))

		sales = filtered
		rows := make([][]string, 0, len(filtered))
		for _, s := range filtered {
			customer := s.CustomerName
			if customer == "" {
				customer = "Walk-in"
			}
			statusText, _, _ := saleStatusBadge(s.Status)
			rows = append(rows, []string{
				s.ReceiptNumber,
				s.CreatedAt.Local().Format("02 Jan 2006 15:04"),
				s.CashierName,
				customer,
				statusText,
				string(s.PaymentStatus),
				u.fmtMoney(s.Subtotal),
				u.fmtMoney(s.Discount),
				u.fmtMoney(s.Tax),
				u.fmtMoney(s.Total),
				u.fmtMoney(s.DueAmount),
			})
		}
		table.SetRows(rows)
		updateActions()
		if len(rows) == 0 {
			table.SetRows(nil)
			sales = nil
			updateActions()
			msg := "No sales for this date range"
			if searchText != "" {
				msg = "No sale matches that receipt number"
			} else if statusVal != "" || payVal != "" {
				msg = "No sales match these filters"
			}
			setState(msg, "Change the dates or filters, or start a new sale.", true, false)
			return
		}
		hideState()
	}

	// ---- quick filters and search -----------------------------------------
	applyRange := func(start, end time.Time) {
		from.SetDate(start)
		to.SetDate(end)
		reload()
	}
	quickToday := widget.NewButton("Today", func() {
		d := u.app.Today()
		applyRange(d, d)
	})
	quickYesterday := widget.NewButton("Yesterday", func() {
		d := u.app.Today().AddDate(0, 0, -1)
		applyRange(d, d)
	})
	quick7 := widget.NewButton("Last 7 days", func() {
		d := u.app.Today()
		applyRange(d.AddDate(0, 0, -6), d)
	})
	quickMonth := widget.NewButton("This month", func() {
		d := u.app.Today()
		start := time.Date(d.Year(), d.Month(), 1, 0, 0, 0, 0, d.Location())
		applyRange(start, d)
	})

	showBtn := widget.NewButton("Search", reload)
	showBtn.Importance = widget.HighImportance
	search.OnSubmitted = func(string) { reload() }
	from.OnSubmitted = func(string) { reload() }
	to.OnSubmitted = func(string) { reload() }
	statusSel.OnChanged = func(string) { reload() }
	paySel.OnChanged = func(string) { reload() }

	quickRow := container.NewBorder(nil, nil,
		container.NewHBox(fieldLabel("Quick dates"), tall(quickToday), tall(quickYesterday), tall(quick7), tall(quickMonth)),
		tall(showBtn),
		container.NewGridWrap(fyne.NewSize(250, 56), container.NewVBox(fieldLabel("Receipt number"), tall(search))))
	dateRow := container.NewHBox(
		container.NewVBox(fieldLabel("From"), container.NewGridWrap(fyne.NewSize(140, 44), tall(from))),
		container.NewVBox(fieldLabel("To"), container.NewGridWrap(fyne.NewSize(140, 44), tall(to))),
		container.NewVBox(fieldLabel("Status"), container.NewGridWrap(fyne.NewSize(180, 44), tall(statusSel))),
		container.NewVBox(fieldLabel("Payment"), container.NewGridWrap(fyne.NewSize(220, 44), tall(paySel))),
		hint("Receipt search ignores dates."))

	var actionRow fyne.CanvasObject = leftActions
	if canReturn {
		actionRow = container.NewBorder(nil, nil, nil, tall(cancelBtn), leftActions)
	}
	filterPanel := surfaceCardWithPadding(container.New(verticalGapLayout{gap: spaceS},
		quickRow,
		dateRow,
		container.NewBorder(nil, nil, actionRow, nil, summary),
	), spaceL)
	top := container.New(verticalGapLayout{gap: spaceM},
		u.pageHeader("Sales History", tall(newSaleBtn)),
		filterPanel,
	)
	if !u.user.Role.Can(domain.PermSalesViewAll) {
		top.Add(hint("You can see the sales you made."))
	}

	reload()
	return container.NewBorder(top, nil, nil, nil, container.NewStack(table, stateBox))
}

// cancelSaleDialog asks how to refund a whole cancelled sale and performs it.
func (u *UI) cancelSaleDialog(s domain.Sale, onDone func()) {
	full, err := u.app.GetSale(u.ctx(), u.token, s.ID)
	if err != nil {
		u.fail(err)
		return
	}
	method := widget.NewSelect(methodLabels, nil)
	idx := 0
	for i, m := range methodValues {
		if m == full.Payment.Method {
			idx = i
		}
	}
	method.SetSelectedIndex(idx)
	splitNote := ""
	if len(full.Payments) > 1 {
		var parts []string
		for _, p := range full.Payments {
			parts = append(parts, methodLabel(p.Method)+" "+u.fmtMoney(p.Amount))
		}
		splitNote = "\nOriginal payments: " + strings.Join(parts, ", ") + ". Choose how to refund any cash paid out."
	}
	reason := widget.NewMultiLineEntry()
	u.formDialog("Cancel sale "+full.ReceiptNumber, "Cancel sale", container.NewVBox(
		hint(fmt.Sprintf("This refunds %s. If the customer still owes money, the debt is reduced first and only the remainder is paid out. All items move into quarantine. The sale itself stays in the records.%s", u.fmtMoney(full.Total), splitNote)),
		widget.NewForm(widget.NewFormItem("Refund method", method), widget.NewFormItem("Reason *", reason))), fyne.NewSize(520, 340), func() error {
		i := method.SelectedIndex()
		if i < 0 || i >= len(methodValues) {
			return fmt.Errorf("choose a refund method")
		}
		r, err := u.app.CancelSaleWithMethod(u.ctx(), u.token, full.ID, reason.Text, methodValues[i])
		if err != nil {
			return err
		}
		onDone()
		u.info("Sale cancelled", fmt.Sprintf("Refund %s via %s.\nReturn reference: %s", u.fmtMoney(r.RefundAmount), r.RefundMethod, r.ReturnNumber))
		return nil
	})
}

func (u *UI) saleDetail(s domain.Sale) {
	full, err := u.app.GetSale(u.ctx(), u.token, s.ID)
	if err != nil {
		u.fail(err)
		return
	}
	items := newDataTable([]string{"Medicine", "Batch", "Qty sold", "Returned", "Unit price", "Line total"}, []float32{220, 100, 80, 80, 90, 100})
	items.SetColumnAlignments([]fyne.TextAlign{fyne.TextAlignLeading, fyne.TextAlignLeading, fyne.TextAlignTrailing, fyne.TextAlignTrailing, fyne.TextAlignTrailing, fyne.TextAlignTrailing})
	var rows [][]string
	for _, it := range full.Items {
		rows = append(rows, []string{it.MedicineName, it.BatchNo, strconv.FormatInt(it.Quantity, 10), strconv.FormatInt(it.ReturnedQuantity, 10), it.UnitPrice.String(), it.LineTotal.String()})
	}
	items.SetRows(rows)
	rets := newDataTable([]string{"Return", "When", "Kind", "Refund", "Credit applied", "Cash refund", "Method", "Reason"},
		[]float32{110, 140, 90, 100, 110, 100, 90, 240})
	list, err := u.app.SaleReturns(u.ctx(), u.token, s.ID)
	if err != nil {
		u.fail(err)
		return
	}
	var rrows [][]string
	for _, r := range list {
		rrows = append(rrows, []string{r.ReturnNumber, r.CreatedAt.Local().Format("2006-01-02 15:04"), r.Kind,
			u.fmtMoney(r.RefundAmount), u.fmtMoney(r.CreditApplied), u.fmtMoney(r.CashRefund), string(r.RefundMethod), r.Reason})
	}
	rets.SetRows(rrows)
	customer := full.CustomerName
	if customer == "" {
		customer = "Walk-in"
	}
	head := widget.NewLabel(fmt.Sprintf("%s: %s, customer %s, total %s, paid %s, due %s, sale %s, payment %s.",
		full.ReceiptNumber, full.CreatedAt.Local().Format("2006-01-02 15:04"), customer, u.fmtMoney(full.Total),
		u.fmtMoney(full.AmountPaid), u.fmtMoney(full.DueAmount), full.Status, full.PaymentStatus))
	head.Wrapping = fyne.TextWrapWord
	split := container.NewVSplit(items, container.NewBorder(widget.NewLabel("Returns and refunds"), nil, nil, nil, rets))
	showTable(u, "Sale "+full.ReceiptNumber, container.NewBorder(head, nil, nil, nil, split), fyne.NewSize(920, 540))
}

// returnDialog asks how many units of each line come back.
func (u *UI) returnDialog(s domain.Sale, onDone func()) {
	full, err := u.app.GetSale(u.ctx(), u.token, s.ID)
	if err != nil {
		u.fail(err)
		return
	}
	entries := map[int64]*widget.Entry{}
	form := widget.NewForm()
	any := false
	for _, it := range full.Items {
		if it.ReturnableQuantity() <= 0 {
			continue
		}
		any = true
		e := widget.NewEntry()
		e.SetPlaceHolder("0")
		entries[it.ID] = e
		form.Append(fmt.Sprintf("%s (batch %s, %s each, up to %d)", it.MedicineName, it.BatchNo, u.fmtMoney(it.UnitPrice), it.ReturnableQuantity()), e)
	}
	if !any {
		u.info("Nothing to return", "Every item of this sale has already been returned.")
		return
	}
	reason := widget.NewMultiLineEntry()
	reason.SetPlaceHolder("Why is it being returned?")
	method := widget.NewSelect(methodLabels, nil)
	idx := 0
	for i, m := range methodValues {
		if m == full.Payment.Method {
			idx = i
		}
	}
	method.SetSelectedIndex(idx)
	splitInfo := ""
	if len(full.Payments) > 1 {
		var parts []string
		for _, p := range full.Payments {
			parts = append(parts, methodLabel(p.Method)+" "+u.fmtMoney(p.Amount))
		}
		splitInfo = " Original payments: " + strings.Join(parts, ", ") + "."
	}
	content := container.NewVScroll(container.NewVBox(
		widget.NewLabel("Sale "+full.ReceiptNumber+" (total "+u.fmtMoney(full.Total)+", paid "+u.fmtMoney(full.AmountPaid)+", due "+u.fmtMoney(full.DueAmount)+")."+splitInfo),
		hint("Enter how many units come back. The refund is the fair share of what the customer paid. If the customer still owes money, the debt is reduced first and only the remainder is paid out. Returned stock goes to quarantine until an administrator inspects it."),
		form, widget.NewForm(widget.NewFormItem("Refund method", method), widget.NewFormItem("Reason *", reason))))
	u.formDialog("Return items", "Process return", content, fyne.NewSize(680, 540), func() error {
		var lines []application.ReturnLine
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
			lines = append(lines, application.ReturnLine{SaleItemID: id, Quantity: n})
		}
		i := method.SelectedIndex()
		if i < 0 || i >= len(methodValues) {
			return fmt.Errorf("choose a refund method")
		}
		r, err := u.app.ProcessReturn(u.ctx(), u.token, application.ReturnRequest{SaleID: full.ID, Reason: reason.Text, Lines: lines, RefundMethod: methodValues[i]})
		if err != nil {
			return err
		}
		onDone()
		msg := fmt.Sprintf("Refund %s via %s.", u.fmtMoney(r.RefundAmount), r.RefundMethod)
		if r.CreditApplied > 0 {
			msg += fmt.Sprintf("\nCredit applied to the account: %s. Cash/card paid out: %s.", u.fmtMoney(r.CreditApplied), u.fmtMoney(r.CashRefund))
		}
		u.info("Return processed", msg+"\nReturn reference: "+r.ReturnNumber)
		return nil
	})
}
