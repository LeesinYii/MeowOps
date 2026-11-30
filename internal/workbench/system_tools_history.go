package workbench

import (
	"path/filepath"

	"motty/internal/perfhistory"
)

// StartPerformanceHistory starts the machine-wide sampler behind the System
// tools History page. It is safe to call once per window: the recorder is a
// process singleton, and the first call wins.
func (state *State) StartPerformanceHistory(dataDir string) {
	if dataDir == "" {
		return
	}
	perfhistory.Start(filepath.Join(dataDir, "performance-history.json"))
}
