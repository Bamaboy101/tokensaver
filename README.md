# TokenSaver

TokenSaver is an early stage MCP (Model Context Protocol) server, written in Go, that shrinks large text payloads before they reach an LLM and keeps a local copy of the original when a lossy step was used.

<picture><source media="(prefers-color-scheme: dark)" srcset="docs/diagrams/architecture-dark.svg"><img src="docs/diagrams/architecture-light.svg" alt="Architecture diagram: an MCP caller or the client CLI talks to the MCP server, which passes input to the engine. The engine uses a detector, a method registry, a token counter and a recovery store backed by a SQLite file."></picture>

[Explore interactively](https://bamaboy101.github.io/tokensaver/architecture.html)

> [!WARNING]
> Not every change can be undone. Some steps that are marked lossless still remove text (repeated lines, leading numbers), and no recovery handle is created for them. See [What gets a recovery handle](#what-gets-a-recovery-handle).

## Contents

* [What it does](#what-it-does)
* [Quick start](#quick-start)
* [Use with an MCP client](#use-with-an-mcp-client)
* [Configuration](#configuration)
* [How it works](#how-it-works)
* [Security notes](#security-notes)
* [Project layout](#project-layout)
* [Status and next steps](#status-and-next-steps)

## What it does

| Area | Today |
|---|---|
| Compression | 13 transforms chosen by detected content type: ANSI and progress bar stripping, line dedup, JSON minify, JSON skeleton, test report, log, diff and terminal trimming |
| Exact recovery | When the last applied step is lossy, the original is saved in SQLite under a `tsr_` handle and checked against its SHA256 hash when read back |
| MCP tools | `tokensaver_compress`, `tokensaver_retrieve`, `tokensaver_filter`, `tokensaver_stats` |
| Transports | JSON RPC over stdio (`serve`) or HTTP POST (`-http`) |
| Token counts | A bytes divided by four estimate, labelled `inferred`. The o200k_base file is embedded but not yet used to tokenize |
| Command execution | None. The server has no tool that runs commands |

## Quick start

You need Go 1.27.5 (the version in `go.mod`). The first build downloads Go modules. These commands were run in a fresh clone on macOS (x86_64):

```bash
git clone https://github.com/Bamaboy101/tokensaver
cd tokensaver
go build -o tokensaver ./cmd/tokensaver
export TOKENSAVER_CCR_DB="$PWD/.tmp/ccr.db"
go test ./...
./tokensaver version
```

The export keeps the tests and the examples below away from your default database in `~/.tokensaver`.

Compress a small JSON payload. The server reads one request per line on stdin:

```bash
echo '{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"tokensaver_compress","arguments":{"input":"{\"users\":[{\"id\":1,\"name\":\"Alice\"},{\"id\":2,\"name\":\"Bob\"}]}"}}}' | ./tokensaver serve
```

The reply holds the key structure of the JSON, the method `json_skeleton` and a `recovery_handle`. Ask for the original with that handle:

```bash
echo '{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"tokensaver_retrieve","arguments":{"recovery_handle":"tsr_5dabbe3b77e61f704671b8c03bb4a1f9"}}}' | ./tokensaver serve
```

Optional HTTP mode, bound to your own machine only:

```bash
./tokensaver -http 127.0.0.1:18765 &
SERVER_PID=$!
sleep 2
curl -s -X POST http://127.0.0.1:18765/mcp -d '{"jsonrpc":"2.0","id":1,"method":"tools/list"}'
kill $SERVER_PID
```

## Use with an MCP client

**Not verified with any MCP client application.** The server currently returns tool results as a plain JSON object, not inside the `content` array that the MCP specification describes, so a client that follows the specification may not display them.

```json
{
  "mcpServers": {
    "tokensaver": {
      "command": "/absolute/path/to/tokensaver",
      "args": ["serve"],
      "env": {
        "TOKENSAVER_CCR_DB": "/absolute/path/to/ccr.db"
      }
    }
  }
}
```

Use absolute paths: the server does not expand `~`. Restart your MCP client after editing its configuration. More notes are in [docs/omp.md](docs/omp.md).

The intended flow once registered:

> "Please compress this large JSON output using tokensaver"

The model calls `tokensaver_compress`, keeps working with the shorter output, and calls `tokensaver_retrieve` with the handle if it needs the original.

The bundled CLI (`./tokensaver client --server "./tokensaver serve" list-tools`) prints the tool list but then does not exit. Its `compress` and `stats` subcommands printed no result in testing.

## Configuration

| Environment variable | Default | Effect |
|---|---|---|
| `TOKENSAVER_CCR_DB` | `~/.tokensaver/ccr.db` | Recovery database path |
| `TOKENSAVER_DISABLE_EXEC` | `1` | None today. Command execution does not exist, and the server is always built with it disabled |
| `TOKENSAVER_LOG_LEVEL` | `info` | None today. The server does not read it |
| `TOKENSAVER_CCR_MAX_BYTES` | `536870912` | None today. The store budget is fixed at 512 MiB |

## How it works

<picture><source media="(prefers-color-scheme: dark)" srcset="docs/diagrams/sequence-dark.svg"><img src="docs/diagrams/sequence-light.svg" alt="Sequence diagram: a compress call runs through server, engine and methods, saves the original only when the last step is lossy, returns the original input if saving fails, and a later retrieve call checks the SHA256 hash before returning bytes."></picture>

[Explore interactively](https://bamaboy101.github.io/tokensaver/sequence.html)

### What gets a recovery handle

| Situation | What you get back |
|---|---|
| The last applied step is marked lossy and the save succeeds | Shortened output plus a handle |
| The last applied step is marked lossy and the save fails | Your input unchanged, no handle |
| Only other steps changed the text | Changed output, **no handle** |
| Nothing changed | Your input unchanged, no handle |

Examples seen in testing: the input lines `retry`, `retry`, `retry`, `2026 12 items` came back as `retry`, `12 items`, with no handle. With content type `code`, the text is wrapped in a `<<TOON:...>>` marker and gets longer.

<details>
<summary><b>MCP server</b> (<code>internal/mcp/server</code>)</summary>

Handles `initialize`, `ping`, `tools/list` and `tools/call`. The stdio loop writes protocol replies to stdout and logs to stderr. HTTP mode accepts POST on `/mcp` and reads at most 16 MiB per request.
</details>

<details>
<summary><b>Engine</b> (<code>internal/engine/engine.go</code>)</summary>

Rejects input above 16 MiB, detects the content type, runs that type's steps in a fixed order and saves the original before returning lossy output. `tokensaver_filter` currently runs the same compress path, using `kind` as the content type and ignoring `command`.
</details>

<details>
<summary><b>Detector</b> (<code>internal/engine/detector.go</code>)</summary>

Pattern based guesses. Two limits to know about: JSON is only recognised when it sits on one line, and the test report pattern matches any text containing `ok`, `pass` or `fail`, even inside a longer word. A small pretty printed JSON file containing the word `book` was treated as a test report and passed through unchanged. You can force a type with `content_type`.
</details>

<details>
<summary><b>Methods</b> (<code>internal/engine/methods.go</code>)</summary>

Eight steps are marked lossless (`strip_ansi`, `strip_progress`, `dedup_lines`, `strip_line_numbers`, `json_minify`, `toon_encode`, `toon_decode`, `lockfile_trim`) and five lossy (`json_skeleton`, `test_failures_only`, `log_group`, `diff_compact`, `terminal_summary`). The label does not guarantee that a step keeps every byte. `force_lossless` skips the five lossy steps, but the other eight can still remove text.
</details>

<details>
<summary><b>Recovery store</b> (<code>internal/ccr/store.go</code>)</summary>

A SQLite database. The handle is `tsr_` plus the first 16 bytes of the SHA256 hash of the original. Reads recompute the hash and fail on a mismatch. When the 512 MiB budget is full, the least read and oldest entries are deleted, so their handles stop working. The `query` argument of `tokensaver_retrieve` is accepted but returns the whole original. The store records the identity of its database file and refuses to open it if the file was swapped.
</details>

<details>
<summary><b>Token counter</b> (<code>internal/core/tokens.go</code>)</summary>

Estimates one token per four bytes. Treat `tokens_before`, `tokens_after` and `ratio` as rough guides, not billing figures. Session statistics reset each time the server process starts.
</details>

## Security notes

* A recovery handle is an identifier, not a permission. Anyone who can reach the server or read the database can recover the payload.
* The database holds your original payloads without encryption. The code creates a missing parent folder with mode `0700` but does not set the file mode itself (the new file was `0644` in testing). Keep it in a private folder and never commit it.
* HTTP mode has no authentication. Bind it to `127.0.0.1` only.
* To keep projects separate, set a different `TOKENSAVER_CCR_DB` per project. Without it, all projects share one database.

## Project layout

| Path | Contents |
|---|---|
| `cmd/tokensaver` | Command line entry point and client CLI |
| `internal/engine` | Detection, transforms, compression flow |
| `internal/ccr` | SQLite recovery store |
| `internal/core` | Shared types, handle parsing, token estimate |
| `internal/mcp` | MCP server and stdio client |
| `docs` | Planning documents and MCP registration notes |
| `scripts`, `test_*.sh` | Helper scripts. The shell tests expect the repo at `~/tokensaver`, two of them delete `~/.tokensaver/ccr.db`, and they were not run |

## Status and next steps

Version `0.1.0-dev`. `go test ./...` passes; the server and client packages have no tests. The documents in `docs` describe the plan, and much of it is not built: filter packs, pipeline policy, a gateway, extra recall providers and narrowed retrieval.

Gaps worth fixing next:

1. Return tool results in the MCP `content` array.
2. Create a handle whenever the output differs from the input.
3. Make the client CLI exit and print results.
4. Recognise multi line JSON and tighten the test report pattern.
5. Set the database file mode to `0600` and read the documented environment variables.
6. Replace the byte estimate with a real o200k_base tokenizer.

## Testing

```bash
go test ./...
```

## Contributing

Issues and PRs welcome. Please ensure:
- All tests pass (`go test ./...`)
- Code is formatted (`gofmt`)
- No non-permissive dependencies added

## License

Apache License 2.0, see [LICENSE](LICENSE) and [NOTICE](NOTICE).
