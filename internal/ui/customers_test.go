package ui

import (
	"reflect"
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"pharmacy-pos/internal/application"
	"pharmacy-pos/internal/domain"
)

const (
	custColName = iota
	custColPhone
	custColCreditLimit
	custColOutstanding
	custColAvailable
	custColSales
	custColLastSale
)

type customerFixture struct {
	acme     domain.Customer
	atLimit  domain.Customer
	cashOnly domain.Customer
	archived domain.Customer
}

// seedCustomerFixture gives the Customers screen representative accounts:
// a normal credit customer, one at the limit, a cash-only account with a
// balance (therefore over its limit) and an archived account.
func seedCustomerFixture(t *testing.T, g *guiEnv) customerFixture {
	t.Helper()
	tok := g.ui.token
	must(t, g.app.SeedDemoData(g.ctx, tok))
	meds, err := g.app.ListMedicines(g.ctx, tok, "", false)
	must(t, err)
	var paraID, ibuID int64
	for _, m := range meds {
		switch m.Name {
		case "Paracetamol 500mg":
			paraID = m.ID
		case "Ibuprofen 400mg":
			ibuID = m.ID
		}
	}
	if paraID == 0 || ibuID == 0 {
		t.Fatal("demo medicines missing")
	}

	var f customerFixture
	f.acme, err = g.app.CreateCustomer(g.ctx, tok, domain.Customer{
		Name: "Acme Clinic", Phone: "0300-1234567", CreditLimit: testMoney(t, "100"),
	})
	must(t, err)
	f.atLimit, err = g.app.CreateCustomer(g.ctx, tok, domain.Customer{
		Name: "At Limit Clinic", Phone: "0321-7654321", CreditLimit: testMoney(t, "30"),
	})
	must(t, err)
	f.cashOnly, err = g.app.CreateCustomer(g.ctx, tok, domain.Customer{
		Name: "Walk-in Cash Account", Phone: "", CreditLimit: testMoney(t, "50"),
	})
	must(t, err)
	f.archived, err = g.app.CreateCustomer(g.ctx, tok, domain.Customer{
		Name: "Old Archived Clinic", Phone: "0333-0000000", CreditLimit: testMoney(t, "100"),
	})
	must(t, err)

	creditSale := func(customerID, medicineID, qty int64, id string) {
		t.Helper()
		_, err := g.app.CompleteSale(g.ctx, tok, application.CompleteSaleRequest{
			SubmissionID: id,
			CustomerID:   customerID,
			Lines:        []application.CartLine{{MedicineID: medicineID, Quantity: qty}},
		})
		must(t, err)
	}
	creditSale(f.acme.ID, paraID, 25, "cust-fixture-acme")       // 50.00 outstanding
	creditSale(f.atLimit.ID, paraID, 15, "cust-fixture-atlimit") // 30.00, at limit
	creditSale(f.cashOnly.ID, ibuID, 5, "cust-fixture-cashonly") // 20.00; limit lowered to 0
	f.cashOnly.CreditLimit = 0
	_, err = g.app.UpdateCustomer(g.ctx, tok, f.cashOnly)
	must(t, err)
	must(t, g.app.ArchiveCustomer(g.ctx, tok, f.archived.ID))
	return f
}

type customersWidgets struct {
	table   *dataTable
	headers []*headerCell
	cells   []*styledCell
	search  *shortcutEntry
}

func customersWidgetsOf(t *testing.T, g *guiEnv) customersWidgets {
	t.Helper()
	var ws customersWidgets
	walk(g.content(), func(o fyne.CanvasObject) {
		switch v := o.(type) {
		case *dataTable:
			if ws.table == nil {
				ws.table = v
			}
		case *headerCell:
			ws.headers = append(ws.headers, v)
		case *styledCell:
			ws.cells = append(ws.cells, v)
		case *shortcutEntry:
			if ws.search == nil {
				ws.search = v
			}
		}
	})
	if ws.table == nil {
		t.Fatal("customers table not found")
	}
	if ws.search == nil {
		t.Fatal("customers search entry not found")
	}
	return ws
}

func openCustomersScreen(t *testing.T, g *guiEnv) customersWidgets {
	t.Helper()
	b := g.ui.navBtns["customers"]
	if b == nil {
		t.Fatal("no Customers navigation button")
	}
	test.Tap(b)
	if g.ui.current != "customers" {
		t.Fatalf("current screen = %q, want customers", g.ui.current)
	}
	g.ui.win.Content().Refresh()
	return customersWidgetsOf(t, g)
}

func buttonsWithText(root fyne.CanvasObject, text string) []*widget.Button {
	var out []*widget.Button
	walk(root, func(o fyne.CanvasObject) {
		if b, ok := o.(*widget.Button); ok && b.Text == text {
			out = append(out, b)
		}
	})
	return out
}

func buttonWithText(root fyne.CanvasObject, text string) *widget.Button {
	b := buttonsWithText(root, text)
	if len(b) == 0 {
		return nil
	}
	return b[0]
}

