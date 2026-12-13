# 03 — Implementation Roadmap

Status: proposed, awaiting owner approval. Nothing below has been built yet.

## Milestone overview

| M | Milestone | Outcome | Depends on |
|---|---|---|---|
| M0 | Baseline & governance | Pinned upstream revisions, licence/NOTICE bundle, benchmark corpus, project skeleton | — |
| M1 | Core contracts | `core` interfaces: detector, method, chain, token counter, recovery provider, policy | M0 |
| M2 | Engine + recovery | Detection, method registry, token counting, CCR store, lossless transforms | M1 |
| M3 | MCP server (stdio) | Working MCP server, 4 tools, handshake, caps, error codes | M2 |
| M4 | MCP client + end-to-end | Client library + CLI, stdio transport, e2e compress/retrieve round trip | M3 |
| M5 | RTK filter pack | Command/format filters, recall UX unified with CCR, exit-code contract | M2, M4 |
| M6 | Pipeline policy + capability manifest | `pipeline.toml`, per-host capability negotiation, method manifest | M5 |
| M7 | Streamable HTTP + multi-server gateway | HTTP/SSE server+client, optional Code-Mode-style meta-tool surface | M4 |
| M8 | Optional recall providers | BM25 default; vector/graph providers behind interface, opt-in | M6 |
| M9 | Hardening, packaging, as-built PDF | Benchmarks, security audit, installers, final PDF + verification evidence | M7, M8 |

## M0 — Baseline and governance

Work
- Record exact upstream revisions of both source trees in `docs/UPSTREAM.md`.
- Create `LICENSE` (Apache-2.0), `NOTICE` (Caveman attribution + third-party notices), `THIRD_PARTY.md`.
- Build a fixture corpus from real command output (RTK rule: real fixtures, never synthetic): git status/diff/log, cargo test, pytest, go test, ruff, tsc, kubectl, docker, JSON logs, diffs, large JSON.
- Record baseline measurements: raw byte count, Caveman-engine compression ratio, RTK-filter output ratio — as `inferred` baselines.

Acceptance
- `docs/UPSTREAM.md` pins both revisions; licence files present and consistent with the analysis in `01-source-analysis.md`.
- Fixture corpus committed; a repeatable baseline script produces one JSON report.

## M1 — Core contracts

Work
- `core.Method` interface with the RTK-style metadata (lossy, recovery, idempotent, cache_stable, deterministic, cost).
- `core.Detector`, `core.TokenCounter`, `core.RecoveryProvider`, `core.Policy`, `core.Chain` interfaces.
- `core.RecoveryRef` parser/normalizer for `tsr_…`, `tsr://…`, `<<tsr:…>>`, `tsr:…`.
- `core.Error` taxonomy: content failures (fail open) vs name failures (fail closed) vs protocol failures.

Acceptance
- Interfaces compile against two fake implementations each; contract tests green.
- Error taxonomy documented in code and in `docs/04-integration-contract.md`.

## M2 — Engine and recovery

Work
- Port/reuse Caveman's Apache-2.0 detector, compressor registry, safety classes, o200k_base token counter.
- Implement the CCR store (SQLite, WAL, hash-verified reads, capacity reclaim, damage gate, file-identity checks) under the `tokensaver` schema and `tsr_` handles.
- Implement the store-before-emit rule inside the engine, not in call sites.
- Implement lossless transforms first: ANSI strip, progress-bar strip, dedup, line-number strip, JSON minify, TOON encode/decode, lockfile trim.
- Implement lossy transforms with whole-unit elision markers: test-report failures-only, log grouping, diff compaction, JSON skeleton, terminal summary.

Acceptance
- Lossless transform round trip is byte-exact where the format allows it.
- Every lossy result has a working handle; every handle returns bytes whose SHA-256 matches the original.
- Store failure ⇒ original bytes returned unchanged, ratio 0, handle null.
- Not-smaller result ⇒ original bytes unchanged.
- Benchmark: median ≥ 20 % reduction on eligible fixture payloads (inferred).

## M3 — MCP server over stdio

Work
- Port/reuse Caveman's `mcp.Server` framing: newline JSON-RPC, batches, notifications, 16 MiB caps, panic containment, stdout purity.
- Add `context.Context` to handlers; honour `notifications/cancelled`.
- Register the four v1 tools: `tokensaver_compress`, `tokensaver_retrieve`, `tokensaver_filter`, `tokensaver_stats`.
- Structured error codes `tsr_*`; `isError:true` for tool-level failures, JSON-RPC errors for protocol failures.

Acceptance
- `initialize`, `ping`, `tools/list`, `tools/call` all pass protocol tests.
- Malformed JSON line, unknown method, unknown tool, oversized payload, and a panicking handler each produce the documented error and the server keeps serving.
- stdout contains only protocol frames; logs go to stderr.

## M4 — MCP client and end-to-end flow

Work
- Client library (`client.Client`) with transport interface: `Connect`, `Initialize`, `ListTools` (cached, paginated), `CallTool(ctx, name, args)`, `Close`.
- Transports: stdio child process; in-process transport for tests.
- CLI: `tokensaver client compress --file`, `--stdin`; `tokensaver client retrieve --handle`; `tokensaver client list-tools`; `tokensaver client serve` (runs the server).
- Python and TypeScript thin SDK wrappers over the CLI/protocol for embedding into other systems.

Acceptance
- End-to-end: client compresses a fixture → receives handle → retrieves original → SHA-256 equals the input bytes.
- Repeat retrieval after client restart still resolves (shared CCR path).
- Unknown handle ⇒ explicit error, no fabricated payload.
- Client honors context cancellation and server-side cancellation.

## M5 — RTK-derived filter pack and unified recall UX

