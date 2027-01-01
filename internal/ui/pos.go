package ui

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"image/color"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"pharmacy-pos/internal/application"
	"pharmacy-pos/internal/domain"
	"pharmacy-pos/internal/infrastructure/repository"
	"pharmacy-pos/internal/money"
)

type cartLine struct {
	med domain.Medicine
	qty int64
}

var (
	randomRead            = rand.Read
	submissionFallbackSeq atomic.Uint64
)

func newSubmissionID() string {
	var b [16]byte
	if _, err := randomRead(b[:]); err == nil {
		return hex.EncodeToString(b[:])
	}
	return fmt.Sprintf("%d-%d", time.Now().UnixNano(), submissionFallbackSeq.Add(1))
}

var methodLabels = []string{"Cash", "Card (external terminal)", "Mobile wallet", "Other"}
var methodValues = []domain.PaymentMethod{domain.PayCash, domain.PayCard, domain.PayMobileWallet, domain.PayOther}

func methodLabel(m domain.PaymentMethod) string {
	for i, v := range methodValues {
		if v == m && i < len(methodLabels) {
			return methodLabels[i]
		}
	}
	if m == "" {
		return "-"
	}
	return string(m)
}

func posStockLabel(sellable int64, unit string, hasExpiredStock bool) string {
	if sellable <= 0 {
		if hasExpiredStock {
			return "Expired"
		}
		return "Out of stock"
	}
	label := fmt.Sprintf("%d %s", sellable, unit)
	if hasExpiredStock {
		label += ", Expired"
	}
	return label
}