func rowOfCustomer(table *dataTable, name string) int {
	for i, row := range table.rows {
		if len(row) > 0 && row[0] == name {
			return i
		}
	}
	return -1
}

func headerForCol(ws customersWidgets, col int) *headerCell {
	for _, h := range ws.headers {
		if h.col == col {
			return h
		}
	}
	return nil
}

func styledCellWithText(ws customersWidgets, text string) *styledCell {
	for _, c := range ws.cells {
		if c.style.text == text {
			return c
		}
	}
	return nil
}

func styledCellAt(ws customersWidgets, row, col int) *styledCell {
	for _, c := range ws.cells {
		if c.row == row && c.col == col {
			return c
		}
	}
	return nil
}

func findCheck(root fyne.CanvasObject, text string) *widget.Check {
	var found *widget.Check
	walk(root, func(o fyne.CanvasObject) {
		if c, ok := o.(*widget.Check); ok && c.Text == text && found == nil {
			found = c
		}
	})
	return found
}

func findLabelWithText(root fyne.CanvasObject, text string, boldOnly bool) *widget.Label {
	var found *widget.Label
	walk(root, func(o fyne.CanvasObject) {
		if l, ok := o.(*widget.Label); ok && l.Text == text && (!boldOnly || l.TextStyle.Bold) && found == nil {
			found = l
		}
	})
	return found
}

func removeTopOverlay(t *testing.T, g *guiEnv) {
	t.Helper()
	overlays := g.ui.win.Canvas().Overlays()
	if top := overlays.Top(); top != nil {
		overlays.Remove(top)
	}
}

func dispatchCanvasShortcut(t *testing.T, c fyne.Canvas, shortcut fyne.Shortcut) {
	t.Helper()
	if dispatcher, ok := c.(interface{ TypedShortcut(fyne.Shortcut) }); ok {
		dispatcher.TypedShortcut(shortcut)
		return
	}
	// The test canvas wraps the software canvas in an interface that hides
	// TypedShortcut. Reach the embedded canvas that implements ShortcutHandler.
	v := reflect.ValueOf(c)
	if v.Kind() == reflect.Ptr && !v.IsNil() && v.Elem().Kind() == reflect.Struct {
		field := v.Elem().FieldByName("WindowlessCanvas")
		if field.IsValid() && field.CanInterface() {
			if dispatcher, ok := field.Interface().(interface{ TypedShortcut(fyne.Shortcut) }); ok {
				dispatcher.TypedShortcut(shortcut)
				return
			}
		}
	}
	t.Fatalf("canvas %T does not dispatch shortcuts", c)
}

