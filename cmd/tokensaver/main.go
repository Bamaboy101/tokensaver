package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/tokensaver/tokensaver/internal/engine"
	"github.com/tokensaver/tokensaver/internal/mcp/server"
)

const version = "0.1.0-dev"

func main() {
	// Handle special subcommands before flag parsing
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "version":
			if len(os.Args) > 2 && os.Args[2] == "--json" {
				fmt.Printf(`{"version":"%s","protocol_versions":["2024-11-05","2025-06-18"],"capabilities":["compress","retrieve","filter","stats"]}`+"\n", version)
				return
			}
			fmt.Println("tokensaver", version)
			return
		case "client":
			if err := runClient(os.Args[2:]); err != nil {
				log.Fatalf("client error: %v", err)
			}
			return
		case "serve":
			// Run as MCP server over stdio
			runServer()
			return
		}
	}

	// Parse flags for HTTP server mode
	var (
		httpAddr    = flag.String("http", "", "Run as MCP server over Streamable HTTP on address (e.g. 127.0.0.1:8080)")
		showVersion = flag.Bool("version", false, "Show version and exit")
		versionJSON = flag.Bool("version-json", false, "Show version as JSON and exit")
	)
	flag.Parse()

	if *showVersion {
		fmt.Println("tokensaver", version)
		return
	}

	if *versionJSON {
		fmt.Printf(`{"version":"%s","protocol_versions":["2024-11-05","2025-06-18"],"capabilities":["compress","retrieve","filter","stats"]}`+"\n", version)
		return
	}

	if *httpAddr != "" {
		runHTTPServer(*httpAddr)
		return
	}

	flag.Usage()
	os.Exit(1)
}

func runServer() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	// Initialize engine with CCR
	eng, err := engine.New()
	if err != nil {
		log.Fatalf("engine init: %v", err)
	}
	defer eng.Close()

	// Create MCP server
	srv := server.New(eng, server.Options{
		Version:     version,
		DisableExec: true, // TOKENSAVER_DISABLE_EXEC=1 by default
	})

	if err := srv.RunStdio(ctx); err != nil {
		log.Fatalf("server error: %v", err)
	}
}

func runHTTPServer(addr string) {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	eng, err := engine.New()
	if err != nil {
		log.Fatalf("engine init: %v", err)
	}
	defer eng.Close()

	srv := server.New(eng, server.Options{
		Version:     version,
		DisableExec: true,
	})

	if err := srv.RunHTTP(ctx, addr); err != nil {
		log.Fatalf("server error: %v", err)
	}
}