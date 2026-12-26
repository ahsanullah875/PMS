// Package ui is the Fyne desktop interface. It contains no SQL and no business
// rules: every action calls a use case in the application package, which
// enforces permissions and validation itself.
package ui

import (
	"context"
	"errors"
	"fmt"
	"image/color"
	"strconv"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"pharmacy-pos/internal/application"
	"pharmacy-pos/internal/domain"
	"pharmacy-pos/internal/money"
)

// UI holds the state shared by all screens.
type UI struct {
	fyneApp fyne.App
	win     fyne.Window
	app     *application.App

	token    string
	user     domain.User
	settings domain.Settings

	content *fyne.Container // the area that shows the current screen
	navBtns map[string]*widget.Button
	navBg   map[string]*canvas.Rectangle
	navBar  map[string]*canvas.Rectangle
	current string
	demo    bool

	// Dashboard links ask another screen to open with a preset filter.
	inventoryInitialFilter int            // index into the Inventory filter list
	reportsInitial         string         // report name to preselect
	medSearch              fyne.Focusable // the Medicines search box, focused after navigation

	// Point of sale checkout state. It lives here instead of only in the local
	// variables of posScreen, so switching to another screen and back never loses
	// the in-progress cart or a checkout attempt.
	posCart         []cartLine
	posDiscount     string
	posTendered     string
	posMethod       int
	posSubmission   string
	posCompleting   bool
	posPreview      application.SalePreview
	posPreviewErr   error
	posSearch       fyne.Focusable // the till's search box, focused after navigation
	posCustomerID   int64
	posCustomerName string
	posPayments     []application.PaymentRequest
}

// Run builds the window and shows the login (or first-run setup) screen.
func Run(fyneApp fyne.App, app *application.App, startupNotice string, demo bool) {
	u := New(fyneApp, app, startupNotice, demo)
	u.win.ShowAndRun()
}

// New builds the window and first screen without starting the event loop
// (the automated GUI tests use this with Fyne's test driver).
func New(fyneApp fyne.App, app *application.App, startupNotice string, demo bool) *UI {
	u := &UI{fyneApp: fyneApp, app: app, demo: demo}
	installTheme(fyneApp)
	titleText := "Pharmacy POS"
	if demo {
		titleText = "Pharmacy POS: DEMO DATABASE (sample data, not for real use)"
	}
	u.win = fyneApp.NewWindow(titleText)
	// Size the window so the title bar, minimise/maximise/close and the window
	// frame stay on screen. A fixed 1280x780 window does not fit a 1366x768
	// laptop once the taskbar and display scaling are taken into account, and
	// Fyne then centres it with its title bar above the visible area.
	u.win.Resize(windowSize(fyneApp))
	u.win.CenterOnScreen()
	u.win.SetMaster()
	u.win.SetCloseIntercept(func() {
		if len(u.posCart) == 0 {
			u.win.Close()
			return
		}
		dialog.NewConfirm("Unsaved cart", "You have items in the Point of Sale cart. Close the application and discard them?", func(ok bool) {
			if ok {
				u.win.Close()
			}
		}, u.win).Show()
	})
	u.showLogin(startupNotice)
	return u
}

// windowSize returns the initial window content size, reduced when needed so
// the title bar and window frame stay inside the monitor's usable area.
func windowSize(fyneApp fyne.App) fyne.Size {
	size := fyne.NewSize(1280, 780)
	w, h := screenWorkArea()
	if w <= 0 || h <= 0 {
		return size
	}
	scale := fyneApp.Settings().Scale()
	if scale <= 0 {
		scale = 1
	}
	// Room for the title bar, the window border and a small breathing space so
	// the window never hugs the taskbar or the screen edges.
	maxW := float32(w)/scale - 24
	maxH := float32(h)/scale - 80
	if maxW < 640 {
		maxW = 640
	}
	if maxH < 480 {
		maxH = 480
	}
	if size.Width > maxW {
		size.Width = maxW
	}
	if size.Height > maxH {
		size.Height = maxH
	}
	return size
}

func (u *UI) ctx() context.Context { return context.Background() }

// ---- money / number helpers -----------------------------------------------

