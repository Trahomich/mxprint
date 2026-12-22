// Package ble talks to an MX10-class thermal printer over Bluetooth LE, just enough to find it
// by name and ask for its status: a status request is what keeps these printers awake.
package ble

import (
	"crypto/hmac"
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"
	"time"

	"tinygo.org/x/bluetooth"
)

var (
	uuidWrite  = bluetooth.New16BitUUID(0xae01)
	uuidNotify = bluetooth.New16BitUUID(0xae02)
)

type Printer struct {
	adapter *bluetooth.Adapter
	Name    string
}

// New enables the Bluetooth adapter.
func New(name string) (*Printer, error) {
	adapter := bluetooth.DefaultAdapter
	if err := adapter.Enable(); err != nil {
		return nil, fmt.Errorf("bluetooth: %w", err)
	}
	return &Printer{adapter: adapter, Name: name}, nil
}

// "51 78" protocol: 51 78 CMD 00 LEN 00 DATA... CRC8(DATA) FF, CRC-8 poly 0x07 init 0.
func packet(cmd byte, data ...byte) []byte {
	p := []byte{0x51, 0x78, cmd, 0x00, byte(len(data)), byte(len(data) >> 8)}
	p = append(p, data...)
	c := byte(0)
	for _, b := range data {
		c ^= b
		for i := 0; i < 8; i++ {
			if c&0x80 != 0 {
				c = c<<1 ^ 0x07
			} else {
				c <<= 1
			}
		}
	}
	return append(p, c, 0xff)
}

// Anti-clone check: some firmware sends 51 78 D6 with a 10-byte challenge and wants this answer.
var signXor = []byte{129, 217, 163, 7, 68, 52, 65, 250, 146, 52}

func signResponse(challenge []byte) []byte {
	x := make([]byte, len(challenge))
	for i, b := range challenge {
		x[i] = b ^ signXor[i]
	}
	m := hmac.New(sha256.New, []byte("9062a7d93f72be92067af127cf445e89"))
	m.Write([]byte(strings.ToUpper(fmt.Sprintf("%x", x))))
	return packet(0xd6, m.Sum(nil)...)
}

var (
	// ErrNotFound is what Look returns when the printer did not advertise during the scan.
	ErrNotFound = errors.New("printer not seen")
	// ErrWeak is what Look returns when the printer was only heard too weakly to connect to.
	ErrWeak = errors.New("printer heard too weakly to connect")
)

// MinRSSI is the weakest signal the printer may be heard with for a connection to be tried. Below
// it a connect is as likely to be aborted half-way as to succeed, and an aborted connect can take
// the Bluetooth stack down with it (2026-12-22: at -81 dBm prints went through, at -86 and -90
// they did not).
const MinRSSI int16 = -120

// Look runs one scan session: it waits up to max for the printer's advertisement, then stops the
// scan. A new session is needed each time, because a stack reports each peripheral once per
// session. It returns only when the scan has fully stopped, so the next session really starts.
// An error other than ErrNotFound comes from the Bluetooth stack, or is ErrWeak.
func (p *Printer) Look(max time.Duration) (bluetooth.Address, error) {
	found := make(chan bluetooth.ScanResult, 1)
	scanDone := make(chan struct{})
	stopDone := make(chan struct{})
	var scanErr error   // written before scanDone is closed
	weak := int16(-128) // the best RSSI the printer was heard with, when only weakly
	go func() {
		scanErr = p.adapter.Scan(func(a *bluetooth.Adapter, r bluetooth.ScanResult) {
			if !strings.EqualFold(r.LocalName(), p.Name) {
				return
			}
			if r.RSSI < MinRSSI {
				if r.RSSI > weak {
					weak = r.RSSI
				}
				return
			}
			select {
			case found <- r:
			default:
			}
			a.StopScan()
			close(stopDone)
		})
		close(scanDone)
	}()
	var r bluetooth.ScanResult
	ok := true
	select {
	case r = <-found:
	case <-time.After(max):
		ok = false
		p.adapter.StopScan()
	}
	// A scan that does not stop would end every scan after it, so do not wait for it for ever.
	select {
	case <-scanDone:
	case <-time.After(20 * time.Second):
		return bluetooth.Address{}, errors.New("scan did not stop in 20 s")
	}
	if !ok {
		if scanErr != nil {
			return bluetooth.Address{}, scanErr
		}
		if weak > -128 {
			return bluetooth.Address{}, fmt.Errorf("%w: %d dBm, need %d or better", ErrWeak, weak, MinRSSI)
		}
		return bluetooth.Address{}, ErrNotFound
	}
	// Wait for the callback's StopScan: starting a new scan before the stack has stopped the old
	// one would stop the new scan instead (seen on macOS).
	select {
	case <-stopDone:
	case <-time.After(2 * time.Second):
	}
	return r.Address, nil
}

// Ping connects, asks for status and disconnects. It returns once the reply is in (or on error).
func (p *Printer) Ping(addr bluetooth.Address) error {
	dev, err := p.adapter.Connect(addr, bluetooth.ConnectionParams{})
	if err != nil {
		return fmt.Errorf("connect: %w", err)
	}
	defer dev.Disconnect()

	var writer, notifier *bluetooth.DeviceCharacteristic
	services, err := dev.DiscoverServices(nil)
	if err != nil {
		return fmt.Errorf("services: %w", err)
	}
	for _, s := range services {
		chars, err := s.DiscoverCharacteristics(nil)
		if err != nil {
			continue
		}
		for i := range chars {
			switch chars[i].UUID() {
			case uuidWrite:
				writer = &chars[i]
			case uuidNotify:
				notifier = &chars[i]
			}
		}
	}
	if writer == nil || notifier == nil {
		return errors.New("no ae01/ae02 characteristics")
	}
	replied := make(chan struct{}, 4)
	signs := make(chan []byte, 1)
	err = notifier.EnableNotifications(func(buf []byte) {
		if len(buf) > 2 && buf[2] == 0xa3 {
			select {
			case replied <- struct{}{}:
			default:
			}
		}
		if len(buf) >= 16 && buf[2] == 0xd6 {
			select {
			case signs <- signResponse(buf[6:16]):
			default:
			}
		}
	})
	if err != nil {
		return fmt.Errorf("notifications: %w", err)
	}
	if _, err := writer.WriteWithoutResponse(packet(0xa3, 0x00)); err != nil {
		return fmt.Errorf("write: %w", err)
	}
	select {
	case s := <-signs:
		for i := 0; i < len(s); i += 20 {
			writer.WriteWithoutResponse(s[i : i+min(20, len(s)-i)])
		}
	case <-time.After(500 * time.Millisecond):
	}
	select {
	case <-replied:
		return nil
	case <-time.After(3 * time.Second):
		return errors.New("no status reply in 3 s")
	}
}

// PingWithLimit runs Ping with a time limit, so a connection that never completes cannot hang
// the caller.
func (p *Printer) PingWithLimit(addr bluetooth.Address, limit time.Duration) error {
	done := make(chan error, 1)
	go func() { done <- p.Ping(addr) }()
	select {
	case err := <-done:
		return err
	case <-time.After(limit):
		return errors.New("timed out")
	}
}
