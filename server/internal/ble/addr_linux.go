//go:build linux

package ble

import "tinygo.org/x/bluetooth"

// BlueZ forgets a printer it has not seen for a while, so connecting by an address from an
// earlier run does not work: the printer has to be scanned for before every ping.

// Recall always reports that there is no remembered address.
func Recall(string) (bluetooth.Address, bool) { return bluetooth.Address{}, false }

// Remember does nothing.
func Remember(string, bluetooth.Address) {}