func (u *UI) sym() string { return u.settings.CurrencySymbol }

// fmtMoney shows an amount with the pharmacy's currency symbol.
func (u *UI) fmtMoney(m money.Money) string { return m.Display(u.sym()) }

func parseQty(s string) (int64, error) {
	n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%q is not a whole number", s)
	}
	return n, nil
}

func parseMoneyField(label, s string) (money.Money, error) {
	m, err := money.Parse(s)
	if err != nil {
		return 0, fmt.Errorf("%s: %v", label, err)
	}
	return m, nil
}

func parseSignedMoneyField(label, s string) (money.Money, error) {
	m, err := money.ParseSigned(s)
	if err != nil {
		return 0, fmt.Errorf("%s: %v", label, err)
	}
	return m, nil
}

// ---- errors and dialogs ----------------------------------------------------

// fail shows an error. If the session has ended it returns to the login screen.
func (u *UI) fail(err error) {
	if err == nil {
		return
	}
	if errors.Is(err, domain.ErrUnauthenticated) && u.token != "" {
		u.token = ""
		u.showLogin("Your session has ended. Please log in again.")
		return
	}
	msg := application.Friendly(err)
	dialog.ShowInformation("Cannot complete that", msg, u.win)
}

func (u *UI) info(title, msg string) { u.infoThen(title, msg, nil) }

func (u *UI) infoThen(title, msg string, onClosed func()) {
	d := dialog.NewInformation(title, msg, u.win)
	if onClosed != nil {
		d.SetOnClosed(onClosed)
	}
	d.Show()
}

func (u *UI) confirm(title, msg string, yes func()) { u.confirmThen(title, msg, yes, nil) }

func (u *UI) confirmThen(title, msg string, yes func(), onClosed func()) {
	d := dialog.NewConfirm(title, msg, func(ok bool) {
		if ok {
			yes()
		}
	}, u.win)
	if onClosed != nil {
		d.SetOnClosed(onClosed)
	}
	d.Show()
}

// formDialog shows `content` in a Save/Cancel dialog. onSubmit returns an
// error to keep the user in the form: the message is shown and the dialog
// re-opens with everything they typed still in place.
func (u *UI) formDialog(title, confirmText string, content fyne.CanvasObject, size fyne.Size, onSubmit func() error) {
	u.formDialogOnClose(title, confirmText, content, size, onSubmit, nil)
}

func (u *UI) formDialogOnClose(title, confirmText string, content fyne.CanvasObject, size fyne.Size, onSubmit func() error, onClosed func()) {
	var show func()
	show = func() {
		retrying := false
		d := dialog.NewCustomConfirm(title, confirmText, "Cancel", content, func(ok bool) {
			if !ok {
				return
			}
			if err := onSubmit(); err != nil {
				if errors.Is(err, domain.ErrUnauthenticated) {
					u.fail(err)
					return
				}
				retrying = true
				dlg := dialog.NewInformation("Please check", application.Friendly(err), u.win)
				dlg.SetOnClosed(show)
				dlg.Show()
			}
		}, u.win)
		if onClosed != nil {
			d.SetOnClosed(func() {
				if !retrying {
					onClosed()
				}
			})
		}
		d.Resize(size)
		d.Show()
	}
	show()
}

// shortcutEntry wraps a real Entry so keyboard shortcuts that a focused Fyne
// Entry would normally swallow (Ctrl+F, Ctrl+N, Escape) can be handled first.
// A transparent catcher focuses the wrapper, while the inner Entry stays in the
// canvas tree as an ordinary *widget.Entry for accessibility and tests.
type shortcutEntry struct {
	widget.BaseWidget
	entry      *widget.Entry
	catcher    *shortcutCatcher
	onKey      func(fyne.KeyName) bool
	onShortcut func(fyne.Shortcut) bool
}

func newShortcutEntry(onKey func(fyne.KeyName) bool, onShortcut func(fyne.Shortcut) bool) *shortcutEntry {
	e := &shortcutEntry{
		entry:      widget.NewEntry(),
		onKey:      onKey,
		onShortcut: onShortcut,
	}
	e.catcher = &shortcutCatcher{Rectangle: canvas.NewRectangle(color.Transparent), owner: e}
	e.ExtendBaseWidget(e)
	return e
}

