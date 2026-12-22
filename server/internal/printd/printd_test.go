package printd

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

// newService starts the service on a fake mxprint: a shell script that logs its arguments and
// stdin, and fails the first failures attempts with a connect timeout, as the real printer does
// right after a job.
func newService(t *testing.T, token string, failures int) (*Executor, *httptest.Server, string) {
	t.Helper()
	dir := t.TempDir()
	log, tries, bin := filepath.Join(dir, "calls.log"), filepath.Join(dir, "tries"), filepath.Join(dir, "mxprint")
	script := "#!/bin/sh\necho \"$@\" >> " + log + "\ncat >> " + log + "\n" +
		"n=$(cat " + tries + " 2>/dev/null || echo 0)\nn=$((n+1))\necho $n > " + tries + "\n" +
		"if [ $n -le " + strconv.Itoa(failures) + " ]; then echo 'error: connect: timeout on Connect' >&2; exit 1; fi\n" +
		"echo printed\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	e := New(bin, "MX10")
	e.RetryWait = 10 * time.Millisecond
	srv := httptest.NewServer(Handler(e, token, nil))
	t.Cleanup(srv.Close)
	return e, srv, log
}

func post(t *testing.T, srv *httptest.Server, token string, body string, contentType string) (int, response) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/print", strings.NewReader(body))
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var r response
	if err := json.NewDecoder(resp.Body).Decode(&r); err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, r
}

