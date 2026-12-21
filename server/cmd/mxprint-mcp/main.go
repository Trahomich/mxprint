// mxprint-mcp exposes a running mxprintd to an AI agent as MCP tools over stdio.
//
// Register it with an MCP client as the command "mxprint-mcp", with MXPRINT_URL pointing at the
// service and MXPRINT_TOKEN equal to its token, if it has one.
package main

import (
	"context"
	"flag"
	"log"
	"os"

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
	url := flag.String("url", env("MXPRINT_URL", "http://127.0.0.1:8080"), "mxprintd address (MXPRINT_URL)")
	token := flag.String("token", env("MXPRINT_TOKEN", ""), "the service's token, if it has one (MXPRINT_TOKEN)")
	flag.Parse()
	log.SetOutput(os.Stderr)

	client := &printd.Client{Base: *url, Token: *token}
	if err := mcptools.NewServer(client).Run(context.Background(), &mcp.StdioTransport{}); err != nil {
		log.Fatal(err)
	}
}
