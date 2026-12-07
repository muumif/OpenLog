package desktop

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// Start screens (the log chooser, the server window) set their sections
// apart, unlike the dense logging screen: PanelGap around each panel
// (so twice that between two), panelPad inside it.
const (
	PanelGap = 8
	panelPad = 12
)

// Panel is a titled section of a start screen: a raised, bordered
// background (the menu background, a separator-coloured outline) with a
// margin around it. widget.Card draws in the window's own background
// colour, so cards side by side run together.
func Panel(title, subtitle string, content fyne.CanvasObject) fyne.CanvasObject {
	bg := canvas.NewRectangle(theme.Color(theme.ColorNameMenuBackground))
	bg.StrokeColor = theme.Color(theme.ColorNameSeparator)
	bg.StrokeWidth = 1
	bg.CornerRadius = 2 * theme.InputRadiusSize()
	head := widget.NewLabelWithStyle(title, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	head.SizeName = theme.SizeNameSubHeadingText
	top := container.NewVBox(head)
	if subtitle != "" {
		sub := widget.NewLabel(subtitle)
		sub.Importance = widget.LowImportance
		sub.Truncation = fyne.TextTruncateEllipsis
		top.Add(sub)
	}
	inner := container.New(layout.NewCustomPaddedLayout(panelPad, panelPad, panelPad, panelPad),
		container.NewBorder(top, nil, nil, nil, content))
	return container.New(layout.NewCustomPaddedLayout(PanelGap, PanelGap, PanelGap, PanelGap), container.NewStack(bg, inner))
}
