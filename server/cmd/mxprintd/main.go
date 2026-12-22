// mxprintd prints over the network: it takes text or an image over HTTP and hands each job to
// mxprint, one at a time. It also serves the same printer to AI agents as MCP tools at /mcp.
//
// Every flag can also be set with an environment variable: MXPRINTD_LISTEN, MXPRINTD_TOKEN,
// MXPRINT_BIN, MXPRINTD_PRINTER, MXPRINTD_CHUNK, MXPRINTD_DELAY.
//
//	curl -d 'text=Hello' http://127.0.0.1:8080/print
//	curl -F image=@logo.png -F dither=false http://127.0.0.1:8080/print
package main

import (
	"flag"
	"log"
	"net"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"mxprint/server/internal/mcptools"
	"mxprint/server/internal/printd"
)

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func main() {
	listen := flag.String("listen", env("MXPRINTD_LISTEN", "127.0.0.1:8080"), "address to listen on")
	token := flag.String("token", env("MXPRINTD_TOKEN", ""), `secret for the "Authorization: Bearer" header; empty means no auth`)
	bin := flag.String("mxprint", env("MXPRINT_BIN", "mxprint"), "mxprint binary")
	printer := flag.String("name", env("MXPRINTD_PRINTER", ""), "printer Bluetooth name, empty for the mxprint default")
	chunkDefault := 0
	if v, err := strconv.Atoi(os.Getenv("MXPRINTD_CHUNK")); err == nil {
		chunkDefault = v
	}
	chunk := flag.Int("chunk", chunkDefault, "bytes per write for jobs that set none, 0 for mxprint's own choice")
	delay := flag.String("delay", env("MXPRINTD_DELAY", ""), `pause after each write for jobs that set none, such as "10ms"; empty for mxprint's own choice`)
	flag.Parse()
	if *chunk < 0 || (*delay != "" && !isDuration(*delay)) {
		log.Fatalf("-chunk must be 0 or more and -delay a duration such as 10ms, got %d and %q", *chunk, *delay)
	}

	e := printd.New(*bin, *printer)
	e.Chunk, e.Delay = *chunk, *delay
	tools := mcptools.NewServer(e)
	handler := printd.Handler(e, *token, mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server {
		return tools
	}, nil))

	ln, err := net.Listen("tcp", *listen)
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("mxprintd on http://%s (mxprint %q, printer %q, auth %v, chunk %d, delay %q)", ln.Addr(), *bin, *printer, *token != "", *chunk, *delay)
	srv := &http.Server{Handler: handler, ReadHeaderTimeout: 10 * time.Second}
	log.Fatal(srv.Serve(ln))
}

func isDuration(s string) bool {
	d, err := time.ParseDuration(s)
	return err == nil && d >= 0
}
