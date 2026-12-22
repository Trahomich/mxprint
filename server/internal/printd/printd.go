// Package printd runs print jobs one at a time on an MX10-class thermal printer, because the
// printer takes one Bluetooth connection at a time. Each job is handed to the mxprint binary.
package printd

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// Options are the mxprint flags a job may set. A nil field keeps the service default, which is
// mxprint's own unless the service was given a chunk and a delay.
type Options struct {
	Size       *float64 `json:"size,omitempty"`
	Bold       *bool    `json:"bold,omitempty"`
	Align      string   `json:"align,omitempty"`
	Rotate     *int     `json:"rotate,omitempty"`
	Scale      *int     `json:"scale,omitempty"`
	Dither     *bool    `json:"dither,omitempty"`
	Brightness *int     `json:"brightness,omitempty"`
	Darkness   *int     `json:"darkness,omitempty"`
	Feed       *int     `json:"feed,omitempty"`
	Chunk      *int     `json:"chunk,omitempty"` // bytes per write to the printer
	Delay      *string  `json:"delay,omitempty"` // pause after each write, such as "10ms"
}

// Job is one print: Text, or Image (PNG, JPEG, GIF or WebP) with a file name for the log.
type Job struct {
	Text  string
	Image []byte
	Name  string
	Options
}

var (
	// ErrInvalid means the job is malformed.
	ErrInvalid = errors.New("invalid job")
	// ErrBusy means another job held the printer for longer than QueueWait.
	ErrBusy = errors.New("printer busy: another job is still running")
)

func invalidf(format string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, a...))
}

func (o Options) validate() error {
	switch o.Align {
	case "", "left", "center", "right":
	default:
		return invalidf("align must be left, center or right")
	}
	if o.Size != nil && *o.Size <= 0 {
		return invalidf("size must be above 0")
	}
	if o.Rotate != nil && *o.Rotate%90 != 0 {
		return invalidf("rotate must be a multiple of 90")
	}
	if o.Scale != nil && (*o.Scale < 1 || *o.Scale > 100) {
		return invalidf("scale must be 1..100")
	}
	if o.Brightness != nil && (*o.Brightness < -100 || *o.Brightness > 100) {
		return invalidf("brightness must be -100..100")
	}
	if o.Darkness != nil && (*o.Darkness < 0 || *o.Darkness > 200) {
		return invalidf("darkness must be 0..200")
	}
	if o.Feed != nil && *o.Feed < 0 {
		return invalidf("feed must be 0 or more")
	}
	if o.Chunk != nil && *o.Chunk < 1 {
		return invalidf("chunk must be 1 or more")
	}
	if o.Delay != nil {
		if d, err := time.ParseDuration(*o.Delay); err != nil || d < 0 {
			return invalidf("delay must be a duration such as 10ms")
		}
	}
	return nil
}

func (o Options) args() []string {
	var args []string
	if o.Size != nil {
		args = append(args, "-size", fmt.Sprint(*o.Size))
	}
	if o.Bold != nil && *o.Bold {
		args = append(args, "-bold")
	}
	if o.Align != "" {
		args = append(args, "-align", o.Align)
	}
	if o.Rotate != nil {
		args = append(args, "-rotate", fmt.Sprint(*o.Rotate))
	}
	if o.Scale != nil {
		args = append(args, "-scale", fmt.Sprint(*o.Scale))
	}
	if o.Dither != nil {
		args = append(args, fmt.Sprintf("-dither=%t", *o.Dither))
	}
	if o.Brightness != nil {
		args = append(args, "-brightness", fmt.Sprint(*o.Brightness))
	}
	if o.Darkness != nil {
		args = append(args, "-darkness", fmt.Sprint(*o.Darkness))
	}
	if o.Feed != nil {
		args = append(args, "-feed", fmt.Sprint(*o.Feed))
	}
	if o.Chunk != nil {
		args = append(args, "-chunk", fmt.Sprint(*o.Chunk))
	}
	if o.Delay != nil {
		args = append(args, "-delay", *o.Delay)
	}
	return args
}

// FromBase64 builds an image job from a base64 encoded image.
func FromBase64(text, imageBase64, name string, o Options) (Job, error) {
	job := Job{Text: text, Name: name, Options: o}
	if imageBase64 != "" {
		data, err := base64.StdEncoding.DecodeString(imageBase64)
		if err != nil {
			return Job{}, invalidf("image_base64: %v", err)
		}
		job.Image = data
	}
	return job, nil
}

// Status is what the service reports about itself.
type Status struct {
	Jobs      int    `json:"jobs"`
	OK        int    `json:"ok"`
	Failed    int    `json:"failed"`
	LastAt    string `json:"last_at,omitempty"`
	LastError string `json:"last_error,omitempty"`
}

