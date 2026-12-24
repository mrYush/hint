# December 24 quality evidence

These anonymous tables reproduce the quantitative comparisons in the [quality review](../../review-2026-12-24-quality.md).
Run from this directory with Python 3.9 or later and standard shell utilities.

```sh
sha256sum -c SHA256SUMS
python3 reproduce.py | diff -u expected.txt -
```

The checksums cover the published tables, calculation script and expected output.
No network access, model calls, raw prompts, reasoning text or credentials are required.
The aggregates support recomputation of the statistics, while independent regrading and diagnosis of individual client errors require the original private artifacts.

## Paired tasks

[paired.csv](paired.csv) groups the December 24 paired export by cohort and task.
The arm order is Hint v0.4.3, Hint ae85625 and OpenCode 2.6.6.
Each row gives a cohort-local task index, repetition count, full solve counts and reward sums including partial credit.
The provider-default series omitted temperature and disabled thinking.
Keep only tasks with every repetition scored for all three builds after eligible technical replacements.
The TBLite panel excludes six ambiguous React grades and a task with no attempts.
The eight-task Terminal Bench panel excludes the position with two technical budget stops.
The separate nine-task sensitivity panel includes both independently graded zeros and repeats the eight primary tasks.
Never pool these two panels.

Divide each arm's totals by the sum of repetitions.
Compare solve counts within each task and retain ties in the rate denominator.
For the label-swap test, assign either sign to the entire within-task difference with equal probability.
For the sign test, replace each nonzero difference with its sign first.
Count assignments with an absolute sum at least as large as observed, including equality, and divide by all assignments.
The script accumulates counts by attainable sum without enumerating individual assignments.
These historical two-sided tests are exploratory.

## Historical ranking

[ranking.csv](ranking.csv) counts each four-way full-credit pattern on task and repetition pairs shared by both dates.
Use December 14 and December 24 Hint v0.4.3 and OpenCode outcomes, excluding the one missing historical Hint reward.
Multiply each binary indicator by its position count and sum across patterns.
The 185 positions measure the change in observed ranking across deployments.

## Hub diagnostics

[hub.csv](hub.csv) groups ledger rows from `hub-replay10-20261224` by arm, verifier outcome and recorded exit reason.
A and B use v0.4.3 with replay off and on respectively.
C and D use ae85625 in the same order.
E uses OpenCode 2.6.6 with its own replay behavior.
Each arm has ten tasks twice after linked replacements.
Exclude technical originals from solve denominators and retain their input and output charges in total usage.
A client error may still leave a passing submission.
The missing-history counts describe stopped attempts, with one rejected continuation per affected attempt.
