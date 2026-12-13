package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"strings"

	"github.com/tokensaver/tokensaver/internal/mcp/client"
)

func runClient(args []string) error {
	fs := flag.NewFlagSet("client", flag.ExitOnError)
	var (
		serverCmd = fs.String("server", "", "Server command to run (required)")
	)
	fs.Parse(args)

	if fs.NArg() < 1 {
		printClientUsage()
		os.Exit(1)
	}

	subcmd := fs.Arg(0)
	subArgs := fs.Args()[1:]

	ctx := context.Background()

	// Parse server command - require it to be provided
	if *serverCmd == "" {
		return fmt.Errorf("--server is required")
	}
	parts := strings.Fields(*serverCmd)
	if len(parts) == 0 {
		return fmt.Errorf("empty server command")
	}
	cmd := parts[0]
	cmdArgs := parts[1:]

	cli, err := client.NewStdio(ctx, cmd, cmdArgs...)
	if err != nil {
		return fmt.Errorf("client connect: %w", err)
	}
	defer cli.Close()

	info, err := cli.Initialize(ctx)
	if err != nil {
		return fmt.Errorf("initialize: %w", err)
	}
	log.Printf("Connected to %s %s", info.Name, info.Version)

	switch subcmd {
	case "list-tools":
		return clientListTools(ctx, cli)
	case "compress":
		return clientCompress(ctx, cli, subArgs)
	case "retrieve":
		return clientRetrieve(ctx, cli, subArgs)
	case "filter":
		return clientFilter(ctx, cli, subArgs)
	case "stats":
		return clientStats(ctx, cli, subArgs)
	default:
		return fmt.Errorf("unknown subcommand: %s", subcmd)
	}
}

func printClientUsage() {
	fmt.Print(`tokensaver client <subcommand> [options]

Subcommands:
  list-tools           List available tools
  compress [options]   Compress a payload
  retrieve [options]   Retrieve original by handle
  filter [options]     Apply filter pack
  stats [options]      Show statistics

Options for compress:
  --file <path>        Input file (default: stdin)
  --type <type>        Force content type
  --query <query>      Query for recovery bias
  --policy <name>      Pipeline policy
  --lossless           Force lossless only

Options for retrieve:
  --handle <handle>    Recovery handle (required)
  --query <query>      Narrow to relevant records
  --verify             Verify only (no content)

Options for filter:
  --file <path>        Input file (default: stdin)
  --kind <kind>        Filter family
  --command <cmd>      Original command
  --query <query>      Bias line selection

Options for stats:
  --scope <scope>      session or store (default: session)

Global options:
  --server <cmd>       Server command (default: "tokensaver serve")
`)
}

func clientListTools(ctx context.Context, cli client.Client) error {
	tools, err := cli.ListTools(ctx)
	if err != nil {
		return err
	}
	for _, t := range tools {
		fmt.Printf("%s: %s\n", t.Name, t.Description)
	}
	return nil
}

func clientCompress(ctx context.Context, cli client.Client, args []string) error {
	fs := flag.NewFlagSet("compress", flag.ExitOnError)
	var (
		filePath    = fs.String("file", "", "Input file (default: stdin)")
		contentType = fs.String("type", "", "Force content type")
		query       = fs.String("query", "", "Query for recovery bias")
		policy      = fs.String("policy", "", "Pipeline policy")
		forceLossless = fs.Bool("lossless", false, "Force lossless only")
	)
	fs.Parse(args)

	var input []byte
	var err error
	if *filePath != "" {
		input, err = os.ReadFile(*filePath)
	} else {
		input, err = io.ReadAll(os.Stdin)
	}
	if err != nil {
		return err
	}

	result, err := cli.CallTool(ctx, "tokensaver_compress", map[string]any{
		"input":           string(input),
		"content_type":    *contentType,
		"query":           *query,
		"policy":          *policy,
		"force_lossless":  *forceLossless,
	})
	if err != nil {
		return err
	}

	if result.IsError {
		return fmt.Errorf("tool error: %s", result.Error.Message)
	}

	// Parse result
	for _, c := range result.Content {
		if c.Type == "text" {
			var data map[string]any
			json.Unmarshal([]byte(c.Text), &data)
			printCompressResult(data)
			break
		}
	}
	return nil
}

func printCompressResult(data map[string]any) {
	fmt.Printf("Method: %v\n", data["method"])
	fmt.Printf("Ratio: %.2f%%\n", data["ratio"].(float64)*100)
	fmt.Printf("Tokens before: %v (inferred)\n", data["tokens_before"])
	fmt.Printf("Tokens after: %v (inferred)\n", data["tokens_after"])
	fmt.Printf("Basis: %v\n", data["basis"])
	fmt.Printf("Token count basis: %v\n", data["token_count_basis"])
	if h, ok := data["recovery_handle"].(string); ok && h != "" {
		fmt.Printf("Recovery handle: %s\n", h)
	}
}

