//go:build linux

package ble

import "tinygo.org/x/bluetooth"

// BlueZ forgets a printer it is not paired with: half a minute after the printer disconnects its
// device object is gone, and a connection to its address then fails with "Method "Get" ...
// doesn't exist". So the printer has to be seen in a scan before every connection, in one run as
// much as across runs.
const ScanFirst = true

// Recall always reports that there is no remembered address.
func Recall(string) (bluetooth.Address, bool) { return bluetooth.Address{}, false }

// Remember does nothing.
func Remember(string, bluetooth.Address) {}