// Executor runs jobs one at a time and remembers how they went.
type Executor struct {
	Bin       string        // the mxprint binary
	Printer   string        // Bluetooth name of the printer, "" for the mxprint default
	Retries   int           // extra attempts while the printer will not take a connection yet
	RetryWait time.Duration // pause between those attempts
	Attempt   time.Duration // time limit for one attempt, plus 1 s per KB of the job
	QueueWait time.Duration // how long a job waits for the printer to be free
	MaxImage  int64         // largest image accepted, in bytes

	// Defaults for jobs that set no chunk or delay of their own: bytes per write to the printer,
	// and the pause after each write. Zero values keep mxprint's own. BlueZ turns one write into
	// one packet, and an old dongle sends 27 bytes of a packet at a time, two packets per
	// connection interval, so writes that fill those packets exactly get half as much again out of
	// such a link as mxprint's 50 bytes (2.2 against 1.5 KB/s on a CSR clone). Writes that run
	// ahead of the link sit in BlueZ's buffers until the link catches up; mxprint waits for the
	// printer for as long as the job can take to arrive, so they are not lost.
	Chunk int
	Delay string

	sem   chan struct{}
	mu    sync.Mutex
	stats Status
}

// New returns an executor that runs bin.
func New(bin, printer string) *Executor {
	return &Executor{
		Bin:       bin,
		Printer:   printer,
		Retries:   3,
		RetryWait: 8 * time.Second,
		Attempt:   5 * time.Minute,
		QueueWait: 4 * time.Minute,
		MaxImage:  20 << 20,
		sem:       make(chan struct{}, 1),
	}
}

// Stats returns a copy of the counters.
func (e *Executor) Stats() (Status, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.stats, nil
}

func (e *Executor) record(err error, output string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.stats.Jobs++
	if err == nil {
		e.stats.OK++
	} else {
		e.stats.Failed++
		e.stats.LastError = strings.TrimSpace(output + " " + err.Error())
	}
	e.stats.LastAt = time.Now().Format(time.RFC3339)
}

// Print runs the job. It returns what mxprint reported, also on error: mxprint explains its
// errors there ("MX10 not found. It may be off or asleep ...").
func (e *Executor) Print(ctx context.Context, job Job) (string, error) {
	if (job.Text == "") == (len(job.Image) == 0) {
		return "", invalidf("send either text or an image")
	}
	if int64(len(job.Image)) > e.MaxImage {
		return "", invalidf("image is larger than %d bytes", e.MaxImage)
	}
	if err := job.Options.validate(); err != nil {
		return "", err
	}
	select {
	case e.sem <- struct{}{}:
		defer func() { <-e.sem }()
	case <-time.After(e.QueueWait):
		return "", ErrBusy
	case <-ctx.Done():
		return "", ctx.Err()
	}

	// The printer does not take a new connection right after losing one, so a job that
	// follows another may have to try again.
	var output string
	for attempt := 0; ; attempt++ {
		var err error
		output, err = e.attempt(ctx, job)
		if err == nil || attempt >= e.Retries || !strings.Contains(output, "timeout on Connect") {
			e.record(err, output)
			return output, err
		}
		select {
		case <-time.After(e.RetryWait):
		case <-ctx.Done():
			e.record(ctx.Err(), output)
			return output, ctx.Err()
		}
	}
}

func (e *Executor) attempt(ctx context.Context, job Job) (string, error) {
	args := []string{}
	if e.Printer != "" {
		args = append(args, "-name", e.Printer)
	}
	// The service's defaults come first. A job's own flags follow, and in mxprint the last one wins.
	if e.Chunk > 0 {
		args = append(args, "-chunk", fmt.Sprint(e.Chunk))
	}
	if e.Delay != "" {
		args = append(args, "-delay", e.Delay)
	}
	args = append(args, job.Options.args()...)
	if job.Text != "" {
		args = append(args, "-text", "-")
	} else {
		f, err := os.CreateTemp("", "mxprint-*")
		if err != nil {
			return "", err
		}
		defer os.Remove(f.Name())
		if _, err := f.Write(job.Image); err != nil {
			f.Close()
			return "", err
		}
		f.Close()
		// The file goes last: mxprint's flag package stops at the first plain argument.
		args = append(args, f.Name())
	}

	// mxprint waits for the printer for as long as the job can take to arrive, 1 s per KB on top
	// of its own half minute, so the attempt gets the same per KB on top of its limit.
	ctx, cancel := context.WithTimeout(ctx, e.Attempt+time.Duration((len(job.Text)+len(job.Image))/1024)*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, e.Bin, args...)
	if job.Text != "" {
		cmd.Stdin = strings.NewReader(job.Text)
	}
	out, err := cmd.CombinedOutput()
	output := strings.TrimSpace(string(out))
	if err != nil {
		if output == "" {
			output = err.Error()
		}
		return output, fmt.Errorf("mxprint exited with an error")
	}
	return output, nil
}
