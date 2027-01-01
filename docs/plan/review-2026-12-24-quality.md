# What the December trials change for v0.5.0

Decision record for [WP2R.2](phase-2r-review.md#wp2r2--product-research-quality-scorecard-and-roadmap-reset), 2026-12-24.
Use known tasks to diagnose failures and reserve unseen families for the release decision.
The baseline change makes individual comparisons easier but cannot repair defects shared by both builds.

## Matched outcomes

Fractions count full verifier passes over matched attempts.
The reward row averages all scores, including partial credit.
The December 24 TBLite panel includes 93 tasks twice, while Terminal Bench has eight complete triples and one release success without a valid candidate counterpart.
The Hub study uses ten diagnostic tasks twice per configuration with DeepSeek v4.1 Flash, thinking enabled, a 256,000-token window and temperature omitted.

| Study | Hint v0.4.3 | Hint ae85625 | OpenCode 2.6.6 |
|---|---:|---:|---:|
| TBLite, provider defaults | 137/186 | 131/186 | 128/186 |
| TBLite mean reward including partial credit | 0.7780 | 0.7415 | 0.7291 |
| Terminal Bench | 1/8 | 1/8 | 1/8 |
| Hub, Hint replay off | 17/20 | 17/20 | — |
| Hub, replay configured | 2/20 | 3/20 | 20/20 |

On TBLite the release won 16 tasks, lost 10 and tied 67 against the candidate.
The two-sided sign test ignores win size (p = 0.327), while the exact paired label swap keeps the two repetitions together and uses the solve gap (p = 0.3794).
The release led OpenCode by 4.84 percentage points (paired p = 0.2237).
Neither comparison establishes superiority at 5%.
Across 185 positions shared with the earlier study, Hint and OpenCode moved from 119 versus 137 solves to 137 versus 128.
The OpenCode version, provider fingerprint and runtime changed together, so the reversal cannot identify a cause.

## Separate product and infrastructure failures

The Hub study recorded 100 scored attempts and eight replaced attempts, consuming 41,091,771 receipted tokens including 3,252,258 for the excluded attempts.
Keep the five configurations separate.
OpenCode used its own replay behavior and avoided the six header timeouts observed across the two Hint replay-off arms.

| Issue | Observation and next check |
|---|---|
| [#198](https://github.com/mrYush/hint/issues/198) | Each replay-enabled Hint build rejected a follow-up in 15 of 20 trials after complete tool responses with explicit zero reasoning usage. Reproduce with synthetic streams and keep missing or interrupted history distinct. |
| [#199](https://github.com/mrYush/hint/issues/199) | Check the actual follow-up payload through an explicitly configured gateway. Preserve unrelated provider defaults and user settings. |
| [#200](https://github.com/mrYush/hint/issues/200) | Forward headers before the slow body completes. Verify that genuinely late headers still time out. Rerun the six failures separately and establish a new paired baseline. |
| [#201](https://github.com/mrYush/hint/issues/201) | In one successful card-recognition repetition the two Hint builds made 108 and 129 requests versus six for OpenCode. Separate retries, repeated exploration, context growth and work after a valid answer. Report totals with and without this task. |
| [#202](https://github.com/mrYush/hint/issues/202) | Keep retry charges while matching history by logical request. Test an actual lost trace separately. |
| [#203](https://github.com/mrYush/hint/issues/203) | Verify architecture, loader and runtime mounts with the exact paid launcher before admission. |
| [#204](https://github.com/mrYush/hint/issues/204) | On repeated setup failures pause admission, let active jobs finish and resume only missing positions. Verify the local recovery in reusable tests. |

## Isolate the verification instruction

Compare synthetic prompts, schemas, payloads, permissions and filesystem behavior first.
Bisect deterministic failures with a repeatable failing test.
For model behavior, use ten diagnostic tasks twice on each of four builds for 80 attempts.

| Build | Runtime | Instruction from [#166](https://github.com/mrYush/hint/pull/166) |
|---|---|---|
| A | 0144015 | Original release prompt |
| B | 0144015 | Add only the verification instruction |
| C | ae85625 | Remove only the verification instruction |
| D | ae85625 | Original candidate prompt |

Freeze provider behavior and record any common transport or compatibility patches.
Compare B against A and D against C for the instruction, then C against A and D against B for other runtime effects.
If the instruction works differently across runtimes, investigate the interaction before porting it.
Test a length-matched neutral prompt separately to isolate wording from prompt budget.
Record findings under [#155](https://github.com/mrYush/hint/issues/155) without advancing the full built-in verifier into v0.5.0.

## Loop recovery

On December 21, the experimental build `1771e87` exhausted the turn limit on all eight sales CSV attempts across four configurations.
All four enabled reminders reached the model and no truncation retry fired.
This tests one task and says little about handling actual truncation.
OpenCode 1.19.6 wrote a script by the third tool action in both successful CSV trials.
A release Hint attempt applied an outlier rule twice and produced a wrong result despite writing the file.
Test early delivery together with checks of the requested method and preserve the last valid artifact.
Measure time to the first passing artifact only when intermediate snapshots can be independently scored.
Use the separate [WP2R.12 comparison](phase-2r-review.md#wp2r12--compare-early-delivery-and-loop-recovery-before-v050) for defaults.

## Release measurement

Use a new token-budgeted series for v0.5.0.
The [archived protocol](https://github.com/mrYush/hint/blob/ae8562546d9aeb63a83b1d72cd3f684eaad684e8/docs/benchmarks/v05-acceptance/README.md) documents a historical setup with temperature zero, thinking off, a dollar cap and older harness versions.
Reuse validated grading controls and retire exposed families.
Do not inherit those runtime settings or pool the old series with new results.

Keep three distinct identifiers in the release manifest.
Report `v040` (7d1f347) as historical product evidence, compare `v043` (0144015) with `v05` (the frozen candidate) and keep ae85625 for diagnostics.
If the historical build cannot run the selected profile, report the incompatibility separately.
Only `v043` and `v05` determine acceptance.

Before admission, publish a versioned manifest and bind every observation to its digest.
Require explicit numeric per-attempt and series token caps, output and context limits, model-call and time limits and a reserve for in-flight work.
Count all provider receipts, including failed requests and technical replacements.
Leave temperature omitted for every arm and pin the same thinking mode across arms.
Record the requested and effective replay policy, verify transmitted settings with synthetic tool turns and reject unsupported profiles before scoring.
Start a new series on any build, provider, pricing, profile or schedule change.

1. Verify the binary version and digest in every arm.
   The [Harbor pin](../../integrations/harbor/hint_harbor/baseline.py) at the release revision selects v0.4.2.
   Requalify the v0.4.3 adapter from [#138](https://github.com/mrYush/hint/pull/138) before using Harbor for the release comparison.
2. Freeze task-family exposure, images, independent verifiers, order, model fingerprint, context, thinking, replay, sampling, tools, deadlines, token caps and replacement rules.
   Validate positive and negative grading controls offline.
   Keep solutions and graders outside the agent workspace.
3. On Chandler allow at most eight benchmark containers including grading, with equal resources and no direct internet access.
   Route model calls through the controlled gateway.
   Refill free slots continuously, rotate arm order and reverse it in round two.
4. Save UTC timestamps, task, repetition, build, effective settings, client exit, failure reason, score, claims, loops, tool and model calls, elapsed time, token receipts and replacement links.
   Sum input and output once, report reasoning within output and cached input within input, and mark missing or estimated usage.
   Retain original charges and distinguish setup failures from client errors.
   Grade surviving submissions even after a timeout.
   Allow at most one linked replacement for a documented infrastructure failure.
   A missing deliverable after successful collection is a scored failure.
   A failed collection is technical and an unresolved first-pass pair makes release acceptance inconclusive.
   Blind the claim reviewer to the build and count a completion claim on a failed submission as a false success.
5. Score first attempts separately from repeats and report gains, losses and false claims under the [release criteria](phase-2r-review.md#release-decisions).
   Preserve portability, permission checks and the core/client boundary.

## Separate competitive study

First isolate OpenCode 1.19.6 versus 2.6.6 with Hint v0.4.3 on 40 tasks twice, separating 20 prior disagreements from 20 random controls.
Then assess stability on 93 known tasks over five fresh paired rounds.
The proposed confirmatory sample of 1,050 independent unseen families needs a new power and token estimate for the selected builds before scheduling.
Freeze one primary contrast, a practical margin and a two-sided 5% test before scoring.
Keep repetitions together by family and report paired 95% intervals.
For simultaneous claims against OpenCode, Hermes and DeepSeek Harness, use Bonferroni-adjusted tails of 0.05/6.
Retain the archived finite-sample safeguard by taking the outer envelope of the task-family bootstrap and finite-sample intervals.
Require complete paired scores and every adjusted lower bound above the frozen practical margin for a claim against all three.
Report a missing pair or a common disruption that breaks family independence as inconclusive.
A diagnostic win does not satisfy the release or competitive criteria.

## Evidence locations

The [sanitized tables and offline calculator](evidence/quality-20261224/README.md) reproduce the matched study, historical ranking and Hub totals from a clean checkout.

The local study archive contains the paired tables and ranking analysis in `.tmp/tblite-arm-trio-20261221/{PAIRED_RESULTS,REVERSAL_ANALYSIS}.md`, the Hub records in `.tmp/hub-deepseek/diagnostic/{RESULTS,DIAGNOSIS}.md` and the loop trials in `.tmp/continuous-hint/csv-recovery-20261221`.
The shared ledger is `.tmp/tblite-pilot/evidence/isolated/scorecard.csv`.
These local records are separate from the [historical published tables](https://github.com/mrYush/hint/tree/ae8562546d9aeb63a83b1d72cd3f684eaad684e8/docs/benchmarks).
