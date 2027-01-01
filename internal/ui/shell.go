package ui

import (
	"errors"
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"pharmacy-pos/internal/application"
	"pharmacy-pos/internal/domain"
)

// ---- login and first-run setup --------------------------------------------

func (u *UI) showLogin(notice string) {
	u.token = ""
	// A cart belongs to the cashier who built it. Never carry items, discounts,
	// a pending payment or a submission id across users or sessions.
	u.posCart = nil
	u.posDiscount = ""
	u.posTendered = ""
	u.posMethod = 0
	u.posSubmission = ""
	u.posCompleting = false
	u.posPreview = application.SalePreview{}
	u.posPreviewErr = nil
	u.posSearch = nil
	u.posCustomerID = 0
	u.posCustomerName = ""
	u.posPayments = nil
	u.medSearch = nil
	u.win.Canvas().SetOnTypedKey(nil)
	u.clearShortcuts()
	need, err := u.app.NeedsSetup(u.ctx())
	if err != nil {
		u.win.SetContent(container.NewCenter(widget.NewLabel("Cannot read the database: " + err.Error())))
		return
	}
	if need {
		u.showSetup()
		return
	}
	pub, _ := u.app.PublicSettings(u.ctx())
	username := widget.NewEntry()
	username.SetPlaceHolder("Username")
	password := widget.NewPasswordEntry()
	password.SetPlaceHolder("Password")
	status := widget.NewLabel(notice)
	status.Wrapping = fyne.TextWrapWord
	status.Importance = widget.WarningImportance
	if notice == "" {
		status.Hide()
	}

	var login func()
	loginBtn := widget.NewButton("Log in", func() { login() })
	loginBtn.Importance = widget.HighImportance

	login = func() {
		loginBtn.Disable()
		defer loginBtn.Enable()
		sess, err := u.app.Login(u.ctx(), username.Text, password.Text)
		if err != nil {
			password.SetText("")
			status.Importance = widget.DangerImportance
			status.SetText(err.Error())
			status.Show()
			return
		}
		u.token, u.user = sess.Token, sess.User
		u.reloadSettings()
		u.showMain()
	}
	username.OnSubmitted = func(string) { u.win.Canvas().Focus(password) }
	password.OnSubmitted = func(string) { login() }

	name := pub.PharmacyName
	if name == "" {
		name = "Pharmacy POS"
	}
	leftBg := canvas.NewRectangle(SidebarColor())
	titleL := widget.NewLabelWithStyle(name, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	titleL.SizeName = SizeNameLargeFigure
	titleL.Importance = widget.MediumImportance
	titleL.Wrapping = fyne.TextWrapWord
	tag := widget.NewLabel("Sales, stock and accounts in one place")
	tag.Wrapping = fyne.TextWrapWord
	tag.Importance = widget.MediumImportance
	leftContent := container.NewVBox(layout.NewSpacer(), container.NewVBox(titleL, tag), layout.NewSpacer())
	left := container.NewThemeOverride(container.NewStack(leftBg, container.NewPadded(leftContent)), newSidebarTheme())

	form := container.NewVBox(
		fieldLabel("Username"), tall(username),
		fieldLabel("Password"), tall(password),
		tall(loginBtn),
		status,
	)
	formCard := surfaceCard(container.NewVBox(fixedWidth(360), form))
	right := container.NewCenter(formCard)
	split := container.New(weightedLayout{weights: []float32{2, 3}}, left, right)
	u.win.SetContent(container.NewStack(canvas.NewRectangle(BgPage()), split))
	u.win.Canvas().Focus(username)
}

func (u *UI) showSetup() {
	username := widget.NewEntry()
	username.SetPlaceHolder("e.g. owner")
	fullName := widget.NewEntry()
	pw := widget.NewPasswordEntry()
	pw2 := widget.NewPasswordEntry()
	status := widget.NewLabel("")
	status.Wrapping = fyne.TextWrapWord
	status.Importance = widget.DangerImportance
	status.Hide()

	create := widget.NewButton("Create administrator", func() {
		if pw.Text != pw2.Text {
			status.SetText("The two passwords do not match.")
			status.Show()
			return
		}
		if _, err := u.app.SetupAdmin(u.ctx(), username.Text, fullName.Text, pw.Text); err != nil {
			status.SetText(err.Error())
			status.Show()
			return
		}
		u.showLogin("Administrator created. Please log in.")
	})
	create.Importance = widget.HighImportance
	intro := hint("Welcome. This is the first run, so there are no accounts yet. Create the administrator account. " +
		"The password must have at least 8 characters including a letter and a digit. There is no default password, so keep this one safe.")
	cardTitle := widget.NewLabelWithStyle("Pharmacy POS: first-time setup", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	cardTitle.SizeName = theme.SizeNameHeadingText
	form := container.NewVBox(
		fixedWidth(460),
		cardTitle,
		intro,
		fieldLabel("Username"), username,
		fieldLabel("Full name"), fullName,
		fieldLabel("Password"), pw,
		fieldLabel("Repeat password"), pw2,
		create,
		status,
	)
	card := surfaceCard(form)
	u.win.SetContent(container.NewStack(canvas.NewRectangle(BgPage()), container.NewCenter(card)))
	u.win.Canvas().Focus(username)
}

func (u *UI) reloadSettings() {
	if s, err := u.app.GetSettings(u.ctx(), u.token); err == nil {
		u.settings = s
	}
}

// ---- main window -----------------------------------------------------------

type navItem struct {
	key   string
	label string
	group string
	icon  fyne.Resource
	perm  domain.Permission
	build func() fyne.CanvasObject
}

var truckIcon = theme.NewThemedResource(fyne.NewStaticResource("truck.svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24"><path d="M18,18.5A1.5,1.5 0 0,1 16.5,17A1.5,1.5 0 0,1 18,15.5A1.5,1.5 0 0,1 19.5,17A1.5,1.5 0 0,1 18,18.5M19.5,9.5H17V12H21.46L19.5,9.5M6,18.5A1.5,1.5 0 0,1 4.5,17A1.5,1.5 0 0,1 6,15.5A1.5,1.5 0 0,1 7.5,17A1.5,1.5 0 0,1 6,18.5M20,8L22.5,11.5V17H21A3,3 0 0,1 18,20A3,3 0 0,1 15,17H9A3,3 0 0,1 6,20A3,3 0 0,1 3,17H1V6C1,4.89 1.89,4 3,4H17V8H20M3,6V15H3.76C4.31,14.39 5.11,14 6,14C6.89,14 7.69,14.39 8.24,15H15V6H3Z"/></svg>`)))

var usersIcon = theme.NewThemedResource(fyne.NewStaticResource("users.svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24"><path d="M16,13C15.71,13 15.38,13 15.03,13.05C16.19,13.89 17,15 17,16.5V19H23V16.5C23,14.17 18.33,13 16,13M8,13C5.67,13 1,14.17 1,16.5V19H15V16.5C15,14.17 10.33,13 8,13M8,11A3,3 0 0,0 11,8A3,3 0 0,0 8,5A3,3 0 0,0 5,8A3,3 0 0,0 8,11M16,11A3,3 0 0,0 19,8A3,3 0 0,0 16,5A3,3 0 0,0 13,8A3,3 0 0,0 16,11Z"/></svg>`)))

// cartIcon shows a shopping cart for Point of Sale.
var cartIcon = theme.NewThemedResource(fyne.NewStaticResource("cart.svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24"><path d="M7,18A2,2 0 0,0 5,20A2,2 0 0,0 7,22A2,2 0 0,0 9,20A2,2 0 0,0 7,18M17,18A2,2 0 0,0 15,20A2,2 0 0,0 17,22A2,2 0 0,0 19,20A2,2 0 0,0 17,18M7.2,14H17.45C18.2,14 18.86,13.59 19.2,12.97L22.88,6.36C23.09,5.97 22.8,5.5 22.36,5.5H5.21L4.27,3.5H1V5.5H3L6.6,13.09L5.24,15.54C4.89,16.31 5.45,17.17 6.3,17.17H19V15.17H7.42C7.33,15.17 7.2,15.05 7.2,14Z"/></svg>`)))

// cashIcon shows a banknote for the Cash Drawer.
var cashIcon = theme.NewThemedResource(fyne.NewStaticResource("cash.svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24"><path d="M3,6H21V18H3V6M12,9A3,3 0 0,1 15,12A3,3 0 0,1 12,15A3,3 0 0,1 9,12A3,3 0 0,1 12,9M7,8A2,2 0 0,0 5,10V14A2,2 0 0,0 7,16H17A2,2 0 0,0 19,14V10A2,2 0 0,0 17,8H7Z"/></svg>`)))

