package icons

import "github.com/vivaui/viva/gfx"

// PanelTop is a rounded window with its top band drawn in, the layout switch's
// glyph for the horizontal menu bar.
var PanelTop = gfx.Icon{
	ViewBox: 24.0,
	Stroke:  2.0,
	Cap:     gfx.CapRound,
	Join:    gfx.JoinRound,
	Commands: []gfx.PathCommand{
		gfx.MoveTo(3.0, 3.0), gfx.LineTo(21.0, 3.0),
		gfx.LineTo(21.0, 21.0), gfx.LineTo(3.0, 21.0),
		gfx.LineTo(3.0, 3.0),
		gfx.MoveTo(3.0, 9.0), gfx.LineTo(21.0, 9.0),
	},
}