func (e *shortcutEntry) CreateRenderer() fyne.WidgetRenderer {
	e.ExtendBaseWidget(e)
	return &shortcutEntryRenderer{owner: e, objects: []fyne.CanvasObject{e.entry, e.catcher}}
}

func (e *shortcutEntry) SetPlaceHolder(text string) { e.entry.SetPlaceHolder(text) }
func (e *shortcutEntry) SetText(text string)        { e.entry.SetText(text) }
func (e *shortcutEntry) Text() string               { return e.entry.Text }
func (e *shortcutEntry) SetOnChanged(fn func(string)) {
	e.entry.OnChanged = fn
}
func (e *shortcutEntry) SetOnSubmitted(fn func(string)) {
	e.entry.OnSubmitted = fn
}

func (e *shortcutEntry) requestFocus() {
	if c := fyne.CurrentApp().Driver().CanvasForObject(e); c != nil {
		c.Focus(e)
	}
}

func (e *shortcutEntry) FocusGained() { e.entry.FocusGained() }
func (e *shortcutEntry) FocusLost()   { e.entry.FocusLost() }
func (e *shortcutEntry) Tapped(*fyne.PointEvent) {
	e.requestFocus()
}
func (e *shortcutEntry) MouseDown(*desktop.MouseEvent) {
	e.requestFocus()
}
func (e *shortcutEntry) Cursor() desktop.Cursor { return desktop.TextCursor }

func (e *shortcutEntry) TypedRune(r rune) { e.entry.TypedRune(r) }

func (e *shortcutEntry) TypedKey(key *fyne.KeyEvent) {
	if e.onKey != nil && e.onKey(key.Name) {
		return
	}
	e.entry.TypedKey(key)
}

func (e *shortcutEntry) TypedShortcut(shortcut fyne.Shortcut) {
	if e.onShortcut != nil && e.onShortcut(shortcut) {
		return
	}
	e.entry.TypedShortcut(shortcut)
}

type shortcutEntryRenderer struct {
	owner   *shortcutEntry
	objects []fyne.CanvasObject
}

func (r *shortcutEntryRenderer) Destroy() {}
func (r *shortcutEntryRenderer) Objects() []fyne.CanvasObject {
	return r.objects
}
func (r *shortcutEntryRenderer) MinSize() fyne.Size { return r.owner.entry.MinSize() }
func (r *shortcutEntryRenderer) Layout(size fyne.Size) {
	r.owner.entry.Move(fyne.NewPos(0, 0))
	r.owner.entry.Resize(size)
	r.owner.catcher.Move(fyne.NewPos(0, 0))
	r.owner.catcher.Resize(size)
}
func (r *shortcutEntryRenderer) Refresh() {
	r.owner.entry.Refresh()
	r.owner.catcher.Refresh()
}

// shortcutCatcher sits over the inner Entry to send clicks to the wrapper,
// which owns focus and intercepts screen-level shortcuts.
type shortcutCatcher struct {
	*canvas.Rectangle
	owner *shortcutEntry
}

func (c *shortcutCatcher) Tapped(*fyne.PointEvent)       { c.owner.requestFocus() }
func (c *shortcutCatcher) MouseDown(*desktop.MouseEvent) { c.owner.requestFocus() }
func (c *shortcutCatcher) Cursor() desktop.Cursor        { return desktop.TextCursor }

// ---- data table ------------------------------------------------------------

// cellStyle describes how one table cell is drawn. A non-empty badge draws a
// soft coloured pill behind the text (used for sale status).
type cellStyle struct {
	text       string
	align      fyne.TextAlign
	bold       bool
	importance widget.Importance
	badge      fyne.ThemeColorName
}

