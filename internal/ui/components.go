package ui

import (
	"image/color"
	"strconv"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// surfaceCard wraps content in a flat card: white surface, soft border,
// 8px corners and 16px padding. All values come from the design tokens.
func surfaceCard(content fyne.CanvasObject) fyne.CanvasObject {
	bg := canvas.NewRectangle(SurfaceColor())
	bg.CornerRadius = radiusM
	bg.StrokeColor = BorderColor()
	bg.StrokeWidth = 1
	return container.NewStack(bg, container.NewPadded(content))
}

// pageHeader builds a consistent page header: title on the left, actions on the right.
func pageHeader(titleText string, actions ...fyne.CanvasObject) fyne.CanvasObject {
	parts := []fyne.CanvasObject{title(titleText), spacer()}
	parts = append(parts, actions...)
	return container.NewHBox(parts...)
}

// statCard builds a dashboard stat card. When large is true the value uses the
// 28pt key-figure size.
func (u *UI) statCard(titleText, value string, imp widget.Importance, large bool) fyne.CanvasObject {
	t := widget.NewLabel(titleText)
	t.TextStyle = fyne.TextStyle{Bold: true}
	t.Importance = widget.MediumImportance
	t.Wrapping = fyne.TextWrapWord
	v := widget.NewLabel(value)
	v.TextStyle = fyne.TextStyle{Bold: true}
	v.Importance = imp
	v.Wrapping = fyne.TextWrapWord
	if large {
		v.SizeName = SizeNameKeyFigure
	} else {
		v.SizeName = theme.SizeNameSubHeadingText
	}
	return surfaceCard(container.NewVBox(t, v))
}

// sectionLabel renders a small muted section caption.
func sectionLabel(text string) fyne.CanvasObject {
	l := widget.NewLabelWithStyle(text, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	l.Importance = widget.MediumImportance
	l.SizeName = theme.SizeNameSubHeadingText
	return l
}

// attentionRow builds one row in the "Needs attention" list. Colour and icon
// appear only when count is above zero; otherwise the row stays quiet and grey.
func attentionRow(icon fyne.Resource, label string, count int, onTap func()) fyne.CanvasObject {
	text := label + ": " + formatInt(count)
	if count > 0 {
		text = label + ": " + formatInt(count)
	}
	l := widget.NewLabel(text)
	if count > 0 {
		l.Importance = widget.WarningImportance
		l.TextStyle = fyne.TextStyle{Bold: true}
	} else {
		l.Importance = widget.MediumImportance
	}
	var row fyne.CanvasObject
	if count > 0 && icon != nil {
		row = container.NewHBox(widget.NewIcon(icon), l, spacer())
	} else {
		row = container.NewHBox(l, spacer())
	}
	if onTap != nil {
		return newClickCard(row, onTap)
	}
	return row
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

// fieldLabel is the small bold caption shown above a form field.
func fieldLabel(text string) fyne.CanvasObject {
	l := widget.NewLabelWithStyle(text, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	l.SizeName = theme.SizeNameCaptionText
	return l
}

var _ = color.Transparent
