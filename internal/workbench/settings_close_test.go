package workbench

import (
	"testing"

	"github.com/vivaui/viva/gfx"
	"motty/internal/i18n"
)

// The settings page has its own way out: the close button in its title row and
// the sidebar's Settings row both put the page the user came from back in front.
func TestSettingsClosesFromItsOwnButtonAndReturnsToPreviousPage(t *testing.T) {
	state := newTestState(t, testOptions(t))
	state.setLanguage(i18n.Chinese)
	size := gfx.Size{Width: 1200, Height: 800}
	paint := func() *gfx.Canvas {
		canvas := &gfx.Canvas{}
		state.Paint(canvas, size)
		return canvas
	}

	state.Click(hitNotes)
	if state.activeSection != sectionNotes {
		t.Fatalf("the notes page did not open: section=%d", state.activeSection)
	}
	canvas := paint()
	state.Click(hitSettings)
	if state.activeSection != sectionSettings {
		t.Fatalf("the settings row did not open settings: section=%d", state.activeSection)
	}
	canvas = paint()
	if _, ok := hitByID(canvas, hitSettingsClose); !ok {
		t.Fatal("the settings page paints no close button")
	}
	state.Click(hitSettingsClose)
	if state.activeSection != sectionNotes {
		t.Fatalf("closing settings landed on section %d, want notes %d", state.activeSection, sectionNotes)
	}

	// The Settings row itself toggles: one press opens, the next closes.
	canvas = paint()
	state.Click(hitSettings)
	if state.activeSection != sectionSettings {
		t.Fatalf("the Settings row did not reopen settings: section=%d", state.activeSection)
	}
	canvas = paint()
	state.Click(hitSettings)
	if state.activeSection != sectionNotes {
		t.Fatalf("the second press did not close settings: section=%d", state.activeSection)
	}
}