// dataTable is a read-only table with column headers and single-row selection.
type dataTable struct {
	*widget.Table
	cols      []string
	rows      [][]string
	selected  int
	onSelect  func(row int)
	onDouble  func(row int)
	onEnter   func()
	onKey     func(key fyne.KeyName) bool
	onSort    func(col int)
	align     []fyne.TextAlign
	styleCell func(row, col int, text string) cellStyle
	sortCol   int
	sortAsc   bool
	lastTap   time.Time
	lastTapAt fyne.Position
	lastRow   int

	// Flexible columns: minimum widths plus weights for extra space. When the
	// table is wider than the sum of minimums the extra width is shared by
	// weight; below that the columns keep their minimums and scroll horizontally.
	colWidths  []float32
	flexMin    []float32
	flexWeight []float32
	lastWidth  float32
}

func newDataTable(cols []string, widths []float32) *dataTable {
	t := &dataTable{cols: cols, selected: -1, sortCol: -1, lastRow: -1}
	t.Table = widget.NewTableWithHeaders(
		func() (int, int) { return len(t.rows), len(t.cols) },
		func() fyne.CanvasObject {
			if t.styleCell != nil {
				return newStyledCell()
			}
			l := widget.NewLabel("")
			l.Truncation = fyne.TextTruncateEllipsis
			return l
		},
		func(id widget.TableCellID, o fyne.CanvasObject) {
			text := ""
			if id.Row >= 0 && id.Row < len(t.rows) && id.Col >= 0 && id.Col < len(t.rows[id.Row]) {
				text = t.rows[id.Row][id.Col]
			}
			if cell, ok := o.(*styledCell); ok {
				st := cellStyle{text: text}
				if t.styleCell != nil {
					st = t.styleCell(id.Row, id.Col, text)
				}
				st.align = t.alignment(id.Col)
				cell.row, cell.col = id.Row, id.Col
				cell.setStyle(st)
				return
			}
			l := o.(*widget.Label)
			l.SetText(text)
			l.Alignment = t.alignment(id.Col)
		})
	t.ShowHeaderRow = true
	t.ShowHeaderColumn = false
	t.CreateHeader = func() fyne.CanvasObject {
		return newHeaderCell(func(col int) {
			if t.onSort != nil {
				t.onSort(col)
			}
		})
	}
	t.UpdateHeader = func(id widget.TableCellID, o fyne.CanvasObject) {
		h, ok := o.(*headerCell)
		if !ok {
			return
		}
		h.col = id.Col
		if id.Row == -1 && id.Col >= 0 && id.Col < len(t.cols) {
			text := t.cols[id.Col]
			if t.sortCol == id.Col {
				if t.sortAsc {
					text += "  ▲"
				} else {
					text += "  ▼"
				}
			}
			h.label.SetText(text)
			h.label.Alignment = t.alignment(id.Col)
		} else {
			h.label.SetText("")
		}
	}
	for i, w := range widths {
		t.SetColumnWidth(i, w)
	}
	t.colWidths = append([]float32(nil), widths...)
	t.OnSelected = func(id widget.TableCellID) {
		t.selected = id.Row
		if t.onSelect != nil {
			t.onSelect(id.Row)
		}
	}
	t.OnUnselected = func(id widget.TableCellID) {
		if t.selected == id.Row {
			t.selected = -1
			if t.onSelect != nil {
				t.onSelect(-1)
			}
		}
	}
	return t
}

// headerCell is a clickable table header. When onSort is installed, tapping
// a heading asks the screen to sort by that column.
type headerCell struct {
	widget.BaseWidget
	label *widget.Label
	col   int
	onTap func(col int)
}

func newHeaderCell(onTap func(col int)) *headerCell {
	l := widget.NewLabel("")
	l.TextStyle = fyne.TextStyle{Bold: true}
	l.Truncation = fyne.TextTruncateEllipsis
	c := &headerCell{label: l, onTap: onTap}
	c.ExtendBaseWidget(c)
	return c
}

func (c *headerCell) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(c.label)
}

func (c *headerCell) Tapped(*fyne.PointEvent) {
	if c.onTap != nil {
		c.onTap(c.col)
	}
}

func (c *headerCell) Cursor() desktop.Cursor { return desktop.PointerCursor }

// SetSort updates the visible heading indicator and refreshes the header row.
func (t *dataTable) SetSort(col int, asc bool) {
	t.sortCol = col
	t.sortAsc = asc
	t.Refresh()
}

func (t *dataTable) alignment(col int) fyne.TextAlign {
	if col >= 0 && col < len(t.align) {
		return t.align[col]
	}
	return fyne.TextAlignLeading
}

