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

## Launcher installation

The historical launcher lives outside Git.
`adapter.patch` records the changes to the December 24 Hub diagnostic and its shared remote driver.
Apply it once at the repository root only if the matching local files are still unmodified.
Use `git apply --reverse --check scripts/benchmark-relay/adapter.patch` to check an already wired checkout.

```sh
git apply --check scripts/benchmark-relay/adapter.patch
git apply scripts/benchmark-relay/adapter.patch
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
