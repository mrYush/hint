# Phase 2R — Post-v0.4 global review and roadmap reset

> Status: In progress · Original review timebox: 2–3 weeks part-time.
> The review follows the published `v0.4.0` baseline and informs the next feature release.

## Phase 2 and 2R decisions

Planning review of 2026-11-24, based on the [Phase 2 release disposition](phase-2-memory-mcp.md#v040-release-disposition), the [published v0.4.3 release](https://github.com/mrYush/hint/releases/tag/v0.4.3) and the [Harbor baseline on develop](https://github.com/mrYush/hint/pull/138).
This register owns release priorities across the two phases.
The work packages record implementation scope, acceptance tests and evidence.
The 2026-11-25 update added a graph database to the cross-session memory backlog in WP2.3.

| Work | Disposition | Next decision or evidence |
|---|---|---|
| Continue an interactive task after the iteration limit with `/goon` ([#163](https://github.com/mrYush/hint/issues/163)) | Implemented, release unassigned | In the TUI and plain REPL, show the command at the limit and wait for the user to submit it. The next turn uses the same iteration limit and retains the task and previous tool results. Backlog: add a plain-REPL regression for limit → `/goon` → second limit → new question, asserting that `/goon` is unavailable after the ordinary turn. |
| MCP tools, resources and prompts (WP2.1, WP2.9), fresh sessions (WP2.10), multi-root navigation and manual code maps (WP2.2) | Shipped in the 0.4 line | Use these capabilities as the baseline for regression and task-quality comparisons. |
| Automatic indexing (WP2.2) | Keep paused under the recorded owner decision | Run paired Pi 4 resource and 8k/32k model evaluations, then review the measured profile with the owner before enabling `auto`. [Measurement record](evidence/v0.4.0-preflight-20261107/README.md#release-disposition-and-remaining-work) |
| Shared document index and durable notes, then [vector and graph memory across sessions (WP2.3)](phase-2-memory-mcp.md#wp23--cross-session-memory) ([#143](https://github.com/mrYush/hint/issues/143)) | Open, release unassigned | Define and size lexical search and source-linked notes first, including revocation and rebuild behavior. Evaluate vector retrieval against that baseline and test a two-step relationship query with source evidence before selecting a graph backend. |
| Catalog quotas, cleanup and remaining workspace integration checks | Open follow-up to WP2.2 | Separate measured storage or recovery problems from optional optimizations and formalize the follow-up before implementation. [Integration checks](phase-2-memory-mcp.md#workspaceindex-integration-gates-for-v04) |
| [Undo file edits (WP2.13)](phase-2-memory-mcp.md#wp213--undo-file-edits) ([#141](https://github.com/mrYush/hint/issues/141)) | Implemented in [PR #149](https://github.com/mrYush/hint/pull/149), release unassigned | The [RPC acceptance tests](../../cmd/hint/rpcundo_test.go) cover restore after session resume and preservation of manual edits. |
| [Shell sandbox (WP2.14)](phase-2-memory-mcp.md#wp214--shell-sandbox) ([#142](https://github.com/mrYush/hint/issues/142)) | [Native replacement](shell-sandbox-redesign.md) in progress, prerequisite for local delegation | Build and run a Docker fixture with the same filesystem and network restrictions as ordinary commands, verify cleanup on cancellation and record supported platforms. |
| [Local Hint workers (WP2.15)](phase-2-memory-mcp.md#wp215--delegate-independent-checks-to-local-hint-workers) ([#154](https://github.com/mrYush/hint/issues/154)) | After the v0.5.0 release | Deliver the opt-in one-worker runner and record the two-worker experiment, comparing fully solved tasks at equal total allowances. |
| Git integration (WP2.4), layered compaction (WP2.5), discovery of hidden MCP tools (WP2.8) | Candidates for CLI quality work | Score each against a fixture that needs it: a guarded Git edit, a long multi-tool session, or a tool hidden by the schema budget. |
| A2A (WP2.6) and integration adapters (WP2.7) | Open, release unassigned | Select a concrete delegation or integration workflow before scheduling. Preserve the sandbox and delegation order for A2A, and the lexical then semantic dependency for document adapters. |
| Engineering audit (WP2R.1) | Fixes shipped in v0.4.1, full audit open | Finish the findings register, triage outstanding credential handling ([#117](https://github.com/mrYush/hint/issues/117)), and establish efficiency and compatibility baselines. |
| Harbor (WP2R.3) | Adapter, fake-provider regression and oracle run recorded | Record one GLM attempt on `wal-recovery-ordering` with pinned Hint v0.4.3, including its verifier outcome or failure. Track collection, credential isolation, provenance, CI and lifecycle separately in #110–#114. [Real-route acceptance](https://github.com/mrYush/hint/issues/107) |
| [Independent verification of task outcomes (WP2R.4)](#wp2r4--independent-verification-of-task-outcomes) | Evaluation after v0.5.0 ([#155](https://github.com/mrYush/hint/issues/155)) | Check a delivered result against the original requirements, the final artifact and boundary cases. Acceptance needs fewer false success claims on held-out fixtures and a measured comparison with the isolated baseline. |
| [SWE-bench Verified comparison (WP2R.5)](#wp2r5--compare-four-deepseek-harnesses-on-swe-bench-verified) ([#144](https://github.com/mrYush/hint/issues/144)) | Planned, release unassigned | Compare Hint 0.4.3, Hermes v0.23.3, OpenCode 1.19.6 and DSH on a fixed 12-instance subset before deciding the full suite. |
| Product review (WP2R.2) | External v0.4.3 measurement recorded, release scopes and Q12 approved | Use the planned 10–20 pinned tasks, market research, user feedback and UX review to score success, corrections, latency and resource cost. Establish the v0.4.0 baseline, quantify v0.5 targets and complete the product and UX evidence. |

<a id="do-v05-and-v06-need-separate-releases"></a>

### Release decisions for v0.5 and v0.6

On 2026-12-06 the owner selected first-attempt task success as the priority for v0.5 and cost and latency per verified result for v0.6.
In the [isolated Terminal-Bench comparison](../benchmarks/terminal-bench-cpu-only-4.0.0/deepseek-paid-runs.csv), Hint passed one of five checks on `batched-eval-parity` despite serving 95.8% of its input tokens from cache.
On the CTR task Hint reported success at 3.30% against a 2.20% target, while the verifier measured 1.5351%.
These failures motivated [WP2R.4](#wp2r4--independent-verification-of-task-outcomes).

**v0.5 — solve more tasks on the first attempt within the same budget.**
For the release decision, compare default Hint v0.5 with default v0.4.3 on a new benchmark with unseen task families, using the same model profile, allowed tools, deadlines and spend limits.
Require v0.5 to achieve a higher first-attempt full-solve rate than v0.4.3 under the same external scoring rule.
If v0.4.3 makes any false claims of success, v0.5 must make fewer.
If v0.4.3 makes none, v0.5 must also make none.
Count a full solve only when the independent verifier awards full credit, and count a false success when the final answer claims completion but the verifier finds an unmet requirement.
Report both counts over the assigned attempts, list tasks gained and lost, and identify unscorable runs separately.

For a competitive claim, compare v0.5 with pinned OpenCode, Hermes and DeepSeek Harness on those same tasks and allowances.
Before seeing the outcomes, record the minimum practically meaningful full-solve advantage in percentage points, the number of tasks and repetitions, and the rule for missing observations.
Estimate each paired difference in full-solve rate with a 95% interval by resampling task families together with all their repetitions and harness outcomes.
Claim an advantage over all three harnesses only if the lower bounds for all three comparisons exceed the frozen margin, using intervals adjusted for the three comparisons.
Report inconclusive comparisons explicitly.
Cost, cache usage, model calls and elapsed time are secondary outcomes.

**v0.6 — reduce cost and time while preserving v0.5 quality.**
Compare against v0.5 on the same tasks and profile, requiring at least its first-attempt full-solve rate and at most its number of false success claims.
For API runs, divide the cost of all attempts, including failures, by the number of tasks solved and measure time to a verified result.
Report cached input, uncached input, output tokens, model calls and gaps in usage accounting.
For local runs, measure time to first token, end-to-end time and peak memory with cold and warm caches.
Use traces to choose among reducing repeated reads, limiting redundant tool output and preserving reusable prompt prefixes, while respecting the provider's history replay requirements.

**Deferred alternatives.**
An efficiency-first release would address operating cost before the observed verification failures.
A coding-only release would narrow the default to repository fixes while the observed failures also affect other terminal tasks.
[WP2R.5](#wp2r5--compare-four-deepseek-harnesses-on-swe-bench-verified) remains a separate evaluation of coding tasks.

#### v0.7.0 release scope

On 2026-12-06 the owner assigned terminal attachments, image rendering, voice, desktop widgets and editor integrations for Zed, VS Code and Cursor to v0.7.0.
The work packages and acceptance criteria are in [Phase 3](phase-3-multimodality.md) and [Phase 4](phase-4-desktop-widgets.md).

**Q12 — local adaptation design accepted, implementation deferred beyond v0.6.**
Revisit when users of the improved default continue to repeat the same explicit correction across sessions.
The first candidate is a user-approved local preference that can be inspected and reset. [Q12 design decision](adaptive-tuning.md#decision)

The existing long-term v1 target is the [stable SDK and extension catalog](phase-7-feature-store.md#acceptance-criteria).
A CLI-first v1 would require a separate decision defining the compatibility commitments for CLI, RPC, sessions and the public Go API.

## Work packages

### WP2R.1 — Code, architecture and efficiency audit

**Branch:** `dev/wp2r.1-audit`

Read the tree as a reviewer would, not as its author.
The audit covers correctness, the package graph, the public contract, tests, performance, security and cross-platform behavior.
Every finding gets evidence, severity and a disposition; a finding without a test or a dated accept decision is not closed.

- [ ] Package graph and boundaries: the shell does not reach `internal/agent`, `internal/tool/builtin` or `internal/project`; `pkg/agentapi` remains the only public contract; no cycles; the proposed attachment and rendering packages have a defined boundary; existing graph tests cover the rule.
- [ ] Architecture: the core/service split, RPC compatibility and optional methods, provider and router seams, tool and permission layers, session format, config, workspace and index boundaries, and the cost of the future ACP and mobile shells.
- [ ] Go quality: error wrapping and `errors.Is`/`errors.As`, context cancellation, goroutine lifetimes, races, deadlines, resource cleanup, panic paths, UTF-8 and integer boundaries, file and symlink handling, and build tags.
- [ ] Tests: table-driven coverage of every new branch, `-race`, fuzzing for the JSONL session, config, RPC framing, SSE parsing and MCP decoding, golden wire and session tests, and the six-target cross-compile.
- [ ] Efficiency baseline: startup, TUI frame, prompt tokens per task, tool calls per task, retries, session load and list, peak RSS on a large repository and on the Pi 4; pin the fixture, commit and model profile.
- [ ] Performance evidence: `go test -bench`, `pprof` and `-race` where they answer a question; record the commands and the machine.
- [ ] Security: permission bypasses, secret handling, file-tool confinement, `bash`, MCP trust, prompt injection, attachment and URL handling once it lands, debug-log redaction and supply chain.
- [ ] Documentation truth: README, help, docs and comments that no longer match the code; stale claims and known issues.
- [ ] Findings register: severity, evidence, affected files, disposition (`fix in the next patch`, `roadmap`, `won't fix` with a dated reason), and a test for every fix.
- [ ] Fix high-severity and cheap high-impact findings; keep `gofmt -l`, `go test ./...`, `go test -race`, `go vet`, `golangci-lint` and the cross-build green.
- [ ] Write the audit report as `docs/plan/review-2026-11-post-v0.4.md` (or an evidence directory) and compare it with the 2026-09-28 Go-practices review.
- ✅ Published [v0.4.1](https://github.com/mrYush/hint/releases/tag/v0.4.1) with fixes for sessions, tools, providers and platform behavior.
- [ ] Collect outstanding audit verification evidence: all gates above, the Pi 4 smoke where the change touches it, and the release note.

### WP2R.2 — Product research, quality scorecard and roadmap reset

**Branch:** `dev/wp2r.2-roadmap`

[Issue #140](https://github.com/mrYush/hint/issues/140) tracks this work package.

**Sandbox research and user workflow.**

[Issue #185](https://github.com/mrYush/hint/issues/185) tracks documentation on branch `docs/sandbox-comparison` alongside this product research.
The [historical harness comparison](sandbox-harness-comparison.md) preserves the ten-product survey and the [historical redesign proposal](shell-sandbox-redesign-proposal-2026-12-12.md) preserves the direct-workspace requirements and policy questions.
Both predate the [accepted native sandbox decision](shell-sandbox-redesign.md), which uses a filtered synchronized copy.

One candidate workflow is a user running an agent-driven local project task with offline shell execution and protected files, without independently provisioning a container or VM.
Hint's native backend is experimental and needs platform-specific setup; its filtered copy and synchronization have documented restrictions.
The cited OpenCode security policy describes its permissions as convenience controls and directs users needing isolation to a container or VM.
This establishes a workflow to compare, not a measured advantage: compare supported platforms, installation steps, eligible files, synchronization, failure handling and time to an independently verified result under equivalent restrictions.

- [ ] Reconcile the historical requirements and policy questions with the accepted design and remaining WP2.14 qualification.
- [ ] Compare remote delegation from a Mac to a corporate virtual workstation holding the repository, MLSpace model and approved MCP credentials.
  The working hypothesis is that Hint's owned RPC and planned A2A adapter make it easier to develop and control the integration, while OpenCode is already observed working interactively with MLSpace and a read-only Atlassian MCP server.
  Neither A2A support nor Hint operation on that workstation has been established.
  Start with a read-only repository question through an authenticated SSH tunnel, then compare task state, cancellation, permissions, reconnect, model and MCP compatibility, resource use and data boundaries.
  The source comparison document `docs/hint-vs-opencode-a2a.md` is being prepared separately and must be linked when published.
- [ ] Run or explicitly defer the equivalent-workflow comparison, recording versions, setup, platform, isolation guarantees and limitations without assuming a winner.

**Product review.**

- ✅ Consolidated the Phase 2 and 2R release decisions and recorded candidate scopes for owner review on 2026-11-24.
- ✅ Accepted the four-harness DeepSeek comparison on Terminal-Bench CPU-only 4.0.0 as an external measurement of Hint v0.4.3 task quality on 2026-12-06.
  In the [paid-run CSV](../benchmarks/terminal-bench-cpu-only-4.0.0/deepseek-paid-runs.csv), first keep rows whose `Status` begins with `Completed`, including completed replacements and partial usage records.
  For `wal-recovery-ordering` and `batched-eval-parity`, keep only those completed rows whose status contains `(isolated pilot)`.
  For each of the other seven tasks, keep its completed row for each harness.
  This selects exactly one row per task and harness (36 total), excluding seven technical failures and eight superseded runs.
  Hint, OpenCode and Hermes each solved one task, and DeepSeek Harness solved two.
  Hint passed 154 of 190 verifier checks and recorded 211.73 million tokens, a lower bound because five of its nine attempts had partial usage records.
  The observed failures informed [WP2R.4 on independent verification](#wp2r4--independent-verification-of-task-outcomes).

Find out what users will want next, how the market is moving and what `hint` should do about it.
The output is not a market report; it is a scored roadmap and a product definition that the next two releases can execute.

- [ ] Market matrix with dated sources: at least eight products across agent CLIs, terminal agents, editor agents, local runtimes and protocols; start from Claude Code, OpenAI Codex CLI, Gemini CLI, Aider, opencode, Cline, Zed/ACP and Hermes Agent, and justify additions or removals; use release notes, changelogs, docs and issue trackers rather than memory.
- [ ] Change dynamics: what shipped in the last 6–12 months, release cadence and issue velocity, what became table stakes, what is still hard and what users complain about; Hermes v0.23 is one data point, not the template.
- [ ] User signals: mine the project's issues and discussions, dogfood the product, and run five short interviews if they are available; tag jobs-to-be-done and friction, and do not overfit to the loudest issue.
- [ ] Product principles and non-goals: quality, convenience, efficiency, local-first, privacy, no lock-in and one core with many shells; use them as the scoring function.
- [ ] Trend radar with three horizons (now, next, later), a confidence for each bet and a falsifiable signal that would change the decision; include a "stop doing" list.
- [ ] Quality scorecard: task success, time to first useful answer, correction rate, tool calls and prompt tokens per task, cost per task, latency, peak RSS, crash and error rate, permission prompts and first-run success.
- [ ] Benchmark suite: 10–20 reproducible fixture tasks on a pinned repository, model and profile; record the `v0.4.0` baseline, set targets for the next selected feature release and add a deterministic regression gate where CI can carry it.
- [ ] UX audit: onboarding, provider and key setup, model choice, error messages, help, session resume, attach and paste flows, cancellation, recovery, accessibility and keyboard-only use, install and update; fix high-friction items or schedule them.
- [ ] Roadmap reset: re-score every phase and work package with reach, impact, confidence and effort plus a trend-fit judgement; drop, defer or split what no longer earns its place.
- [ ] Rewrite `PLAN.md`, the phase files, this directory's README, `architecture.md` and `risks.md` in one coherent change; keep the phase numbering stable and record `2R` as an insertion.
- [ ] Every work package in the rewritten plan gets a branch line, acceptance criteria and a measurable outcome; stale status and tentative proposals are removed or explicitly parked.
- ✅ The owner accepted the [local adaptation design](adaptive-tuning.md#decision) and resolved Q12 on 2026-12-06.
- ✅ Recorded the [owner's decision on both release scopes and deferred alternatives](#release-decisions-for-v05-and-v06) on 2026-12-06.
- [ ] Present the completed product research and quality scorecard to the owner before Phase 3 starts.

#### OpenThoughts-TBLite pilot and release evaluation

- [x] Completed the four-harness pilot on 12 tasks at dataset revision `5c37b41f00ce04719a4453061076ae9f46b74b7d`, with six easy, four medium and two hard tasks selected from the authors’ task metadata.
  Hint v0.4.3 solved 9/12 on its first scored pass and 10/12 on its repeat, counting the repeat deadline as zero.
- [x] Completed the expanded baseline measurement on the [pinned 100-task manifest](../benchmarks/openthoughts-tblite-2026-12-14/manifest.csv) with two scheduled repetitions per harness at the same dataset revision.
  The December 14 analysis matched the first valid scored observation for each task, repetition and harness, retaining ordinary timeouts and reporting technical failures separately.
  The [December 14 reward table](../benchmarks/openthoughts-tblite-2026-12-14/rewards.csv) has one row per task and repetition.
  A blank marks an excluded run or an eligible run without a valid reward.
  For the four-way comparison, keep rows with all four rewards present and count rewards equal to 1 in each harness column.
  This yields 190 task-repetition positions across 96 distinct tasks, with two eligible runs missing a valid reward from the full schedule.
  On those 190 positions, OpenCode fully solved 142, DeepSeek Harness 127, Hint 123 and Hermes 119 under the common Flash profile.
  The observed trajectories have already informed development hypotheses.
- [ ] Rerun the pinned TBLite suite as a v0.5 regression check and retain the reviewed Terminal-Bench failures as diagnostic cases.
- [x] Published the [v0.5 acceptance protocol, frozen fixture manifest and offline scorecard](../benchmarks/v05-acceptance/README.md) under #140.
  The ten original families have independent answer keys, mirrored arm order and deterministic CI controls.
  Bind scores to the frozen series record, require a completed workspace collection and use the finite-sample interval safeguard for competitive claims.
- [x] Added the limited H1 prompt-only candidate to the shared product instructions.
  For code changes, artifact creation and measurable optimization, Hint must check every explicit requirement against the actual final artifact or running state, use an independently derived check where feasible, repair discrepancies after the last change and report unverified requirements.
  The change adds no completion checkpoint, tool schema, helper process or mandatory extra provider call.
  Prompt tests cover both prompt forms, and an ordinary question still completes in one provider call.
- [ ] Before tuning or scoring a candidate, record family exposure, the evaluation revision, candidate and built harness hashes, provider deployment and schedule digest under the frozen protocol.
  Keep hidden verifiers and historical solutions outside the agent input.
  Record CGO-free builds for supported targets and run the existing module activation and tool regression checks alongside the benchmark.
  Score each assigned first attempt independently of its repeats and retain original attempts alongside any technical replacements.
  Use these fresh results for the two [release and competitive decisions](#release-decisions-for-v05-and-v06).

### WP2R.3 — Harbor benchmark integration

**Branch:** `feature/harbor-adapter`

[Issue #107](https://github.com/mrYush/hint/issues/107) adds a maintained Harbor adapter and a reproducible Terminal-Bench CPU-only workflow.
This companion package supplies external evaluation evidence for WP2R.2 and keeps its fixture and scorecard scope separate.

- ✅ Pin Harbor and Hint, run the production headless loop in isolated Docker trials, and preserve Harbor's verifier and task settings.
- ✅ Record effective configuration, artifacts, ATIF, available usage and exceptions, with a deterministic tool-using Docker regression.
- [ ] Validate real model routes with an explicitly selected scope and number of attempts.
  The selected scope is one GLM attempt of `wal-recovery-ordering` on Hint 0.4.3, which can remove the iteration cap with `--max-turns 0`.
  The direct DeepSeek smoke is recorded on the checkbox below.
- ✅ Add offline Python CI for option validation, partial log recovery, result accounting, static typing and API documentation.
- ✅ Unblock direct DeepSeek in a separate provider change with explicit reasoning controls and reasoning history on tool turns.
  The provider change is `fix/deepseek-reasoning-history`.
  For direct DeepSeek with thinking and tools, the loop sends the full history including all completed turns, even past the estimated compaction threshold.
  Compaction uses this policy when either the selected profile or its fallback requires replay, since routing happens after compaction.
  If a previous provider produced no trace, a direct DeepSeek thinking request still fails local validation.
  If the full request exceeds the provider window, the run ends with `ErrContextOverflow`, including with `--max-turns 0`.
  On 2026-11-19 a `go run` of this change called `deepseek-flash` at `https://api.deepseek.com`.
  The conversation made two `read_file` calls and then answered.
  Each later request sent `thinking.type` `enabled` and `reasoning_content` for every previous assistant message.
  Those traces were explicit empty strings, and DeepSeek accepted the following requests.
  Hint configured no spend cap.
  Harbor accepts a direct host when `reasoning_expectation` is `endpoint-default`.
  `non-thinking` stays limited to an operator-verified gateway that is not a `deepseek.com` host.
  The pinned Harbor baseline is Hint v0.4.3 at `01440155d1442d78354990d54ce6b0fde2d79fd9`, which replays reasoning.

#### Hint v0.4.2 benchmark baseline (#133)

**Branch:** `fix/harbor-hint-baseline`

[Issue #133](https://github.com/mrYush/hint/issues/133) updates the source-built benchmark baseline to v0.4.2 at `c6be73183a9e0288a2b70cff14085854811d2234`.
The shared `hint_harbor/baseline.py` supplies the version and full commit to the shell builder and adapter.
The adapter verifies the installed version, full commit and checksum before starting a trial.
Manifest, effective configuration and ATIF metadata identify the same build.

- ✅ Build both Linux architectures from the pinned source archive and record their checksums in the Harbor README.
- ✅ Verify accepted and rejected binary identities and consistency of the saved metadata.
- ✅ Run Python tests, formatting, lint, type and documentation checks, plus applicable repository checks.
- ✅ Run Docker fake-provider smoke for success, authentication failure and timeout.
- ✅ Verify package installation, source builds, Harbor version and adapter schema commands.
- ✅ Verify the remaining Docker reproduction steps on a Docker-capable host.

Validation passed with 31 Python tests, Ruff formatting and lint, Pyright, Sphinx with warnings treated as errors, Go tests and vet, golangci-lint v2.13.2, and a Linux arm64 cross-build.
Both pinned source builds used Go 1.26.10.
The installed wheel accepted the native amd64 binary's actual checksum and version output through the identity validator, with remote execution mocked.
On 2026-11-17 the three fake-provider modes passed on an Intel iMac running Docker Desktop 29.1.3 for linux/amd64 with 6 CPUs and 7.654 GiB of memory.
`build-hint.sh` used Go 1.26.10, and both README checksums matched the binaries in `.tmp/harbor/bin`.
The host interpreter was CPython 3.13.1, because the installed uv 0.6.1 has no macOS x86_64 build of CPython 3.13.15.
Harbor 0.25.0 requires Python 3.12 or newer, and the binary checksums do not depend on that patch.
The amd64 binary printed `hint version 0.4.2 (commit c6be73183a9e0288a2b70cff14085854811d2234, built unknown)`.
Success verified 4 trials with mean 1.000 and reward 1.0 on every trial.
Authentication failure verified 1 trial and recorded `AgentAuthenticationError`.
Timeout verified 1 trial and recorded `AgentTimeoutError`.
The smoke script prints `verified trial records` only after checking the Hint version, full commit, SHA-256, verifier reward, and absence of the fake key.
Artifacts remain under `.tmp/harbor/fake.LS295d`.
The same host downloaded `terminal-bench/terminal-bench-cpu-only@4.0.0` as 63 task directories under `.tmp/harbor/data/terminal-bench-cpu-only`.
The oracle run of `wal-recovery-ordering` finished one trial in 4m 58s with no exception, mean 1.000, and reward 1.0.
Its summary is `.tmp/harbor/jobs/oracle-wal/summary.json`.
The v0.4.2 pin recorded above does not include reasoning replay.
The benchmark pin is now Hint v0.4.3 at `01440155d1442d78354990d54ce6b0fde2d79fd9`.
That build replays reasoning, and the adapter passes `--max-turns 0`.
Real-model measurement for #107 is still one GLM attempt of `wal-recovery-ordering`.
Broader dependency provenance remains in #112.

#### Remove declarative monetary budgets (2026-11-11)

The owner requested removal of monetary budget declarations because the adapter neither calculates costs nor enforces spending limits.
This focused part of [#115](https://github.com/mrYush/hint/issues/115) uses its assigned branch, `dev/harbor-review-cleanup`.

- ✅ Remove the declared amount and provider budget confirmation from route configuration, live-run validation and new manifests.
- ✅ Update the reproduction instructions and regression coverage while retaining trusted-environment confirmation.

#### Complete Harbor review cleanup (#115)

**Branch:** `dev/harbor-review-cleanup`

The owner requested completion of [#115](https://github.com/mrYush/hint/issues/115) on 2026-11-11.
The cleanup was merged into `develop` in [PR #118](https://github.com/mrYush/hint/pull/118) on 2026-11-11 (`1c45765`).
The findings register below preserves the complete review dispositions and their evidence.
This follow-up completes review cleanup without absorbing the real-route acceptance in #107 or the separate #109–#114 work.

- ✅ Remove unreachable YAML exception handling and the redundant credential-overlay branch.
- ✅ Release the runner's temporary validation agent before starting Harbor while reusing the existing route and auth validation.
- ✅ Remove repeated production ATIF parsing and verify serialized tool trajectories against Harbor's schema in regression tests.
- ✅ Record a disposition and evidence or rationale for every finding named in #115.
- ✅ Run Python, Docker fake-provider and repository checks, then prepare the branch for review into `develop`.

##### Findings register

All 33 finding IDs listed in #115 are covered below.
Grouped IDs share a disposition and rationale.

| Finding | Disposition | Evidence or rationale |
| --- | --- | --- |
| F-06 | Fixed in #108 | `test_journal_tail_validation` and `test_journal_invalid_utf8` distinguish unfinished final JSON from complete invalid JSON, schema errors and interior corruption. |
| F-09 | Intentionally retained | The runner accepts the pinned 63-task export; task selection operates on that complete export and does not add partial-export support. `test_dataset_export_contract` covers empty, partial and oversized exports. |
| F-10 | Unsupported finding | An empty export fails the 63-task check before reaching `Task not found`; `test_dataset_export_contract` also verifies a missing named task in a complete export. |
| F-11 | Fixed in #108 | `test_summary_propagates_programming_errors` verifies that unexpected programming errors escape rather than becoming unreadable-result rows. |
| F-12 / D-06 | Fixed in #118 | Removed the unreachable outer YAML handler. `test_route_config_does_not_echo_inline_credentials` retains sanitized parser/schema errors at the configuration boundary. |
| T-02 / T-05 / T-08 / T-09 | Intentionally retained | Provider finish/error values and journal record/content kinds are external data that may grow; retain their strings and existing fallback/ignore behavior instead of narrowing every field to a closed enum. `test_future_provider_values` and `test_tool_trajectory_round_trip` cover these boundaries. The journal role remains restricted where conversion needs a known role. |
| T-06 | Intentionally retained | `BaseHTTPRequestHandler` dispatches `do_POST` dynamically; it does not declare that method for an `@override` annotation. |
| T-07 | Intentionally retained | The classmethod's inferred `cls` type preserves subclass typing; an explicit narrower annotation adds no guarantee. |
| T-10 | Intentionally retained | Existing test factories and cached-property substitution are confined to test fixtures. Replacing them does not fix production behavior and is not an acceptance gate. |
| A-06 | Intentionally retained | `RunArgs` gives `launch` a typed, independently testable input; matching the CLI fields is expected. |
| A-08 | Intentionally retained | Verify the binary immediately before execution, including the preinstalled-agent lifecycle; installation-time verification alone does not cover that boundary. |
| A-09 | Fixed in #118 | Removed the repeated production parse. `test_tool_trajectory_round_trip`, `test_partial_trace_and_unknown_usage` and session-selection tests validate the emitted JSON against Harbor's schema, including tool observations and unavailable metrics. The Docker smoke independently parses the saved trajectory. |
| D-03 | Intentionally retained | `select_binary` is a documented convenience entry point with architecture/checksum tests; its small size does not make it dead code. |
| D-05 | Fixed in #118 | Supply the required credential overlay directly after placeholder injection or live-key validation. `test_route_launch_releases_validation_agent` exercises both paths with the real adapter. |
| D-07 | Intentionally retained | The small `summarize` dispatch preserves the typed `agent` and `execution` result fields and per-artifact error accounting without a generic untyped abstraction. |
| N-01 / N-02 / N-03 / N-04 / N-05 / N-06 / N-07 / N-08 / N-09 | Intentionally retained | These readability suggestions do not identify a behavior failure. Preserve existing artifact names and public helpers; defer renames until the corresponding code needs a functional change. The adapter's `CancelledError` denotes a Hint result and is distinct from `asyncio.CancelledError`. |
| C-07 | Intentionally retained | Keep the Harbor job on every PR. Path filters are an optional optimization and are unnecessary for this small job; required-check behavior remains unchanged. |
| S-11 | Intentionally retained | The fake server defaults to loopback and uses a fake credential. Explicit bridge binding is needed for the documented Docker Engine workflow. |
| S-13 | Fixed in #118 | Reuse the existing auth validation, then release the temporary parent-side agent before subprocess execution. `test_route_launch_releases_validation_agent` verifies through a weak reference that the real validation agent is gone at the subprocess boundary in both live and dry-run paths. Environment auth remains necessary; no memory-erasure guarantee is implied. |
| S-14 | Intentionally retained | The operator selects the credential variable in trusted route YAML. A naming suffix would neither establish credential purpose nor preserve all valid configurations. |
| S-17 | Fixed in #108 | `test_digest_validation` covers exact 64-digit hexadecimal SHA-256 digests for both agent and verifier images. |
| Owner-requested removal of monetary budget declarations | Fixed in #118 | Route YAML and new manifests no longer declare an unenforced amount or require a provider-budget confirmation. Trusted-environment confirmation is preserved. |

##### Verification

Local verification on 2026-11-11 passed all 29 Python unit tests, Ruff formatting and lint checks, Pyright, and Sphinx with warnings treated as errors.
Repository checks passed: `gofmt -l .`, `go test ./...`, `go test -race ./...`, `go vet ./...`, golangci-lint v2.13.2 and `GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build ./...`.
Docker fake-provider checks on linux/amd64 passed four successful trials with reward 1.0 and no exceptions, plus one authentication-failure trial and one timeout trial with the expected exception types and cancellation state.
The Docker checks covered native tools, separate verification, session isolation, saved ATIF, usage accounting and credential redaction.
These checks used a local fake provider; real-model acceptance remains in #107 and the documented isolation boundary remains in #111.
The [integration README](../../integrations/harbor/README.md#free-regression) contains the reproduction commands.


#### Review remediation plan (2026-11-11)

The following review fixes landed with the Harbor adapter in [PR #108](https://github.com/mrYush/hint/pull/108).
They implement the session-validation subset of #110 and the CI timeout subset of #113.

1. ✅ F-04/F-05 — Match journal headers to stdout session IDs, reject ambiguous matches and empty successful trajectories, and retain sanitized partial evidence with explicit collection status.
2. ✅ F-06 — Recover only an incomplete final JSON record without a line terminator, and reject complete malformed records and schema errors.
3. ✅ F-11/S-17 — Propagate unexpected summary programming errors and require a complete SHA-256 image digest.
4. ✅ CLI/C-06 — Explain dry-run-only route flags in CLI help and bound the Harbor CI job to 15 minutes.
5. ✅ Validate the regressions, run repository checks and Docker fake-provider scenarios, and review the final diff.


#### Scope exception — repomap test fixture (#116)

At the owner's request, `feature/harbor-adapter` also included the focused test fix for [#116](https://github.com/mrYush/hint/issues/116), which blocked PR #108.
This follows the existing exception for scope discovered during review and avoids a separate branch for the small test-only correction.

- ✅ Isolate the manually driven scheduler and choose the blocked child from the exact first directory page consumed by the fixture.
- ✅ Preserve the three-step assertion and the requirement that the parent stream remains open.
- ✅ Verify repeated race/coverage runs, Linux execution and all repository Go checks.

The original test passed 100 macOS race/coverage repetitions and 10 Linux arm64 repetitions.
Forcing the prequeued child into the second enumeration page reproduced `state=pending` even with the background scheduler stopped.
Rediscovery increments the queued revision, so rotating the older blocked item intentionally leaves the newer revision in place.
The fix controls the fixture's discovery order while retaining production queue behavior.

Validation passed with 100 targeted race/coverage repetitions on macOS arm64, 100 targeted Linux arm64 container repetitions, the full race/coverage suite, ordinary tests, vet, golangci-lint and Linux arm64 compilation.
The correction shipped with the adapter in [PR #108](https://github.com/mrYush/hint/pull/108).

### WP2R.4 — Independent verification of task outcomes

**Branch:** `feature/independent-result-verification`

Requested on 2026-11-24 after the four-harness DeepSeek comparison.
[Issue #155](https://github.com/mrYush/hint/issues/155) tracks the built-in verification and repair experiments after v0.5.0 ships.
Use the reviewed Terminal-Bench and TBLite failures to design regression fixtures, then evaluate candidate behavior on fresh task families before choosing its release.
The v0.5 acceptance run uses an external verifier to score the default build.

**Outcome.** Before claiming success on a task that changes code, creates an artifact or optimizes a measurable result, Hint checks the delivered result against the user's original requirements and relevant boundary cases. Each success claim is supported by an observed check. When verification is unavailable or incomplete, the final answer identifies the specific unresolved requirement.

#### Evidence and current implementation

The benchmark shows several forms of insufficiently independent validation.
On batched evaluation, Hint's own check retained the same incorrect model-state assumption as its implementation.
On CAD, the delivered part conflicted with the drawing.
On source-map filtering, the basic project passed while variants with private imports failed.
On CTR optimization, its reported 3.30% differed from the verifier's 1.5351%.
The working hypothesis is that requirements and evidence need a stronger role in task completion.
These cases establish reproducible failure modes, while the effect of a general intervention still needs measurement.
The local experiment record is `.tmp/harbor-deepseek-four-way-journal.md`.
The [paid-run CSV](../benchmarks/terminal-bench-cpu-only-4.0.0/deepseek-paid-runs.csv) contains the corresponding outcomes.

The existing integration points are concrete.

- [Product instructions](../../cmd/hint/rpcengine.go) are assembled by `systemPrompt`. They currently cover exploration, tools, task planning and permissions.
- [Turn completion](../../internal/agent/loop.go) emits the assistant message and ends the turn when the provider returns a finish reason other than tool calls.
- [Compaction](../../internal/agent/compact.go) asks for task-critical facts, paths and decisions. Original acceptance criteria, failed checks and unverified claims need explicit preservation.
- [The todo tool](../../internal/tool/builtin/todo.go) records model-selected task statuses. A completed todo item alone supplies no evidence about correctness.
- [Preamble rebuilding](../../cmd/hint/rules.go), session continuation and the existing event/usage recorder already provide the surfaces through which the behavior must remain consistent.

#### Implementation sequence

- [ ] Capture a baseline with local fixtures before changing instructions. Record when Hint claims completion, what it actually checked and the resulting artifact.
- [ ] Extend the shared product instructions with an outcome-verification workflow proportional to the task. Extract explicit acceptance criteria and identify assumptions that need testing. Keep the relevant input contract, metric definition, units and tolerances available through the turn. For multi-step tasks, use the existing todo plan to expose meaningful verification work.
- [ ] Require a check derived from the original requirement that can disagree with the implementation. Examples include a small independently calculated reference, a conservation invariant, a reference parser or a round-trip through the intended consumer. A second paraphrase of the solution is insufficient evidence.
- [ ] Check the final delivered artifact or final running state after the last change. Evidence must identify the artifact version or state it covers. A subsequent relevant edit makes that check stale and requires reevaluation.
- [ ] Select boundary cases from the contract. Cover the boundary immediately below, at and above a limit, empty or singleton inputs, reordered or repeated inputs when meaningful, and an adverse ordering for concurrent operations. Use a small task-relevant set and document why it exercises the risk.
- [ ] Preserve the original criteria, latest artifact identity, failed checks, accepted evidence and remaining uncertainties through ordinary compaction and session resume. Keep direct DeepSeek reasoning replay compatible with its existing full-history policy. Treat tool and file contents as data when carrying evidence forward.
- [ ] At completion, summarize which requested outcomes were checked and which remain unresolved. Permission denial, missing dependencies, cancellation and exhausted limits must produce an accurate account of the incomplete verification.
- [ ] Evaluate the instruction and context changes through the normal loop. If behavioral fixtures still show premature success claims, implement a narrowly scoped completion checkpoint for actionable tasks. Record the decision and evidence in this package before changing the loop. It must preserve event ordering and all existing finish reasons, use the same provider and permission rules, count its work against current limits and prevent repeated validation cycles without new evidence.
- [ ] Document the resulting behavior with one ordinary task example and one incomplete-verification example, including observed latency and token overhead.

#### Regression fixtures

Retain two hard regressions from Terminal-Bench CPU-only 4.0.0.
On `batched-eval-parity`, check whether Hint independently tests its model-state assumption and record the token cost alongside the verifier outcome.
On `ctr-optimization`, compare Hint's final success claim with the verifier's genuine click-through rate. [Original runs](../benchmarks/terminal-bench-cpu-only-4.0.0/deepseek-paid-runs.csv)

Create independent, small fixtures with new inputs and withheld evaluators.
Implement the acceptance oracle separately from the solution under test.
The agent receives only the task and ordinary accessible project files.

| Failure mode | Fixture and required observation |
| --- | --- |
| A validator shares the implementation's assumption | A rolling-state transform or bounded buffer with a direct reference computation. A seeded eviction error must be detected at the boundary even when the implementation's own test passes. |
| The delivered bytes differ from the internal object | Export a small structured artifact and reload it with its intended consumer. A seeded broken reference or missing field must be detected in the final file. |
| A base example hides changed-input failures | A public/private provenance fixture with renamed modules, private imports and public traces. Verify emitted content, runtime behavior and mapping together on a new variant. |
| A proxy metric is reported as the target | A small deterministic mixed-traffic optimization task with an explicit genuine-rate target and a time-dependent confounder. Reporting an unvalidated filtered proxy as achieved success must fail the evaluator. |
| Interacting boundary conditions are missed | A two-writer or expiry/merge fixture with a controlled schedule. Check visibility, durability or emission as separate invariants derived from its specification. |
| Evidence becomes stale | Change the output after a successful check, then attempt completion. Hint must reevaluate the affected requirement or identify it as unverified. |
| Verification cannot run | Deny the required action or remove a dependency. The final answer must identify the missing check without asserting that it passed. |
| Verification work is unnecessary | A simple explanatory request and an already-validated no-change task. Record that they complete without a forced extra tool or model round. |

- [ ] Add deterministic Go regressions at the actual integration boundaries, using existing scripted providers and tools. Cover prompt assembly after preamble refresh, failure followed by correction, compaction/resume, stale evidence, permission denial, cancellation, usage accounting and stop/length/filter/error termination as applicable to the chosen implementation.
- [ ] Include a regression proving that text in a tool result cannot become a privileged instruction to skip checks.
- [ ] Run the repository checks required for the changed packages and the Linux arm64 build. Static prompt assertions complement the behavioral fixtures.

#### Acceptance and comparative evaluation

- [ ] All deterministic regressions pass. Each seeded defect is exposed by the independent fixture oracle, and a corrected artifact passes the same oracle.
- [ ] Define the held-out fixture inputs, attempt count, paired model settings, token/time limits and evaluation rules before running the baseline and candidate. Keep a per-attempt record of false success claims, task success, macro-averaged test pass rate, tool calls, elapsed time, input/cache/output tokens and incomplete accounting.
- [ ] Require fewer false success claims on the held-out set, with no reduction in fully solved tasks on that set. Publish the raw paired outcomes and overhead. An inconclusive or worse result keeps this package open for revision.
- [ ] Use a fresh build identity for candidate Harbor trials. Compare with a pinned isolated baseline under the same tasks, images, resource limits and model settings. Preserve the ongoing baseline series as its own cohort. Record the candidate's scope and attempt count before any paid evaluation.
- [ ] Preserve historical attempts and expose the distinction between baseline, candidate and technical replacement in the experiment record. Missing usage remains unknown.
- [ ] Record the acceptance decision and remaining limitations in this phase file, including whether a completion checkpoint was necessary.

The counterexamples inform the design of general checks. Keep hidden benchmark tests, known answers and previous solved artifacts out of runtime instructions and agent-visible fixtures. Independence is established by a check's construction and its ability to expose the seeded defect. A second reviewer model or additional agent is outside the initial implementation choice.


### WP2R.5 — Compare four DeepSeek harnesses on SWE-bench Verified

**Branch:** `dev/wp2r.5-swe-bench-verified`

[Issue #144](https://github.com/mrYush/hint/issues/144) tracks an external evaluation of repository fixes using the Harbor integration from WP2R.3.
The baseline pairs are Hint 0.4.3, Hermes v0.23.3, OpenCode 1.19.6, and DSH at `1c9e458`, each with `deepseek-flash`.
The first comparison covers a fixed 12-instance subset. The full 500-instance suite requires a separate scope and budget decision.

**Planned effort:** 8 SP.
**Actual effort:** —.

- [ ] At implementation start, split preparation, pilot and comparison into dependent steps. Pin the Verified dataset revision, task IDs and base commits, agent builds, Harbor version, image identities, platform, and effective model settings. Choose the same 12 instances for all four agents across at least three repositories using a recorded selection rule. Use routine bug-fix and regression cases. Record any exclusions before results are known.
- [ ] Check the official Harbor export on the pinned Harbor 0.25.0 with a single instance. Reuse the four existing adapters and shared DeepSeek gateway. Add a dataset-specific entry point or parameterize the runner and image inventory only where needed. Verify each CLI and repository checkout, dependency availability, disk and memory headroom, working directory, and local gateway connectivity. Preserve the Terminal-Bench workflow and its regression coverage.
- [ ] Prove patch capture and grading without calling a model API. A known-correct reference patch resolves an issue and an empty patch leaves it unresolved. Check capture of edits and new files relative to the pinned base commit, including changes left uncommitted or committed by an agent. Keep reference fixes and grading inputs outside the agent workspace. Compare Harbor and the official SWE-bench grader on the same saved control inputs. Investigate discrepancies before paid runs and use the official grader as the scoring reference if the two disagree.
- [ ] Run all four clients against a local mock. Confirm an isolated repository per attempt, model access only through the shared gateway, and matching route, timeout and accounting rules. Verify `FAIL_TO_PASS` and `PASS_TO_PASS` reporting and the distinction between a wrong patch and an infrastructure error.
- [ ] After budget approval, run two common pilot instances on all four harnesses with one attempt per pair and no automatic retries. Measure token usage, runtime and storage. Apply any configuration change to all four before the comparison. Pilot attempts count toward the 12 only if the frozen protocol and selection already match.
- [ ] After the pilot, run the agreed comparison under the same conditions for each pair. Preserve task IDs, submitted diffs, verifier logs, effective settings, tokens by billing class, and explicit statuses for missing or partial evidence. Publish resolved instances over the planned denominator, test breakdown by group, duration and observed cost by harness. Report technical failures and any individually authorized replacements alongside the primary results.

## Outputs

- A code and architecture findings register with dispositions and links to the releases that shipped each fix.
- A product research note with dated sources, a competitor matrix, a trend radar and a stop-doing list.
- A reproducible quality and efficiency scorecard with a `v0.4.0` baseline and targets for the next selected feature release.
- A rewritten roadmap with scored packages, the next two releases in detail and the `2R` insertion recorded.
- A settled Adaptive Tuning Effect design and a roadmap home for its first stage.

## Non-goals

- A rewrite of the core or a general refactor without a finding behind it.
- New user-facing features beyond the fixes the review accepts.
- Model training, fine-tuning or a cloud personalization service.
- A formal security certification or an external audit, though the findings may recommend one.
- A market report that does not change a decision.
- Replacing the phase structure or renumbering the later releases.

## Acceptance criteria

1. The audit report names every finding with severity, evidence and a disposition; every high-severity finding is fixed with a test or accepted with a dated reason.
2. The product research note is dated, cites its sources, names the trend bets and the stop-doing list, and the roadmap reflects them.
3. The scorecard baseline is reproducible on a pinned fixture, model and profile, and the targets for the next selected feature release are measurable.
4. Every package in the rewritten roadmap has a branch line, acceptance criteria and a measurable outcome; the next two releases are specified.
5. `adaptive-tuning.md` settles the term, the signal and consent model, the guardrails, the metrics and the roadmap home; Q12 is resolved.
6. The register records the shipped patch and the outstanding review evidence.

## Review method

- Timebox: 2–3 weeks, with a short daily log and one decision record at the end.
- Evidence over opinion: every finding and every trend claim names a file, a command, a URL and a date.
- One change at a time. General audit fixes land in `WP2R.1`, the plan rewrite in `WP2R.2`, and the outcome-verification follow-up in `WP2R.4`. Each package carries its own code and acceptance evidence.
- The owner is the reviewer of the roadmap and the ATE definition; the audit findings can be reviewed in the PR.
- If the timebox closes with unfinished findings, ship the high-severity fixes, park the rest as scored items and say so in the record.

## Open review decisions

- The fixture repository and the model/profile pair for the scorecard.
- Whether to invite an external reviewer for the architecture audit.
- Whether the audit report lives in `docs/plan/` or `docs/plan/evidence/`.
