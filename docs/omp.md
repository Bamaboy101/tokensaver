# TokenSaver OMP Integration

This document describes how to register and use TokenSaver as a project-scoped MCP server in OMP.

## Prerequisites

- TokenSaver binary built and available at `~/tokensaver/tokensaver`
- OMP installed and configured

## Register TokenSaver as Project-Scoped MCP Server

### 1. Back up OMP config

```bash
cp ~/.config/omp/mcp_servers.json ~/.config/omp/mcp_servers.json.backup.$(date +%s)
```

### 2. Add project-scoped server registration

Edit `~/.config/omp/mcp_servers.json` and add under the `project_servers` key (or create if it doesn't exist):

```json
{
  "project_servers": {
    "~/tokensaver": {
      "tokensaver": {
        "command": "/Users/rimshamalik/tokensaver/tokensaver",
        "args": ["serve"],
        "env": {
          "TOKENTSAVER_CCR_DB": "/Users/rimshamalik/tokensaver/.tmp/omp-ccr.db",
          "TOKENTSAVER_DISABLE_EXEC": "1",
          "TOKENTSAVER_LOG_LEVEL": "info"
        }
      }
    }
  }
}
```

**Important notes:**
- The server is scoped to `~/tokensaver` only — it will NOT be available in other projects (including `~/silvermint`)
- `TOKENTSAVER_CCR_DB` points to a project-local recovery database
- `TOKENTSAVER_DISABLE_EXEC=1` ensures no command execution (security)
- Recovery database files get permissions 0600 and are never committed

### 3. Verify registration

Start an OMP session in `~/tokensaver`:

```bash
cd ~/tokensaver
omp
```

In the OMP session, the TokenSaver tools should be available:
- `tokensaver_compress` — Compress a payload
- `tokensaver_retrieve` — Retrieve original by handle
- `tokensaver_filter` — Apply filter pack
- `tokensaver_stats` — Show statistics

### 4. Verify isolation

Start an OMP session OUTSIDE `~/tokensaver` (e.g., in `~/silvermint` or any other directory):

```bash
cd ~/silvermint
omp
```

The TokenSaver tools should NOT be listed.

## Usage in OMP Session

Once registered, the model will automatically choose when to call TokenSaver tools based on context. You can also explicitly request compression:

> "Please compress this large JSON output using tokensaver"

The model will call `tokensaver_compress`, receive a recovery handle, and can later retrieve the exact original using `tokensaver_retrieve`.

## How It Works

### Handles Are Identifiers, Not Permissions

- A recovery handle (e.g., `tsr_abc123...`) is just an identifier
- Anyone with local filesystem access and the handle can retrieve the payload
- Handles do NOT encode authorization — treat them as references, not capabilities
- The model must choose to call the tools; they are not invoked automatically

### Per-Project Recovery Database

Each project gets its own CCR database:
- `~/tokensaver/.tmp/omp-ccr.db` for the tokensaver project
- Other projects can have their own databases at different paths
- This ensures isolation — handles from one project don't resolve in another

### Recovery Database Security

- Database file permissions: 0600 (owner read/write only)
- Never committed to git (add `.tmp/` to `.gitignore`)
- Hash-verified on every read — corruption detected immediately
- Byte payloads never expire by default; typed objects can have TTL

## Removing the Registration

To remove TokenSaver from OMP:

1. Edit `~/.config/omp/mcp_servers.json` and remove the `~/tokensaver` entry from `project_servers`
2. Optionally delete the recovery database: `rm -f ~/tokensaver/.tmp/omp-ccr.db`
3. Restart OMP sessions

## Troubleshooting

### Tools not appearing
- Verify you're in `~/tokensaver` (or a subdirectory)
- Check `~/.config/omp/mcp_servers.json` has correct path
- Restart OMP session

### "storage identity changed" error
- The CCR database file was replaced or corrupted
- Delete the database: `rm -f ~/tokensaver/.tmp/omp-ccr.db`
- Restart OMP session (will create fresh database)

### Permission denied
- Ensure `~/.tokensaver` directory exists and is writable
- Check `TOKENTSAVER_CCR_DB` path is writable

## Configuration Reference

| Environment Variable | Default | Description |
|---------------------|---------|-------------|
| `TOKENTSAVER_CCR_DB` | `~/.tokensaver/ccr.db` | Recovery database path |
| `TOKENTSAVER_DISABLE_EXEC` | `1` | Disable command execution (1=disabled) |
| `TOKENTSAVER_LOG_LEVEL` | `info` | Log level (debug, info, warn, error) |
| `TOKENTSAVER_CCR_MAX_BYTES` | `536870912` | Max storage bytes (512 MiB) |
| `TOKENTSAVER_LOG_LEVEL` | `info` | stderr log level |

## Example Workflow

1. Model calls `tokensaver_compress` with a large command output
2. Server returns compressed output + `recovery_handle` (e.g., `tsr_abc123...`)
3. Model continues with compressed context
4. Later, if original needed, model calls `tokensaver_retrieve` with the handle
5. Server returns byte-exact original (SHA-256 verified)

Token counts are always labelled `inferred` (local o200k_base estimate).