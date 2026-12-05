//go:build wxhelper && !windows

package export

import (
	"context"
	"errors"
)

// ExtractKeys is Windows-only in this self-use exporter. On other platforms
// callers can supply an existing keys.json produced on Windows.
func ExtractKeys(context.Context, Config, func(Progress)) (keyFile, error) {
	return nil, errors.New("export: automatic key extraction requires Windows")
}
