package printd

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// wireJob is a Job on the wire: the image travels base64 encoded.
type wireJob struct {
	Text        string `json:"text"`
	ImageBase64 string `json:"image_base64"`
	Name        string `json:"name"`
	Options
}

// response answers every request.
type response struct {
	OK     bool   `json:"ok"`
	Output string `json:"output,omitempty"`
	Error  string `json:"error,omitempty"`
}

// Handler serves the print API. With a token set, every request but /healthz has to carry it in
// "Authorization: Bearer <token>" (or the X-Mxprint-Token header). mcp, if not nil, is served at /mcp.
//
//	GET  /healthz   status counters
//	POST /print     JSON {"text": "..."} or {"image_base64": "...", "name": "logo.png"}, plus
//	                any option (size, bold, align, rotate, scale, dither, brightness, darkness,
//	                feed, chunk, delay); or a form: a text field, or an image file field, plus the
//	                same options.
func Handler(e *Executor, token string, mcp http.Handler) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		st, _ := e.Stats()
		writeJSON(w, http.StatusOK, st)
	})
	mux.HandleFunc("POST /print", func(w http.ResponseWriter, r *http.Request) {
		job, err := readJob(w, r, e.MaxImage)
		if err != nil {
			writeResult(w, "", err)
			return
		}
		output, err := e.Print(r.Context(), job)
		writeResult(w, output, err)
	})
	if mcp != nil {
		mux.Handle("/mcp", mcp)
	}
	return auth(token, mux)
}

func auth(token string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if token != "" && r.URL.Path != "/healthz" &&
			r.Header.Get("Authorization") != "Bearer "+token && r.Header.Get("X-Mxprint-Token") != token {
			writeJSON(w, http.StatusUnauthorized, response{Error: "bad or missing token"})
			return
		}
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

// writeResult turns a job's outcome into a response: 400 for a malformed job, 429 when the
// printer stays busy, 502 when mxprint fails. mxprint's own explanation is always included.
func writeResult(w http.ResponseWriter, output string, err error) {
	switch {
	case err == nil:
		writeJSON(w, http.StatusOK, response{OK: true, Output: output})
	case errors.Is(err, ErrInvalid):
		writeJSON(w, http.StatusBadRequest, response{Error: err.Error()})
	case errors.Is(err, ErrBusy):
		writeJSON(w, http.StatusTooManyRequests, response{Error: err.Error()})
	default:
		writeJSON(w, http.StatusBadGateway, response{Error: strings.TrimSpace(output + " " + err.Error())})
	}
}

func readJob(w http.ResponseWriter, r *http.Request, maxImage int64) (Job, error) {
	r.Body = http.MaxBytesReader(w, r.Body, maxImage*2) // base64 makes an image a third larger
	ct, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	switch {
	case ct == "application/json":
		var in wireJob
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			return Job{}, invalidf("body: %v", err)
		}
		return FromBase64(in.Text, in.ImageBase64, in.Name, in.Options)

	case ct == "multipart/form-data":
		if err := r.ParseMultipartForm(maxImage); err != nil {
			return Job{}, invalidf("form: %v", err)
		}
		job, err := FromBase64(r.FormValue("text"), "", r.FormValue("name"), Options{})
		if err != nil {
			return Job{}, err
		}
		if files := r.MultipartForm.File["image"]; len(files) > 0 {
			f, err := files[0].Open()
			if err != nil {
				return Job{}, invalidf("image: %v", err)
			}
			defer f.Close()
			if job.Image, err = io.ReadAll(io.LimitReader(f, maxImage+1)); err != nil {
				return Job{}, invalidf("image: %v", err)
			}
			job.Name = files[0].Filename
		}
		if job.Options, err = optionsFromFields(r.FormValue); err != nil {
			return Job{}, err
		}
		return job, nil

	default: // application/x-www-form-urlencoded
		if err := r.ParseForm(); err != nil {
			return Job{}, invalidf("form: %v", err)
		}
		o, err := optionsFromFields(r.FormValue)
		if err != nil {
			return Job{}, err
		}
		return FromBase64(r.FormValue("text"), r.FormValue("image_base64"), r.FormValue("name"), o)
	}
}

// optionsFromFields reads the options from form fields.
func optionsFromFields(get func(string) string) (Options, error) {
	var o Options
	if v := get("size"); v != "" {
		f, err := strconv.ParseFloat(v, 64)
		if err != nil {
			return o, invalidf("size: %v", err)
		}
		o.Size = &f
	}
	if v := get("bold"); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return o, invalidf("bold: %v", err)
		}
		o.Bold = &b
	}
	if v := get("align"); v != "" {
		o.Align = v
	}
	if v := get("dither"); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return o, invalidf("dither: %v", err)
		}
		o.Dither = &b
	}
	ints := map[string]**int{"rotate": &o.Rotate, "scale": &o.Scale, "brightness": &o.Brightness, "darkness": &o.Darkness, "feed": &o.Feed, "chunk": &o.Chunk}
	for name, to := range ints {
		if v := get(name); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil {
				return o, invalidf("%s: %v", name, err)
			}
			*to = &n
		}
	}
	if v := get("delay"); v != "" {
		o.Delay = &v
	}
	return o, nil
}

// Client talks to a mxprintd over HTTP. It is the Printer behind the MCP tools in mxprint-mcp.
type Client struct {
	Base  string // scheme and host of the service, like http://127.0.0.1:8080
	Token string
	HTTP  *http.Client
}

func (c *Client) client() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: 10 * time.Minute}
}

func (c *Client) do(ctx context.Context, method, path string, body any, out any) error {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(c.Base, "/")+path, rd)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	resp, err := c.client().Do(req)
	if err != nil {
		return fmt.Errorf("mxprintd at %s: %w", c.Base, err)
	}
	defer resp.Body.Close()
	if out == nil {
		if resp.StatusCode < 300 {
			return nil
		}
		var r response
		_ = json.NewDecoder(resp.Body).Decode(&r)
		if r.Error != "" {
			return errors.New(r.Error)
		}
		return fmt.Errorf("mxprintd answered %s", resp.Status)
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

// Print sends a job and returns what the service reported.
func (c *Client) Print(ctx context.Context, job Job) (string, error) {
	in := wireJob{Text: job.Text, Name: job.Name, Options: job.Options}
	if len(job.Image) > 0 {
		in.ImageBase64 = base64.StdEncoding.EncodeToString(job.Image)
	}
	var r response
	if err := c.do(ctx, http.MethodPost, "/print", in, &r); err != nil {
		return "", err
	}
	if !r.OK {
		return r.Output, errors.New(r.Error)
	}
	return r.Output, nil
}

// Stats reads the service counters.
func (c *Client) Stats() (Status, error) {
	ctx := context.Background()
	var s Status
	err := c.do(ctx, http.MethodGet, "/healthz", nil, &s)
	return s, err
}
