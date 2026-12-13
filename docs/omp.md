# TokenSaver MCP Server Registration

This document describes how to register and use TokenSaver as an MCP server with any MCP-compatible client (Claude Desktop, Continue, Zed, OMP, etc.).

## Prerequisites

- TokenSaver binary built and available (e.g., `~/tokensaver/tokensaver`)
- An MCP-compatible client that supports stdio transport

## Register TokenSaver as an MCP Server

### Generic Registration (any MCP client)

Add to your client's MCP server configuration:

**JSON format (Claude Desktop, Continue, Zed, etc.):**
```json
{
  "mcpServers": {
    "tokensaver": {
      "command": "~/tokensaver/tokensaver",
      "args": ["serve"],
      "env": {
        "TOKENSAVER_CCR_DB": "~/tokensaver/.tmp/omp-ccr.db",
        "TOKENSAVER_DISABLE_EXEC": "1",
        "TOKENSAVER_LOG_LEVEL": "info"
      }
    }
  }
}
```

**OMP-specific (project-scoped):**
```yaml
# .omp/config.yml in your project directory
mcp:
  servers:
    tokensaver:
      command: "~/tokensaver/tokensaver"
      args: ["serve"]
      env:
        TOKENSAVER_CCR_DB: "~/tokensaver/.tmp/omp-ccr.db"
        TOKENSAVER_DISABLE_EXEC: "1"
        TOKENSAVER_LOG_LEVEL: "info"
```

**Note**: The binary path shown (`~/tokensaver/tokensaver`) is an example. Use the actual path to your built binary.

### Environment Variables

| Variable | Default | Description |
|----------|---------|-------------|
| `TOKENSAVER_CCR_DB` | `~/.tokensaver/ccr.db` | Recovery database path |
| `TOKENSAVER_DISABLE_EXEC` | `1` | Disable command execution (1=disabled, 0=enabled) |
| `TOKENSAVER_LOG_LEVEL` | `info` | Log level (debug, info, warn, error) |
| `TOKENSAVER_CCR_MAX_BYTES` | `536870912` | Max storage bytes (512 MiB) |

## Verify Registration

Start your MCP client and verify the tools are available:
- `tokensaver_compress` — Compress a payload
- `tokensaver_retrieve` — Retrieve original by handle
- `tokensaver_filter` — Apply filter pack
- `tokensaver_stats` — Show statistics

## Project Isolation

To scope TokenSaver to a specific project:
- Set `TOKENSAVER_CCR_DB` to a project-local path (e.g., `~/myproject/.tokensaver/ccr.db`)
- The recovery database is isolated per project — handles from one project don't resolve in another
- Database file permissions: 0600 (owner read/write only)
- Never commit the database (add `.tmp/` or `.tokensaver/` to `.gitignore`)

## Usage

Once registered, the model will automatically choose when to call TokenSaver tools based on context. You can also explicitly request compression:

> "Please compress this large JSON output using tokensaver"

The model will call `tokensaver_compress`, receive a recovery handle, and can later retrieve the exact original using `tokensaver_retrieve`.

### How It Works

**Handles Are Identifiers, Not Permissions**
- A recovery handle (e.g., `tsr_abc123...`) is just an identifier
- Anyone with local filesystem access and the handle can retrieve the payload
- Handles do NOT encode authorization — treat them as references, not capabilities
- The model must choose to call the tools; they are not invoked automatically

**Per-Project Recovery Database**
Each project gets its own CCR database at the path specified by `TOKENSAVER_CCR_DB`.

**Recovery Database Security**
- Database file permissions: 0600 (owner read/write only)
- Never committed to git
- Hash-verified on every read — corruption detected immediately
- Byte payloads never expire by default; typed objects can have TTL

## Example Workflow

1. Model calls `tokensaver_compress` with a large command output
2. Server returns compressed output + `recovery_handle` (e.g., `tsr_abc123...`)
3. Model continues with compressed context
4. Later, if original needed, model calls `tokensaver_retrieve` with the handle
5. Server returns byte-exact original (SHA-256 verified)

Token counts are always labelled `inferred` (local o200k_base estimate).

## Removing the Registration

To remove TokenSaver from your MCP client:
1. Remove the server entry from your client's MCP configuration
2. Optionally delete the recovery database: `rm -f ~/tokensaver/.tmp/omp-ccr.db`
3. Restart your MCP client

## Troubleshooting

### Tools not appearing
- Verify the binary path is correct and executable
- Check environment variables are set properly
- Restart your MCP client

### "storage identity changed" error
- The CCR database file was replaced or corrupted
- Delete the database: `rm -f ~/tokensaver/.tmp/omp-ccr.db`
- Restart your MCP client (will create fresh database)

### Permission denied
- Ensure the database directory exists and is writable
- Check `TOKENSAVER_CCR_DB` path is writable