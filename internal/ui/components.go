package ui

import (
	"image/color"
	"strconv"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// surfaceCard wraps content in a flat card: white surface, soft border,
// 8px corners and padding from the theme.
func surfaceCard(content fyne.CanvasObject) fyne.CanvasObject {
	return surfaceCardWithPadding(content, spaceS)
}

func surfaceCardWithPadding(content fyne.CanvasObject, padding float32) fyne.CanvasObject {
	bg := canvas.NewRectangle(SurfaceColor())
	bg.CornerRadius = radiusL
	bg.StrokeColor = BorderColor()
	bg.StrokeWidth = 1
	inset := container.New(layout.NewCustomPaddedLayout(padding, padding, padding, padding), content)
	return container.NewStack(bg, inset)
}

// pageHeader builds a consistent page header: title on the left, actions on the right.
func (u *UI) pageHeader(titleText string, actions ...fyne.CanvasObject) fyne.CanvasObject {
	parts := []fyne.CanvasObject{title(titleText), spacer()}
	parts = append(parts, actions...)
	if u.user.FullName != "" {
		parts = append(parts, u.userMenuButton(u.user.FullName+" ("+string(u.user.Role)+")"))
	}
	return container.NewHBox(parts...)
}

func (u *UI) userMenuButton(label string) *widget.Button {
	userBtn := widget.NewButtonWithIcon(label, theme.MenuDropDownIcon(), nil)
	userBtn.IconPlacement = widget.ButtonIconTrailingText
	userBtn.OnTapped = func() {
		menu := fyne.NewMenu("",
			fyne.NewMenuItem("Change password", u.changePasswordDialog),
			fyne.NewMenuItem("Log out", u.logout),
		)
		widget.ShowPopUpMenuAtRelativePosition(menu, u.win.Canvas(), fyne.NewPos(0, userBtn.MinSize().Height), userBtn)
	}
	return userBtn
}

func (u *UI) dashboardPageHeader(titleText string, date, refresh fyne.CanvasObject) fyne.CanvasObject {
	const controlHeight float32 = 48
	align := func(o fyne.CanvasObject) fyne.CanvasObject {
		width := o.MinSize().Width
		if width < 1 {
			width = 1
		}
		return container.NewGridWrap(fyne.NewSize(width, controlHeight), container.NewCenter(o))
	}

	actions := []fyne.CanvasObject{date, refresh}
	if u.user.FullName != "" {
		name := []rune(u.user.FullName)
		if len(name) > 24 {
			name = append(name[:21], '.', '.', '.')
		}
		actions = append(actions, u.userMenuButton(string(name)+" ("+string(u.user.Role)+")"))
	}
	right := make([]fyne.CanvasObject, 0, len(actions))
	for _, action := range actions {
		right = append(right, align(action))
	}
	return container.NewHBox(align(title(titleText)), layout.NewSpacer(), container.NewHBox(right...))
}

// statCard builds a dashboard stat card. size picks the figure size (large 40pt,
// key 26pt, or body 14pt).
func (u *UI) statCard(titleText, value string, imp widget.Importance, size fyne.ThemeSizeName) fyne.CanvasObject {
	t := widget.NewLabel(titleText)
	t.Importance = widget.MediumImportance
	t.SizeName = theme.SizeNameCaptionText
	t.Wrapping = fyne.TextWrapWord
	v := widget.NewLabel(value)
	v.TextStyle = fyne.TextStyle{Bold: true}
	v.Importance = imp
	v.Wrapping = fyne.TextWrapWord
	v.SizeName = size
	return surfaceCard(container.NewVBox(t, v))
}

func dashboardKPITile(titleText string, content fyne.CanvasObject) fyne.CanvasObject {
	t := widget.NewLabel(titleText)
	t.Importance = widget.MediumImportance
	t.SizeName = theme.SizeNameCaptionText
	t.Wrapping = fyne.TextWrapWord
	return surfaceCardWithPadding(container.NewVBox(t, content), spaceL)
}

// splitStatCard is a dashboard card that shows two labelled amounts, used for
// Cash / non-cash where one combined line wraps too easily.
func splitStatCard(titleText, label1, value1, label2, value2 string) fyne.CanvasObject {
	t := widget.NewLabelWithStyle(titleText, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	t.Importance = widget.MediumImportance
	t.Wrapping = fyne.TextWrapWord
	line := func(label, value string) fyne.CanvasObject {
		l := widget.NewLabel(label)
		l.Importance = widget.MediumImportance
		v := widget.NewLabel(value)
		v.TextStyle = fyne.TextStyle{Bold: true}
		v.SizeName = theme.SizeNameSubHeadingText
		return container.NewBorder(nil, nil, l, nil, v)
	}
	return surfaceCard(container.NewVBox(t, line(label1, value1), line(label2, value2)))
}

// sectionLabel renders a section heading.
func sectionLabel(text string) fyne.CanvasObject {
	l := widget.NewLabelWithStyle(text, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	l.Importance = widget.MediumImportance
	l.SizeName = theme.SizeNameSubHeadingText
	return l
}

func dashboardSectionTitle(text string) fyne.CanvasObject {
	l := widget.NewLabelWithStyle(text, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	l.Importance = widget.MediumImportance
	l.SizeName = theme.SizeNameText
	return l
}

func alertRow(label string, count int, importance widget.Importance, action fyne.CanvasObject) fyne.CanvasObject {
	background := SuccessBgColor()
	switch importance {
	case widget.DangerImportance:
		background = DangerBgColor()
	case widget.WarningImportance:
		background = WarningBgColor()
	}

	text := widget.NewLabel(label)
	text.Importance = importance
	text.Wrapping = fyne.TextWrapWord
	countLabel := widget.NewLabel(formatInt(count))
	countLabel.TextStyle = fyne.TextStyle{Bold: true}
	countLabel.Importance = importance

	right := []fyne.CanvasObject{countLabel}
	if action != nil {
		right = append(right, tall(action))
	}
	row := container.NewBorder(nil, nil, nil, container.NewHBox(right...), text)
	bg := canvas.NewRectangle(background)
	bg.CornerRadius = radiusS
	return container.NewStack(bg, container.NewPadded(row))
}

func dashboardAlertRow(label string, count int, importance widget.Importance, action fyne.CanvasObject) fyne.CanvasObject {
	background := SurfaceColor()
	textImportance := widget.LowImportance
	var icon fyne.Resource
	switch {
	case count > 0 && importance == widget.DangerImportance:
		background = DangerBgColor()
		textImportance = widget.DangerImportance
		icon = theme.ErrorIcon()
	case count > 0 && importance == widget.WarningImportance:
		background = WarningBgColor()
		textImportance = widget.WarningImportance
		icon = theme.WarningIcon()
	}

	labelText := widget.NewLabel(label)
	labelText.Importance = textImportance
	labelText.Wrapping = fyne.TextWrapWord
	countText := widget.NewLabel(formatInt(count))
	countText.TextStyle = fyne.TextStyle{Bold: true}
	countText.SizeName = theme.SizeNameText
	countText.Importance = textImportance

	center := func(o fyne.CanvasObject) fyne.CanvasObject {
		width := o.MinSize().Width
		if width < 1 {
			width = 1
		}
		return container.NewGridWrap(fyne.NewSize(width, 44), container.NewCenter(o))
	}
	right := make([]fyne.CanvasObject, 0, 3)
	if icon != nil {
		right = append(right, center(widget.NewIcon(icon)))
	}
	right = append(right, center(countText))
	if action != nil {
		right = append(right, tall(action))
	}
	row := container.NewBorder(nil, nil, nil, container.NewHBox(right...), labelText)
	bg := canvas.NewRectangle(background)
	bg.CornerRadius = radiusS
	bg.StrokeColor = BorderColor()
	bg.StrokeWidth = 1
	return container.NewStack(bg, container.NewPadded(row))
}

func formatInt(n int) string {
	return strconv.Itoa(n)
}

// fixedWidth reserves a minimum width without adding height. Used to keep
// centered cards a comfortable width while still sized to their content.
func fixedWidth(w float32) fyne.CanvasObject {
	r := canvas.NewRectangle(color.Transparent)
	r.SetMinSize(fyne.NewSize(w, 0))
	return r
}

// tall ensures a control is at least 44px high.
func tall(o fyne.CanvasObject) fyne.CanvasObject {
	return minHeight(o, 44)
}

func minHeight(o fyne.CanvasObject, height float32) fyne.CanvasObject {
	r := canvas.NewRectangle(color.Transparent)
	r.SetMinSize(fyne.NewSize(0, height))
	return container.NewStack(r, o)
}

// fieldLabel is the small caption shown above a form field.
func fieldLabel(text string) fyne.CanvasObject {
	l := widget.NewLabel(text)
	l.Importance = widget.MediumImportance
	l.SizeName = theme.SizeNameCaptionText
	return l
}

// fieldWithError stacks a label, a field and an error label (hidden when empty).
func fieldWithError(label string, field fyne.CanvasObject, errLabel *widget.Label) fyne.CanvasObject {
	if errLabel == nil {
		errLabel = widget.NewLabel("")
		errLabel.Importance = widget.DangerImportance
		errLabel.Hide()
	}
	return container.NewVBox(fieldLabel(label), field, errLabel)
}

// emptyState shows a title, a short explanation and optional actions.
func emptyState(titleText, detail string, actions ...fyne.CanvasObject) fyne.CanvasObject {
	t := widget.NewLabelWithStyle(titleText, fyne.TextAlignCenter, fyne.TextStyle{Bold: true})
	t.SizeName = theme.SizeNameSubHeadingText
	d := widget.NewLabel(detail)
	d.Alignment = fyne.TextAlignCenter
	d.Wrapping = fyne.TextWrapWord
	d.Importance = widget.MediumImportance
	box := container.NewVBox(t, d)
	if len(actions) > 0 {
		box.Add(container.NewCenter(container.NewHBox(actions...)))
	}
	return container.NewCenter(box)
}

func fullWidthEmptyState(titleText, detail string, actions ...fyne.CanvasObject) fyne.CanvasObject {
	t := widget.NewLabelWithStyle(titleText, fyne.TextAlignCenter, fyne.TextStyle{Bold: true})
	t.SizeName = theme.SizeNameText
	d := widget.NewLabel(detail)
	d.Alignment = fyne.TextAlignCenter
	d.Wrapping = fyne.TextWrapWord
	d.SizeName = theme.SizeNameCaptionText
	d.Importance = widget.MediumImportance
	objects := []fyne.CanvasObject{layout.NewSpacer(), t, d}
	if len(actions) > 0 {
		objects = append(objects, container.NewCenter(container.NewHBox(actions...)))
	}
	objects = append(objects, layout.NewSpacer())
	return container.NewVBox(objects...)
}

type verticalGapLayout struct{ gap float32 }

func (l verticalGapLayout) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	gap := l.gap
	if gap < 0 {
		gap = 0
	}
	y := float32(0)
	visible := 0
	for _, o := range objects {
		if !o.Visible() {
			continue
		}
		if visible > 0 {
			y += gap
		}
		height := o.MinSize().Height
		o.Move(fyne.NewPos(0, y))
		o.Resize(fyne.NewSize(size.Width, height))
		y += height
		visible++
	}
}

func (l verticalGapLayout) MinSize(objects []fyne.CanvasObject) fyne.Size {
	gap := l.gap
	if gap < 0 {
		gap = 0
	}
	var minW, minH float32
	visible := 0
	for _, o := range objects {
		if !o.Visible() {
			continue
		}
		size := o.MinSize()
		if size.Width > minW {
			minW = size.Width
		}
		minH += size.Height
		visible++
	}
	if visible > 1 {
		minH += gap * float32(visible-1)
	}
	return fyne.NewSize(minW, minH)
}

// weightedLayout shares horizontal space by weight.
type weightedLayout struct {
	weights []float32
	gap     float32
}

func (w weightedLayout) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	if len(objects) == 0 {
		return
	}
	n := len(objects)
	weights := w.weights
	if len(weights) != n {
		weights = make([]float32, n)
		for i := range weights {
			weights[i] = 1
		}
	}
	var total float32
	for _, wt := range weights {
		if wt < 0 {
			wt = 0
		}
		total += wt
	}
	if total <= 0 {
		total = float32(n)
		for i := range weights {
			weights[i] = 1
		}
	}
	gap := w.gap
	if gap < 0 {
		gap = 0
	}
	if n > 1 && gap*float32(n-1) > size.Width {
		gap = size.Width / float32(n-1)
	}
	availableWidth := size.Width - gap*float32(n-1)
	x := float32(0)
	for i, o := range objects {
		wt := weights[i]
		if wt < 0 {
			wt = 0
		}
		if i > 0 {
			x += gap
		}
		w := availableWidth * wt / total
		o.Move(fyne.NewPos(x, 0))
		o.Resize(fyne.NewSize(w, size.Height))
		x += w
	}
}

func (w weightedLayout) MinSize(objects []fyne.CanvasObject) fyne.Size {
	var h float32
	var minW float32
	for _, o := range objects {
		ms := o.MinSize()
		if ms.Height > h {
			h = ms.Height
		}
		minW += ms.Width
	}
	gap := w.gap
	if gap < 0 {
		gap = 0
	}
	if len(objects) > 1 {
		minW += gap * float32(len(objects)-1)
	}
	return fyne.NewSize(minW, h)
}