// chartIcon shows a framed bar chart for Reports.
var chartIcon = theme.NewThemedResource(fyne.NewStaticResource("chart.svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24"><path d="M19,3H5C3.9,3 3,3.9 3,5V19C3,20.1 3.9,21 5,21H19C20.1,21 21,20.1 21,19V5C21,3.9 20.1,3 19,3M9,17H7V10H9V17M13,17H11V7H13V17M17,17H15V13H17V17Z"/></svg>`)))

// sidebarSection is a small muted caption for a sidebar group. It is not a
// button, so it cannot be clicked by mistake.
type sidebarSection struct {
	widget.BaseWidget
	text string
}

func newSidebarSection(text string) *sidebarSection {
	s := &sidebarSection{text: text}
	s.ExtendBaseWidget(s)
	return s
}

func (s *sidebarSection) CreateRenderer() fyne.WidgetRenderer {
	s.ExtendBaseWidget(s)
	th := s.Theme()
	variant := fyne.CurrentApp().Settings().ThemeVariant()
	txt := canvas.NewText(s.text, th.Color(theme.ColorNamePlaceHolder, variant))
	txt.TextSize = th.Size(theme.SizeNameCaptionText)
	txt.TextStyle = fyne.TextStyle{Bold: true}
	return widget.NewSimpleRenderer(txt)
}

// backupIcon shows two circular arrows for Backup & Restore, rather than an
// upload arrow that could be mistaken for importing or syncing data.
var backupIcon = theme.NewThemedResource(fyne.NewStaticResource("backup.svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24"><path d="M12,4V1L7,5L12,9V6C15.87,6 19,9.13 19,13C19,14.16 18.72,15.25 18.23,16.22L19.7,17.69C20.53,16.56 21,14.34 21,13C21,8.58 16.97,4 12,4M12,20C8.13,20 5,16.87 5,13C5,11.84 5.28,10.75 5.77,9.78L4.3,8.31C3.47,9.44 3,11.66 3,13C3,17.42 7.03,20 12,20V23L17,19L12,15V20Z"/></svg>`)))

