# 01 — Source Analysis: Caveman and RTK

Status: research complete. No implementation started.
Sources studied in place:
- Caveman: `/Users/rimshamalik/Downloads/caveman-main`
- RTK: `/Users/rimshamalik/Downloads/rtk-develop`

## 1. What each system actually is

| | Caveman | RTK |
|---|---|---|
| Language / runtime | Go 1.26 module `github.com/JuliusBrussee/caveman`; pure-Go SQLite (`modernc.org/sqlite`); optional cgo tree-sitter | Rust 2024 workspace; `rtk` CLI (Apache-2.0) + `rtk-engine` (BUSL-1.1) + `rtk-proxy` (BUSL-1.1) |
| Core job | Detect payload shape → apply content-specific compressor → count tokens → store exact original for recovery → emit smaller bytes | Intercept agent shell/tool output → rewrite commands to filtered RTK equivalents → summarize output → track savings |
| Primary transport | MCP over stdio (`mcp/`), plus loopback HTTP provider proxy | Agent hook JSON (PreToolUse/PostToolUse) + optional provider proxy |
| MCP client? | **Yes** — Code Mode upstreams for stdio and Streamable HTTP (`mcp/codemode/stdio_upstream.go`, `mcp/codemode/http_upstream.go`) | **No** — MCP appears only as a hook *subject* (`mcp__server__tool` output filtering), never as a protocol client/server |
| Recovery | Caveman Context Recovery (CCR): content-addressed SQLite, `ccr_…` blob handles + `ccr://…` typed objects, hash-verified exact read | Content-addressed recall store (`src/core/retriever.rs`): gzip rows in SQLite, `rtk recall <hash>`; separate from the BUSL engine |
| Token accounting | Offline `o200k_base` BPE, always labelled `basis:"inferred"`; session counters in MCP, aggregate store counters in CCR | `bytes/4` estimate; SQLite `tracking.db`; percentages only, absolute counts approximate |
| Failure posture | Content failures → original bytes; missing CCR for lossy S4 → original bytes; unknown names/methods → explicit `cave_*` errors | Filter failure → raw output; exit code preserved; unknown command → passthrough; hook errors → exit 0 (never block) |

Evidence: `caveman-main/engine/AGENTS.md`, `caveman-main/mcp/AGENTS.md`, `caveman-main/docs/technical/architecture.md`,
`rtk-develop/docs/contributing/TECHNICAL.md`, `rtk-develop/docs/contributing/ARCHITECTURE.md`, `rtk-develop/src/hooks/README.md`.

## 2. Caveman — reusable internals (Apache-2.0 from 3.0.0)

| Concern | Symbol | Location |
|---|---|---|
| Engine facade | `engine.Engine`, `New`, `NewWithRegistry`, `Compress`, `Simulate`, `Retrieve`, `RetrieveQuery`, `Detect`, `Stats` | `engine/engine.go` |
| Options / result | `engine.Options{Mode,Type,Query,ExternalRecovery}`, `engine.Result`, `engine.SimResult` | `engine/result.go` |
| Detector | `(*Engine).Detect` → json, test-report, html, terminal, diff, tabular, code, log, search-result, config, text | `engine/detect.go` |
| Compressor ABI | `compressors.Compressor`, `MetadataCompressor`, `QueryAwareCompressor`, `Registry`, `Default()` (16 compressors) | `engine/compressors/compressor.go` |
| Safety ladder | `safety.Class` S0–S4; S4 = lossy, `RequiresCCR=true`; unknown class ⇒ no transform | `engine/safety/safety.go` |
| Token counter | `tokens.Counter`, `tokens.Default` (embedded o200k_base, rune/4 fallback) | `engine/tokens/tokens.go` |
| Recovery store | `ccr.Open`, `OpenMemory`, `Put`, `Get`, `PutObject`, `GetObject`, `Summary`, `ccr.Handle` | `engine/ccr/store.go`, `engine/ccr/store_sqlite.go` |
| Store hardening | WAL + one connection, quick_check damage gate, storage-generation identity check, capacity reclaim, blob rows never expired, typed-object tombstones | `engine/ccr/store_reclaim.go`, `engine/ccr/store_sqlite.go` |
| Query-narrowed recovery | `(*Engine).RetrieveQuery`, `NarrowToQuery` — whole records/rows/lines/paragraphs only, explicit non-adjacency marker | `engine/retrieve_query.go` |
| MCP server | `mcp.Server`, `mcp.Tool`, `mcp.ToolResult`, `ToolText`, `ToolRawText`, `ToolError` | `mcp/server.go`, `mcp/protocol.go` |
| MCP tools | `mcp.EngineTools` → `caveman_compress`, `caveman_retrieve`, `caveman_stats`, `caveman_toon_encode`, `caveman_toon_decode` | `mcp/engine_tools.go` |
| MCP client | `codemode.StdioUpstream`, `codemode.HTTPUpstream`, `codemode.StartUpstream`, MCP config discovery across Cursor/Claude/Codex/Gemini/OpenCode/Hermes | `mcp/codemode/stdio_upstream.go`, `mcp/codemode/http_upstream.go` |
| Code Mode gateway | `codemode.Gateway` → `codemode_search_tools` (BM25), `codemode_execute` (read-only pipeline), `codemode_mutate`, `caveman_retrieve`; ~3 meta-tools ≈ 550 prompt tokens instead of 30–100 raw schemas | `mcp/codemode/codemode.go` |
| Durable memory | `mem.Store` remember/recall/supersede/history/forget; BM25 recall, 2 000-token default budget, CCR handles | `mem/store.go`, `mem/bm25.go` |

