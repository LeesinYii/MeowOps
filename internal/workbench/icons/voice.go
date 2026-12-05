package icons

import "github.com/vivaui/viva/gfx"

// Voice is a microphone. The generated set has no microphone because the window
// never had one, and a voice search needs a mark that reads as "speak now"
// rather than as another search.
var Voice = gfx.Icon{
	ViewBox: 24.0,
	Stroke:  2.0,
	Cap:     gfx.CapRound,
	Join:    gfx.JoinRound,
	Commands: []gfx.PathCommand{
		// The capsule: a rounded bar, two and a half times taller than wide.
		gfx.MoveTo(9.0, 5.0),
		gfx.CubicTo(9.0, 3.34315, 10.3431, 2.0, 12.0, 2.0),
		gfx.CubicTo(13.6569, 2.0, 15.0, 3.34315, 15.0, 5.0),
		gfx.LineTo(15.0, 11.0),
		gfx.CubicTo(15.0, 12.6569, 13.6569, 14.0, 12.0, 14.0),
		gfx.CubicTo(10.3431, 14.0, 9.0, 12.6569, 9.0, 11.0),
		gfx.ClosePath(),
		// The cradle around it.
		gfx.MoveTo(19.0, 10.0),
		gfx.LineTo(19.0, 11.0),
		gfx.CubicTo(19.0, 14.866, 15.866, 18.0, 12.0, 18.0),
		gfx.CubicTo(8.13401, 18.0, 5.0, 14.866, 5.0, 11.0),
		gfx.LineTo(5.0, 10.0),
		// The stand.
		gfx.MoveTo(12.0, 18.0),
		gfx.LineTo(12.0, 22.0),
	},
}
