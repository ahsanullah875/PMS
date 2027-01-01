package ui

import (
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
)

func TestCashDrawerOpenCloseFormsAndSessionHistory(t *testing.T) {
	g := newGUI(t)
	g.setup("owner", "The Owner", "OwnerPass123")
	g.login("owner", "OwnerPass123")
	test.Tap(g.ui.navBtns["cash"])
	root := g.content()
	if !hasText(root, "No cash sessions yet") || !hasText(root, "Use Open drawer to start tracking cash.") {
		t.Fatal("empty cash drawer should explain how to start")
	}
	open := findButton(root, "Open drawer")
	if open == nil || open.Disabled() {
		t.Fatal("Open drawer should be the primary action when no shift is open")
	}
	test.Tap(open)
	openForm := g.ui.win.Canvas().Overlays().Top()
	if openForm == nil || !hasText(openForm, "Opening cash") || !hasText(openForm, "Notes") {
		t.Fatal("Open drawer should show labelled fields")
	}
	opening := findEntryByPlaceholder(openForm, "cash already in the drawer")
	if opening == nil || g.ui.win.Canvas().Focused() != opening {
		t.Fatal("open drawer form should focus opening cash")
	}
	opening.SetText("100.00")
	test.Tap(findButton(openForm, "Open drawer"))

	root = g.content()
	if !hasText(root, "Drawer open since") || !hasText(root, "Expected in drawer:") {
		t.Fatal("open cash drawer status and expected-cash summary should be visible")
	}
	close := findButton(root, "Close drawer / cash-up")
	adjust := findButton(root, "Paid in / paid out")
	if close == nil || close.Disabled() || adjust == nil || adjust.Disabled() {
		t.Fatal("close and adjustment actions should be enabled while a drawer is open")
	}
	var table *dataTable
	walk(root, func(o fyne.CanvasObject) {
		if candidate, ok := o.(*dataTable); ok && len(candidate.cols) == 9 {
			table = candidate
		}
	})
	if table == nil || len(table.rows) != 1 || table.rows[0][2] != g.ui.fmtMoney(10000) {
		t.Fatalf("cash-session history should show the opening amount: %v", table)
	}

	test.Tap(adjust)
	adjustForm := g.ui.win.Canvas().Overlays().Top()
	if adjustForm == nil || !hasText(adjustForm, "Amount") || !hasText(adjustForm, "Reason *") {
		t.Fatal("cash adjustment should use labelled fields")
	}
	if entries := allEntries(adjustForm); len(entries) < 2 || g.ui.win.Canvas().Focused() != entries[0] {
		t.Fatal("cash adjustment should focus the amount field")
	}
	test.Tap(findButton(adjustForm, "Cancel"))

	test.Tap(close)
	closeForm := g.ui.win.Canvas().Overlays().Top()
	if closeForm == nil || !hasText(closeForm, "Counted cash *") || !hasText(closeForm, "Expected in drawer:") {
		t.Fatal("cash-up form should show expected cash and a counted-cash field")
	}
	counted := findEntryByPlaceholder(closeForm, "counted cash in the drawer")
	if counted == nil || g.ui.win.Canvas().Focused() != counted {
		t.Fatal("cash-up form should focus counted cash")
	}
	counted.SetText("100.00")
	test.Tap(findButton(closeForm, "Close drawer"))
	if top := g.ui.win.Canvas().Overlays().Top(); top == nil || !hasText(top, "Drawer closed") {
		t.Fatal("successful cash-up should report that the drawer closed")
	}
}
