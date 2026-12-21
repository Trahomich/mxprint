// Package mcptools exposes a thermal printer to AI agents as MCP tools.
package mcptools

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"mxprint/server/internal/printd"
)

// Printer is what the tools need. mxprintd implements it in-process, mxprint-mcp over HTTP.
type Printer interface {
	Print(ctx context.Context, job printd.Job) (string, error)
	Stats() (printd.Status, error)
}

const maxImage = 20 << 20

// Instructions tells an agent what the printer is like.
const Instructions = "A thermal receipt printer: 48 mm paper, black dots on white. " +
	"It prints only black and white and turns colours into black and white by brightness, so " +
	"light colours vanish and a dark background prints as a solid black square; convert such " +
	"images first. Text is 18 px by default (8 px are 1 mm) and wraps by itself. " +
	"The printer sleeps about five minutes after its last contact and cannot be woken remotely: " +
	"when a print fails with MX10 not found, ask the user to turn the printer on and try again."

type TextInput struct {
	Text     string   `json:"text" jsonschema:"text to print; a new line starts a new line on the paper,required"`
	Size     *float64 `json:"size,omitempty" jsonschema:"text size in px, default 18"`
	Bold     *bool    `json:"bold,omitempty" jsonschema:"bold text"`
	Align    string   `json:"align,omitempty" jsonschema:"left (default), center or right"`
	Feed     *int     `json:"feed,omitempty" jsonschema:"blank lines fed after the text, 8 lines are 1 mm, default 42"`
	Darkness *int     `json:"darkness,omitempty" jsonschema:"0..200, default 130"`
}

type ImageInput struct {
	Path       string `json:"path,omitempty" jsonschema:"file on this machine to print: PNG, JPEG, GIF or WebP"`
	URL        string `json:"url,omitempty" jsonschema:"http(s) address to download the image from"`
	Base64     string `json:"base64,omitempty" jsonschema:"the image itself, base64 encoded"`
	Name       string `json:"name,omitempty" jsonschema:"file name of a base64 image, for the log"`
	Dither     *bool  `json:"dither,omitempty" jsonschema:"dither images (default true); false is best for line art, logos and text-like images"`
	Scale      *int   `json:"scale,omitempty" jsonschema:"width, % of the 48 mm paper, default 100"`
	Rotate     *int   `json:"rotate,omitempty" jsonschema:"clockwise rotation: 0, 90, 180 or 270"`
	Align      string `json:"align,omitempty" jsonschema:"center (default), left or right"`
	Brightness *int   `json:"brightness,omitempty" jsonschema:"-100..100, applied before dithering"`
	Darkness   *int   `json:"darkness,omitempty" jsonschema:"0..200, default 130"`
	Feed       *int   `json:"feed,omitempty" jsonschema:"blank lines fed after the image, 8 lines are 1 mm, default 42"`
}

type output struct {
	Output string `json:"output" jsonschema:"what the printer service reported"`
}

// statusOutput mirrors printd.Status with every field always present, as the tool's output schema asks.
type statusOutput struct {
	Jobs      int    `json:"jobs"`
	OK        int    `json:"ok"`
	Failed    int    `json:"failed"`
	LastAt    string `json:"last_at"`
	LastError string `json:"last_error"`
}

func textOptions(in TextInput) printd.Options {
	return printd.Options{Size: in.Size, Bold: in.Bold, Align: in.Align, Feed: in.Feed, Darkness: in.Darkness}
}

func imageOptions(in ImageInput) printd.Options {
	return printd.Options{Align: in.Align, Rotate: in.Rotate, Scale: in.Scale, Dither: in.Dither,
		Brightness: in.Brightness, Darkness: in.Darkness, Feed: in.Feed}
}

// loadImage reads the image from whichever of the three sources was given.
func loadImage(ctx context.Context, in ImageInput) ([]byte, string, error) {
	given := 0
	for _, s := range []string{in.Path, in.URL, in.Base64} {
		if s != "" {
			given++
		}
	}
	if given != 1 {
		return nil, "", errors.New("give exactly one of path, url or base64")
	}
	var data []byte
	var err error
	switch {
	case in.Path != "":
		if data, err = os.ReadFile(in.Path); err != nil {
			return nil, "", err
		}
		in.Name = in.Path
	case in.URL != "":
		req, e := http.NewRequestWithContext(ctx, http.MethodGet, in.URL, nil)
		if e != nil {
			return nil, "", e
		}
		resp, e := (&http.Client{Timeout: time.Minute}).Do(req)
		if e != nil {
			return nil, "", e
		}
		defer resp.Body.Close()
		if resp.StatusCode >= 300 {
			return nil, "", fmt.Errorf("%s answered %s", in.URL, resp.Status)
		}
		if data, err = io.ReadAll(io.LimitReader(resp.Body, maxImage+1)); err != nil {
			return nil, "", err
		}
	default:
		if data, err = base64.StdEncoding.DecodeString(in.Base64); err != nil {
			return nil, "", err
		}
	}
	if len(data) > maxImage {
		return nil, "", fmt.Errorf("image is larger than %d bytes", maxImage)
	}
	return data, in.Name, nil
}

// Register adds the tools to a MCP server.
func Register(s *mcp.Server, p Printer) {
	mcp.AddTool(s, &mcp.Tool{
		Name:        "print_text",
		Description: "Print text on the thermal printer.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in TextInput) (*mcp.CallToolResult, output, error) {
		out, err := p.Print(ctx, printd.Job{Text: in.Text, Options: textOptions(in)})
		return nil, output{out}, err
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "print_image",
		Description: "Print an image on the thermal printer, full paper width. The paper is black and white only.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in ImageInput) (*mcp.CallToolResult, output, error) {
		data, name, err := loadImage(ctx, in)
		if err != nil {
			return nil, output{}, err
		}
		out, err := p.Print(ctx, printd.Job{Image: data, Name: name, Options: imageOptions(in)})
		return nil, output{out}, err
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "printer_status",
		Description: "Report how many jobs the print service ran and how the last one went.",
	}, func(_ context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, statusOutput, error) {
		st, err := p.Stats()
		return nil, statusOutput{st.Jobs, st.OK, st.Failed, st.LastAt, st.LastError}, err
	})
}

// NewServer returns an MCP server with the tools.
func NewServer(p Printer) *mcp.Server {
	s := mcp.NewServer(&mcp.Implementation{
		Name:        "mxprint",
		Title:       "mxprint",
		Description: "Thermal printer",
		Version:     "0.1.0",
	}, &mcp.ServerOptions{Instructions: Instructions})
	Register(s, p)
	return s
}