func TestCustomersTableContentStylingAndLayout(t *testing.T) {
	g := newGUI(t)
	g.setup("owner", "The Owner", "OwnerPass123")
	g.login("owner", "OwnerPass123")
	seedCustomerFixture(t, g)
	ws := openCustomersScreen(t, g)
	root := g.content()

	if len(ws.table.rows) != 3 {
		t.Fatalf("rows = %d, want 3 active customers", len(ws.table.rows))
	}
	if !ws.table.Visible() {
		t.Fatal("table should be visible when customers exist")
	}
	if hasText(root, "No customers yet") {
		t.Fatal("empty state should be hidden when customers exist")
	}

	// Summary shows the active customer count and total outstanding.
	total := g.ui.fmtMoney(testMoney(t, "100"))
	if !hasText(root, "3 customers") || !hasText(root, "Total outstanding: "+total) {
		t.Fatalf("summary missing count/total; want 3 customers and %s", total)
	}

	// Role-specific short hint replaced the long italic note.
	if !hasText(root, "Credit limit 0 means cash only.") || !hasText(root, "click a column heading to sort") {
		t.Fatal("admin hint text missing")
	}

	// Add customer is in the title row at the top right.
	adds := buttonsWithText(root, "Add customer")
	if len(adds) < 1 {
		t.Fatal("admin has no Add customer button")
	}
	var topAdd *widget.Button
	for _, b := range adds {
		if topAdd == nil {
			topAdd = b
			continue
		}
		if fyne.CurrentApp().Driver().AbsolutePositionForObject(b).Y <
			fyne.CurrentApp().Driver().AbsolutePositionForObject(topAdd).Y {
			topAdd = b
		}
	}
	titleLbl := findLabelWithText(root, "Customers", true)
	if titleLbl == nil {
		t.Fatal("Customers title label not found")
	}
	titlePos := fyne.CurrentApp().Driver().AbsolutePositionForObject(titleLbl)
	addPos := fyne.CurrentApp().Driver().AbsolutePositionForObject(topAdd)
	if addPos.X <= titlePos.X+200 {
		t.Fatalf("Add customer should be at the right of the title, title x=%.1f add x=%.1f", titlePos.X, addPos.X)
	}
	if d := addPos.Y - titlePos.Y; d < -20 || d > 20 {
		t.Fatalf("Add customer should be beside the title, y delta %.1f", d)
	}

	// Actions start disabled until a row is selected.
	edit := buttonWithText(root, "Edit")
	pay := buttonWithText(root, "Record payment")
	statement := buttonWithText(root, "Statement")
	archive := buttonWithText(root, "Archive")
	if edit == nil || pay == nil || statement == nil || archive == nil {
		t.Fatalf("missing admin action buttons: edit=%v pay=%v statement=%v archive=%v", edit, pay, statement, archive)
	}
	if !edit.Disabled() || !pay.Disabled() || !statement.Disabled() || !archive.Disabled() {
		t.Fatal("action buttons must be disabled before a row is selected")
	}

	// Row content, currency formatting and label text.
	acme := rowOfCustomer(ws.table, "Acme Clinic")
	atLimit := rowOfCustomer(ws.table, "At Limit Clinic")
	cashOnly := rowOfCustomer(ws.table, "Walk-in Cash Account")
	if acme < 0 || atLimit < 0 || cashOnly < 0 {
		t.Fatalf("missing fixture rows: acme=%d atLimit=%d cashOnly=%d", acme, atLimit, cashOnly)
	}
	wantRows := map[int][]string{
		acme: {
			"Acme Clinic", "0300-1234567", g.ui.fmtMoney(testMoney(t, "100")),
			g.ui.fmtMoney(testMoney(t, "50")), g.ui.fmtMoney(testMoney(t, "50")), "1",
		},
		atLimit: {
			"At Limit Clinic", "0321-7654321", g.ui.fmtMoney(testMoney(t, "30")),
			g.ui.fmtMoney(testMoney(t, "30")), g.ui.fmtMoney(testMoney(t, "0")) + " (at limit)", "1",
		},
		cashOnly: {
			"Walk-in Cash Account", "", "Cash only",
			g.ui.fmtMoney(testMoney(t, "20")), g.ui.fmtMoney(testMoney(t, "0")) + " (over limit)", "1",
		},
	}
	for row, want := range wantRows {
		got := ws.table.rows[row]
		if len(got) != 7 {
			t.Fatalf("row %d has %d columns, want 7", row, len(got))
		}
		for col, wantText := range want {
			if got[col] != wantText {
				t.Errorf("row %d col %d = %q, want %q", row, col, got[col], wantText)
			}
		}
		if got[custColLastSale] == "" || got[custColLastSale] == "never" {
			t.Errorf("row %d last sale = %q, want a recent timestamp", row, got[custColLastSale])
		}
	}

	// Numeric columns align trailing; Customer stays leading.
	if ws.table.alignment(custColName) != fyne.TextAlignLeading {
		t.Error("Customer column should be leading aligned")
	}
	for _, col := range []int{custColCreditLimit, custColOutstanding, custColAvailable, custColSales} {
		if ws.table.alignment(col) != fyne.TextAlignTrailing {
			t.Errorf("column %d should be right aligned", col)
		}
		h := headerForCol(ws, col)
		if h == nil {
			t.Fatalf("no header for column %d", col)
		}
		if h.label.Alignment != fyne.TextAlignTrailing {
			t.Errorf("header %q alignment = %v, want trailing", h.label.Text, h.label.Alignment)
		}
		if !h.label.TextStyle.Bold {
			t.Errorf("header %q should be bold", h.label.Text)
		}
	}

	// Customer gets the most width; Last sale is narrower.
	custHead := headerForCol(ws, custColName)
	lastHead := headerForCol(ws, custColLastSale)
	if custHead == nil || lastHead == nil {
		t.Fatal("missing Customer/Last sale headers")
	}
	if custHead.Size().Width <= 0 {
		t.Fatalf("header width not laid out: %v", custHead.Size())
	}
	for _, h := range ws.headers {
		if h != custHead && custHead.Size().Width <= h.Size().Width {
			t.Errorf("Customer width %.0f should exceed column %q width %.0f", custHead.Size().Width, h.label.Text, h.Size().Width)
		}
	}
	if lastHead.Size().Width >= custHead.Size().Width {
		t.Errorf("Last sale width %.0f should be narrower than Customer %.0f", lastHead.Size().Width, custHead.Size().Width)
	}

	// Limit states use text, danger emphasis and a badge, not colour alone.
	atLimitCell := styledCellWithText(ws, g.ui.fmtMoney(testMoney(t, "0"))+" (at limit)")
	if atLimitCell == nil {
		t.Fatal("at-limit styled cell not found")
	}
	if atLimitCell.style.align != fyne.TextAlignTrailing || !atLimitCell.style.bold ||
		atLimitCell.style.importance != widget.DangerImportance || atLimitCell.style.badge != theme.ColorNameError {
		t.Errorf("at-limit available style = %+v", atLimitCell.style)
	}
	overLimitCell := styledCellWithText(ws, g.ui.fmtMoney(testMoney(t, "0"))+" (over limit)")
	if overLimitCell == nil {
		t.Fatal("over-limit styled cell not found")
	}
	if overLimitCell.style.align != fyne.TextAlignTrailing || !overLimitCell.style.bold ||
		overLimitCell.style.importance != widget.DangerImportance || overLimitCell.style.badge != theme.ColorNameError {
		t.Errorf("over-limit available style = %+v", overLimitCell.style)
	}
	out30 := styledCellAt(ws, atLimit, custColOutstanding)
	if out30 == nil {
		t.Fatal("at-limit Outstanding cell not found")
	}
	if out30.style.align != fyne.TextAlignTrailing || !out30.style.bold ||
		out30.style.importance != widget.DangerImportance || out30.style.badge != "" {
		t.Errorf("at-limit outstanding style = %+v", out30.style)
	}
	cashCell := styledCellWithText(ws, "Cash only")
	if cashCell == nil {
		t.Fatal("Cash only cell not found")
	}
	if cashCell.style.align != fyne.TextAlignTrailing || cashCell.style.badge != "" {
		t.Errorf("cash-only credit limit style = %+v", cashCell.style)
	}
}

