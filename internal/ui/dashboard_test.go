package ui

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"

	"pharmacy-pos/internal/application"
	"pharmacy-pos/internal/domain"
)

func TestDashboardShowsCurrentSectionsAndEmptyChartAction(t *testing.T) {
	g := newGUI(t)
	g.setup("owner", "The Owner", "OwnerPass123")
	g.login("owner", "OwnerPass123")

	root := g.content()
	for _, text := range []string{
		"Dashboard",
		"Stock alerts",
		"Revenue, last 7 days",
		"Recent sales",
		"Money and accounts",
		"No sales yet",
		"New sale",
	} {
		if !hasText(root, text) {
			t.Errorf("dashboard is missing %q", text)
		}
	}
	if hasText(root, "Secondary figures") {
		t.Fatal("developer-facing section label is visible")
	}

	reviews := 0
	walk(root, func(o fyne.CanvasObject) {
		if b, ok := o.(*widget.Button); ok && b.Text == "Review" {
			reviews++
			if b.Disabled() {
				t.Error("zero-count stock alert should retain its Review action")
			}
		}
	})
	if reviews != 3 {
		t.Fatalf("found %d stock Review actions, want 3", reviews)
	}

	if g.ui.current != "dashboard" {
		t.Fatalf("owner starts at %q, want dashboard", g.ui.current)
	}
}

func TestDashboardSummaryAndAlertsFit1080pViewport(t *testing.T) {
	g := newGUI(t)
	g.setup("owner", "The Owner", "OwnerPass123")
	g.login("owner", "OwnerPass123")
	g.ui.win.Resize(fyne.NewSize(1920, 1080))
	g.ui.win.Content().Refresh()

	scroll, body := dashboardScrollAndBody(t, g.content())
	if body == nil {
		t.Fatal("dashboard content does not contain its header, summary, and charts")
	}
	summary, ok := body.Objects[1].(*fyne.Container)
	if !ok || len(summary.Objects) != 4 {
		t.Fatal("dashboard should show four KPI tiles")
	}
	kpiHeight := summary.Objects[0].Size().Height
	for i, tile := range summary.Objects[1:] {
		if tile.Size().Height != kpiHeight {
			t.Errorf("KPI tile %d is %v high, want %v", i+2, tile.Size().Height, kpiHeight)
		}
	}
	middleBottom := body.Objects[2].Position().Y + body.Objects[2].Size().Height
	if middleBottom > scroll.Size().Height {
		t.Fatalf("summary and alerts end at %v, below the 1080p viewport height %v", middleBottom, scroll.Size().Height)
	}
	if body.MinSize().Width > scroll.Size().Width {
		t.Fatalf("dashboard minimum width %v exceeds the 1080p viewport width %v", body.MinSize().Width, scroll.Size().Width)
	}

	g.ui.win.Resize(fyne.NewSize(1366, 768))
	g.ui.win.Content().Refresh()
	scroll, body = dashboardScrollAndBody(t, g.content())
	if body.MinSize().Width > scroll.Size().Width {
		t.Fatalf("dashboard minimum width %v exceeds the 1366x768 viewport width %v", body.MinSize().Width, scroll.Size().Width)
	}
	recentTop := body.Objects[3].Position().Y
	if recentTop >= scroll.Size().Height {
		t.Fatalf("Recent sales panel starts at %v, below the 1366x768 viewport height %v", recentTop, scroll.Size().Height)
	}
}

func dashboardScrollAndBody(t *testing.T, root fyne.CanvasObject) (*container.Scroll, *fyne.Container) {
	t.Helper()
	var scroll *container.Scroll
	var body *fyne.Container
	walk(root, func(o fyne.CanvasObject) {
		if s, ok := o.(*container.Scroll); ok {
			if scroll == nil || s.Size().Width > scroll.Size().Width {
				scroll = s
			}
		}
		if c, ok := o.(*fyne.Container); ok && len(c.Objects) == 4 && hasText(c.Objects[0], "Dashboard") {
			body = c
		}
	})
	return scroll, body
}

