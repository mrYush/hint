# Why the card task took so many requests

[Issue #201](https://github.com/mrYush/hint/issues/201) · 2027-01-01 · [Phase 2R](../../phase-2r-review.md#implementation-order-for-v050)

Hint spent most of the long successful runs investigating six PNGs before writing the answer.
In the second December 24 repetition, both Hint builds and OpenCode passed the offline verifier.
Hint used 101 and 122 distinct request positions with tools enabled, against five for OpenCode.
Estimated repeat traffic accounted for about 9% of each Hint bill.
Four later pairs with streaming and observed replay reproduced the direction of the gap with zero recorded retries.

**Decision.** Keep three experiments separate.

- Use the [four-build comparison](../../review-2026-12-24-quality.md#isolate-the-verification-instruction) to isolate the verification instruction from [#166](https://github.com/mrYush/hint/pull/166) across two historical runtimes.
- Compare early delivery against the baseline in arms B and A of [#177](https://github.com/mrYush/hint/issues/177), with image inspection fixed across arms.
- Test the [default image inspection skill](../../phase-2r-review.md#image-inspection-in-v050) on one vision-capable route with the verification and early-delivery settings fixed.

The evidence does not justify a blanket tool limit, treating similar Python snippets as identical calls, or attributing the difference to one change in Hint.

## Verified solves first

The December 24 Hub diagnostic assigned ten exposed TBLite tasks twice to each configuration.
A is Hint 0.4.3 and C is Hint ae85625, both with replay disabled.
E is OpenCode 2.6.6 with native replay.
The separate replay-on Hint arms hit the [history compatibility failure](../../review-2026-12-24-quality.md#separate-product-and-infrastructure-failures).
Use the 60 scored A/C/E attempts after linked replacements and keep the charges for excluded technical attempts in the [original ledger summary](../quality-20261224/hub.csv).

Each cell gives full solves and total receipted tokens for both repetitions.

| Task | A | C | E |
|---|---:|---:|---:|
| breast-cancer-mlflow | 2 · 626,202 | 2 · 790,766 | 2 · 386,009 |
| csv-json-jsonl-merger | 2 · 87,692 | 2 · 100,599 | 2 · 99,945 |
| db-migration-local-storage | 2 · 200,327 | 2 · 227,085 | 2 · 143,483 |
| etl_checkpoint_resume_bug | 2 · 302,903 | 2 · 640,478 | 2 · 216,071 |
| fix_async_worker_queue | 2 · 336,046 | 2 · 427,079 | 2 · 121,841 |
| jq-data-processing | 2 · 96,808 | 2 · 189,540 | 2 · 274,079 |
| monorepo-changelog-cli | 2 · 100,903 | 1 · 125,685 | 2 · 167,004 |
| multi-labeller | 0 · 97,629 | 0 · 71,355 | 2 · 2,542,477 |
| pandas-etl | 2 · 59,258 | 2 · 81,012 | 2 · 70,463 |
| playing-card-recognition | 1 · 9,004,626 | 2 · 19,414,637 | 2 · 76,513 |
| All 20 | 17 · 10,912,394 | 17 · 22,068,236 | 20 · 4,097,885 |
| Other 18 | 16 · 1,907,768 | 15 · 2,653,599 | 18 · 4,021,372 |

The card task accounts for 82.5% of A's tokens, 88.0% of C's and 1.9% of E's.
It explains 93.3% of the C minus A token difference, with one extra solve for C on that task.
All six Hint zeros coincided with response-header timeouts under the buffering relay, including both repetitions of multi-labeller for both builds, A's first card attempt and C's second changelog attempt.
A also had two client errors on db-migration-local-storage where the submitted work passed.
Keep the verifier outcome even on a client error.

The cost per solve divides all tokens and agent seconds in the indicated sample by the number of full solves.
This includes work spent on failed attempts in the first two rows.
The paired rows select identical task and repetition positions where all three passed, which conditions on success and removes timeout-shortened work.

| Sample | A tokens · seconds | C tokens · seconds | E tokens · seconds |
|---|---:|---:|---:|
| All 20 | 641,906 · 327.7 | 1,298,132 · 463.0 | 204,894 · 76.3 |
| Other 18 | 119,236 · 115.7 | 176,907 · 145.7 | 223,410 · 83.3 |
| 16 common passes | 562,074 · 225.0 | 894,728 · 288.4 | 91,342 · 34.3 |
| 15 common passes excluding cards | 117,849 · 75.0 | 168,930 · 100.1 | 94,599 · 35.7 |

OpenCode spent 2,542,477 tokens solving multi-labeller twice while both Hint builds stopped early.
This explains why the apparent cost ranking changes when comparing only commonly solved positions outside cards.

## Request accounting

A step here is one request position in the tool-enabled conversation, including its final answer or interrupted position.
Several tool calls can share a step.
Each OpenCode trace also starts with a tool-free request at depth zero with a different input size.
Its usage stays in the bill.

| December 24 trial | Grade | Agent s | Receipts | Steps | Estimated repeats | Repeat tokens | All tokens | Input at first / middle / last step |
|---|---:|---:|---:|---:|---:|---:|---:|---|
| A1 · 010-a-r1 | 0 | 1,246.791 | 51 | 47 | 4 | 248,677 | 1,779,171 | 2,878 / 32,682 / 53,792 |
| C1 · 007-c-r1 | 1 | 2,572.915 | 108 | 103 | 5 | 513,557 | 7,632,940 | 3,065 / 68,885 / 125,432 |
| E1 · 009-e | 1 | 14.129 | 5 | 4 | 0 | 0 | 34,039 | 6,452 / 8,700 / 9,574 |
| A2 · 056-a | 1 | 2,474.156 | 108 | 101 | 7 | 643,602 | 7,225,455 | 2,878 / 63,367 / 113,342 |
| C2 · 059-c | 1 | 3,113.093 | 129 | 122 | 7 | 1,044,967 | 11,781,697 | 3,065 / 84,686 / 164,973 |
| E2 · 057-e | 1 | 12.984 | 6 | 5 | 0 | 0 | 42,474 | 6,452 / 8,635 / 9,388 |

The old relay lacked request identity.
For these linear histories, group consecutive tool-enabled receipts at unchanged assistant depth, input count and tool count.
Count earlier receipts in each group as estimated superseded traffic and use its last receipt for the step.
The middle step uses zero-based index floor(steps / 2).
On every successful Hint card run this reconstructs the client's input, output and reasoning counters exactly.
A1 ended waiting for headers with 46 tool starts and no client usage summary, so its final step has no confirmed client acceptance.
Identical counts alone cannot prove identical payloads.
The historical mismatch counter cannot identify retries.

For A2 and C2, input alone was 95.0% and 96.1% of all tokens.
Even keeping only one receipt per step leaves 6,581,853 and 10,736,730 tokens respectively.
Each progressively longer context was billed repeatedly.
The input deltas include instructions, assistant messages and tool results, so they cannot measure tool output in isolation.

## Where the work went

| Trial | Tool starts | Shell starts | Shell previews mentioning PIL or cv2 | Output write ordinal | Visible shell checks of output |
|---|---:|---:|---:|---:|---:|
| A1 | 46 | 46 | 42 | — | 0 |
| C1 | 110 | 109 | 98 | 109 | 1 |
| E1 | 8 | 1 | — | 8 | 0 |
| A2 | 101 | 99 | 93 | 100 | 1 |
| C2 | 127 | 126 | 116 | 126 | 1 |
| E2 | 9 | 2 | — | 8 | 1 |

Hint's [terminal sink](../../../../cmd/hint/turn.go) logs starts with [120-byte argument previews](../../../../internal/shell/turn.go) and omits successful shell output.
The PIL and cv2 counts are lower bounds on commands mentioning either library.
Truncated prefixes cannot establish identical input files, repeated commands, redundant work or exact output sizes.
A2's single explicit file read targeted a sample text file.
Most visible Hint activity involved shell-based image analysis.

OpenCode completed one read of each of the six original paths in each card run.
The client recorded 428,688 decoded PNG bytes across those six results per run, separately from 872 and 980 bytes of tool output text in E1 and E2.
The client metadata does not establish what image content reached the model.
Hint's [chat converter](../../../../internal/provider/openai/convert.go) rejects image parts.
A controlled comparison would need to hold tool capabilities and input representation fixed before assigning the gap to a prompt or model behavior.

The check count uses shell previews mentioning the output file, including visible JSON readbacks.
Each successful December 24 Hint trial showed just one tool start after the observed write.
Only the final offline grade establishes correctness.
No intermediate workspace snapshots survive, so first valid solution time and avoidable work after success remain unknown.

## Independent observations with streaming and replay

All eight later attempts passed, with matching replay observed, zero transport failures and zero recorded retries.
The same card image and provider fingerprint were used.
Keep each date separate because builds, replay policy and relay behavior changed between series.

| Date and repetition | Hint / OpenCode | Requests | Tokens | Agent seconds | Hint / OpenCode token ratio |
|---|---|---:|---:|---:|---:|
| Dec 27 · 1 | f415adb / 2.6.6 | 19 / 5 | 429,949 / 34,514 | 172.713 / 20.756 | 12.46 |
| Dec 27 · 2 | f415adb / 2.6.6 | 31 / 7 | 1,140,835 / 54,052 | 399.885 / 49.761 | 21.11 |
| Dec 28 · 1 | 180df0d / 2.6.7 | 26 / 12 | 718,145 / 116,752 | 264.398 / 46.050 | 6.15 |
| Dec 28 · 2 | 180df0d / 2.6.7 | 33 / 8 | 720,079 / 65,170 | 254.630 / 55.380 | 11.05 |

The smaller gap persists with working replay, but these observations cannot isolate the effect of replay, the relay repair or a particular Hint commit.
A separate December 28 replay-off transport run was manually paused after 119 receipts and 7,825,642 tokens.
Exclude that technical stop from scored comparisons.
These exposed tasks support diagnosis only.

## Image inspection experiment for v0.5.0

The proposed built-in skill gives the model one instruction when the tool is available.

> When a question depends on what a local image shows, call `inspect_image` with its workspace path before writing image-analysis scripts.
> Use the returned image to answer the question and check any uncertain detail against the source.

For example, `inspect_image({"path":"data/cards/card_1.png"})` supplies the original PNG to the active vision-capable model on its next turn.
The adapter encodes the bytes as a Base64 data URL in an image part.
The model supplies only the path.

First use a synthetic image with a randomly chosen visible marker and a neutral filename to verify that the selected route can answer from pixels.
Confirm the exact bytes at a mock provider and record only counts and pass/fail in the study.
The historical OpenCode client events alone cannot confirm vision support on the Hub route.

Compare the same Hint binary with the skill disabled and enabled on the same verified vision route.
Freeze the model, reasoning replay, relay, instructions outside the skill, workspace fixtures, grader and allowances.
Use the six-card task for diagnosis, additional visual tasks for replication and text-only tasks to measure overhead.
Record first-attempt full solves, false success claims and tasks gained or lost before comparing shell calls, image submissions, billed tokens and agent time per solve.
Keep this comparison separate from the early-delivery experiment so either change can be evaluated independently.

## Early delivery experiment

Use the [WP2R.12 protocol](../../phase-2r-review.md#wp2r12--compare-early-delivery-and-loop-recovery-before-v050) for the A/B comparison under #177.
Keep the verification instruction identical in both arms.
Freeze the build, replay, streaming relay, provider fingerprint, tools and budget across arms.
Use fresh workspaces on the same image, 2 CPUs, 4,096 MiB, a 3,600-second limit, no container network and the same offline grader.
Compare the baseline with an instruction to save a candidate once the evidence supports every required field, then check it and continue only on a concrete discrepancy.
Keep the grader hidden and evaluate timestamped artifact snapshots offline.
Capture tool output byte counts, unchanged-read counts, request identity and time to first passing artifact without recording private content in the scorecard.
Measure full solves first across multiple task families, then tokens and seconds per verified solution.
Retain the change only if the planned quality gate passes.

## Offline reproduction

Run from this directory with Python 3.9 or later.

```sh
python3 -B -m unittest test_extract
python3 -B reproduce.py
```

[Trials](trials.csv) records December 2026 day, task, repetition, arm, version, verifier pass, header timeout, agent seconds, usage and UTC completion.
[Receipts](receipts.csv) preserves numeric counts per card request in trial order, including prior assistant depth and number of tools offered.
[Activity](activity.csv) contains client counters and tool observations, with blanks for unavailable measurements.
Keys combine the day, arm and repetition.
D identifies the replay-enabled Hint build on the indicated later date.
The synthetic check exercises an auxiliary request, two retries, a follow-up, and ambiguous or nonlinear histories.
The script reconciles the original totals against the published Hub counts, checks coverage and reconstructs the tables.
Reasoning counts are part of output and every receipt contributes input plus output once.

To audit the extraction, run `python3 -B /path/to/extract.py /path/to/.tmp/hub-deepseek` in an empty directory and compare the three CSV files.
The private inputs are the December 24 diagnostic, the December 27 replay pilot and the December 28 full queue.
The extractor checks receipts against trial totals and grades against verifier output.
For each card attempt it checks the trial and container identities, image, isolation, 2 CPUs, 4,096 MiB, 3,600-second limits, grader archive digest and replay policy.
The relay digest identifies the buffering build on December 24 and the streaming build on December 27 and 28.
The December 28 attestation also requires an explicit streaming flag.
The synthetic tests exercise all three formats and reject altered controls.
The model was deepseek-v4.1-flash with thinking enabled, a 256,000-token context, temperature omitted and fingerprint `vllm-0.35.0-tp8-9b365e02`.
