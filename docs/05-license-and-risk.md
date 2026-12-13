# 05 — Licence and Risk Register

Status: proposed, awaiting owner approval.

## 1. Licence matrix

| Upstream asset | Upstream path | Licence | Reuse mode in `tokensaver` | Obligations |
|---|---|---|---|---|
| Caveman engine core, detector, compressor registry, safety classes | `caveman-main/engine/**` | Apache-2.0 (since 3.0.0) | Direct reuse/port | Ship Apache-2.0 text; preserve `NOTICE`; mark modified files |
| Caveman token counter | `caveman-main/engine/tokens/**` | Apache-2.0 | Direct reuse/port | As above; third-party tokenizer notices |
| Caveman CCR store | `caveman-main/engine/ccr/**` | Apache-2.0 | Direct reuse/port, schema/handle renamed | As above; preserve safety behaviour (quick_check gate, file-identity checks, capacity reclaim) |
| Caveman MCP framing and tools | `caveman-main/mcp/**` | Apache-2.0 | Direct reuse/port; handlers made context-aware | As above; keep stdout purity and error-code discipline |
| Caveman MCP clients (stdio, Streamable HTTP) | `caveman-main/mcp/codemode/*_upstream.go` | Apache-2.0 | Reuse/port into `mcp/client` | As above; keep timeout and body-cap defaults |
| Caveman Code Mode meta-tool design | `caveman-main/mcp/codemode/codemode.go` | Apache-2.0 | Pattern reference; optional v2 gateway | As above |
| Caveman BM25 memory/recall | `caveman-main/mem/**` (Go core) | Apache-2.0 | Optional; algorithm re-implemented against CCR | As above; fix the all-rows scan before shipping |
| Caveman trim-2 model | `caveman-main/engine/trim2/**` | Apache-2.0 + BSD-3-Clause notice | Optional add-on only | Ship `engine/trim2/LICENSE-go`; +3.57 MB binary |
| Caveman pixel | `caveman-main/engine/pixel/**` | MIT + BSD-2-Clause + OFL/GPL-exception fonts | **Excluded** | — |
| RTK CLI filters, hook rewrite, recall store, tracking | `rtk-develop/src/**` | Apache-2.0 (`rtk` package) | Port selected filters and rewrite semantics | Ship Apache-2.0 text; preserve RTK `NOTICE`/copyright |
| RTK `engine/` crate | `rtk-develop/engine/**` | **BUSL-1.1** | **Not copied, not linked.** Patterns re-implemented | No obligation; patterns are ideas, not code |
| RTK `rtk-proxy` | `rtk-develop/proxy/**` | **BUSL-1.1** | **Not copied, not linked.** | — |
| Product names and logos | both repos | Trademarks | Not used | New product name; no implied sponsorship |

### Why the BUSL boundary matters
`rtk-develop/engine/LICENSE` grants free production use but forbids offering the licensed work **or a derivative** as a paid or hosted product or service, with the change date 2030-09-09. Vendoring `rtk-engine` or `rtk-proxy` would constrain how `tokensaver` can ever be distributed. Re-implementing the method-metadata model, shape detection, pipeline DSL, harness capability table, and proxy-style CCR loop keeps the product Apache-2.0 end to end.

### Third-party obligations to carry into our NOTICE
- Caveman NOTICE: copyright 2026 Julius Brussee; pre-3.0.0 MIT text for retained early contributions.
- Go dependency notices for the modules we keep (MIT/BSD-3/Apache-2.0), plus the SQLite driver and tokenizer notices.
- If trim-2 ships: BSD-3-Clause `math.Exp` notice and model attribution.
- If any Qwen-derived MCP matcher is reused: Google LLC attribution. (v1 does not need it.)

## 2. Risk register

