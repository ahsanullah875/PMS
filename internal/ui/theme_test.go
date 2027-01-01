package ui

import (
	"image/color"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/theme"
)

func TestPharmacyThemeTokensAndEmbeddedFont(t *testing.T) {
	th := newPharmacyTheme()
	got := color.NRGBAModel.Convert(th.Color(theme.ColorNameInputBorder, theme.VariantLight)).(color.NRGBA)
	want := color.NRGBAModel.Convert(InputBorderColor()).(color.NRGBA)
	if got != want {
		t.Fatalf("input border color = %#v, want %#v", got, want)
	}

	font := th.Font(fyne.TextStyle{})
	if font == nil || len(font.Content()) == 0 {
		t.Fatal("regular IBM Plex Sans font is not embedded")
	}

	for sizeName, want := range map[fyne.ThemeSizeName]float32{
		SizeNameLargeFigure:          40,
		SizeNameKeyFigure:            26,
		theme.SizeNameHeadingText:    24,
		theme.SizeNameSubHeadingText: 16,
		theme.SizeNameText:           14,
		theme.SizeNameCaptionText:    12,
	} {
		if got := th.Size(sizeName); got != want {
			t.Errorf("theme size %q = %v, want %v", sizeName, got, want)
		}
	}
}
