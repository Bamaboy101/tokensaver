# 02 — Architecture Decision Record

Status: proposed, awaiting owner approval. No implementation started.

## 1. Decision summary

Build **one Apache-2.0 Go project** (`tokensaver`) with four separable layers, exposing an MCP server and an MCP client over the same core:

1. `core/` — deterministic token-saving engine: detection, method registry, safety classes, token counters, recovery provider interface, method chains, pipeline config.
2. `mcp/server/` — MCP server: stdio + Streamable HTTP transports, context-aware handlers, compact tool surface, protocol negotiation for `2024-11-05` and `2025-03-26`.
3. `mcp/client/` — MCP client library + CLI: spawn/connect, handshake, tool catalog cache, per-call context, stdio and Streamable HTTP transports.
4. `integrations/` — host adapters (agent registrations), optional provider-side proxy, optional LLM recall provider behind an interface.

Core engine is reused from Caveman's Apache-2.0 Go code where it is already correct (detector, compressor registry, safety classes, token counter, CCR store, MCP framing, Code Mode client logic). RTK contributes the *design patterns* and the Apache-2.0 CLI-side filter corpus; RTK's BUSL-1.1 engine/proxy crates are not copied or linked.

## 2. Language and runtime decision

**Chosen: Go, single binary, zero mandatory runtime dependencies.**

| Option | Verdict |
|---|---|
| Go | **Chosen.** Reuses the largest correct asset set (Caveman engine + CCR + MCP server + MCP clients) with no rewrite; pure-Go SQLite; fast startup; one static binary; easy embedding as a subprocess or in-process library. |
| Rust | Rejected for v1. Would require rewriting the Caveman engine/CCR/MCP layer (the bigger asset) or mixing two toolchains. RTK's Rust engine is BUSL-1.1 anyway. Revisit only if a measured hot path demands it. |
| Python | Rejected for v1. Startup latency and packaging drag; not needed for a local daemon. Acceptable later for SDK-only bindings. |
| TypeScript | Rejected for v1. Same reason plus a heavier runtime for a long-lived local process. Acceptable later for SDK-only bindings. |

