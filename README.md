# TokenSaver

TokenSaver is an open-source MCP (Model Context Protocol) server that compresses large text payloads and enables exact byte-for-byte recovery. It reduces token usage when passing large command outputs, logs, or JSON data to LLMs, while preserving the ability to retrieve the original content when needed.

## Features

- **Compression**: Lossless (deduplication, whitespace normalization, JSON skeleton) and lossy (head-tail sampling, structural preservation, char window) methods
- **Exact Recovery**: Content-addressed storage with SHA-256 verification — every retrieved payload matches the original byte-for-byte
- **MCP Integration**: Exposes 4 tools via stdio transport (`tokensaver_compress`, `tokensaver_retrieve`, `tokensaver_filter`, `tokensaver_stats`)
- **Project Isolation**: Each project uses its own recovery database; handles don't cross project boundaries
- **Security First**: Command execution disabled by default (`TOKENSAVER_DISABLE_EXEC=1`), database files 0600 permissions

## Quick Start

### Build

```bash
git clone https://github.com/your-org/tokensaver
cd tokensaver
go build -o tokensaver ./cmd/tokensaver
```

### Run Standalone (JSON-RPC over stdio)

```bash
# Start server
./tokensaver serve

# In another terminal, send JSON-RPC requests
echo '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05","clientId":"test","capabilities":{}}}' | ./tokensaver serve
```

### Register with an MCP Client

Add to your MCP client configuration (Claude Desktop, Continue, Zed, etc.):

```json
{
  "mcpServers": {
    "tokensaver": {
      "command": "~/tokensaver/tokensaver",
      "args": ["serve"],
      "env": {
        "TOKENSAVER_CCR_DB": "~/.tokensaver/ccr.db",
        "TOKENSAVER_DISABLE_EXEC": "1",
        "TOKENSAVER_LOG_LEVEL": "info"
      }
    }
  }
}
```

Then restart your MCP client. The following tools will be available:
- `tokensaver_compress` — Compress a payload, returns compressed output + recovery handle
- `tokensaver_retrieve` — Retrieve exact original by recovery handle
- `tokensaver_filter` — Apply filter pack to captured command/tool output
- `tokensaver_stats` — Show session and store statistics

## Configuration

| Environment Variable | Default | Description |
|---------------------|---------|-------------|
| `TOKENSAVER_CCR_DB` | `~/.tokensaver/ccr.db` | Recovery database path |
| `TOKENSAVER_DISABLE_EXEC` | `1` | Disable command execution (1=disabled, 0=enabled) |
| `TOKENSAVER_LOG_LEVEL` | `info` | Log level (debug, info, warn, error) |
| `TOKENSAVER_CCR_MAX_BYTES` | `536870912` | Max storage bytes (512 MiB) |

## Usage Example

Once registered with your MCP client, you can use it naturally:

> "Please compress this large JSON output using tokensaver"

The model will:
1. Call `tokensaver_compress` with the payload
2. Receive compressed output + `recovery_handle` (e.g., `tsr_abc123...`)
3. Continue with the compressed context
4. Later, if the original is needed, call `tokensaver_retrieve` with the handle
5. Get back the byte-exact original (SHA-256 verified)

Token counts are always labelled `inferred` (local o200k_base estimate).

## Architecture

```
┌─────────────┐     ┌──────────────┐     ┌────────────────┐
│ MCP Client  │────▶│ TokenSaver   │────▶│ CCR SQLite     │
│ (any)       │     │ Server       │     │ Store          │
└─────────────┘     │ (Go)         │     │ (tsr_ handles) │
                    └──────────────┘     └────────────────┘
                           │
                    ┌──────┴──────┐
                    ▼             ▼
              Lossless       Lossy
              Methods        Methods
              (RLE,          (Head-tail,
               Dedup,        Skeleton,
               Whitespace)   Char Window)
```

## License

Apache License 2.0 — see [LICENSE](LICENSE) and [NOTICE](NOTICE).

## Testing

```bash
go test ./...
```

## Contributing

Issues and PRs welcome. Please ensure:
- All tests pass (`go test ./...`)
- Code is formatted (`gofmt`)
- No non-permissive dependencies added