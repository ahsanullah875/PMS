package ui

import (
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"pharmacy-pos/internal/domain"
)

const (
	medColName = iota
	medColStrength
	medColForm
	medColGeneric
	medColBrand
	medColBarcode
	medColStock
	medColReorder
	medColStatus
)

type medicineFixture struct {
	normal   domain.Medicine
	low      domain.Medicine
	out      domain.Medicine
	archived domain.Medicine
}

func seedMedicineFixture(t *testing.T, g *guiEnv) medicineFixture {
	t.Helper()
	tok := g.ui.token
	sup, err := g.app.CreateSupplier(g.ctx, tok, domain.Supplier{Name: "Med Fixture Supplier"})
	must(t, err)
	create := func(name, generic, barcode string, reorder int64) domain.Medicine {
		t.Helper()
		m, err := g.app.CreateMedicine(g.ctx, tok, domain.Medicine{
			Name: name, GenericName: generic, Brand: "TestBrand", Strength: "500 mg",
			DosageForm: "Tablet", StockUnit: "tablet", Barcode: barcode,
			UnitsPerPack: 1, ReorderThreshold: reorder,
		})
		must(t, err)
		return m
	}
	var f medicineFixture
	f.normal = create("Normal Medicine With Long Name", "Paracetamol Generic", "9001112223331", 5)
	f.low = create("Low Medicine", "Low Generic", "9001112223332", 10)
	f.out = create("Out Medicine", "Out Generic", "9001112223333", 5)
	f.archived = create("Archived Medicine", "Archived Generic", "9001112223334", 5)

	item := func(m domain.Medicine, batch string, qty int64) domain.PurchaseItem {
		return domain.PurchaseItem{MedicineID: m.ID, BatchNo: batch, ExpiryDate: g.app.Today().AddDate(1, 0, 0),
			Quantity: qty, UnitCost: 100, UnitPrice: 250}
	}
	p, err := g.app.SaveDraftPurchase(g.ctx, tok, domain.Purchase{
		SupplierID: sup.ID, InvoiceNumber: "MED-FIX-1", PurchaseDate: g.app.Today(),
		Items: []domain.PurchaseItem{
			item(f.normal, "B1", 20),
			item(f.low, "B2", 4),
			item(f.archived, "B3", 20),
		},
	})
	must(t, err)
	_, err = g.app.ReceivePurchase(g.ctx, tok, p.ID)
	must(t, err)
	must(t, g.app.ArchiveMedicine(g.ctx, tok, f.archived.ID))
	return f
}

type medicinesWidgets struct {
	table   *dataTable
	headers []*headerCell
	cells   []*styledCell
	search  *widget.Entry
}

func medicinesWidgetsOf(t *testing.T, g *guiEnv) medicinesWidgets {
	t.Helper()
	var ws medicinesWidgets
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
		case *widget.Entry:
			if ws.search == nil && strings.HasPrefix(v.PlaceHolder, "Search name") {
				ws.search = v
			}
		}
	})
	if ws.table == nil {
		t.Fatal("medicines table not found")
	}
	if ws.search == nil {
		t.Fatal("medicines search entry not found")
	}
	return ws
}

func openMedicinesScreen(t *testing.T, g *guiEnv) medicinesWidgets {
	t.Helper()
	b := g.ui.navBtns["medicines"]
	if b == nil {
		t.Fatal("no Medicines navigation button")
	}
	test.Tap(b)
	if g.ui.current != "medicines" {
		t.Fatalf("current screen = %q, want medicines", g.ui.current)
	}
	g.ui.win.Content().Refresh()
	return medicinesWidgetsOf(t, g)
}

func medRowOf(table *dataTable, name string) int {
	for i, row := range table.rows {
		if len(row) > 0 && row[0] == name {
			return i
		}
	}
	return -1
}

func sumWidths(w []float32) float32 {
	var total float32
	for _, v := range w {
		total += v
	}
	return total
}