// sidebarLayout packs sidebar items closely so every item fits without being
// cut off at the bottom on small screens.
type sidebarLayout struct{}

func (sidebarLayout) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	y := float32(0)
	for _, o := range objects {
		if !o.Visible() {
			continue
		}
		h := o.MinSize().Height
		o.Move(fyne.NewPos(0, y))
		o.Resize(fyne.NewSize(size.Width, h))
		y += h + 1
	}
}

func (sidebarLayout) MinSize(objects []fyne.CanvasObject) fyne.Size {
	var w, h float32
	for i, o := range objects {
		if !o.Visible() {
			continue
		}
		ms := o.MinSize()
		if ms.Width > w {
			w = ms.Width
		}
		if i > 0 {
			h++
		}
		h += ms.Height
	}
	return fyne.NewSize(w, h)
}

func (u *UI) navItems() []navItem {
	return []navItem{
		{"dashboard", "Dashboard", "", theme.HomeIcon(), domain.PermReportsView, u.dashboardScreen},
		{"pos", "Point of Sale", "Sales", cartIcon, domain.PermSalesCreate, u.posScreen},
		{"sales", "Sales History", "Sales", theme.HistoryIcon(), domain.PermSalesViewOwn, u.salesScreen},
		{"customers", "Customers", "Sales", theme.AccountIcon(), domain.PermCustomersView, u.customersScreen},
		{"medicines", "Medicines", "Stock", theme.DocumentIcon(), domain.PermMedicinesView, u.medicinesScreen},
		{"inventory", "Inventory", "Stock", theme.StorageIcon(), domain.PermInventoryView, u.inventoryScreen},
		{"suppliers", "Suppliers", "Stock", truckIcon, domain.PermSuppliersManage, u.suppliersScreen},
		{"purchases", "Purchases", "Stock", theme.DownloadIcon(), domain.PermPurchasesManage, u.purchasesScreen},
		{"expenses", "Expenses", "Money", theme.FileTextIcon(), domain.PermExpensesManage, u.expensesScreen},
		{"cash", "Cash Drawer", "Money", cashIcon, domain.PermCashManage, u.cashScreen},
		{"reports", "Reports", "Money", chartIcon, domain.PermReportsView, u.reportsScreen},
		{"users", "Users", "Admin", usersIcon, domain.PermUsersManage, u.usersScreen},
		{"settings", "Settings", "Admin", theme.SettingsIcon(), domain.PermSettingsManage, u.settingsScreen},
		{"backup", "Backup & Restore", "Admin", backupIcon, domain.PermBackupManage, u.backupScreen},
	}
}