| ID | Risk | Likelihood | Impact | Mitigation | Trigger to revisit |
|---|---|---|---|---|---|
| R1 | Tool-schema prompt cost dominates savings | Medium | High | Four-tool default surface; optional meta-tool gateway; measure prefix delta in benchmarks | If the compact surface exceeds ~1 500 prompt tokens, redesign schemas |
| R2 | Lossy compression degrades model answer quality | Medium | High | Store-before-emit, whole-unit elision, explicit elision markers, optional `force_lossless`, quality eval before enabling a method by default | If eval shows regressions on a payload class, demote it to opt-in |
| R3 | Recovery handle lost / store unavailable ⇒ silent information loss | Low | Critical | Store-before-emit enforced in the engine; store failure returns original bytes; tombstones distinguish expired from unknown; corruption never returns bytes | Any observed write-without-handle path is a release blocker |
| R4 | Prompt-cache invalidation from non-deterministic transforms | Medium | Medium | `deterministic`/`cache_stable` metadata; content-addressed replacements; frozen-substitution pattern from Caveman's proxy | If a method cannot be made byte-stable, mark it `cache_stable:false` and exclude from history rewriting |
| R5 | CCR database damage or concurrent replacement | Low | High | quick_check damage gate, WAL + single connection, file-identity checks, terminal error on replacement, documented repair procedure | Any `ErrStorageChanged` in the field triggers an operator runbook revision |
| R6 | Accidental RTK BUSL linkage | Low | High | CI grep for `rtk-engine`/`rtk-proxy` in manifests and lockfiles; licence scan in CI; only Apache paths listed in the reuse matrix | Any BUSL path appears in the dependency graph — remove it |
| R7 | Memory pressure / unbounded recall | Medium | Medium | BM25 with index rather than full scan; bounded candidates; per-call byte and token budgets | Recall latency grows with corpus size — add incremental selection |
| R8 | MCP client incompatibility with a newer protocol | Medium | Medium | Negotiate `2024-11-05` + `2025-06-18`; answer with the highest supported version; never hard-error; integration test against real hosts | A host reports a protocol mismatch — add its version to the matrix |
| R9 | Command execution in the server becomes an RCE surface | Low (v1 default disabled) | Critical | `TOKENTSAVER_DISABLE_EXEC=1` by default; allowlist only; no shell interpolation; separate milestone for enabling | Any request to enable execution requires a dedicated security review |
| R10 | Handles leak sensitive payloads across trust boundaries | Medium | Medium | Handles are identifiers, documented as non-capabilities; optional tenant scoping deferred; no remote CCR in v1 | A multi-user deployment is requested — add scoping before enabling |
| R11 | Benchmarks overstate savings | Medium | Medium | Real fixtures only; ratios and bases labelled; no cost extrapolation; committed runs only | Any marketing copy appears without a committed run — remove the claim |
| R12 | Scope creep into a general agent framework | Medium | Medium | Explicit non-goals in ADR 02; LangGraph/LangFlow limited to an optional future recall provider | A milestone starts adding orchestration state machines — stop and re-approve |
| R13 | CCR unbounded growth | Low | Medium | Byte budget with reclaim; typed-object expiry with tombstones; blob rows never expired by default | Disk pressure reports — enable expiry policy and document the change |
| R14 | Prompt-prefix cost of the gateway's downstream tools | Medium | Medium | Code-Mode-style BM25 discovery and compact signatures; bounded meta-tool count | Catalog size exceeds the compact-search budget — add pagination/filters |

## 3. Claims we will not make

- Not "90 % cost reduction" — output-token reduction is not bill reduction.
- Not "verified" savings from local counters.
- Not "lossless" for lossy methods; they are lossless **with respect to the original store**, and recoverable only while the handle resolves.
- Not "secure by handle" — handles are identifiers.
- Not "works with every agent" until each host is verified in the compatibility matrix.

## 4. Verification evidence to produce in M9

| Claim | Evidence artifact |
|---|---|
| Byte-exact recovery | Test report with SHA-256 comparisons across the fixture corpus |
| Store-before-emit | Unit test injecting a failing recovery provider, asserting original bytes returned |
| Reduction ratios | Committed benchmark JSON + PDF table, labelled `inferred` |
| Protocol resilience | Test log: malformed line, unknown method, oversized payload, panicking handler, cancellation |
| Licence cleanliness | Dependency/licence scan output showing no BUSL path |
| Performance | p50/p95 latency table for compress and retrieve at several payload sizes |
| Cross-host compatibility | Matrix of verified hosts with protocol version and transport |
