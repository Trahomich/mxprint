//go:build darwin

package ble

import "tinygo.org/x/bluetooth"

// Describe names the printer's address in a log line.
func Describe(addr bluetooth.Address) string { return addr.UUID.String() }
