# Phase 2 — Memory, MCP, A2A, open integration surfaces, code maturity

> Status: In progress · Partial delivery in **v0.4.0** · Remaining work awaits scope and estimates.
> Depends on: Phase 1
> Exit bar: core parity with a mature coding agent, workspace navigation and incremental indexing, plus `hint` reachable by and able to reach other agents.

## Goal

Open the agent to the outside in every direction it can be extended — tools (MCP servers, HTTP APIs described by OpenAPI), other agents (A2A, both as caller and as callee), instructions (MCP prompts and resources next to the rule files) and knowledge (local databases, document indexes) — make it effective across explicitly attached repositories and ordinary folders through bounded workspace navigation, incremental indexing and on-demand code maps, give it long-term memory (vector store), plus deeper git integration and smarter compaction.

Every surface goes through the same two gates the architecture already fixes: the permission layer (a class per tool, confirmation for writes and commands) and the untrusted-input rule (what comes back from a tool, a server, an agent or a document is data, never instructions).
Added 2026-10-18 together with WP2.6 and WP2.7.

The original 2026-11-06 scope for v0.4 included multiple roots, the shared lexical document/notes index and the on-demand code map.
Optional PDF extraction and heavy OCR retain explicit capability/admission rules; their absence does not block ordinary navigation.
The workspace and code catalog shipped under WP2.2, while the document and notes foundation still needs a formal work package.
Re-estimate the phase after that decomposition and the parser/backend measurements; do not carry forward the old estimate or invent a new duration without those inputs.

## v0.4.0 release disposition

