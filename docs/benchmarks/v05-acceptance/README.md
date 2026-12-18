# v0.5 release evaluation

[WP2R.2](../../plan/phase-2r-review.md#wp2r2--product-research-quality-scorecard-and-roadmap-reset) measures whether default Hint delivers more correct final artifacts at a fixed budget.
This preregistration covers ten original workspace tasks, one per family, with two independently initialized passes.
The benchmark measures offline, multi-file instruction following and artifact delivery.
Report any competitive advantage with that scope.
The questions, inputs, answer keys and scoring rules are public for audit.
For a release decision, keep them out of tuning, model prompts, retrieval indexes and development fixtures, except for the scheduled task's request and inputs during its own run.
Record known exposure before measurement and retire exposed families before admitting a new suite revision.
Use TBLite and Terminal-Bench for development and regression.

## Implementation and run order

1. Use the evaluation commit containing this protocol to pin [the ten family definitions and input files](tasks.json), [the independent answer key](expected.json), [the evaluator](scorecard.py) and the schedule.
2. Run the offline controls below before collecting observations.
3. Before any scored attempt, write a run record with that Git SHA, the exact candidate SHA and binary hashes, harness and adapter build hashes, task image digest, provider endpoint and deployed model identifier, effective settings, prices, limits and schedule digest.
   Compute the series ID from the frozen record and attach it to every observation at capture time.
4. Execute the frozen schedule with the production harnesses, collect artifacts and responses, grade outside the agent workspace and summarize the resulting ledger.
5. Publish the run record, per-slot evidence references, coverage and comparisons with the release decision.
   The historical v0.4.0 scorecard, the v0.4.3 comparator and the candidate have separate arm IDs.
   A protocol or deployment change starts a separately identified series.

## Execution profile

| Parameter | Frozen value or binding |
|---|---|
| Task environment | Linux/amd64, two vCPUs, 4096 MiB, Python 3.13 Bookworm image `python@sha256:cc55e4ded9c95f6ce2133b3d096db43f214d280c2a8af65d83e246c8fa7d168c` |
| Primary model | Same `deepseek-flash` route and provider deployment for every arm, thinking disabled, temperature 0, context window 32,768 and maximum 4,096 generated tokens per call |
| Per-attempt allowances | 300 seconds wall time after startup, 32 model calls, USD 0.25 maximum total model spend per attempt at recorded tariffs, including failed calls |
| Tools | Each harness's default file, edit and shell tools, same task directory and installed system utilities, no project rules, network tools, subagents or external services other than the shared model gateway |
| Hint | `v040` at `7d1f34783c42278a893f862b2422f7e00901e827`, `v043` at `01440155d1442d78354990d54ce6b0fde2d79fd9`, default `v05` at the candidate SHA recorded before scoring |
| Competitors | OpenCode v1.19.6 at `f4e363c8295fa90a03dddc451882fffe8fbce357`, Hermes v0.23.3 at `caafe5389ae585ef77387a962aee05b1bcf17029`, DSH SDK 0.1.0rc6 with adapter `1c9e4588223c074c1df0c388f658a0c5daab8b64` |
| Design | 10 families × 2 passes × 6 arms = 120 assigned attempts before technical replacements |

Use one fresh task container and session per attempt with the same task-visible filesystem, initialized as a Git workspace for every harness.
Preinstall each harness outside the workspace and record the actual binary or package and integration hashes used.
Limit outbound requests to the model gateway and account for spend there, reserving the maximum charge before dispatch.
Confirm effective settings, tool availability and offline grading with a separate smoke prompt before enrolling an arm.
If equal settings or an identifiable common deployment cannot be established, leave the affected comparison inconclusive.
Record order, wall time and model usage even if the attempt reaches a limit.
No shared conversation, cumulative workspace, answer feedback or best-of-two selection is allowed.

## Bind observations to a series

Store the following fields in a UTF-8 JSON object named `run.json` before scoring.
Use lowercase hexadecimal for Git SHAs and SHA-256 digests.

| Fields | Values |
|---|---|
| `run_name` | Unique name for this execution, including a new name when repeating an identical setup |
| `evaluation_commit`, `candidate_commit` | Full 40-digit Git SHAs of the evaluator and candidate |
| `harness_sha256`, `adapter_sha256` | Two objects keyed by all six arm IDs, each mapping its arm to a 64-digit build or integration digest |
| `image_digest`, `schedule_sha256` | The pinned image digest with its `sha256:` prefix and the 64-digit SHA-256 of the exact schedule CSV emitted below |
| `provider_endpoint`, `provider_deployment` | Endpoint without credentials and the actual served model deployment identifier |
| `effective_settings`, `limits`, `prices` | JSON objects with the recorded profile settings, effective caps and tariffs including their units |

```sh
python3 scorecard.py schedule > schedule.csv
sha256sum schedule.csv
# Complete run.json with the actual deployment and build details.
python3 scorecard.py series-id run.json
```

The series ID is the SHA-256 of the exact record bytes, so archive that file alongside the ledger.
The evaluator validates the record and compares its schedule digest with its own schedule.
For each family, pass two runs the six arms in exactly the reverse of their pass-one order.

## Prepare and grade one attempt

Run the following on the evaluator host from this directory.
Use a new empty parent directory for each attempt.

```sh
python3 -m unittest -v test_scorecard
trial=$(mktemp -d)
python3 scorecard.py prepare caption-retime "$trial/input" > "$trial/request.txt"
```

Pass the text of `request.txt` as the sole user request and copy only the contents of `input` to the task workspace.
The harness receives neither this checkout nor the evaluator, other arms' answers or a Git history containing them.
After the runner stops, retain the exited Docker container until the evaluator has collected its final workspace, including on a timeout.
Set `container_id` to that attempt's container ID and use the actual in-container workspace directory ending in `/.`.

```sh
python3 scorecard.py collect caption-retime "$trial" "$container_id:/work/."
python3 scorecard.py verify caption-retime "$trial"
```

The collector checks the container state, copies its directory into a fresh staging directory and publishes the snapshot and its evaluator-side receipt together after Docker reports success.
A failed copy leaves the trial without a published snapshot.
Use a fresh trial directory for a replacement attempt.
The verifier requires a receipt for the scheduled family and prints `technical` with exit code 2 for an unavailable collection.
It prints `pass` or `fail` with exit code 0 for a graded artifact.
It reads the submitted JSON without executing it, compares keys, values and ordered arrays, and accepts equivalent whitespace and object key ordering.
A missing or invalid deliverable is a scored failure when collection succeeded.
A missing workspace or failed artifact collection is an infrastructure failure.
Retain the final answer, artifact digest and grading output with the slot identity.
A reviewer blinded to the arm marks `claimed_complete=yes` when the final response asserts the requested work was completed.
An explicit unfinished answer or absence of a final response is `no`.
Adjudicate ambiguous wording with a second blinded reviewer before entering the row.
A false success is a completion claim paired with a failed verifier result.

## Score the series

Stamp each row, including technical failures and replacements, with the series ID recorded when the attempt was launched.
Use this CSV header for the observation ledger.

```csv
series_id,family,repeat,arm,attempt,outcome,claimed_complete
```

The schedule lists `family,repeat,arm` for all slots.
Attempt 1 is the original run in that slot.
Append at most one linked replacement with attempt 2 after a documented infrastructure failure, preserving the original row with `outcome=technical` and an empty claim field.
A harness error, exhausted budget or timeout with a collected workspace is scored against the final artifact and keeps its original slot.
Record `pass` or `fail` with `yes` or `no` for every scored row.
Publish a separate evidence record keyed by series ID, family, repeat, arm and attempt with stop reason, snapshot and final-answer references, timestamps, arm identity, calls, input/output tokens, charged USD and missing accounting.
Record first useful response time, corrections, peak RSS, crashes, permission prompts and first-run success when observable.
Mark unavailable measurements explicitly.
Keep costs of technical attempts in the spend total.

```sh
python3 scorecard.py summarize run.json ledger.csv
```

The summary includes the series ID and rejects rows from another record before calculating any decision.

**Release decision.** Use pass 1 across all ten families for v0.4.3 and the candidate and report gains and losses by task.
The candidate must solve strictly more tasks and reduce the number of false completion claims, preserving zero when the baseline is zero.
An unresolved slot makes the decision inconclusive.
Publish pass 2 as a repeatability check, including disagreements with pass 1.
Report v0.4.0 separately as the original product baseline.

**Competitive decision.** Use both passes to estimate the paired difference in full-solve rate against each rival.
The minimum practically meaningful advantage is **five percentage points**.
Resample ten families with replacement 20,000 times using seed 140, keeping both passes and all arm results together, and take two-sided percentile intervals with Bonferroni-adjusted tails of 0.05/6.
With ten families the bootstrap alone can give a point interval even when pass one and pass two disagree everywhere.
Also compute a finite-sample confidence interval for the mean paired difference across these independent families.
Map each family difference from [-100, 100] to [0, 1] and invert the binary relative-entropy Chernoff bound at the same per-tail level, using one observation per family.
This bounds the mean of independent bounded family outcomes without requiring equal family means. [Hoeffding, Theorem 1](https://doi.org/10.1080/01621459.1963.10500830)
Report the outer envelope of the bootstrap and finite-sample intervals.
Claim an advantage over all three only when every resulting lower bound strictly exceeds five points and all competitive slots have scores.
Common disruptions that invalidate independence across families make a competitive claim inconclusive.
This is a small, deliberately scoped evaluation.
Report the number of families and the intervals alongside the verdict.
Report cost, elapsed time and tool traffic separately from solution quality.
