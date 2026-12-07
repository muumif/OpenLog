package desktop

import (
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/theme"
)

// openLogTheme is OpenLog's dark theme: Fyne's dark theme with slate
// instead of near-black backgrounds, brighter text, visible input boxes
// and borders, and accent colours (sky blue for headers, focus and the
// active window frame; green, amber and coral for multipliers, status
// and dupes), so a busy logging screen stays readable. It is always dark.
type openLogTheme struct{ fyne.Theme }

func newTheme() fyne.Theme { return &openLogTheme{theme.DefaultTheme()} }

func rgb(r, g, b uint8) color.Color     { return color.NRGBA{r, g, b, 0xff} }
func rgba(r, g, b, a uint8) color.Color { return color.NRGBA{r, g, b, a} }

var palette = map[fyne.ThemeColorName]color.Color{
	theme.ColorNameBackground:                rgb(0x1b, 0x21, 0x2b),
	theme.ColorNameOverlayBackground:         rgb(0x24, 0x2c, 0x38),
	theme.ColorNameMenuBackground:            rgb(0x24, 0x2c, 0x38),
	theme.ColorNameHeaderBackground:          rgb(0x22, 0x2a, 0x36),
	theme.ColorNameForeground:                rgb(0xec, 0xf0, 0xf6),
	theme.ColorNameDisabled:                  rgb(0x95, 0xa1, 0xb3),
	theme.ColorNamePlaceHolder:               rgb(0x95, 0xa1, 0xb3),
	theme.ColorNameInputBackground:           rgb(0x2a, 0x33, 0x41),
	theme.ColorNameInputBorder:               rgb(0x4b, 0x58, 0x6c),
	theme.ColorNameButton:                    rgb(0x2e, 0x38, 0x47),
	theme.ColorNameDisabledButton:            rgb(0x26, 0x2e, 0x3a),
	theme.ColorNameHover:                     rgba(0x5a, 0xb4, 0xff, 0x26),
	theme.ColorNamePressed:                   rgba(0x5a, 0xb4, 0xff, 0x40),
	theme.ColorNameSelection:                 rgba(0x3d, 0x8b, 0xfd, 0x60),
	theme.ColorNameSeparator:                 rgb(0x3a, 0x45, 0x55),
	theme.ColorNameScrollBar:                 rgba(0x9f, 0xb3, 0xc8, 0x99),
	theme.ColorNamePrimary:                   rgb(0x4d, 0xa8, 0xff), // sky blue
	theme.ColorNameHyperlink:                 rgb(0x4d, 0xa8, 0xff),
	theme.ColorNameFocus:                     rgba(0x4d, 0xa8, 0xff, 0xa0),
	theme.ColorNameForegroundOnPrimary:       rgb(0x0b, 0x14, 0x22),
	theme.ColorNameSuccess:                   rgb(0x5c, 0xe0, 0x7a), // new multipliers
	theme.ColorNameWarning:                   rgb(0xff, 0xb8, 0x4d), // status messages
	theme.ColorNameError:                     rgb(0xff, 0x6b, 0x6b), // dupes
	theme.ColorNameInnerWindowBorder:         rgb(0x2b, 0x5c, 0x96), // active window frame
	theme.ColorNameInnerWindowBorderInactive: rgb(0x2e, 0x37, 0x46),
}

func (t *openLogTheme) Color(n fyne.ThemeColorName, _ fyne.ThemeVariant) color.Color {
	if c, ok := palette[n]; ok {
		return c
	}
	return t.Theme.Color(n, theme.VariantDark)
}

func (t *openLogTheme) Size(n fyne.ThemeSizeName) float32 {
	if n == theme.SizeNameText {
		return 15 // one point up from Fyne's 14
	}
	return t.Theme.Size(n)
}

// Theme is OpenLog's look, for the other desktop windows (the network
// server's).
func Theme() fyne.Theme { return newTheme() }