Work
- Port the Apache-2.0 CLI-side filters from `rtk-develop/src/cmds/**` and the generic TOML filter stages (`strip ANSI → regex replace → match → keep/strip → truncate → head/tail → max lines → on-empty message`).
- Implement the RTK command-rewrite registry semantics (lexer → segment split → rule match → rewrite; unknown ⇒ raw; permission precedence Deny > Defer > Ask > Allow > Default).
- Unify recovery UX: filter output carries `tsr_…` handle + `[full output: tokensaver retrieve <handle>]` hint.
- Optional command execution policy: allowlist, no shell interpolation, exit-code preservation, fail-open.

Acceptance
- Real-fixture output for ≥ 20 command families is compressed with a stated reduction ratio.
- Filter failure returns raw output and preserves the original exit code.
- No filter can rewrite an MCP result containing images, embedded resources, or mixed content arrays — those pass through untouched.
- Recall handle from a filter resolves through the same MCP retrieval tool.

## M6 — Pipeline policy and capability manifest

Work
- `pipeline.toml` schema: rules with `when` conditions (content type, tool, size, subject) and `then` chains; `extends` for inheritance; per-scope overrides.
- Policy semantics: transform rules fail open (unknown method ⇒ skip that rule, rest of file active); control rules fail closed (unknown condition ⇒ whole file rejected).
- Host capability table (from RTK's harness model, re-implemented): which host can replace output before/after a tool, which is MCP-only, which is append-only.
- Capability manifest: ordered list of transforms with IDs and a SHA-256 over the ordered list, content-blind.

Acceptance
- A pipeline file selects a chain per content type and the manifest hash changes only when the capability set changes.
- Unknown method in a transform rule ⇒ warning + rule skipped, other rules still apply.
- Unknown condition in a control rule ⇒ file rejected with a diagnostic.
- Host capability table covers at least: Claude Code, Codex, Cursor, Gemini CLI, OpenCode, generic MCP host, direct API client.

## M7 — Streamable HTTP transport and optional multi-server gateway

Work
- Server transport: HTTP POST JSON-RPC, `application/json` and `text/event-stream` responses, `Mcp-Session-Id` tracking, loopback-only bind by default.
- Client transport: same, with timeouts, body cap, cross-origin redirect header stripping.
- Optional gateway: aggregate N downstream MCP servers behind `tokensaver_search_tools` (BM25 catalog discovery) + `tokensaver_execute` (read-only pipeline) + `tokensaver_mutate` (write path) + `tokensaver_retrieve`.
- Write/mutate calls remain behind host approval; read-only tools annotated `readOnlyHint`.

Acceptance
- HTTP client and server complete the same compress/retrieve round trip as stdio.
- SSE-framed responses parse correctly; session id is honoured.
- Gateway exposes ≤ 4 meta-tools regardless of downstream count; tool catalog discovery returns ranked compact signatures.
- A mutating downstream tool cannot be invoked through the read-only execute path.

## M8 — Optional recall providers (RAG / CAG, opt-in)

Work
- `RecallProvider` interface with BM25 default (offline, deterministic).
- Optional vector provider behind the same interface; optional knowledge-graph/CAG provider behind the same interface.
- Provider configuration is explicit; egress is opt-in and separately logged.
- No LLM or embedding call may occur inside `compress`.

Acceptance
- With no provider configured, the system makes zero network calls (verified by a test that denies network).
- Vector/graph providers are substitutable without changing server or client code.
- A benchmark compares BM25 vs optional provider on recall quality and latency; results recorded with basis labels.

## M9 — Hardening, packaging, and as-built documentation

Work
- Security review: permissions, handle semantics, path handling, command execution allowlist, denial-of-service caps, log hygiene.
- Packaging: static binaries for macOS/Linux/Windows, `cgo` optional variant, install script, MCP registration snippets for common hosts, uninstall path.
- Benchmark suite producing a committed report (inferred labels only).
- Final PDF: as-built architecture, how it was done, roadmap status, integration guide, operational runbook, verification evidence.

Acceptance
- All earlier acceptance criteria remain green on the packaged binaries.
- Security review findings resolved or explicitly accepted with rationale.
- PDF renders, is readable, and every number in it traces to a committed run.
- No claim labelled `verified` unless produced by an enforced measurement method.

## Cross-cutting rules for every milestone

1. **Store before emit.** No lossy bytes reach a caller before the original is durable.
2. **Fail open on content, fail closed on names.** Content problems return original bytes; unknown tools/handles/methods return explicit errors.
3. **Determinism.** Same input + same policy ⇒ byte-identical output (required for prompt-cache stability).
4. **Whole-unit recovery.** Narrowed views never fragment a record.
5. **Basis-explicit accounting.** Local token counts stay `inferred`.
6. **No invented numbers.** Every published figure comes from a committed run.
7. **Apache-2.0 only.** No RTK BUSL code, no Caveman pixel fonts in the default build.
8. **Bounded tool surface.** Each new tool pays a prompt-prefix cost in every host.
9. **One dependency direction.** `core` → nothing; `mcp` → `core`; integrations → `mcp`.
10. **Cleanup.** Throwaway scripts and fixtures used only for debugging are removed after the smoke proof.

## Delivery timeline shape (effort order, not calendar promise)

| Order | Package | Relative size |
|---|---|---|
| 1 | M0–M1 | Small |
| 2 | M2–M4 (the vertical slice) | Medium — this is the first usable product |
| 3 | M5–M6 | Medium |
| 4 | M7 | Medium |
| 5 | M8 | Small code, high integration risk |
| 6 | M9 | Small code, large documentation output |

The first demo point is M4: one CLI command compresses a real payload, the MCP client calls the server, and the original is recovered byte-exactly.