func TestMedicinesResponsiveColumnsAndAlignment(t *testing.T) {
	g := newGUI(t)
	g.setup("owner", "The Owner", "OwnerPass123")
	g.login("owner", "OwnerPass123")
	seedMedicineFixture(t, g)
	ws := openMedicinesScreen(t, g)

	g.ui.win.Resize(fyne.NewSize(1366, 768))
	g.ui.win.Content().Refresh()
	ws = medicinesWidgetsOf(t, g)
	if len(ws.headers) < 9 {
		t.Fatalf("headers = %d, want 9", len(ws.headers))
	}
	if len(ws.table.colWidths) != 9 {
		t.Fatalf("colWidths = %d, want 9", len(ws.table.colWidths))
	}

	// Text columns align leading; stock and reorder align trailing, including headers.
	textCols := []int{medColName, medColStrength, medColForm, medColGeneric, medColBrand, medColBarcode, medColStatus}
	for _, col := range textCols {
		if ws.table.alignment(col) != fyne.TextAlignLeading {
			t.Errorf("column %d alignment = %v, want leading", col, ws.table.alignment(col))
		}
	}
	for _, col := range []int{medColStock, medColReorder} {
		if ws.table.alignment(col) != fyne.TextAlignTrailing {
			t.Errorf("column %d alignment = %v, want trailing", col, ws.table.alignment(col))
		}
		h := headerForCol(customersWidgets{headers: ws.headers}, col)
		if h == nil || h.label.Alignment != fyne.TextAlignTrailing {
			t.Errorf("header %d should align trailing", col)
		}
	}
	for _, col := range textCols {
		h := headerForCol(customersWidgets{headers: ws.headers}, col)
		if h == nil || h.label.Alignment != fyne.TextAlignLeading {
			t.Errorf("header %d should align leading", col)
		}
	}

	// At 1366px every column fits; Name and Generic name get the most space.
	w1366 := append([]float32(nil), ws.table.colWidths...)
	if got, avail := sumWidths(w1366)+8*ws.table.Theme().Size(theme.SizeNamePadding), ws.table.Size().Width; got > avail+0.5 {
		t.Fatalf("column widths plus gaps %.1f > table width %.1f at 1366px", got, avail)
	}
	for _, compact := range []int{medColStrength, medColForm, medColReorder, medColStatus} {
		if w1366[medColName] <= w1366[compact] || w1366[medColGeneric] <= w1366[compact] {
			t.Errorf("Name %.0f / Generic %.0f should exceed compact column %d %.0f",
				w1366[medColName], w1366[medColGeneric], compact, w1366[compact])
		}
	}
	if w1366[medColStatus] <= 0 {
		t.Fatal("Status column has no width")
	}

	// Wider windows grow Name and Generic name; compact columns stay compact.
	g.ui.win.Resize(fyne.NewSize(1920, 1080))
	g.ui.win.Content().Refresh()
	ws = medicinesWidgetsOf(t, g)
	w1920 := append([]float32(nil), ws.table.colWidths...)
	if got, avail := sumWidths(w1920)+8*ws.table.Theme().Size(theme.SizeNamePadding), ws.table.Size().Width; got > avail+0.5 {
		t.Fatalf("column widths plus gaps %.1f > table width %.1f at 1920px", got, avail)
	}
	if w1920[medColName] <= w1366[medColName] || w1920[medColGeneric] <= w1366[medColGeneric] {
		t.Errorf("Name/Generic should grow with window: 1366=%v 1920=%v", w1366, w1920)
	}
	for _, compact := range []int{medColStrength, medColForm, medColReorder, medColStatus} {
		if w1920[compact] != w1366[compact] {
			t.Errorf("compact column %d changed from %.0f to %.0f", compact, w1366[compact], w1920[compact])
		}
	}

	// Narrower than the minimum widths: columns keep their minimums and scroll.
	g.ui.win.Resize(fyne.NewSize(1000, 768))
	g.ui.win.Content().Refresh()
	ws = medicinesWidgetsOf(t, g)
	if got, avail := sumWidths(ws.table.colWidths)+8*ws.table.Theme().Size(theme.SizeNamePadding), ws.table.Size().Width; got <= avail {
		t.Errorf("expected horizontal overflow below minimum width: sum=%.1f width=%.1f", got, avail)
	}
}