func TestCustomersSelectionActionsAndSorting(t *testing.T) {
	g := newGUI(t)
	g.setup("owner", "The Owner", "OwnerPass123")
	g.login("owner", "OwnerPass123")
	seedCustomerFixture(t, g)
	ws := openCustomersScreen(t, g)
	root := g.content()

	edit := buttonWithText(root, "Edit")
	pay := buttonWithText(root, "Record payment")
	statement := buttonWithText(root, "Statement")
	archive := buttonWithText(root, "Archive")
	if edit == nil || pay == nil || statement == nil || archive == nil {
		t.Fatal("admin action buttons missing")
	}

	// Selecting an active customer enables actions and labels the button Archive.
	acme := rowOfCustomer(ws.table, "Acme Clinic")
	ws.table.Select(widget.TableCellID{Row: acme, Col: 0})
	if edit.Disabled() || pay.Disabled() || statement.Disabled() || archive.Disabled() {
		t.Fatal("action buttons should enable after selecting a row")
	}
	if archive.Text != "Archive" {
		t.Fatalf("archive label for active customer = %q, want Archive", archive.Text)
	}

	test.Tap(archive)
	confirmation := g.ui.win.Canvas().Overlays().Top()
	if confirmation == nil || buttonWithText(confirmation, "Archive customer") == nil {
		t.Fatal("archive confirmation should name the action")
	}
	test.Tap(buttonWithText(confirmation, "Cancel"))

	// Each action opens its dialog for the selected customer.
	test.Tap(edit)
	top := g.ui.win.Canvas().Overlays().Top()
	if top == nil || !hasText(top, "Edit customer") {
		t.Fatal("Edit did not open the edit customer form")
	}
	removeTopOverlay(t, g)

	test.Tap(pay)
	top = g.ui.win.Canvas().Overlays().Top()
	if top == nil || !hasText(top, "Record customer payment") {
		t.Fatal("Record payment did not open the payment dialog")
	}
	removeTopOverlay(t, g)

	test.Tap(statement)
	top = g.ui.win.Canvas().Overlays().Top()
	if top == nil || !hasText(top, "Customer statement: Acme Clinic") {
		t.Fatal("Statement did not open the customer statement")
	}
	removeTopOverlay(t, g)

	// Clearing selection disables all actions again.
	ws.table.UnselectAll()
	if !edit.Disabled() || !pay.Disabled() || !statement.Disabled() || !archive.Disabled() {
		t.Fatal("action buttons should disable when selection is cleared")
	}
	if archive.Text != "Archive" {
		t.Fatalf("archive label without selection = %q, want Archive", archive.Text)
	}

	// Show archived adds the archived account; selecting it switches the label to Restore.
	showArchived := findCheck(root, "Show archived")
	if showArchived == nil {
		t.Fatal("Show archived checkbox not found")
	}
	test.Tap(showArchived)
	if !showArchived.Checked {
		t.Fatal("Show archived should toggle when tapped")
	}
	g.ui.win.Content().Refresh()
	ws = customersWidgetsOf(t, g)
	if len(ws.table.rows) != 4 {
		t.Fatalf("rows with archived shown = %d, want 4", len(ws.table.rows))
	}
	archived := rowOfCustomer(ws.table, "Old Archived Clinic (archived)")
	if archived < 0 {
		t.Fatal("archived customer should be labelled and shown")
	}
	ws.table.Select(widget.TableCellID{Row: archived, Col: 0})
	if archive.Text != "Restore" {
		t.Fatalf("action label for archived customer = %q, want Restore", archive.Text)
	}
	if edit.Disabled() || archive.Disabled() {
		t.Fatal("Restore/Edit should be enabled for the selected archived customer")
	}
	test.Tap(showArchived)
	g.ui.win.Content().Refresh()
	ws = customersWidgetsOf(t, g)
	if len(ws.table.rows) != 3 {
		t.Fatalf("rows with archived hidden = %d, want 3", len(ws.table.rows))
	}
	if !edit.Disabled() || !archive.Disabled() || archive.Text != "Archive" {
		t.Fatal("hiding archived data should reset selection and Archive label")
	}

	// Sorting by Customer toggles ascending/descending and shows an arrow.
	custHeader := headerForCol(ws, custColName)
	if custHeader == nil {
		t.Fatal("Customer header not found")
	}
	test.Tap(custHeader)
	g.ui.win.Content().Refresh()
	ws = customersWidgetsOf(t, g)
	wantAsc := []string{"Acme Clinic", "At Limit Clinic", "Walk-in Cash Account"}
	for i, want := range wantAsc {
		if got := ws.table.rows[i][custColName]; got != want {
			t.Errorf("ascending row %d = %q, want %q", i, got, want)
		}
	}
	if h := headerForCol(ws, custColName); h == nil || !strings.Contains(h.label.Text, "▲") {
		t.Fatalf("Customer header should show ascending arrow, got %v", h)
	}
	test.Tap(headerForCol(ws, custColName))
	g.ui.win.Content().Refresh()
	ws = customersWidgetsOf(t, g)
	for i, want := range []string{"Walk-in Cash Account", "At Limit Clinic", "Acme Clinic"} {
		if got := ws.table.rows[i][custColName]; got != want {
			t.Errorf("descending row %d = %q, want %q", i, got, want)
		}
	}
	if h := headerForCol(ws, custColName); h == nil || !strings.Contains(h.label.Text, "▼") {
		t.Fatalf("Customer header should show descending arrow, got %v", h)
	}

	// Sorting by Credit limit uses amounts, not text: 0 < 30 < 100.
	walkRow := rowOfCustomer(ws.table, "Walk-in Cash Account")
	if walkRow < 0 {
		t.Fatal("Walk-in Cash Account row missing before sorting")
	}
	ws.table.Select(widget.TableCellID{Row: walkRow, Col: 0})
	test.Tap(headerForCol(ws, custColCreditLimit))
	g.ui.win.Content().Refresh()
	ws = customersWidgetsOf(t, g)
	wantByLimitAsc := []string{"Walk-in Cash Account", "At Limit Clinic", "Acme Clinic"}
	for i, want := range wantByLimitAsc {
		if got := ws.table.rows[i][custColName]; got != want {
			t.Errorf("credit-limit ascending row %d = %q, want %q", i, got, want)
		}
	}
	if h := headerForCol(ws, custColCreditLimit); h == nil || !strings.Contains(h.label.Text, "▲") {
		t.Fatal("Credit limit header should show ascending arrow")
	}
	if h := headerForCol(ws, custColName); h == nil || strings.Contains(h.label.Text, "▲") || strings.Contains(h.label.Text, "▼") {
		t.Fatalf("old sort arrow should be cleared from Customer header, got %v", h)
	}
	if ws.table.selected != 0 || ws.table.rows[ws.table.selected][custColName] != "Walk-in Cash Account" {
		t.Fatalf("selection was not preserved after sorting: selected=%d rows=%v", ws.table.selected, ws.table.rows)
	}
	if edit.Disabled() {
		t.Fatal("actions should remain enabled after sorting keeps the selection")
	}

	test.Tap(headerForCol(ws, custColCreditLimit))
	g.ui.win.Content().Refresh()
	ws = customersWidgetsOf(t, g)
	for i, want := range []string{"Acme Clinic", "At Limit Clinic", "Walk-in Cash Account"} {
		if got := ws.table.rows[i][custColName]; got != want {
			t.Errorf("credit-limit descending row %d = %q, want %q", i, got, want)
		}
	}
	if h := headerForCol(ws, custColCreditLimit); h == nil || !strings.Contains(h.label.Text, "▼") {
		t.Fatal("Credit limit header should show descending arrow")
	}
	if ws.table.selected != 2 || ws.table.rows[ws.table.selected][custColName] != "Walk-in Cash Account" {
		t.Fatalf("selection should follow the customer across sorts: selected=%d rows=%v", ws.table.selected, ws.table.rows)
	}
}

