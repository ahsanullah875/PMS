package ui

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"pharmacy-pos/internal/application"
	"pharmacy-pos/internal/domain"
	"pharmacy-pos/internal/money"
)

// ---- customers -------------------------------------------------------------

func (u *UI) customersScreen() fyne.CanvasObject {
	canManage := u.user.Role.Can(domain.PermCustomersManage)
	canPay := u.user.Role.Can(domain.PermCustomerPayments)
	canView := u.user.Role.Can(domain.PermCustomersView)

	const (
		colCustomer = iota
		colPhone
		colCreditLimit
		colOutstanding
		colAvailable
		colSales
		colLastSale
	)
	cols := []string{"Customer", "Phone", "Credit limit", "Outstanding", "Available", "Sales", "Last sale"}
	widths := []float32{140, 100, 95, 100, 150, 50, 110}
	aligns := make([]fyne.TextAlign, len(cols))
	for _, col := range []int{colCreditLimit, colOutstanding, colAvailable, colSales} {
		aligns[col] = fyne.TextAlignTrailing
	}

	var reload func()
	search := newShortcutEntry(nil, nil)
	search.SetPlaceHolder("Search customer name or phone... (Ctrl+F)")
	showArchived := widget.NewCheck("Show archived", nil)
	table := newDataTable(cols, widths)
	table.SetColumnAlignments(aligns)
	table.SetFlexibleColumns(widths, []float32{3, 1, 0, 0, 0, 0, 1})

	var raw, customers []domain.Customer
	sortCol, sortAsc := -1, true

	// limitState reports accounts that have reached or passed their credit
	// limit. A cash-only account (limit 0) with a balance is over its limit.
	limitState := func(c domain.Customer) (atLimit, overLimit bool) {
		if c.Outstanding <= 0 {
			return false, false
		}
		if c.CreditLimit <= 0 || c.Outstanding > c.CreditLimit {
			return false, true
		}
		return c.Outstanding == c.CreditLimit, false
	}
	creditText := func(c domain.Customer) string {
		if c.CreditLimit == 0 {
			return "Cash only"
		}
		return u.fmtMoney(c.CreditLimit)
	}
	availableText := func(c domain.Customer) string {
		text := u.fmtMoney(c.AvailableCredit())
		atLimit, overLimit := limitState(c)
		switch {
		case atLimit:
			return text + " (at limit)"
		case overLimit:
			return text + " (over limit)"
		}
		return text
	}

	table.styleCell = func(row, col int, text string) cellStyle {
		st := cellStyle{text: text}
		if row < 0 || row >= len(customers) {
			return st
		}
		atLimit, overLimit := limitState(customers[row])
		if atLimit || overLimit {
			switch col {
			case colOutstanding:
				st.bold = true
				st.importance = widget.DangerImportance
			case colAvailable:
				st.bold = true
				st.importance = widget.DangerImportance
				st.badge = theme.ColorNameError
			}
		}
		return st
	}

	// ---- summary, selection-aware actions and state box -------------------
	summary := widget.NewLabel("")
	summary.Importance = widget.MediumImportance
	summary.Wrapping = fyne.TextWrapWord

	var editBtn, payBtn, statementBtn, archiveBtn *widget.Button
	selectedCustomer := func() (domain.Customer, bool) {
		if table.selected < 0 || table.selected >= len(customers) {
			return domain.Customer{}, false
		}
		return customers[table.selected], true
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
		_, hasSelection := selectedCustomer()
		setBtnEnabled(editBtn, hasSelection)
		setBtnEnabled(payBtn, hasSelection)
		setBtnEnabled(statementBtn, hasSelection)
		if archiveBtn != nil {
			label := "Archive"
			if c, ok := selectedCustomer(); ok && !c.Active {
				label = "Restore"
			}
			if archiveBtn.Text != label {
				archiveBtn.SetText(label)
			}
			setBtnEnabled(archiveBtn, hasSelection)
		}
	}

	stateMsg := widget.NewLabel("Loading customers...")
	stateMsg.Alignment = fyne.TextAlignCenter
	stateMsg.Wrapping = fyne.TextWrapWord
	stateMsg.Importance = widget.MediumImportance
	stateDetail := widget.NewLabel("")
	stateDetail.Alignment = fyne.TextAlignCenter
	stateDetail.Wrapping = fyne.TextWrapWord
	stateActions := container.NewHBox()
	stateContent := container.New(verticalGapLayout{gap: spaceS}, stateMsg, stateDetail, container.NewCenter(stateActions))
	// Constrain the width so wrapped messages stay readable instead of
	// collapsing to the width of their longest word.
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
		if search.Text() == "" {
			return
		}
		search.SetText("")
		u.win.Canvas().Focus(search)
	}
	clearSearchBtn := widget.NewButton("Clear search", func() { clearSearch() })
	retryBtn := widget.NewButton("Retry", func() { reload() })
	var emptyAddBtn *widget.Button
	if canManage {
		emptyAddBtn = widget.NewButtonWithIcon("Add customer", theme.ContentAddIcon(), func() {
			u.customerForm(domain.Customer{}, reload)
		})
		emptyAddBtn.Importance = widget.HighImportance
	}

	// ---- loading, sorting and filtering -----------------------------------
	compare := func(col int, a, b domain.Customer) int {
		switch col {
		case colPhone:
			return strings.Compare(strings.ToLower(a.Phone), strings.ToLower(b.Phone))
		case colCreditLimit:
			return cmpMoney(a.CreditLimit, b.CreditLimit)
		case colOutstanding:
			return cmpMoney(a.Outstanding, b.Outstanding)
		case colAvailable:
			return cmpMoney(a.AvailableCredit(), b.AvailableCredit())
		case colSales:
			return cmpInt64(a.SalesCount, b.SalesCount)
		case colLastSale:
			return a.LastSaleAt.Compare(b.LastSaleAt)
		default:
			return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
		}
	}
	applySortAndRender := func() {
		customers = append([]domain.Customer(nil), raw...)
		if sortCol >= 0 {
			sort.SliceStable(customers, func(i, j int) bool {
				a, b := customers[i], customers[j]
				r := compare(sortCol, a, b)
				if r == 0 {
					r = compare(colCustomer, a, b)
				}
				if r == 0 {
					return a.ID < b.ID
				}
				if sortAsc {
					return r < 0
				}
				return r > 0
			})
		}
		rows := make([][]string, 0, len(customers))
		var totalOutstanding money.Money
		for _, c := range customers {
			last := "never"
			if !c.LastSaleAt.IsZero() {
				last = c.LastSaleAt.Local().Format("2006-01-02 15:04")
			}
			name := c.Name
			if !c.Active {
				name += " (archived)"
			}
			rows = append(rows, []string{
				name, c.Phone, creditText(c), u.fmtMoney(c.Outstanding), availableText(c),
				strconv.FormatInt(c.SalesCount, 10), last,
			})
			totalOutstanding += c.Outstanding
		}
		query := strings.TrimSpace(search.Text())
		word := "customers"
		if len(customers) == 1 {
			word = "customer"
		}
		if query == "" {
			summary.SetText(fmt.Sprintf("%d %s   •   Total outstanding: %s", len(customers), word, u.fmtMoney(totalOutstanding)))
		} else {
			summary.SetText(fmt.Sprintf("Matching: %d %s   •   Total outstanding: %s", len(customers), word, u.fmtMoney(totalOutstanding)))
		}
		table.SetRows(rows)
		updateActions()
		if len(customers) > 0 {
			hideState()
			return
		}
		if query != "" {
			setState("No customers match your search",
				fmt.Sprintf("No customer name or phone number matches %q.", query), tall(clearSearchBtn))
			return
		}
		if canManage {
			setState("No customers yet", "Add a customer to start tracking credit sales and payments.", tall(emptyAddBtn))
		} else {
			setState("No customers yet", "Ask an administrator or pharmacist to add the first customer account.")
		}
	}
	reload = func() {
		raw = nil
		customers = nil
		table.SetRows(nil)
		updateActions()
		list, err := u.app.ListCustomers(u.ctx(), u.token, search.Text(), showArchived.Checked)
		if err != nil {
			if errors.Is(err, domain.ErrUnauthenticated) {
				u.fail(err)
				return
			}
			summary.SetText("")
			setState("Could not load customers", application.Friendly(err), tall(retryBtn))
			return
		}
		raw = list
		applySortAndRender()
	}
	search.SetOnChanged(func(string) { reload() })
	showArchived.OnChanged = func(bool) { reload() }

	table.onSelect = func(int) { updateActions() }
	table.onSort = func(col int) {
		if col < 0 || col >= len(cols) {
			return
		}
		if sortCol == col {
			sortAsc = !sortAsc
		} else {
			sortCol, sortAsc = col, true
		}
		table.SetSort(sortCol, sortAsc)
		if len(raw) == 0 {
			return
		}
		var selectedID int64
		if c, ok := selectedCustomer(); ok {
			selectedID = c.ID
		}
		applySortAndRender()
		if selectedID != 0 {
			for i, c := range customers {
				if c.ID == selectedID {
					table.Select(widget.TableCellID{Row: i, Col: 0})
					break
				}
			}
		}
	}

	openCustomer := func(c domain.Customer) {
		if canManage {
			u.customerForm(c, reload)
			return
		}
		u.customerStatementDialog(c)
	}
	openSelected := func() {
		if c, ok := selectedCustomer(); ok {
			openCustomer(c)
		}
	}
	table.onDouble = func(row int) {
		if row >= 0 && row < len(customers) {
			openCustomer(customers[row])
		}
	}
	table.onEnter = openSelected
	table.onKey = func(key fyne.KeyName) bool {
		if key == fyne.KeyEscape {
			clearSearch()
			return true
		}
		return false
	}
	search.onKey = func(key fyne.KeyName) bool {
		if key == fyne.KeyEscape {
			clearSearch()
			return true
		}
		return false
	}
	search.SetOnSubmitted(func(string) { openSelected() })
	search.onShortcut = func(shortcut fyne.Shortcut) bool {
		cs, ok := shortcut.(*desktop.CustomShortcut)
		if !ok {
			return false
		}
		switch {
		case cs.KeyName == fyne.KeyF && cs.Modifier&fyne.KeyModifierControl != 0:
			u.win.Canvas().Focus(search)
			return true
		case cs.KeyName == fyne.KeyN && cs.Modifier&fyne.KeyModifierControl != 0:
			u.newSale()
			return true
		}
		return false
	}

	// ---- action buttons ---------------------------------------------------
	bar := container.NewHBox()
	if canManage {
		editBtn = widget.NewButton("Edit", func() {
			if c, ok := selectedCustomer(); ok {
				u.customerForm(c, reload)
			}
		})
		bar.Add(tall(editBtn))
	}
	if canPay {
		payBtn = widget.NewButton("Record payment", func() {
			if c, ok := selectedCustomer(); ok {
				u.customerPaymentDialog(c, reload)
			}
		})
		bar.Add(tall(payBtn))
	}
	if canView {
		statementBtn = widget.NewButton("Statement", func() {
			if c, ok := selectedCustomer(); ok {
				u.customerStatementDialog(c)
			}
		})
		bar.Add(tall(statementBtn))
	}
	if canManage {
		archiveBtn = widget.NewButton("Archive", func() {
			c, ok := selectedCustomer()
			if !ok {
				return
			}
			if c.Active {
				u.confirmAction("Archive customer",
					fmt.Sprintf("Archive %q?\n\nThe customer can no longer buy on credit. Their sales and payments stay in the records.", c.Name),
					"Archive customer",
					func() {
						if err := u.app.ArchiveCustomer(u.ctx(), u.token, c.ID); err != nil {
							u.fail(err)
							return
						}
						reload()
					})
				return
			}
			c.Active = true
			if _, err := u.app.UpdateCustomer(u.ctx(), u.token, c); err != nil {
				u.fail(err)
				return
			}
			reload()
		})
		bar.Add(tall(archiveBtn))
	}
	updateActions()

	addTopBtn := (*widget.Button)(nil)
	if canManage {
		addTopBtn = widget.NewButtonWithIcon("Add customer", theme.ContentAddIcon(), func() {
			u.customerForm(domain.Customer{}, reload)
		})
		addTopBtn.Importance = widget.HighImportance
	}
	var headerActions []fyne.CanvasObject
	if addTopBtn != nil {
		headerActions = append(headerActions, addTopBtn)
	}
	if addTopBtn != nil {
		headerActions[0] = tall(addTopBtn)
	}
	titleRow := u.pageHeader("Customers", headerActions...)

	hintText := "View only. Ask an administrator or pharmacist to change customer accounts."
	if canManage {
		hintText = "Credit limit 0 means cash only. Double-click a customer to edit; click a column heading to sort."
	} else if canPay {
		hintText = "You can view accounts and record payments. Double-click a customer to open their statement."
	}
	shortHint := widget.NewLabel(hintText)
	shortHint.SizeName = theme.SizeNameCaptionText
	shortHint.Importance = widget.LowImportance
	shortHint.Wrapping = fyne.TextWrapWord
	searchRow := container.NewBorder(nil, nil, nil,
		container.NewGridWrap(fyne.NewSize(145, 44), container.NewCenter(showArchived)),
		container.NewVBox(fieldLabel("Search customers"), tall(search)))
	customerFilters := surfaceCardWithPadding(container.New(verticalGapLayout{gap: spaceS},
		searchRow,
		container.NewBorder(nil, nil, bar, nil, summary),
		shortHint,
	), spaceL)
	top := container.New(verticalGapLayout{gap: spaceM}, titleRow, customerFilters)

	// Ctrl+F focuses search from anywhere on the screen. Escape clears it even
	// when no widget currently has keyboard focus.
	u.win.Canvas().AddShortcut(&desktop.CustomShortcut{KeyName: fyne.KeyF, Modifier: fyne.KeyModifierControl}, func(fyne.Shortcut) {
		u.win.Canvas().Focus(search)
	})
	u.win.Canvas().SetOnTypedKey(func(e *fyne.KeyEvent) {
		switch e.Name {
		case fyne.KeyEscape:
			clearSearch()
		case fyne.KeyEnter, fyne.KeyReturn:
			openSelected()
		}
	})

	reload()
	return container.NewBorder(top, nil, nil, nil, container.NewStack(table, stateBox))
}

