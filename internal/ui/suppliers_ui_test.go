package ui

import (
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"pharmacy-pos/internal/domain"
)

func TestSuppliersSearchStatusActionsAndArchiveConfirmation(t *testing.T) {
	g := newGUI(t)
	g.setup("owner", "The Owner", "OwnerPass123")
	g.login("owner", "OwnerPass123")
	tok := g.ui.token
	active, err := g.app.CreateSupplier(g.ctx, tok, domain.Supplier{Name: "Active Supplier", Phone: "0300-1234567"})
	must(t, err)
	archived, err := g.app.CreateSupplier(g.ctx, tok, domain.Supplier{Name: "Archived Supplier"})
	must(t, err)
	must(t, g.app.ArchiveSupplier(g.ctx, tok, archived.ID))

	test.Tap(g.ui.navBtns["suppliers"])
	root := g.content()
	for _, label := range []string{"Suppliers", "Search suppliers"} {
		if !hasText(root, label) {
			t.Errorf("Suppliers screen is missing %q", label)
		}
	}
	var table *dataTable
	var search *widget.Entry
	walk(root, func(o fyne.CanvasObject) {
		if candidate, ok := o.(*dataTable); ok && len(candidate.cols) == 6 {
			table = candidate
		}
		if candidate, ok := o.(*widget.Entry); ok && candidate.PlaceHolder == "Search suppliers..." {
			search = candidate
		}
	})
	if table == nil || len(table.rows) != 1 || table.rows[0][0] != active.Name {
		t.Fatalf("active supplier list = %v", table)
	}
	if search == nil {
		t.Fatal("supplier search box is missing")
	}
	showArchived := findCheck(root, "Show archived")
	if showArchived == nil {
		t.Fatal("Show archived control is missing")
	}
	test.Tap(findButton(root, "Add supplier"))
	form := g.ui.win.Canvas().Overlays().Top()
	if form == nil || !hasText(form, "Name *") || !hasText(form, "Contact person") {
		t.Fatal("Add supplier should open a labelled form")
	}
	if entries := allEntries(form); len(entries) == 0 || g.ui.win.Canvas().Focused() != entries[0] {
		t.Fatal("supplier form should focus the name field")
	}
	test.Tap(findButton(form, "Cancel"))

	status := styledCellAt(customersWidgets{cells: supplierStyledCells(root)}, 0, 5)
	if status == nil || status.style.text != "Active" ||
		status.style.importance != widget.SuccessImportance || status.style.badge != theme.ColorNameSuccess {
		t.Errorf("active supplier status = %+v", status)
	}

	for _, label := range []string{"Edit", "Archive", "Purchase history"} {
		button := findButton(root, label)
		if button == nil || !button.Disabled() {
			t.Errorf("%q should be disabled before selecting a supplier", label)
		}
	}
	table.Select(widget.TableCellID{Row: 0, Col: 0})
	archiveButton := findButton(root, "Archive")
	if archiveButton == nil || archiveButton.Disabled() {
		t.Fatal("Archive should enable for a selected active supplier")
	}
	test.Tap(archiveButton)
	confirmation := g.ui.win.Canvas().Overlays().Top()
	if confirmation == nil || findButton(confirmation, "Archive supplier") == nil {
		t.Fatal("archive confirmation should name the action")
	}
	test.Tap(findButton(confirmation, "Cancel"))
	suppliers, err := g.app.ListSuppliers(g.ctx, tok, "", false)
	must(t, err)
	if len(suppliers) != 1 || suppliers[0].ID != active.ID {
		t.Fatal("cancelling archive confirmation should leave the supplier active")
	}

	test.Tap(showArchived)
	if !showArchived.Checked || len(table.rows) != 2 {
		t.Fatal("Show archived should display both supplier records")
	}
	var archivedRow int = -1
	for i, row := range table.rows {
		if row[0] == archived.Name {
			archivedRow = i
		}
	}
	if archivedRow < 0 {
		t.Fatalf("archived supplier not displayed: %v", table.rows)
	}
	table.Select(widget.TableCellID{Row: archivedRow, Col: 0})
	restore := findButton(root, "Restore")
	if restore == nil || restore.Disabled() {
		t.Fatal("Restore should enable for a selected archived supplier")
	}
	test.Tap(restore)
	suppliers, err = g.app.ListSuppliers(g.ctx, tok, "", true)
	must(t, err)
	for _, supplier := range suppliers {
		if supplier.ID == archived.ID && !supplier.Active {
			t.Fatal("Restore should reactivate the selected supplier")
		}
	}

	search.SetText("no match")
	if !hasText(root, "No suppliers match your search") || findButton(root, "Clear search") == nil {
		t.Fatal("no-match state should explain the query and offer Clear search")
	}
}

func supplierStyledCells(root fyne.CanvasObject) []*styledCell {
	var cells []*styledCell
	walk(root, func(o fyne.CanvasObject) {
		if cell, ok := o.(*styledCell); ok {
			cells = append(cells, cell)
		}
	})
	return cells
}