// SetColumnAlignments sets the text alignment of each column (for example
// right alignment for money columns).
func (t *dataTable) SetColumnAlignments(align []fyne.TextAlign) {
	t.align = append([]fyne.TextAlign(nil), align...)
	t.Refresh()
}

func (t *dataTable) SetRows(rows [][]string) {
	t.rows = rows
	t.selected = -1
	t.lastRow = -1
	t.Table.UnselectAll()
	t.Table.Refresh()
}

// SetColumns replaces the headers (used by the generic report viewer).
func (t *dataTable) SetColumns(cols []string, widths []float32) {
	t.cols = cols
	t.colWidths = make([]float32, len(cols))
	for i := range cols {
		w := float32(140)
		if i < len(widths) {
			w = widths[i]
		}
		t.colWidths[i] = w
		t.SetColumnWidth(i, w)
	}
}

// SetFlexibleColumns makes the columns resize with the table. minWidths are
// the smallest widths before horizontal scrolling starts. Non-zero weights
// share any extra width; zero-weight columns stay compact.
func (t *dataTable) SetFlexibleColumns(minWidths, weights []float32) {
	t.flexMin = append([]float32(nil), minWidths...)
	t.flexWeight = append([]float32(nil), weights...)
	t.lastWidth = -1
	if t.Size().Width > 0 {
		t.applyFlexibleWidths(t.Size().Width)
	}
}

func (t *dataTable) applyFlexibleWidths(total float32) {
	n := len(t.cols)
	if n == 0 || len(t.flexMin) != n || total <= 0 {
		return
	}
	// Fyne places a padding-sized gap between columns; reserve it first so
	// the last column is not clipped when the widths sum to the table width.
	available := total - float32(n-1)*t.Theme().Size(theme.SizeNamePadding)
	if available <= 0 {
		return
	}
	var minTotal, weightTotal float32
	for i := 0; i < n; i++ {
		w := t.flexMin[i]
		if w < 0 {
			w = 0
		}
		minTotal += w
		if i < len(t.flexWeight) && t.flexWeight[i] > 0 {
			weightTotal += t.flexWeight[i]
		}
	}
	widths := make([]float32, n)
	for i := 0; i < n; i++ {
		w := t.flexMin[i]
		if w < 0 {
			w = 0
		}
		if available > minTotal && weightTotal > 0 && i < len(t.flexWeight) && t.flexWeight[i] > 0 {
			w += (available - minTotal) * t.flexWeight[i] / weightTotal
		}
		widths[i] = w
		t.SetColumnWidth(i, w)
	}
	t.colWidths = widths
}

// Resize makes flexible columns follow the available width.
func (t *dataTable) Resize(size fyne.Size) {
	t.Table.Resize(size)
	if len(t.flexMin) == len(t.cols) && size.Width > 0 && size.Width != t.lastWidth {
		t.lastWidth = size.Width
		t.applyFlexibleWidths(size.Width)
	}
}

// Tapped selects the row under the pointer and detects a double click. It also
// keeps keyboard focus on this wrapper so Enter can open the selected row.
func (t *dataTable) Tapped(e *fyne.PointEvent) {
	t.Table.Tapped(e)
	if t.selected < 0 || t.selected >= len(t.rows) {
		t.lastRow = -1
		return
	}
	now := time.Now()
	if t.lastRow == t.selected && now.Sub(t.lastTap) <= 450*time.Millisecond &&
		absF32(e.Position.X-t.lastTapAt.X) <= 8 && absF32(e.Position.Y-t.lastTapAt.Y) <= 8 {
		t.lastRow = -1
		if t.onDouble != nil {
			t.onDouble(t.selected)
		}
		return
	}
	t.lastRow = t.selected
	t.lastTap = now
	t.lastTapAt = e.Position
	if t.onEnter != nil || t.onDouble != nil {
		if c := fyne.CurrentApp().Driver().CanvasForObject(t); c != nil {
			c.Focus(t)
		}
	}
}