func TestMedicinesEmptySearchAndFocus(t *testing.T) {
	g := newGUI(t)
	g.setup("owner", "The Owner", "OwnerPass123")
	g.login("owner", "OwnerPass123")
	ws := openMedicinesScreen(t, g)
	root := g.content()

	// Search gets focus when the screen opens.
	if g.ui.win.Canvas().Focused() != fyne.Focusable(ws.search) {
		t.Fatal("search should be focused when Medicines opens")
	}
	if ws.table.Visible() {
		t.Fatal("table should be hidden while empty state is shown")
	}
	if !hasText(root, "No medicines yet") {
		t.Fatal("empty state text missing")
	}
	adds := buttonsWithText(root, "Add medicine")
	if len(adds) == 0 {
		t.Fatal("empty state should show Add medicine for an admin")
	}
	test.Tap(adds[len(adds)-1])
	top := g.ui.win.Canvas().Overlays().Top()
	if top == nil || !hasText(top, "Add medicine") || !hasText(top, "Name *") {
		t.Fatal("Add medicine did not open the form")
	}
	removeTopOverlay(t, g)

	// No search results show the no-match state with Clear search.
	ws.search.SetText("ghost")
	g.ui.win.Content().Refresh()
	ws = medicinesWidgetsOf(t, g)
	root = g.content()
	if !hasText(root, "No medicines match your search") {
		t.Fatal("no-match state text missing")
	}
	if len(buttonsWithText(root, "Add medicine")) != 1 {
		t.Fatal("no-match state should not offer Add medicine")
	}
	clear := buttonWithText(root, "Clear search")
	if clear == nil {
		t.Fatal("Clear search button missing")
	}
	test.Tap(clear)
	g.ui.win.Content().Refresh()
	ws = medicinesWidgetsOf(t, g)
	if ws.search.Text != "" {
		t.Fatalf("Clear search left query %q", ws.search.Text)
	}
	if g.ui.win.Canvas().Focused() != fyne.Focusable(ws.search) {
		t.Fatal("Clear search should focus search")
	}
	root = g.content()
	if !hasText(root, "No medicines yet") {
		t.Fatal("clearing search should restore the empty state")
	}

	// Filtering and barcode + Enter find the medicine.
	tok := g.ui.token
	m, err := g.app.CreateMedicine(g.ctx, tok, domain.Medicine{
		Name: "Scanner Medicine", GenericName: "ScanGeneric", DosageForm: "Tablet",
		StockUnit: "tablet", Barcode: "7788990011223", UnitsPerPack: 1, ReorderThreshold: 5,
	})
	must(t, err)
	ws.search.SetText("Scanner")
	ws.search.OnSubmitted("Scanner")
	g.ui.win.Content().Refresh()
	ws = medicinesWidgetsOf(t, g)
	if len(ws.table.rows) != 1 || ws.table.rows[0][medColName] != m.Name {
		t.Fatalf("search filter rows = %v", ws.table.rows)
	}
	ws.search.SetText("7788990011223")
	ws.search.OnSubmitted("7788990011223")
	g.ui.win.Content().Refresh()
	ws = medicinesWidgetsOf(t, g)
	if len(ws.table.rows) != 1 || ws.table.rows[0][medColName] != m.Name {
		t.Fatalf("barcode Enter rows = %v", ws.table.rows)
	}
	if ws.table.selected != 0 {
		t.Fatalf("barcode Enter should select the single match, selected=%d", ws.table.selected)
	}
}

