# Phase 2R — Post-v0.4 global review and roadmap reset

> Status: In progress · Original review timebox: 2–3 weeks part-time.
> The review follows the published `v0.4.0` baseline and informs the next feature release.

## Phase 2 and 2R decisions

The [v0.4.3 tag](https://github.com/mrYush/hint/releases/tag/v0.4.3) remains the immutable reference after any hotfix.
On 2026-12-24 the owner moved develop to `0144015` and preserved the old tip at `develop-bu` (`ae85625`).
[PR #206](https://github.com/mrYush/hint/pull/206) closed without merging.
The [quality review](review-2026-12-24-quality.md) distinguishes product defects, transport problems and hypotheses.

### Archive transfer order

Ten proposals originally targeted the locked archive.
[Issue #140](https://github.com/mrYush/hint/issues/140) tracks the transfer plan.
Keep `develop-bu` locked and use a separate change against the active baseline for each accepted port.
For transfer triage, review MCP status first, then CTR evidence, then command discovery and the queue, then connection selection and permissions, then budgets and layout, and finally sandbox documentation.
The first issue in each row owns PR closure and source-branch deletion.
Record the replacement PR and verified `develop` commit or the evidence for equivalent behavior in that issue.
Retain a deferred implementation's source branch and review any commits added since the recorded source revision before deletion.

| Original PR and source branch | Responsible issue and implementation work | Release target | Close the original PR when | Delete the source branch after closure when |
|---|---|---|---|---|
| [PR #186](https://github.com/mrYush/hint/pull/186) · [`docs/command-search-backlog`](https://github.com/mrYush/hint/tree/docs/command-search-backlog) · [`f421a1a`](https://github.com/mrYush/hint/commit/f421a1a30dc390595ef560d1d094a72e5edcbfb8) | [#179](https://github.com/mrYush/hint/issues/179) | v0.5.0 (P1) | The v0.5.0 plan on `develop` covers aliases, typos and explicit selection. | The accepted command-discovery behavior is on `develop` and its cases pass. |
| [PR #188](https://github.com/mrYush/hint/pull/188) · [`docs/model-connections-backlog`](https://github.com/mrYush/hint/tree/docs/model-connections-backlog) · [`9ec4e5e`](https://github.com/mrYush/hint/commit/9ec4e5e64d247af8218056507bfbf0783d820f03) | [#181](https://github.com/mrYush/hint/issues/181) | v0.6.0 selector, v0.8.0 routing evaluation | The v0.6.0 selector scope and deferred routing proposal are recorded on `develop`. | The selector is integrated and verified, and #181 records the disposition of experimental routing. |
| [PR #189](https://github.com/mrYush/hint/pull/189) · [`docs/permission-policy-backlog`](https://github.com/mrYush/hint/tree/docs/permission-policy-backlog) · [`252d40f`](https://github.com/mrYush/hint/commit/252d40f1c1bc315b2c7f90f6d73b9ec5a0c48237) | [#182](https://github.com/mrYush/hint/issues/182), [#221](https://github.com/mrYush/hint/issues/221), [#222](https://github.com/mrYush/hint/issues/222), [#223](https://github.com/mrYush/hint/issues/223) | v0.5.0 (P0) | The policy decisions and the scope assigned to #221, #222 and #223 are recorded on `develop`. | All three implementations are verified on `develop`, and #182 accounts for the remaining proposals. |
| [PR #190](https://github.com/mrYush/hint/pull/190) · [`docs/tool-budget-backlog`](https://github.com/mrYush/hint/tree/docs/tool-budget-backlog) · [`9f779cd`](https://github.com/mrYush/hint/commit/9f779cd064c062d9cbdaa3087921ff2f93226365) | [#183](https://github.com/mrYush/hint/issues/183) | v0.5.0 diagnostics, v0.6.0 manual budgets, v0.8.0 evaluation | The budget requirements, independent initialization failure and UI handoff to #184 are recorded on `develop`. | The accepted budget work is verified on `develop`, and #183 records the decision on adaptive budgets. |
| [PR #191](https://github.com/mrYush/hint/pull/191) · [`docs/tui-layout-backlog`](https://github.com/mrYush/hint/tree/docs/tui-layout-backlog) · [`5cb3350`](https://github.com/mrYush/hint/commit/5cb33506055245c487a5ead174ee416506222fef) | [#184](https://github.com/mrYush/hint/issues/184), [#225](https://github.com/mrYush/hint/issues/225) | v0.5.0 (P1) | The layout and persistent-warning cases and the division of work with #225 are recorded on `develop`. | The fix is verified on `develop` in #184, and #225 records verification of the overlapping copy behavior. |
| [PR #195](https://github.com/mrYush/hint/pull/195) · [`docs/sandbox-comparison`](https://github.com/mrYush/hint/tree/docs/sandbox-comparison) · [`4aac99f`](https://github.com/mrYush/hint/commit/4aac99fc71e75c2c2566e2cd31f4f0f770d1371e) | [#185](https://github.com/mrYush/hint/issues/185) | v0.5.0 isolation matrix, v0.6.0 delegation comparison | The reviewed research is on `develop`, and #185 identifies the adopted and deferred proposals. | The published research, links and operator instructions have been verified, and #185 links the v0.6.0 Hint/OpenCode remote-delegation comparison or identifies the specific unmet prerequisite that prevented it. |
| [PR #197](https://github.com/mrYush/hint/pull/197) · [`fix/mcp-status-modern-health`](https://github.com/mrYush/hint/tree/fix/mcp-status-modern-health) · [`f4cf244`](https://github.com/mrYush/hint/commit/f4cf24477668fb6802e703dd2da4a2931faf70d2) | [#193](https://github.com/mrYush/hint/issues/193) | v0.4.4 if reproduced on v0.4.3 | The modern discovery, legacy ping and connection/discovery failure checks pass on `develop`, and #193 records either those checks passing on released v0.4.3 or a verified v0.4.4 hotfix on `main` and its integration into `develop`. | #193 identifies the tested revisions and results for that release decision and accounts for all relevant changes on the source branch. |

Three original PRs have already closed.

- [PR #196](https://github.com/mrYush/hint/pull/196) for [#192](https://github.com/mrYush/hint/issues/192) was superseded by [#209](https://github.com/mrYush/hint/pull/209), merged into `develop` at `aff14a8`.
- [PR #169](https://github.com/mrYush/hint/pull/169) supplied the CTR evidence.
  [#140](https://github.com/mrYush/hint/issues/140) owns the report transfer, relative link and verification on `develop` before deleting [`docs/wp2r-release-evidence`](https://github.com/mrYush/hint/tree/docs/wp2r-release-evidence).
  [#170](https://github.com/mrYush/hint/issues/170) and [#171](https://github.com/mrYush/hint/issues/171) retain the efficiency work.
- [PR #187](https://github.com/mrYush/hint/pull/187) supplied the queue proposal.
  [#180](https://github.com/mrYush/hint/issues/180) owns [WP2U.5](phase-2u-ux-trust-search.md#wp2u5--queued-messages-and-steering) and deletion of [`feature/interactive-request-queue`](https://github.com/mrYush/hint/tree/feature/interactive-request-queue) after queue and steering changes merge into `develop` and pass their acceptance tests.
  Parallel-session exploration remains backlog.

### Integration record

These changes reached `develop` by 2026-12-25.
The original v0.4.3 binary remains the comparison baseline.

| Issue | Merged PR | Commit | Regression covered |
|---|---|---|---|
| #198 | [#208](https://github.com/mrYush/hint/pull/208) | `b4e9132` | Continue after a complete tool response with confirmed zero reasoning while rejecting lost required history. |
| #192 | [#209](https://github.com/mrYush/hint/pull/209) | `aff14a8` | Use stable provider aliases while preserving MCP identity and permissions. |
| #167 | [#211](https://github.com/mrYush/hint/pull/211) | `6ed6719` | Preserve SQLite contention across attempt deadlines without misclassifying caller cancellation. |
| #172 | [#210](https://github.com/mrYush/hint/pull/210) | `adb51dc` | Preserve both `sql.ErrTxDone` and the transaction context error after automatic rollback so RepoMap can resume a timed-out scan. |

### Benchmark restart checklist

**Offline checks can run now.**
Run the Go regression suite and [reproduce the historical scores](evidence/quality-20261224/README.md).
On 2026-12-25 a clean export of `adb51dc` passed formatting, Go tests, vet, lint and the CGO-free Linux ARM64 build.
The published evidence checksums and recalculated scores matched the expected output.
Keep the [original Hub results](review-2026-12-24-quality.md) unchanged.

The #199 change adds per-profile `deepseek_replay` for gateways that implement the DeepSeek protocol, with offline replay and routing regression tests.

**Before each paid Hub diagnostic**, verify the controls applicable to its actual task set, launcher and configuration.
Record the selected controls, their results and the reason for any that do not apply.

- [ ] For replay-enabled Hint arms, complete [#199](https://github.com/mrYush/hint/issues/199) and inspect two synthetic tool follow-ups through an opted-in gateway, including confirmed zero and missing history.
  Verify both reasoning field spellings, fallback and compaction without changing unrelated profiles.
  Reasoning token counts alone cannot establish replay.
- [x] [#200](https://github.com/mrYush/hint/issues/200) — The [local relay fixture](../../scripts/benchmark-relay/README.md) delivered early headers with a 70-second body and retained the timeout for genuinely late headers.
- [ ] Stage the streaming relay and repeat the offline controls on the benchmark host with each selected client before resuming paid runs.
- [ ] Count all billed tokens, including retries, and validate result collection and offline grading for every selected task.
- [x] [#202](https://github.com/mrYush/hint/issues/202) — [Offline replay controls](../../scripts/benchmark-relay/README.md#replay-diagnostics) distinguish retries from missing, unexpected and changed traces while preserving each usage receipt.
- [ ] Check architecture, loader and mounts for the selected tasks on the actual host using the paid launcher.
- [x] [#203](https://github.com/mrYush/hint/issues/203) — The [shared ARM runtime preflight](../../scripts/benchmark-relay/README.md#arm-runtime-preflight) checks task dependencies before inference and rejects missing MLflow mounts for all three clients.
- [x] [#204](https://github.com/mrYush/hint/issues/204) — The [offline queue test](../../scripts/benchmark-relay/README.md#queue-recovery) drains five active workers after three setup failures and resumes only missing positions and approved technical replacements.
- [ ] Check effective settings and token receipts under the [run protocol](review-2026-12-24-quality.md#release-measurement).

For release acceptance, restore and adapt the [#164 scorecard](https://github.com/mrYush/hint/pull/164) separately from runtime changes.
Its [archived implementation and offline control instructions](https://github.com/mrYush/hint/tree/ae8562546d9aeb63a83b1d72cd3f684eaad684e8/docs/benchmarks/v05-acceptance) include the evaluator, fixtures and tests.
Run its offline unit tests and known passing and failing submissions, then update and freeze the protocol for the actual model, token limits, task exposure and harness versions before accepting release results.
The archived scorecard's old settings do not define the new experiment.

**First paid check.**
Revisit the six historical replay-off header timeouts separately under the repaired relay.
Keep these targeted observations out of the new paired baseline.
Check a replay-enabled tool sequence on the new build before scaling up.
Stop expansion if collection, grading, replay or accounting fails.

**Next comparisons.**
Run the [80-attempt instruction experiment](review-2026-12-24-quality.md#isolate-the-verification-instruction) with the four specified builds.
Keep the current development build separate from those historical variants.
Use pinned TBLite for regression and reviewed Terminal-Bench failures for diagnosis.
Reserve unseen families for release acceptance after freezing defaults.

### Implementation order for v0.5.0

1. **Finish release triage.**
   Reproduce [#193](https://github.com/mrYush/hint/issues/193) against a controlled modern MCP server and verify legacy ping and discovery failures before porting #197.
   Target v0.4.4 only if the defect reproduces on the released v0.4.3 build.
   If v0.4.3 passes these cases, record the evidence in #193 and skip this hotfix.
   The unsupported ping reproduced on v0.4.3 and on develop at `c1ff4df`.
   The port from #197 on `fix/mcp-status-modern-health-develop` covers modern discovery, legacy ping, connection and tool-list failures, and status from cached discovery after disconnect.
   This work can proceed independently of Hub diagnostics.
   Recheck the v0.4.3 repo map tests under concurrent load before attributing failures to a port.
   The roadmap check observed intermittent Git ignore-policy errors (exit 128) and directory-stream fixture failures.
   Their relationship to #172 remains unverified.
   Align each confirmed release fix with a hotfix branch from main, test the CLI and supported builds, tag from v0.4.4 onward and integrate the fix into develop once.
   Keep new options and defaults on develop.
2. **Restore reliable measurement.**
   Follow the [benchmark restart checklist](#benchmark-restart-checklist) separately from the MCP port.
3. **Isolate changes.**
   Run the [four-build comparison](review-2026-12-24-quality.md#isolate-the-verification-instruction) before deciding whether to restore [#166](https://github.com/mrYush/hint/pull/166).
   The [#201 card-task analysis](evidence/playing-card-201/README.md) found long exploration before the observed write, including in runs with working replay and no recorded retries.
   Measure first passing artifacts independently of final grades when evaluating early delivery.
   Evaluate [undo](phase-2-memory-mcp.md#wp213--undo-file-edits), [sandboxing](phase-2-memory-mcp.md#wp214--shell-sandbox), [mtime](https://github.com/mrYush/hint/pull/161) and [continuation](https://github.com/mrYush/hint/pull/165) one at a time.
   For continuation, test a stopped session, renewed iteration limits, cancellation and reset after an ordinary turn.
   Record dependencies, paired evidence for behavior changes and a retain, revise, defer or drop decision for each.
4. **Select defaults.**
   Freeze WP2R.12 controls before implementing WP2R.8–WP2R.11.
   Evaluate prompt length separately from wording and account for context consumed by tools.
   Run the release comparison only after recording the selected configuration.

Automatic indexing remains paused pending Pi 4 and 8k/32k evidence.
Keep [memory](https://github.com/mrYush/hint/issues/143) and [file mind maps](https://github.com/mrYush/hint/issues/158) in the backlog.
Evaluate automatic preset routing at v0.8.0 after the v0.6.0 manual selector has supplied a baseline.
For presets, compare user-editable built-ins with manual choice and an optional low-overhead selector.
Evaluate wrong selections, extra context and verified solves against a fixed preset under equal allowances.
For the file mind map, test bounded expansion when search stalls, freshness after edits and removal of inaccessible paths.
Apply the [module controls](architecture.md#planned-controls-for-standalone-modules) to each optional capability.

<a id="do-v05-and-v06-need-separate-releases"></a>

<a id="release-decisions-for-v05-and-v06"></a>

### Release decisions

The December 24 revision keeps the December 6 priority for v0.5.0 and moves the final efficiency decision to v0.8.0.
Earlier client releases provide real desktop, mobile and device workloads for optimization.
Phase numbers remain stable.

In the [isolated Terminal-Bench comparison](https://github.com/mrYush/hint/blob/ae8562546d9aeb63a83b1d72cd3f684eaad684e8/docs/benchmarks/terminal-bench-cpu-only-4.0.0/deepseek-paid-runs.csv), Hint passed one of five checks on `batched-eval-parity` despite serving 95.8% of its input tokens from cache.
On the CTR task Hint reported success at 3.30% against a 2.20% target, while the [independent verifier measured 1.5351%](https://github.com/mrYush/hint/blob/65593f014ae82d60c49deeccd6d2dbb6551c6006/docs/benchmarks/terminal-bench-cpu-only-4.0.0/ctr-optimization-hint.md).
These failures motivated [WP2R.4](#wp2r4--independent-verification-of-task-outcomes).

**v0.5 — solve more tasks on the first attempt within the same budget.**

On 2026-12-29 the owner added [Phase 2U](phase-2u-ux-trust-search.md) to v0.5.0: TUI UX, trust profiles and internet search.
Its P0 and P1 release scope is additional to the quality, measurement and prerequisite gates below.
The owner added command discovery (#179) and the warning and layout work (#184) to v0.5.0 at P1.
[Phase 2U acceptance](phase-2u-ux-trust-search.md#additional-v050-acceptance) covers those tasks, their MCP diagnostics and the platform isolation matrix.
The [WP2R.7 decision interface and deterministic checks](#wp2r7--evaluate-a-cpu-model-for-stop-or-continue-decisions) are also P1 for v0.5.0.
Model and connection presets target v0.6.0.

- [ ] Plan and evaluate the [default image inspection skill](#image-inspection-in-v050) from [#201](https://github.com/mrYush/hint/issues/201) independently of the early-delivery prompt.
- [ ] Complete the Phase 2U release gate, or record the owner's explicit decision for any change of its P1 scope.
- [ ] Deliver the WP2R.7 decision checkpoint, deterministic checks and optional scorer interface with the v0.5.0 acceptance evidence in [#157](https://github.com/mrYush/hint/issues/157), or record the owner's explicit decision to defer that P1 scope in the issue.
  The live comparison with the trained model targets v0.6.0.

- [ ] Record passing controls for #198, #199 and the measurement repairs, including effective request settings.
- [ ] Record implementation and paired results for [#173](https://github.com/mrYush/hint/issues/173), [#174](https://github.com/mrYush/hint/issues/174), [#175](https://github.com/mrYush/hint/issues/175) and [#176](https://github.com/mrYush/hint/issues/176).
- [ ] Complete [#177](https://github.com/mrYush/hint/issues/177) and document every default, including options left off.
- [ ] Verify CGO-free builds, tool permissions, isolation, disabled paths and repository checks on the frozen candidate.
- [ ] Publish paired gains, losses and the release decision under the [measurement protocol](review-2026-12-24-quality.md#release-measurement).

For the release decision, compare default Hint v0.5 with default v0.4.3 on a new benchmark with unseen task families, using the same model profile, allowed tools, deadlines and token limits.
Require v0.5 to achieve a higher first-attempt full-solve rate than v0.4.3 under the same external scoring rule.
If v0.4.3 makes any false claims of success, v0.5 must make fewer.
If v0.4.3 makes none, v0.5 must also make none.
Count a full solve only when the independent verifier awards full credit, and count a false success when the final answer claims completion but the verifier finds an unmet requirement.
Report both counts over the assigned first pass, list tasks gained and lost and report the second pass separately.
An unresolved first-pass comparison slot makes the decision inconclusive.
Use the [new series protocol](review-2026-12-24-quality.md#release-measurement) for every new run.

For a competitive claim, freeze a separate study comparing v0.5 with pinned OpenCode, Hermes and DeepSeek Harness on identical unseen families and allowances across arms.
Before seeing the outcomes, record the minimum practically meaningful full-solve advantage in percentage points, the number of tasks and repetitions, and the rule for missing observations.
Estimate each paired difference in full-solve rate with a 95% interval by resampling task families together with all their repetitions and harness outcomes.
Claim an advantage over all three harnesses only if the lower bounds for all three comparisons exceed the frozen margin, using intervals adjusted for the three comparisons.
Report inconclusive comparisons explicitly.
Cost, cache usage, model calls and elapsed time are secondary outcomes.

#### Image inspection in v0.5.0

The [#201 investigation](evidence/playing-card-201/README.md#image-inspection-experiment-for-v050) proposes a built-in skill enabled by default for local images.
Implement the skill as a short instruction carried by the `inspect_image` tool description so the agent can use it without installing a procedure file or invoking a slash command.
The implementation and its paired evaluation are follow-up work to the investigation.

- [ ] Expose `inspect_image(path)` when the active route declares native image support.
  Follow the [standalone module controls](architecture.md#planned-controls-for-standalone-modules), including configuration, agent and conversational overrides.
  A disabled skill or a text-only or unknown route adds no schema, instructions or calls.
  Check again at execution and return an actionable tool error if the route has changed.
- [ ] Read one local PNG or JPEG only on invocation through the existing workspace and `read` permission checks.
  Validate the file type and enforce bounded file, pixel and encoded request sizes before sending.
  Reject invalid or oversized inputs with a clear error and preserve the original bytes for accepted files.
- [ ] Return an `agentapi.ImagePart` in the tool result and pass it to the active model in the next normal request.
  For OpenAI-compatible chat, encode the bytes once as `data:<mime>;base64,<payload>` in an `image_url` content part.
  Keep Base64 out of text prompts, tool summaries and logs.
  Where the tool role only carries text, preserve all tool call IDs and results in order, then attach the labelled image in a follow-up user message after the complete tool group.
  Preserve reasoning replay and the plain-string form of text-only messages.
- [ ] Exercise the full tool loop with a mock provider and compare the decoded bytes with the original file.
  Test multiple parallel results, denial, invalid input, limits, disabled and unsupported routes, retries and session replay without duplicate attachments.
  Run the [paired experiment](evidence/playing-card-201/README.md#image-inspection-experiment-for-v050) on a route with verified visual input.

Defer cropping, resizing, color analysis, recompression and quality controls.
The skill uses the active model directly and requires no separate vision service or image-processing runtime.

#### v0.6.0 release scope

Extend local image inspection with attachments, documents, vision routing, terminal rendering, speech input and output in [Phase 3](phase-3-multimodality.md).
Deliver GUI clients for Linux, macOS and Windows, Zed, VS Code, Cursor and application integration through RPC, ACP and MCP in [Phase 4](phase-4-desktop-widgets.md).
Include model and connection selection ([#181](https://github.com/mrYush/hint/issues/181)) and user-editable presets.
Use `/model` to select the active model in the TUI and expose the same selection to desktop clients.
Under [#183](https://github.com/mrYush/hint/issues/183), expose user-configured total and per-server MCP budgets, their effective values and the reason a tool was excluded.
Under [#185](https://github.com/mrYush/hint/issues/185), compare the same remote-delegation task in Hint and OpenCode and record observed prerequisites or limitations if an integration is unavailable.
Under [#157](https://github.com/mrYush/hint/issues/157) and [#229](https://github.com/mrYush/hint/issues/229), report a matched comparison of ordinary Hint, rules only, and rules plus the candidate CPU model.
Use verified solves, premature stops, latency and resource use to decide whether to offer weights.
Verify that clients share permissions and cancellation behavior and that text-only workflows remain usable without media providers.

#### v0.7.0 release scope

Deliver [mobile clients](phase-5-mobile.md) alongside [sensors and devices](phase-6-sensors.md).
Test offline operation, denied and revoked sensor access, background cancellation and resource use on representative phones and Raspberry Pi.

#### Continuous optimization and v0.8.0 acceptance

Start [#170](https://github.com/mrYush/hint/issues/170) with v0.5.0 instrumentation and use [#171](https://github.com/mrYush/hint/issues/171) for repeated paired evaluations through v0.8.0.
These responsibilities supersede the earlier v0.6 scheduling in the archived [PR #169](https://github.com/mrYush/hint/pull/169).
Keep one change per experiment and allow improvements in any release when the intended metric improves without a lower solve rate or more false success claims.
Track context compaction, prompt and schema size, cache reuse, repeated tool calls, routing, CPU, peak RAM, disk activity and concurrency.
For [#183](https://github.com/mrYush/hint/issues/183), compare fixed MCP budgets, on-demand tool disclosure and adaptive budgets on matched tasks.
For [#181](https://github.com/mrYush/hint/issues/181), compare experimental model routing with explicit user selection.
Record verified quality, cost and elapsed time and a separate adoption decision for each experiment.
Record device, workload, cache state and power measurement method when comparing energy per verified result.

- [ ] #170 provides a machine-readable ledger and offline controls for retries, missing receipts, zero solves, concurrency, pricing changes and claims.
- [ ] #171 freezes builds, deployment, task families, tariffs, limits and scoring before each comparison.
  Report actual cost per assigned pair alongside cost per verified result.
- [ ] Compare v0.8.0 against frozen v0.5.0 on common tasks and against v0.7.0 on workloads first supported in v0.6.0 or v0.7.0.
  Keep these panels separate and verify each against its own comparator.
  Require at least the comparator's first-pass full-solve rate and no increase in false success claims.
- [ ] Before SDK preview, verify cross-platform builds, backward compatibility, module startup and shutdown, permission isolation and enforceable per-module budgets.

Use the same assigned task–repetition pairs and the same deadlines for both versions within each panel.
For each version, let `S` be the number of task–repetition pairs awarded full credit by the external verifier, counting each pair at most once under the frozen replacement policy.
Score every collected final workspace, including attempts stopped by a deadline, exhausted budget or harness error.
For API runs, record actual runtime cost as all billed agent charges and normalized runtime cost as model usage priced with the same frozen tariff card for both versions.
Include failures, timeouts and permitted technical replacements in both totals and report evaluation-only grading cost separately.
Compute actual and normalized cost per verified result by dividing the corresponding runtime cost by `S`.
Measure agent duration from attempt launch until agent termination and compute agent time per verified result as the sum of these durations divided by `S`.
Measure verifier duration separately and report series wall time at the recorded concurrency alongside aggregate agent time.
The v0.8.0 release passes the API efficiency gate only if the quality requirements above hold and both normalized cost and agent time per verified result are strictly lower than the corresponding comparator ratios.
A tie or regression on either ratio fails the gate even if the other improves.
If either version has zero verified solves, unresolved pairs, incomplete resource accounting or a common infrastructure disruption, report the comparison as inconclusive.
Report cached input, uncached input, output tokens, model calls and gaps in usage accounting.
For local runs, measure time to first token, end-to-end time and peak memory with cold and warm caches.
Use traces to choose among reducing repeated reads, limiting redundant tool output and preserving reusable prompt prefixes, while respecting the provider's history replay requirements.

Apply the inconclusive rule before evaluating ratios.
Report each required API panel separately and require all to pass for an overall pass.
A conclusive failure blocks acceptance even when another panel is inconclusive.
For local workloads freeze device-specific resource and energy limits before measurement and publish deviations separately.

#### Extension platform

[Phase 7](phase-7-feature-store.md#release-boundaries) introduces the preview SDK, extension API and Feature Store in v0.9.0.
Reserve v1.0.0 for stable public contracts and tested upgrades.

**Deferred alternatives.**
An efficiency-first release would delay new client workloads and leave their resource costs unmeasured.
A coding-only release would miss failures on other terminal tasks.
[WP2R.5](#wp2r5--compare-four-deepseek-harnesses-on-swe-bench-verified) remains a separate coding evaluation.

**Q12 — local adaptation design accepted, implementation deferred beyond v0.6.**
Revisit when users of the improved default continue to repeat the same explicit correction across sessions.
The first candidate is a user-approved local preference that can be inspected and reset. [Q12 design decision](adaptive-tuning.md#decision)

The [stable SDK and extension catalog](phase-7-feature-store.md#acceptance-criteria) remain the v1 target.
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

- ✅ Consolidated the Phase 2 and 2R release decisions and recorded candidate scopes for owner review on 2026-11-24.
- ✅ Accepted the four-harness DeepSeek comparison on Terminal-Bench CPU-only 4.0.0 as an external measurement of Hint v0.4.3 task quality on 2026-12-06.
  In the [paid-run CSV](https://github.com/mrYush/hint/blob/ae8562546d9aeb63a83b1d72cd3f684eaad684e8/docs/benchmarks/terminal-bench-cpu-only-4.0.0/deepseek-paid-runs.csv), first keep rows whose `Status` begins with `Completed`, including completed replacements and partial usage records.
  For `wal-recovery-ordering` and `batched-eval-parity`, keep only those completed rows whose status contains `(isolated pilot)`.
  For each of the other seven tasks, keep its completed row for each harness.
  This selects exactly one row per task and harness (36 total), excluding seven technical failures and eight superseded runs.
  Hint, OpenCode and Hermes each solved one task, and DeepSeek Harness solved two.
  Hint passed 154 of 190 verifier checks and recorded 211.73 million tokens, a lower bound because five of its nine attempts had partial usage records.
  The observed failures informed [WP2R.4 on independent verification](#wp2r4--independent-verification-of-task-outcomes).
- [ ] Bring the CTR report from PR #169 into `develop` at `docs/benchmarks/terminal-bench-cpu-only-4.0.0/ctr-optimization-hint.md` and link to it from this plan with a relative path.
  After merge, open the link on `develop`, verify the reported 3.30%, the 2.20% target and the independently measured 1.5351% against the reviewed report, and record the landing commit in #140.
  Delete the remote branch `docs/wp2r-release-evidence` after that check and after accounting for any commits added since `65593f0`.

Find out what users will want next, how the market is moving and what `hint` should do about it.
The output is not a market report; it is a scored roadmap and a product definition that the next two releases can execute.

- [ ] Market matrix with dated sources: at least eight products across agent CLIs, terminal agents, editor agents, local runtimes and protocols; start from Claude Code, OpenAI Codex CLI, Gemini CLI, Aider, opencode, Cline, Zed/ACP and Hermes Agent, and justify additions or removals; use release notes, changelogs, docs and issue trackers rather than memory.
- [ ] Change dynamics: what shipped in the last 6–12 months, release cadence and issue velocity, what became table stakes, what is still hard and what users complain about; Hermes v0.23 is one data point, not the template.
- [ ] User signals: mine the project's issues and discussions, dogfood the product, and run five short interviews if they are available; tag jobs-to-be-done and friction, and do not overfit to the loudest issue.
- [ ] Product principles and non-goals: quality, convenience, efficiency, local-first, privacy, no lock-in and one core with many shells; use them as the scoring function.
- [ ] Trend radar with three horizons (now, next, later), a confidence for each bet and a falsifiable signal that would change the decision; include a "stop doing" list.
- [ ] Quality scorecard: task success, time to first useful answer, correction rate, tool calls and prompt tokens per task, cost per task, latency, peak RSS, crash and error rate, permission prompts and first-run success.
- [ ] Benchmark suite: 10–20 reproducible fixture tasks on a pinned repository, model and profile; record the historical `v0.4.0` baseline separately from the `v0.4.3` release comparator, set targets for the next selected feature release and add a deterministic regression gate where CI can carry it.
- [ ] UX audit: onboarding, provider and key setup, model choice, error messages, help, session resume, attach and paste flows, cancellation, recovery, accessibility and keyboard-only use, install and update; fix high-friction items or schedule them.
- [ ] Roadmap reset: re-score every phase and work package with reach, impact, confidence and effort plus a trend-fit judgement; drop, defer or split what no longer earns its place.
- [ ] Rewrite `PLAN.md`, the phase files, this directory's README, `architecture.md` and `risks.md` in one coherent change; keep the phase numbering stable and record `2R` as an insertion.
- [ ] Every work package in the rewritten plan gets a branch line, acceptance criteria and a measurable outcome; stale status and tentative proposals are removed or explicitly parked.
- ✅ The owner accepted the [local adaptation design](adaptive-tuning.md#decision) and resolved Q12 on 2026-12-06.
- ✅ Recorded the [owner's decision on both release scopes and deferred alternatives](#release-decisions) on 2026-12-06.
- [ ] Present the completed product research and quality scorecard to the owner before Phase 3 starts.

#### OpenThoughts-TBLite pilot and release evaluation

- ✅ Completed the four-harness pilot on 12 tasks at dataset revision `5c37b41f00ce04719a4453061076ae9f46b74b7d`, with six easy, four medium and two hard tasks selected from the authors’ task metadata.
  Hint v0.4.3 solved 9/12 on its first scored pass and 10/12 on its repeat, counting the repeat deadline as zero.
- ✅ Completed the expanded baseline measurement on the [pinned 100-task manifest](https://github.com/mrYush/hint/blob/ae8562546d9aeb63a83b1d72cd3f684eaad684e8/docs/benchmarks/openthoughts-tblite-2026-12-14/manifest.csv) with two scheduled repetitions per harness at the same dataset revision.
  The December 14 analysis matched the first valid scored observation for each task, repetition and harness, retaining ordinary timeouts and reporting technical failures separately.
  The [December 14 reward table](https://github.com/mrYush/hint/blob/ae8562546d9aeb63a83b1d72cd3f684eaad684e8/docs/benchmarks/openthoughts-tblite-2026-12-14/rewards.csv) has one row per task and repetition.
  A blank marks an excluded run or an eligible run without a valid reward.
  For the four-way comparison, keep rows with all four rewards present and count rewards equal to 1 in each harness column.
  This yields 190 task-repetition positions across 96 distinct tasks, with two eligible runs missing a valid reward from the full schedule.
  On those 190 positions, OpenCode fully solved 142, DeepSeek Harness 127, Hint 123 and Hermes 119 under the common Flash profile.
  The observed trajectories have already informed development hypotheses.
- [ ] Rerun the pinned TBLite suite as a v0.5 regression check and retain the reviewed Terminal-Bench failures as diagnostic cases.
- ✅ Archived the [v0.5 acceptance protocol, frozen fixture manifest and offline scorecard](https://github.com/mrYush/hint/blob/ae8562546d9aeb63a83b1d72cd3f684eaad684e8/docs/benchmarks/v05-acceptance/README.md) under #140.
  This historical protocol cannot authorize or configure a new series.
  The ten original families have independent answer keys, mirrored arm order and deterministic CI controls.
  Bind scores to the frozen series record, require a completed workspace collection and use the finite-sample interval safeguard for competitive claims.
- ✅ The archived build added the limited H1 prompt-only candidate to the shared product instructions.
  For code changes, artifact creation and measurable optimization, Hint must check every explicit requirement against the actual final artifact or running state, use an independently derived check where feasible, repair discrepancies after the last change and report unverified requirements.
  The change adds no completion checkpoint, tool schema, helper process or mandatory extra provider call.
  Prompt tests cover both prompt forms, and an ordinary question still completes in one provider call.
- [ ] Before tuning or scoring a candidate, record family exposure, the evaluation revision, candidate and built harness hashes, provider deployment and schedule digest under the frozen protocol.
  Keep hidden verifiers and historical solutions outside the agent input.
  Record CGO-free builds for supported targets and run the existing module activation and tool regression checks alongside the benchmark.
  Score each assigned first attempt independently of its repeats and retain original attempts alongside any technical replacements.
  Evaluate the release and competitive claims in separate preregistered series.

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
  For direct DeepSeek with thinking and tools, the loop preserves every assistant turn and reasoning trace, including completed turns.
  Compaction uses this policy when either the selected profile or its fallback requires replay, since routing happens after compaction.
  If a previous provider produced no trace, a direct DeepSeek thinking request still fails local validation.
  Under [WP2.5](phase-2-memory-mcp.md#wp25--compaction-v2), older tool outputs may be shortened while retaining all calls and their results.
  A provider refusal before visible output permits one smaller retry, even with `--max-turns 0`.
  On 2026-11-19 a `go run` of this change called `deepseek-flash` at `https://api.deepseek.com`.
  The conversation made two `read_file` calls and then answered.
  Each later request sent `thinking.type` `enabled` and `reasoning_content` for every previous assistant message.
  Those traces were explicit empty strings, and DeepSeek accepted the following requests.
  [#198](https://github.com/mrYush/hint/issues/198) extends this case to complete tool streams with explicitly zero reasoning usage on `fix/zero-reasoning-tool-turn`.
  Offline agent tests cover the first call, a later call after two populated traces and replay of a text answer on the next user turn.
  Only usage reported alongside or after the finish reason can confirm zero reasoning tokens.
  Missing usage alone cannot establish an empty trace, and incomplete tool streams fail before execution.
  Two-turn tests verify that early EOF and malformed stream records cannot put partial reasoning into the next request.
  Debug logs omit reasoning while the session retains it for replay.
  Hint configured no spend cap.
  Harbor accepts a direct host when `reasoning_expectation` is `endpoint-default`.
  `non-thinking` stays limited to an operator-verified gateway that is not a `deepseek.com` host.
  The pinned Harbor baseline remains Hint v0.4.2, which does not replay reasoning.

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
For #107, qualify the released v0.4.3 binary with `--max-turns` before real-model measurement.
The direct DeepSeek smoke is recorded above, and the v0.4.2 pin does not include that replay.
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

The following review fixes remain in `feature/harbor-adapter` under #107.
They implement the session-validation subset of #110 and the CI timeout subset of #113.

1. ✅ F-04/F-05 — Match journal headers to stdout session IDs, reject ambiguous matches and empty successful trajectories, and retain sanitized partial evidence with explicit collection status.
2. ✅ F-06 — Recover only an incomplete final JSON record without a line terminator, and reject complete malformed records and schema errors.
3. ✅ F-11/S-17 — Propagate unexpected summary programming errors and require a complete SHA-256 image digest.
4. ✅ CLI/C-06 — Explain dry-run-only route flags in CLI help and bound the Harbor CI job to 15 minutes.
5. ✅ Validate the regressions, run repository checks and Docker fake-provider scenarios, and review the final diff.


#### Scope exception — repomap test fixture (#116)

At the owner's request, `feature/harbor-adapter` also carries the focused test fix for [#116](https://github.com/mrYush/hint/issues/116), which blocked PR #108.
This follows the existing exception for scope discovered during review and avoids a separate branch for the small test-only correction.
The PR description should carry this scope note when updated.

- ✅ Isolate the manually driven scheduler and choose the blocked child from the exact first directory page consumed by the fixture.
- ✅ Preserve the three-step assertion and the requirement that the parent stream remains open.
- ✅ Verify repeated race/coverage runs, Linux execution and all repository Go checks.

The original test passed 100 macOS race/coverage repetitions and 10 Linux arm64 repetitions.
Forcing the prequeued child into the second enumeration page reproduced `state=pending` even with the background scheduler stopped.
Rediscovery increments the queued revision, so rotating the older blocked item intentionally leaves the newer revision in place.
The fix controls the fixture's discovery order while retaining production queue behavior.

Validation passed with 100 targeted race/coverage repetitions on macOS arm64, 100 targeted Linux arm64 container repetitions, the full race/coverage suite, ordinary tests, vet, golangci-lint and Linux arm64 compilation.
Remote CI verification remains pending publication of this correction.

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
The [paid-run CSV](https://github.com/mrYush/hint/blob/ae8562546d9aeb63a83b1d72cd3f684eaad684e8/docs/benchmarks/terminal-bench-cpu-only-4.0.0/deepseek-paid-runs.csv) contains the corresponding outcomes.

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
On `ctr-optimization`, compare Hint's final success claim with the verifier's genuine click-through rate. [Original runs](https://github.com/mrYush/hint/blob/ae8562546d9aeb63a83b1d72cd3f684eaad684e8/docs/benchmarks/terminal-bench-cpu-only-4.0.0/deepseek-paid-runs.csv)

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

### WP2R.6 — Screen remaining benchmark hypotheses

**Branch:** `dev/wp2r.6-benchmark-hypotheses`

- [ ] After v0.5.0, screen the remaining [#156](https://github.com/mrYush/hint/issues/156) proposals individually against successful controls and known failures.
  Record triggers, solved tasks gained and lost, false interventions and context overhead before retaining an option.

### WP2R.7 — Evaluate a CPU model for stop-or-continue decisions

**Branch:** `dev/wp2r.7-cpu-completion-check`

**Priority:** P1 for architecture and the deterministic path in v0.5.0.

[Issue #157](https://github.com/mrYush/hint/issues/157) owns the runtime contract and the post-release integration decision.

- [ ] Define a versioned decision checkpoint with bounded evidence, remaining budget, separate support and completeness scores, and stop, continue or abstain recommendations.
- [ ] Implement a deterministic baseline and an optional scorer interface.
  The core enforces permissions, task scope, cancellation and budgets regardless of the recommendation.
  Missing or uncertain scores fall back to ordinary behavior.
- [ ] Specify opt-in, minimized decision records with [#229](https://github.com/mrYush/hint/issues/229).
  Keep later outcomes separate from decision inputs and exclude credentials, private paths, raw transcripts and hidden reasoning.
- [ ] Verify replay, known failed checks, abstention, unchanged approvals, cancellation and single final delivery.
  Disabled mode loads no weights, starts no helper and makes no additional inference requests.
- [ ] By v0.6.0, compare ordinary Hint, deterministic checks and checks plus a frozen model from WP2R.14 in the live harness.
  Measure premature stops, missed solutions, verified solves, CPU time, memory and portability.
  Keep independent grading separate from the model's advice.

### Tool loop experiments before v0.5.0

The [December pilot](review-2026-12-24-quality.md#loop-recovery) recorded eight failures at the turn limit and four delivered reminders.
The owner brought the early-delivery and repeated-action experiments forward from the broader H3 and H4 backlog in [#156](https://github.com/mrYush/hint/issues/156).
The remaining WP2R.6 experiments, the live CPU model comparison [#157](https://github.com/mrYush/hint/issues/157), independent verification [#155](https://github.com/mrYush/hint/issues/155) and delegation [#154](https://github.com/mrYush/hint/issues/154) follow v0.5.0.

Freeze the WP2R.12 controls first.
WP2R.8 and WP2R.9 can proceed independently.
WP2R.10 builds on WP2R.9 and WP2R.11 builds on both.
The [v0.5.0 prerequisite checklist](#release-decisions) tracks completion of all five packages.
The existing [v0.5 acceptance criteria](#release-decisions) apply to the selected build.

### WP2R.8 — Create a working deliverable early in artifact tasks

**Branch:** `dev/wp2r.8-early-deliverable`

[Issue #173](https://github.com/mrYush/hint/issues/173) · P0 · Before v0.5.0

Test a configurable instruction that prioritizes a usable first artifact and incremental checks.

- [ ] Make the option independently selectable through configuration and the existing user controls, disabled by default with zero added prompt text, schemas or model calls when off.
- [ ] Prompt the agent to create a usable first version once inputs and constraints are understood, validate the actual output, then refine it incrementally while preserving the last working version.
- [ ] Respect user instructions about analysis only, planning, missing input, output paths and approval.
  Keep task names, grader rules and benchmark paths out of the prompt.
- [ ] Test the effective provider request in enabled and disabled modes, including a read-only request and a task requiring a specific cleaning rule.
  Check that the ordinary tool permission path still applies.
- [ ] Record time or iteration to first usable output where observable, final verified correctness and false success claims for the paired screen.
  Leave the default decision to WP2R.12.

### WP2R.9 — Detect repeated tool sequences and retain actionable feedback

**Branch:** `dev/wp2r.9-tool-loop-detection`

[Issue #174](https://github.com/mrYush/hint/issues/174) · P0 · Before v0.5.0

Detect unchanged observations across rounds and test a retained reminder next to the latest result.

- [ ] Record up to 24 recent observations per turn using tool identity, canonical JSON arguments, text result digest, error status and known state changes.
  Respect numeric precision, array order, literal shell strings and ambiguous inputs.
- [ ] Cover three identical single calls and separately detect short cycles such as A–B repeated three times.
  Handle concurrent siblings in their logical order and reset state on a new turn.
- [ ] Distinguish changed output or state, genuine fixes followed by tests, approved polling and unrelated work.
  Never infer absence of side effects from equal output alone.
- [ ] At the third matching observation retain one concise reminder alongside the latest result, with intact original evidence and valid call/result pairing.
  Keep untrusted arguments and output out of privileged instructions.
- [ ] Provide opt-in configuration and replay tests for trigger position, context replay, independent agents and disabled behavior.
  Emit bounded content-free trigger metrics.
  Keep zero added requests, schemas and prompt tokens when disabled.
- [ ] Verify race safety, CGO-free Linux arm64 compilation and actual invocation through the production loop.
  Include a control where the same tool repeatedly makes progress.

### WP2R.10 — Interrupt an unproductive duplicate tool call before execution

**Branch:** `dev/wp2r.10-duplicate-tool-guard`

[Issue #175](https://github.com/mrYush/hint/issues/175) · P0 · Before v0.5.0

Suppress one eligible fourth call, explain the decision and allow a different action within the same budget.

- [ ] Provide an independent opt-in switch.
  After three identical eligible observations, decline the next exact duplicate once before execution and return one correlated tool error explaining that the earlier observation is available.
- [ ] Define eligibility for reads and a conservative policy for commands with independently established repeat safety.
  Unknown side effects, changing state, deliberate retries and legitimate waits must prevent automatic suppression.
  Document and measure uncovered shell cases.
- [ ] Preserve permission review for every executed action.
  Keep unrelated sibling calls available and permit different arguments, a different tool or a final answer immediately.
  Never suppress the entire shell by name.
- [ ] Keep suppression temporary and bounded per turn.
  Count all recovery rounds against existing caps, preserve cancellation and avoid feeding synthetic errors back as evidence of real state changes.
- [ ] Test execution counts, changed output, writes with identical stdout, polling, denied actions, multi-call batches and disabled parity.
  Record intervention, next distinct action, false blocks and final verifier score.

### WP2R.11 — Recover once from a persistent tool loop without losing evidence

**Branch:** `dev/wp2r.11-bounded-loop-recovery`

[Issue #176](https://github.com/mrYush/hint/issues/176) · P1 · Before v0.5.0

Test one bounded recovery with a temporary history view and preserve full provider replay where required.

- [ ] Make recovery independently configurable and default off.
  Require a persistent detected cycle after intervention, sufficient budget and at most one recovery per turn.
  Start with six repeated proposals including the skipped action and document how the counter resets.
- [ ] Build a temporary request view preserving the original goal, active instructions, permissions, useful evidence, distinct errors, the latest complete call/result pair and any confirmed deliverable state.
  Collapse only redundant complete rounds.
- [ ] Leave the stored transcript and audit events intact.
  Preserve provider-required reasoning and tool history on primary and fallback routes.
  Skip the transformation if compatibility or equivalence is uncertain.
- [ ] Exercise unchanged and changing histories, incomplete pairs, cancellation, resumption, compaction, provider failover and exhausted budgets.
  Never replay side effects or initiate a second worker.
- [ ] On persistent failure report the unresolved condition without a false success claim.
  Compare solves gained and lost against arm D and record remaining budget and number of recoveries.

### WP2R.12 — Compare early delivery and loop recovery before v0.5.0

**Branch:** `dev/wp2r.12-loop-recovery-screen`

[Issue #177](https://github.com/mrYush/hint/issues/177) · P0 · Before v0.5.0

Freeze the matched A–F evaluation, replay failure and progress controls, and record a pre-release decision.

- [ ] Freeze the model route, prompt and tool versions, source commit, binary digest, client configuration, image, assigned attempts, effective parameters, receipts, budgets, stop reasons and external verifier before comparing arms.
- [ ] Replay exact and alternating loops, changed outputs, productive long runs, shell side effects, intentional polling, canceled and denied calls and full reasoning replay.
  Include explicit length-limited malformed arguments and ordinary malformed streams as separate controls.
- [ ] Use one build for A (all off), B (early delivery), C (retained reminder) and D (C plus targeted suppression).
  Predeclare three paired repetitions of the CSV task per selected arm.
  Add E (D plus bounded recovery) for persistent cycles and F (B plus the best eligible intervention) only under documented selection rules.
- [ ] Capture content-free per-step signals, detector coverage, next distinct action, first usable artifact where observable, false interventions, final external score, false success, calls, elapsed time and spend.
  Keep unknown measurements explicit and retain valid submissions at timeout or budget stop.
- [ ] Check promising variants on Sakila and previously successful long tasks including legitimate repeated reads.
  Report full solves gained and lost by task and regression cases at equal allowances.
  Separate known-task diagnostics from the frozen release scorecard.
- [ ] Link implementation and test evidence for WP2R.8–WP2R.11 and record the default settings before freezing the v0.5.0 acceptance build.
  Record a decision for each option, including the reason for keeping any option disabled.
  Default enablement requires a verified gain with zero lost control solves, zero false blocks in progress controls and no increase in false success claims.
  Keep options off if evidence is inconclusive.

### WP2R.13 — Evaluate agent control of model request parameters

**Branch:** `dev/wp2r.13-model-request-controls`

Backlog, release unassigned ([#178](https://github.com/mrYush/hint/issues/178)).
This package complements the instruction preset backlog and WP2R.11–WP2R.12.

In the December TBLite experiment with Hint 0.4.3, explicit zero temperature and an omitted temperature field each produced six full solves in 13 matched pairs.
Each setting solved two cases the other missed.
Long runs of identical tool results occurred in five of those pairs at zero temperature and in none with temperature omitted.
Test whether the agent can choose the next request settings to recover additional full solves.

- [ ] Trace one request from user configuration, provider profile, CLI or RPC and the benchmark harness through the agent loop, `agentapi.ChatRequest`, provider adapter and gateway to the outbound API payload.
  Record where each setting originates, which layer can override it, what the agent can currently see in its context or tools, and how the user can inspect the effective settings.
- [ ] Compare ways to expose supported controls to the agent, including a compact on-demand tool and a choice of named presets.
  Measure schema and context overhead and document when the agent sees current values, allowed ranges, user locks and the result of its last change.
- [ ] Design an opt-in change for the next model call with a defined lifetime and reset to the provider default.
  Start with temperature and assess support for top_p, thinking or reasoning effort, and output-token limits per provider and model.
  Distinguish omission from explicit zero and handle incompatible settings, reasoning history, fallback routes and unknown gateway overrides.
  User choices, locked benchmark settings and hard budgets take precedence.
- [ ] Prototype the selected interface and verify the actual serialized requests with a recording provider, covering a successful change, reset, a locked setting and unsupported parameters.
  Record the requested and transmitted values and their sources without credentials or reasoning content.
- [ ] Compare adaptive selection with fixed zero and omitted temperature on held-out task families under equal model, budget and deadline conditions.
  Report paired full solves, gains and regressions first, then repetition, tokens, cost and elapsed time.
  Record a decision on shipping the option based on the results.

### WP2R.14 — Train and evaluate a small local decision model

**Branch:** `dev/wp2r.14-decision-model`

[Research epic #229](https://github.com/mrYush/hint/issues/229) can proceed alongside the P1 architecture in [WP2R.7](#wp2r7--evaluate-a-cpu-model-for-stop-or-continue-decisions).
Training and live integration do not gate v0.5.0.
Start with deciding whether to submit a candidate answer or spend one more bounded step checking it.
A scorer advises the core and never authorizes tools or changes a trust profile.

- [ ] **1. Choose benchmarks and freeze the evaluation protocol.**
  Inventory existing Terminal-Bench and TBLite trajectories and assess SWE-bench Verified plus additional task families for verifiability, coverage, cost and data rights.
  Reserve fresh task families for final evaluation and exclude Hint release holdouts from training, teacher prompts and tuning.
  Keep all variants, prefixes and repetitions of a task together.
  Publish the split policy, scorecard, collection gaps and pilot budget before new runs.
- [ ] **2. Evaluate existing solutions.**
  Reproduce the evidence-flip control from [#157](https://github.com/mrYush/hint/issues/157).
  Compare fixed rules, a Go linear classifier, the TinyBERT relevance baseline and a compact answer-coverage encoder.
  Record versions, licenses, language coverage, error slices, memory, cold start and warm CPU latency.
- [ ] **3. Build a versioned decision dataset.**
  Start with eligible benchmark logs and explicit opt-in traces only.
  Store the task, visible candidate, bounded evidence available at decision time, remaining budget, action and provenance under pseudonymous IDs.
  Keep later outcomes and verifier results in a separate label table.
  Exclude credentials, private paths, hidden reasoning and unrelated content.
  Review redaction and retention before any external processing.
  Deduplicate and validate the split manifest.
  Deliver a data card, schema and replayable exporter.
- [ ] **4. Label decisions and check teacher quality.**
  Ask a pinned frontier model to independently score support and completeness, recommend stop, continue or abstain, and cite evidence IDs.
  Record teacher and prompt versions.
  Compare judgments with tests, artifact checks and blind human review on a stratified sample.
  Flag conflicts and unobservable alternatives as uncertain.
  Never assume a successful run proves each earlier decision was optimal.
  Where feasible, replay matched stop and continue branches under equal budgets to measure the value of one more step.
- [ ] **5. Collect targeted additional runs.**
  Use gaps in the pilot to select new eligible benchmarks, models and seeds.
  Include premature stops, fully correct short answers, stale artifacts, loops, recoverable failures and correct work spoiled by further changes.
  Cap cost and runs in advance.
  Require approval before paid runs or sending private data to a teacher.
- [ ] **6. Fine-tune and refine the network.**
  Train a reproducible baseline, then compare separate and shared heads for support and completeness, feature ablations, teacher distillation and INT8 quantization.
  Pin tokenizer, training code, data versions and seeds.
  Calibrate thresholds and abstention on validation data only.
  Report quality and resource trade-offs on amd64 and ARM64, including a physical Pi 4.
- [ ] **7. Hand off a frozen candidate to [#157](https://github.com/mrYush/hint/issues/157).**
  Deliver the model card, eligible artifact checksums, license, inference contract, reference fixtures, per-family results and reproducible evaluation instructions.
  Start in shadow mode with no effect on user sessions.
  Compare ordinary Hint, rules only, and rules plus the model under matched budgets on unseen families with an independent verifier.

#### Acceptance criteria

- [ ] A clean run reproduces data preparation, splits, baseline comparisons and training from authorized inputs.
- [ ] The evaluation reports premature finishes, unnecessary continuations, abstention, calibration, paired full solves gained and lost, latency, memory and cost.
- [ ] Record a ship, revise or stop recommendation against predeclared thresholds.
  Only recommend optional integration for a net verified gain over both controls within device and premature-stop budgets.
- [ ] A negative result is documented with the same evidence.
  The deterministic path remains usable without weights or a helper.

## Outputs

- A code and architecture findings register with dispositions and links to the releases that shipped each fix.
- A product research note with dated sources, a competitor matrix, a trend radar and a stop-doing list.
- A reproducible quality and efficiency scorecard with separate `v0.4.0` historical and `v0.4.3` comparison arms and targets for the next selected feature release.
- A rewritten roadmap with scored packages, the next two releases in detail and the `2R` insertion recorded.
- A settled Adaptive Tuning Effect design and a roadmap home for its first stage.

## Non-goals

- A rewrite of the core or a general refactor without a finding behind it.
- Enabling experimental features without the paired decision in WP2R.12.
- Training or fine-tuning models for individual user personalization, or operating a cloud personalization service.
  [WP2R.14](#wp2r14--train-and-evaluate-a-small-local-decision-model) covers training and evaluating the shared stop-or-continue scorer on authorized data.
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