func cmpInt64(a, b int64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	default:
		return 0
	}
}

func cmpMoney(a, b money.Money) int { return cmpInt64(int64(a), int64(b)) }

func (u *UI) customerForm(c domain.Customer, onSaved func()) {
	if !u.user.Role.Can(domain.PermCustomersManage) {
		u.fail(domain.ErrForbidden)
		return
	}
	editing := c.ID != 0
	name := widget.NewEntry()
	name.SetText(c.Name)
	phone := widget.NewEntry()
	phone.SetText(c.Phone)
	address := widget.NewEntry()
	address.SetText(c.Address)
	notes := widget.NewMultiLineEntry()
	notes.SetText(c.Notes)
	limit := widget.NewEntry()
	limit.SetText(c.CreditLimit.String())
	limit.SetPlaceHolder("0.00 for cash only")

	content := container.NewVScroll(container.New(verticalGapLayout{gap: spaceM},
		container.NewVBox(fieldLabel("Customer name *"), tall(name)),
		container.NewVBox(fieldLabel("Phone"), tall(phone)),
		container.NewVBox(fieldLabel("Address"), tall(address)),
		container.NewVBox(fieldLabel("Notes"), notes),
		container.NewVBox(fieldLabel("Credit limit"), tall(limit)),
	))
	heading := "Add customer"
	if editing {
		heading = "Edit customer"
	}
	u.formDialog(heading, "Save", content, fyne.NewSize(520, 420), func() error {
		lim, err := parseMoneyField("credit limit", orZero(limit.Text))
		if err != nil {
			return err
		}
		c.Name, c.Phone, c.Address, c.Notes, c.CreditLimit = name.Text, phone.Text, address.Text, notes.Text, lim
		if editing {
			_, err = u.app.UpdateCustomer(u.ctx(), u.token, c)
		} else {
			_, err = u.app.CreateCustomer(u.ctx(), u.token, c)
		}
		if err != nil {
			return err
		}
		onSaved()
		return nil
	})
	u.win.Canvas().Focus(name)
}