// TypedKey opens the selected row on Enter and otherwise keeps the table's
// normal arrow-key navigation.
func (t *dataTable) TypedKey(e *fyne.KeyEvent) {
	if t.onKey != nil && t.onKey(e.Name) {
		return
	}
	if (e.Name == fyne.KeyEnter || e.Name == fyne.KeyReturn) && t.selected >= 0 && t.selected < len(t.rows) {
		if t.onEnter != nil {
			t.onEnter()
			return
		}
	}
	t.Table.TypedKey(e)
}

func absF32(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}

// styledCell is a table cell that can draw plain text, right-aligned text or a
// coloured status badge.
type styledCell struct {
	widget.BaseWidget
	style    cellStyle
	row, col int
}

func newStyledCell() *styledCell {
	c := &styledCell{}
	c.ExtendBaseWidget(c)
	return c
}

func (c *styledCell) setStyle(s cellStyle) {
	c.style = s
	c.Refresh()
}

func (c *styledCell) CreateRenderer() fyne.WidgetRenderer {
	c.ExtendBaseWidget(c)
	bg := canvas.NewRectangle(color.Transparent)
	bg.CornerRadius = 6
	label := widget.NewLabel("")
	label.Truncation = fyne.TextTruncateEllipsis
	r := &styledCellRenderer{cell: c, bg: bg, label: label, objects: []fyne.CanvasObject{bg, label}}
	r.Refresh()
	return r
}

type styledCellRenderer struct {
	cell    *styledCell
	bg      *canvas.Rectangle
	label   *widget.Label
	objects []fyne.CanvasObject
}

func (r *styledCellRenderer) Destroy() {}

func (r *styledCellRenderer) MinSize() fyne.Size {
	return fyne.NewSize(60, 30)
}

func (r *styledCellRenderer) Layout(size fyne.Size) {
	c := r.cell
	th := c.Theme()
	pad := th.Size(theme.SizeNameInnerPadding)
	ms := r.label.MinSize()
	if c.style.badge != "" {
		measured := fyne.MeasureText(c.style.text, th.Size(theme.SizeNameText), fyne.TextStyle{Bold: c.style.bold})
		tw := measured.Width + 28
		if tw < ms.Width {
			tw = ms.Width
		}
		if ms.Height <= 0 {
			ms.Height = measured.Height
		}
		w := tw + pad*2 + 4
		if w > size.Width-4 {
			w = size.Width - 4
		}
		if w < 0 {
			w = 0
		}
		h := ms.Height + 4
		if h > size.Height-2 {
			h = size.Height - 2
		}
		x := float32(2)
		switch c.style.align {
		case fyne.TextAlignTrailing:
			x = size.Width - w - 2
		case fyne.TextAlignCenter:
			x = (size.Width - w) / 2
		}
		y := (size.Height - h) / 2
		r.bg.Move(fyne.NewPos(x, y))
		r.bg.Resize(fyne.NewSize(w, h))
		r.label.Move(fyne.NewPos(x+pad, y+(h-ms.Height)/2))
		r.label.Resize(fyne.NewSize(w-2*pad, ms.Height))
		return
	}
	w := size.Width - pad
	if w < 0 {
		w = 0
	}
	y := (size.Height - ms.Height) / 2
	if y < 0 {
		y = 0
	}
	r.label.Move(fyne.NewPos(pad/2, y))
	r.label.Resize(fyne.NewSize(w, ms.Height))
}

func (r *styledCellRenderer) Objects() []fyne.CanvasObject { return r.objects }

func (r *styledCellRenderer) Refresh() {
	c := r.cell
	th := c.Theme()
	v := fyne.CurrentApp().Settings().ThemeVariant()
	l := r.label
	l.Alignment = c.style.align
	l.TextStyle = fyne.TextStyle{Bold: c.style.bold}
	l.Importance = c.style.importance
	l.SetText(c.style.text)
	if c.style.badge != "" {
		col := th.Color(c.style.badge, v)
		nrgba := color.NRGBAModel.Convert(col).(color.NRGBA)
		nrgba.A = 0x80
		r.bg.FillColor = nrgba
		r.bg.Show()
	} else {
		r.bg.Hide()
	}
	r.Layout(c.Size())
	r.bg.Refresh()
}

// ---- layout helpers --------------------------------------------------------

