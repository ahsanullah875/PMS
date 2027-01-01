package ui

import (
	"embed"
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/theme"
)

//go:embed assets/fonts/*.ttf
var fontFS embed.FS

// Custom theme size names.
const (
	SizeNameLargeFigure fyne.ThemeSizeName = "largeFigure" // 40pt revenue and sale total
	SizeNameKeyFigure   fyne.ThemeSizeName = "keyFigure"   // 26pt other key figures
)

// Spacing scale and corner radii.
const (
	spaceXS  float32 = 4
	spaceS   float32 = 8
	spaceM   float32 = 12
	spaceL   float32 = 16
	spaceXL  float32 = 24
	spaceXXL float32 = 24
	radiusS  float32 = 8  // controls
	radiusL  float32 = 12 // panels
	radiusM  float32 = 8
)

// Sidebar width.
const sidebarWidth float32 = 232

var (
	colorBgPage        = color.NRGBA{R: 0xF3, G: 0xF6, B: 0xF5, A: 0xFF}
	colorSurface       = color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0xFF}
	colorBorder        = color.NRGBA{R: 0xDC, G: 0xE5, B: 0xE2, A: 0xFF}
	colorInputBorder   = color.NRGBA{R: 0x7A, G: 0x94, B: 0x8B, A: 0xFF}
	colorText          = color.NRGBA{R: 0x14, G: 0x21, B: 0x1D, A: 0xFF}
	colorMuted         = color.NRGBA{R: 0x55, G: 0x64, B: 0x5F, A: 0xFF}
	colorPrimary       = color.NRGBA{R: 0x0F, G: 0x6B, B: 0x55, A: 0xFF}
	colorPrimaryTint   = color.NRGBA{R: 0xE3, G: 0xF1, B: 0xEC, A: 0xFF}
	colorSidebar       = color.NRGBA{R: 0x0E, G: 0x3B, B: 0x30, A: 0xFF}
	colorSidebarActive = color.NRGBA{R: 0x1D, G: 0x5A, B: 0x4A, A: 0xFF}
	colorSidebarText   = color.NRGBA{R: 0xD5, G: 0xE8, B: 0xE1, A: 0xFF}
	colorSidebarLabel  = color.NRGBA{R: 0x93, G: 0xBF, B: 0xB0, A: 0xFF}
	colorNewSaleBg     = color.NRGBA{R: 0xA7, G: 0xF0, B: 0xD1, A: 0xFF}
	colorNewSaleText   = color.NRGBA{R: 0x08, G: 0x29, B: 0x1F, A: 0xFF}
	colorSuccessBg     = color.NRGBA{R: 0xE3, G: 0xF1, B: 0xEC, A: 0xFF}
	colorSuccessText   = color.NRGBA{R: 0x0B, G: 0x54, B: 0x43, A: 0xFF}
	colorWarningBg     = color.NRGBA{R: 0xFF, G: 0xF1, B: 0xDC, A: 0xFF}
	colorWarningText   = color.NRGBA{R: 0x7A, G: 0x3F, B: 0x00, A: 0xFF}
	colorDangerBg      = color.NRGBA{R: 0xFD, G: 0xE8, B: 0xE6, A: 0xFF}
	colorDangerText    = color.NRGBA{R: 0x8F, G: 0x1C, B: 0x13, A: 0xFF}
	colorChartBar      = color.NRGBA{R: 0xA9, G: 0xCF, B: 0xC2, A: 0xFF}
	colorChartToday    = color.NRGBA{R: 0x0F, G: 0x6B, B: 0x55, A: 0xFF}
)

var (
	fontRegular    = fyne.NewStaticResource("IBMPlexSans-Regular.ttf", mustReadFont("assets/fonts/IBMPlexSans-Regular.ttf"))
	fontItalic     = fyne.NewStaticResource("IBMPlexSans-Italic.ttf", mustReadFont("assets/fonts/IBMPlexSans-Italic.ttf"))
	fontBold       = fyne.NewStaticResource("IBMPlexSans-Bold.ttf", mustReadFont("assets/fonts/IBMPlexSans-Bold.ttf"))
	fontBoldItalic = fyne.NewStaticResource("IBMPlexSans-BoldItalic.ttf", mustReadFont("assets/fonts/IBMPlexSans-BoldItalic.ttf"))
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
		return colorBgPage
	case theme.ColorNameButton:
		return colorSurface
	case theme.ColorNameDisabledButton:
		return colorBorder
	case theme.ColorNameForeground:
		return colorText
	case theme.ColorNamePlaceHolder:
		return colorMuted
	case theme.ColorNameDisabled:
		return colorMuted
	case theme.ColorNamePrimary, theme.ColorNameHyperlink:
		return colorPrimary
	case theme.ColorNameError:
		return colorDangerText
	case theme.ColorNameWarning:
		return colorWarningText
	case theme.ColorNameSuccess:
		return colorSuccessText
	case theme.ColorNameForegroundOnError, theme.ColorNameForegroundOnWarning,
		theme.ColorNameForegroundOnSuccess, theme.ColorNameForegroundOnPrimary:
		return colorSurface
	case theme.ColorNameInputBorder:
		return colorInputBorder
	case theme.ColorNameSeparator, theme.ColorNameInnerWindowBorder,
		theme.ColorNameInnerWindowBorderInactive, theme.ColorNameScrollBar:
		return colorBorder
	case theme.ColorNameInputBackground:
		return colorSurface
	case theme.ColorNameHover, theme.ColorNameSelection:
		return colorPrimaryTint
	case theme.ColorNameFocus:
		return colorPrimary
	case theme.ColorNameMenuBackground, theme.ColorNameOverlayBackground,
		theme.ColorNameHeaderBackground:
		return colorSurface
	case theme.ColorNameShadow:
		return color.Transparent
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
	case SizeNameLargeFigure:
		return 40
	case SizeNameKeyFigure:
		return 26
	case theme.SizeNameHeadingText:
		return 24
	case theme.SizeNameSubHeadingText:
		return 16
	case theme.SizeNameText:
		return 14
	case theme.SizeNameCaptionText:
		return 12
	case theme.SizeNamePadding:
		return 8
	case theme.SizeNameInnerPadding:
		return 4
	case theme.SizeNameInputRadius, theme.SizeNameButtonRadius, theme.SizeNameSelectionRadius,
		theme.SizeNamePopupRadius, theme.SizeNameMenuRadius, theme.SizeNameDialogRadius:
		return radiusS
	case theme.SizeNameCardRadius:
		return radiusL
	case theme.SizeNameInputBorder:
		return 1
	}
	return t.base.Size(name)
}