func (u *UI) customerPaymentDialog(c domain.Customer, onSaved func()) {
	if !u.user.Role.Can(domain.PermCustomerPayments) {
		u.fail(domain.ErrForbidden)
		return
	}
	amount := widget.NewEntry()
	amount.SetPlaceHolder("amount received")
	method := widget.NewSelect(methodLabels, nil)
	method.SetSelectedIndex(0)
	ref := widget.NewEntry()
	ref.SetPlaceHolder("receipt / reference (optional)")
	notes := widget.NewEntry()
	notes.SetPlaceHolder("optional")
	content := container.NewVBox(
		widget.NewLabel(fmt.Sprintf("%s owes %s (credit limit %s).", c.Name, u.fmtMoney(c.Outstanding), u.fmtMoney(c.CreditLimit))),
		container.New(verticalGapLayout{gap: spaceS},
			container.NewVBox(fieldLabel("Amount"), tall(amount)),
			container.NewVBox(fieldLabel("Method"), tall(method)),
			container.NewVBox(fieldLabel("Reference"), tall(ref)),
			container.NewVBox(fieldLabel("Notes"), tall(notes))),
		hint("The payment is applied to the oldest unpaid sales first. Overpayment is refused because this version does not keep store credit."),
	)
	u.formDialog("Record customer payment", "Record", content, fyne.NewSize(500, 360), func() error {
		amt, err := parseMoneyField("amount", amount.Text)
		if err != nil {
			return err
		}
		i := method.SelectedIndex()
		if i < 0 || i >= len(methodValues) {
			return fmt.Errorf("choose a payment method")
		}
		if _, err := u.app.RecordCustomerPayment(u.ctx(), u.token, c.ID, amt, methodValues[i], ref.Text, notes.Text); err != nil {
			return err
		}
		onSaved()
		return nil
	})
	u.win.Canvas().Focus(amount)
}