func clientRetrieve(ctx context.Context, cli client.Client, args []string) error {
	fs := flag.NewFlagSet("retrieve", flag.ExitOnError)
	var (
		handle = fs.String("handle", "", "Recovery handle (required)")
		query  = fs.String("query", "", "Narrow to relevant records")
		verify = fs.Bool("verify", false, "Verify only")
	)
	fs.Parse(args)

	if *handle == "" {
		return fmt.Errorf("--handle is required")
	}

	result, err := cli.CallTool(ctx, "tokensaver_retrieve", map[string]any{
		"recovery_handle": *handle,
		"query":           *query,
		"verify_only":     *verify,
	})
	if err != nil {
		return err
	}

	if result.IsError {
		return fmt.Errorf("tool error: %s", result.Error.Message)
	}

	for _, c := range result.Content {
		if c.Type == "text" {
			var data map[string]any
			json.Unmarshal([]byte(c.Text), &data)
			if *verify {
				if v, ok := data["recovery_verification"].(map[string]any); ok {
					fmt.Printf("Handle: %v\n", v["handle"])
					fmt.Printf("Byte length: %v\n", v["byte_length"])
					fmt.Printf("SHA-256: %v\n", v["sha256"])
				}
			} else {
				fmt.Println(data["content"])
			}
			break
		}
	}
	return nil
}

func clientFilter(ctx context.Context, cli client.Client, args []string) error {
	fs := flag.NewFlagSet("filter", flag.ExitOnError)
	var (
		filePath = fs.String("file", "", "Input file (default: stdin)")
		kind     = fs.String("kind", "", "Filter family")
		command  = fs.String("command", "", "Original command")
		query    = fs.String("query", "", "Bias line selection")
	)
	fs.Parse(args)

	var input []byte
	var err error
	if *filePath != "" {
		input, err = os.ReadFile(*filePath)
	} else {
		input, err = io.ReadAll(os.Stdin)
	}
	if err != nil {
		return err
	}

	result, err := cli.CallTool(ctx, "tokensaver_filter", map[string]any{
		"input":    string(input),
		"kind":     *kind,
		"command":  *command,
		"query":    *query,
	})
	if err != nil {
		return err
	}

	if result.IsError {
		return fmt.Errorf("tool error: %s", result.Error.Message)
	}

	for _, c := range result.Content {
		if c.Type == "text" {
			var data map[string]any
			json.Unmarshal([]byte(c.Text), &data)
			fmt.Println(data["output"])
			break
		}
	}
	return nil
}

func clientStats(ctx context.Context, cli client.Client, args []string) error {
	fs := flag.NewFlagSet("stats", flag.ExitOnError)
	var scope = fs.String("scope", "session", "session or store")
	fs.Parse(args)

	result, err := cli.CallTool(ctx, "tokensaver_stats", map[string]any{
		"scope": *scope,
	})
	if err != nil {
		return err
	}

	if result.IsError {
		return fmt.Errorf("tool error: %s", result.Error.Message)
	}

	for _, c := range result.Content {
		if c.Type == "text" {
			var data map[string]any
			json.Unmarshal([]byte(c.Text), &data)
			printStats(data)
			break
		}
	}
	return nil
}

func printStats(data map[string]any) {
	fmt.Printf("Requests: %v\n", data["requests"])
	fmt.Printf("Compressed: %v\n", data["compressed"])
	fmt.Printf("Passed through: %v\n", data["passed_through"])
	fmt.Printf("Tokens before: %v (inferred)\n", data["tokens_before"])
	fmt.Printf("Tokens after: %v (inferred)\n", data["tokens_after"])
	fmt.Printf("Ratio: %.2f%%\n", data["ratio"].(float64)*100)
	fmt.Printf("Basis: %v\n", data["basis"])
	fmt.Printf("Scope: %v\n", data["scope"])
	if store, ok := data["store"].(map[string]any); ok {
		fmt.Printf("Store retained: %v\n", store["retained_payloads"])
		fmt.Printf("Store bytes: %v\n", store["storage_bytes"])
		fmt.Printf("Store max bytes: %v\n", store["max_storage_bytes"])
		fmt.Printf("Store integrity: %v\n", store["integrity"])
	}
}

func verifySHA256(original, handle string) error {
	// This would be called after retrieve to verify
	fmt.Println("Verification: use 'tokensaver client retrieve --handle <handle> --verify' to get SHA-256")
	return nil
}

// verifySHA256File verifies the SHA-256 of a file matches the handle
func verifySHA256File(filepath, handle string) error {
	data, err := os.ReadFile(filepath)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(data)
	handlePrefix := "tsr_" + hex.EncodeToString(sum[:16])
	if handlePrefix != handle {
		return fmt.Errorf("SHA-256 mismatch: expected %s, got %s", handlePrefix, handle)
	}
	fmt.Println("SHA-256 verified: OK")
	return nil
}