package ui

import (
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/theme"
)

// appTheme keeps the user's theme but makes placeholder text easier to read.
type appTheme struct {
	fyne.Theme
}

func (t appTheme) Color(name fyne.ThemeColorName, variant fyne.ThemeVariant) color.Color {
	switch name {
	case theme.ColorNamePlaceHolder:
		if variant == theme.VariantDark {
			return color.NRGBA{R: 0xaa, G: 0xaa, B: 0xaa, A: 0xff}
		}
		return color.NRGBA{R: 0x4f, G: 0x4f, B: 0x4f, A: 0xff}
	case theme.ColorNameInputBorder:
		// A stronger border keeps search boxes and checkboxes visible instead
		// of looking disabled on a light background.
		if variant == theme.VariantDark {
			return color.NRGBA{R: 0xa0, G: 0xa0, B: 0xa0, A: 0xff}
		}
		return color.NRGBA{R: 0x66, G: 0x66, B: 0x66, A: 0xff}
	}
	return t.Theme.Color(name, variant)
}

func installTheme(a fyne.App) {
	base := a.Settings().Theme()
	if base == nil {
		base = theme.DefaultTheme()
	}
	a.Settings().SetTheme(appTheme{Theme: base})
}