func (u *UI) customerStatementDialog(c domain.Customer) {
	if !u.user.Role.Can(domain.PermCustomersView) {
		u.fail(domain.ErrForbidden)
		return
	}
	st, err := u.app.CustomerStatement(u.ctx(), u.token, c.ID)
	if err != nil {
		u.fail(err)
		return
	}
	sales := newDataTable([]string{"Receipt", "When", "Total", "Paid", "Due", "Payment status"},
		[]float32{120, 150, 100, 100, 100, 120})
	var srows [][]string
	for _, s := range st.Sales {
		srows = append(srows, []string{s.ReceiptNumber, s.CreatedAt.Local().Format("2006-01-02 15:04"),
			u.fmtMoney(s.Total), u.fmtMoney(s.AmountPaid), u.fmtMoney(s.DueAmount), string(s.PaymentStatus)})
	}
	sales.SetRows(srows)
	payments := newDataTable([]string{"When", "Amount", "Method", "Reference", "Notes"},
		[]float32{150, 110, 120, 160, 200})
	var prows [][]string
	for _, p := range st.Payments {
		prows = append(prows, []string{p.CreatedAt.Local().Format("2006-01-02 15:04"), u.fmtMoney(p.Amount),
			methodLabel(p.Method), p.Reference, p.Notes})
	}
	payments.SetRows(prows)
	head := widget.NewLabel(fmt.Sprintf("%s, phone %s. Credit limit %s, outstanding %s, available %s.",
		st.Customer.Name, orDash(st.Customer.Phone), u.fmtMoney(st.Customer.CreditLimit),
		u.fmtMoney(st.Customer.Outstanding), u.fmtMoney(st.Customer.AvailableCredit())))
	head.Wrapping = fyne.TextWrapWord
	split := container.NewVSplit(
		container.NewBorder(widget.NewLabelWithStyle("Sales", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}), nil, nil, nil, sales),
		container.NewBorder(widget.NewLabelWithStyle("Payments received", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}), nil, nil, nil, payments))
	split.Offset = 0.55
	showTable(u, "Customer statement: "+st.Customer.Name, container.NewBorder(head, nil, nil, nil, split), fyne.NewSize(900, 560))
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}
