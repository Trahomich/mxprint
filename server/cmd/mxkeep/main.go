// mxkeep keeps an MX10-class thermal printer from falling asleep.
//
// These printers power off about five minutes after the last contact. mxkeep connects every
// -every to send a status request (the "51 78" packet mxprint opens with) and disconnects again.
// When it remembers the printer's address it connects without scanning; when it does not know the
// printer, or has lost it, it scans for it first. Ctrl-C stops it.
//
// Every flag can also be set with an environment variable of the same name in capitals:
// MXKEEP_NAME, MXKEEP_EVERY, MXKEEP_RETRY, MXKEEP_BLIND, MXKEEP_STATE.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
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

// acquire scans until the printer advertises (it may be off or asleep) and returns its address.
// It gives up after blindFor so that a supervisor can start a fresh process: a Bluetooth stack
// can stop reporting scan results to a process that scans too often.
func acquire(p *ble.Printer, retry, blindFor time.Duration) (bluetooth.Address, error) {
	for start := time.Now(); ; {
		if addr, ok := p.Look(10 * time.Second); ok {
			return addr, nil
		}
		if time.Since(start) > blindFor {
			return bluetooth.Address{}, fmt.Errorf("not seen for %s", blindFor)
		}
		time.Sleep(retry)
	}
}

func main() {
	name := flag.String("name", env("MXKEEP_NAME", "MX10"), "printer Bluetooth name")
	every := flag.Duration("every", envDuration("MXKEEP_EVERY", 2*time.Minute), "pause between status pings (the printer sleeps about 5 minutes after the last contact)")
	retry := flag.Duration("retry", envDuration("MXKEEP_RETRY", 45*time.Second), "pause before trying again when the printer does not answer")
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
	var have bool
	if addr, have = ble.Recall(*state); have {
		logf("known printer %s", ble.Describe(addr))
	}
	up := false // did the last ping succeed
	waiting := false
	for {
		if !have {
			if !waiting {
				logf("looking for %s (turn it on if it is asleep)", *name)
				waiting, up = true, false
			}
			if addr, err = acquire(printer, *retry, *blindFor); err != nil {
				logf("giving up: %v", err)
				return
			}
			have, waiting = true, false
			ble.Remember(*state, addr)
			logf("found printer %s", ble.Describe(addr))
			time.Sleep(3 * time.Second) // it needs a moment before it takes a connection
		}
		err := printer.PingWithLimit(addr, 20*time.Second)
		if err == nil {
			if !up {
				logf("printer is up; pinging every %s", *every)
				up = true
			}
			time.Sleep(*every)
			continue
		}
		if up {
			logf("printer does not answer (%v); looking for it again", err)
			up = false
		}
		have = false
		time.Sleep(*retry)
	}
}