func calls(t *testing.T, log string) string {
	t.Helper()
	b, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestTextJSON(t *testing.T) {
	_, srv, log := newService(t, "secret", 0)
	code, r := post(t, srv, "secret", `{"text":"hello\nworld","feed":7,"bold":true}`, "application/json")
	if code != 200 || !r.OK || !strings.HasSuffix(r.Output, "printed") {
		t.Fatalf("got %d %+v", code, r)
	}
	if got, want := calls(t, log), "-name MX10 -bold -feed 7 -text -\nhello\nworld"; got != want {
		t.Errorf("mxprint was called with %q, want %q", got, want)
	}
}

func TestFormAndMultipart(t *testing.T) {
	_, srv, log := newService(t, "", 0)
	if code, r := post(t, srv, "", "text=hi&size=24", "application/x-www-form-urlencoded"); code != 200 || !r.OK {
		t.Fatalf("form: got %d %+v", code, r)
	}
	if !strings.Contains(calls(t, log), "-name MX10 -size 24 -text -\nhi") {
		t.Errorf("form: mxprint was called with %q", calls(t, log))
	}

	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	if err := w.WriteField("dither", "false"); err != nil {
		t.Fatal(err)
	}
	f, _ := w.CreateFormFile("image", "logo.png")
	f.Write([]byte("not really a png"))
	w.Close()
	code, r := post(t, srv, "", body.String(), w.FormDataContentType())
	if code != 200 || !r.OK {
		t.Fatalf("multipart: got %d %+v", code, r)
	}
	// The file has to be the last argument: mxprint's flag package stops at the first plain one.
	i := strings.Index(calls(t, log), "-name MX10 -dither=false")
	if i < 0 {
		t.Fatalf("multipart: mxprint was called with %q", calls(t, log))
	}
	args, _, _ := strings.Cut(calls(t, log)[i:], "\n")
	if !regexp.MustCompile(`^-name MX10 -dither=false \S+/mxprint-\d+$`).MatchString(args) {
		t.Errorf("multipart: mxprint was called with %q", args)
	}
}

func TestTransferOptions(t *testing.T) {
	e, srv, log := newService(t, "", 0)
	e.Chunk, e.Delay = 223, "1ms"
	if code, r := post(t, srv, "", `{"text":"hi"}`, "application/json"); code != 200 || !r.OK {
		t.Fatalf("got %d %+v", code, r)
	}
	if got, want := calls(t, log), "-name MX10 -chunk 223 -delay 1ms -text -\nhi"; got != want {
		t.Errorf("mxprint was called with %q, want %q", got, want)
	}

	// A job's own values come last; in mxprint the last flag wins.
	rest := "-chunk 50 -delay 10ms -text -\nhi"
	if code, r := post(t, srv, "", `{"text":"hi","chunk":50,"delay":"10ms"}`, "application/json"); code != 200 || !r.OK {
		t.Fatalf("json with its own values: got %d %+v", code, r)
	}
	if got := calls(t, log); !strings.HasSuffix(got, "-name MX10 -chunk 223 -delay 1ms "+rest) {
		t.Errorf("json with its own values: mxprint was called with %q", got)
	}
	if code, r := post(t, srv, "", "text=hi&chunk=50&delay=10ms", "application/x-www-form-urlencoded"); code != 200 || !r.OK {
		t.Fatalf("form with its own values: got %d %+v", code, r)
	}
	if got := calls(t, log); !strings.HasSuffix(got, "-name MX10 -chunk 223 -delay 1ms "+rest) {
		t.Errorf("form with its own values: mxprint was called with %q", got)
	}
}

func TestRetryThenSuccess(t *testing.T) {
	e, srv, _ := newService(t, "", 2)
	code, r := post(t, srv, "", `{"text":"hi"}`, "application/json")
	if code != 200 || !r.OK {
		t.Fatalf("got %d %+v", code, r)
	}
	if st, _ := e.Stats(); st.Jobs != 1 || st.OK != 1 || st.Failed != 0 {
		t.Errorf("stats %+v", st)
	}
}

func TestPrinterStaysUnreachable(t *testing.T) {
	e, srv, _ := newService(t, "", 99)
	code, r := post(t, srv, "", `{"text":"hi"}`, "application/json")
	if code != 502 || r.OK || !strings.Contains(r.Error, "timeout on Connect") {
		t.Fatalf("got %d %+v", code, r)
	}
	if st, _ := e.Stats(); st.Failed != 1 || st.LastError == "" {
		t.Errorf("stats %+v", st)
	}
}

func TestBadRequests(t *testing.T) {
	_, srv, log := newService(t, "secret", 0)
	for _, c := range []struct{ token, body string }{
		{"wrong", `{"text":"hi"}`},
		{"secret", `{"text":"hi","align":"middle"}`},
		{"secret", `{"feed":-1}`},
		{"secret", `{"text":"hi","chunk":0}`},
		{"secret", `{"text":"hi","delay":"soon"}`},
		{"secret", `{"text":"hi","delay":"-1s"}`},
		{"secret", `{"text":"hi","image_base64":"!!"}`},
		{"secret", `{}`},
		{"secret", `not json`},
	} {
		code, r := post(t, srv, c.token, c.body, "application/json")
		if code != 400 && code != 401 {
			t.Errorf("%s with token %q: got %d %+v", c.body, c.token, code, r)
		}
	}
	if _, err := os.Stat(log); err == nil {
		t.Error("mxprint was run for a request it should never have reached")
	}
}

func TestClient(t *testing.T) {
	_, srv, _ := newService(t, "secret", 0)
	c := &Client{Base: srv.URL, Token: "secret", HTTP: srv.Client()}
	out, err := c.Print(context.Background(), Job{Text: "via the client", Options: Options{Feed: ptr(3)}})
	if err != nil || !strings.HasSuffix(out, "printed") {
		t.Fatalf("got %q, %v", out, err)
	}
	if st, err := c.Stats(); err != nil || st.OK != 1 {
		t.Fatalf("stats %+v, %v", st, err)
	}
	if _, err := (&Client{Base: srv.URL, Token: "nope", HTTP: srv.Client()}).Print(context.Background(), Job{Text: "x"}); err == nil {
		t.Error("a bad token must not print")
	}
}

func ptr[T any](v T) *T { return &v }
