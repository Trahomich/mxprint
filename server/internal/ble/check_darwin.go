//go:build darwin

package ble

// Check has nothing to check on macOS: CoreBluetooth reports its own failures.
func (p *Printer) Check() error { return nil }
