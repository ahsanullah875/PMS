package ui

import (
	"testing"

	"fyne.io/fyne/v2/test"
)

// A pharmacy laptop may only be 1366x768 (less after Windows scaling and the
// taskbar). If a screen's minimum size is larger than that, the window grows
// past the screen edge and buttons become unreachable.
const maxMinWidth, maxMinHeight = 1200, 560

func TestEveryScreenFitsASmallLaptop(t *testing.T) {
	g := newGUI(t)
	g.setup("owner", "The Owner", "OwnerPass123")
	g.login("owner", "OwnerPass123")
	must(t, g.app.SeedDemoData(g.ctx, g.ui.token))
	for k := range g.ui.navBtns {
		test.Tap(g.ui.navBtns[k])
		ms := g.ui.win.Content().MinSize()
		t.Logf("%-10s min size %.0f x %.0f", k, ms.Width, ms.Height)
		if ms.Width > maxMinWidth || ms.Height > maxMinHeight {
			t.Errorf("screen %q needs %.0fx%.0f, larger than %dx%d", k, ms.Width, ms.Height, maxMinWidth, maxMinHeight)
		}
	}
}