func (u *UI) showMain() {
	u.content = container.NewStack()
	u.navBtns = map[string]*widget.Button{}
	u.navBg = map[string]*canvas.Rectangle{}
	u.navBar = map[string]*canvas.Rectangle{}
	var navBox []fyne.CanvasObject
	first := ""
	lastGroup := ""

	// Pharmacy name at the top of the sidebar.
	name := u.settings.PharmacyName
	if name == "" {
		name = "Pharmacy POS"
	}
	sideName := widget.NewLabelWithStyle(name, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	sideName.Importance = widget.MediumImportance
	sideName.SizeName = theme.SizeNameText
	sideName.Wrapping = fyne.TextWrapWord
	navBox = append(navBox, container.NewGridWrap(fyne.NewSize(sidebarWidth-spaceL, 48), sideName))
	if u.demo {
		badgeText := widget.NewLabel("Demo data")
		badgeText.SizeName = theme.SizeNameCaptionText
		badgeText.TextStyle = fyne.TextStyle{Bold: true}
		badgeText.Alignment = fyne.TextAlignCenter
		badgeBg := canvas.NewRectangle(SidebarActiveColor())
		badgeBg.CornerRadius = radiusS
		badge := container.NewStack(badgeBg, container.NewPadded(badgeText))
		navBox = append(navBox, container.NewGridWrap(fyne.NewSize(sidebarWidth-spaceL, 28), badge))
	}
	// New sale button.
	if u.user.Role.Can(domain.PermSalesCreate) {
		newSale := widget.NewButton("New sale  Ctrl+N", u.newSale)
		newSale.Importance = widget.HighImportance
		navBox = append(navBox, container.NewThemeOverride(tall(newSale), newNewSaleTheme()))
	}

	for _, it := range u.navItems() {
		it := it
		// Menus are only a convenience; the services enforce permissions too.
		if !u.user.Role.Can(it.perm) {
			continue
		}
		if it.group != lastGroup {
			if it.group != "" {
				gap := canvas.NewRectangle(color.Transparent)
				gap.SetMinSize(fyne.NewSize(sidebarWidth, spaceS))
				navBox = append(navBox, gap, container.NewPadded(newSidebarSection(it.group)))
			}
			lastGroup = it.group
		}
		if first == "" {
			first = it.key
		}
		bg := canvas.NewRectangle(color.Transparent)
		bar := canvas.NewRectangle(color.Transparent)
		bar.SetMinSize(fyne.NewSize(4, 24))
		b := widget.NewButtonWithIcon(it.label, it.icon, func() { u.navigate(it.key) })
		b.Alignment = widget.ButtonAlignLeading
		b.IconPlacement = widget.ButtonIconLeadingText
		b.Importance = widget.LowImportance
		u.navBtns[it.key] = b
		u.navBg[it.key] = bg
		u.navBar[it.key] = bar
		indent := canvas.NewRectangle(color.Transparent)
		indent.SetMinSize(fyne.NewSize(spaceS, 1))
		inner := container.NewHBox(bar, indent, b)
		item := container.NewStack(bg, container.NewGridWrap(fyne.NewSize(sidebarWidth, 28), inner))
		navBox = append(navBox, item)
	}
	sidebar := container.NewVScroll(container.New(sidebarLayout{}, navBox...))
	sidebar.SetMinSize(fyne.NewSize(sidebarWidth, 0))
	sidebarBg := canvas.NewRectangle(SidebarColor())
	topPad := canvas.NewRectangle(color.Transparent)
	topPad.SetMinSize(fyne.NewSize(1, spaceS))
	bottomPad := canvas.NewRectangle(color.Transparent)
	bottomPad.SetMinSize(fyne.NewSize(1, spaceS))
	sidebarArea := container.NewThemeOverride(container.NewStack(sidebarBg, container.NewBorder(topPad, bottomPad, nil, nil, sidebar)), newSidebarTheme())

	pageBg := canvas.NewRectangle(BgPage())
	left := sidebarArea
	shell := container.NewStack(pageBg, container.NewBorder(nil, nil, left, nil, u.content))
	u.win.SetContent(shell)

	// Keyboard shortcuts for fast cashier work.
	u.win.Canvas().AddShortcut(&desktop.CustomShortcut{KeyName: fyne.KeyF1}, func(fyne.Shortcut) { u.newSale() })
	u.win.Canvas().AddShortcut(&desktop.CustomShortcut{KeyName: fyne.KeyN, Modifier: fyne.KeyModifierControl}, func(fyne.Shortcut) { u.newSale() })
	if first == "" {
		u.content.Objects = []fyne.CanvasObject{widget.NewLabel("Your account has no permissions.")}
		return
	}
	// Cashiers start at the till, admins at the dashboard.
	start := first
	if u.user.Role == domain.RoleCashier {
		start = "pos"
	}
	u.navigate(start)
}

func (u *UI) clearShortcuts() {
	u.win.Canvas().SetOnTypedKey(nil)
	u.win.Canvas().RemoveShortcut(&desktop.CustomShortcut{KeyName: fyne.KeyF1})
	u.win.Canvas().RemoveShortcut(&desktop.CustomShortcut{KeyName: fyne.KeyF2})
	u.win.Canvas().RemoveShortcut(&desktop.CustomShortcut{KeyName: fyne.KeyF8})
	u.win.Canvas().RemoveShortcut(&desktop.CustomShortcut{KeyName: fyne.KeyF9})
	u.win.Canvas().RemoveShortcut(&desktop.CustomShortcut{KeyName: fyne.KeyF10})
	u.win.Canvas().RemoveShortcut(&desktop.CustomShortcut{KeyName: fyne.KeyF, Modifier: fyne.KeyModifierControl})
	u.win.Canvas().RemoveShortcut(&desktop.CustomShortcut{KeyName: fyne.KeyN, Modifier: fyne.KeyModifierControl})
}

// newSale starts a fresh sale. If the till has items, ask before discarding them.
func (u *UI) newSale() {
	if _, ok := u.navBtns["pos"]; !ok {
		return
	}
	start := func() {
		u.posCart = nil
		u.posDiscount = ""
		u.posTendered = ""
		u.posMethod = 0
		u.posPayments = nil
		u.posCustomerID, u.posCustomerName = 0, ""
		u.posSubmission = newSubmissionID()
		u.posPreview = application.SalePreview{}
		u.posPreviewErr = nil
		u.posCompleting = false
		u.navigate("pos")
	}
	if len(u.posCart) > 0 {
		u.confirm("New sale", "Discard the items in the current cart and start a new sale?", start)
		return
	}
	start()
}

func (u *UI) logout() {
	u.app.Logout(u.token)
	u.showLogin("You have been logged out.")
}

func (u *UI) navigate(key string) {
	for _, it := range u.navItems() {
		if it.key != key {
			continue
		}
		if !u.user.Role.Can(it.perm) {
			u.fail(domain.ErrForbidden)
			return
		}
		u.clearShortcutsExceptF1()
		u.current = key
		for k := range u.navBtns {
			if bg, ok := u.navBg[k]; ok {
				if k == key {
					bg.FillColor = SidebarActiveColor()
				} else {
					bg.FillColor = color.Transparent
				}
				bg.Refresh()
			}
			if bar, ok := u.navBar[k]; ok {
				if k == key {
					bar.FillColor = SidebarTextColor()
				} else {
					bar.FillColor = color.Transparent
				}
				bar.Refresh()
			}
		}
		page := it.build()
		if key == "dashboard" {
			page = container.New(layout.NewCustomPaddedLayout(spaceXL, spaceXL, spaceXL, spaceXL), page)
		} else {
			page = container.NewPadded(page)
		}
		u.content.Objects = []fyne.CanvasObject{page}
		u.content.Refresh()
		if key == "pos" && u.posSearch != nil {
			// Focus only once the search box is part of the window content;
			// focusing an unattached object makes Fyne log an error.
			u.win.Canvas().Focus(u.posSearch)
		}
		if key == "medicines" && u.medSearch != nil {
			u.win.Canvas().Focus(u.medSearch)
		}
		return
	}
}

func (u *UI) clearShortcutsExceptF1() {
	u.win.Canvas().SetOnTypedKey(nil)
	u.win.Canvas().RemoveShortcut(&desktop.CustomShortcut{KeyName: fyne.KeyF2})
	u.win.Canvas().RemoveShortcut(&desktop.CustomShortcut{KeyName: fyne.KeyF8})
	u.win.Canvas().RemoveShortcut(&desktop.CustomShortcut{KeyName: fyne.KeyF9})
	u.win.Canvas().RemoveShortcut(&desktop.CustomShortcut{KeyName: fyne.KeyF10})
	u.win.Canvas().RemoveShortcut(&desktop.CustomShortcut{KeyName: fyne.KeyF, Modifier: fyne.KeyModifierControl})
}

func (u *UI) changePasswordDialog() {
	oldPw := widget.NewPasswordEntry()
	newPw := widget.NewPasswordEntry()
	newPw2 := widget.NewPasswordEntry()
	form := widget.NewForm(
		widget.NewFormItem("Current password", oldPw),
		widget.NewFormItem("New password", newPw),
		widget.NewFormItem("Repeat new password", newPw2),
	)
	u.formDialog("Change password", "Change", form, fyne.NewSize(420, 260), func() error {
		if newPw.Text != newPw2.Text {
			return errors.New("the two new passwords do not match")
		}
		if err := u.app.ChangeOwnPassword(u.ctx(), u.token, oldPw.Text, newPw.Text); err != nil {
			return err
		}
		u.info("Password changed", "Your password has been changed.")
		return nil
	})
}