func TestCustomersEmptySearchAndCashierEmptyState(t *testing.T) {
	g := newGUI(t)
	g.setup("owner", "The Owner", "OwnerPass123")
	g.login("owner", "OwnerPass123")
	ws := openCustomersScreen(t, g)
	root := g.content()

	if !hasText(root, "0 customers") || !hasText(root, "Total outstanding: "+g.ui.fmtMoney(testMoney(t, "0"))) {
		t.Fatal("empty summary should show zero customers and zero outstanding")
	}
	if !hasText(root, "No customers yet") || !hasText(root, "Add a customer to start tracking credit sales and payments.") {
		t.Fatal("admin empty state text missing")
	}
	if ws.table.Visible() {
		t.Fatal("table should be hidden while empty state is shown")
	}
	adds := buttonsWithText(root, "Add customer")
	if len(adds) != 2 {
		t.Fatalf("admin empty state should have top and state Add buttons, got %d", len(adds))
	}
	for _, name := range []string{"Edit", "Record payment", "Statement", "Archive"} {
		b := buttonWithText(root, name)
		if b == nil || !b.Disabled() {
			t.Fatalf("%s button should exist and be disabled while empty", name)
		}
	}

	test.Tap(adds[len(adds)-1])
	top := g.ui.win.Canvas().Overlays().Top()
	if top == nil || !hasText(top, "Add customer") || !hasText(top, "Customer name *") {
		t.Fatal("empty-state Add customer did not open the customer form")
	}
	removeTopOverlay(t, g)

	// Searching with no customers gives the no-match state with Clear search, not Add.
	ws.search.SetText("ghost")
	g.ui.win.Content().Refresh()
	ws = customersWidgetsOf(t, g)
	root = g.content()
	if !hasText(root, "No customers match your search") || !strings.Contains(searchDetailText(root), "ghost") {
		t.Fatal("no-match state should explain the failed search")
	}
	if len(buttonsWithText(root, "Add customer")) != 1 {
		t.Fatal("no-match state should offer Clear search instead of the empty Add action")
	}
	clear := buttonWithText(root, "Clear search")
	if clear == nil {
		t.Fatal("Clear search button missing in no-match state")
	}
	test.Tap(clear)
	g.ui.win.Content().Refresh()
	ws = customersWidgetsOf(t, g)
	if ws.search.Text() != "" {
		t.Fatalf("Clear search left query %q", ws.search.Text())
	}
	if g.ui.win.Canvas().Focused() != ws.search {
		t.Fatal("Clear search should focus the search box")
	}
	root = g.content()
	if !hasText(root, "No customers yet") || len(buttonsWithText(root, "Add customer")) != 2 {
		t.Fatal("clearing search should restore the admin empty state")
	}

	// A cashier on an empty database gets instructions, but no Add customer control.
	_, err := g.app.CreateUser(g.ctx, g.ui.token, "cashier1", "Cashier One", "CashierPass1", domain.RoleCashier)
	must(t, err)
	g.ui.logout()
	g.login("cashier1", "CashierPass1")
	ws = openCustomersScreen(t, g)
	root = g.content()
	if !hasText(root, "No customers yet") || !hasText(root, "Ask an administrator or pharmacist to add the first customer account.") {
		t.Fatal("cashier empty state text missing")
	}
	if len(buttonsWithText(root, "Add customer")) != 0 {
		t.Fatal("cashier must not see an Add customer button")
	}
	if len(buttonsWithText(root, "Edit")) != 0 || len(buttonsWithText(root, "Archive")) != 0 || len(buttonsWithText(root, "Restore")) != 0 {
		t.Fatal("cashier must not see Edit/Archive/Restore controls")
	}
	if pay := buttonWithText(root, "Record payment"); pay == nil || !pay.Disabled() {
		t.Fatal("cashier empty state should show disabled Record payment")
	}
	if statement := buttonWithText(root, "Statement"); statement == nil || !statement.Disabled() {
		t.Fatal("cashier empty state should show disabled Statement")
	}
}

