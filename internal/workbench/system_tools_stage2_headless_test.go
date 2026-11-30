//go:build windows

package workbench

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/headless"
	"motty/internal/i18n"
	"motty/internal/systemtools"
)

// TestSystemToolsSecondStageScreenshots renders the Services, Startup and
// History pages against the real machine. It is opt-in because the history
// page needs one sampler tick before it has a line to draw.
func TestSystemToolsSecondStageScreenshots(t *testing.T) {
	dir := os.Getenv("MOTTY_STAGE2_SCREENSHOTS")
	if dir == "" {
		t.Skip("set MOTTY_STAGE2_SCREENSHOTS to render the second-stage pages")
	}
	_, options := newWorld(t)
	state := newTestState(t, options)
	state.setLanguage(i18n.Chinese)
	state.Click(hitSystemTools)

	view, err := headless.Open(app.Config{Title: "System tools", Width: 1280, Height: 820, Tree: Tree(), Paint: state.Paint, OnResize: state.Resize, OnPointer: state.Pointer, OnKey: state.Key}, nil, headless.Options{Scale: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer view.Close()

	services, err := systemtools.Services()
	if err != nil {
		t.Fatal(err)
	}
	state.applySystemToolsSnapshot(systemToolsSnapshot{kind: systemToolServices, at: time.Now(), services: services})
	state.Click(hitSystemToolsTabServices)
	if err := view.Frame(); err != nil {
		t.Fatal(err)
	}
	if err := view.Screenshot(filepath.Join(dir, "system-tools-services.png")); err != nil {
		t.Fatal(err)
	}
	state.Click(hitSystemToolsServiceRow.At(0))
	if err := view.Frame(); err != nil {
		t.Fatal(err)
	}
	if err := view.Screenshot(filepath.Join(dir, "system-tools-services-detail.png")); err != nil {
		t.Fatal(err)
	}
	state.systemTools.serviceActionErr = state.messages.SystemToolsActionFailed + ": " + state.messages.SystemToolsAdminRequired
	if err := view.Frame(); err != nil {
		t.Fatal(err)
	}
	if err := view.Screenshot(filepath.Join(dir, "system-tools-services-error.png")); err != nil {
		t.Fatal(err)
	}

	startup, err := systemtools.StartupItems()
	if err != nil {
		t.Fatal(err)
	}
	state.applySystemToolsSnapshot(systemToolsSnapshot{kind: systemToolStartup, at: time.Now(), startup: startup})
	state.Click(hitSystemToolsTabStartup)
	if err := view.Frame(); err != nil {
		t.Fatal(err)
	}
	if err := view.Screenshot(filepath.Join(dir, "system-tools-startup.png")); err != nil {
		t.Fatal(err)
	}
	state.Click(hitSystemToolsStartupRow.At(0))
	if err := view.Frame(); err != nil {
		t.Fatal(err)
	}
	if err := view.Screenshot(filepath.Join(dir, "system-tools-startup-detail.png")); err != nil {
		t.Fatal(err)
	}
	state.systemTools.startupActionErr = state.messages.SystemToolsActionFailed + ": " + state.messages.SystemToolsAdminRequired
	if err := view.Frame(); err != nil {
		t.Fatal(err)
	}
	if err := view.Screenshot(filepath.Join(dir, "system-tools-startup-error.png")); err != nil {
		t.Fatal(err)
	}

	memory, err := systemtools.MemoryInfo()
	if err != nil {
		t.Fatal(err)
	}
	state.applySystemToolsSnapshot(systemToolsSnapshot{kind: systemToolMemory, at: time.Now(), memory: memory})
	state.Click(hitSystemToolsTabMemory)
	if err := view.Frame(); err != nil {
		t.Fatal(err)
	}
	if err := view.Screenshot(filepath.Join(dir, "system-tools-memory.png")); err != nil {
		t.Fatal(err)
	}

	state.StartPerformanceHistory(t.TempDir())
	time.Sleep(16 * time.Second)
	state.Click(hitSystemToolsTabHistory)
	if err := view.Frame(); err != nil {
		t.Fatal(err)
	}
	if err := view.Screenshot(filepath.Join(dir, "system-tools-history.png")); err != nil {
		t.Fatal(err)
	}
}
