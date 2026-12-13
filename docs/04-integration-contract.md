# 04 — Integration Contract (proposed)

Status: proposed, awaiting owner approval. This is the contract other systems will code against.

## 1. Product surface

```
tokensaver serve                 # run the MCP server (stdio by default; --http for loopback)
tokensaver client list-tools     # client against a running server
tokensaver client compress ...   # client-side compress call
tokensaver client retrieve ...   # client-side exact recovery
tokensaver client filter ...     # client-side filter call
tokensaver stats                 # local session/store counters
tokensaver benchmark ...         # measured runs over the fixture corpus
```

Library embedding:
- Go: `github.com/<owner>/tokensaver/core`, `.../mcp/client`, `.../mcp/server`.
- Python: `tokensaver` PyPI wrapper over the binary/protocol.
- TypeScript: `tokensaver` npm wrapper over the binary/protocol.

## 2. MCP tool schemas (proposed)

### `tokensaver_compress`

Input:

| Field | Type | Required | Meaning |
|---|---|---|---|
| `input` | string | yes | Payload to compress |
| `content_type` | string | no | Force a detector type; omit to auto-detect |
| `query` | string | no | Bias query-aware recovery/selection toward relevant records |
| `policy` | string | no | Named pipeline policy; omit for default |
| `force_lossless` | boolean | no | Disallow lossy transforms even when smaller |

Output (JSON text content):

```json
{
  "output": "…",
  "content_type": "json",
  "method": "json.skeleton",
  "ratio": 0.71,
  "tokens_before": 1234,
  "tokens_after": 358,
  "basis": "inferred",
  "token_count_basis": "o200k_base",
  "recovery_handle": "tsr_0123456789abcdef0123456789abcdef",
  "recovery_required": true
}
```

Rules:
- Incompressible, malformed, not-smaller, or store-failed ⇒ `output` is byte-identical to `input`, `ratio` is `0`, `recovery_handle` is `null`, and the call still succeeds.
- `recovery_handle` is non-null only when `output` differs from `input` and the original is durable.
- `basis` is always `inferred` for local counts.

### `tokensaver_retrieve`

Input:

| Field | Type | Required | Meaning |
|---|---|---|---|
| `recovery_handle` | string | yes | `tsr_…` / `tsr://…` / `<<tsr:…>>` / `tsr:…` |
| `query` | string | no | Narrow to whole records relevant to the query |
| `verify_only` | boolean | no | Return handle, byte length, SHA-256 without delivering content |

Output:

```json
{
  "content": "…",
  "byte_length": 4821,
  "sha256": "…",
  "narrowed": false,
  "recovery_verification": {"handle": "tsr_…", "byte_length": 4821, "sha256": "…"}
}
```

Rules:
- No query ⇒ byte-exact original.
- With query ⇒ whole records/rows/lines/paragraphs only; gaps marked `… [tokensaver: non-adjacent] …`; full original when not decomposable.
- Unknown handle ⇒ `isError: true`, code `tsr_unknown_handle`.
- Expired typed object ⇒ `isError: true`, code `tsr_expired_recovery`.
- Corrupt row ⇒ `isError: true`, code `tsr_corrupt_recovery`.

### `tokensaver_filter`

Input:

| Field | Type | Required | Meaning |
|---|---|---|---|
| `input` | string | yes | Captured command/tool output |
| `kind` | string | no | Force a filter family (`git-status`, `test-report`, `log`, …); omit to auto-detect |
| `command` | string | no | Original command string, used by command-specific filters |
| `query` | string | no | Bias line selection |

Output: same shape as `tokensaver_compress`, plus `filter` naming the filter applied.

Rules:
- Filter failure ⇒ original output, `ratio: 0`, `recovery_handle: null`, still a successful call.
- MCP-shaped payloads containing images, embedded resources, or mixed content arrays pass through untouched.

### `tokensaver_stats`

Input: none.

Output:

```json
{
  "requests": 12,
  "compressed": 5,
  "passed_through": 7,
  "tokens_before": 48210,
  "tokens_after": 16002,
  "ratio": 0.668,
  "basis": "inferred",
  "scope": "session",
  "store": {
    "retained_payloads": 5,
    "storage_bytes": 48210,
    "max_storage_bytes": 536870912,
    "integrity": "ok"
  }
}
```

Rules:
- Session counters count every call, including repeats and pass-throughs.
- Store counters count distinct retained payloads, not requests.
- Bases are never merged across scopes.

## 3. Error codes