// searchDetailText returns the text of the smaller detail label in the state box.
func searchDetailText(root fyne.CanvasObject) string {
	var detail string
	walk(root, func(o fyne.CanvasObject) {
		if l, ok := o.(*widget.Label); ok && strings.Contains(l.Text, "matches") {
			detail = l.Text
		}
	})
	return detail
}

func TestCustomersErrorStateAndRetry(t *testing.T) {
	g := newGUI(t)
	g.setup("owner", "The Owner", "OwnerPass123")
	g.login("owner", "OwnerPass123")
	_, err := g.app.CreateCustomer(g.ctx, g.ui.token, domain.Customer{Name: "Retry Customer", CreditLimit: testMoney(t, "100")})
	must(t, err)

	_, err = g.app.DB().Exec(`ALTER TABLE customers RENAME TO customers_unavailable`)
	must(t, err)
	broken := true
	t.Cleanup(func() {
		if broken {
			_, _ = g.app.DB().Exec(`ALTER TABLE customers_unavailable RENAME TO customers`)
		}
	})

	ws := openCustomersScreen(t, g)
	root := g.content()
	if !hasText(root, "Could not load customers") {
		t.Fatal("load failure should show an error state")
	}
	if len(ws.table.rows) != 0 || ws.table.Visible() {
		t.Fatal("table should be empty and hidden on load failure")
	}
	if hasText(root, "Retry Customer") {
		t.Fatal("customer row must not appear on load failure")
	}
	for _, name := range []string{"Edit", "Record payment", "Statement", "Archive"} {
		if b := buttonWithText(root, name); b == nil || !b.Disabled() {
			t.Fatalf("%s should be disabled on load failure", name)
		}
	}
	retry := buttonWithText(root, "Retry")
	if retry == nil {
		t.Fatal("Retry button missing on load failure")
	}

	_, err = g.app.DB().Exec(`ALTER TABLE customers_unavailable RENAME TO customers`)
	must(t, err)
	broken = false

	test.Tap(retry)
	g.ui.win.Content().Refresh()
	ws = customersWidgetsOf(t, g)
	root = g.content()
	if hasText(root, "Could not load customers") {
		t.Fatal("error state should clear after successful Retry")
	}
	if !ws.table.Visible() || len(ws.table.rows) != 1 || ws.table.rows[0][custColName] != "Retry Customer" {
		t.Fatalf("Retry should load the customers, rows=%v visible=%v", ws.table.rows, ws.table.Visible())
	}
	if !hasText(root, "1 customer") {
		t.Fatal("successful Retry should restore the summary")
	}
}