func TestMedicinesActionsDoubleClickAndKeys(t *testing.T) {
	g := newGUI(t)
	g.setup("owner", "The Owner", "OwnerPass123")
	g.login("owner", "OwnerPass123")
	seedMedicineFixture(t, g)
	ws := openMedicinesScreen(t, g)
	root := g.content()

	edit := buttonWithText(root, "Edit")
	archive := buttonWithText(root, "Archive")
	if edit == nil || archive == nil {
		t.Fatalf("admin actions missing: edit=%v archive=%v", edit, archive)
	}
	if !edit.Disabled() || !archive.Disabled() {
		t.Fatal("Edit and Archive should start disabled")
	}

	lowRow := medRowOf(ws.table, "Low Medicine")
	if lowRow < 0 {
		t.Fatal("Low Medicine row missing")
	}
	ws.table.Select(widget.TableCellID{Row: lowRow, Col: 0})
	if edit.Disabled() || archive.Disabled() {
		t.Fatal("actions should enable after selecting a row")
	}
	if archive.Text != "Archive" {
		t.Fatalf("active row archive label = %q, want Archive", archive.Text)
	}

	test.Tap(archive)
	confirmation := g.ui.win.Canvas().Overlays().Top()
	if confirmation == nil || buttonWithText(confirmation, "Archive medicine") == nil {
		t.Fatal("archive confirmation should name the action")
	}
	test.Tap(buttonWithText(confirmation, "Cancel"))

	// Enter opens Edit.
	ws.table.TypedKey(&fyne.KeyEvent{Name: fyne.KeyEnter})
	top := g.ui.win.Canvas().Overlays().Top()
	if top == nil || !hasText(top, "Edit medicine") {
		t.Fatal("Enter should open Edit medicine")
	}
	removeTopOverlay(t, g)

	// Double-click opens Edit.
	g.ui.win.Canvas().Focus(ws.table)
	ws.table.Tapped(&fyne.PointEvent{Position: fyne.NewPos(20, 50)})
	ws.table.Tapped(&fyne.PointEvent{Position: fyne.NewPos(20, 50)})
	top = g.ui.win.Canvas().Overlays().Top()
	if top == nil || !hasText(top, "Edit medicine") {
		t.Fatal("double-click should open Edit medicine")
	}
	removeTopOverlay(t, g)

	// Show archived and select the archived row: label becomes Restore.
	showArchived := findCheck(root, "Show archived")
	if showArchived == nil {
		t.Fatal("Show archived checkbox missing")
	}
	test.Tap(showArchived)
	g.ui.win.Content().Refresh()
	ws = medicinesWidgetsOf(t, g)
	archivedRow := medRowOf(ws.table, "Archived Medicine")
	if archivedRow < 0 {
		t.Fatalf("archived row missing: %v", ws.table.rows)
	}
	ws.table.Select(widget.TableCellID{Row: archivedRow, Col: 0})
	if archive.Text != "Restore" {
		t.Fatalf("archived row archive label = %q, want Restore", archive.Text)
	}
	if edit.Disabled() || archive.Disabled() {
		t.Fatal("Edit and Restore should be enabled for an archived row")
	}
}

func TestMedicinesStockHighlighting(t *testing.T) {
	g := newGUI(t)
	g.setup("owner", "The Owner", "OwnerPass123")
	g.login("owner", "OwnerPass123")
	seedMedicineFixture(t, g)
	ws := openMedicinesScreen(t, g)

	normalRow := medRowOf(ws.table, "Normal Medicine With Long Name")
	lowRow := medRowOf(ws.table, "Low Medicine")
	outRow := medRowOf(ws.table, "Out Medicine")
	if normalRow < 0 || lowRow < 0 || outRow < 0 {
		t.Fatalf("missing fixture rows: normal=%d low=%d out=%d", normalRow, lowRow, outRow)
	}
	if got := ws.table.rows[normalRow][medColStatus]; got != "Active" {
		t.Errorf("normal status = %q, want Active", got)
	}
	if got := ws.table.rows[lowRow][medColStatus]; got != "Low stock" {
		t.Errorf("low status = %q, want Low stock", got)
	}
	if got := ws.table.rows[outRow][medColStatus]; got != "Out of stock" {
		t.Errorf("out status = %q, want Out of stock", got)
	}

	lowStatus := styledCellAt(customersWidgets{cells: ws.cells}, lowRow, medColStatus)
	if lowStatus == nil || !lowStatus.style.bold || lowStatus.style.importance != widget.WarningImportance ||
		lowStatus.style.badge != theme.ColorNameWarning {
		t.Errorf("low status style = %+v", lowStatus.style)
	}
	lowStock := styledCellAt(customersWidgets{cells: ws.cells}, lowRow, medColStock)
	if lowStock == nil || !lowStock.style.bold || lowStock.style.importance != widget.WarningImportance {
		t.Errorf("low stock style = %+v", lowStock.style)
	}
	outStatus := styledCellAt(customersWidgets{cells: ws.cells}, outRow, medColStatus)
	if outStatus == nil || !outStatus.style.bold || outStatus.style.importance != widget.DangerImportance ||
		outStatus.style.badge != theme.ColorNameError {
		t.Errorf("out status style = %+v", outStatus.style)
	}
	outReorder := styledCellAt(customersWidgets{cells: ws.cells}, outRow, medColReorder)
	if outReorder == nil || !outReorder.style.bold || outReorder.style.importance != widget.DangerImportance {
		t.Errorf("out reorder style = %+v", outReorder.style)
	}
	extra := styledCellWithText(customersWidgets{cells: ws.cells}, "20 tablet")
	if extra == nil {
		t.Fatal("normal stock cell not found")
	}
	if extra.style.bold || extra.style.importance != widget.MediumImportance {
		t.Errorf("normal row should not be highlighted: %+v", extra.style)
	}
	activeStatus := styledCellAt(customersWidgets{cells: ws.cells}, normalRow, medColStatus)
	if activeStatus == nil || activeStatus.style.text != "Active" ||
		activeStatus.style.importance != widget.SuccessImportance || activeStatus.style.badge != theme.ColorNameSuccess {
		t.Errorf("active status should be a labelled success chip: %+v", activeStatus)
	}
}