Build shape: `CGO_ENABLED=0` by default (pure Go, Go-only code compressor). Optional `cgo` build adds tree-sitter code compression for more languages — a packaging decision, never an accidental import. No WASM target in v1 (Caveman's WASM build is in-memory-only CCR).

## 3. Framework decision: no LangGraph / LangFlow / RAG framework in the hot path

The request allowed OKF/RAG/CAG/LangGraph/LangFlow. Those are rejected for the core for concrete reasons:

- **LangGraph / LangFlow** are orchestration graphs for model-driven flows. Our hot path must be deterministic, sub-10 ms, and offline; a graph runtime adds state machines, checkpoints, and an API surface without improving compression. They remain valid for a *future* optional LLM-assisted recall module, behind an interface.
- **RAG** is not a compression primitive; it is a retrieval strategy. We need exact recovery (RAG's "answer from retrieved chunks" loses byte fidelity) plus deterministic reduction.
- **CAG / knowledge-graph retrieval** is useful for *memory* and *tool discovery*, not for shrinking a payload safely.
- **OKF** (Open Knowledge Format) is an interchange convention; we adopt it only as an export format for retained documents in a later phase.

Instead: a **pluggable provider interface** at the edge.

```text
core.RecallProvider
  ├── BM25RecallProvider        (default, offline, deterministic)
  ├── VectorRecallProvider      (optional, later; embeddings behind interface)
  └── GraphRecallProvider       (optional, later; knowledge-graph / CAG)
```

Only `BM25RecallProvider` ships in v1. Any LLM or embedding component is opt-in, off by default, network-isolated, and cannot be invoked from the compression path.

## 4. System boundaries

```mermaid
flowchart TD
    HOST["Agent / app / other system"] --> CLI["tokensaver client (library or CLI)"]
    CLI -->|"MCP stdio or Streamable HTTP"| SRV["tokensaver MCP server"]
    SRV --> DISP["dispatch: tool → method chain"]
    DISP --> DET["detect content shape"]
    DET --> CHAIN["method chain (lossless first, lossy only if smaller)"]
    CHAIN --> TOK["token counter (o200k_base, inferred)"]
    TOK --> REC["RecoveryProvider: store original BEFORE emitting"]
    REC --> CCR[("CCR SQLite: content-addressed, hash-verified")]
    SRV --> PIPE["pipeline.toml policy layer"]
    PIPE --> FIL["command-specific filters (RTK-derived corpus)"]
    CLI --> RAG["optional RecallProvider (BM25 default)"]
```

**Hard boundaries**
- `core/` imports no transport code. `mcp/` imports `core/`. `core/` never imports `mcp/`. (Same one-way rule Caveman enforces in `engine/AGENTS.md`.)
- The server never executes shell commands by default. Command execution is an explicit opt-in policy with an allowlist, and it preserves exit codes.
- No network egress in the server process unless the optional recall provider is explicitly configured.

## 5. Recovery model — one store, one handle space

Both source systems keep separate recovery stores and separate ID spaces. We collapse them:

| Concept | Decision |
|---|---|
| Store | Single CCR SQLite database (`tokensaver` schema), configurable path; in-memory mode for tests/CI |
| Handle | One opaque reference format: `tsr_<sha256[:16]>` for byte payloads; `tsr://<id>` for typed objects |
| Normalization | Parser accepts `tsr_…`, `tsr://…`, `<<tsr:…>>`, `tsr:…`; unknown ⇒ explicit error, never a guess |
| Exactness | Every read re-verifies the content hash; mismatch ⇒ error, no bytes returned |
| Expiry | Byte payloads never expire by default; typed objects expire with tombstones (`expired` ≠ `unknown`) |
| Capacity | Byte budget with reclaim pass; refusal ⇒ the request returns the original bytes unchanged |
| Damage | `PRAGMA quick_check` failure ⇒ reads continue hash-checked, writes refused, operator repair path |
| Query views | Whole records/rows/lines/paragraphs only; non-adjacency marker between gaps; whole original when not decomposable |

This merges Caveman's CCR (durable, hash-verified, two ID spaces) with RTK's recall UX (content-addressed hash the user can re-request) into one mechanism.

## 6. Compression pipeline (one path for every input)

```mermaid
sequenceDiagram
    participant C as Client
    participant S as MCP server
    participant D as Detector
    participant M as Method chain
    participant T as Token counter
    participant R as Recovery provider

    C->>S: tools/call compress(input, policy?)
    S->>D: detect(input)
    D-->>S: content type + confidence
    S->>M: chain for type (lossless methods first)
    M-->>S: transformed bytes + method metadata
    S->>T: count(before), count(after)
    alt lossy and after < before
        S->>R: store(original) → handle
        alt stored
            R-->>S: handle
            S-->>C: compressed + handle + ratio (basis: inferred)
        else store failed
            S-->>C: original bytes unchanged (ratio 0, handle null)
        end
    else not smaller or lossless
        S-->>C: bytes unchanged (ratio 0)
    end
```

Every transform must declare, in metadata:
`lossy`, `recovery` (none | recall | retrieve_tool | pointer), `idempotent`, `cache_stable`, `deterministic`, `cost` (instant | fast | slow), `content_types`.

This is the RTK method contract, re-implemented cleanly because the original is BUSL-1.1.

## 7. Tool surface — deliberately small

Caveman measured ~11 000 prompt-prefix tokens for five tool schemas; Code Mode cuts 30–100 raw schemas to three meta-tools (~550 tokens). Our v1 surface:

| Tool | Purpose |
|---|---|
| `tokensaver_compress` | Compress a payload; return compressed bytes, handle, ratio, method, `basis:"inferred"` |
| `tokensaver_retrieve` | Exact original by handle; optional query → whole-record narrowed view; optional `verify_only` → handle + byte length + SHA-256 |
| `tokensaver_filter` | Apply the RTK-derived command/format filter pack to already-captured output (no execution) |
| `tokensaver_stats` | Session + store counters, basis-explicit |

Server-side policy (the "Code Mode" lesson) is a v2 option: `tokensaver_search_tools` + `tokensaver_execute` when many downstream servers are aggregated. v1 keeps the surface at four tools.

## 8. Protocol and transport plan

| Capability | v1 |
|---|---|
| Server transports | stdio (newline JSON-RPC) + Streamable HTTP (JSON and SSE responses) |
| Client transports | stdio child process + Streamable HTTP |
| Protocol versions | Negotiate `2024-11-05` and `2025-06-18`; answer with the highest mutually supported version; never error on a newer client request |
| Handshake | `initialize` → `notifications/initialized` |
| Concurrency | Context-aware handlers; `notifications/cancelled` cancels in-flight work |
| Size caps | 16 MiB inbound/result default; recovery results exempt |
| Resilience | Malformed line/batch/panic never ends the loop; stdout protocol-only; logs to stderr |
| Pagination | `tools/list` cursor pagination supported client-side; server emits one page in v1 |

## 9. Performance targets (to be measured, not asserted)

| Metric | Target | Source of target |
|---|---|---|
| Server startup | < 50 ms to first `initialize` response | Go process + embedded tokenizer |
| `compress` latency, 256 KiB payload | p95 < 15 ms | Caveman BPE count + SQLite write budget |
| `retrieve` latency | p95 < 10 ms | Primary-key lookup + SHA-256 verify |
| Compression ratio on fixture corpus | ≥ 20 % median on eligible payloads | RTK's published per-filter floor |
| Resident memory | < 80 MB steady state | Engine + tokenizer + SQLite cache |
| Binary size | < 30 MB (no trim-2, no pixel assets) | Packaging decision |

Every published number must come from a committed benchmark run and be labelled `inferred` unless it is provider-reported. No estimated figures in the final PDF.

## 10. Security model

- Local-only by default: no network listeners beyond an opt-in loopback HTTP bind.
- CCR database and sidecars created `0600`; parent directory permissions checked.
- Handles are identifiers, **not** capabilities: no authorization semantics. Anyone with a handle and local access can read the payload.
- No encryption at rest in v1 (matches both sources' stated posture); documented explicitly.
- Command execution, if enabled, uses an explicit allowlist, no shell interpolation, and preserves exit codes.
- Optional recall providers are the only egress path and are opt-in per configuration.

## 11. Explicit non-goals for v1

- No LangGraph/LangFlow orchestration runtime.
- No embeddings, LLM summarization, or vector database.
- No provider API proxying (Caveman/RTK proxy layers are out of scope; the MCP seam is the integration point).
- No multi-tenant hosting, no remote CCR.
- No Caveman `pixel` (font licensing) and no Caveman trim-2 model in the default binary.
- No RTK BUSL code.