### Caveman invariants worth inheriting verbatim
1. **Store-before-emit.** A lossy result is published only after the exact original is durable. No store ⇒ no lossy output.
2. **Fail open on content, fail closed on names.** Parse failure / not-smaller ⇒ original bytes unchanged. Unknown tool, handle, or method ⇒ explicit error code, never a fabricated payload.
3. **Whole-unit recovery.** Narrowed views contain complete records; gaps are marked `… [caveman: non-adjacent] …`.
4. **One normalization for handles.** `ccr_…`, `<<ccr:…>>`, `ccr:…`, `ccr://…` all resolve.
5. **Protocol is stdout-only.** Logs to stderr; malformed lines, batches, and panics never kill the loop; recovery results exempt from the size cap.
6. **Evidence labels are not interchangeable.** Local counts stay `inferred`.

### Caveman gaps for our target
- Server speaks only newline JSON-RPC on stdio and only protocol `2024-11-05` (`mcp/server.go`, `supportedProtocolVersions`).
- Handler type has no `context.Context`: `type Handler func(args json.RawMessage) ToolResult` (`mcp/server.go`).
- String-only payloads; no `structuredContent`, resources, prompts, pagination, progress/logging notifications.
- Tool-schema prompt cost is real: five tools ≈ 11 000 tokens per call in the wrapped-agent prefix (`mcp/AGENTS.md`).
- `mem.Store.Recall` loads all current memories, scores all, compresses all before packing — O(all memories) per recall.
- No general-purpose MCP client package: the two upstream clients are gateway-specific.

## 3. RTK — reusable internals and patterns

| Concern | Symbol / location | Notes |
|---|---|---|
| Command filters | `src/cmds/**` (git, rust, js, python, go, ruby, dotnet, cloud, system) | Part of the Apache-2.0 `rtk` CLI package. Specialized per-command parsers: failures-only, stats extraction, grouping, tree compression, dedup. |
| Hook rewrite | `src/hooks/rewrite_cmd.rs`, `src/hooks/decision.rs`, `src/discover/registry.rs` | Shell lexer → segment split → per-segment rule match → rewrite; unknown ⇒ raw. Permission precedence Deny > Defer > Ask > Allow > Default. |
| Post-tool filtering | `src/hooks/posthook.rs` | Rewrites tool result output for shell/search/web/mcp subjects; MCP result shape limited to `result` string or all-text `content` array; mixed/image/resource shapes pass through untouched. |
| Recoverable recall store | `src/core/retriever.rs` | Content-addressed gzip rows, 200 entries, 30-day retention, 10 MiB max entry, file-identity checked connections. Apache-2.0 CLI code. |
| Savings tracking | `src/core/tracking.rs` | SQLite history, `bytes/4` estimate, 90-day retention. |
| Method ABI (BUSL) | `engine/src/method.rs` (`Method`, `MethodInfo{lossy,recovery,idempotent,cache_stable,deterministic,cost,…}`), `engine/src/block.rs`, `engine/src/registry.rs`, `engine/src/methods/mod.rs` | Excellent declarative model, but **BUSL-1.1** (`engine/Cargo.toml`, `engine/LICENSE`). |
| Shape-aware compression (BUSL) | `engine/src/shape.rs`, `engine/src/strategy.rs` | Fixed-point feature extraction, shape classification, deterministic strategies (head-tail, structural, JSON skeleton, char window), lossless RLE pre-pass. BUSL-1.1. |
| CCR for provider traffic (BUSL) | `proxy/src/pipeline/ccr/mod.rs` | Compress→cache→retrieve loop, content-hash IDs, marker idempotency, retrieve-round cap (`MAX_ROUNDS=6`), pin-after-N-retrieves, session fingerprinting. BUSL-1.1. |
| Harness capability model | `engine/src/harness.rs` | Declares what each host can do (before/after tool, replace vs append-only, MCP-only output rewrite). BUSL-1.1. |
| Pipeline DSL (BUSL) | `engine/src/pipeline/**`, `docs/guide/pipelines/**` | `pipeline.toml` rule tree, conditions/judges, methods/chains, directives, tasks; fail-open transform rules, fail-closed control rules. BUSL-1.1. |

