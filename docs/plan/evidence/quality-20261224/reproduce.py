"""Recalculate the December review from anonymous task and trial aggregates."""

import csv
from collections import Counter
from pathlib import Path

ROOT = Path(__file__).resolve().parent


def read(name):
    with (ROOT / name).open(encoding="utf-8", newline="") as stream:
        return list(csv.DictReader(stream))


def exact(differences):
    """Count both tails, assigning one sign to each whole task."""
    counts = Counter({0: 1})
    for delta in differences:
        if delta:
            updated = Counter()
            for value, count in counts.items():
                updated[value + delta] += count
                updated[value - delta] += count
            counts = updated
    observed = abs(sum(differences))
    return sum(n for x, n in counts.items() if abs(x) >= observed) / sum(counts.values())


def paired():
    rows = read("paired.csv")
    for cohort in dict.fromkeys(r["cohort"] for r in rows):
        group = [r for r in rows if r["cohort"] == cohort]
        total = sum(int(r["repeats"]) for r in group)
        print(cohort, len(group), "tasks")
        for arm in ("release", "candidate", "opencode"):
            solves = sum(int(r[arm]) for r in group)
            reward = sum(float(r[arm + "_reward"]) for r in group)
            print(f"  {arm}: {solves}/{total}, mean reward {reward / total:.4f}")
        if cohort == "TBLite":
            for arm in ("candidate", "opencode"):
                gaps = [int(r["release"]) - int(r[arm]) for r in group]
                signs = [(x > 0) - (x < 0) for x in gaps]
                print(f"  release vs {arm}: W/L/T {signs.count(1)}/"
                      f"{signs.count(-1)}/{signs.count(0)}, "
                      f"gap {100 * sum(gaps) / total:.2f} pp, "
                      f"sign p={exact(signs):.4f}, swap p={exact(gaps):.4f}")


def ranking():
    rows = read("ranking.csv")
    print("Matched historical positions", sum(int(r["positions"]) for r in rows))
    for arm in ("old_hint", "old_opencode", "new_hint", "new_opencode"):
        print(" ", arm, sum(int(r[arm]) * int(r["positions"]) for r in rows))


def hub():
    rows = read("hub.csv")
    for arm in "ABCDE":
        scored = [r for r in rows if r["arm"] == arm and r["outcome"] != "technical"]
        solved = sum(int(r["attempts"]) for r in scored if r["outcome"] == "solved")
        missing = sum(int(r["attempts"]) for r in scored if r["reason"] == "missing_reasoning")
        print(f"Hub {arm}: {solved}/{sum(int(r['attempts']) for r in scored)}, "
              f"missing history {missing}")
    for label, group in (("All", rows), ("Excluded", [r for r in rows if r["outcome"] == "technical"])):
        print(label, sum(int(r["attempts"]) for r in group), "attempts,",
              sum(int(r["tokens"]) for r in group), "tokens")


if __name__ == "__main__":
    paired()
    ranking()
    hub()