| Code | Meaning | Surface |
|---|---|---|
| `tsr_unknown_handle` | No such recovery reference | tool error |
| `tsr_expired_recovery` | Typed object expired (tombstone present) | tool error |
| `tsr_corrupt_recovery` | Stored bytes failed hash verification | tool error |
| `tsr_payload_too_large` | Above configured size cap | tool error |
| `tsr_compress_failed` | Engine failure that prevents any result | tool error |
| `tsr_tool_panicked` | Handler panic contained by the server | tool error |
| `-32601` | Unknown JSON-RPC method | protocol error |
| `-32700` | Malformed JSON line | protocol error |
| `-32602` | Invalid params | protocol error |

Content failures never become protocol errors, and protocol errors never masquerade as content results.

## 4. Client API

```go
type Client interface {
    Initialize(ctx context.Context) (ServerInfo, error)
    ListTools(ctx context.Context) ([]Tool, error)
    CallTool(ctx context.Context, name string, args map[string]any) (ToolResult, error)
    Close() error
}

func NewStdio(ctx context.Context, command string, args ...string) (*Client, error)
func NewHTTP(ctx context.Context, endpoint string, opts HTTPOptions) (*Client, error)
func NewInProcess(server *server.Server) (*Client, error)
```

Guarantees:
- `ListTools` result is cached after the first success and can be refreshed explicitly.
- Every call is context-bound and cancellable; cancellation propagates as `notifications/cancelled`.
- Timeouts default: initialize 15 s, call 45 s, response body 32 MiB.
- Transport errors are surfaced; the client never fabricates a tool result.

## 5. Other-system integration patterns

### A. Agent host (Claude Code, Codex, Cursor, Gemini, OpenCode)

Register the server as a local MCP command:

```json
{
  "mcpServers": {
    "tokensaver": {
      "command": "/usr/local/bin/tokensaver",
      "args": ["serve"]
    }
  }
}
```

The host decides when the tools may be called; configure permissions narrowly.

### B. Application embeds the client

```python
from tokensaver import Client

client = Client.stdio("/usr/local/bin/tokensaver", "serve")
result = client.call_tool("tokensaver_compress", {"input": payload})
if result.recovery_handle:
    original = client.call_tool("tokensaver_retrieve", {"recovery_handle": result.recovery_handle})
```

### C. Application embeds the core in-process (Go)

```go
eng := core.New(core.WithRecovery(ccr.Open(path)), core.WithCounter(tokens.Default()))
res := eng.Compress(payload, core.Options{Mode: core.ModeCompress})
```

Same engine, no protocol overhead.

### D. Middleware / proxy usage

An application that already intercepts model traffic can call `tokensaver_compress` as a transform stage and persist the returned handle in its own session map; retrieval is then a local MCP call. The server does not need to sit in the request path.

### E. Shared recovery across systems

Point multiple clients/servers at the same CCR path (`TOKENTSAVER_CCR_DB`). Handles then resolve across processes and across other systems using the same client library.

## 6. Configuration

| Variable | Default | Meaning |
|---|---|---|
| `TOKENTSAVER_CCR_DB` | `~/.tokensaver/ccr.db` | Recovery database path |
| `TOKENTSAVER_CCR_MAX_BYTES` | `536870912` (512 MiB) | Retained payload budget |
| `TOKENTSAVER_CCR_EPHEMERAL` | unset | `1` ⇒ in-memory recovery (no disk) |
| `TOKENTSAVER_HOME` | `~/.tokensaver` | Base directory for state |
| `TOKENTSAVER_LOG_LEVEL` | `info` | stderr log level; stdout stays protocol-only |
| `TOKENTSAVER_HTTP_ADDR` | unset | Loopback bind address for HTTP transport |
| `TOKENTSAVER_PIPELINE` | unset | Path to `pipeline.toml` |
| `TOKENTSAVER_POLICY` | `default` | Named policy used when a call omits `policy` |
| `TOKENTSAVER_DISABLE_EXEC` | `1` by default in v1 | Blocks command execution entirely |

## 7. Versioning and compatibility

- Tool names are stable and case-sensitive; changes are additive within a major version.
- Result JSON is additive-only within a major version; existing fields never change meaning.
- Protocol negotiation never fails on an unknown client version; the server answers with its supported version and the client decides.
- `tokensaver version --json` reports protocol versions, capability manifest hash, and enabled features so other systems can feature-detect (the pattern RTK and Caveman both use).

## 8. What other systems must not assume

- A handle is not an authorization token; anyone with local access and the handle can read the payload.
- Token ratios are not monetary savings; they are local estimates over command/tool output only.
- `verify_only` proves availability now, not indefinite retention.
- A successful compress call does not prove the compressed form is semantically equivalent for the caller's task; whole-unit recovery is the safety net.
