# Offline benchmark streaming relay

[Issue #200](https://github.com/mrYush/hint/issues/200) concerns the experiment adapter.
The original Hub controller waited for EOF before writing one reply over SSH, which made a slow body look like late headers to Hint.

## Reproduce locally

Use Go from go.mod and Python 3.11 or newer.
The tests need only loopback sockets, a writable Go cache and the existing Hint build dependencies.
No Docker daemon, Hub account or saved client profile is needed.

```sh
mkdir -p .tmp/relay-check
go build -o .tmp/relay-check/hint ./cmd/hint
go build -o .tmp/relay-check/relay ./scripts/benchmark-relay
python3 -m unittest discover -s scripts/benchmark-relay -v
python3 scripts/benchmark-relay/fixture.py .tmp/relay-check/hint .tmp/relay-check/relay --full
```

Omit `--full` for a short smoke test.
The full fixture runs three isolated Hint processes in parallel with the default 60-second response header timeout.
It stops the negative controls after the first cancellation to avoid sending retries upstream.
The separate regression suite exercises retries on the same relay.

| Local control on 2026-12-26 | First downstream body flush | Client exit | Upstream attempts | Usage receipts |
|---|---:|---:|---:|---:|
| Buffered until EOF | None | 1 | 1 | 1 |
| Early headers, 14 keepalives and a 70-second body | 5 ms | 0 | 1 | 1 |
| Headers withheld for 70 seconds | None | 1 | 1 | 0 |

The successful client finished in 70.07 seconds.
The buffered control still incurred a synthetic charge after the client disconnected.
Timings vary by machine.
The controller measures upstream header latency from exchange start and first body latency from header receipt.
The relay measures its first successful header and body flushes from dispatch to the controller.

## Integration and accounting

The Go process listens only on loopback and accepts the trial credential on the chat completion route.
The controller validates the model and tools, selects a fixed upstream and adds the actual credential outside the container.
All arms use the same stream protocol and header allowlist.
HTTP framing is regenerated locally.
Each request owns the stdio pipes until the relay acknowledges its terminal frame.
A complete SSE `[DONE]` record ends the exchange without waiting for HTTP EOF.
If the relay confirms that it flushed every response byte, a client close at `[DONE]` preserves the stream outcome, including `missing_usage` and `incomplete_usage`.
Each frame write has a 15-second limit and the acknowledgement wait has a 20-second limit, both capped by the remaining task deadline.
Discard a stalled relay instead of reusing a partially written frame.
Cancellation shuts down the upstream socket and the relay drains the old exchange before a retry.

The controller reads at most 64 KiB per block and limits unfinished SSE lines to 1 MiB, total replies to 128 MiB and error bodies to 64 KiB.
Replay comparisons use in-memory hashes of both supported reasoning spellings.
The ledger reserves once per upstream attempt, replaces cumulative usage snapshots within that attempt and retains valid receipts on interrupted responses.
An incomplete snapshot keeps the reservation open until a later valid snapshot settles it, even when an earlier counter was complete.
Unresolved attempts keep their reservation and prevent publication of a complete token total.
Transport failures make the trial technical while the original verifier reward and exception remain available separately.

## Context reservation control

[Issue #218](https://github.com/mrYush/hint/issues/218) covers Terminal Bench `cad-model` attempt 11 with Hint `180df0d` on 2026-12-28.
The shared ledger entry 5939 and the trial request log both show HTTP 200, a tool-call finish, no provider error and a relay stop at 258,341 total tokens.
The reservation was 256,000 tokens, leaving a 2,341-token overrun.
Neither record nor the remaining trial artifacts contain the original component counts.
The previous successful request used 253,242 input tokens and 1,420 output tokens, including 1,366 reasoning tokens.
The largest observed completion across the 126 earlier successful requests was 4,422 tokens.
That earlier input alone would cross Hint's new 251,904-token input ceiling for this window, so the new policy would intervene earlier.
The available evidence cannot establish whether the next request could have been reduced enough or whether the provider was near its own limit.

Run the offline HTTP control from the repository root with `python3 -m unittest discover -s scripts/benchmark-relay -p test_forwarding.py -k over_budget`.
The synthetic receipt combines 255,000 input tokens (200,000 cached) and 3,341 output tokens (3,000 reasoning).
It reproduces the observed total without estimating the missing counts.
On 2026-12-29 the [Hub model catalog](https://hub.api-bar.online/models/v1/models) returned `max_model_len=262144` for `deepseek-v4.1-flash` with no separate input or output cap.
The synthetic prompt leaves 7,144 tokens within that length and the synthetic completion fits with 3,803 tokens to spare.
The successful 4,422-token completion provides an observed lower bound on supported output.
The catalog describes the deployment at inspection time and cannot prove which limits applied to the original request.
The [direct DeepSeek model table](https://api-docs.deepseek.com/quick_start/pricing/) lists a 1M context and a 384K maximum output for Flash, but those limits apply to a different endpoint.

The relay saves available counters before enforcing the reservation, stops admission and charges the full confirmed total once.
Cached input and reasoning are subsets of the input and output counts.
When the prompt total is absent, the relay reconstructs it from a complete pair of cache-hit and cache-miss counts using the ledger's rule.
An unresolved request continues to hold its reservation against the shared budget.
Keep the existing budget and reservation in place until the gateway's limits and real usage are verified.
A reservation checks admission and cannot cap an in-flight completion.

## Replay diagnostics

For [#202](https://github.com/mrYush/hint/issues/202), run the offline tests above with replay enabled and disabled.
Within a trial, identical normalized provider payloads share a logical request number.
The controller compares assistant messages to observed tool responses by the complete group of tool call IDs.
It retains hashes in memory only.
A completed flush does not identify which response the client retained.
A disconnect remains a transport event and every upstream attempt keeps its own receipt or reservation.

`mismatches` counts logical requests with at least one confirmed difference.
`missing_traces`, `unexpected_traces` and `unequal_traces` count individual differences within those requests.
`reasoning_replay_attempts` counts physical attempts carrying reasoning, including retries and interrupted exchanges.
`opportunities` counts logical requests with at least one linked nonempty upstream trace.
Of these, `reasoning_replay_requests` counts requests sending reasoning for at least one such turn.
This measures replay presence, while the difference counters measure fidelity.

A retained suffix can be compared after compaction.
`compactions` counts distinct confirmed cuts by the first retained tool group.
`compacted_requests` counts logical requests retaining such a shortened history, including later extensions.
Absent, ambiguous or inconsistent links contribute to `unknown_traces` and cannot establish a mismatch.
A request with only uncertain comparisons has a null `match`.
The original December 24 totals of 87 (A) and 131 (C) in scored trials are ambiguous because the old evidence lacks these links.
The summary reports old mismatch flags separately as `legacy_ambiguous` and leaves original evidence intact.

Keep `client_exit`, `client_reason`, `timed_out`, `verifier_solved`, `verifier_exception` and `reward` alongside the trial status.
A confirmed relay deadline sets `timed_out` even if an exception prevented the launcher from returning client metadata.
A socket timeout alone does not establish that the task deadline expired.
Trials 026-a and 080-a both had client exit 143 and a passing workspace.
A technical trial retains its verifier result even when excluded from scoring.

## ARM runtime preflight

[Issue #203](https://github.com/mrYush/hint/issues/203) arose when a paid MLflow launcher dropped two bindings that the offline reference had used.
The controller and the remote Docker executor both use [arm_runtime.py](arm_runtime.py).
The reference, diagnostic and paid paths select the pinned task image and derive the same task requirements.
Ordinary Hint tasks need only the client and relay.
OpenCode uses its standard ARM libraries unless the task supplies a dedicated runtime.
The batch 9 audit checks client-specific flags in attestations with a task identity.
Historical attestations without a `task` field recorded only task flags because the executor added OpenCode mounts separately.
The MLflow, Java and Python setup tasks use the qualified library directory and loader, with the original Java or Python environment where required.

Before Docker starts, the executor checks the proposed flags, ARM64 host, pinned Linux amd64 image and ARM64 ELF headers for the executables and applicable loader.
After creation it compares the actual image, read-only bind sources and destinations, and required environment against the specification.
The launcher still checks isolation, limits, binary hashes, client version and offline dependencies before starting inference.
A runtime mismatch fails setup before any model reservation.
The Hub, TBLite and Terminal Bench launchers record the task, failure phase (controller or executor) and failed dependency in `setup-error.json`.
The executor returns a structured mismatch so the controller never parses SSH stderr for evidence.
The Hub dispatcher records a technical outcome without a reward.
The caller cleans up by container name even if inspection fails.
Do not edit earlier grades or replacement links when repeating qualification.

Run `python3 -B -m unittest discover -s scripts/benchmark-relay -p test_arm_runtime.py` for portable controls with a fake Docker executor.
On 2026-12-27 the offline launcher on the ARM64 host passed setup for Hint 0.4.3, Hint f415adb and OpenCode 2.6.6 on both `breast-cancer-mlflow` and `csv-json-jsonl-merger`.
With the MLflow flags deliberately omitted, all three configurations failed before container creation.
The separate empty MLflow reference control returned reward zero without a verifier exception.
Repeat these controls on the selected host whenever images, clients or runtime dependencies change.

## Queue recovery

[Issue #204](https://github.com/mrYush/hint/issues/204) interrupted five healthy workers when three unrelated setups failed.
The [shared controller](dispatch_queue.py) reserves at most eight slots, including containers still starting and other running Hint containers.
After a technical failure it waits for another active result before refilling slots, or admits a single probe if no workers remain.
Three consecutive technical failures pause automated admission.
The supervised pilot keeps its stricter limit of one technical failure or a failed replay or receipt check.

During `draining`, active trials retain their original deadlines, model reservations, external grading and cleanup.
The last worker leaves the queue `paused`.
An explicit `pause` file, unsafe isolation, failed cleanup, credential errors or a ledger stop still block new model turns immediately once detected.
Every paid reservation checks the operator pause file under the ledger lock, even between controller polls.
Container isolation checks take precedence over missing runtime dependencies.
Inspect `status.json` for `pause_reason`, `recovery`, active trials and the pending count within the current stage.
The queued count also includes later supervised stages.

Before restarting, correct the cause, repeat the affected offline controls, reconcile held reservations and confirm cleanup.
Clear an explicit stop only after review.
Restart the same frozen schedule under its queue lock.
Recovery checks the request count, receipt count and total tokens against the ledger before publishing any results or admitting work.
Incomplete evidence or ledger activity for a missing trial directory blocks recovery.
The publisher deduplicates by trial ID and keeps the original timestamps, usage and grades.
Only explicitly approved schedule entries with a new trial ID and a unique `retry_of` link to a settled technical attempt qualify as replacements.
A graded failure never triggers an automatic retry.

Run `python3 -B -m unittest discover -s scripts/benchmark-relay -p test_dispatch_queue.py` without a provider or Docker.
The fixture synchronizes five workers after their first receipts, fails three setups and checks the second turns, grading, cleanup and restart.

## Launcher installation

The historical launcher lives outside Git.
`adapter.patch` records the changes to the December 24 Hub diagnostic and its shared remote driver.
Apply it once at the repository root only if the matching local files are still unmodified.
Apply `runtime.patch` second to the matching local workspace with the December 27 diagnostic, reference controls and Terminal Bench launcher.
If the streaming adapter is already installed, start at the runtime patch.
The second patch updates some of the first patch's lines.
Check the runtime patch before applying `queue.patch` to the launchers with UTC start and finish timestamps.
The queue patch updates the same remote setup code and both Hub dispatchers.
Use `git apply --reverse --check scripts/benchmark-relay/queue.patch` to verify the final queue installation.

```sh
git apply --check scripts/benchmark-relay/adapter.patch
git apply scripts/benchmark-relay/adapter.patch
git apply --check scripts/benchmark-relay/runtime.patch
git apply scripts/benchmark-relay/runtime.patch
git apply --check scripts/benchmark-relay/queue.patch
git apply scripts/benchmark-relay/queue.patch
GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -trimpath -o .tmp/relay-check/relay-stream-v1 ./scripts/benchmark-relay
sha256sum .tmp/relay-check/relay-stream-v1
```

Before a fresh run, stage that binary as `relay-stream-v1` beside the old relay on the ARM64 host and set `HINT_BENCH_RELAY_SHA256` on the controller to the local build digest.
The launcher checks the read-only mount against that digest and requires the stream-v1 greeting.
Leave the old relay in place for historical controls.
Repeat the offline checks through the actual container launcher for each binary with networking disabled before admitting paid traffic.

## Fresh paired comparison

Freeze a new series ID, output directory, schedule, ledger and evidence tree.
Keep the original Hub grades and attempts immutable.
Use the same ten tasks and two repetitions in clean workspaces with balanced order, pairing by task and repetition.
Pin Hint 0.4.3, the candidate commit and OpenCode 2.6.6 by digest, along with images, model fingerprint, thinking, replay settings, omitted temperature, token limits, task deadlines and verifier versions.
Run all arms through the streaming relay with at most eight containers and the same resource limits.
Complete the applicable [restart checks](../../docs/plan/phase-2r-review.md#benchmark-restart-checklist), including retry-aware replay diagnostics, before the paid comparison.

Report paired solved counts, discordant pairs and mean reward first.
Break out transport interruptions, missing receipts and verifier errors before reporting tokens and latency.
Link technical replacements to their original trial IDs and report all billed attempts.
Keep targeted reruns of multi-labeller, playing-card-recognition and monorepo-changelog-cli in a separate diagnostic series.
These exposed tasks cannot establish release performance on unseen work.
