# Phase 0 — MVP CLI

> Status: Released v0.2.0 · WP0.14 shipped with v0.3.1 · B1/B2 and S20 fixed in v0.3.2 · Estimate: 6–10 weeks (part-time)
> Platforms: macOS (arm64/amd64), Linux (arm64/amd64 incl. Raspberry Pi), Windows (amd64)

Read the [CLI guide](../../README.md) for current behavior.
The work packages below retain the original implementation decisions and dated verification results.

## Goal

A Go CLI agent, the evolution of `hint`: multi-turn dialogue with
tool-calling, working with any OpenAI-compatible API and with Ollama, with
safe action execution and persisted sessions. One static binary per platform.

## Non-goals (explicitly out of MVP)

TUI (Bubble Tea), MCP, RAG/vector index, repo map, VLM/STT/TTS, subagents,
git auto-commits, LSP, widgets, and mobile apps — all later phases.

## Non-functional requirements

- Go ≥ 1.22, **no cgo** (trivial cross-compilation).
- Single binary ≤ 30 MB; cold start ≤ 150 ms to first request.
- Test coverage of agent loop, tools, and permission logic ≥ 70%; golden
  tests for the session format.
- CI: GitHub Actions — build matrix {darwin,linux,windows} × {amd64,arm64},
  releases via goreleaser, Homebrew tap.
- `--debug` writes full requests/responses (keys masked) to
  `~/.local/state/hint/log`.

## Test reliability follow-up — issue #42

**Branch:** `dev/issue-42-test-reliability`

[Issue #42](https://github.com/mrYush/hint/issues/42) addresses S30–S32 from the Go-practices audit.

- [x] Replace sleep-based synchronization in the audited REPL, line-reader and permission-prompt scenarios.
- [x] Fail immediately on an unexpected line and close and drain test input with a bounded cleanup.
- [x] Enable parallel execution across isolated tests, including config, project, tools, RPC, workspace, index, MCP and TUI.
- [x] Document serial exceptions for process-wide mutations, clipboard replacement, subprocess entry points, live services, measurements and fixtures with short real deadlines.
- [x] Cover future and expired HTTP dates in `Retry-After`; retain the existing B1/B2/B3/M1/M2 regressions.

The scheduler overlap heuristic and fractional-second retry rounding remain separate follow-ups.
MCP timeout fixtures discover tools with the normal connection budget and apply the short timeout only to the deliberately blocked call.
They verify that discovery returned the expected tools before invoking them.
Resource-sensitive initialization fixtures retain serial execution.

## Work packages

### WP0.1 — Public contract: `pkg/agentapi` — **done**

**Branch:** `dev/wp0.1-agentapi`

Types before code: `Message`, `ToolCall`, `ToolResult`, `Event`, `ToolSchema`,
plus the modality interfaces (`ChatProvider`, `Embedder`, `Transcriber`,
`Speaker`, `VisionProvider`) — only `ChatProvider` gets an implementation in
this phase.

- ✅ Define message/event/tool types in `pkg/agentapi`
- ✅ Declare all modality interfaces (empty implementations forbidden — unimplemented ones simply have no constructor yet)
- ✅ Doc comments on every exported symbol (this becomes the SDK)
- ✅ Unit tests: JSON round-trip for every wire type

Decisions taken while implementing, recorded here because later packages
depend on them:

- **`Message.Content` is `[]ContentPart`**, not a flat string. Phase 3
  multimodality then adds a part kind instead of reshaping a published type.
- **Sum types are structs with a `Kind` discriminator**, not sealed
  interfaces. The same values are persisted in session files (WP0.7) and
  shipped over RPC (Phase 1); a sealed interface would need hand-written
  `(Un)MarshalJSON` on that path. The cost is that `Kind` and payload can
  disagree, which every such type answers with a `Validate` method.
- **Modality interfaces live in `pkg/agentapi`**, not `internal/provider`, so
  a provider can be written outside the module. `architecture.md` updated to
  match.
- **Providers assemble streamed tool-call fragments**, so a `ChatToolCall`
  event always carries a complete, JSON-valid call.
- **`Message` carries no id or timestamp** — that metadata belongs to the
  session record wrapping it (WP0.7).

Scope taken beyond the original checklist, because WP0.3–WP0.6 need these
types to be public and would otherwise have to amend the contract later:

- ✅ `ActionClass` (read/write/execute) — the `Tool` interface would
      otherwise pull `permission.Class` out of `internal/`, putting the class
      out of reach of third-party tool authors
- ✅ Typed `Error`/`ErrorKind` with `Retryable`/`Fallbackable` — the WP0.3
      router needs to tell a network failure from a 401 to decide when to
      fall back
- ✅ `Usage` — the WP0.4 compaction trigger needs token accounting
- ✅ `Tool` interface (declared here, implemented in WP0.5),
      `PermissionRequest` and `Compaction` payloads (the client-facing
      `Event` is incomplete without them)
- ✅ `go.mod` raised 1.20 → 1.22, the phase's stated floor
- ✅ `.golangci.yml` — the contract depends on the `exhaustive` linter for a
      guarantee Go's compiler does not give (a `switch` over a string enum
      falling through to `default` when a constant is added). CI wires the
      gate itself in WP0.10; the config lands with the code that needs it.

Rules the wire types hold to, each pinned by a test after review found a way
around it:

- A **tool message may be empty** — a tool that succeeds silently produces no
  output, and the message is identified by its `ToolCallID`. Requiring content
  made `ToolResult.Message()` build a message `Message.Validate` rejected, so
  a silent `write_file` aborted the next turn with a non-retryable error.
- **Tool arguments and input schemas must be JSON objects**, not merely valid
  JSON. `null` — which is what a nil `json.RawMessage` decodes back into —
  and scalars would otherwise unmarshal into a zeroed argument struct, so a
  tool would run against empty inputs.
- **Raw JSON fields are `omitempty`**, so a nil value stays nil across a round
  trip instead of becoming the four bytes `null` and flipping `Validate` from
  rejecting to accepting.
- **Cancellation outranks a provider's own classification** in `KindOf`: an
  HTTP client reports a cancelled request as a transport failure, and treating
  that as `ErrNetwork` would make the router fail over on the user's Ctrl-C.
- **Unknown `Kind` values fail with the `ErrUnknownKind` sentinel**, so a
  decoder of a newer session file can tell "skip it" from "malformed" with
  `errors.Is`, as the forward-compatibility rule in the package doc promises.
- **`FinishReason` is validated strictly.** Providers must map their dialect
  onto it; forwarding a raw `max_tokens` would make the loop report a
  truncated answer as a normal stop.
- **A permission request carries its `CallID`.** Without it, two prompts from
  one assistant message are indistinguishable and an approval can authorise
  the wrong call.

### WP0.2 — Config: profiles and sources — **done**

**Branch:** `dev/wp0.2-config`

Extends `internal/config`. Priority: CLI flags → env (`HINT_*`) → project
`./.hint/config.yaml` → global `~/.config/hint/config.yaml`.

- ✅ Provider profile type: `{name, base_url, api_key, model, kind: openai|ollama}`
- ✅ Multiple profiles; one `default_provider`, explicit `fallback_provider`
- ✅ Env references in values (`api_key: ${OPENAI_API_KEY}`)
- ✅ Secrets never logged; masking helper used by the debug logger
- ✅ Migration: map today's flat `api_url`/`api_key`/`model` config onto a single implicit profile (warn once)
- ✅ Table-driven tests for source priority and env expansion