// Color helpers.
func BgPage() color.Color             { return colorBgPage }
func SurfaceColor() color.Color       { return colorSurface }
func BorderColor() color.Color        { return colorBorder }
func InputBorderColor() color.Color   { return colorInputBorder }
func MutedColor() color.Color         { return colorMuted }
func PrimaryColor() color.Color       { return colorPrimary }
func PrimaryTint() color.Color        { return colorPrimaryTint }
func SidebarColor() color.Color       { return colorSidebar }
func SidebarActiveColor() color.Color { return colorSidebarActive }
func SidebarTextColor() color.Color   { return colorSidebarText }
func SidebarLabelColor() color.Color  { return colorSidebarLabel }
func NewSaleBgColor() color.Color     { return colorNewSaleBg }
func NewSaleTextColor() color.Color   { return colorNewSaleText }
func SuccessBgColor() color.Color     { return colorSuccessBg }
func SuccessTextColor() color.Color   { return colorSuccessText }
func WarningBgColor() color.Color     { return colorWarningBg }
func WarningTextColor() color.Color   { return colorWarningText }
func DangerBgColor() color.Color      { return colorDangerBg }
func DangerTextColor() color.Color    { return colorDangerText }
func ChartBarColor() color.Color      { return colorChartBar }
func ChartTodayColor() color.Color    { return colorChartToday }

// newSidebarTheme is a dark theme for the sidebar subtree.
func newSidebarTheme() fyne.Theme { return &sidebarTheme{base: newPharmacyTheme()} }

// newNewSaleTheme colors a single HighImportance button in the sidebar style.
func newNewSaleTheme() fyne.Theme { return &newSaleTheme{base: newPharmacyTheme()} }

type newSaleTheme struct{ base fyne.Theme }

func (t *newSaleTheme) Color(name fyne.ThemeColorName, v fyne.ThemeVariant) color.Color {
	switch name {
	case theme.ColorNamePrimary, theme.ColorNameButton:
		return colorNewSaleBg
	case theme.ColorNameForegroundOnPrimary:
		return colorNewSaleText
	}
	return t.base.Color(name, v)
}
func (t *newSaleTheme) Font(style fyne.TextStyle) fyne.Resource    { return t.base.Font(style) }
func (t *newSaleTheme) Icon(name fyne.ThemeIconName) fyne.Resource { return t.base.Icon(name) }
func (t *newSaleTheme) Size(name fyne.ThemeSizeName) float32       { return t.base.Size(name) }

type sidebarTheme struct{ base fyne.Theme }

func (t *sidebarTheme) Color(name fyne.ThemeColorName, v fyne.ThemeVariant) color.Color {
	switch name {
	case theme.ColorNameBackground, theme.ColorNameButton, theme.ColorNameMenuBackground,
		theme.ColorNameOverlayBackground, theme.ColorNameHeaderBackground:
		return colorSidebar
	case theme.ColorNameForeground:
		return colorSidebarText
	case theme.ColorNamePlaceHolder, theme.ColorNameDisabled:
		return colorSidebarLabel
	case theme.ColorNamePrimary, theme.ColorNameHyperlink:
		return colorSidebarText
	case theme.ColorNameHover, theme.ColorNameSelection:
		return colorSidebarActive
	case theme.ColorNameFocus:
		return colorSidebarText
	case theme.ColorNameInputBorder, theme.ColorNameSeparator, theme.ColorNameInnerWindowBorder,
		theme.ColorNameInnerWindowBorderInactive, theme.ColorNameScrollBar:
		return colorSidebarLabel
	case theme.ColorNameForegroundOnPrimary:
		return colorSidebar
	}
	return t.base.Color(name, v)
}
func (t *sidebarTheme) Font(style fyne.TextStyle) fyne.Resource    { return t.base.Font(style) }
func (t *sidebarTheme) Icon(name fyne.ThemeIconName) fyne.Resource { return t.base.Icon(name) }
func (t *sidebarTheme) Size(name fyne.ThemeSizeName) float32       { return t.base.Size(name) }
