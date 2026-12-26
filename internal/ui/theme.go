package ui

import (
	"embed"
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/theme"
)

//go:embed assets/fonts/*.ttf
var fontFS embed.FS

// Custom theme size name for the 28pt key figures used on the dashboard.
const SizeNameKeyFigure fyne.ThemeSizeName = "keyFigure"

// Spacing scale (4, 8, 12, 16, 24, 32) and the shared corner radius.
const (
	spaceXS  float32 = 4
	spaceS   float32 = 8
	spaceM   float32 = 12
	spaceL   float32 = 16
	spaceXL  float32 = 24
	spaceXXL float32 = 32
	radiusM  float32 = 8
	// Sidebar width, fixed so every item fits at 1080p.
	sidebarWidth float32 = 220
)

var (
	colorBgPage        = color.NRGBA{R: 0xF4, G: 0xF7, B: 0xF6, A: 0xFF}
	colorSurface       = color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0xFF}
	colorBorder        = color.NRGBA{R: 0xDC, G: 0xE5, B: 0xE2, A: 0xFF}
	colorText          = color.NRGBA{R: 0x17, G: 0x21, B: 0x1E, A: 0xFF}
	colorMuted         = color.NRGBA{R: 0x55, G: 0x64, B: 0x5F, A: 0xFF}
	colorPrimary       = color.NRGBA{R: 0x0F, G: 0x6B, B: 0x55, A: 0xFF}
	colorPrimaryTint   = color.NRGBA{R: 0xE3, G: 0xF1, B: 0xEC, A: 0xFF}
	colorDanger        = color.NRGBA{R: 0xB4, G: 0x23, B: 0x18, A: 0xFF}
	colorWarning       = color.NRGBA{R: 0x9A, G: 0x5B, B: 0x00, A: 0xFF}
)

var (
	fontRegular     = fyne.NewStaticResource("IBMPlexSans-Regular.ttf", mustReadFont("assets/fonts/IBMPlexSans-Regular.ttf"))
	fontItalic      = fyne.NewStaticResource("IBMPlexSans-Italic.ttf", mustReadFont("assets/fonts/IBMPlexSans-Italic.ttf"))
	fontBold        = fyne.NewStaticResource("IBMPlexSans-Bold.ttf", mustReadFont("assets/fonts/IBMPlexSans-Bold.ttf"))
	fontBoldItalic  = fyne.NewStaticResource("IBMPlexSans-BoldItalic.ttf", mustReadFont("assets/fonts/IBMPlexSans-BoldItalic.ttf"))
)

func mustReadFont(path string) []byte {
	b, err := fontFS.ReadFile(path)
	if err != nil {
		panic(err)
	}
	return b
}

type pharmacyTheme struct {
	base fyne.Theme
}

func newPharmacyTheme() fyne.Theme {
	return &pharmacyTheme{base: theme.DefaultTheme()}
}

func installTheme(a fyne.App) {
	a.Settings().SetTheme(newPharmacyTheme())
}

func (t *pharmacyTheme) Color(name fyne.ThemeColorName, _ fyne.ThemeVariant) color.Color {
	switch name {
	case theme.ColorNameBackground:
		return colorSurface
	case theme.ColorNameButton:
		return colorSurface
	case theme.ColorNameForeground:
		return colorText
	case theme.ColorNamePlaceHolder:
		return colorMuted
	case theme.ColorNameDisabled:
		return colorMuted
	case theme.ColorNamePrimary, theme.ColorNameHyperlink:
		return colorPrimary
	case theme.ColorNameError:
		return colorDanger
	case theme.ColorNameWarning:
		return colorWarning
	case theme.ColorNameSuccess:
		return colorPrimary
	case theme.ColorNameInputBorder, theme.ColorNameSeparator, theme.ColorNameInnerWindowBorder,
		theme.ColorNameInnerWindowBorderInactive, theme.ColorNameScrollBar:
		return colorBorder
	case theme.ColorNameHover, theme.ColorNameSelection:
		return colorPrimaryTint
	case theme.ColorNameFocus:
		return colorPrimary
	case theme.ColorNameForegroundOnError, theme.ColorNameForegroundOnWarning, theme.ColorNameForegroundOnPrimary:
		return colorSurface
	case theme.ColorNameShadow:
		return color.NRGBA{R: 0x00, G: 0x00, B: 0x00, A: 0x14}
	}
	return t.base.Color(name, theme.VariantLight)
}

func (t *pharmacyTheme) Font(style fyne.TextStyle) fyne.Resource {
	if style.Monospace {
		return t.base.Font(style)
	}
	if style.Symbol {
		return t.base.Font(style)
	}
	if style.Bold {
		if style.Italic {
			return fontBoldItalic
		}
		return fontBold
	}
	if style.Italic {
		return fontItalic
	}
	return fontRegular
}

func (t *pharmacyTheme) Icon(name fyne.ThemeIconName) fyne.Resource {
	return t.base.Icon(name)
}

func (t *pharmacyTheme) Size(name fyne.ThemeSizeName) float32 {
	switch name {
	case theme.SizeNameText:
		return 14
	case theme.SizeNameHeadingText:
		return 24
	case theme.SizeNameSubHeadingText:
		return 18
	case theme.SizeNameCaptionText:
		return 12
	case SizeNameKeyFigure:
		return 28
	case theme.SizeNamePadding:
		return 8
	case theme.SizeNameInnerPadding:
		return 4
	case theme.SizeNameInputRadius, theme.SizeNameButtonRadius, theme.SizeNameCardRadius,
		theme.SizeNameDialogRadius, theme.SizeNamePopupRadius, theme.SizeNameMenuRadius,
		theme.SizeNameSelectionRadius:
		return 8
	case theme.SizeNameInputBorder:
		return 1
	}
	return t.base.Size(name)
}

// BgPage returns the page background colour for use by the shell.
func BgPage() color.Color { return colorBgPage }

// PrimaryTint returns the primary tint colour for active states.
func PrimaryTint() color.Color { return colorPrimaryTint }

// PrimaryColor returns the primary brand colour.
func PrimaryColor() color.Color { return colorPrimary }

// BorderColor returns the soft border colour for cards and dividers.
func BorderColor() color.Color { return colorBorder }

// SurfaceColor returns the card surface colour.
func SurfaceColor() color.Color { return colorSurface }

// MutedColor returns the muted text colour for captions.
func MutedColor() color.Color { return colorMuted }

// DangerColor returns the danger colour for error states.
func DangerColor() color.Color { return colorDanger }

// WarningColor returns the warning colour for attention states.
func WarningColor() color.Color { return colorWarning }