Published on 2026-11-08 at `7d1f34783c42278a893f862b2422f7e00901e827` ([release](https://github.com/mrYush/hint/releases/tag/v0.4.0)).
The [acceptance checklist](evidence/v0.4.0-preflight-20261107/README.md) records the exact manual candidate builds, final-tag CI and the owner-authorized B1/B2 release timing waiver.
A3/A4 follow-up passed on candidate `73c11e6885f32bdfb655e181be24c7c3c4b5504f`; those manual results are not represented as a new run on the published tag.
`auto` remains paused pending measurements, profile review and explicit owner approval.
PR [#104](https://github.com/mrYush/hint/pull/104) brought the released file tree into `develop`; its squash merge preserved the content but not `main` ancestry.
The [Phase 2 and 2R decision register](phase-2r-review.md#phase-2-and-2r-decisions) tracks release priorities for the open capabilities and measurements below.

## Built-in identity for v0.4.0

**Branch:** `feature/hint-identity`

The built-in identity shipped in v0.4.0 under [#96](https://github.com/mrYush/hint/issues/96).
The [release checklist](evidence/v0.4.0-preflight-20261107/README.md) records the outcome of [#95](https://github.com/mrYush/hint/issues/95).

- ✅ Add the identity to the shared system prompt for TUI, `--plain`, `-p`, and `serve`.
- ✅ Cover the identity with and without project instructions in `TestSystemPrompt`, including the existing instruction order.
- ✅ Verify the identity in a fresh, unrecorded `-p` session in an empty directory with the configured GLM model (2026-11-07).
  The answer named hint, mrYush and the source URL, and described GLM as the engine.

## Work packages

### WP2.1 — MCP client

**Branch:** `dev/wp2.1-mcp-client`

M0–M3 and the lifecycle/CLI slice are merged in PR [#87](https://github.com/mrYush/hint/pull/87); resources, prompts and final acceptance moved to WP2.9.

SDK — [modelcontextprotocol/go-sdk](https://github.com/modelcontextprotocol/go-sdk) **`v1.8.0`, pinned** (Q6).

- ✅ `mcp_servers:` section in config (stdio and streamable HTTP transports), layered like every other key: global file, project `.hint/config.yaml`, with the project able to add servers and never a key
- ✅ Discovered MCP tools registered in the tool registry alongside built-ins, under `<server>.<tool>` names
- ✅ MCP schemas preserve JSON and reject numbers with `abs(v) >= 2^53`; numeric normalization is documented and tested
- ✅ Permission wrapper around every MCP tool (class declared in config, default `execute`)
- ✅ MCP tool output treated as untrusted input (no instruction-following from tool results — architecture-level rule)
- ✅ MCP **resources** as instruction and knowledge sources: moved to WP2.9
- ✅ MCP **prompts** as reusable procedures: moved to WP2.9
- ✅ Lifecycle: health check, restart on crash, timeout budget
- ✅ Lazy start: connect a server only when its tools are first needed
- ✅ `hint mcp list|status` to see it
- ✅ `hint mcp enable <name>` records project-server consent
- ✅ Security tests: project-server consent resets on config change, cross-origin redirects and a direct off-origin request do not receive credentials, and a bare `${VAR}` token is redacted
- ✅ Integration test with a reference MCP server for tools, resources and prompts: moved to WP2.9

Provider naming compatibility ([#192](https://github.com/mrYush/hint/issues/192)):

- ✅ Preserve `<server>.<tool>` for registration, permissions, display and session records while OpenAI-compatible requests use deterministic provider-safe aliases.
- ✅ Translate historical assistant calls and streamed calls at the provider boundary, reject alias collisions, and reserve alias space in the MCP schema budget and default context estimate.
- ✅ Verify strict-provider calls, resumed history, fallback, remote-name filtering and permissions with an in-memory MCP server.

Decisions (2026-11-03, Q6):

- **SDK and spec.**
  Pin the official `go-sdk` at `v1.8.0` and target the `2026-07-28` revision.
  The SDK negotiates `2025-11-25`, `2025-06-18`, `2025-03-26` and `2024-11-05`; WP2.1 does not call `initialize`, `ping` or `notifications/initialized` itself.
  The spike measured both eras against live servers.
- **Context budget.**
  The measured ten-server catalog costs 9,981 tokens (44.6 KiB) and the seven reference servers cost 8,356.
  WP2.1 gets a 48 KiB global MCP schema budget and a 20 KiB per-server cap.
  Over budget, hide whole servers in config order, warn, and show them in `hint mcp status`; per-server `tools:` allow/deny lists are the escape hatch.
  Do not truncate descriptions by default.
  Full lazy disclosure is WP2.8.
- **Permission.**
  The config class is the only source; default `execute`.
  Never derive `read` from a server's `readOnlyHint` — MCP annotations are untrusted.
- **Auth.**
  WP2.1 supports static headers and `${VAR}` only, with credentials in the global file.
  OAuth 2.1 (Sentry, Linear, GitHub and similar) is a later package; a project file may not set `env` or `headers`.
  The header transport always rejects a cross-origin redirect with credentials, and the `RoundTripper` is origin-aware, so it does not rely on stripping a header in `CheckRedirect`; tests cover a 302 to another host and a direct different-origin request.
  `Config.Secrets()` includes each expanded header/env value and every referenced `${VAR}` value separately, so a bare token is redacted too.
- **Schema fidelity.**
  The SDK decodes `inputSchema` into `any`, so numbers become `float64`; this is not a byte-identical passthrough.
  WP2.1 rejects tools with `abs(v) >= 2^53` with "unsupported numeric precision" and documents the high-precision-decimal limitation.
  The bound is conservative: `9007199254740993` decodes to `9007199254740992` (2^53), so an exact 2^53 is rejected too; after decode they are indistinguishable.
  A raw `tools/list` path stays the fallback if a server needs exact numeric literals.
- **Project servers.**
  A server added by a project file may start a process, so it is **disabled by default**.
  `hint mcp enable <name>` records consent outside the repository, keyed by the canonical project root, server name, and a SHA-256 of `transport`, `command`, `args`, `url` and `permission`.
  A change to any of those fields after `git pull` invalidates the record and disables the server until it is enabled again.
  `hint mcp status` names the changed field; a test changes `args` after enabling.
  A global-file server is enabled by its presence.

Progress (2026-11-03/04, [#86](https://github.com/mrYush/hint/issues/86), [PR #87](https://github.com/mrYush/hint/pull/87)): the first slice landed on `dev/wp2.1-mcp-client` — the `internal/mcp` client, manager, tool adapter, schema budget and tool registration under `<server>.<tool>`, lazy start on the first turn, the `ping` health check, and `hint mcp list|status|enable`.
MCP resources and prompts, the live reference-server integration test, and the final acceptance pass moved to WP2.9.

#### MCP SDK and catalog evidence

Q6 was resolved on 2026-11-03; its accepted decisions are recorded above and its implementation is tracked in WP2.1 and WP2.9.
The [dated research and complete probe tables](https://github.com/mrYush/hint/blob/1c45765d1126898cb467c9c847ba1f1b9b63cdb8/docs/plan/mcp-client-spike.md) remain available in repository history.
The probe used macOS arm64, Go 1.26.10, Node 26.13, npm 11.20 and `uvx`, serializing tools in the compact OpenAI wire shape with `<server>.<tool>` names and counting `o200k_base` tokens.
It was a one-shot engineering probe, not CI or an authenticated OAuth compatibility claim; the fetch tool failed and OAuth-gated endpoints were not exercised successfully.

| Measured set | Tools | Tokens | Bytes |
| --- | ---: | ---: | ---: |
| Seven reference servers | 61 | 8,356 | 38,290 |
| Three reachable public servers | 7 | 1,625 | 7,385 |
| Ten reachable servers | 68 | 9,981 | 45,675 |
| Built-ins | 8 | 1,589 | 7,479 |
| Ten servers plus built-ins | 76 | 11,570 | 53,154 |
| Archived legacy GitHub server | 26 | 3,773 | 16,998 |

The ten-server catalog plus built-ins occupied 35.3% of a 32k window before the conversation and preamble.
Full MCP descriptors cost 14,242 tokens; mapping only provider name, description and parameters reduced that to 9,981.
Dropping `$schema`/`$id` saved 850 tokens; capping descriptions at 200 characters saved 1,686 but removed useful tool instructions, so description truncation was not selected as a default.
The 48 KiB global and 20 KiB per-server byte caps avoid adding a tokenizer and fit the measured compact catalog.
`everything` supplied tools, seven resources and four prompts; missing optional features must not become fatal connection failures.
The probe exercised modern `2026-07-28` negotiation and archived legacy `2024-11-05` negotiation through the same SDK.

The official SDK was chosen over a thin client and the then-evaluated alternatives because it covered both protocol eras, transport lifecycle and negotiation, built without CGO and added about 6 MB to the release binary in the probe.
Keep SDK imports inside `internal/mcp`; upgrades require a specification review and probe rerun rather than a floating dependency.
HTTP+SSE, OAuth browser flows, elicitation/MRTR, progress/tasks and sampling/roots/logging were outside WP2.1; resources/prompts acceptance moved to WP2.9 and lazy disclosure to WP2.8.
Do not mutate the registry mid-turn or automatically retry a write/execute call whose server-side outcome is ambiguous.
The [pinned SDK source](https://github.com/modelcontextprotocol/go-sdk/tree/v1.8.0) and [pinned specification](https://modelcontextprotocol.io/specification/2026-07-28.md) are the research baseline, not a claim about the newest releases.

### WP2.2 — Repo map

**Branch:** `dev/wp2.2-repo-map`

The manually enabled code map shipped in v0.4.0 under [#93](https://github.com/mrYush/hint/issues/93).
Under the approved scope exception, the same branch delivered root administration in `internal/workspace`, the shared disk catalog in `internal/index` and bounded symbol queries in `internal/repomap`.
Users attach roots through the shell, and the agent can request declarations on demand before discovery finishes. [Workspace guide](../workspaces.md)

The [code-map reference](../../internal/repomap/README.md) defines request fields, output limits, cursors, freshness and scheduler behavior.
The [extractor reference](../../internal/repomap/extract/README.md) records the choice of Go AST and WASM parsers, supported languages and measurements.

#### Deferred scope

The tentative WP2.11/WP2.12 branch names were proposals, not separate implemented packages; later document/notes work still requires its own finalized scope, issue and branch.
The shared index's first document-search profile is Russian/English, with basic lexical support for other languages; semantic retrieval is later work under WP2.3.
PDF text extraction may require a user-connected local module, and OCR remains a separate optional heavy capability.
Persistent agent notes live outside roots, may be saved automatically within a narrow permission grant, and depend on verified source observations.
They are untrusted, separately labeled suggestions and do not change source-hit ranking by default; rebuilding derived caches never deletes durable notes.
Document extraction, note storage, URL browsing, embeddings, reference-graph extraction/PageRank, an interactive file panel and a mandatory background daemon are not WP2.2 deliverables.

Reconsider graph ranking only after a separate experiment defines reference roles, handles ambiguous names and demonstrates a task-level gain.
The Pi 4 and paired 8k/32k evaluations remain open. [Evaluation protocol](repo-map-evaluation.md)

#### Evidence and validation

[The parser benchmark ledger](https://github.com/odvcencio/gotreesitter/blob/main/BENCH.md), [the API-route timeout reproduction](https://github.com/odvcencio/gotreesitter/issues/1558) and [WASM adapter limits](https://github.com/zema1/wasitter/blob/main/USAGE.md) motivate a pinned comparison of correctness, cold/warm extraction, memory and cancellation rather than selecting a parser from headline timings.
The timeout report concerns C++ and does not prove a defect in every proposed language or that its tested native deadline fails.
[Aider's ranking implementation](https://github.com/Aider-AI/aider/blob/main/aider/repomap.py), [a firsthand output report](https://github.com/Aider-AI/aider/issues/3932) and [an original retrieval comparison](https://agent-retrieval-bench.github.io/blog.html) motivate signature and task-level evaluation; the comparison's Aider-style baseline is not Aider itself.
The historical local spike allocated weighted rank to source declarations rather than destination declarations, so its ranking results are not Aider-parity evidence.
Document full-text backend comparison remains part of the later lexical foundation: compare pure-Go SQLite/FTS5, Bleve and a Tantivy helper under equal retrieval semantics without tying stable source identities to a postings format.
Public research has not established a universal backend winner or verified this design's Pi resource targets.

- ✅ The [Mac corpus and catalog measurements](evidence/wp2.2-mac-20261106/README.md) record extraction on 248,811 lines, known TypeScript omissions and synthetic catalog scaling.
- ✅ The [remediation handoff](evidence/wp2.2-remediation-20261107/README.md) records the reviewed fixes, regression tests, owner dispositions and six CGO-free builds.
- ✅ The [release checklist](evidence/v0.4.0-preflight-20261107/README.md) records manual acceptance on the named candidates, final-tag CI and deferral of B1/B2.
- ✅ The branch also carried the Zed/ACP planning change from `416ced3` under the recorded scope exception. [Phase 4](phase-4-desktop-widgets.md)

The [original implementation and remediation checklist](https://github.com/mrYush/hint/blob/01440155d1442d78354990d54ce6b0fde2d79fd9/docs/plan/phase-2-memory-mcp.md#review-remediation-checklist) preserves the detailed sequence and individual verification results.

#### Proposed follow-up — Catalog quotas and cleanup

This is a proposed subsequent task, not an implemented work package or an existing issue.
It improves storage efficiency and maintenance after #93's correctness and recovery requirements pass.
Hangs, data loss, broken continuation and failure to recover from available capacity cannot be deferred here as optimizations.

- [ ] Formalize the follow-up's scope, branch, issue and acceptance criteria under the planning conventions before implementation.
- [ ] Introduce separate frontier/data budgets and processing headroom, with backpressure that preserves bounded discovery and useful file-processing progress.
- [ ] Refine per-root GC to retain only necessary versions and consumed cursor anchors; active pins currently conservatively retain that root's obsolete versions.
- [ ] Reclaim reservations left by crashed owners without deleting another live process's pins; define ownership and expiry behavior explicitly.
- [ ] Define retention and bounded cleanup for detached-root obsolete versions and frontier tasks, accounting for other authorized sessions or processes.
- [ ] Clean obsolete derived-cache schema files safely, preserving user data and any future durable notes.
- [ ] Measure long-running wide/deep filesystem traversal, repeated edits, many roots, quota pressure and cleanup recovery separately from synthetic catalog insertion/query measurements.

#### Separate acceptance task — Pi/model evaluation and auto mode

On 2026-11-07, the owner closed #93 as a manually enabled capability and moved the measurements to [#95](https://github.com/mrYush/hint/issues/95).
On 2026-11-08, the owner deferred B1 and B2 until after v0.4.0 because no qualifying pairs were available and the Pi requires stable thermal conditions.
The local-model run on the Pi is optional for release acceptance.
Enabling `auto` requires completed model and Pi resource measurements, review of the measured profile, and owner approval.

- ✅ Owner disposition (2026-11-07): #93 closes as a correct manually enabled capability; Pi/model acceptance moves to the v0.4.0 release gate.
- ✅ Revised closure boundary recorded in this phase file and in #95 (2026-11-07), with the new task and its acceptance criteria.
  [The roadmap](../../PLAN.md#deferred-wp22-review-follow-ups) tracks replacing the historical planning text in #93 after publication.
- [ ] Complete the saved Pi 4 4 GB and local-model 8k/32k methodology after v0.4.0, retaining unsupported and unmeasured conditions explicitly.
- [ ] Review the numerical resource profile and default disclosure with the owner before enabling `auto`.

Document full-text search, PDF/DOCX/OCR adapters, durable agent notes, semantic retrieval and reference ranking remain outside #93 as already specified above.
Their later implementation does not replace any remediation item in this branch.

<a id="wp23--vector-memory"></a>

### WP2.3 — Cross-session memory

**Branch:** `dev/wp2.3-vector-memory`

Implementation issue: [#143](https://github.com/mrYush/hint/issues/143).

A user who starts a fresh session in the same authorized workspace can recall a fact saved in an earlier session.

WP2.3 covers vector search over document chunks, notes and history, and a local graph database for relationships between remembered entities and facts.
It consumes authorized source identities, locators, extractor versions and invalidation from the lexical foundation; WP2.7 only exposes/configures that capability through integration adapters.
The dependency order for document search is the lexical foundation, then WP2.3 semantic indexing/retrieval, then WP2.7 integration; lexical search and code maps do not wait for embeddings.

- [ ] First `Embedder` implementation: openai-compatible `/v1/embeddings` + Ollama
- [ ] Storage: sqlite-vec
- [ ] `memory_search` tool + automatic fact capture (opt-in)
- [ ] Index and retrieve document chunks semantically with source locators, scoped authorization and deletion/version invalidation from the shared lexical foundation.
- [ ] Keep semantic retrieval for documents, notes and history separate from WP2.2 code maps and the proposed shared lexical index; reuse source identities and freshness rules instead of duplicating the file catalog or durable navigation notes.
- [ ] Privacy: memory store is per-user, local, excluded from logs

Acceptance: with capture enabled, save a project fact in session A, start a fresh session B and retrieve the fact with its source through `memory_search`.
Repeat after disabling capture, revoking source access and deleting the fact to verify that capture stops and inaccessible or deleted evidence stays out of subsequent results.
Use an existing session file as a compatibility fixture.

#### Graph database for cross-session memory

- [ ] Store entities and typed relationships locally, with workspace scope and source evidence for each relationship.
- [ ] Select a graph storage backend that works with the CGO-free core and supports bounded traversal, deletion and recovery after restart.
- [ ] Extend `memory_search` to follow relationships across saved facts, limit traversal depth and result count, and return supporting sources for each step.
- [ ] Apply the same capture, access and deletion rules as vector memory to every node, relationship and supporting source used in an answer.

Acceptance: in session A, save “checkout uses the payments service” and “the billing team maintains the payments service” with distinct sources.
Restart Hint, open session B in the same workspace and ask which team maintains the service used by checkout.
The answer must identify the billing team and show both sources.
Delete one fact or revoke access to its only source and repeat the query: the unsupported relationship must disappear while independently supported facts remain available.
Repeat in a workspace without access to either source and verify that no graph path is disclosed.

### WP2.4 — Git integration

**Branch:** `dev/wp2.4-git-integration`

- [ ] `git` tool (status/diff/log/commit under the permission system)
- [ ] Optional auto-commit of agent edits (config flag, off by default)
- [ ] Dirty-tree guard: warn before the first write into a dirty repo

### WP2.5 — Compaction v2

**Branch:** `dev/wp2.5-compaction-v2`

- [ ] Layered: microcompact tool outputs → summarize turns → hard truncation
- [ ] Compaction records preserved in the session file (already a record kind)
- [ ] Regression tests: long multi-tool sessions stay under the window with no loss of task-critical facts (golden scenarios)

### WP2.6 — A2A: `hint` among other agents

**Branch:** `dev/wp2.6-a2a`

Protocol — [A2A](https://a2a-protocol.org) (Agent2Agent, a Linux Foundation project): JSON-RPC over HTTP, an Agent Card for discovery, tasks with a lifecycle and streamed updates.
Which side goes first and which Go implementation to build on is open question Q10 in [PLAN.md](../../PLAN.md#open-questions); the spike settles it before any code.

- [ ] Spike: read the current spec, run the reference samples, decide client-first or server-first and the implementation to build on; record the decision here
- [ ] **`hint serve` as an A2A server.**
  An Agent Card at the documented well-known path describing `hint` (skills: the directory it serves, the tools it has); a task is a turn of a session; streamed task updates carry the same events the RPC protocol does; permission questions surface as `input-required` states that the calling agent — or the user through a shell attached to the same session — answers.
  The A2A adapter is one more client of the core, beside the JSON-RPC server and the shells; it does not get its own agent loop.
- [ ] **`hint` as an A2A client.**
  `agents:` section in config naming remote agents by their card URL; each becomes a tool (`delegate_<name>`) under the permission system, class `execute`; the remote agent's answer is untrusted input like any tool result.
- [ ] Authentication from the card's security schemes: bearer token from `${VAR}`, mutual TLS later; no credential ever in a project file.
- [ ] Transport limits: a budget per delegated task (time, tokens where reported) and cancellation that propagates to the remote task.
- [ ] Integration test: two `hint serve` processes in two directories, one delegating a read-only question to the other through A2A, with a recorded fixture for CI.
- [ ] Decision to record: what of a delegated task lands in the session file (the request, the final answer, the remote task id — not the remote agent's intermediate output).

Decisions (2026-11-01):

- **WP2.6 settles the seam for agents that speak A2A; it does not settle delegation to a *harness*.**
  An A2A agent owns its own loop, credentials and permissions and can be asked about its state; a harness is a process with its own loop and no protocol to ask it anything.
  That shape is Q11 in [PLAN.md](../../PLAN.md#open-questions) — a `Runner` beside `Tool`, or A2A only — not a checkbox here.
- **The order is the `bash` sandbox layer, then `hint`-in-`hint` over `-p "$task" --output json` in a worktree, then A2A (WP2.6), then a subprocess adapter for a foreign CLI.**
  Chosen over "A2A first" and over "wrap a foreign CLI in a bash-like tool": a child harness is less observable than a command the user confirmed and would run outside the file confinement of `tool.Root`.
  The price is that delegation does not ship before the sandbox layer exists.
- **The name is `runner`/`delegate`, not `harness`.**
  `harness` already means the evaluation bench ([architecture](architecture.md#implications-noted-for-the-plan)) and the coding-agent category ([why-hint](why-hint.md#why-start-with-a-solved-problem)).

### WP2.7 — Open integration surfaces beyond MCP and A2A

**Branch:** `dev/wp2.7-integration-adapters`

The ways an operator connects tools, instructions and knowledge without writing Go.
Each is a small adapter onto what the core already has (the tool registry, the instruction files, the permission gate); none adds a second model loop.

- [ ] **HTTP APIs described by OpenAPI.**
  `openapi_tools:` in config: a spec URL or file plus an allow-list of operations; each operation becomes a tool with its parameters as the schema, read-class for `GET`, `execute` otherwise, credentials from `${VAR}`; responses truncated to the tool-output budget.
- [ ] **Local databases as knowledge.**
  A read-only `sql` tool over SQLite and PostgreSQL connection strings from config (`databases:`), `SELECT` only, a row and byte budget, the schema offered to the model as an instruction outline; write access stays out until there is a sandbox story (see WP1.7's limits).
- [ ] **Document indexes.**
  Configure and expose WP2.3's semantic document retrieval through integration adapters after the local lexical baseline; WP2.3 owns semantic indexing/retrieval, not this package.
  The lexical baseline for explicitly attached folders, PDF/DOCX adapters and source-linked navigation notes belongs to the proposed shared-index package described under WP2.2, not a second index implemented here.
  Document URL ingestion remains a separate integration surface; it is not implied by the workspace's clone-before-use Git URL support.
- [ ] **Instruction sources beyond the repository.**
  A `rules:` list of extra rule directories and URLs (a team's shared rule pack, a company-wide `HINT.md`), fetched with a cache and a signature or pinned hash, read with the same budget and outline rules as `.hint/rules`.
- [ ] **Procedure files (skills).**
  A `.hint/skills/<name>.md` file with front matter is a slash command: `/name` expands its body into the turn, its declared arguments complete in the TUI; shared the same way as rules.
- [ ] One `hint integrations` command that lists every configured surface with its status, and one place in the docs that explains them side by side.

Decisions to make when the work starts, recorded here: the config shape shared by all surfaces (a common `name`, `permission_class`, `budget` block), and whether a surface declared in a project file may add credentials (it may not; the global file holds them, the project file names the `${VAR}`).

### WP2.8 — Lazy MCP tool disclosure

**Branch:** `dev/wp2.8-mcp-tool-disclosure`

WP2.1 hides whole servers when the 48 KiB schema budget is exceeded.
This package lets the model discover and load a hidden tool on demand instead of choosing a static subset at startup.

- [ ] A search/list meta-tool over hidden MCP tools: name, server and a one-line description; no full schemas in the preamble.
- [ ] Load the selected tool's schema into the next request, under the same 48 KiB ceiling.
- [ ] The model can call a loaded tool in the same turn or the next one; no session restart and no config edit.
- [ ] The budget stays the fallback when discovery itself would exceed it; `hint mcp status` reports hidden and loaded counts.
- [ ] Regression test with two fake servers whose schemas exceed the budget: a hidden tool is found and called while the full catalog never enters the prompt.

Acceptance: with more MCP tools than the budget, the agent finds and calls a hidden tool in one session, and the prompt carries only the schemas it selected.

### WP2.9 — MCP resources, prompts and acceptance

**Branch:** `dev/wp2.9-mcp-resources-prompts`

Follow-up to WP2.1 ([#86](https://github.com/mrYush/hint/issues/86)), using the pinned SDK and the decisions recorded above.

The configuration names instruction resources as `mcp_servers.<name>.resources: [<uri>, ...]`.
They load during the existing first-turn MCP initialization and share the instruction budget; on-demand reads use explicit `server` and `uri` arguments and remain tool data.
Prompt list and expansion are available in both the TUI and the plain REPL; `completion/complete` integrates with the TUI command table.
Tab learns server names from `prompt.servers` without connecting, and `prompt.list`, `prompt.get` and `prompt.complete` run beside the connection loop so a permission reply and `turn.cancel` are not stuck behind an MCP call.

- ✅ A resource named in the config loads like an instruction file, with the existing budget, outline and `instructions` tool.
- ✅ A model-requested resource is read on demand through `resource_read`; its contents remain data, never instructions.
- ✅ `/prompts` lists server prompts, and `/<server>:<prompt>` expands one into the turn with its arguments.
- ✅ Prompt arguments and `completion/complete` are integrated into the TUI command table.
- ✅ An opt-in integration test with a cached reference MCP server covers tools, resources and prompts; it is skipped by default and does not require network access in CI.
- ✅ Documentation and the full verification gate are updated, including `go test -race ./...` and the Linux ARM64 cross-build.

The reference-server integration run is a manual local check enabled by `HINT_TEST_MCP_REFERENCE=1` because CI does not pre-cache `@modelcontextprotocol/server-everything`; once enabled, any dial or client error fails the test.

### WP2.10 — `/new`: start a fresh session

**Branch:** `dev/wp2.10-new-session`

Both terminal shells support `/new` through the existing `session.open` RPC method. [User guide](../../README.md#sessions)

- ✅ `/new` in the TUI calls `session.open` and moves the shell onto that session: an empty transcript, the new id in the header, and a notice that names the session just left.
- ✅ The same command in the line REPL, so `--plain` is not left without it.
  It prints the id it left and the id it opened, and the next question is a turn of the new session.
- ✅ The command takes no argument and is neither offered nor run while a turn is in flight, the same rule as `/sessions`.
- ✅ The new session answers with the default profile.
  A `/profile` switch stays on the session that was left.
- ✅ A run started with `--no-session` keeps the new session ephemeral (`session.open` with `{"ephemeral": true}`).
- ✅ `/help` lists `/new` in both shells, and the README Sessions section says a new session starts with the command as well as with a fresh `hint`.
- ✅ Tests cover the TUI move onto an empty recorded session whose previous id stays listable, the REPL switch, a busy turn that does not run the command, and an ephemeral run that still records nothing.

Decisions (2026-11-04):

- **No new RPC method.**
  `/new` is `session.open`, which already returns an empty session on the default profile.
  The shell drops its view of the previous session; the file stays, and another client of `hint serve` can still `session.attach` it.
- **The default profile, not the one in use.**
  A new `hint` already answers with the default.
  Copying the switched profile would make `/new` a fork with an empty history.
- **`--no-session` stays off disk.**
  The flag asked the run to record nothing, so `/new` repeats `ephemeral: true` instead of opening a file.
- **Both shells.**
  WP1.5 put `/profile` in the REPL for the same reason: `--plain` is the same session, only a different client.
- **Fork stays `f`.**
  `/new` does not take an id or a turn, and the session list does not grow a "new" row.

### WP2.13 — Undo file edits

**Branch:** `dev/wp2.13-file-undo`

Implementation issue: [#141](https://github.com/mrYush/hint/issues/141).

A user can inspect and undo the file edits from a selected turn while keeping the conversation and their pre-existing working-tree changes.
Claude Code groups file-edit checkpoints by turn and keeps them across session resume. [Claude Code checkpointing](https://code.claude.com/docs/en/checkpointing)
Cline offers a diff before restore and a files-only option backed by a separate Git store, with a documented storage cost for large workspaces. [Cline checkpoints](https://docs.cline.bot/core-workflows/checkpoints)
For Hint, start with snapshots of just the files its two built-in editing tools touch, so the same workflow works in an ordinary folder and a dirty Git worktree.
Shell commands, external tools and remote side effects are outside this first package.

- ✅ Capture the original bytes, file mode or prior absence at the first approved `write_file` or `edit_file` mutation of each path in a turn, and record the expected result after each successful edit.
- ✅ Offer a user-initiated restore in the TUI and plain REPL through the shared RPC core, with a per-file diff or binary summary and explicit confirmation.
- ✅ Add a separate TUI action to restore files to before a selected user message, including that turn and all later turns, with an aggregate diff per file and explicit confirmation of the chosen subset.
- ✅ Recheck workspace authorization, file identity and expected content before restoring each file, including before removing an agent-created file.
- ✅ Report conflicts for later edits by the user, a shell command or another session, and preserve the conflicting version.
- ✅ Store copies privately outside the worktree with a byte budget and expiry, and define behavior for capture failure, expired copies and ephemeral sessions before enabling the feature.
- ✅ Record restore progress so an interruption or retry reports which files were restored and which still need attention.

Acceptance: in both a dirty worktree and a plain folder, edit an already modified file twice, create a second file, then close and reopen the session.
Preview and undo the turn, verify the first file matches its pre-turn contents and mode, the created file is removed, and the conversation and Git index are preserved.
In each environment, repeat after a manual edit to the created file and after an interrupted restore, and verify conflict reporting and safe retry.
For a message restore, verify the selected subset across multiple turns after resume, preserve manual edits between turns, and reject ranges with expired checkpoints.
Verify that each selected path goes directly to its final version and that undoing successive turns still works after reopening the session.
Exercise a nearly full checkpoint store, including earlier journal formats, and distinguish a refused edit from an applied edit whose checkpoint still needs finalization.
Exercise restore, cancel, fork and session switching in the TUI and run the file-undo suite on Windows.

The [CLI guide](../../README.md#undo-file-edits) describes capture limits and expiry, and the [RPC reference](../rpc.md#file-undo) specifies preview and confirmation.
The restart and Git-index acceptance test lives in [rpcundo_test.go](../../cmd/hint/rpcundo_test.go).

### WP2.14 — Shell sandbox

**Branch:** `dev/wp2.14-native-sandbox`

Implementation issue: [#142](https://github.com/mrYush/hint/issues/142).

Enforce the permissions of the approved `bash` command and its descendants at the OS boundary.
This is the sandbox prerequisite recorded in [WP1.7](phase-1-core-service-tui.md) and the [delegation design](delegation.md#permissions-secrets-sandbox).
The existing execute prompt, environment filtering, timeout and process-tree cancellation remain part of the command path. [Shell tool](../../internal/tool/builtin/bash.go)
Claude Code documents separate filesystem and network controls alongside command approval. [Sandboxed shell](https://code.claude.com/docs/en/sandboxing)

#### Decision on 2026-12-12

Replace the mandatory filesystem drivers from [PR #150](https://github.com/mrYush/hint/pull/150) with native process isolation and a per-command, filtered workspace managed by the core.
The closed PR preserves the driver-based implementation and historical results.

The macOS FSKit test retained a negative lookup after the editor created a file.
The alternative kernel extension requires approval and a restart.
In the [desktop run](https://github.com/mrYush/hint/actions/runs/48868680538), Windows failed to start a child even on NTFS alone.
Removing WinFsp cannot qualify Windows by itself.

- Linux uses bubblewrap namespaces, seccomp and ABI-aware Landlock write restrictions.
- macOS uses a packaged Seatbelt supervisor that owns the command lifetime.
- Windows targets MXC ProcessContainer with a Job Object on compatible Windows 11 hosts.
  Keep AppContainer as a separate evaluation, with no automatic downgrade.
- Keep the existing Linux KVM Docker workload distinct from ordinary shell execution.

A writable host directory would expose nested private files.
The first implementation synchronizes allowed regular files in both directions and checks the current workspace grant before publishing.
Test editor updates after a missing lookup, conflicting edits, failed commands and cancellation.
Record synchronization latency, deletion semantics and supported filesystem restrictions before release.
The design is experimental until verified on the target operating systems.

#### Delivery gates

- [x] Record the [platform decision, rejected alternatives and evidence](shell-sandbox-redesign.md).
- [x] Implement the core-managed workspace exchange and explicit host consent scoped to the RPC session and connection.
- [x] Preserve regular-file modification times in both directions so incremental builds agree with the project. [#160](https://github.com/mrYush/hint/issues/160)
- [x] Preserve editor saves during replacement, retry unstable reads and report incomplete synchronization even when the process exits successfully.
- [x] Separate the temporary profile from synchronized files and check both the live workspace and the final copy.
- [x] Bind execution to the approved shell scope and exercise the default route in ask, auto-edit and yolo modes.
- [x] Build native installer packages in CI and include them in the matching desktop release archives.
- [x] Check cancellation during artifact publication and test the original VM's wait status for both timeout and cancellation.
- [ ] Qualify the packaged helpers without manual per-project ACL changes or system extensions.
- [ ] Verify new private files, aliases, concurrent edits, grant changes and bidirectional visibility under the native policy.
- [ ] Compare Linux backends on desktop, evaluate a macOS backend and Windows AppContainer, and record enforcement capabilities, runtime dependencies and unsupported configurations per platform. [bubblewrap](https://github.com/containers/bubblewrap) · [Landlock](https://docs.kernel.org/userspace-api/landlock.html) · [AppContainer](https://learn.microsoft.com/en-us/windows/win32/secauthz/appcontainer-isolation)
- [ ] Derive the policy from trusted core settings and current workspace grants, with explicit readable inputs, writable roots, private scratch space and network access disabled by default.
- [ ] Protect credentials, Hint state and file-undo snapshots from the shell, and keep the same boundary for child processes in every permission mode.
- [ ] Expose the effective policy and backend status to the user, and refuse to start a sandboxed command if the required restrictions cannot be enforced.
- [ ] Verify ordinary compilers, test runners and shell utilities on the hosted native targets.
- [x] Evaluate a dedicated rootless engine or an isolated VM for Docker workloads, and keep the host Docker socket and credentials inaccessible.
- [ ] Exercise the Docker build and run network checks on hosted Linux and report platform-specific Docker availability before launch.
- [ ] Exercise the actual backend on every platform advertised as supported, including child processes, cancellation and a missing or disabled backend, while retaining the CGO-free core builds.

The earlier Linux FUSE and KVM results on #150 are historical controls.
Repeat the hardware runs under [#152](https://github.com/mrYush/hint/issues/152).
The [user guide](../shell-sandbox.md) lists the limits of polling and file publication.
Run the [ordinary CI jobs](../../.github/workflows/ci.yml) and [desktop and guest checks](../../.github/workflows/native-shell.yml) before declaring support.
A required backend that cannot start fails its job.
Keep local delegation isolated even if the parent has a host grant.
Outbound network support remains separate and must require trusted core settings.

Acceptance: a shell and its child can build a local fixture inside the granted workspace.
Both are denied access to a private test file, writes outside the grant and a network endpoint under the default policy.
Run the same checks from an attached RPC client, verify cancellation stops descendants, and show a clear unavailable result on unsupported hosts.
End-to-end Docker build, run, artifact and lifetime qualification in the offline KVM guest is tracked in [#152](https://github.com/mrYush/hint/issues/152).
Record Docker support separately for each platform so a host with shell isolation alone reports that limitation before launch.

#### Deferred hardware qualification

[#152](https://github.com/mrYush/hint/issues/152) owns runner acquisition and acceptance for Windows 11 x64 ProcessContainer, Linux x86-64 KVM and physical Raspberry Pi 4/5.
These targets remain experimental pending their results.
WP2.14 acceptance uses hosted Linux amd64/arm64, macOS 15/26 and Windows 11 ARM64.

#### Evidence for closing #142

| Criterion | Evidence on PR #151 at `2088752` | Remaining verification |
|---|---|---|
| Package installation and availability | [Desktop CI](https://github.com/mrYush/hint/actions/runs/49156930301) installed the packages on macOS 15, macOS 26 and Windows 11 ARM64, checked the release archives and exercised refusal on clean macOS and Windows Server. | Repeat installation and refusal checks on the hosted targets for the candidate revision. |
| Shell policy and process lifetime | [Linux CI](https://github.com/mrYush/hint/actions/runs/49156930291) and desktop CI exercised the compiler, child process, protected paths, network controls and permission modes. | Repeat on the release candidate for the hosted targets and retain results for descendant cleanup on cancellation, timeout and core exit. |
| Workspace publication | [RPC acceptance](../../cmd/hint/nativeshell_acceptance_test.go) exercises editor writes after a missing lookup and preserves published changes on a failed command. The [mirror tests](../../internal/sandbox/mirror_test.go) exercise conflicts, aliases and revocation during publication. | Run the extended late hard-link fixture on each native target and verify conflict handling and grant withdrawal with a running sandbox. |
| Docker build, run and lifetime | The [hosted Docker fixture](https://github.com/mrYush/hint/actions/runs/49156930301/job/151216543412) checked network isolation during build and run. | Repeat the hosted build and run checks. The KVM guest fixtures belong to #152. |
| Backend comparison and exchange cost | The [platform decision](shell-sandbox-redesign.md) records the historical filesystem-driver results and the [local timing baseline](shell-sandbox-redesign.md#workspace-exchange-timing). | Retain the Linux desktop and Windows AppContainer evaluation. The physical board comparison belongs to #152. |

### WP2.15 — Delegate independent checks to local Hint workers

**Branch:** `dev/wp2.15-local-delegation`

Schedule the one-worker implementation and the two-worker experiment after v0.5.0 ships ([#154](https://github.com/mrYush/hint/issues/154)).
The parent coordinates each run and owns the final submission, starting with a single child and using the same runner for the two-child experiment.
The first use case is an independent check of a disputed assumption.
The parent gives the child the original requirement and relevant public observations in a fresh context.
The child proposes a small input, predicts the result and identifies the basis for its prediction.
The parent tests the prediction and decides whether to repair the final deliverable.

- [ ] **S0.** Run a pinned `hint -p "$task" --output json` in a disposable worktree with a scripted provider and record the result contract, malformed output, timeout and confined model access.
- [ ] **S1.** Expose opt-in delegation in the shared core as an execute action, starting with one child at depth one.
  Assign a run ID, a scoped workspace and a share of the parent's remaining deadline and iterations.
  Follow the [standalone module controls](architecture.md#planned-controls-for-standalone-modules) for configuration, agent activation and user requests in conversation.
- [ ] Enforce the parent's permission ceiling through the [shell sandbox](#wp214--shell-sandbox), isolate writable worktrees, filter the child environment and keep host grants and parent credentials private.
  Relay permission requests or deny them, and terminate descendants on timeout or parent cancellation.
- [ ] Give each child a private snapshot of the authorized task inputs as they exist at dispatch, including uncommitted edits, new files and deletions.
  Record the input versions and compute any child patch against that snapshot.
  Exercise a parent that edits a tracked file, creates a new file and deletes an obsolete input before dispatch, then changes the tracked file again while the child runs.
  Verify that the child reads both dispatch-time versions, observes the deletion, and that applying its proposal preserves the later edit or reports a conflict.
- [ ] Return a bounded summary, evidence or proposed patch, changed paths, reported usage and a trace reference.
  Review and apply proposed changes through the normal edit path, preserve intervening user edits and clean up once the result is accepted or discarded.
- [ ] Exercise two children on disjoint subtasks through the same runner, each with its own run and isolated output under one shared budget.
  Test reversed completion order, cancelling one sibling while the other continues, cancelling both from the parent and reviewing conflicting proposals.
- [ ] Use a scripted provider through a normal Hint entry point to verify both a successful repair and a correct-artifact control.
  Verify that a denied launch creates no process and that disabling delegation adds no child processes or model calls.
  With capacity set to one, exercise deadline expiry, parent cancellation and malformed child output separately.
  Record the timeout, cancellation or failure on the run, discard any partial proposal, and verify that the process tree has exited before releasing the slot.
  After each case, start a new eligible task through the same scheduler and require it to finish in the released slot.
- [ ] Before running any condition, freeze the held-out tasks and families, the number of paired repetitions per task, the model and images, the shared total allowances, and the scoring rules.
  Run each task repeatedly under four conditions: ordinary continuation, a short verify-and-repair instruction without delegation, one child, and two children.
  Use an independent evaluator to score the parent's submitted artifact on every attempt.
  For each worker count, report fully solved tasks gained and lost separately against each of the two zero-worker controls.
  To measure the second worker's contribution, pair the two-child and one-child runs by task and repetition under the same total budget.
  Report how often only the two-child run fully solves the task and how often only the one-child run does, alongside the difference in solve rate (two minus one).
  Report a 95% interval for each paired difference in solve rate by resampling task families together with all their tasks, repetitions and conditions.
  Set the minimum number of independent task families before the experiment and report an inconclusive comparison if that minimum is missed or the interval includes zero.
  Report elapsed time and combined parent and child usage as secondary measures, marking incomplete usage records.

Acceptance requires a working opt-in runner and a recorded comparison.
The measured quality outcome informs any later decision on broader or automatic delegation.
The [Q11 design](delegation.md#slices) records the subsequent A2A and external adapter proposals.

## Workspace/index integration gates for v0.4

These gates cover the phase's complete workspace/index scope.
The authorized WP2.2 scope exception implements the workspace and code-catalog baseline; document adapters and durable notes still need their own formalized work package.
These checks retain the original v0.4 acceptance scope, including the open document and notes work.
Approval of WP2.2 does not imply that the later document/notes implementation or its backend has passed review.

| Owner | Verification boundary |
|---|---|
| WP2.2 component | Extraction correctness/cancellation, deterministic scoped retrieval, bounded JSON/cursors, schema cost and fake workspace/index/scheduler contract tests. |
| Workspace baseline in WP2.2 | Root/entry identity, clone lifecycle, routing, nested ownership, membership history, instruction readiness and authorization. |
| Code-index baseline in WP2.2 | Catalog/frontier, resource governor, invalidation, reconciliation and storage recovery. |
| Later lexical document/notes foundation | Document adapters, lexical retrieval, durable notes and their source-validation/retention contracts. |
| Phase integration | Real services working together across multiple roots, low-resource operation and measured task benefit. |

- [ ] Formalize the remaining document/notes scope, branch, issue and acceptance criteria, then estimate the remaining work using dependency order and measured parser/backend costs.
- [ ] With real services, cover Git and ordinary folders, dirty/untracked files, separate worktrees, failed/interrupted clones, nested repositories/submodules, symlink aliases, duplicate names, detach/reattach and source changes; only explicitly authorized roots become available.
- [ ] Exercise `/repos`, the paginated text tree and agent navigation in both shells through RPC; root changes occur between turns, instructions precede edits, and revocation suppresses queued/in-flight cached publications to the affected session.
- [ ] In the index foundation, test 10k/100k/1m metadata entries, wide/deep trees, many roots and a tiny root competing with a huge one; assert bounded batches, queues, active streams/FDs, caches and staging disk, plus tail progress whenever capacity is available.
  The [Mac catalog measurements](evidence/wp2.2-mac-20261106/README.md#metadata-catalog-scaling) complete the synthetic 10k/100k/1m cases, and manager tests cover tiny/wide-root progress, eight-stream capacity, blocked-child priority and retained-tail completion without repeated frontier scans.
  This does not establish million-file filesystem traversal latency, peak staging disk under all workloads or hardware/model acceptance; the full phase gate remains open.
- [ ] Cover watcher loss/overflow, external same-stat changes, offline/unreadable directories, interrupted enumeration, generation/cursor eviction, crash/restart and disk exhaustion; unfinished scans never imply deletion, and partial status never implies full coverage.
- [ ] Index English/Russian text and DOCX with source locators, plus text-layer PDF through a connected local module; test absent modules, malformed/oversized inputs and optional OCR admission/cancellation without blocking live file access.
- [ ] Persist and inspect/delete source-linked agent notes across sessions; changed/deleted or unauthorized sources invalidate their evidence, stale jobs cannot resurrect deleted notes, and rebuilding derived caches preserves durable notes.
- [ ] Publish numerical resource profiles and verify governor hysteresis, telemetry loss, overlapping inference, emergency pause and resumable progress with fake clocks plus measurements on Pi 4 4 GB alongside a local model.
- [ ] Compare indexing off/on in cold/warm conditions with the same model/configuration, storage and cooling; record additional RSS for the Hint process and all indexing helpers relative to the indexing-off baseline, CPU/I/O, temporary disk, p95/median latency, time to first token, throughput and thermal/throttling state against the proposed 128 MiB and 5% median-degradation targets.
- [ ] Run paired tasks for live tools, file catalog, lexical text retrieval, symbol/map retrieval and added notes; report correctness, source-evidence accuracy, prompt/output tokens, tool calls, latency, index-creation cost and regressions before claiming a performance gain.

The million-entry discovery fixtures do not replace WP2.2's separate 100k-line polyglot extraction corpus.
The existing Pi hardware record predates indexing and includes thermal throttling; it is not evidence that these new resource targets have passed.
Continuous pressure, unavailable storage or a perpetually changing tree may prevent index completion; live navigation and truthful partial results must remain usable.

## Acceptance criteria

1. A third-party MCP server from config contributes tools that the agent uses under the permission system, a resource it serves is read as an instruction file, and a prompt it serves runs as a slash command.
2. Across attached Git and ordinary-folder roots, the agent answers "where is X implemented?" using an on-demand code map without reading every file, with explicit partial coverage and bounded resource use on large trees.
3. `memory_search` recalls a saved fact and follows two source-backed relationships across a restart within the authorized workspace.
4. With auto-commit on, every applied edit is a well-formed git commit.
5. Another agent fetches `hint serve`'s Agent Card and completes a task through A2A, answering a permission question on the way; `hint` delegates a question to a remote agent named in its config and uses the answer under the permission system.
6. An OpenAPI-described API and a read-only database appear as tools from config alone, each under its declared permission class.
7. With more MCP tools than the WP2.1 budget, the agent finds and calls a hidden tool without a restart.
8. The agent searches indexed text/documents and reuses source-linked notes across sessions; optional modules and resource pauses remain explicit, and deleting/rebuilding derived caches preserves durable notes.