func TestDashboardVisualScreenshots(t *testing.T) {
	dir := os.Getenv("SCREENSHOT_DIR")
	if dir == "" {
		t.Skip("set SCREENSHOT_DIR to capture dashboard screenshots")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}

	sizes := []struct {
		name string
		size fyne.Size
	}{
		{name: "1366x768", size: fyne.NewSize(1366, 768)},
		{name: "1920x1080", size: fyne.NewSize(1920, 1080)},
	}
	for _, scenario := range []struct {
		name string
		seed bool
	}{
		{name: "empty"},
		{name: "realistic", seed: true},
	} {
		g := newGUI(t)
		g.ui.demo = true
		g.setup("owner", "The Owner", "OwnerPass123")
		g.login("owner", "OwnerPass123")
		if scenario.seed {
			seedDashboardVisualData(t, g)
			g.ui.settings.PharmacyName = "Life Pharmacy - Central Avenue and Main Road Branch"
			g.ui.user.FullName = "Mohammad Ahsan Ullah - Senior Pharmacy Owner"
			g.ui.showMain()
		}
		if !hasText(g.content(), "Demo data") {
			t.Fatal("sidebar should show the Demo data badge")
		}
		for _, viewport := range sizes {
			g.ui.win.Resize(viewport.size)
			g.ui.win.Content().Refresh()
			image := g.ui.win.Canvas().Capture()
			path := filepath.Join(dir, "dashboard-"+scenario.name+"-"+viewport.name+".png")
			file, err := os.Create(path)
			if err != nil {
				t.Fatal(err)
			}
			if err := png.Encode(file, image); err != nil {
				file.Close()
				t.Fatal(err)
			}
			if err := file.Close(); err != nil {
				t.Fatal(err)
			}
		}
		g.ui.win.Close()
	}
}

func seedDashboardVisualData(t *testing.T, g *guiEnv) {
	t.Helper()
	must(t, g.app.SeedDemoData(g.ctx, g.ui.token))
	medicines, err := g.app.ListMedicines(g.ctx, g.ui.token, "", false)
	if err != nil {
		t.Fatal(err)
	}
	var insulinID, syrupID int64
	for _, medicine := range medicines {
		switch medicine.Name {
		case "Insulin Pen (sample)":
			insulinID = medicine.ID
		case "Cough Syrup 100ml":
			syrupID = medicine.ID
		}
	}
	if insulinID == 0 || syrupID == 0 {
		t.Fatal("demo medicines needed for dashboard fixture are missing")
	}
	customer, err := g.app.CreateCustomer(g.ctx, g.ui.token, domain.Customer{
		Name:  "North District Community Medical Centre Pharmacy Accounts",
		Phone: "0300-7654321",
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = g.app.CompleteSale(g.ctx, g.ui.token, application.CompleteSaleRequest{
		SubmissionID: "dashboard-visual-large-sale",
		CustomerID:   customer.ID,
		Lines: []application.CartLine{
			{MedicineID: insulinID, Quantity: 8},
			{MedicineID: syrupID, Quantity: 20},
		},
		Method:   domain.PayCash,
		Tendered: testMoney(t, "14800"),
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestSidebarFits768AndKeepsDistinctSaleActions(t *testing.T) {
	g := newGUI(t)
	g.ui.demo = true
	g.setup("owner", "The Owner", "OwnerPass123")
	g.login("owner", "OwnerPass123")
	g.ui.win.Resize(fyne.NewSize(1366, 768))
	g.ui.win.Content().Refresh()

	if findButton(g.content(), "New sale") == nil || g.ui.navBtns["pos"] == nil {
		t.Fatal("New sale and Point of Sale should remain available as distinct actions")
	}
	var sidebarScroll *container.Scroll
	walk(g.content(), func(o fyne.CanvasObject) {
		if s, ok := o.(*container.Scroll); ok && s.Size().Width <= sidebarWidth+1 {
			sidebarScroll = s
		}
	})
	if sidebarScroll == nil {
		t.Fatal("sidebar should scroll when its available height is insufficient")
	}
	if sidebarScroll.Content.MinSize().Height > sidebarScroll.Size().Height {
		t.Fatalf("sidebar needs %v high but has %v; the navigation is clipped at 768px", sidebarScroll.Content.MinSize().Height, sidebarScroll.Size().Height)
	}
	if !hasText(g.content(), "Demo data") {
		t.Fatal("demo database should be visibly identified in the sidebar")
	}
}