### RTK patterns worth re-implementing (not copying)
1. **Deterministic method metadata** — every transform declares lossiness, recovery kind, idempotency, cache stability, determinism, cost class. This is the right basis for a capability manifest.
2. **Fast path** — startup < 10 ms, < 5 MB resident, no config I/O on the hot path, lazy regex compilation.
3. **Fail-open + exit-code preservation** — compression never changes the command's success/failure semantics.
4. **Recovery hint embedded in output** — the consumer always learns where the full bytes are.
5. **Host capability negotiation** — compress only where the host can actually replace the output.
6. **MCP output shape discipline** — rewrite only when the payload can be put back coherently; otherwise pass through.

### RTK gaps for our target
- No MCP client or server implementation at all.
- Token counts are rough (`bytes/4`); no tokenizer choice.
- Two separate recovery stores (recall DB for CLI, ICM/CCR in the BUSL proxy) and two token-accounting models.
- Its most reusable abstractions (method ABI, shape engine, pipeline DSL, harness model, proxy CCR) are BUSL-1.1.

## 4. Licence conclusion (decision-grade)

| Component | Licence | Verdict for embedding in our system |
|---|---|---|
| Caveman `engine/`, `mcp/`, `mem/` Go core, `proxy/` | Apache-2.0 (since 3.0.0) — `caveman-main/LICENSING.md`, `engine/LICENSE`, `mcp/LICENSE` | Reuse allowed with attribution: ship `LICENSE`, preserve `NOTICE`, mark modifications |
| Caveman trim-2 model (`engine/trim2/`) | Apache-2.0 + BSD-3-Clause notice (`engine/trim2/LICENSE-go`) | Optional; adds ~3.57 MB binary and BSD notice |
| Caveman pixel (`engine/pixel/`) | MIT port + BSD-2-Clause Spleen + OFL/GPL-exception Unifont fonts (`engine/pixel/NOTICE`) | Excluded from v1 — font terms are the most restrictive |
| RTK CLI (`src/**`, filters, hooks, recall store, tracking) | Apache-2.0 — `rtk-develop/Cargo.toml` (`license = "Apache-2.0"`), `rtk-develop/LICENSE` | Reuse allowed with attribution |
| RTK `engine/` crate, `rtk-proxy` | **BUSL-1.1** — `rtk-develop/engine/Cargo.toml`, `rtk-develop/engine/LICENSE` | **Do not copy or link.** Grant forbids offering the work/derivative as a paid or hosted product/service; changes to Apache on 2030-09-09. We re-implement the *patterns* cleanly instead |
| Product names / logos | Trademarks — `caveman-main/TRADEMARKS.md` | New product name; no implied sponsorship |

Practical consequence: the combined system can be entirely Apache-2.0. The BUSL boundary is respected by re-implementing the method/shape/pipeline ideas rather than vendoring `rtk-engine`.

## 5. What "embedding both together" means concretely

```mermaid
flowchart LR
    subgraph CAV["Caveman-derived (Apache-2.0)"]
        ENG["Detect → compressor registry → token count"]
        CCR["CCR: durable exact recovery"]
        SRV["MCP server: framing + tool semantics"]
        CLI2["MCP client: stdio + Streamable HTTP"]
        MEM["Optional durable memory / BM25 recall"]
    end
    subgraph RTK["RTK-derived patterns (Apache-2.0 code, re-implemented ideas)"]
        FIL["Command-specific output filters"]
        META["Method metadata contract (lossy/recovery/idempotent/cache-stable/cost)"]
        PIPE["pipeline.toml rule DSL"]
        HOST["Host capability negotiation"]
        REC["Unified recall/recovery UX"]
    end
    ENG --> CCR
    ENG --> META
    META --> FIL
    META --> PIPE
    CCR --> SRV
    SRV --> CLI2
    MEM --> ENG
    CLI2 --> HOST
```

Everything above is reachable from one product, one protocol surface, and one recovery store — the two source systems do not remain two products bolted together.