func TestCustomersKeyboardAndDoubleClick(t *testing.T) {
	g := newGUI(t)
	g.setup("owner", "The Owner", "OwnerPass123")
	g.login("owner", "OwnerPass123")
	seedCustomerFixture(t, g)
	ws := openCustomersScreen(t, g)

	// Enter on the table opens Edit for the selected row.
	acme := rowOfCustomer(ws.table, "Acme Clinic")
	if acme < 0 {
		t.Fatal("Acme row missing")
	}
	ws.table.Select(widget.TableCellID{Row: acme, Col: 0})
	ws.table.TypedKey(&fyne.KeyEvent{Name: fyne.KeyEnter})
	top := g.ui.win.Canvas().Overlays().Top()
	if top == nil || !hasText(top, "Edit customer") {
		t.Fatal("Enter on the table should open Edit for the selected customer")
	}
	removeTopOverlay(t, g)

	// Double-clicking a row opens Edit (for a user who can manage customers).
	// Row 0 starts below the ~35px header and spans ~35px: y=50 is inside it.
	g.ui.win.Canvas().Focus(ws.table)
	ws.table.Tapped(&fyne.PointEvent{Position: fyne.NewPos(20, 50)})
	ws.table.Tapped(&fyne.PointEvent{Position: fyne.NewPos(20, 50)})
	top = g.ui.win.Canvas().Overlays().Top()
	if top == nil || !hasText(top, "Edit customer") {
		t.Fatal("double-clicking a row should open Edit")
	}
	removeTopOverlay(t, g)

	// Enter while the search box is focused submits and opens the selected row.
	ws.table.Select(widget.TableCellID{Row: acme, Col: 0})
	g.ui.win.Canvas().Focus(ws.search)
	ws.search.TypedKey(&fyne.KeyEvent{Name: fyne.KeyEnter})
	top = g.ui.win.Canvas().Overlays().Top()
	if top == nil || !hasText(top, "Edit customer") {
		t.Fatal("Enter in search should open the selected customer")
	}
	removeTopOverlay(t, g)

	// Escape in the focused search box clears the query and keeps focus there.
	ws.search.SetText("Acme")
	g.ui.win.Content().Refresh()
	ws = customersWidgetsOf(t, g)
	if len(ws.table.rows) != 1 || ws.table.rows[0][custColName] != "Acme Clinic" {
		t.Fatalf("search filter rows = %v", ws.table.rows)
	}
	g.ui.win.Canvas().Focus(ws.search)
	ws.search.TypedKey(&fyne.KeyEvent{Name: fyne.KeyEscape})
	g.ui.win.Content().Refresh()
	ws = customersWidgetsOf(t, g)
	if ws.search.Text() != "" || len(ws.table.rows) != 3 {
		t.Fatalf("Escape should clear search and restore rows, query=%q rows=%d", ws.search.Text(), len(ws.table.rows))
	}
	if g.ui.win.Canvas().Focused() != ws.search {
		t.Fatal("Escape should leave focus in search")
	}

	// With no widget focused, the screen-level Escape/Enter handlers still work.
	ws.search.SetText("zzz")
	g.ui.win.Canvas().Unfocus()
	if handler := g.ui.win.Canvas().OnTypedKey(); handler != nil {
		handler(&fyne.KeyEvent{Name: fyne.KeyEscape})
	}
	g.ui.win.Content().Refresh()
	ws = customersWidgetsOf(t, g)
	if ws.search.Text() != "" || len(ws.table.rows) != 3 {
		t.Fatalf("screen Escape should clear search, query=%q rows=%d", ws.search.Text(), len(ws.table.rows))
	}

	acme = rowOfCustomer(ws.table, "Acme Clinic")
	ws.table.Select(widget.TableCellID{Row: acme, Col: 0})
	g.ui.win.Canvas().Unfocus()
	if handler := g.ui.win.Canvas().OnTypedKey(); handler != nil {
		handler(&fyne.KeyEvent{Name: fyne.KeyEnter})
	}
	top = g.ui.win.Canvas().Overlays().Top()
	if top == nil || !hasText(top, "Edit customer") {
		t.Fatal("screen Enter should open the selected customer")
	}
	removeTopOverlay(t, g)

	// Ctrl+F focuses search via the canvas shortcut and from the focused search widget.
	ctrlF := &desktop.CustomShortcut{KeyName: fyne.KeyF, Modifier: fyne.KeyModifierControl}
	g.ui.win.Canvas().Unfocus()
	dispatchCanvasShortcut(t, g.ui.win.Canvas(), ctrlF)
	if g.ui.win.Canvas().Focused() != ws.search {
		t.Fatal("Ctrl+F should focus the search box")
	}
	ws.search.TypedShortcut(ctrlF)
	if g.ui.win.Canvas().Focused() != ws.search {
		t.Fatal("Ctrl+F while search is focused should keep it focused")
	}

	// Ctrl+N still starts a new sale, including while search has focus.
	ctrlN := &desktop.CustomShortcut{KeyName: fyne.KeyN, Modifier: fyne.KeyModifierControl}
	ws.search.TypedShortcut(ctrlN)
	if g.ui.current != "pos" {
		t.Fatalf("Ctrl+N in search should open Point of Sale, current=%q", g.ui.current)
	}

	// The canvas shortcut also survives navigating back to Customers.
	ws = openCustomersScreen(t, g)
	g.ui.win.Canvas().Unfocus()
	dispatchCanvasShortcut(t, g.ui.win.Canvas(), ctrlF)
	if g.ui.win.Canvas().Focused() != ws.search {
		t.Fatal("Ctrl+F should work after returning to Customers")
	}
	g.ui.win.Canvas().Unfocus()
	dispatchCanvasShortcut(t, g.ui.win.Canvas(), ctrlN)
	if g.ui.current != "pos" {
		t.Fatalf("canvas Ctrl+N should open Point of Sale, current=%q", g.ui.current)
	}
}