Follow-up from the Go-practices audit: [#37](https://github.com/mrYush/hint/issues/37), branch `fix/issue-37-config-diagnostics` (shipped in v0.4.1).

- ✅ S7: warn with the field and variable name for missing or empty `$VAR` / `${VAR}` references; preserve these diagnostics on load failure and display warnings on stderr in `hint config`.
- ✅ S8: expose `ErrNoProvider`, `ErrUnknownProfile`, and `ValidationError.Key`; retain `NoKeyError` / `NoModelError` through wrapping and test with `errors.Is` / `errors.As`.
- ✅ S9: omit the package-level `config:` prefix; callers supply operation context.
- ✅ S22: parse numeric and boolean CLI flags with Cobra and use `Changed` to pass optional typed overrides.

Diagnostics retain names, never expanded values, and do not mistake shell parameters such as `$1` and `$$` for environment variables.
`ValidationError.Key` identifies the responsible field, including `default_provider`, `fallback_provider`, `providers.<name>.<field>`, and `mcp_servers.<name>`.
Direct profile lookup returns `ErrUnknownProfile`; the caller that knows the selecting field attaches its key.

Example config:

```yaml
providers:
  - name: api-bar
    kind: openai
    base_url: https://api-bar.ru/route/openai   # gateway route; the client appends /chat/completions
    api_key: ${API_BAR_KEY}
    model: gpt-4o
  - name: local
    kind: ollama
    base_url: http://localhost:11434/v1
    model: qwen2.5:7b
default_provider: api-bar
fallback_provider: local
```

Decisions taken while implementing, recorded here because later packages
depend on them:

- **Viper is gone; the loader is hand-written over `gopkg.in/yaml.v3`.**
  Viper is a process-global singleton (source-priority tests flake without
  `viper.Reset()` and cannot run in parallel), and it cannot merge the
  `providers` *list* by name — a later file replaces the whole list. The
  loader takes an `Options{HomeDir, WorkingDir, LookupEnv, Flags}` seam, so
  tests inject a map and `t.TempDir()` instead of process state. `yaml.v3`
  was already in `go.sum` as Viper's transitive dependency and is now direct;
  it is archived upstream but stable and ubiquitous (`goccy/go-yaml` is the
  standby if it ever needs replacing).
- **The product default endpoint is the api-bar gateway**
  (`https://api-bar.ru/route/openai`, model `gpt-4o`), not `api.openai.com`.
  This closes PLAN.md Q1 for chat: the gateway's public contour is
  `/route/<provider>/…`, so the earlier `https://api-bar.ru/v1` example here
  was wrong (`{base}/chat/completions` would hit a nonexistent path). OpenAI
  remains an explicit profile (or the `OPENAI_API_KEY`-only zero-config
  fallback). Revisit before a public release: a personal gateway as the
  compiled-in default is fine for the maintainer, not for strangers.
  **Revisited 2026-10-18 (on `dev/wp1.5-session-ops`):** the kind default
  for an `openai` profile without `base_url` is now `http://localhost:8000/v1`,
  a vLLM-style server on this machine; api-bar is reached only by the
  zero-config profile its own variable synthesizes, and that variable is
  `APIBAR_KEY` (`APIBAR_TOKEN` too; `API_BAR_KEY` still works with a
  warning). Docs and examples lead with a vLLM-served model; aggregators
  (OpenRouter, api-bar.ru) are one more `openai` profile. The `model`
  default (`gpt-4o`) went with it: every profile names its model, as
  `ollama` profiles always had to, and only the two zero-config profiles
  carry `gpt-4o` because their hosted endpoints are known to serve it.
- **The default profile NAME is resolved before field overlays.**
  `--provider` → `HINT_PROVIDER` → files; only then do `HINT_API_KEY` /
  `HINT_API_URL` / `HINT_MODEL` and `--api-*` apply, and only to that
  selected profile. The fallback keeps its own values — otherwise
  `HINT_API_KEY` would hand a cloud key to the offline profile.
- **Usability is validated only for selected profiles.** Every profile must
  be well-formed (name, known kind), but "openai needs a key / ollama needs
  a model" is enforced only for `default_provider` and `fallback_provider`.
  A spare keyless profile (e.g. a local vLLM) must not block the run; it
  fails when selected.
- **Implicit key pickup happens only in zero-config synthesis.** With no
  profiles from any file, one is synthesized from `API_BAR_KEY` /
  `APIBAR_TOKEN` (api-bar wins) or `OPENAI_API_KEY` (legacy openai.com). An
  explicit profile must name its key via `${VAR}` — the loader never guesses
  a key for it, and never sends an OpenAI key to another host.
- **Omitted flags do not override files.** String flags default to empty; numeric and boolean flags reach the loader as `*int` / `*bool` only when Cobra reports `Changed`.
  Explicit `0` and `false` remain distinct from omission.
  Built-in defaults live in the loader and apply after overlays.
  Legacy paths (`~/.config/hint.yaml`, `./hint.yaml`) are still read with a deprecation warning when the canonical ones are absent.
- **`$VAR`/`${VAR}` expansion applies to file values only** (profile fields
  plus `default_provider`/`fallback_provider`), after merge. Flag and env
  overlay values are not expanded — the shell already did that. No
  `$(cmd)`, no `${VAR:-default}`.

### WP0.3 — Provider layer — **done**

**Branch:** `dev/wp0.3-provider-layer`

Follow-up [#39](https://github.com/mrYush/hint/issues/39), branch `fix/issue-39-provider-hardening` (shipped in v0.4.1).

- ✅ S13: synchronize stream timeout state with `atomic.Bool`.
- ✅ S10: classify inline stream errors using HTTP-like numeric codes, symbolic codes and context-overflow messages; preserve the provider name.
- ✅ S26: pass `*slog.Logger` through provider construction, with disabled debug logging by default and redacted text output when tracing.
- ✅ S29: drive the router matrix from `agentapi.ErrorKinds()`, checked against source declarations by a contract test.

Unknown errors inside HTTP 200 retain the historical transient classification: no failing HTTP status exists from which to infer an invalid request.
Only recognized symbolic codes are classified; speculative substring aliases are excluded.
Context overflow triggers compaction and retry only before text or thinking has been delivered; a later overflow ends the turn with an error to avoid splicing two answers.

Replaces `internal/llm` with `internal/provider/openai` + `internal/provider/router`.

- ✅ `openai-compatible` implementation of `ChatProvider`: streaming chat completions + tool calls (covers OpenAI, Azure, OpenRouter, vLLM, LM Studio, aggregator gateways such as api-bar.ru, and Ollama via `/v1`)
- ✅ `ollama-native` client for health-check and model listing only
- ✅ Router: on network error/timeout of the default profile, automatically switch to the fallback profile with a notice on stderr
- ✅ Streaming output to the terminal
- ✅ Integration tests against OpenAI and Ollama (recorded fixtures for CI; live matrix job optional, incl. api-bar.ru — streaming and tool-calling especially)
- ✅ Delete `internal/llm`

Decisions taken while implementing, recorded here because later packages
depend on them:

- **Hand-rolled HTTP + SSE over the stdlib, no `openai-go`.** Fixture tests
  replay recorded byte streams (`testdata/*.sse`), error mapping is explicit,
  and dialect quirks stay visible in the package instead of inside an SDK.
- **The wire protocol lives in a sans-IO decoder** (`stream.go`): SSE lines
  go in, `ChatEvent`s come out, no HTTP anywhere. Protocol edge cases are
  table-tested from string literals without a server. The decoder implements
  the real SSE record grammar — multi-line `data:` joining, comment/field
  skipping, CRLF tolerance, bare-JSON lines from unframed servers, and an
  unterminated final record at EOF — because gateways in the wild produce all
  of these.
- **Streamed tool-call fragments are keyed by `index` (pointer, so absent ≠
  0), with an id-keyed fallback** for dialects that omit the index. Calls are
  validated (`ToolCall.Validate`) and emitted in index order only at stream
  end; truncated arguments JSON becomes a terminal `ChatError`, never a
  half-built `ChatToolCall`. A missing id is synthesized (`call_<index>`)
  because the contract requires one for result correlation.
- **Cancellation shape is pinned by test:** a stream that already delivered
  events ends with `ChatDone`/`FinishCanceled` (the user interrupted a
  healthy answer); a cancel that beat the first delivery ends with
  `ChatError`/`ErrCanceled`.
- **Two liveness guards beyond the checklist.** A per-chunk idle timeout
  (default 2 min, `WithIdleTimeout`) turns a provider that stalls mid-stream
  into `ErrTimeout` instead of a hung run, and a 200-OK stream that ends
  before sending anything is `ErrUnavailable`, not an empty success. The
  overall request keeps no deadline — a healthy stream may run for minutes;
  only `ResponseHeaderTimeout` (60 s TTFT) bounds the connect.
- **Router policy:** failover (and same-provider retry, two extra attempts
  with `Retry-After`/jittered-backoff capped at 30 s) applies only while the
  primary produced no user-visible events; after that a failure is forwarded
  as-is — splicing two providers' answers mid-stream is worse than an error.
  `Router.Stream` never returns a synchronous error: all failures arrive on
  the channel after the policy is exhausted. Usage events are withheld until
  the terminal so a retried attempt cannot leak a duplicate.
- **`Router.Name()` is the primary's static name**, deviating from the
  earlier "active profile" sketch: a router is shared between concurrent
  turns, so a mutable active-profile name would be a data race. Attribution
  of failures travels in `Error.Provider`; the switch itself is announced by
  the stderr notice.
- **`ReadyChecker` is a consumer-side interface in the router package.** The
  factory (`provider.Chat`) decorates an `ollama`-kind profile with the
  native `/api/version` probe; the router discovers it by type assertion, so
  failing over to a stopped daemon reports one clear `ErrUnavailable`.
- **Requests send `max_tokens`**, not the newer `max_completion_tokens`:
  every supported dialect (gateways, vLLM, LM Studio, Ollama) accepts the
  former, several reject the latter. Revisit if an o-series model profile
  ever needs it.
- **`PartThinking` is omitted from outbound requests; media parts fail
  loudly** with `ErrInvalidRequest` (Phase 3). Inbound
  `delta.reasoning_content`/`delta.reasoning` map to `ChatThinkingDelta`,
  which the CLI keeps off stdout.
- **Azure classic deployments are out of scope**; Azure's OpenAI-compatible
  `/openai/v1` surface works as any other aggregator profile. Classic
  (`api-version` query, `api-key` header) would be a WP0.2-shaped config
  change.
- **`hint` still does one-shot Q&A** — the WP0.4 loop is next; tool-call and
  usage events already flow through the CLI but have no consumer yet.

### WP0.4 — Agent loop — **done**

**Branch:** `dev/wp0.4-agent-loop`

- ✅ One flat loop: `while` — model responds; tool calls → execute all, append results, repeat; pure text → finish the turn
- ✅ Limits: max iterations per turn (default 25), max context tokens
- ✅ Compaction at 80% of the window: summarize old turns into one system block
- ✅ Loop unit tests with a scripted fake provider (multi-tool turns, iteration limit, compaction trigger)
- ✅ Backlog (audit 2026-09-28, B1; does not block `v0.2.0`, decided 2026-10-11): the compaction summary survives `refreshPrefix`; test Preamble + compaction together — [review](review-2026-09-28-go-practices.md#b1--compaction-summary-is-erased-by-the-next-prefix-refresh) ([#32](https://github.com/mrYush/hint/issues/32), `fix/compaction-refresh`)
- ✅ Backlog (audit 2026-09-28, B2; does not block `v0.2.0`, decided 2026-10-11): reset `lastUsage`/`usageBaseline` after a reactive compaction; test with `MaxContextTokens > 0` — [review](review-2026-09-28-go-practices.md#b2--stale-usage-baseline-after-a-reactive-compaction-slice-panic) ([#32](https://github.com/mrYush/hint/issues/32), `fix/compaction-refresh`)

Decisions taken while implementing, recorded here because later packages
depend on them:

- **`internal/agent.Agent.RunTurn` never returns a synchronous error** — the
  same shape as `router.Router.Stream` (WP0.3): a failure arrives as
  `EventError` followed by a terminal `EventTurnEnd` on the returned
  channel. `RunTurn` is stateless between turns; it takes the full history
  as an argument and never retains it — a stateful `Agent` would be the
  start of a session, which is WP0.7's job.
- **Tool calls run sequentially, in request order**, not through a parallel
  `errgroup.Group`. This keeps a stable per-call order for WP0.6's confirmation
  prompts, which ask about one call at a time. Parallel execution would
  trade that order — and WP0.6's upcoming per-call gating — for latency
  this MVP does not need. WP0.11 generalizes this into an Agent-built
  series-parallel schedule (parallel **groups** and sequential **chains**);
  until that package lands, a batch is exactly one chain, in request order.
- **Three distinct tool-failure shapes, per the `Tool` interface's own
  contract:** an unknown tool name or `Run` reporting `IsError` become an
  `agentapi.ToolResult` the model gets to react to and the turn continues;
  a panic inside `Run` is recovered into the same shape, so a tool's own
  bug cannot take the process down; only `Run` returning a non-nil error —
  the tool's machinery itself breaking, not the action failing — aborts the
  turn with no further `Stream` call.
- **New `agentapi.ErrorKind`: `ErrTurnLimit`.** Neither retryable nor
  fallbackable — repeating the same request hits the same cap, and it is
  not a provider failure, so another provider would not help either. Added
  to the `errorKindRouting` exhaustiveness table in
  `pkg/agentapi/error_test.go`; `WireVersion` was not bumped, since adding
  an `ErrorKind` value is additive.
- **Compaction is two internal steps, not two round-trips to the provider.**
  By default, `Agent.compact` drops optional `PartThinking` parts and summarizes the middle of the conversation if the remaining history still exceeds the threshold.
  Direct DeepSeek thinking requests with tools bypass compaction to preserve reasoning from all prior turns (see [WP2R.3](phase-2r-review.md#wp2r3--harbor-benchmark-integration)).
  A reactive overflow retries `Stream` against the compacted
  history inside the same round, so the retry does not spend
  `MaxIterations`. The retry stops when `compact` refuses.
- **Occupancy tracking reuses the last call's real `Usage` when there is
  one:** `lastUsage.InputTokens` plus an estimate of the messages appended
  since, rather than re-estimating the whole history every iteration. The
  estimator itself (`chars/4`, no tokenizer, no cgo — see `estimate.go`)
  only has to be good enough to trigger compaction a bit before the real
  limit; the provider's own `ErrContextOverflow` remains the ground truth
  it anticipates, and `MaxContextTokens: 0` disables only the proactive
  check — the reactive path on `ErrContextOverflow` always applies.
- **The prefix/body/tail split never cuts a `ToolCall`/`RoleTool` pair
  apart.** Outside the DeepSeek replay case, the tail (from the last `RoleUser` message onward) is only
  shrunk, when it alone is heavier than half the window, to whole
  assistant+tool groups. A compaction summary is a `RoleSystem` message
  marked `Summary`. The prefix is the leading system run before the first
  summary, so a later compaction folds the old summary into the new one
  instead of keeping both, and a prefix refresh leaves the summary in
  place. The retry bound is that body: once it holds nothing but
  summaries, `compact` fails instead of trying again.
- **`cmd/hint`'s one-shot path now calls `agent.New(chat).RunTurn`** instead
  of `chat.Stream` directly, with no tools registered yet — WP0.5's
  built-in tools plug into the same `WithTools` option once they exist,
  with no further changes to `main.go`'s event loop. A non-terminal
  `EventError` (e.g. a failed proactive compaction) is remembered but only
  becomes the command's exit error if the turn's `EventTurnEnd` actually
  closes with `FinishError` — the turn is allowed to recover and finish
  normally otherwise.

### WP0.5 — Built-in tools — **done**

**Branch:** `dev/wp0.5-builtin-tools`

Each tool: JSON Schema input, text output, timeout, large-output truncation
(head+tail with a marker).

- ✅ `read_file(path, offset?, limit?)`
- ✅ `write_file(path, content)`
- ✅ `edit_file(path, old_str, new_str)` — unique search/replace
- ✅ `list_dir(path)`
- ✅ `glob(pattern)`
- ✅ `grep(pattern, path?)`
- ✅ `bash(command, timeout?)` — confirmation-gated (WP0.6); built and
      tested here, registered in `cmd/hint` only once WP0.6 gates it
- ✅ `todo(items[])` — current-task plan, shown to the user
- ✅ Tool registry + schema generation for the provider layer
- ✅ Per-tool unit tests incl. truncation and timeout behavior
- ✅ Backlog (audit 2026-09-28, M1; does not block `v0.2.0`, decided 2026-10-11): `grep` on a single file must not leak `filepath.SkipAll` — [review](review-2026-09-28-go-practices.md#m1--filepathskipall-leaks-out-of-grep-on-a-single-file) ([#97](https://github.com/mrYush/hint/pull/97) fixed the code; [#34](https://github.com/mrYush/hint/issues/34) added the single-file regression test)
- ✅ Backlog (audit 2026-09-28, M2; does not block `v0.2.0`, decided 2026-10-11): `readWhole` returns sentinel errors; `write_file.Describe` shows a read error instead of "too large to diff" — [review](review-2026-09-28-go-practices.md#m2--readwhole-errors-are-all-reported-as-too-large-to-diff) ([#34](https://github.com/mrYush/hint/issues/34), `fix/tool-audit-followups`)
- ✅ Backlog (audit 2026-09-28, S20; [#41](https://github.com/mrYush/hint/issues/41)): UTF-8-safe truncation in `read_file`, `grep`, `bash` and tool descriptions — [review](review-2026-09-28-go-practices.md#L291-L304) ([#41](https://github.com/mrYush/hint/issues/41), `fix/utf8-truncation`)

#### Windows shell follow-up — issue #35

**Branch:** `fix/windows-bash`

The 2026-11-11 check of `develop` (`b7dbe35`) confirmed that [#35](https://github.com/mrYush/hint/issues/35), audit finding S15, remains reproducible by inspection: `cmd.exe` receives Go's argument quoting, cancellation kills only the shell, and CI never executes Windows shell tests.
The owner chose full Windows support (option A in the issue) on 2026-11-11.
This follow-up belongs to WP0.5; it does not reopen the delivered package or change its original branch.

Scope: preserve the existing `bash(command, timeout?)` API and permission/environment/output limits, use `cmd.exe` syntax on Windows, and supervise its process tree.
POSIX syntax translation, PowerShell selection, a shell sandbox and unrelated audit findings are out of scope.

Implementation plan and acceptance criteria:

- ✅ Extract the existing Windows clone Job Object runner into a shared internal process-tree package and keep clone using that implementation.
  Preserve Unix process-group cancellation and keep the shared package independent of the agent and built-in tools.
  The scope review on 2026-11-11 found that the initial shared Unix runner also gave clone the shell's single-process fallback.
  The correction restores clone's strict error propagation in `processtree.Run` and routes bash through platform-specific `runShellCommand`: Unix retains its original fallback, while Windows uses the shared Job Object runner.
  Regression tests inject group-kill permission errors and verify that clone's cancellation preserves them without killing the main process; a live child outside its own group verifies bash's fallback.
- ✅ Build the Windows shell's complete `SysProcAttr.CmdLine` explicitly as `cmd.exe /D /S /C "<command>"`, preserving command text and inner quotes without `CommandLineToArgvW` escaping.
  Disable AutoRun and document the platform's shell syntax in the tool description and README.
- ✅ Start suspended, assign the process to a kill-on-close Job Object, then resume its initial thread.
  Serialize setup against cancellation so an early cancel cannot miss an unassigned process.
  Abort and reap a started process on setup failure, retain contextual errors, and close every acquired Windows handle.
- ✅ Cancel the whole job on the tool's timeout or caller cancellation and close it after normal exit so background children cannot escape the tool lifetime.
  Preserve stdout/stderr separation, nonzero exit codes, working directory, filtered environment, bounded output and the distinction between the tool's own timeout and a parent deadline.
- ✅ Add executable Windows regressions for quoted arguments, a quoted executable path with spaces, redirection/pipelines, working directory, environment, exit codes, truncation and timeout/cancellation.
  Observe descendant process handles to prove termination, including descendants that do not inherit output pipes and a child created immediately after startup.
  Exercise already-canceled contexts and process-start failures.
- ✅ Add a dedicated Windows CI job that runs the shell and shared process-tree tests with the race detector; retain the existing Linux suite and build matrix.
  The first Windows run on the published merge with `develop` reached the runtime assertions but failed during temporary-directory cleanup because the shared `newRoot` test helper left its `os.Root` handle open.
  Register `root.Close` with `t.Cleanup` after `t.TempDir` so the directory handle closes before removal; the subsequent Windows run passed before integration.
- ✅ Run local formatting, unit tests, vet, pinned lint and cross-compilation checks; the verification record below distinguishes passing checks from outstanding gates.
- ✅ Obtain a green full `go test -race ./...` run after the Unix scope correction; no index code or test changed, and the earlier intermittent SQLite failures remain recorded below.
- ✅ [PR #121](https://github.com/mrYush/hint/pull/121) passed Windows CI and merged into `develop`.
  The fix for [#35](https://github.com/mrYush/hint/issues/35) shipped in v0.4.1.
  The [first Windows run](https://github.com/mrYush/hint/actions/runs/42975444728/job/130373352063) reproduced the test-root cleanup failure recorded below.

Local verification on 2026-11-11 (macOS/arm64, Go 1.26.10):

| Check | Result |
|---|---|
| `gofmt -l .`, `git diff --check` | Passed |
| `go test ./...`, `go vet ./...` | Passed |
| `golangci-lint run ./...` v2.13.2, native and `GOOS=windows GOARCH=amd64 CGO_ENABLED=0` | Passed, zero issues |
| Native CGO-free CLI build and `GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build ./...` | Passed |
| `GOOS=windows GOARCH={amd64,arm64} CGO_ENABLED=0 go build ./...` and `go vet ./...` | Passed |
| Windows shell and process-tree test binaries, amd64 and arm64 | Compiled; execution requires Windows |
| `go test -race ./cmd/hint ./internal/tool/builtin ./internal/processtree` | Passed on macOS |
| Full `go test -race ./...` | Passed after the Unix scope correction; earlier runs failed twice in unchanged `internal/index.TestPeerOpenRetriesAfterAttemptDeadline`, also reproduced on clean `develop` at `b7dbe35` |
| Windows runtime CI at `938194f` | Failed on temporary-directory cleanup with open test-root handles; subsequently fixed and verified in PR #121 |

The published merge with `develop` at `938194f` passed the Linux race suite, lint, Harbor checks and all six build/vet targets in [CI run 42975444728](https://github.com/mrYush/hint/actions/runs/42975444728).
The Windows process-tree package passed; the built-in shell tests reported only temporary-directory cleanup failures, including tests that never start a shell.
The owner also verified the merged tree locally with a full race run, native and Windows lint/vet, and CGO-free Linux/arm64 and Windows/amd64+arm64 builds on 2026-11-11.
The local test-root cleanup correction passed formatting, the full ordinary and race suites, native vet, native and Windows lint v2.13.2, and compilation plus focused vet of the Windows tests for amd64 and arm64.

The earlier SQLite race-test failure reported `context deadline exceeded` without the expected `ErrBusy` classification at `contention_test.go:199`.
A standalone `go test -race -count=1 -run '^TestPeerOpenRetriesAfterAttemptDeadline$' ./internal/index` on clean `develop` reproduced it.
No index code or test is changed by this follow-up.
The Unix cancellation regressions were also checked against temporary copies that reintroduced clone's fallback or removed bash's fallback; each test rejected the corresponding regression.

Decisions taken while implementing, recorded here because later packages
depend on them:

- **Two packages, per `architecture.md`: `internal/tool` and
  `internal/tool/builtin`.** The parent holds everything that is not about
  a specific tool — `Registry`, `MustSchema`, the `WithLimits` decorator,
  `Root`, `DecodeArgs`/`Int` — and knows no tool by name, so the Phase 2
  MCP adapter gets the same registry, limits and confinement by being
  wrapped, not by copying code.
- **Timeout and truncation are one decorator, `tool.WithLimits`, not
  per-tool code.** It embeds the `agentapi.Tool` interface (the four
  descriptive methods pass through) and overrides `Run` to apply a
  `context.WithTimeout` and `Truncate` every text part. A tool that hits
  the cap is reported as an `IsError` result, not a machinery error: the
  model should see "timed out after 30s" and try something smaller, not
  have the turn aborted. The decorator's own timer is told apart from a
  deadline or cancel inherited from the caller by `context.Cause`: the
  timer is created with `WithTimeoutCause` and a sentinel, so a caller's
  5 s budget expiring first passes through as the caller's error instead
  of being relabelled "timed out after 30s" (review finding, pinned by
  test). `Unwrap()` exposes the inner tool, the same convention as
  `errors.Unwrap`. Defaults: 30 s, 50 kB (~12k tokens).
  `bash` opts out of the decorator's timeout (zero) because it enforces its
  own per-call one, which may legitimately exceed the default for a build.
- **Truncation keeps head and tail, cut on line boundaries, marker in the
  middle**, because the end of a command's output (the failing assertion,
  the summary line) is the most informative part. `tool.BoundedBuffer` is
  the streaming form for subprocess output — it retains head and a ring of
  the tail so a command printing gigabytes cannot exhaust memory — and a
  test pins that it renders byte-for-byte what `Truncate` would on the
  same bytes.
- **UTF-8 cuts go through `internal/text.Cut`.** It returns the longest
  prefix within a byte budget that ends on a rune boundary; the session
  picker, project context, tools and shells use it instead of slicing a
  string at a byte count. `Truncate` keeps its head-and-tail marker but
  uses the same cut for the head, so a Cyrillic prompt or line no longer
  ends in bytes that `encoding/json` turns into U+FFFD.
- **Schemas are generated from the argument structs with
  `invopop/jsonschema`** (chat decision; the alternatives were hand-written
  JSON literals, which drift from the struct, or a ~150-line reflection
  generator of our own). Required fields are those without `omitempty`,
  the same rule `encoding/json` applies, so schema and wire format cannot
  disagree; `$schema`, `$id`, `$ref`/`$defs` are stripped because provider
  requests embed the schema verbatim and resolve nothing. **Pinned to
  v0.13.0:** v0.14 requires Go 1.24, above the phase's 1.22 floor. It brings
  four indirect modules (`wk8/go-ordered-map`, `bahlo/generic-list-go`,
  `buger/jsonparser`, `mailru/easyjson`); raising the Go floor later
  unlocks the newer version. A test pins the complete generated document
  for a sample struct, since any drift changes every request.
- **`tool.Int` accepts a quoted number** (`"offset": "10"`) because small
  local models — the offline fallback profile — routinely quote integers,
  and rejecting an unambiguous call costs a round-trip. The advertised
  schema still says `integer` (the type implements `JSONSchema()`): the
  leniency is on the way in, not part of the contract.
- **Working-directory confinement is enforced now, by construction.**
  Every path a tool receives goes through `tool.Root.Resolve`, which checks
  the cleaned path lexically and then resolves the deepest existing
  ancestor's symlinks (dangling links by hand, since `EvalSymlinks` fails
  on them) and checks again, so `../..` and a link to `~/.ssh` both fail
  with `ErrOutsideRoot`. WP0.6's checkbox stays for the run-mode override;
  the mechanism is not optional per CONTRIBUTING. **Known limit: the check
  is not atomic with the file operation.** Go 1.22 has no `os.Root` (Go
  1.24; ollama's tools use it), which opens every path component with
  `openat` and so leaves no window. `Root.Resolve` runs before
  `os.Open`/`os.Rename`, so a symlink swapped in between (TOCTOU) escapes
  the root. Acceptable for a local single-user CLI, where the only other
  writer to the tree is the user; not acceptable once the core serves
  several users on one host. Recorded as risk R8; migrate to `os.Root`
  when the Go floor reaches 1.24, the `Root` type is the seam.
- **`glob` and `grep` shell out to ripgrep when it is installed and fall
  back to a pure-Go walk otherwise** (chat decision; the pure-Go path is
  the reference behaviour and the one every platform is guaranteed).
  Both prune the same set — hidden entries and `node_modules`, `vendor`,
  `target`, `dist`, `__pycache__` — which for rg means `--no-config`,
  `--glob '!.*'` and one `--glob '!name'` per directory, placed *after* the
  caller's own glob: rg gives later globs precedence and an explicit
  positive glob otherwise re-admits hidden files (found by test). rg
  additionally honours `.gitignore`; WP0.8 closes that gap in the walk.
  The pattern is always validated by the Go matcher first so an invalid
  glob or regex gets one message regardless of engine; the RE2 vs Rust
  regex dialect difference is accepted. Parity tests run when rg is in
  PATH. `grep` stops reading rg's output at the cap and cancels it rather
  than let a match-everything pattern scan the whole tree. `grep`'s
  `include` is anchored to the working directory in both engines — a
  slash-free pattern selects by file name anywhere, `cmd/**/*.go` by path
  from the root — which for rg means running it with the root as cwd and
  a relative target, since `--glob` patterns with a slash are anchored to
  rg's cwd (review finding: the walk matched on the base name only).
- **`edit_file` matches in four steps and never guesses.** Exact unique
  substring → the same with CRLF line endings when the file uses them →
  whole-line match ignoring a uniform indentation difference, re-indenting
  `new_str` to fit → failure
  with the closest lines rendered with visible whitespace (`→`, `·`).
  Any step that finds more than one candidate fails as ambiguous, listing
  line numbers; editing the wrong site is the one outcome worse than a
  failed call. An empty `old_str` creates a missing file or appends to an
  existing one, as the edit-block convention defines. There is
  no "read before you edit" bookkeeping: it is
  cross-tool state that belongs with a session (WP0.7), if anywhere.
- **`write_file` and `edit_file` write atomically** — temp file in the same
  directory, fsync, then rename, mode preserved — so a reader never sees a
  half-written file and a crash cannot leave an empty one. A symlink at
  the target is written *through*, not replaced: rename alone would swap
  a link the user placed on purpose for a plain file (review finding);
  `Root.Resolve` has already confirmed the link's target is inside the
  root, so following it stays confined. The result of `edit_file` echoes
  the changed region with line numbers so the model can verify without a
  second `read_file`.
- **`bash` runs a fresh `bash -c` (or `sh -c`) per call**, not a
  persistent shell: shell state between calls is exactly the kind of
  hidden state a replayed session (WP0.7) cannot reproduce. The command
  gets its own process group, killed whole on timeout,
  with `WaitDelay` so a detached child holding the pipes does not
  hang the call. Non-zero exit and timeout are `IsError` results carrying
  the output gathered so far; a missing shell is a machinery error.
  `timeout` is in seconds (default 60, max 600). **`bash` is not confined
  to the working directory and cannot be**: `cmd.Dir` only sets where the
  shell starts, and `cd / && cat ~/.ssh/id_rsa` runs as written. The
  confinement `tool.Root` gives the file tools does not extend to a
  subprocess. There is no command blocklist either — WP0.6's confirmation,
  with the command shown, is the control, and a blocklist gives false
  confidence. Until WP0.6 the tool is simply not registered. Windows uses
  `cmd.exe /C` and plain `Process.Kill`.
- **`todo` keeps the plan in memory** (`builtin.TodoList`, mutex-guarded
  for WP0.11's parallel groups) and returns it rendered as a checklist;
  `cmd/hint` prints that result to stderr, which is how the plan is
  "shown to the user". No new `Event` kind: `EventToolEnd` already carries
  it, and a display concern does not justify touching the WP0.1 contract.
  Persistence is WP0.7's.
- **`list_dir` is recursive**, capped at 500 entries with a pointer at
  `glob`; `read_file` pages 2000 lines with a 1-based `offset` and
  `cat -n` numbering, refuses binaries by NUL probe and files over 50 MB.
- **`cmd/hint` registers `builtin.ReadOnly` only** (chat decision):
  `read_file`, `list_dir`, `glob`, `grep`, `todo`. `builtin.All` exists and
  is tested; wiring `write_file`/`edit_file`/`bash` before WP0.6 would make
  the binary run in what WP0.6 calls `--yolo` without the loud warning.
  The wiring itself is pinned by `cmd/hint/main_test.go` (every registered
  tool is `ClassRead`), so the switch to `builtin.All` has to land with
  the gating, not before it.
  Tool starts and failures are announced on stderr so stdout stays clean
  for pipes. Acceptance scenario 1 (`list_dir`/`read_file` without manual
  context assembly) is therefore live; scenario 2 waits for WP0.6.
- **Registry validates at registration**, not at request time: a
  malformed schema, unknown class or duplicate name fails `hint` at
  startup instead of as a provider 400 mid-turn. `Tools()`/`Schemas()` are
  sorted by name, matching `agent.schemas()`'s determinism rule.

### WP0.6 — Permission system — **done**

**Branch:** `dev/wp0.6-permissions`

- ✅ Action classes: `read` (no confirmation), `write` (confirm with diff), `execute` (confirm with command shown)
- ✅ Run modes: `--ask` (default), `--auto-edit` (writes silent, execute asks), `--yolo` (nothing asks, loud warning)
- ✅ Session allow-list of remembered grants ("always allow `go test`")
- ✅ File tools confined to the working directory by default (the
      mechanism, `tool.Root`, landed in WP0.5; this covers the run-mode
      policy around it)
- ✅ Register `write_file`, `edit_file` and `bash` (`builtin.All`) in
      `cmd/hint` behind the permission layer — WP0.5 deliberately wired
      only `builtin.ReadOnly`. `bash` is the one tool `tool.Root` cannot
      confine (a subprocess goes where it likes), so its prompt must show
      the full command and `--auto-edit` must keep asking for it
- ✅ Classify a tool's `error` in `internal/agent.runTools` before
      wrapping it: a `context.Canceled` / `DeadlineExceeded` that a tool
      passes through (the WP0.5 limits decorator forwards a caller's
      cancel or deadline untouched) currently becomes `ErrUnknown` "tool
      machinery failed" and ends the turn with `FinishError` instead of
      `FinishCanceled`. Route it through `agentapi.KindOf` so Ctrl-C
      during a running tool ends the turn the same way it does between
      tools — a denied permission (WP0.6's own new outcome) needs the
      same seam, so fix both together
- ✅ Tests: every class × every mode, allow-list persistence within a session, path-escape attempts

#### Permission errors and diff memory follow-up — issue #36

**Branch:** `fix/permission-errors-diff-memory`

The 2026-11-11 inspection of `develop` (`3a18de1`) and every current source branch found the same unresolved S3 and S33 implementations from [#36](https://github.com/mrYush/hint/issues/36).
This follow-up belongs to WP0.6 and keeps the delivered package's original scope and status.
The owner also requested propagation of reader failures on 2026-11-11; EOF remains an ordinary denial.

Implementation plan and acceptance criteria:

- ✅ Return wrapped prompter errors from `Gate.Authorize`, preserving `errors.Is`/`errors.As`, denial on failure, no remembered grant and the priority of an ended context.
- ✅ Return wrapped non-EOF input errors from `ReaderPrompter`; retain denial for EOF, empty answers and missing prompters.
- ✅ Store only the active `[-d, d]` frontier range at each Myers step and adjust backtracking to the per-step offset.
  Preserve the shortest script, delete-before-insert tie-break, unified output, edit-distance cap of 2000 and full-replacement fallback.
  Linear-space Myers and changes to the cap or tool APIs are out of scope.
- ✅ Add regression tests for prompt errors and cancellation, reader failures versus EOF, real-gate agent failure, minimum edit distance and both sides of the diff cap.
- ✅ Stop a client-side prompt failure from crossing the RPC boundary as silence: `shell.RunTurn` cancels the turn and returns the wrapped cause at once, instead of letting the core deny after `DefaultPermissionWait`.
  The end-to-end regression runs the CLI's `ReaderPrompter` through the real in-process RPC server and asserts that the turn is cancelled, no tool runs and the session takes the next turn.
- ✅ Measure allocation bytes before and after using the same high-distance and fallback benchmarks; run formatting, ordinary and race tests, vet, pinned lint and CGO-free Linux/arm64 build checks.
- ✅ [PR #124](https://github.com/mrYush/hint/pull/124) integrated the fix for [#36](https://github.com/mrYush/hint/issues/36), released in v0.4.1.

Local verification on 2026-11-11 (macOS/arm64, Go 1.26.10): `gofmt -l .`, `git diff --check`, `go test ./...`, `go test -race ./...`, `go vet ./...`, `golangci-lint run ./...` v2.13.2 and `GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build ./...` passed.
The full test suites required execution outside the sandbox for their local HTTP servers and subprocesses; Go and lint used caches under `/private/tmp`.
The new gate, reader, real-gate agent and shell prompt-failure regressions failed on the original implementation and passed after the fix.

Allocation measurements use `go test ./internal/diff -run '^$' -bench '^BenchmarkLines$' -benchmem -count=3` with identical benchmark inputs before and after the frontier change.
The table reports the median allocation bytes per operation, including the edit script and Go allocation rounding; these are allocated bytes, not peak resident memory.

| Benchmark | Before (B/op) | After (B/op) | Reduction |
|---|---|---|---|
| 1000 removed and 1000 inserted lines, distance 2000 | 65,966,030 | 34,203,477 | 48.1% |
| 3000 removed and 3000 inserted lines, capped fallback | 66,054,114 | 34,291,541 | 48.1% |

Trace storage remains quadratic in the explored edit distance and bounded by the existing cap.
The independent small-input edit-distance oracle, existing unified-output and tie-break tests, and new anchor-preservation cases below, at and above the cap verify that compact storage keeps the original diff behavior.

Decisions taken while implementing, recorded here because later packages
depend on them:

- **Three packages share the work, by dependency direction.**
  `internal/permission` is pure policy over an `agentapi.PermissionRequest`
  — `Mode`, the allow-list, the `Prompter` — and knows no tool by name.
  The preview a prompt shows (`tool.Describer`, `tool.Describe`) is tool
  machinery and lives in `internal/tool` next to `WithLimits`, so
  `builtin` implements a preview without importing the policy package,
  and an MCP-provided tool (Phase 2) that has no preview is described by
  its name and raw arguments. The diff itself is `internal/diff`, a
  hand-written Myers line diff with unified rendering (the stdlib has
  none and CONTRIBUTING prefers no new module). `internal/agent` imports
  neither: it declares the consumer-side `Authorizer` interface
  (`Review` + `Authorize`) that `permission.Gate` satisfies, and a test
  stands in a fake.
- **The prompt is emitted before it blocks, and only when it is really
  asked.** `Review` decides — mode first, then the allow-list — and only
  builds the preview (a diff means reading the file) when somebody will
  look at it; the loop emits `EventPermission` and then blocks in
  `Authorize`. Read-class calls, calls a mode silences, and calls an
  earlier "always" covers are never announced. `cmd/hint` ignores the
  event because the gate's `ReaderPrompter` already drew the question on
  stderr; the event still travels the stream for Phase 1's RPC client,
  which will answer it instead. No `PermissionResponse` wire type was
  added — that is Phase 1's, with the transport that carries it.
- **"Always" exists for commands only, and only as `program subcommand`.**
  A grant is the program plus the word after it, for programs whose first
  argument names the action (`go`, `git`, `npm`, `cargo`, `docker`,
  `kubectl`, `pip`, …): `go test ./...` grants `go test`, which then
  covers `go test ./internal/...` but not `go testify` or `go build`. A
  later command matches only if the text after the scope carries no shell
  metacharacter (`; & | < > $ \` ( )` or a newline), so `go test; rm -rf ~`
  is not covered. Nothing else is granted: not a bare program name
  (`sudo`, `bash -c`, `python -c`, `xargs`, `env` run whatever follows,
  and `curl` or `make` take their whole behaviour from arguments a prefix
  does not look at), not a program whose next word is a flag, not a
  command that starts with `VAR=value`. Those are confirmed one at a time
  — a list of programs safe to grant by name is never complete, so there
  is none. Review finding: the first cut scoped unknown programs to their
  first word, which made `sudo x` cover `sudo rm -rf /`. The remaining,
  accepted limit of a prefix grant: `go test` covers `go test -exec
  'rm -rf /'`; the user who answers "always" trusts the program, not each
  future argument. Writes get no "always" at all: a per-file grant would
  hide the next diff to that file, and a run-wide one is `--auto-edit`
  with a keystroke, which exists as the flag where it is visible. The
  list lives in memory for the process; persisting grants is a WP0.7
  decision, not an oversight.
- **The stdin prompter owns stdin.** A blocked read cannot be interrupted,
  so `ReaderPrompter` reads lines on one goroutine for the life of the
  process and a prompt cancelled by Ctrl-C leaves it parked on the next
  line; a line typed while no prompt was waiting is discarded before the
  next question, so it cannot be taken as its answer. Consequence for
  WP0.9: the REPL must take its input through the same reader, not open
  stdin beside it. The prompt shows at most 16 kB of a diff
  (`tool.Truncate`, head and tail); the `PermissionRequest` on the event
  stream stays whole — how to show a long `Detail` is the client's call,
  per the contract.
- **Fail closed.** No prompter, stdin at EOF (`hint … < /dev/null`, a closed pipe), or an empty answer all deny; only `y`/`yes`/`a`/`always` allow.
  Prompter failures and non-EOF input errors propagate and abort the turn without running the call or remembering a grant (issue #36).
  Over RPC the client's prompter is not the core's `Gate`, so `shell.RunTurn` sends `turn.cancel` and returns the cause itself rather than leaving the core to deny after `DefaultPermissionWait`; the core records the call as canceled.
  `cmd/hint` says up front when stdin is not a terminal and what will be denied, and `--yolo` prints a loud warning before the first request.
  The model reads an ordinary denial as an error result telling it not to retry the same action unchanged; the turn continues.
- **Preview cost.** `Gate.Review` checks the mode before building a
  preview and the allow-list after, because a command grant needs the
  command text. Only execute-class calls can be granted and their preview
  is the command itself, so no diff is ever computed for a call a grant
  then silences.
- **No mode lifts `tool.Root`.** `--yolo` stops asking; it does not let
  `write_file ../secret` through. Pinned by `TestYoloDoesNotLiftRoot`.
- **A client-side prompt failure cancels the turn.** The core's gate can propagate its own prompter error, but the CLI's `ReaderPrompter` runs in the shell; `shell.RunTurn` therefore cannot return that error to the core and instead sends `turn.cancel`, waits for the terminal event and reports the wrapped cause itself.
  Treating the failure as a cancel keeps every unfinished call in the session with a "canceled" result, and `--output json` still reports `finish_reason: error` because the shell's turn failed.
  Staying silent would leave the core waiting for `DefaultPermissionWait` and then turn a broken stdin into an ordinary denial.
- **Cancel is classified by the context, not by the error's type.**
  `runTools` now treats any error — from a tool, or from the prompt —
  with `ctx.Err() != nil` as a cancel: the interrupted call and every
  call after it get a `canceled` result and the turn ends
  `FinishCanceled`, exactly as a cancel between calls did. An error with
  the context alive is a machinery failure and aborts the turn, wrapped
  with `KindOf(err)` so a classified `*agentapi.Error` keeps its kind
  instead of flattening to `ErrUnknown`.
- **`edit_file`'s preview and edit share one plan.** Run and Describe
  both start from `editFile.plan`, which resolves the path and computes
  the new content without writing, so the diff the user confirms and the
  bytes that land cannot disagree; the file changing in between is the
  TOCTOU limit WP0.5 already accepts. `write_file` previews a binary or
  oversized target with a size-only summary rather than a diff.
- **Modes are flags, not config.** `--ask`/`--auto-edit`/`--yolo` are
  mutually exclusive cobra flags and not part of `config.Flags`: a run
  policy is not a provider profile. A config or environment default for
  the mode is a possible later addition, not part of this package.

### WP0.7 — Sessions — **done**

**Branch:** `dev/wp0.7-sessions`

- ✅ Append-only JSONL, one file per session:
      `~/.local/share/hint/sessions/<project-hash>/<created>_<id>.jsonl`
      (`$XDG_DATA_HOME` respected; the creation timestamp in the name makes
      a plain listing sort by age, the hash is SHA-256 of the resolved
      working directory, the header records the path in clear)
- ✅ Record kinds: `session` (header), `message` (one `agentapi.Message`
      verbatim — user/assistant/tool/system are its roles, and a tool call
      travels inside its assistant message), `compaction` (checkpoint)
- ✅ Commands: `hint` (new session), `hint -c` (continue latest in this directory), `hint -r` (pick from a list), `hint --no-session`
- ✅ Golden tests for the session format (backward-compat gate)
- ✅ Backlog (audit 2026-09-28, B3; does not block `v0.2.0`, decided 2026-10-11): a complete last record without `\n` is torn; reopen after append must succeed — [review](review-2026-09-28-go-practices.md#b3--a-complete-last-record-without-n-turns-the-session-file-unreadable) ([#33](https://github.com/mrYush/hint/issues/33), `fix/session-tail-and-lock`)
- ✅ Backlog (audit 2026-09-28, S17): an open session holds an exclusive lock; a second run gets `ErrLocked` instead of interleaving records — [review](review-2026-09-28-go-practices.md#persistence-and-files) ([#33](https://github.com/mrYush/hint/issues/33), `fix/session-tail-and-lock`)
- ✅ Backlog (audit 2026-09-28, S19): the golden file is loaded from a copy; `ExampleRecorder` uses a temporary directory — [review](review-2026-09-28-go-practices.md#persistence-and-files) ([#33](https://github.com/mrYush/hint/issues/33), `fix/session-tail-and-lock`)
- ✅ Backlog (audit 2026-09-28, S20; [#41](https://github.com/mrYush/hint/issues/41)): UTF-8-safe truncation of the prompt in the session picker — [review](review-2026-09-28-go-practices.md#L291-L304) ([#41](https://github.com/mrYush/hint/issues/41), `fix/utf8-truncation`)

Decisions taken while implementing, recorded here because later packages
depend on them:

- **A record wraps an `agentapi.Message` verbatim** (chat decision). The
  checklist's kind list — user/assistant/tool_call/tool_result/system —
  is the message's role, not a record kind of its own: splitting a tool
  call out of the assistant message that made it would force every reader
  to reassemble what `Message.Validate` already guarantees, and the
  contract promises sessions are persisted in its terms. The file is
  therefore a `Record{Kind, At, …}` tagged union in the pkg/agentapi
  style, round-tripping through `encoding/json` with no custom
  marshalling; `session.FormatVersion` (1) and `agentapi.WireVersion`
  both sit in the header.
- **A compaction is a checkpoint, and `agentapi.Compaction` gained
  `History`** (chat decision; Pi's `retainedTail`). The event carried
  only the summary and a count, from which the post-compaction history
  cannot be rebuilt — the replaced region is not contiguous once the
  tail has been shrunk, and the split is the loop's private policy. The
  loop now fills `History` with the exact messages the next request
  carries (pinned against the fake provider's next request), the
  `compaction` record stores it, and loading a file is "the last
  checkpoint, then every message after it". The field is optional on the
  wire, so `WireVersion` stays 1; the cost is the retained tail written
  twice, which compaction's rarity and the window bound make cheap. The
  alternatives — re-compacting on every resume (an LLM call per `-c` of
  a long session, the earlier summary thrown away) or exporting the
  split algorithm for the loader to replay (a session then depends on
  the estimator's arithmetic) — were rejected.
- **The system prompt is not stored** (chat decision, as Pi does).
  WP0.8 derives it from HINT.md and the project, both of which change
  between runs; a frozen copy would go stale. `cmd/hint` prepends a fresh
  preamble every run and tells `session.Recorder` its length, and the
  Recorder strips exactly that many leading messages from a checkpoint's
  History. The count stays right because compaction keeps the prompt
  verbatim and inserts the marked summary after it. On load the file has
  no prompt, so `Session.Messages` marks every leading system message as
  a summary, including files written before `Message.Summary` existed.
  A later compaction folds an old summary into the new one.
- **"Always" grants stay in the process** (chat decision). `hint -c`
  starts with an empty allow-list: a grant given yesterday must not run a
  command silently today. A `grant` record kind can be added later
  without a format bump.
- **`internal/console.LineReader` is the one reader of stdin.** WP0.6's
  prompter owned stdin on a goroutine; the session picker needs the same
  stream before the first prompt, and two `bufio.Reader`s on one
  descriptor would race for bytes. The reader moved to its own package —
  `DiscardPending` and a sticky terminal error included — and
  `permission.NewLinePrompter` and `session.Choose` share one instance
  built in `cmd/hint`. WP0.9's REPL takes its input through it as well.
- **A torn tail is truncated on open, like a journal.** A record is one
  line that ends in a newline: the writer appends the newline in the same
  write as the record, so an unterminated tail is an interrupted append,
  not a committed record, whether or not its bytes parse. Readers ignore
  it with a warning, and `Store.Open` truncates the file back to the last
  terminated record before appending, so the next record starts a clean
  line. That is the only time bytes are removed from a session file.
  `List` is read-only and skips a file it cannot read, so one damaged
  session does not hide the others.
- **An open session holds an exclusive lock.** `Store.Open` locks a
  sidecar file beside the session before loading it and keeps the lock
  until `Close`, so two `hint -c` runs cannot interleave two histories;
  the second gets `ErrLocked`, which the RPC layer reports as busy. The
  lock is a sidecar rather than the session file because a Windows
  byte-range lock on the session would also hide it from readers;
  `Store.Peek` reads without locking, which is what listing and forking
  another run's session need. `syscall.Flock` takes it on Unix and
  `LockFileEx` on Windows, so a crashed process releases it.
- **Forward compatibility follows the wire types' rule.** An unknown
  record kind, or a message carrying an unknown part kind
  (`agentapi.ErrUnknownKind`), is skipped with a warning the CLI prints
  when it continues the session; a header with a newer `FormatVersion`
  is refused with a message naming both versions; a malformed complete
  line is an error, not a skip — silently dropping real data would be
  worse than failing.
- **Dangling tool calls are repaired on read.** A run interrupted
  mid-batch leaves an assistant message whose tool calls have no
  results (a machinery abort writes none for the failing call), and
  every supported dialect rejects that history. `Session.Messages`
  synthesizes an error result saying no result was recorded; it is a
  view — `Len` still counts the file's records — so the file is never
  rewritten to hide the interruption.
- **Recording is best effort once the answer streams.** Writing the
  user message fails the run before the first request (a read-only
  disk is better learned about now); a later write failure sticks in
  the Recorder and is reported once at the end, with the exit status
  still the turn's.
- **"Latest" is modification time**, not creation: `-c` continues the
  conversation that last grew. The picker lists at most 20, newest
  first, with the first prompt's first line, and accepts a number or an
  id prefix (older sessions stay reachable by id). It refuses — rather
  than silently starting a new session — when nobody answers, while
  `-c` or `-r` in a directory with no sessions starts one with a
  notice.
- The initial session store allowed concurrent appends.
  The v0.4.1 session lock now prevents a second writer.
  On resume the model resends the todo list, and WP0.9 added explicit session selection and listing.
- Incidental: `cmd/hint` printed a run-time error twice (cobra and
  main); `SilenceErrors` is now set alongside `SilenceUsage` inside
  `RunE`, so flag errors keep cobra's usage text and everything else is
  printed once.

### WP0.8 — Project context — **done**

**Branch:** `dev/wp0.8-project-context`

- ✅ Read `HINT.md` (plus `AGENTS.md`/`CLAUDE.md` as compatible names) from the project root into the system prompt
- ✅ Auto-context of the current directory — as today, but with a size limit and `.gitignore` filtering
- ✅ Backlog (audit 2026-09-28, S20; [#41](https://github.com/mrYush/hint/issues/41)): UTF-8-safe truncation in instruction excerpts, budget cuts and bounded reads — [review](review-2026-09-28-go-practices.md#L291-L304) ([#41](https://github.com/mrYush/hint/issues/41), `fix/utf8-truncation`)

Decisions taken while implementing, recorded here because later packages
depend on them:

- **`internal/project` replaces `internal/context`** (the layout in
  `architecture.md` already named it). The old package was fifty lines
  of `os.ReadDir`; nothing of it survives, and the `dirctx` import alias
  that dodged `context.Context` goes with it.
- **`.gitignore` is git's job: `git ls-files --cached --others
  --exclude-standard`** (chat decision, the same shape as WP0.5's
  ripgrep: an external tool as the fast, exact path and pure Go as the
  fallback). Alternatives priced and rejected: `go-git`'s gitignore
  package plus a hand-built hierarchical matcher (~200
  lines and a large module for one subpackage), `sabhiram/go-gitignore`
  (unmaintained, known negation bugs), a home-grown parser (gitignore semantics — anchoring, `**`,
  negation, dir-only — are deceptively deep). Cost accepted: outside a
  repository, or without git installed, only the hidden-and-dependency
  rule applies; a process is spawned per listing, which the cold-start
  budget absorbs. `project.Rules` is the one seam: `cmd/hint` builds
  the overview through it and `internal/tool/builtin` gives it to the
  pure-Go walks of `list_dir`, `glob` and `grep` (`WithGit`), which
  closes the difference WP0.5 recorded between the walks and ripgrep.
  A `git ls-files` listing is turned into an `Ignorer` — kept if git
  listed the path or something beneath it, everything under a listed
  path kept wholesale so a submodule's contents are not hidden — and
  `project.Basic` (hidden entries, `node_modules`/`vendor`/`target`/
  `dist`/`__pycache__`) still applies on top, so a committed `vendor/`
  is pruned as before.
- **Instruction files are searched from the git root down to the
  working directory, outermost first** (chat decision; the common
  convention among coding agents). In each
  directory the first of `HINT.md` > `AGENTS.md` > `CLAUDE.md` wins and
  the others are not read, so a project keeping both is not told the
  same thing twice. The root is the nearest
  ancestor with a `.git` entry (directory or worktree file); without
  one only the working directory is searched. A global
  `~/.config/hint/HINT.md` was deferred to WP0.9 with the other flags.
- **One 32 KiB budget for all instruction files, shared, truncating**
  (chat decision). The budget is shared
  rather than per file because it is the total that competes with the
  conversation for the context window, and the preamble is the one
  part of a request that compaction never touches. A file that
  overflows is cut at the remaining budget and marked; later files are
  skipped; each cut or skip is a stderr warning. The read itself is
  bounded (`io.LimitReader`), so a symlinked log
  is never loaded to be discarded. A per-file skip was
  rejected because one large file would silently leave a project with
  no instructions at all. Whitespace-only files cost nothing.
- **The overview is a `project.Overview` strategy; `Tree{Depth: 2,
  MaxEntries: 100}` is the default** and `None` exists. Other agents' caps range from 20 to 200
  entries; two levels is
  what a developer glances at. Truncation says so in the listing so
  the model reaches for `list_dir`. The interface, rather than a
  constant, is deliberate: the user's intent is to let the *agent*
  choose the overview shape later from the conversation history
  (which files it has been reading, what the user keeps asking
  about). That is a Phase 1–2 item once there is a per-turn hook to
  hang it on; it is not scheduled here.
- **Placement stays one `SystemMessage`.** Sending instructions as
  a user-role message lets them be swapped mid-session without
  invalidating a cached system prefix; `hint` rebuilds the preamble
  every run and never stores it (WP0.7), so the swap has nothing to
  buy. `session.NewRecorder(sess, len(preamble))` is unchanged.
  Instruction files render as `<project_instructions><file path=…>`
  blocks after the overview, with a line saying the nearest file wins.
  They are the one file content placed in the system prompt rather
  than quoted as untrusted tool output, because they are the user's
  own words to the agent.
- **Limits are functional options on `project.Load`** (`WithGit`,
  `WithInstructionBudget`, `WithInstructionNames`, `WithOverview`)
  with package constants as defaults, so WP0.9's flags and config keys
  attach without changing a signature. The overview walks an `fs.FS`
  (`os.DirFS` in production, `fstest.MapFS` in tests); instruction
  files are read through `os` directly, since walking up past a
  working directory does not fit a rooted `fs.FS` cleanly.
- **Failures degrade to warnings, printed once by `cmd/hint`.** Only a
  working directory that cannot be read is an error. A git failure
  that is not "not a repository" (a corrupt index, a killed process)
  is reported by `Load`; the tools that meet the same failure fall back
  to `Basic` silently rather than report it on every call.
- Known limits, deliberately not addressed: `.hintignore`; `@import` expansion inside instruction files;
  case-insensitive filesystems where
  `HINT.md` and `hint.md` are one file are not special-cased. What
  happens when the instruction files do not fit the budget — today a
  blind cut, with the nearest files the first to be dropped — and how
  the model reaches the text that was cut, is worked out in
  [WP0.12](#wp012--instructions-beyond-the-budget--done); just-in-time loading
  of a subdirectory's instructions lives there too.

#### Project context reliability follow-up — issue #40

**Branch:** `fix/issue-40-project-reliability`

Tracks [#40](https://github.com/mrYush/hint/issues/40).

- ✅ Probe Git worktrees with a stable locale and preserve command and context errors under the existing time limits (S11).
- ✅ Key instruction summaries by both prompts, primary profile and budget, sync and publish cache entries atomically, and skip caching fallback responses (S18).
- ✅ Reuse compiled rule globs and report every rule warning (S21).

### WP0.9 — Run modes and CLI surface — **done**

**Branch:** `dev/wp0.9-cli-surface`

Breaking change accepted (see PLAN.md): bare `hint` = interactive REPL.

- ✅ Interactive REPL (plain readline loop, no TUI framework)
- ✅ One-shot: `hint -p "question"` — exits after the answer; `--output json` for scripts
- ✅ Compatibility alias: `hint "question"` (positional args) behaves as one-shot, prints a one-line migration hint
- ✅ `--debug` logging with key masking
- ✅ The session surface WP0.7 left here: `--session <id>` (a full id or
      a unique prefix) and `hint sessions`
- ✅ `hint models` (left here by WP0.3): Ollama's native listing for an
      ollama profile, `GET /models` of the dialect for every other kind
- ✅ WP0.8's limits as flags and config keys: `--instruction-budget` /
      `instructions.budget`, `--overview-depth` / `overview.depth` (0 for
      none), `--overview-entries` / `overview.max_entries`, each also as a
      `HINT_*` variable
- ✅ Global `~/.config/hint/HINT.md`, read before the repository's files
      under the same budget
- ✅ Profile `context_window` (also `HINT_CONTEXT_WINDOW`,
      `--context-window`) sizes the agent's proactive compaction — the
      input WP0.12's rung 0 needs

Decisions taken while implementing, recorded here because later packages
depend on them:

- **The REPL is a line loop over `console.LineReader`, and it lives in
  `cmd/hint`.** No readline library: the terminal's cooked mode gives
  backspace and Ctrl-U, and a real line editor with history is what
  Phase 1's TUI brings (`--plain` keeps this loop). Each line is one
  question; `/help`, `/exit` and `/quit` are the only commands, and an
  unknown `/word` is refused rather than sent, so a mistyped command does
  not become a prompt. Answers go to stdout and everything else — the
  `> ` prompt, notices, permission questions — to stderr, so
  `hint > transcript` captures the answers alone, as it does for a
  one-shot. The loop cannot live in `internal/console` as the layout
  once suggested: it needs the agent, the session and the permission
  gate, and `console` is the leaf those import. WP1.3 replaces it with
  an RPC client anyway.
- **Bare `hint` without a terminal is an error, not a pipe reader.**
  `echo q | hint` could have read stdin as the question, but the same
  stream is the permission prompter's, and a pipe cannot answer; the
  error names `-p`. A one-shot with a non-terminal stdin still runs and
  says up front what will be denied (WP0.6's notice).
- **Ctrl-C.** A one-shot cancels the run as before. The REPL takes
  SIGINT on its own channel: at the prompt it prints how to leave
  (Ctrl-D or `/exit`), during a turn it cancels that turn's context
  only. The session, the run's `always` grants and the line reader all
  survive; the reader is left parked on the next line as its contract
  promises, and the terminal has already discarded the half-typed line.
  A SIGINT that arrives between turns is dropped before the next prompt
  so it cannot cancel the question that follows. SIGTERM ends both modes.
- **`session.Recorder` is the run's conversation.** It seeds itself
  from the continued session, keeps the conversation in memory
  (`Messages`, `Append`) and journals to disk. The REPL asks it for the
  history before every turn — one code path with and without a session
  file — and a disk failure mid-session degrades to a warning printed
  once rather than a lost conversation. The alternative, re-reading
  `Session.Messages()` each turn, diverges from the run the moment a
  write fails. `Append` still fails the turn before the first request
  when the user message cannot be written at all (WP0.7's rule).
- **`--output json` is one object, printed after the turn**: `answer`
  (every text fragment of the turn, joined — what the text output
  streamed), `finish_reason`, `session_id`, `usage`, `error`. A failed
  turn still prints the object, with `error` and `finish_reason:
  "error"`, and exits non-zero, so a script can parse stdout regardless
  of the outcome. A JSON Lines event stream was rejected: that is the
  Phase 1 RPC surface, and the events on it are already `agentapi.Event`;
  `--output` is refused without `-p`, since a session has no one answer.
- **The debug trace is a file per run** under `$XDG_STATE_HOME/hint/log/`
  (default `~/.local/state/hint/log/`), named by time and pid, its path
  printed on stderr at start; `--debug` or `HINT_DEBUG` turns it on.
  Contents: the arguments, the working directory, the profiles (masked by
  `Profile.String`), the mode and window, the system prompt, every
  request body as the client sends it (its own line, key masked by
  `config.Mask`), the response status, every complete message as JSON,
  tool starts with their arguments, tool ends with size and first line,
  permission requests, compactions, errors and usage. Every line passes
  through `config.Redact` with `Config.Secrets()` inside an `io.Writer`
  decorator (`internal/debuglog`), so a secret quoted in a body is
  scrubbed even where a client forgot to mask. Agent events remain timestamped text.
  Provider diagnostics use a `slog` text handler on the same redacting writer, with string attributes scrubbed before encoding as well.
  Failing to open the file is a warning, not a refusal.
  The file and its directory are owner-only: the trace holds the user's prompts and code.
- **Numeric and boolean flags are typed** ([#37](https://github.com/mrYush/hint/issues/37)).
  Cobra parses values; `Changed` determines whether a `*int` / `*bool` override reaches the loader, preserving explicit `--overview-depth=0` and `--summarize-instructions=false`.
  Invalid flag syntax exits 2; a parsed value outside the configuration range exits 1, as does an invalid file value.
  The loader reports configuration keys rather than CLI flag spellings; invalid environment values remain warnings that leave the lower-priority value alone.
  YAML uses pointers too, so a project's `overview: {depth: 0}` survives merging with a global depth of 3.
- **Config owns the limit defaults; `project` keeps its constants.**
  `config` is loaded before anything else and must not import `project`,
  so the three numbers exist twice and `internal/project`'s test asserts
  they are equal. The resolved `Config` always carries final values (the
  loader applies defaults, per WP0.2), so `cmd/hint` never knows a
  default and `project.Load` is always given explicit options.
- **The global `HINT.md` is the outermost layer**, read first under the
  shared budget and rendered with the same `<file path=…>` block, so the
  model sees where a rule came from. It lives beside the config
  (`config.GlobalDir`, honouring `XDG_CONFIG_HOME`); a missing file
  costs nothing, and a run inside `~/.config/hint` itself lists it once.
- **`context_window` sizes the default profile's compaction only.**
  `agent.DefaultLimits()` is exported so the CLI overrides one field. The
  fallback profile keeps the same limits; a smaller window there is
  caught by its own `ErrContextOverflow` and WP0.4's reactive compaction.
  WP0.12's rung 0 takes the same number for the instruction budget.
- **`hint models` for the dialect is `GET /models`** with the profile's
  key, failures classified as for a chat request (`ErrAuth`,
  `ErrNetwork`), the URL derived from the base the way the completions
  URL is; an ollama profile uses the native listing, which knows sizes
  and pull dates. `provider.Models` is the composition root's adapter
  over the two shapes. Output is one model per line, name first, so
  `grep` and `cut -f1` work; the count and the endpoint go to stderr.
- Known limits, deliberately not addressed: no line editing or history
  beyond cooked mode, no multi-line questions, no `/new`, `/mode` or
  `/compact` commands (Phase 1's TUI); piped stdin is not read as a
  question; `hint sessions` and `--session` see the working directory's
  sessions only.
- [Issue #38](https://github.com/mrYush/hint/issues/38) adds seven-day retention for timestamped debug traces when a new trace opens.
  Recently modified traces are retained even when their start timestamp is older than seven days.
  Cleanup is best-effort and failures are recorded in the new trace.
  Traces include full prompts, responses, tool calls, and project-file content, with configured API keys redacted.
- [Issue #38](https://github.com/mrYush/hint/issues/38) passes validated process inputs through CLI startup, engine configuration and reload, setup, sessions, and debug logging.
  Help, version, and argument validation work without a home directory.
  Usage errors exit with status 2 and SIGINT exits with status 130 and SIGTERM with status 143 for one-shot, RPC, and serve invocations.
  Expected signal cancellation does not print an error.

### WP0.10 — CI, release, distribution — **done**

**Branch:** `dev/wp0.10-ci-release`

- ✅ GitHub Actions: build matrix {darwin,linux,windows} × {amd64,arm64}, test + lint (golangci-lint) gates
- ✅ goreleaser config; binaries attached to GitHub Releases
- ✅ Homebrew tap
- ✅ linux/arm64 hardware run: Pi 4 4 GB `pi-bench` `20261011-105151` on
      commit `b2aee40`
      ([summary](evidence/pi-4-20261011-105151/summary.md); the raw
      `runs.jsonl` stays local).
      Cold turn, `-c` follow-up, new session, and failover (notice present,
      all exits 0). The board thermally throttled (max 85.7 °C, clock down
      to 600 MHz); the 2048-token raw row is not a cool-board ceiling.
      The run does not exercise criterion 2's edit-confirmation prompt.
- ✅ Raspberry Pi 5 + Ollama smoke of the acceptance scenarios, accepted
      as done on 2026-11-02. It did not gate `v0.2.0` (decided 2026-10-11).
      No separate run log is stored; the measured linux/arm64 log remains
      the Pi 4 bench above.
- ✅ Update README for the new CLI surface

Decisions (2026-09-07):

- **Tests run on Linux only; the other targets are compiled, not tested.**
  One `ubuntu` job runs `gofmt`, `golangci-lint`, `go vet` and
  `go test -race` with ripgrep installed; a six-way matrix cross-compiles
  every release target with `CGO_ENABLED=0`. Native macOS and Windows
  runners would test the `shell_windows.go` and tty paths for real, at
  three to ten times the runner minutes and a ripgrep install per OS;
  the Pi acceptance run covers the one non-Linux-amd64 platform the
  phase promises. Revisit when a platform-specific bug slips through.
- **Homebrew cask, not formula.** goreleaser is retiring its `brews`
  block in favour of `homebrew_casks`, and a prebuilt binary is what a
  cask is for. The cask depends on the `ripgrep` formula and carries the
  quarantine-lifting post-install hook goreleaser documents for unsigned
  binaries. Signing and notarization stay out of scope for `v0.2.0`.
- **The tap push is a separate secret.** `HOMEBREW_TAP_TOKEN` must be a
  token with write access to `mrYush/homebrew-tap`; the workflow's own
  `GITHUB_TOKEN` is scoped to this repository. Pre-releases skip the tap
  (`skip_upload: auto`), so `v0.2.0-alpha` needs no token; the first final
  tag does.
- **Version from two sources.** goreleaser sets `main.version`, `commit`
  and `date` through `-ldflags -X`; a `go install ...@vX.Y.Z` or a plain
  `go build` in a checkout gets the same shape from
  `debug.ReadBuildInfo` (module version, `vcs.revision`, `vcs.time`,
  `-dirty`). The flags win when set.

Decision (2026-09-14):

- **Pi 5 smoke does not block `v0.2.0-alpha`.** WP0.1–WP0.12 and the release
  pipeline are enough for the pre-release tag.

Decision (2026-10-11):

- **Pi 5 smoke and the audit fixes do not block `v0.2.0` either.** B1–B3
  and M1–M2 stay known issues on the backlog. Criterion 5 is the Pi 4
  `pi-bench` run `20261011-105151`, not a Pi 5 + Ollama pass. The Pi 5
  checklist remains the procedure for that backlog item. The Pi 4 product
  guide is still a launch recipe, not the record of the run.

Decision (2026-11-02):

- **The Pi 5 + Ollama smoke is done.** It closes WP0.10's last checkbox.
  The 2026-10-11 decision still holds for the tags: the smoke did not
  gate `v0.2.0-alpha`, `v0.2.0`, or `v0.3.0`, and the measured
  linux/arm64 log for `v0.2.0` remains the Pi 4 bench. B1, B2 and S20
  ship in `v0.3.2` ([#32](https://github.com/mrYush/hint/issues/32),
  [#41](https://github.com/mrYush/hint/issues/41)); B3, M1 and M2 stay
  backlog.

### WP0.11 — Tool schedule: groups and chains — **done**

**Branch:** `dev/wp0.11-tool-schedule`

The Agent — not the user, not a second planner round-trip — decides the
order of a turn's tool-call batch. Two composable nodes cover arbitrary
scenarios:

- **Group (`Par`)** — siblings start together; the loop waits for the
  whole group before continuing.
- **Chain (`Seq`)** — each child starts only after the previous child
  (itself a group, a chain, or a single call) has finished.

A schedule is a series-parallel tree of those nodes. Nesting is the point:
`Seq(Par(read_a, read_b), edit_file, Par(test, lint))` is one batch, not
four extra model turns. A missing or invalid schedule degrades to today's
WP0.4 chain (request order) so the loop never blocks on a planner.

Not on the `v0.2.0-alpha` critical path (WP0.1–WP0.7). Sequential execution
remains the Phase 0 acceptance default. Depends on WP0.5 (something to
schedule) and WP0.6 (gating must stay per-call and ordered).

- ✅ `Schedule` as a closed node tree (`Seq` / `Par` / `Call`) inside
      `internal/agent` — the loop walks it; `runTools` becomes the `Call`
      leaf (`schedule.go`: `node` sealed by an unexported marker method,
      `seq` / `par` / `call`; `tools.go`: a `batch` walks the tree)
- ✅ Agent-built schedule from the model's `ToolCall` list: consecutive
      `ClassRead` calls share a `Par`; `ClassWrite` / `ClassExecute` and
      unknown tools are steps of their own (never a gated call inside a
      `Par`). The path rule was dropped — see the decisions below
- ✅ Deterministic result order: within a `Par`, results append in the
      model's request order, not finish order — session replay (WP0.7) and
      WP0.6 prompts stay stable
- ✅ Existing three tool-failure shapes still apply: `IsError` / unknown /
      panic of one `Par` leaf does not cancel siblings already started;
      a machinery `error` cancels the group's `ctx` and aborts the turn
- ✅ Optional additive `ToolCall.After []string` (call IDs) so the model
      can tighten a dependency the heuristic cannot see; unknown IDs are
      ignored and the conservative schedule wins. No `WireVersion` bump
- ✅ Loop unit tests: a `Par` of two reads; a `Seq` of write-then-read;
      a nested `Seq(Par(...), Call)`; fallback to a plain chain; a gated
      call never enters a `Par` — plus a panic beside a sibling, a
      machinery error canceling the group, Ctrl-C with a group in flight,
      an `After` hint; `buildSchedule` has its own table test

Decisions (2026-09-07):

- **Grouping by action class, not by path.** The checklist asked for
  "reads with disjoint paths"; the implementation looks at `Class()`
  only. Two reads cannot conflict whatever they touch, and a read/write
  conflict is already ordered because a write is never in a `Par`: the
  batch `read a, read b, edit a, read a` becomes
  `Seq(Par(read a, read b), edit a, read a)` with no path knowledge at
  all. A path rule would have needed either argument sniffing by JSON key
  or a new interface no read tool implements, to forbid overlaps that
  are harmless. Revisit if a tool ever appears whose reads are unsafe to
  overlap with each other.
- **Read-class tools must be safe for concurrent use.** That is now part
  of the `agentapi.Tool` contract (doc comment; no wire change). Every
  built-in read tool is stateless or, for `todo`, already behind a
  mutex; an MCP-backed tool (Phase 2) will have to serialize inside its
  adapter if its transport cannot.
- **Fan-out is bounded and configurable in code, not yet in config.**
  `Limits.MaxParallelTools` (default 8) caps how many leaves of one
  `Par` run at once; `<= 1` is the WP0.4 chain, which the tests about
  "the call after the interrupted one" opt into. A flag or config key is
  a WP0.9-style addition for when someone needs it.
- **Events interleave; messages do not.** `tool_start` / `tool_end` for
  the leaves of a group arrive as they happen, so a client can show what
  is running; the tool result messages are appended — and the session
  recorded — in request order once the group joins. The Recorder never
  looked at tool events, so the session format is untouched.
- **Prompts inside a group are serialized anyway.** The Authorizer
  contract says it never asks about read-class calls and the schedule
  never groups gated classes, but a mutex around the prompt costs one
  line and turns a violated contract into a slow batch instead of two
  questions racing for one terminal.
- **Nobody sets `After` yet.** No provider dialect carries such a field;
  it exists on the wire for a Phase 1 client or a tool wrapper that
  knows a dependency, and the schedule honours it only in the direction
  that cannot reorder the model's request.

Decisions recorded now, because they constrain WP0.6's confirmation UI
and the `ToolCall` wire type:

- **Series-parallel tree, not a free DAG.** A group and a chain, nested,
  express the scenarios we want (fan-out reads, then a write, then a
  fan-out of checks) without a general topological scheduler, diamond
  joins, or a second model call that emits a graph. A full `depends_on`
  DAG is the more powerful alternative: it can say "C waits for A and B"
  without wrapping A+B in a `Par`. The cost is a real topo-sort, cycle
  detection, and a prompt/schema the model will get wrong; we would still
  need a conservative fallback. Start with the tree; promote to a DAG
  only if a real turn cannot be expressed as nested groups and chains.
- **The Agent builds the tree; the model does not have to.** Most
  providers have no schedule field, and asking the model to author a
  graph is a second source of invalid plans. The model's job stays
  "which tools, with which arguments". The loop's job is "what can
  overlap". `ToolCall.After` is an optional hint, not the source of
  truth: a missing hint must still produce a correct conservative
  schedule. The opposite (model-authored graph only) would make every
  provider dialect and every small local model a scheduler bug.
- **Gated calls stay a chain.** WP0.6 asks about one call at a time.
  Putting `ClassWrite` / `ClassExecute` in a `Par` would force either a
  parallel confirmation UI or starting work the user has not approved.
  Independent `ClassRead` calls are the only things that fan out. The
  alternative — collect every grant, then start the group — costs a
  more complex permission client for no MVP win: writes are rarely
  independent of each other.
- **Finish order is not append order.** A `Par` that appended results as
  they completed would make session JSONL and the next `Stream` history
  non-deterministic across runs of the same batch. Results are gathered,
  then appended in request order once the group joins. The cost is a
  few milliseconds of hold-back after the last sibling finishes; the
  win is a replayable history.

### WP0.12 — Instructions beyond the budget — **done**

**Branch:** `dev/wp0.12-split-rules`

WP0.8 reads `HINT.md` / `AGENTS.md` / `CLAUDE.md` under one 32 KiB budget
and cuts blindly when it runs out. That is the right floor — the preamble
is the one part of a request compaction never touches, so it must be
bounded — but the cut has three defects worth a package of their own:

1. **It is blind to structure.** A file is cut mid-sentence, and whatever
   sat below the cut (often the "never do this" section at the end) is
   gone without the model knowing what it missed.
2. **It drops the wrong files first.** The budget fills root→leaf, so
   when it is spent the *nearest* files — the ones "nearest wins" says
   matter most — are the ones skipped.
3. **The model cannot fetch the rest.** A parent directory's `HINT.md`
   sits outside `tool.Root`, so `read_file` refuses it; even the marker
   naming the file leads nowhere.

The package is an escalation ladder. Each rung is cheaper and more
faithful than the next, and a rung is taken only when the previous one
cannot make the instructions fit. Nothing here is required for `v0.2.0`;
the first three rungs are Phase 0 material once WP0.9 gives `Load` its
config knobs, the fourth needs a per-turn hook in the agent loop.

**Rung 0 — a budget the model can afford.** `32 KiB` is ~8k tokens: a
few percent of a 128k window, but the whole of an 8k local model's. The
budget becomes `min(DefaultInstructionBudget, fraction × context window)`
with the window taken from the provider profile (WP0.9 wires it), so a
small model is not handed a preamble it cannot read.

**Rung 1 — reserve before filling.** Every discovered file gets a
guaranteed minimum share (enough for its outline, rung 2); the remainder
is filled root→leaf as now. A nearer file is therefore never dropped
outright; at worst it appears as an outline.

**Rung 2 — outline instead of cut, and a tool to expand it
(progressive disclosure).** A Markdown file over its share is rendered as
its heading tree, each heading followed by its first sentence and an
anchor, closed by a line saying how to read the rest. Cutting still
happens, but at section boundaries and with the table of contents kept,
so the model knows what exists. Alongside it, a new read-only built-in,
`instructions` (name to settle), does two things: `{path, section}`
returns the full text of one section or file, and `{quote}` finds which
instruction file and line a rule came from (path:line). It reads only
the files WP0.8 discovered — never an arbitrary path — so it is not a
hole in the working-directory confinement, and it is `ClassRead`, so no
permission prompt. This is also the honest answer to "where does this
instruction come from?": the prompt already labels every block with its
absolute path, and the tool turns that label into text the model can
read even when the file is above the working directory.

**Rung 3 — summarize, opt-in, cached.** When even the outlines do not
fit, the user may allow `instructions.summarize: true`: each oversized
file is summarized once by the configured model, the summary cached
under `$XDG_CACHE_HOME/hint/instructions/<sha256 of content>.md` and
reused until the file changes, and rendered as
`<file path=… summary="true">` so the model knows it is reading a
paraphrase and can fetch the original through the rung-2 tool. Last on
the ladder because it rewrites the user's own words — a rule the
summarizer drops is invisible — and because it costs a model call per
changed file. Never on by default.

**Rung 4 — split at the source (the author's fix).** A project that
outgrows one file splits it: `HINT.md` stays a short index, and
`.hint/rules/*.md` (location is [Q8](../../PLAN.md#open-questions))
hold the detail. A rule file may carry front matter with `paths:` globs
(the Cursor `globs` convention); a file with globs is loaded only
once the agent touches a matching path in the turn, and until then is listed in the index by title. A rule file
without globs is loaded always, as part of the index's budget. Nested
`AGENTS.md` files are the directory-scoped special case of the same idea
and keep working unchanged. This rung is what keeps a large project's
instructions under budget for good; the first three make the failure
graceful while the project has not split yet.

Interplay with the rest of the plan: rung 3 is the only "compaction" the preamble ever gets — WP2.5's compaction v2 keeps ignoring it.
The rung-4 hook (react to the paths a turn touched) is the same hook the agent-chosen overview from WP0.8 needs, so they land together.
WP2.2 returns its code map as an on-demand tool result rather than adding it to the instruction preamble.
Its tool schema and bounded results still consume model context outside the rung-0 instruction allocation.
The agent accounts for the tool catalog on cold requests and adjusts for catalog changes after provider usage is available.
The paired 8k/32k measurements remain open. [Schema and context budget](../../internal/repomap/README.md#schema-and-context-budget-integration)

- ✅ Rung 0: budget scaled to the profile's context window
      (`WithInstructionBudget` stays the override) —
      `project.InstructionBudgetFor`, `WithContextWindow`;
      `config.InstructionSettings.BudgetExplicit` says when not to scale
- ✅ Rung 1: per-file minimum share, then root→leaf fill; test that a
      nearest file survives a spent budget as an outline
      (`TestFit_NearestFileSurvivesAsOutline`)
- ✅ Rung 2: Markdown outline renderer (heading tree + first sentence,
      cuts at section boundaries; the heading is the anchor);
      `instructions` built-in (`ClassRead`, reads only discovered files,
      `{}`, `{path}`, `{path, section}` and `{quote}` forms);
      `RenderInstructions` marks outlined files
- ✅ Rung 3: `instructions.summarize` config key (default off), content-
      hash cache under XDG cache, `summary="true"` attribute, a warning
      naming each summarized file
- ✅ Rung 4: `.hint/rules/*.md` discovery, `paths:` front matter, load
      on first touch via a turn observer in `internal/agent`, index lists
      the unloaded ones by title; golden test of the rendered preamble
      for a split project (`project.DiscoverRules`, `Rule`, `Activation`,
      `Context.Layout`, `RenderRuleIndex`; `agent.Preamble` +
      `WithPreamble`; `tool.Toucher` on read_file / write_file /
      edit_file; `cmd/hint.preamble`; `testdata/split_rules.golden`).
      Own branch, as decided 2026-09-07

Decisions (2026-09-07, rungs 0–3):

- **Rungs 0–3 in one package, rung 4 in the next.** The first four
  rungs are pure layout: they change what `project.Load` puts in the
  preamble and add one read-only tool. Rung 4 changes the agent loop
  (rules loaded when a turn touches a matching path) and has to decide
  how mid-turn text reaches the model; that fork is asked when the
  branch starts, not answered in passing here.
- **Q8 answered: `.hint/rules/*.md`, with `.cursor/rules` as a
  compatible source.** Our own files are plain Markdown with optional
  `paths:` front matter; a project that already keeps `.cursor/rules/`
  (`globs:` front matter, `.mdc` files) is read the same way, `globs:`
  mapped onto `paths:`, so a team does not maintain two trees. `.claude/`
  trees are not read: they carry no globs convention worth mapping.
- **The budget scales as a sixteenth of the window, four bytes a
  token.** 128k → the 32 KiB default; 8k → 2 KiB; never below 1 KiB so
  a heading list always fits. An explicit budget — file, variable or
  flag — is taken as given: the user who wrote `65536` meant it.
- **Reserve is the outline; the outline is heading plus first
  sentence.** A file's guaranteed share is the size of its outline (its
  first kilobyte when it has no headings). Under a shortfall the layout
  is greedy in document order: a section is shown in full while the
  upgrade still leaves every later section its entry, so the table of
  contents is never lost. The heading itself is the anchor the tool
  takes; a separate id would be one more thing for the model to copy
  wrong.
- **A file that cannot show one whole line is skipped.** The cut path
  (outlines overflow, no summarizer) used to leave four-byte fragments;
  it now warns and moves on.
- **Summaries: equal split, small files keep their words.** When even
  outlines overflow and summaries are allowed, a file that fits an equal
  share of the budget is left alone and only the rest are summarized
  into what remains — a short `HINT.md` next to a huge one is never
  paraphrased to make room. Cached by content hash under
  `$XDG_CACHE_HOME/hint/instructions/` (`~/.cache` otherwise), as a
  decorator over the `Summarizer` interface so the cache is tested
  without a model.
- **The tool's scope is the run's discovered list, not a directory.**
  `instructions` takes `project.Context.InstructionPaths`; a bare file
  name resolves when unique, a parent-relative one otherwise, and
  anything else is refused with the list of files it does know.

Decisions (2026-09-07, rung 4):

- **The system prompt is rebuilt before every request; nothing is
  injected into the conversation.** The loop gained one seam,
  `agent.Preamble`, asked before each request for the leading run of
  system messages. The loaded rule set is *derived* from the conversation
  — every tool call in the history is asked which files it named — so a
  continued session loads on its first request whatever the earlier run
  had loaded, compaction keeps the prefix verbatim as it always did, and
  the session format carries nothing new. The alternatives were a user-role
  message after the tool results (text the user never typed under their
  role, plus bookkeeping against repeats)
  and an addendum to the touching tool's result (the user's own rules
  demoted to untrusted tool output, against the WP0.8 decision).
- **Tools say what they touch; nothing sniffs their arguments.**
  `tool.Toucher` is the `Describer`-shaped optional interface: read_file,
  write_file and edit_file implement it, resolved through their root;
  list_dir, glob and grep do not (they look, they do not read a file a
  rule could be about), and neither does bash — its command is not
  parsed for paths. Sniffing `path` arguments or shell-splitting `command`
  brings false positives; the interface gives us a contract an
  MCP adapter (Phase 2) can honour rather than a key name it must guess.
- **A rule once loaded stays loaded for the run.** Deriving the set from
  the history would unload a rule when compaction summarized away the
  calls that loaded it; the `Activation` remembers. After a compaction
  and a resume in a new run, a rule must be touched again — recorded,
  not fixed: the summary is what the model has, and a rule it cannot see
  the trigger for is a fair price for a prefix that never grows stale.
- **Rules sit with their directory.** An unconditional rule is laid out
  right after its directory's HINT.md, and an activated one takes the
  same place, so "nearest wins" holds for rules as for files. A rule
  directory without an instruction file of its own follows the nearest
  outer one.
- **Front matter is for the loader; the prompt gets attributes.** The
  YAML header is stripped from what the model sees; a loaded rule's
  block carries `paths="..."`. Cursor's `globs: *.ts, *.tsx` — an alias
  to a YAML parser — is quoted before parsing; a header that still does
  not parse, or a pattern the glob package rejects, is a warning and the
  rule loads always (fail-open, as cline treats an invalid conditional).
- **The glob matcher moved to `internal/glob`.** It was private to the
  builtin tools; rules need it in `internal/project`, which the tools
  already import, so it became a package of its own rather than a copy.

Decisions recorded when the package was planned:

- **Cut, outline, summarize — in that order, and summarize never by
  default.** Each rung trades a little more fidelity for a little more
  room; the user's own words are the most valuable thing in the prompt,
  and a paraphrase of them must be a choice, not a surprise.
- **The `instructions` tool is scoped to discovered files, not to a
  directory.** Reading a parent's `HINT.md` from a subdirectory is
  legitimate; reading `../../.env` through the same tool is not. The
  tool takes paths from `project.Context.Instructions`, so the
  confinement is by construction, as `tool.Root` is for the file tools.
- **Splitting is a convention, not a format.** Rule files are plain
  Markdown with optional front matter; no schema, no `@import` language.
  An import syntax buys little over a directory
  of files and add a parser that can loop.

### WP0.14 — Install indexes for Debian and Windows

**Branch:** `dev/wp0.14-apt`

The Scoop follow-up landed separately in [PR #76](https://github.com/mrYush/hint/pull/76) from `dev/wp0.14-scoop`.

`v0.2.0` published GitHub Release archives and the Homebrew cask; `v0.3.0` added the apt repository.
This package adds the indexes still missing so the same final version is what `apt` and a Windows package manager install.
It does not reopen `v0.2.0` and it does not gate Phase 1 (`v0.3`): the two proceed in parallel.
Pre-releases stay off every index, as they already stay off the cask.

- ✅ macOS: Homebrew cask in `mrYush/homebrew-tap` (`brew install --cask mrYush/tap/hint`), shipped with `v0.2.0`.
      Later final tags keep updating it.
- ✅ macOS: the cask publish emits `postflight_steps` instead of the deprecated `postflight` block.
      Editing the generated `Casks/hint.rb` by hand does not survive the following release.
      `v0.3.1` published `Casks/hint.rb` `0.3.1` with `postflight_steps` from `hooks.post.install_steps`.
- ✅ macOS: the root formula `hint.rb` at `0.1.0` is removed from `mrYush/homebrew-tap`.
      `brew install` without `--cask` no longer selects that formula.
      Removed before the `v0.3.1` tag; the tap root has no `hint.rb`.
- ✅ Debian family: nFPM `.deb` packages for `linux/amd64` and `linux/arm64`, depending on `ripgrep`, attached to the GitHub Release by the same tag workflow (`nfpms` in `.goreleaser.yaml`; checked with a snapshot build, 2026-10-15).
- ✅ Debian family: an apt repository we operate.
      Suite `stable`, signed `Release`, index rebuilt from the current debs on each final tag.
      Implemented by `scripts/apt-repo.sh` and the last step of `release.yml`, served from the `gh-pages` branch at `https://mryush.github.io/hint`.
      Published by `v0.3.0` (2026-10-25); Pages enabled for `gh-pages` the same day.
      `apt install hint` with the README lines verified on clean `debian:bookworm` and `ubuntu:24.04` containers (amd64): signature accepted, `ripgrep` pulled in, `hint -v` reports `0.3.0`.
      `v0.3.1` installed the arm64 package on Ubuntu 24.04 arm64 (`hint -v` reported `0.3.1`). A Raspberry Pi install is not recorded.
      One suite covers Ubuntu, Debian, Mint, Pop!_OS and Raspberry Pi OS, because the binary is built with `CGO_ENABLED=0` and does not need a per-distro-release archive.
- ✅ The apt signing key is its own Actions secret, not `HOMEBREW_TAP_TOKEN`.
      The public half is what users add as the repository key.
      Workflow reads `APT_SIGNING_KEY` (+ optional `APT_SIGNING_PASSPHRASE`); both set 2026-10-22, used by the `v0.3.0` run.
- ✅ Windows: a Scoop bucket we operate, updated on the same final tag, so `scoop install hint` tracks the current version on amd64 and arm64.
      The bucket `mrYush/scoop-bucket` exists (2026-10-28) and `scoops` in `.goreleaser.yaml` pushes the manifest with `SCOOP_BUCKET_TOKEN`.
      `v0.3.1` published `hint.json` `0.3.1` for `64bit` and `arm64`.
- ✅ README installation section names the apt source and the Scoop bucket, and the Homebrew command is `mrYush/tap/hint`.
      The Scoop lines landed with the `scoops` config, ahead of the first manifest.

Decisions (2026-10-11):

- **One index we operate per OS family.**
  macOS already has the cask.
  Debian-family systems get an apt repository.
  Windows gets a Scoop bucket.
  Each final tag updates all three.
  Official catalogs — the Ubuntu archive, a Launchpad PPA, `microsoft/winget-pkgs`, homebrew-core — can be prepared in parallel and do not gate the tag.
  That is the same split as the Homebrew tap versus an upstream formula.
- **The apt host is a static repository we control**, regenerated from the current debs only.
  A hosted index (Gemfury, Cloudsmith) would skip that step and adds an account plus a push token; it is not the channel.
- **GitHub Pages from a `gh-pages` branch of this repository** (2026-10-15).
  The workflow's own `GITHUB_TOKEN` can push it, so no second token, unlike a separate repository such as the tap.
  Each final tag force-pushes one orphan commit, so old binaries do not pile up in git history; the ruleset covers only `main` and `develop`.
  The price is that the index lives under the code repository's URL and Pages' bandwidth limits, and a rebuild always replaces the previous version (apt users cannot pin an older one; the GitHub Release keeps older debs).
  Tooling is `apt-ftparchive` and `gpg`, which the Ubuntu runner already has; `aptly` or `reprepro` would keep a history we do not want.
- **Windows is a Scoop bucket, not a winget submission.**
  The bucket is a repository the release workflow pushes to, like the tap.
  `winget` ships with Windows, but its manifest is a reviewed pull request to Microsoft's repository, so it waits with the other official catalogs.

## Acceptance criteria

1. `hint -p "what files are in this project and what do they do"` — the agent
   calls `list_dir`/`read_file` itself and answers (no manual context assembly).
2. `hint "add --version flag handling to main.go"` — the agent shows a diff,
   asks for confirmation, applies the edit.
3. Internet off + a local fallback profile running → the same scenario works
   through the fallback without changing the command (Ollama on Pi 5 / desktop;
   `llama-server` on Pi 4 4 GB — see [`raspberry-pi-4-4gb.md`](../raspberry-pi-4-4gb.md)).
4. `hint -c` continues yesterday's dialogue with preserved context.
5. A binary built with `GOOS=linux GOARCH=arm64` runs on a Raspberry Pi.
   For `v0.2.0` this is the Pi 4 4 GB `pi-bench` run `20261011-105151`
   ([evidence](evidence/pi-4-20261011-105151/summary.md)). The Pi 5 + Ollama
   smoke of the same scenarios is done (2026-11-02).

Criteria 1–4 are the functional Phase 0 bar. Criterion 5 is the
`linux/arm64` hardware record. The Pi 5 smoke is done (2026-11-02) and
did not block `v0.2.0-alpha` or `v0.2.0` (2026-10-11).

## Suggested order

WP0.1 → WP0.2 → WP0.3 → WP0.4 → WP0.5 (all tools built; only read-only
ones wired) → WP0.6 (wires write/execute tools) → WP0.7 → WP0.8 →
WP0.9 (done) → WP0.10 (done) → WP0.11 (done) → WP0.12 (done) → tag
`v0.2.0-alpha` → tag `v0.2.0`.
WP0.14 (apt repository and Scoop bucket) did not gate `v0.3` (2026-10-11) and shipped in `v0.3.1`.
Audit fixes B1 and B2 and the UTF-8 truncation S20 ship in `v0.3.2`.
B3, M1 and M2 stay backlog (2026-10-11). The Pi 5 smoke is done (2026-11-02).
WP0.11 sat after WP0.6 (it needed per-call gating to exist) and WP0.12 sits
after WP0.9 (it needs the config knobs). Neither was required for
`v0.2.0-alpha`; both landed before the tag anyway (decision of 2026-09-07).