func title(text string) fyne.CanvasObject {
	l := widget.NewLabelWithStyle(text, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	l.SizeName = "headingText"
	return l
}

func padded(o fyne.CanvasObject) fyne.CanvasObject { return container.NewPadded(o) }

func spacer() fyne.CanvasObject { return layout.NewSpacer() }

func hint(text string) *widget.Label {
	l := widget.NewLabel(text)
	l.TextStyle = fyne.TextStyle{Italic: true}
	l.Wrapping = fyne.TextWrapWord
	return l
}

func colored(text string, imp widget.Importance) *widget.Label {
	l := widget.NewLabel(text)
	l.Importance = imp
	return l
}

// clickCard is a card that runs onTap when the whole card is clicked.
type clickCard struct {
	widget.BaseWidget
	card  fyne.CanvasObject
	onTap func()
}

func newClickCard(card fyne.CanvasObject, onTap func()) *clickCard {
	c := &clickCard{card: card, onTap: onTap}
	c.ExtendBaseWidget(c)
	return c
}

func (c *clickCard) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(c.card)
}

func (c *clickCard) Tapped(*fyne.PointEvent) {
	if c.onTap != nil {
		c.onTap()
	}
}

func (c *clickCard) Cursor() desktop.Cursor { return desktop.PointerCursor }

func today() time.Time { return domain.Date(time.Now()) }

// dateDisplayLayout is the readable date format shown in date fields, for
// example "23 Dec 2026" (day before month so it cannot be confused).
const dateDisplayLayout = "2 Jan 2006"

// dateInput is a simplified date field: readable date text and a single
// calendar button. It has no validation tick and no heavy border.
type dateInput struct {
	widget.Entry
	date  time.Time
	popUp *widget.PopUp
	cal   *widget.Calendar
}

// newDateEntry returns a date field preset to `t`.
func newDateEntry(t time.Time) *dateInput {
	d := &dateInput{}
	d.ExtendBaseWidget(d)
	d.Wrapping = fyne.TextWrap(fyne.TextTruncateClip)
	d.OnChanged = func(in string) {
		if parsed, err := parseDateText(in); err == nil {
			d.date = parsed
		}
	}
	btn := widget.NewButton("", func() { d.openCalendar() })
	btn.Importance = widget.LowImportance
	btn.SetIcon(theme.CalendarIcon())
	d.ActionItem = btn
	d.SetDate(t)
	return d
}

func (d *dateInput) CreateRenderer() fyne.WidgetRenderer {
	d.ExtendBaseWidget(d)
	return d.Entry.CreateRenderer()
}

// SetDate sets the field to `t` and shows it in the readable date format.
func (d *dateInput) SetDate(t time.Time) {
	d.date = t
	d.SetText(t.Format(dateDisplayLayout))
}

func (d *dateInput) openCalendar() {
	c := fyne.CurrentApp().Driver().CanvasForObject(d)
	if c == nil {
		return
	}
	if d.cal == nil {
		d.cal = widget.NewCalendar(d.date, func(t time.Time) {
			d.SetDate(t)
			if d.popUp != nil {
				d.popUp.Hide()
			}
		})
	}
	d.popUp = widget.NewPopUp(d.cal, c)
	pos := fyne.CurrentApp().Driver().AbsolutePositionForObject(d)
	d.popUp.ShowAtPosition(pos.Add(fyne.NewPos(0, d.Size().Height)))
	d.popUp.Resize(fyne.NewSize(d.Size().Width, d.popUp.MinSize().Height))
}

func parseDateText(s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, fmt.Errorf("choose a date")
	}
	for _, layout := range []string{dateDisplayLayout, "02 Jan 2006", domain.DateLayout} {
		if t, err := time.Parse(layout, s); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("use a date like 23 Dec 2026")
}

// dateValue reads a date field as a calendar date.
func dateValue(d *dateInput, label string) (time.Time, error) {
	t, err := parseDateText(d.Text)
	if err != nil {
		return time.Time{}, fmt.Errorf("%s: %v", label, err)
	}
	return domain.Date(t), nil
}

func moneyParse(s string) (money.Money, error) { return money.Parse(s) }