func TestCustomersCashierControlsAndDoubleClick(t *testing.T) {
	g := newGUI(t)
	g.setup("owner", "The Owner", "OwnerPass123")
	g.login("owner", "OwnerPass123")
	seedCustomerFixture(t, g)
	_, err := g.app.CreateUser(g.ctx, g.ui.token, "cashier1", "Cashier One", "CashierPass1", domain.RoleCashier)
	must(t, err)
	g.ui.logout()
	g.login("cashier1", "CashierPass1")
	if g.ui.current != "pos" {
		t.Fatalf("cashier should start at the till, current=%q", g.ui.current)
	}

	ws := openCustomersScreen(t, g)
	root := g.content()

	for _, forbidden := range []string{"Add customer", "Edit", "Archive", "Restore"} {
		if bs := buttonsWithText(root, forbidden); len(bs) != 0 {
			t.Errorf("cashier must not see %q button, got %d", forbidden, len(bs))
		}
	}
	pay := buttonWithText(root, "Record payment")
	statement := buttonWithText(root, "Statement")
	if pay == nil || statement == nil {
		t.Fatalf("cashier should see Record payment and Statement, pay=%v statement=%v", pay, statement)
	}
	if !pay.Disabled() || !statement.Disabled() {
		t.Fatal("cashier payment and statement buttons should start disabled")
	}
	if !hasText(root, "You can view accounts and record payments.") ||
		!hasText(root, "Double-click a customer to open their statement.") {
		t.Fatal("cashier role hint missing")
	}

	acme := rowOfCustomer(ws.table, "Acme Clinic")
	if acme < 0 {
		t.Fatal("Acme row missing")
	}
	ws.table.Select(widget.TableCellID{Row: acme, Col: 0})
	if pay.Disabled() || statement.Disabled() {
		t.Fatal("cashier buttons should enable after selecting a row")
	}

	// Record payment works for a cashier.
	test.Tap(pay)
	top := g.ui.win.Canvas().Overlays().Top()
	if top == nil || !hasText(top, "Record customer payment") {
		t.Fatal("cashier Record payment did not open the payment dialog")
	}
	removeTopOverlay(t, g)

	// Statement opens through the button, Enter and double-click (double-click
	// opens Statement instead of Edit because a cashier cannot edit accounts).
	test.Tap(statement)
	top = g.ui.win.Canvas().Overlays().Top()
	if top == nil || !hasText(top, "Customer statement: Acme Clinic") || hasText(top, "Edit customer") {
		t.Fatal("cashier Statement button should open the statement, not Edit")
	}
	removeTopOverlay(t, g)

	ws.table.Select(widget.TableCellID{Row: acme, Col: 0})
	ws.table.TypedKey(&fyne.KeyEvent{Name: fyne.KeyEnter})
	top = g.ui.win.Canvas().Overlays().Top()
	if top == nil || !hasText(top, "Customer statement: Acme Clinic") || hasText(top, "Edit customer") {
		t.Fatal("Enter for a cashier should open the statement, not Edit")
	}
	removeTopOverlay(t, g)

	g.ui.win.Canvas().Focus(ws.table)
	ws.table.Tapped(&fyne.PointEvent{Position: fyne.NewPos(20, 50)})
	ws.table.Tapped(&fyne.PointEvent{Position: fyne.NewPos(20, 50)})
	top = g.ui.win.Canvas().Overlays().Top()
	if top == nil || !hasText(top, "Customer statement:") || hasText(top, "Edit customer") {
		t.Fatal("double-click for a cashier should open the statement, not Edit")
	}
	removeTopOverlay(t, g)

	// UI-level guards refuse attempts to open management forms directly.
	g.ui.customerForm(domain.Customer{}, nil)
	top = g.ui.win.Canvas().Overlays().Top()
	if top == nil || !hasText(top, "Cannot complete that") || !hasText(top, "you do not have permission to do that") {
		t.Fatal("cashier customerForm should be refused by the UI guard")
	}
	if hasText(top, "Customer name *") {
		t.Fatal("cashier must not see the customer edit form")
	}
	removeTopOverlay(t, g)
}
