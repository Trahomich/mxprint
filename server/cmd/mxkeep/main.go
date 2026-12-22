// mxkeep keeps an MX10-class thermal printer from falling asleep.
//
// These printers power off a few minutes after the last contact. mxkeep connects every
// -every to send a status request (the "51 78" packet mxprint opens with) and disconnects again.
// On macOS it connects by a remembered address and scans for the printer only when that fails; on
// Linux it scans before every connection, because BlueZ forgets a printer that is not paired once
// it disconnects. Ctrl-C stops it.
//
// Every flag can also be set with an environment variable of the same name in capitals:
// MXKEEP_NAME, MXKEEP_EVERY, MXKEEP_RETRY, MXKEEP_BLIND, MXKEEP_STATE.
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"mxprint/server/internal/ble"

	"tinygo.org/x/bluetooth"
)

func logf(format string, a ...any) {
	fmt.Printf("%s  %s\n", time.Now().Format("2006-01-02 15:04:05"), fmt.Sprintf(format, a...))
}

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func envDuration(key string, def time.Duration) time.Duration {
	if v := os.Getenv(key); v != "" {
		if d, err := time.ParseDuration(v); err == nil {
			return d
		}
	}
	return def
}

// fatal marks errors that leave the Bluetooth stack in an unknown state, or that abandoned a
// connection or a scan half-way. A fresh start, which a supervisor makes, is safer than going on.
// "Launch helper" is what a D-Bus daemon answers when it is asked for bluetoothd and cannot
// start it. The match is case-sensitive on purpose: BlueZ's "Method "Get" ... on interface
// "org.freedesktop.DBus.Properties" doesn't exist" only means that the printer has to be scanned
// for again.
func fatal(err error) bool {
	s := err.Error()
	for _, t := range []string{"timed out", "did not stop", "dbus", "Launch helper", "transport", "connection closed", "EOF"} {
		if strings.Contains(s, t) {
			return true
		}
	}
	return false
}

// acquire scans for the printer, which may be off or asleep, and returns its address. It gives up
// after blindFor so that a supervisor can start a fresh process: a Bluetooth stack can stop
// reporting scan results to a process that scans too often. It says so only when the printer is
// not seen at once.
func acquire(p *ble.Printer, name string, retry, blindFor time.Duration) (bluetooth.Address, error) {
	announced := false // the printer's absence was logged, as missing or as too weak
	refused := 0       // scans in a row that the stack did not run
	for start, misses := time.Now(), 0; ; misses++ {
		addr, err := p.Look(10 * time.Second)
		if err == nil {
			if announced {
				logf("found printer %s", ble.Describe(addr))
			}
			return addr, nil
		}
		pause := retry
		switch {
		case errors.Is(err, ble.ErrNotFound):
			refused = 0
		case errors.Is(err, ble.ErrWeak):
			// To connect now would be as likely to fail as to work, and a failure can take the
			// Bluetooth stack down. Say so once and keep listening.
			refused = 0
			if !announced {
				logf("%v; bring it closer or wait", err)
				announced = true
			}
		default:
			// The stack did not scan at all, which is not the printer being off. That is often a
			// matter of a moment, for instance while the adapter is being reset, so try again
			// soon.
			logf("scan failed: %v", err)
			if fatal(err) {
				return bluetooth.Address{}, err
			}
			if refused++; refused >= 3 {
				return bluetooth.Address{}, fmt.Errorf("scan failed %d times in a row", refused)
			}
			pause = 5 * time.Second
		}
		if !announced {
			logf("looking for %s (turn it on if it is asleep)", name)
			announced = true
		}
		if time.Since(start) > blindFor {
			return bluetooth.Address{}, fmt.Errorf("not seen for %s", blindFor)
		}
		// A dead bus looks exactly like a printer that is off: ask the bus itself.
		if misses%6 == 5 {
			if err := p.Check(); err != nil {
				return bluetooth.Address{}, fmt.Errorf("bluetooth stack: %w", err)
			}
		}
		time.Sleep(pause)
	}
}

func main() {
	name := flag.String("name", env("MXKEEP_NAME", "MX10"), "printer Bluetooth name")
	every := flag.Duration("every", envDuration("MXKEEP_EVERY", 2*time.Minute), "pause between status pings (the printer falls asleep a few minutes after its last contact)")
	retry := flag.Duration("retry", envDuration("MXKEEP_RETRY", 45*time.Second), "pause between scans while the printer is not seen")
	blindFor := flag.Duration("blind", envDuration("MXKEEP_BLIND", 30*time.Minute), "scan for the printer this long, then exit so a supervisor can restart")
	state := flag.String("state", env("MXKEEP_STATE", ""), "file with the printer's Bluetooth address (default ~/.local/state/mxkeep/address)")
	flag.Parse()
	if *state == "" {
		home, _ := os.UserHomeDir()
		*state = filepath.Join(home, ".local", "state", "mxkeep", "address")
	}

	printer, err := ble.New(*name)
	if err != nil {
		logf("%v", err)
		os.Exit(1)
	}
	var addr bluetooth.Address
	have := false
	if addr, have = ble.Recall(*state); have {
		logf("known printer %s", ble.Describe(addr))
	}
	up := false // did the last ping succeed
	for {
		if !have || ble.ScanFirst {
			if addr, err = acquire(printer, *name, *retry, *blindFor); err != nil {
				logf("restarting: %v", err)
				os.Exit(1)
			}
			have = true
			ble.Remember(*state, addr)
			time.Sleep(3 * time.Second) // it needs a moment before it takes a connection
		}
		err := printer.PingWithLimit(addr, 20*time.Second)
		if err == nil {
			if !up {
				logf("printer %s is up; pinging every %s", ble.Describe(addr), *every)
				up = true
			}
			time.Sleep(*every)
			continue
		}
		if fatal(err) {
			logf("printer does not answer (%v); restarting for a clean Bluetooth state", err)
			os.Exit(1)
		}
		if up {
			logf("printer does not answer (%v)", err)
			up = false
		}
		// Look for it again at once: the printer stays awake only a few minutes after its last
		// contact, and a scan is short when the printer is still there.
		have = false
	}
}
