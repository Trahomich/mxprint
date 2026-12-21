// mxprintd prints over the network: it takes text or an image over HTTP and hands each job to
// mxprint, one at a time. It also serves the same printer to AI agents as MCP tools at /mcp.
//
// Every flag can also be set with an environment variable: MXPRINTD_LISTEN, MXPRINTD_TOKEN,
// MXPRINT_BIN, MXPRINTD_PRINTER.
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
	flag.Parse()

	e := printd.New(*bin, *printer)
	tools := mcptools.NewServer(e)
	handler := printd.Handler(e, *token, mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server {
		return tools
	}, nil))

	ln, err := net.Listen("tcp", *listen)
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("mxprintd on http://%s (mxprint %q, printer %q, auth %v)", ln.Addr(), *bin, *printer, *token != "")
	srv := &http.Server{Handler: handler, ReadHeaderTimeout: 10 * time.Second}
	log.Fatal(srv.Serve(ln))
}
