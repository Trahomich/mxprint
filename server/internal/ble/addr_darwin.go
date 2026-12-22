//go:build darwin

package ble

import (
	"os"
	"path/filepath"
	"strings"

	"tinygo.org/x/bluetooth"
)

// On macOS a printer keeps the same identifier across runs and across connections, so it can be
// connected by that address without a scan.
const ScanFirst = false

// Recall reads the address remembered in path.
func Recall(path string) (bluetooth.Address, bool) {
	s, err := os.ReadFile(path)
	if err != nil {
		return bluetooth.Address{}, false
	}
	u, err := bluetooth.ParseUUID(strings.TrimSpace(string(s)))
	if err != nil {
		return bluetooth.Address{}, false
	}
	return bluetooth.Address{UUID: u}, true
}

// Remember writes the address to path.
func Remember(path string, addr bluetooth.Address) {
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	_ = os.WriteFile(path, []byte(addr.UUID.String()+"\n"), 0o644)
}
