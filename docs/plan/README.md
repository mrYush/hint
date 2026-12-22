# Planning conventions

This directory holds the detailed development plan for `hint`.
The top-level roadmap lives in [`../../PLAN.md`](../../PLAN.md).

For shipped behavior, use the [CLI guide](../../README.md), [RPC reference](../rpc.md), [workspace guide](../workspaces.md) and [Harbor guide](../../integrations/harbor/README.md).
The [code-map contract](../../internal/repomap/README.md) lives with its implementation.
The [Phase 2 and 2R register](phase-2r-review.md#phase-2-and-2r-decisions) tracks remaining work and release candidates.
The Phase 0 and 1 files retain dated delivery decisions and follow-ups, including the open completion evaluation in Phase 1.

## Structure

| File | Contents |
|---|---|
| [Shell sandbox design](shell-sandbox-redesign.md) | WP2.14 native backends, file exchange, migration and qualification |
| `why-hint.md` | Why the project is worth building: the claims it rests on, what they cost, and the conditions that would end it |
| `architecture.md` | Core architecture, package layout, key interfaces, platform/provider matrices |
| `subscription-access.md` | Design spike: how a subscription-gated model credential can be made useless outside the product (Q9, WP7.6) |
| `repo-map-evaluation.md` | WP2.2 manual device/model evaluation: reproducible Pi 4 and 8k/32k runs, paired baselines, process-family resource accounting and explicit unmeasured gates |
| `phase-2r-review.md` | [Phase 2 and 2R decision register](phase-2r-review.md#phase-2-and-2r-decisions), post-release audit, product research, scorecard and release recommendations |
| `phase-0-mvp-cli.md` … `phase-7-feature-store.md` | One file per roadmap phase: goal, work packages, task checklists, acceptance criteria |
| `adaptive-tuning.md` | Design spike: the Adaptive Tuning Effect (Q12) — terminology, signals, preference model, guardrails, metrics and evaluation for local in-context adaptation |
| `sandbox-harness-comparison.md` | Dated WP2.14 research comparing ten agent harnesses and execution layers, before the native sandbox decision |
| `shell-sandbox-redesign-proposal-2026-12-12.md` | Historical direct-workspace proposal and qualification questions, superseded by the native sandbox decision |
| `risks.md` | Cross-cutting risks and mitigations |
| `review-2026-09-28-go-practices.md` | Go-practices audit of `release/v0.2`: release blockers, must/should/nit findings with locations and fixes, the issue list they map to |
| Design spikes | Files that settle one question on paper before code: `Status: Design spike`, a Q number in `PLAN.md` instead of a branch, the alternatives and their price. Today `subscription-access.md`, `delegation.md` and `adaptive-tuning.md` (Q12) |
| `evidence/pi-4-20261011-105151/` | Recorded Pi 4 `pi-bench` (commit `b2aee40`) that is the linux/arm64 hardware record for `v0.2.0`. Not a product guide |
| [`evidence/wp2.2-remediation-20261107/README.md`](evidence/wp2.2-remediation-20261107/README.md) | WP2.2 remediation dispositions, local commits, final source verification and the v0.4.0 release verification gate |
| [`../raspberry-pi-4-4gb.md`](../raspberry-pi-4-4gb.md) | Product guide: offline fallback on Pi 4 4 GB — devices, use cases, why `llama-server`, launch recipe |

Product documentation under `docs/` is limited to launch instructions, examples, rationale for chosen solutions, device coverage, and use cases.
Chronological field / incident logs for a later article are kept out of this index and are not part of the product doc set.
Completed spikes keep their accepted decisions in the owning phase file; an unfinished evaluation stays with the work package it gates.
Keep each evidence run's results, methods and review dispositions together in its summary or README, with raw measurements and executable reproduction helpers beside it.
Keep separate documents for active contracts, user workflows and unresolved designs with substantial unique content.

### Design spikes

A question that is answered on paper before any code — a design spike — gets a file here once its row in `PLAN.md` is no longer enough.
The file carries `Status: Design spike`, the Q number it settles, the alternatives considered and what each costs; it has no branch and no checkboxes, because there is no work package yet.
`subscription-access.md` (Q9, WP7.6), `delegation.md` (Q11, [WP2.15](phase-2-memory-mcp.md#wp215--delegate-independent-checks-to-local-hint-workers)) and `adaptive-tuning.md` (Q12, accepted 2026-12-06 with implementation deferred beyond v0.6) are the existing examples.
When work starts, the spike becomes a work package with a branch and the status moves to that branch; until then the Q row in `PLAN.md` is the only status, and a spike with no file remains a Q row.

## Source of truth and issue tracking

- **Files here are the source of truth** for scope and status.
  GitHub Issues mirror the work packages of the *active* phase (one issue per work package, titled `[Phase N][WPx.y] Title`) for day-to-day tracking and discussion.
- For a work package, the issue body repeats the branch line from the phase file, and the pull request body carries `Closes #N`.
  GitHub closes the issue only when the PR merges into the default branch; this repository's default branch is `main`, so a `develop` merge does not close it.
  Carry `Closes` on the release PR to `main`, or close the issue after the `develop` merge.
  Use `Refs #N` for a partial PR.
  The templates are [`work-package.md`](../../.github/ISSUE_TEMPLATE/work-package.md) and [`pull_request_template.md`](../../.github/pull_request_template.md).
- When an issue closes, tick the corresponding checkboxes in the phase file in the same PR (or a follow-up docs commit).
- When scope changes in a discussion or issue, port the decision back into the phase file — an unmerged decision does not exist.

## Status legend

Phase files mark each step with one of two markers:

- `- [ ]` — not started
- `- ✅` — done
- Append `(blocked: reason)` to a task that cannot proceed.

GitHub counts only `- [ ]` and `- [x]` in its task-list progress; the ✅ marker is this repository's convention, so the progress bar shows the done steps as unchecked.

**Branch per work package.**
Every `### WPx.y` heading is followed by a ``**Branch:** `dev/wpx.y-<short-name>` `` line, assigned when the work package is written down, before work starts (naming per CONTRIBUTING "Git workflow").
The work package's status is read from that branch, not from a separate field: no such branch — not started; branch exists — in progress; branch merged into `develop` — done (append **done** to the heading with the merge date; this may be automated on merge).
One work package — one branch; do not bundle small packages into a shared branch, merge them quickly instead.
Checkboxes inside the package remain the step-level view.

**Exception: scope that grew inside one branch.**
A branch that, while in progress, came to carry work beyond its package (another feature the package turned out to need, or the plans of later packages) may be merged as one PR instead of being split after review has started.
Three conditions: the extra scope is in the host package's checklist, so the phase file shows what was delivered where; the PR description has a scope note naming the exception and why splitting was not worth it; and the phase file records the exception under the package.
Later packages still get their own branches; the exception is for scope found on the way, not a way to plan two packages into one branch.

Each phase file header carries a status line: `Planned` → `In progress` → `Released vX.Y`.

## Work package numbering

`WP<phase>.<n>` — e.g. `WP0.3` is the third work package of Phase 0.
Numbers are stable once assigned; new packages get the next free number even if inserted logically earlier.
