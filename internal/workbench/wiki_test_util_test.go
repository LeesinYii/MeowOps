package workbench

import (
	"os"
	"path/filepath"
)

// copyTree copies a finished bundle somewhere it can be looked at, or seeds a
// page's bundle from one a previous pass produced.
func copyTree(from, to string) error {
	if err := os.MkdirAll(to, 0o755); err != nil {
		return err
	}
	entries, err := os.ReadDir(from)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.Name() == ".wiki" {
			continue
		}
		source := filepath.Join(from, entry.Name())
		target := filepath.Join(to, entry.Name())
		if entry.IsDir() {
			if err := copyTree(source, target); err != nil {
				return err
			}
			continue
		}
		data, err := os.ReadFile(source)
		if err != nil {
			return err
		}
		if err := os.WriteFile(target, data, 0o644); err != nil {
			return err
		}
	}
	return nil
}
