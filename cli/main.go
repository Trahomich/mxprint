// mxprint prints images or text on an MX10 (51 78 protocol) thermal printer over Bluetooth LE.
package main

import (
	"errors"
	"flag"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"io"
	"os"
	"runtime"
	"strings"
	"sync/atomic"
	"time"

	_ "golang.org/x/image/webp"
	"tinygo.org/x/bluetooth"
)

// Set at release build time with -ldflags "-X main.version=v0.1.0".
var version = "dev"

func main() {
	text := flag.String("text", "", `text to print ("-" reads stdin) instead of an image`)
	size := flag.Float64("size", 20, "text size in px (upstream defaults to 32)")
	bold := flag.Bool("bold", false, "bold text")
	align := flag.String("align", "", "left, center or right (default: left for text, center for images)")
	rot := flag.Int("rotate", 0, "image rotation: 0, 90, 180 or 270 (clockwise)")
	scale := flag.Int("scale", 100, "image width, % of the printable 48 mm")
	dither := flag.Bool("dither", true, "dither images (text never is)")
	brightness := flag.Int("brightness", 0, "-100..100")
	darkness := flag.Int("darkness", 130, "0..200, drives density and energy")
	feed := flag.Int("feed", 42, "blank lines to feed after the image, 8 lines = 1 mm (upstream sends 96)")
	preview := flag.String("preview", "", "write the 1-bit result to this PNG and do not print")
	name := flag.String("name", "MX10", "printer Bluetooth name")
	chunk := flag.Int("chunk", 50, "bytes per write")
	verbose := flag.Bool("v", false, "log printer notifications")
	delay := flag.Duration("delay", 10*time.Millisecond, "pause after each write (the app uses 30ms)")
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "usage: mxprint [flags] image.png | mxprint [flags] -text \"hola\"")
		flag.PrintDefaults()
	}
	showVersion := flag.Bool("version", false, "print the version and exit")
	flag.Parse()
	if *showVersion {
		fmt.Println("mxprint", version)
		return
	}

	if err := run(*text, *size, *bold, *align, *rot, *scale, *dither, *brightness, *darkness, *feed, *preview, *name, *chunk, *delay, *verbose); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run(text string, size float64, bold bool, align string, rot, scale int, dither bool, brightness, darkness, feed int,
	preview, name string, chunk int, delay time.Duration, verbose bool) error {
	if darkness < 0 || darkness > 200 || scale < 1 || scale > 100 || rot%90 != 0 || chunk < 1 || feed < 0 {
		return errors.New("darkness 0..200, scale 1..100, rotate multiple of 90, chunk >= 1, feed >= 0")
	}

	var canvas *image.RGBA
	if text != "" {
		if text == "-" {
			b, err := io.ReadAll(os.Stdin)
			if err != nil {
				return err
			}
			text = strings.TrimRight(string(b), "\n")
		}
		var err error
		if canvas, err = renderText(text, size, bold, align); err != nil {
			return err
		}
		dither = false // grainy edges on text
	} else {
		if flag.NArg() != 1 {
			flag.Usage()
			return errors.New("need one image file or -text")
		}
		f, err := os.Open(flag.Arg(0))
		if err != nil {
			return err
		}
		defer f.Close()
		img, _, err := image.Decode(f)
		if err != nil {
			return fmt.Errorf("decode image: %w", err)
		}
		canvas = placeImage(img, ((rot%360)+360)%360, scale, align)
	}

	bits, height := toBits(canvas, dither, brightness)
	if preview != "" {
		out, err := os.Create(preview)
		if err != nil {
			return err
		}
		defer out.Close()
		fmt.Printf("preview %s: %d lines, %d mm of paper\n", preview, height, height/8)
		return png.Encode(out, bitsImage(bits, height))
	}
	return printJob(name, buildJob(bits, height, darkness, feed), chunk, delay, verbose)
}

var (
	uuidWrite  = bluetooth.New16BitUUID(0xae01) // seen from the web app on the MX10
	uuidNotify = bluetooth.New16BitUUID(0xae02)

	// minRSSI is the weakest signal the printer may be heard with for a connection to be tried.
	// Below it a connect is as likely to be aborted half-way as to succeed, and with BlueZ an
	// aborted connect can take the stack down with it (2026-12-22: at -81 dBm prints went
	// through, at -86 and -90 they did not).
	minRSSI = int16(-120)
)