func TestMedicineStatusesUseWords(t *testing.T) {
	for _, tc := range []struct {
		active bool
		level  stockLevel
		want   string
	}{
		{true, stockOK, "Active"},
		{true, stockLow, "Low stock"},
		{true, stockOut, "Out of stock"},
		{false, stockOK, "Archived"},
		{false, stockLow, "Archived"},
		{false, stockOut, "Archived"},
	} {
		if got := medicineStatus(tc.active, tc.level); got != tc.want {
			t.Errorf("medicineStatus(%t, %d) = %q, want %q", tc.active, tc.level, got, tc.want)
		}
	}
}

func containsCanvasObject(root, target fyne.CanvasObject) bool {
	found := false
	walk(root, func(o fyne.CanvasObject) {
		if o == target {
			found = true
		}
	})
	return found
}

func TestSidebarSectionsFitAndIcons(t *testing.T) {
	g := newGUI(t)
	g.setup("owner", "The Owner", "OwnerPass123")
	g.login("owner", "OwnerPass123")
	g.ui.win.Resize(fyne.NewSize(1280, 768))
	g.ui.win.Content().Refresh()

	// Section headers are muted labels, not buttons.
	sections := map[string]bool{}
	walk(g.ui.win.Content(), func(o fyne.CanvasObject) {
		if s, ok := o.(*sidebarSection); ok {
			sections[s.text] = true
		}
	})
	for _, want := range []string{"Sales", "Stock", "Money", "Admin"} {
		if !sections[want] {
			t.Errorf("sidebar section %q missing", want)
		}
	}
	if b := buttonsWithText(g.ui.win.Content(), "Sales"); len(b) != 0 {
		t.Errorf("section header should not be a clickable button, got %d", len(b))
	}

	// The clearer icons are used for POS, cash, reports and users.
	iconName := func(key string) string {
		b := g.ui.navBtns[key]
		if b == nil || b.Icon == nil {
			t.Fatalf("nav %q has no icon", key)
		}
		return b.Icon.Name()
	}
	for key, want := range map[string]string{"pos": "cart.svg", "cash": "cash.svg", "reports": "chart.svg", "users": "users.svg"} {
		if got := iconName(key); !strings.Contains(got, want) {
			t.Errorf("icon for %q = %q, want %q", key, got, want)
		}
	}

	// All navigation items fit at 768px window height without clipping.
	var navScroll *container.Scroll
	last := g.ui.navBtns["backup"]
	walk(g.ui.win.Content(), func(o fyne.CanvasObject) {
		if s, ok := o.(*container.Scroll); ok && navScroll == nil && containsCanvasObject(s.Content, last) {
			navScroll = s
		}
	})
	if navScroll == nil {
		t.Fatal("sidebar scroll not found")
	}
	if content, view := navScroll.Content.MinSize().Height, navScroll.Size().Height; content > view+1 {
		t.Fatalf("sidebar needs %.0fpx but only %.0fpx is visible at 768px", content, view)
	}
}

func TestThemeContrastForInputs(t *testing.T) {
	a := test.NewApp()
	defer test.NewApp()
	installTheme(a)
	th := a.Settings().Theme()
	for _, variant := range []fyne.ThemeVariant{theme.VariantLight, theme.VariantDark} {
		border := th.Color(theme.ColorNameInputBorder, variant)
		placeholder := th.Color(theme.ColorNamePlaceHolder, variant)
		if border == th.Color(theme.ColorNameBackground, variant) {
			t.Errorf("input border matches background in variant %v", variant)
		}
		if placeholder == th.Color(theme.ColorNameBackground, variant) {
			t.Errorf("placeholder matches background in variant %v", variant)
		}
	}
}
