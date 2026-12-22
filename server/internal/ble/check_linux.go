//go:build linux

package ble

import (
	"fmt"

	"github.com/godbus/dbus/v5"
)

// Check says whether bluetoothd is running. A scan that sees nothing looks the same whether the
// printer is off or the daemon died, so mxkeep asks this from time to time. It opens its own
// connection because the shared one may be the one that died with the bus.
func (p *Printer) Check() error {
	conn, err := dbus.SystemBusPrivate()
	if err != nil {
		return err
	}
	defer conn.Close()
	err = conn.Object("org.freedesktop.DBus", "/org/freedesktop/DBus").
		Call("org.freedesktop.DBus.GetNameOwner", 0, "org.bluez").Err
	if err != nil {
		return fmt.Errorf("bluetoothd is not running: %w", err)
	}
	return nil
}