func printJob(name string, job []byte, chunk int, delay time.Duration, verbose bool) error {
	adapter := bluetooth.DefaultAdapter
	if err := adapter.Enable(); err != nil {
		return fmt.Errorf("bluetooth: %w%s", err, bluetoothHelp())
	}

	fmt.Printf("looking for %s...\n", name)
	found := make(chan bluetooth.ScanResult, 1)
	var weak atomic.Int32 // the best RSSI the printer was heard with, if only weakly
	weak.Store(-128)
	go func() {
		time.Sleep(30 * time.Second)
		adapter.StopScan()
	}()
	err := adapter.Scan(func(a *bluetooth.Adapter, r bluetooth.ScanResult) {
		if !strings.EqualFold(r.LocalName(), name) {
			return
		}
		if r.RSSI < minRSSI {
			for w := weak.Load(); int32(r.RSSI) > w; w = weak.Load() {
				if weak.CompareAndSwap(w, int32(r.RSSI)) {
					break
				}
			}
			return
		}
		// Store before stopping: on macOS Scan can return before this callback finishes.
		select {
		case found <- r:
		default:
		}
		a.StopScan()
	})
	if err != nil {
		return err
	}
	var result bluetooth.ScanResult
	select {
	case result = <-found:
	case <-time.After(time.Second): // belt and braces for the same race
		if w := weak.Load(); w > -128 {
			return fmt.Errorf("%s is heard at %d dBm, too weak to print over: bring it closer to the Bluetooth adapter, %d dBm or better is needed", name, w, minRSSI)
		}
		return fmt.Errorf("%s not found. It may be off or asleep (these printers power off when idle), or\n"+
			"busy with another connection: close the web app tab and the phone app. Then try again", name)
	}

	// With BlueZ the connect can wait for a signal that never comes: seen when the link came up
	// after BlueZ had already given up on it. So it gets a limit; the print service answers this
	// error by trying again a moment later.
	type connected struct {
		dev bluetooth.Device
		err error
	}
	done := make(chan connected, 1)
	go func() {
		d, e := adapter.Connect(result.Address, bluetooth.ConnectionParams{})
		done <- connected{d, e}
	}()
	var dev bluetooth.Device
	select {
	case c := <-done:
		dev, err = c.dev, c.err
	case <-time.After(20 * time.Second):
		return errors.New("connect: timeout on Connect")
	}
	if err != nil {
		return fmt.Errorf("connect: %w", err)
	}
	defer dev.Disconnect()

	var writer, notifier *bluetooth.DeviceCharacteristic
	services, err := dev.DiscoverServices(nil)
	if err != nil {
		return err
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
		return errors.New("printer has no ae01/ae02 characteristics")
	}

	var paused atomic.Bool
	statusReplies := make(chan struct{}, 8)
	signs := make(chan []byte, 1)
	err = notifier.EnableNotifications(func(buf []byte) {
		h := fmt.Sprintf("%x", buf)
		if verbose {
			fmt.Println("<-", h)
		}
		switch {
		case h == flowPause:
			paused.Store(true)
		case h == flowResume:
			paused.Store(false)
		case len(buf) >= 16 && buf[2] == 0xd6:
			// Never block the notification callback; only the first challenge is answered.
			select {
			case signs <- signResponse(buf[6:16]):
			default:
			}
		case len(buf) > 2 && buf[2] == 0xa3:
			select {
			case statusReplies <- struct{}{}:
			default:
			}
		}
	})
	if err != nil {
		return err
	}

	// ae01 only accepts write-without-response ("Write Not Permitted" otherwise).
	write := func(p []byte) error {
		_, err := writer.WriteWithoutResponse(p)
		return err
	}

	if err := write(cmdStatus()); err != nil {
		return err
	}
	// The printer may send its anti-clone challenge right after connecting. Answer it before the
	// job: injected mid-job it would land inside a split packet and corrupt the image lines.
	select {
	case s := <-signs:
		// 40 bytes: send in -chunk pieces, some links only take 20-byte writes.
		for i := 0; i < len(s); i += chunk {
			if err := write(s[i:min(i+chunk, len(s))]); err != nil {
				return err
			}
		}
		fmt.Println("signature sent")
		time.Sleep(300 * time.Millisecond)
	case <-time.After(2 * time.Second):
	}
	for len(statusReplies) > 0 {
		<-statusReplies
	}

	fmt.Printf("connected, sending %d bytes\n", len(job))
	for i := 0; i < len(job); i += chunk {
		// A printer that pauses and never resumes (or disconnects meanwhile) must not hang us.
		for waited := time.Duration(0); paused.Load(); waited += 20 * time.Millisecond {
			if waited > 15*time.Second {
				return errors.New("printer paused the transfer and never resumed")
			}
			time.Sleep(20 * time.Millisecond)
		}
		if err := write(job[i:min(i+chunk, len(job))]); err != nil {
			return fmt.Errorf("write: %w", err)
		}
		time.Sleep(delay)
	}

	// buildJob sends 3 status requests (1 at the start, 2 at the end); the last reply means
	// the printer got everything. The two at the end are the last bytes of the job, but the
	// link may still hold much of it: a stack takes writes into its buffers faster than an old
	// dongle sends them. So wait as long as the job can take to arrive over a slow link, 1 s per
	// KB, on top of the half minute that is enough when the link has kept up.
	timeout := time.After(30*time.Second + time.Duration(len(job))*time.Millisecond)
	for got := 0; got < 3; {
		select {
		case <-statusReplies:
			got++
		case <-timeout:
			fmt.Println("sent (no confirmation from the printer)")
			return nil
		}
	}
	fmt.Println("printed")
	time.Sleep(500 * time.Millisecond)
	return nil
}

// bluetoothHelp explains the usual cause when the adapter cannot start.
func bluetoothHelp() string {
	switch runtime.GOOS {
	case "darwin":
		return `

macOS has not allowed Bluetooth for the app that runs mxprint (usually a timeout).
Fix: System Settings > Privacy & Security > Bluetooth, turn on your terminal app
(Terminal, iTerm, VS Code...), or add it with "+". Then restart that app and try again.`
	case "linux":
		return `

Is BlueZ running and Bluetooth on? Try: systemctl status bluetooth; bluetoothctl power on`
	}
	return `

Is Bluetooth turned on?`
}
