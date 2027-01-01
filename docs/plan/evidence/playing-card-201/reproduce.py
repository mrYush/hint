"""Recompute the #201 comparisons from numeric evidence with no model access."""

import csv
from collections import defaultdict
from pathlib import Path

HERE = Path(__file__).resolve().parent
CARD = "playing-card-recognition"


def rows(path):
    with (HERE / path).open() as source:
        for record in csv.DictReader(source):
            yield {k: int(v) if v.isdigit() else v for k, v in record.items()}


def totals(events):
    return tuple(sum(e[k] for e in events) for k in ("input", "output", "reasoning"))


def tokens(events):
    inputs, outputs, _ = totals(events)
    return inputs + outputs


def split(events):
    """Estimate superseded receipts only for the historical linear card histories."""
    retained, superseded, auxiliary = [], [], []
    for event in events:
        if not event["tools"]:
            auxiliary.append(event)
            continue
        if retained and event["prior"] == len(retained) - 1:
            previous = retained[-1]
            if (previous["input"], previous["tools"]) != (event["input"], event["tools"]):
                raise ValueError("ambiguous request at unchanged depth")
            superseded.append(retained.pop())
        if event["prior"] != len(retained):
            raise ValueError("nonlinear history")
        retained.append(event)
    return retained, superseded, auxiliary


def synthetic_check():
    # A separate tool-free request, two retries at depth zero and one follow-up.
    def event(prior, tools, prompt, output):
        return dict(prior=prior, tools=tools, input=prompt, output=output, reasoning=1)

    events = [event(0, 0, 9, 1), event(0, 2, 10, 4), event(0, 2, 10, 3),
              event(0, 2, 10, 2), event(1, 2, 20, 1)]
    kept, repeated, auxiliary = split(events)
    assert kept == events[3:] and repeated == events[1:3] and auxiliary == events[:1]
    assert tokens(events) == 70 and tokens(kept) == 33 and tokens(repeated) == 27
    for extra in (event(1, 2, 21, 1), event(0, 2, 10, 1), event(3, 2, 30, 1)):
        try:
            split(events + [extra])
        except ValueError:
            continue
        raise AssertionError("ambiguous or nonlinear history accepted")


def panel(trials):
    original = [r for r in trials if r["day"] == 24]
    tasks = sorted({r["task"] for r in original})
    index = {(r["task"], r["rep"], r["arm"]): r for r in original}
    assert len(index) == len(original) == 60 and len(tasks) == 10
    paired = {(task, rep) for task in tasks for rep in (1, 2)
              if all(index[task, rep, arm]["solved"] for arm in "ACE")}
    published = list(rows("../quality-20261224/hub.csv"))
    print("sample arm solved/n header_timeouts tokens agent_s tokens/solve seconds/solve")
    for arm in "ACE":
        group = [r for r in original if r["arm"] == arm]
        known = [r for r in published if r["arm"] == arm and r["outcome"] != "technical"]
        assert tokens(group) == sum(r["tokens"] for r in known)
        assert sum(r["solved"] for r in group) == sum(r["attempts"] for r in known if r["outcome"] == "solved")
        common = [r for r in group if (r["task"], r["rep"]) in paired]
        for name, sample in (("all", group), ("others", [r for r in group if r["task"] != CARD]),
                             ("paired", common), ("paired-others", [r for r in common if r["task"] != CARD])):
            solved = sum(r["solved"] for r in sample)
            seconds = sum(float(r["seconds"]) for r in sample)
            print(name, arm, f"{solved}/{len(sample)}", sum(r["header_timeout"] for r in sample),
                  tokens(sample), f"{seconds:.3f}", f"{tokens(sample)/solved:.1f}", f"{seconds/solved:.1f}")
    print("task solves/tokens for A C E")
    for task in tasks:
        print(task, end="")
        for arm in "ACE":
            pair = [index[task, rep, arm] for rep in (1, 2)]
            print(f" {sum(r['solved'] for r in pair)}/{tokens(pair)}", end="")
        print()


def cards(trials):
    traces = defaultdict(list)
    for event in rows("receipts.csv"):
        traces[event["key"]].append(event)
    counts = list(rows("activity.csv"))
    activity = {r["key"]: r for r in counts}
    expected = {f"{day}-{arm}{rep}" for day, arms in [(24, "ACE"), (27, "DE"), (28, "DE")]
                for arm in arms for rep in (1, 2)}
    assert set(traces) == set(activity) == expected and len(counts) == len(expected)
    print("card solved requests steps repeats auxiliary repeat_tokens step_tokens "
          "first_input middle_input last_input calls write")
    for trial in trials:
        if trial["task"] != CARD:
            continue
        key = f"{trial['day']}-{trial['arm']}{trial['rep']}"
        expected.remove(key)
        events = traces[key]
        assert [e["request"] for e in events] == list(range(1, trial["requests"] + 1))
        assert totals(events) == totals([trial])
        assert all(0 <= e["reasoning"] <= e["output"] for e in events)
        kept, repeated, auxiliary = split(events)
        assert len(auxiliary) == int(trial["arm"] == "E")
        assert tokens(kept) + tokens(repeated) + tokens(auxiliary) == tokens([trial])
        if trial["day"] != 24 or trial["arm"] == "E":
            assert not repeated
        tools = activity[key]
        assert bool(tools["write"]) == bool(trial["solved"])
        if tools["write"]:
            assert 1 <= tools["write"] <= tools["calls"]
        if trial["arm"] != "E" and trial["solved"]:
            assert totals(kept) == tuple(tools["client_" + k] for k in ("input", "output", "reasoning"))
        print(key, trial["solved"], len(events), len(kept), len(repeated), len(auxiliary),
              tokens(repeated), tokens(kept), kept[0]["input"], kept[len(kept)//2]["input"],
              kept[-1]["input"], tools["calls"], tools["write"] or "-")
    assert not expected


if __name__ == "__main__":
    if not __debug__:
        raise SystemExit("Run without -O to enable evidence checks.")
    synthetic_check()
    trials = list(rows("trials.csv"))
    panel(trials)
    cards(trials)