func (u *UI) posScreen() fyne.CanvasObject {
	// Every checkout attempt carries a unique submission id so a double click,
	// a retry after a network hiccup or the same cart submitted twice can never
	// record two sales.
	if u.posSubmission == "" {
		u.posSubmission = newSubmissionID()
	}

	// ---- left side: search and results -----------------------------------
	search := widget.NewEntry()
	search.SetPlaceHolder("Scan barcode or type a medicine name (F2)")
	u.posSearch = search
	resultsMin := []float32{88, 68, 62, 90}
	results := newDataTable([]string{"Medicine", "Strength", "Price", "Stock"}, resultsMin)
	results.SetColumnAlignments([]fyne.TextAlign{fyne.TextAlignLeading, fyne.TextAlignLeading, fyne.TextAlignTrailing, fyne.TextAlignTrailing})
	results.SetFlexibleColumns(resultsMin, []float32{3, 0, 0, 1})
	results.styleCell = func(_, col int, text string) cellStyle {
		st := cellStyle{text: text}
		if col == 3 && (strings.Contains(text, "Expired") || text == "Out of stock") {
			st.bold = true
			st.importance = widget.DangerImportance
			st.badge = theme.ColorNameError
			st.badgeBackground = DangerBgColor()
		}
		return st
	}
	var found []domain.Medicine
	resultsHint := hint("Click a result to add one unit to the cart. Prices shown are for the batch that will be sold first (soonest expiry).")
	resultsMsg := widget.NewLabel("Type to search...")
	resultsMsg.Wrapping = fyne.TextWrapWord
	resultsMsg.Importance = widget.MediumImportance

	var addToCart func(m domain.Medicine, qty int64)
	var refreshCart func()

	runSearch := func(submit bool) {
		term := strings.TrimSpace(search.Text)
		if term == "" {
			found = nil
			results.SetRows(nil)
			resultsMsg.SetText("Type a medicine name, generic name, brand or scan a barcode.")
			return
		}
		if submit {
			if m, err := u.app.FindByBarcode(u.ctx(), u.token, term); err == nil {
				addToCart(m, 1)
				search.SetText("")
				return
			}
		}
		list, err := u.app.SearchMedicinesForPOS(u.ctx(), u.token, term, 40)
		if err != nil {
			u.fail(err)
			return
		}
		expiredBatches, err := u.app.ListBatches(u.ctx(), u.token, repository.BatchFilter{
			Search: term, ExpiredOnly: true, NoLimit: true,
		})
		if err != nil {
			u.fail(err)
			return
		}
		expiredByMedicine := make(map[int64]bool, len(expiredBatches))
		for _, batch := range expiredBatches {
			expiredByMedicine[batch.MedicineID] = true
		}
		termLower := strings.ToLower(term)
		for _, item := range list {
			m := item.Medicine
			if expiredByMedicine[m.ID] || !strings.Contains(strings.ToLower(m.Brand), termLower) {
				continue
			}
			if strings.Contains(strings.ToLower(m.Name), termLower) ||
				strings.Contains(strings.ToLower(m.GenericName), termLower) ||
				strings.Contains(strings.ToLower(m.Barcode), termLower) {
				continue
			}
			brandBatches, err := u.app.ListBatches(u.ctx(), u.token, repository.BatchFilter{
				MedicineID: m.ID, ExpiredOnly: true, NoLimit: true,
			})
			if err != nil {
				u.fail(err)
				return
			}
			if len(brandBatches) > 0 {
				expiredByMedicine[m.ID] = true
			}
		}
		found = nil
		var rows [][]string
		for _, item := range list {
			m := item.Medicine
			found = append(found, m)
			price := "-"
			if item.HasPrice {
				price = u.fmtMoney(item.UnitPrice)
			}
			stock := posStockLabel(item.SellableQty, m.StockUnit, expiredByMedicine[m.ID])
			rows = append(rows, []string{m.Name, m.Strength, price, stock})
		}
		results.SetRows(rows)
		if len(list) == 0 {
			resultsMsg.SetText("No medicines found for \"" + term + "\".")
		} else {
			resultsMsg.SetText("")
		}
		if submit && len(found) == 1 {
			addToCart(found[0], 1)
			search.SetText("")
		}
	}
	search.OnChanged = func(string) { runSearch(false) }
	search.OnSubmitted = func(string) { runSearch(true) }
	results.onSelect = func(row int) {
		if row >= 0 && row < len(found) {
			addToCart(found[row], 1)
			results.UnselectAll()
		}
	}

	// ---- right side: cart, customer, totals, payment ----------------------
	cartMin := []float32{88, 40, 62, 62}
	cartTable := newDataTable([]string{"Medicine", "Qty", "Price", "Total"}, cartMin)
	cartTable.SetColumnAlignments([]fyne.TextAlign{fyne.TextAlignLeading, fyne.TextAlignTrailing, fyne.TextAlignTrailing, fyne.TextAlignTrailing})
	cartTable.SetFlexibleColumns(cartMin, []float32{3, 0, 0, 1})
	cartEmpty := widget.NewLabel("Cart is empty.\nSearch for a medicine or scan a barcode to add it.")
	cartEmpty.Alignment = fyne.TextAlignCenter
	cartEmpty.Wrapping = fyne.TextWrapWord
	cartEmpty.Importance = widget.MediumImportance
	subtotalL := widget.NewLabelWithStyle("-", fyne.TextAlignTrailing, fyne.TextStyle{})
	discountL := widget.NewLabelWithStyle("-", fyne.TextAlignTrailing, fyne.TextStyle{})
	taxL := widget.NewLabelWithStyle("-", fyne.TextAlignTrailing, fyne.TextStyle{})
	totalL := widget.NewLabelWithStyle("-", fyne.TextAlignTrailing, fyne.TextStyle{Bold: true})
	totalL.SizeName = SizeNameLargeFigure
	changeDueL := widget.NewLabelWithStyle("-", fyne.TextAlignTrailing, fyne.TextStyle{Bold: true})
	feedbackL := widget.NewLabel("")
	feedbackL.Wrapping = fyne.TextWrapWord
	feedbackL.TextStyle = fyne.TextStyle{Bold: true}
	showFeedback := func(text string) {
		feedbackL.SetText(text)
	}

	discount := widget.NewEntry()
	discount.SetPlaceHolder("0.00")
	discount.SetText(u.posDiscount)
	method := widget.NewSelect(methodLabels, nil)
	if u.posMethod >= 0 && u.posMethod < len(methodLabels) {
		method.SetSelectedIndex(u.posMethod)
	} else {
		method.SetSelectedIndex(0)
	}
	tendered := widget.NewEntry()
	tendered.SetPlaceHolder("amount received")
	tendered.SetText(u.posTendered)
	completeBtn := widget.NewButton("Complete sale (F9)", nil)
	completeBtn.Importance = widget.HighImportance

	// Customer account selection. Walk-in customers are cash-only; selecting an
	// account allows a remaining balance to be charged to it.
	customers, err := u.app.ListCustomers(u.ctx(), u.token, "", false)
	if err != nil {
		customers = nil
	}
	customerByID := map[int64]domain.Customer{}
	customerNames := []string{"Walk-in customer"}
	customerIDs := []int64{0}
	nameFor := map[int64]string{0: "Walk-in customer"}
	seenName := map[string]int{}
	for _, c := range customers {
		label := c.Name
		if c.Phone != "" {
			label += " (" + c.Phone + ")"
		}
		seenName[label]++
		if seenName[label] > 1 {
			label += fmt.Sprintf(" #%d", c.ID)
		}
		customerByID[c.ID] = c
		customerNames = append(customerNames, label)
		customerIDs = append(customerIDs, c.ID)
		nameFor[c.ID] = label
	}
	customerSel := widget.NewSelect(customerNames, nil)
	if name, ok := nameFor[u.posCustomerID]; ok {
		customerSel.SetSelected(name)
	} else {
		u.posCustomerID, u.posCustomerName = 0, ""
		customerSel.SetSelected("Walk-in customer")
	}
	customerInfo := hint("")
	newCustomerBtn := widget.NewButton("New", func() {
		u.customerForm(domain.Customer{}, func() { u.navigate("pos") })
	})
	if !u.user.Role.Can(domain.PermCustomersManage) {
		newCustomerBtn.Hide()
	}

	// Split payments: a list of tenders added before checkout.
	payMin := []float32{95, 62, 62, 55, 80}
	payTable := newDataTable([]string{"Method", "Amount", "Received", "Change", "Reference"}, payMin)
	payTable.SetColumnAlignments([]fyne.TextAlign{fyne.TextAlignLeading, fyne.TextAlignTrailing, fyne.TextAlignTrailing, fyne.TextAlignTrailing, fyne.TextAlignLeading})
	payTable.SetFlexibleColumns(payMin, []float32{1.5, 0, 0, 0, 1})
	paySummary := widget.NewLabel("")
	paySummary.Wrapping = fyne.TextWrapWord
	addPaymentBtn := widget.NewButton("Add payment", nil)
	removePaymentBtn := widget.NewButton("Remove payment", nil)
	clearPaymentsBtn := widget.NewButton("Clear payments", nil)

	selectedMethod := func() domain.PaymentMethod {
		i := method.SelectedIndex()
		if i < 0 || i >= len(methodValues) {
			return domain.PayCash
		}
		return methodValues[i]
	}

	paymentsTotal := func() money.Money {
		var sum money.Money
		for _, p := range u.posPayments {
			sum += p.Amount
		}
		return sum
	}

	refreshPayments := func() {
		var rows [][]string
		for _, p := range u.posPayments {
			change := money.Money(0)
			if p.Method == domain.PayCash && p.Tendered > p.Amount {
				change = p.Tendered - p.Amount
			}
			rows = append(rows, []string{methodLabel(p.Method), u.fmtMoney(p.Amount), u.fmtMoney(p.Tendered), u.fmtMoney(change), p.Reference})
		}
		payTable.SetRows(rows)
		if len(u.posPayments) == 0 {
			paySummary.SetText("")
			method.Enable()
			tendered.Enable()
		} else {
			paySummary.SetText(fmt.Sprintf("Split payments total %s of %s.", u.fmtMoney(paymentsTotal()), u.fmtMoney(u.posPreview.Totals.Total)))
			method.Disable()
			tendered.Disable()
		}
	}

	updateCustomerInfo := func() {
		if u.posCustomerID == 0 {
			customerInfo.SetText("Walk-in customer. Enter full payment, or choose a customer account to allow a balance due.")
			return
		}
		c, ok := customerByID[u.posCustomerID]
		if !ok {
			customerInfo.SetText("")
			return
		}
		customerInfo.SetText(fmt.Sprintf("%s: credit limit %s, outstanding %s, available %s.",
			c.Name, u.fmtMoney(c.CreditLimit), u.fmtMoney(c.Outstanding), u.fmtMoney(c.AvailableCredit())))
	}

	// creditCovers reports whether the selected account can carry `amount` more
	// debt. The service re-checks this at checkout; the UI check only prevents
	// an avoidable failed sale.
	creditCovers := func(amount money.Money) bool {
		if u.posCustomerID == 0 || amount <= 0 {
			return false
		}
		c, ok := customerByID[u.posCustomerID]
		if !ok {
			return false
		}
		return c.CreditLimit > 0 && amount <= c.AvailableCredit()
	}
	creditMessage := func(amount money.Money) string {
		c, ok := customerByID[u.posCustomerID]
		if !ok {
			return "This customer account cannot carry the balance."
		}
		return fmt.Sprintf("Credit limit for %s is %s with %s outstanding; this balance needs %s more credit.",
			c.Name, u.fmtMoney(c.CreditLimit), u.fmtMoney(c.Outstanding), u.fmtMoney(amount))
	}

	// canComplete reports whether the current cart and payment can be sold.
	canComplete := func() bool {
		if u.posCompleting || len(u.posCart) == 0 || u.posPreviewErr != nil {
			return false
		}
		total := u.posPreview.Totals.Total
		if len(u.posPayments) > 0 {
			paid := paymentsTotal()
			if paid > total {
				return false
			}
			return paid == total || creditCovers(total-paid)
		}
		if method.SelectedIndex() < 0 || method.SelectedIndex() >= len(methodValues) {
			return false
		}
		if selectedMethod() != domain.PayCash {
			t, err := money.Parse(tendered.Text)
			return err == nil && t == total
		}
		if strings.TrimSpace(tendered.Text) == "" {
			return creditCovers(total)
		}
		t, err := money.Parse(tendered.Text)
		if err != nil {
			return false
		}
		return t >= total || creditCovers(total-t)
	}

	setCompleteEnabled := func() {
		if canComplete() && !u.posCompleting {
			completeBtn.Enable()
		} else {
			completeBtn.Disable()
		}
	}

	updateChange := func() {
		feedbackL.Importance = widget.MediumImportance
		changeDueL.SetText("-")
		if u.posPreviewErr != nil {
			feedbackL.Importance = widget.DangerImportance
			showFeedback(application.Friendly(u.posPreviewErr))
			return
		}
		if len(u.posCart) == 0 {
			showFeedback("")
			return
		}
		total := u.posPreview.Totals.Total
		if len(u.posPayments) > 0 {
			paid := paymentsTotal()
			switch {
			case paid > total:
				feedbackL.Importance = widget.DangerImportance
				showFeedback("Payments exceed the total by " + u.fmtMoney(paid-total) + ".")
			case paid == total:
				showFeedback("Paid in full.")
			case u.posCustomerID > 0:
				if !creditCovers(total - paid) {
					feedbackL.Importance = widget.DangerImportance
					showFeedback(creditMessage(total - paid))
					return
				}
				showFeedback("Balance " + u.fmtMoney(total-paid) + " will be charged to " + u.posCustomerName + ".")
			default:
				feedbackL.Importance = widget.WarningImportance
				showFeedback("Remaining " + u.fmtMoney(total-paid) + ". Add a payment or choose a customer account.")
			}
			return
		}
		m := selectedMethod()
		if m != domain.PayCash {
			if strings.TrimSpace(tendered.Text) == "" {
				showFeedback("Customer pays exactly " + u.fmtMoney(total) + " by " + methodLabel(m) + ".")
				return
			}
			t, err := money.Parse(tendered.Text)
			if err != nil {
				showFeedback("Enter the amount received.")
				return
			}
			if t < total {
				showFeedback("Short by " + u.fmtMoney(total-t))
			} else if t > total {
				showFeedback("Non-cash payments must equal the total exactly.")
			} else {
				showFeedback("Paid in full.")
			}
			return
		}
		if strings.TrimSpace(tendered.Text) == "" {
			if u.posCustomerID > 0 {
				if !creditCovers(total) {
					feedbackL.Importance = widget.DangerImportance
					showFeedback(creditMessage(total))
					return
				}
				showFeedback("No payment now: " + u.fmtMoney(total) + " will be charged to " + u.posCustomerName + ".")
			} else {
				showFeedback("Enter the cash received.")
			}
			return
		}
		t, err := money.Parse(tendered.Text)
		if err != nil {
			showFeedback("Enter the cash received.")
			return
		}
		if t >= total {
			changeDueL.SetText(u.fmtMoney(t - total))
			showFeedback("")
			return
		}
		changeDueL.SetText(u.fmtMoney(0))
		if u.posCustomerID > 0 {
			if !creditCovers(total - t) {
				feedbackL.Importance = widget.DangerImportance
				showFeedback(creditMessage(total - t))
				return
			}
			showFeedback("Received " + u.fmtMoney(t) + "; balance " + u.fmtMoney(total-t) + " will be charged to " + u.posCustomerName + ".")
		} else {
			showFeedback("Short by " + u.fmtMoney(total-t))
		}
	}

	refreshCart = func() {
		lines := make([]application.CartLine, len(u.posCart))
		for i, c := range u.posCart {
			lines[i] = application.CartLine{MedicineID: c.med.ID, Quantity: c.qty}
		}
		u.posPreview, u.posPreviewErr = application.SalePreview{}, nil
		var rows [][]string
		if len(u.posCart) > 0 {
			disc := money.Money(0)
			if strings.TrimSpace(discount.Text) != "" {
				d, err := money.Parse(discount.Text)
				if err != nil {
					u.posPreviewErr = fmt.Errorf("discount: %v", err)
				} else {
					disc = d
				}
			}
			if u.posPreviewErr == nil {
				prev, err := u.app.PreviewSale(u.ctx(), u.token, lines, disc)
				if err != nil {
					if errors.Is(err, domain.ErrUnauthenticated) {
						u.fail(err)
						return
					}
					u.posPreviewErr = err
				} else {
					u.posPreview = prev
				}
			}
			if len(u.posPreview.Items) > 0 {
				for _, l := range application.GroupSaleLines(u.posPreview.Items) {
					price := "mixed"
					if len(l.UnitPrices) > 0 && l.UnitPrices[0] == l.UnitPrices[len(l.UnitPrices)-1] {
						price = u.fmtMoney(l.UnitPrices[0])
					}
					rows = append(rows, []string{l.MedicineName, strconv.FormatInt(l.Quantity, 10), price, u.fmtMoney(l.LineTotal)})
				}
			}
		}
		if len(rows) == 0 { // fall back to showing the cart without prices (preview failed)
			for _, c := range u.posCart {
				rows = append(rows, []string{c.med.Name, strconv.FormatInt(c.qty, 10), "-", "-"})
			}
		}
		cartTable.SetRows(rows)
		if len(u.posCart) == 0 {
			cartEmpty.Show()
		} else {
			cartEmpty.Hide()
		}
		if len(u.posCart) == 0 {
			// An empty cart has no financial state: no discount, cash, split
			// payments or pending customer balance may survive into the next sale.
			u.posDiscount = ""
			u.posTendered = ""
			u.posPayments = nil
			discount.SetText("")
			tendered.SetText("")
		}
		if u.posPreviewErr != nil {
			subtotalL.SetText("-")
			discountL.SetText("-")
			taxL.SetText("-")
			totalL.SetText("-")
			completeBtn.Disable()
		} else {
			t := u.posPreview.Totals
			subtotalL.SetText(u.fmtMoney(t.Subtotal))
			if t.Discount > 0 {
				discountL.SetText("-" + u.fmtMoney(t.Discount))
			} else {
				discountL.SetText(u.fmtMoney(0))
			}
			taxL.SetText(u.fmtMoney(t.Tax))
			totalL.SetText(u.fmtMoney(t.Total))
		}
		refreshPayments()
		updateCustomerInfo()
		updateChange()
		setCompleteEnabled()
	}

	addToCart = func(m domain.Medicine, qty int64) {
		for i := range u.posCart {
			if u.posCart[i].med.ID == m.ID {
				u.posCart[i].qty += qty
				refreshCart()
				search.SetText("")
				u.win.Canvas().Focus(search)
				return
			}
		}
		u.posCart = append(u.posCart, cartLine{med: m, qty: qty})
		refreshCart()
		search.SetText("")
		u.win.Canvas().Focus(search)
	}

	editQuantity := func(i int) {
		if i < 0 || i >= len(u.posCart) {
			return
		}
		q := widget.NewEntry()
		q.SetText(strconv.FormatInt(u.posCart[i].qty, 10))
		form := container.NewVBox(fieldLabel("Quantity"), tall(q))
		u.formDialog("Set quantity", "Set quantity", form, fyne.NewSize(420, 190), func() error {
			n, err := parseQty(q.Text)
			if err != nil {
				return err
			}
			if n <= 0 {
				return errors.New("quantity must be greater than zero")
			}
			u.posCart[i].qty = n
			keep := i
			refreshCart()
			cartTable.Select(widget.TableCellID{Row: keep, Col: 0})
			return nil
		})
		u.win.Canvas().Focus(q)
	}
	cartTable.onEnter = func() {
		editQuantity(cartTable.selected)
	}
	clear := widget.NewButton("Clear cart", func() {
		u.confirmAction("Clear cart", "Remove all items from the cart?", "Clear cart", func() {
			u.posCart = nil
			u.posDiscount = ""
			u.posTendered = ""
			u.posPayments = nil
			discount.SetText("")
			tendered.SetText("")
			u.posSubmission = newSubmissionID()
			refreshCart()
		})
	})

	hold := widget.NewButton("Hold cart", func() {
		if len(u.posCart) == 0 {
			u.info("Cart is empty", "Add at least one medicine before parking the cart.")
			return
		}
		notes := widget.NewEntry()
		notes.SetPlaceHolder("optional note, e.g. customer went to the ATM")
		u.formDialog("Hold cart", "Hold", widget.NewForm(widget.NewFormItem("Note", notes)), fyne.NewSize(460, 180), func() error {
			var lines []application.CartLine
			for _, c := range u.posCart {
				lines = append(lines, application.CartLine{MedicineID: c.med.ID, Quantity: c.qty})
			}
			disc, err := parseMoneyField("discount", orZero(discount.Text))
			if err != nil {
				return err
			}
			h, err := u.app.HoldSale(u.ctx(), u.token, lines, disc, u.posCustomerID, notes.Text)
			if err != nil {
				return err
			}
			u.posCart = nil
			u.posDiscount = ""
			u.posTendered = ""
			u.posPayments = nil
			u.posCustomerID, u.posCustomerName = 0, ""
			u.posSubmission = newSubmissionID()
			discount.SetText("")
			tendered.SetText("")
			customerSel.SetSelected("Walk-in customer")
			refreshCart()
			u.info("Cart held", fmt.Sprintf("%s saved. Use \"Resume held\" to bring it back.", h.HoldNumber))
			return nil
		})
	})
	resume := widget.NewButton("Resume held", func() {
		u.heldSalesDialog(func(h domain.HeldSale) {
			var cart []cartLine
			for _, l := range h.Cart {
				m, err := u.app.GetMedicine(u.ctx(), u.token, l.MedicineID)
				if err != nil {
					u.fail(fmt.Errorf("parked cart: %v", err))
					return
				}
				cart = append(cart, cartLine{med: m, qty: l.Quantity})
			}
			u.posCart = cart
			u.posDiscount = h.Discount.String()
			u.posTendered = ""
			u.posPayments = nil
			u.posCustomerID, u.posCustomerName = h.CustomerID, h.CustomerName
			u.posSubmission = newSubmissionID()
			discount.SetText(u.posDiscount)
			tendered.SetText("")
			if name, ok := nameFor[h.CustomerID]; ok {
				customerSel.SetSelected(name)
			} else {
				customerSel.SetSelected("Walk-in customer")
			}
			refreshCart()
			u.info("Cart resumed", h.HoldNumber+" is back in the till.")
		})
	})

	discount.OnChanged = func(s string) { u.posDiscount = s; refreshCart() }
	tendered.OnChanged = func(s string) { u.posTendered = s; updateChange(); setCompleteEnabled() }
	method.OnChanged = func(string) {
		u.posMethod = method.SelectedIndex()
		updateChange()
		setCompleteEnabled()
	}
	customerSel.OnChanged = func(name string) {
		id := int64(0)
		for i, n := range customerNames {
			if n == name {
				id = customerIDs[i]
				break
			}
		}
		u.posCustomerID = id
		if id == 0 {
			u.posCustomerName = ""
		} else if c, ok := customerByID[id]; ok {
			u.posCustomerName = c.Name
		}
		updateCustomerInfo()
		updateChange()
		setCompleteEnabled()
	}

	addPaymentBtn.OnTapped = func() {
		if len(u.posCart) == 0 {
			u.info("Cart is empty", "Add medicines before taking a payment.")
			return
		}
		if u.posPreviewErr != nil {
			u.fail(u.posPreviewErr)
			return
		}
		total := u.posPreview.Totals.Total
		remaining := total - paymentsTotal()
		pm := widget.NewSelect(methodLabels, nil)
		pm.SetSelectedIndex(0)
		amount := widget.NewEntry()
		amount.SetPlaceHolder("amount applied to this sale")
		received := widget.NewEntry()
		received.SetPlaceHolder("cash handed over (optional)")
		ref := widget.NewEntry()
		ref.SetPlaceHolder("card/wallet reference (optional)")
		u.formDialog("Add payment", "Add", container.NewVBox(
			hint(fmt.Sprintf("Remaining on this sale: %s", u.fmtMoney(remaining))),
			widget.NewForm(
				widget.NewFormItem("Method", pm),
				widget.NewFormItem("Amount", amount),
				widget.NewFormItem("Cash received", received),
				widget.NewFormItem("Reference", ref))), fyne.NewSize(460, 340), func() error {
			amt, err := parseMoneyField("amount", amount.Text)
			if err != nil {
				return err
			}
			if amt <= 0 {
				return errors.New("amount must be greater than zero")
			}
			i := pm.SelectedIndex()
			if i < 0 || i >= len(methodValues) {
				return errors.New("choose a payment method")
			}
			m := methodValues[i]
			tender := amt
			if m == domain.PayCash && strings.TrimSpace(received.Text) != "" {
				tender, err = parseMoneyField("cash received", received.Text)
				if err != nil {
					return err
				}
				if tender < amt {
					return errors.New("cash received is less than the amount applied")
				}
			} else if m != domain.PayCash && strings.TrimSpace(received.Text) != "" {
				return errors.New("for non-cash payments leave cash received empty; the amount is applied exactly")
			}
			if paymentsTotal()+amt > total {
				return fmt.Errorf("payments would exceed the sale total of %s", u.fmtMoney(total))
			}
			u.posPayments = append(u.posPayments, application.PaymentRequest{Method: m, Amount: amt, Tendered: tender, Reference: ref.Text})
			refreshPayments()
			updateChange()
			setCompleteEnabled()
			return nil
		})
	}
	removePaymentBtn.OnTapped = func() {
		i := payTable.selected
		if i < 0 || i >= len(u.posPayments) {
			u.info("Select a payment", "Click a split-payment line first.")
			return
		}
		u.posPayments = append(u.posPayments[:i], u.posPayments[i+1:]...)
		refreshPayments()
		updateChange()
		setCompleteEnabled()
	}
	clearPaymentsBtn.OnTapped = func() {
		u.posPayments = nil
		refreshPayments()
		updateChange()
		setCompleteEnabled()
	}

	complete := func() {
		if u.posCompleting || len(u.posCart) == 0 || u.posPreviewErr != nil {
			return
		}
		u.posCompleting = true
		completeBtn.Disable()
		defer func() { u.posCompleting = false; refreshCart() }()

		req := application.CompleteSaleRequest{SubmissionID: u.posSubmission, CustomerID: u.posCustomerID}
		for _, c := range u.posCart {
			req.Lines = append(req.Lines, application.CartLine{MedicineID: c.med.ID, Quantity: c.qty})
		}
		if strings.TrimSpace(discount.Text) != "" {
			d, err := parseMoneyField("discount", discount.Text)
			if err != nil {
				u.fail(err)
				return
			}
			req.Discount = d
		}
		if len(u.posPayments) > 0 {
			req.Payments = append([]application.PaymentRequest(nil), u.posPayments...)
			req.Method = req.Payments[0].Method
		} else {
			req.Method = selectedMethod()
			if req.Method == domain.PayCash {
				if strings.TrimSpace(tendered.Text) != "" {
					t, err := parseMoneyField("cash received", tendered.Text)
					if err != nil {
						u.fail(err)
						return
					}
					req.Tendered = t
				}
			} else {
				req.Tendered = u.posPreview.Totals.Total
			}
		}
		res, err := u.app.CompleteSale(u.ctx(), u.token, req)
		if err != nil {
			u.fail(err) // the cart and submission id stay, so the cashier can fix the problem and retry safely
			return
		}
		u.posCart = nil
		u.posDiscount = ""
		u.posTendered = ""
		u.posPayments = nil
		u.posCustomerID, u.posCustomerName = 0, ""
		u.posSubmission = newSubmissionID()
		u.posPreview, u.posPreviewErr = application.SalePreview{}, nil
		discount.SetText("")
		tendered.SetText("")
		customerSel.SetSelected("Walk-in customer")
		u.showReceipt(res.Sale)
		runSearch(false)
	}
	completeBtn.OnTapped = complete
	tendered.OnSubmitted = func(string) { complete() }

	u.win.Canvas().AddShortcut(&desktop.CustomShortcut{KeyName: fyne.KeyF2}, func(fyne.Shortcut) { u.win.Canvas().Focus(search) })
	u.win.Canvas().AddShortcut(&desktop.CustomShortcut{KeyName: fyne.KeyF9}, func(fyne.Shortcut) { complete() })
	u.win.Canvas().AddShortcut(&desktop.CustomShortcut{KeyName: fyne.KeyF10}, func(fyne.Shortcut) { complete() })

	splitBtn := widget.NewButton("Split payment", func() {
		u.splitPaymentDialog(addPaymentBtn, removePaymentBtn, clearPaymentsBtn, payTable, paySummary)
	})
	// ---- layout: search left, cart centre, payment right --------------
	caption := func(text string) *widget.Label {
		l := widget.NewLabel(text)
		l.Importance = widget.MediumImportance
		return l
	}
	moneyLine := func(name string, value, field fyne.CanvasObject) fyne.CanvasObject {
		if field == nil {
			return container.NewBorder(nil, nil, caption(name), nil, value)
		}
		return container.NewBorder(nil, nil, caption(name), value, field)
	}
	clear.Importance, hold.Importance, resume.Importance = widget.LowImportance, widget.LowImportance, widget.LowImportance

	var customerAction fyne.CanvasObject
	if u.user.Role.Can(domain.PermCustomersManage) {
		customerAction = tall(newCustomerBtn)
	}
	customerRow := container.NewBorder(nil, nil, caption("Customer"), customerAction, tall(customerSel))

	leftTop := container.NewVBox(
		fieldLabel("Find medicine"), tall(search), resultsHint, resultsMsg,
		container.NewStack(func() fyne.CanvasObject {
			r := canvas.NewRectangle(color.Transparent)
			r.SetMinSize(fyne.NewSize(0, 180))
			return r
		}(), container.NewVScroll(results)))
	cartHint := hint("Select a cart row and press Enter to edit its quantity.")
	leftPanel := container.NewBorder(leftTop, cartHint, nil, nil, container.NewStack(cartTable, cartEmpty))

	totalName := widget.NewLabelWithStyle("Total", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	totalName.SizeName = theme.SizeNameSubHeadingText
	changeName := widget.NewLabelWithStyle("Change due", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	changeName.SizeName = theme.SizeNameSubHeadingText
	payTop := container.New(verticalGapLayout{gap: spaceXS},
		sectionLabel("Payment"),
		customerRow,
		customerInfo,
		container.NewGridWithColumns(2,
			moneyLine("Subtotal", subtotalL, nil),
			moneyLine(u.taxLabel(), taxL, nil)),
		moneyLine("Discount", discountL, tall(discount)),
		container.NewBorder(nil, nil, totalName, nil, totalL),
		container.NewBorder(nil, nil, changeName, nil, changeDueL),
		widget.NewSeparator(),
		fieldLabel("Payment method"),
		container.NewBorder(nil, nil, nil, tall(splitBtn), tall(method)),
		fieldLabel("Cash received (F8)"),
		tall(tendered),
		feedbackL,
	)
	cartActions := container.NewHBox(tall(hold), tall(resume), tall(clear))
	rightPanel := surfaceCardWithPadding(container.NewBorder(
		payTop,
		container.NewVBox(tall(completeBtn), cartActions),
		nil, nil, nil,
	), spaceL)

	split := container.New(weightedLayout{weights: []float32{2, 1}, gap: spaceL}, leftPanel, rightPanel)
	refreshCart()
	return container.NewBorder(u.pageHeader("Point of Sale"), nil, nil, nil, container.NewVScroll(split))
}

// splitPaymentDialog keeps the split-payment controls out of the checkout
// footer while preserving add, remove and clear behaviour.
func (u *UI) splitPaymentDialog(addBtn, removeBtn, clearBtn *widget.Button, table *dataTable, summary *widget.Label) {
	content := container.NewBorder(
		container.NewVBox(
			container.NewHBox(addBtn, removeBtn, clearBtn),
			hint("Add several tenders before completing the sale. Each tender is applied to this sale only.")),
		container.NewVBox(summary), nil, nil,
		container.NewGridWrap(fyne.NewSize(520, 170), table))
	d := newInfoDialog(u, "Split payment", content, fyne.NewSize(620, 340))
	d.Show()
}

// heldSalesDialog lists parked carts. Resuming removes the hold in the
// application layer, so the same cart cannot be sold twice.
func (u *UI) heldSalesDialog(onResume func(domain.HeldSale)) {
	table := newDataTable([]string{"Hold", "When", "Cashier", "Customer", "Items", "Note"}, []float32{110, 140, 130, 170, 70, 220})
	var list []domain.HeldSale
	var dlg dialog.Dialog
	reload := func() {
		held, err := u.app.ListHeldSales(u.ctx(), u.token)
		if err != nil {
			u.fail(err)
			return
		}
		list = held
		var rows [][]string
		for _, h := range held {
			customer := h.CustomerName
			if customer == "" {
				customer = "Walk-in"
			}
			rows = append(rows, []string{h.HoldNumber, h.CreatedAt.Local().Format("2006-01-02 15:04"), h.CashierName,
				customer, strconv.Itoa(len(h.Cart)), h.Notes})
		}
		table.SetRows(rows)
	}
	resumeBtn := widget.NewButton("Resume selected", func() {
		if table.selected < 0 || table.selected >= len(list) {
			u.info("Select a parked cart", "Click a row in the list first.")
			return
		}
		h, err := u.app.ResumeHeldSale(u.ctx(), u.token, list[table.selected].ID)
		if err != nil {
			u.fail(err)
			return
		}
		dlg.Hide()
		onResume(h)
	})
	resumeBtn.Importance = widget.HighImportance
	deleteBtn := widget.NewButton("Delete hold", func() {
		if table.selected < 0 || table.selected >= len(list) {
			u.info("Select a parked cart", "Click a row in the list first.")
			return
		}
		h := list[table.selected]
		u.confirm("Delete parked cart", "Delete "+h.HoldNumber+"? The cart is discarded; stock was never touched.", func() {
			if err := u.app.DeleteHeldSale(u.ctx(), u.token, h.ID); err != nil {
				u.fail(err)
				return
			}
			reload()
		})
	})
	reload()
	content := container.NewBorder(container.NewVBox(
		container.NewHBox(resumeBtn, deleteBtn),
		hint("Holding a cart does not reserve stock. Stock is checked again when the sale is completed.")),
		nil, nil, nil, table)
	dlg = newInfoDialog(u, "Parked carts", content, fyne.NewSize(900, 500))
	dlg.Show()
}

func (u *UI) taxLabel() string {
	if u.settings.TaxEnabled {
		return u.settings.TaxName
	}
	return "Tax"
}

func bpText(bp int64) string {
	whole, frac := bp/100, bp%100
	if frac == 0 {
		return fmt.Sprintf("%d%%", whole)
	}
	return fmt.Sprintf("%d.%02d%%", whole, frac)
}

// showReceipt displays the printable receipt for a finished (or looked-up) sale.
func (u *UI) showReceipt(sale domain.Sale) {
	text, err := u.app.ReceiptText(u.ctx(), u.token, sale.ID)
	if err != nil {
		u.fail(err)
		return
	}
	body := widget.NewLabel(text)
	body.TextStyle = fyne.TextStyle{Monospace: true}
	scroll := container.NewVScroll(body)
	var printBtn *widget.Button
	printBtn = widget.NewButton("Print to default printer", func() {
		printBtn.Disable()
		ctx, token := u.ctx(), u.token
		go func() {
			err := u.app.PrintReceipt(ctx, token, sale.ID)
			fyne.Do(func() {
				printBtn.Enable()
				if err != nil {
					u.info("Printing unavailable", "The receipt could not be sent to the default printer:\n"+err.Error()+"\n\nUse 'Save and open receipt' to print it manually.")
					return
				}
				u.info("Sent to printer", "The receipt was sent to the default printer.")
			})
		}()
	})
	openBtn := widget.NewButton("Save and open receipt", func() {
		path, err := u.app.SaveReceiptFile(u.ctx(), u.token, sale.ID)
		if err != nil {
			u.fail(err)
			return
		}
		uri := &url.URL{Scheme: "file", Path: filepathToURLPath(path)}
		if err := u.fyneApp.OpenURL(uri); err != nil {
			u.info("Receipt saved", "The receipt was saved to:\n"+path+"\n\nOpen it with any program and print it.")
		}
	})
	actions := container.NewHBox(printBtn, openBtn)
	content := container.NewBorder(nil, actions, nil, nil, scroll)
	d := newInfoDialog(u, "Receipt "+sale.ReceiptNumber, content, fyne.NewSize(460, 560))
	d.Show()
}

func filepathToURLPath(p string) string {
	p = strings.ReplaceAll(p, "\\", "/")
	if !strings.HasPrefix(p, "/") {
		p = "/" + p // Windows drive paths: C:/x -> /C:/x
	}
	return p
}
