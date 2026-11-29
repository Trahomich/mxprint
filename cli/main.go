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
	"strings"
	"sync/atomic"
	"time"

	_ "golang.org/x/image/webp"
	"tinygo.org/x/bluetooth"
)

func main() {
	text := flag.String("text", "", `text to print ("-" reads stdin) instead of an image`)
	size := flag.Float64("size", 32, "text size in px")
	bold := flag.Bool("bold", false, "bold text")
	align := flag.String("align", "", "left, center or right (default: left for text, center for images)")
	rot := flag.Int("rotate", 0, "image rotation: 0, 90, 180 or 270 (clockwise)")
	scale := flag.Int("scale", 100, "image width, % of the printable 48 mm")
	dither := flag.Bool("dither", true, "dither images (text never is)")
	brightness := flag.Int("brightness", 0, "-100..100")
	darkness := flag.Int("darkness", 130, "0..200, drives density and energy")
	preview := flag.String("preview", "", "write the 1-bit result to this PNG and do not print")
	name := flag.String("name", "MX10", "printer Bluetooth name")
	chunk := flag.Int("chunk", 50, "bytes per write")
	ack := flag.Bool("ack", false, "write with response (slower, nothing gets dropped)")
	verbose := flag.Bool("v", false, "log printer notifications")
	delay := flag.Duration("delay", 30*time.Millisecond, "pause after each write (the app uses 30ms)")
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "usage: mxprint [flags] image.png | mxprint [flags] -text \"hola\"")
		flag.PrintDefaults()
	}
	flag.Parse()

	if err := run(*text, *size, *bold, *align, *rot, *scale, *dither, *brightness, *darkness, *preview, *name, *chunk, *delay, *ack, *verbose); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run(text string, size float64, bold bool, align string, rot, scale int, dither bool, brightness, darkness int,
	preview, name string, chunk int, delay time.Duration, ack, verbose bool) error {
	if darkness < 0 || darkness > 200 || scale < 1 || scale > 100 || rot%90 != 0 {
		return errors.New("darkness 0..200, scale 1..100, rotate multiple of 90")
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
	return printJob(name, buildJob(bits, height, darkness), chunk, delay, ack, verbose)
}

var (
	uuidWrite  = bluetooth.New16BitUUID(0xae01) // seen from the web app on the MX10
	uuidNotify = bluetooth.New16BitUUID(0xae02)
)

func printJob(name string, job []byte, chunk int, delay time.Duration, ack, verbose bool) error {
	adapter := bluetooth.DefaultAdapter
	if err := adapter.Enable(); err != nil {
		return fmt.Errorf("bluetooth (check macOS Bluetooth permission): %w", err)
	}

	fmt.Printf("looking for %s...\n", name)
	found := make(chan bluetooth.ScanResult, 1)
	go func() {
		time.Sleep(30 * time.Second)
		adapter.StopScan()
	}()
	err := adapter.Scan(func(a *bluetooth.Adapter, r bluetooth.ScanResult) {
		if strings.EqualFold(r.LocalName(), name) {
			// Store before stopping: on macOS Scan can return before this callback finishes.
			select {
			case found <- r:
			default:
			}
			a.StopScan()
		}
	})
	if err != nil {
		return err
	}
	var result bluetooth.ScanResult
	select {
	case result = <-found:
	case <-time.After(time.Second): // belt and braces for the same race
		return fmt.Errorf("%s not found: is it on and not connected to the web app or phone?", name)
	}

	dev, err := adapter.Connect(result.Address, bluetooth.ConnectionParams{})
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
			signs <- signResponse(buf[6:16])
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

	write := func(p []byte) error {
		var err error
		if ack {
			_, err = writer.Write(p)
		} else {
			_, err = writer.WriteWithoutResponse(p)
		}
		return err
	}

	if err := write(cmdStatus()); err != nil {
		return err
	}
	// The printer may send its anti-clone challenge right after connecting. Answer it before the
	// job: injected mid-job it would land inside a split packet and corrupt the image lines.
	select {
	case s := <-signs:
		if err := write(s); err != nil {
			return err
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
		for paused.Load() {
			time.Sleep(20 * time.Millisecond)
		}
		if err := write(job[i:min(i+chunk, len(job))]); err != nil {
			return fmt.Errorf("write: %w", err)
		}
		time.Sleep(delay)
	}

	// buildJob sends 3 status requests (1 at the start, 2 at the end); the last reply means
	// the printer got everything.
	timeout := time.After(30 * time.Second)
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
