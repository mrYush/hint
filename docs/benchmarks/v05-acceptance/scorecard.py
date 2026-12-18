"""Prepare isolated inputs and score the WP2R.2 release evaluation offline."""

import argparse
import csv
import hashlib
import json
import math
import random
import re
import shutil
import stat
import subprocess
import sys
import tempfile
from decimal import Decimal, InvalidOperation
from pathlib import Path

HERE = Path(__file__).resolve().parent
TASKS = json.loads((HERE / "tasks.json").read_text())
ARMS = ("v040", "v043", "v05", "OpenCode", "Hermes", "DSH")
RIVALS = ARMS[3:]
REPEATS = (1, 2)
MARGIN_PP = 5
DRAWS = 20000


def schedule():
    """Rotate arms across families and reverse the second pass."""
    indexed = list(enumerate(sorted(TASKS)))
    for rep in REPEATS:
        for index, task in (indexed if rep == 1 else reversed(indexed)):
            offset = index % len(ARMS)
            arms = ARMS[offset:] + ARMS[:offset]
            for arm in (arms if rep == 1 else reversed(arms)):
                yield task, rep, arm


def schedule_csv():
    lines = ["family,repeat,arm", *(f"{t},{r},{a}" for t, r, a in schedule())]
    return "\n".join(lines) + "\n"


def prepare(task, workspace):
    workspace.mkdir()
    fixture = TASKS[task]
    for name, content in fixture["files"].items():
        (workspace / name).write_text(content, encoding="utf-8")
    print(fixture["request"])
    print("Write a regular UTF-8 JSON file of at most 64 KiB with unique object keys.")


def unique_object(pairs):
    values = {}
    for key, value in pairs:
        if key in values:
            raise ValueError("duplicate key")
        values[key] = value
    return values


def reject_constant(value):
    raise ValueError(f"invalid JSON number {value}")


def matches(value, expected):
    if type(value) is not type(expected):
        # JSON numbers have one type. Booleans are distinct from numbers.
        return type(value) is Decimal and type(expected) is int and value == expected
    if isinstance(expected, dict):
        return value.keys() == expected.keys() and all(
            matches(value[key], item) for key, item in expected.items()
        )
    if isinstance(expected, list):
        return len(value) == len(expected) and all(map(matches, value, expected))
    return value == expected


def collect(task, trial, source):
    """Publish a snapshot and host receipt together after a successful copy."""
    container, sep, path = source.partition(":")
    if not container or not sep or not path.startswith("/") or not path.endswith("/."):
        raise ValueError("use a stopped container and an absolute directory ending in /.")
    destination = trial / "collected"
    if destination.exists():
        raise FileExistsError(f"attempt already collected: {trial}")
    staging = Path(tempfile.mkdtemp(dir=trial, prefix=".collect-"))
    try:
        workspace = staging / "workspace"
        workspace.mkdir()
        state = subprocess.check_output(
            ["docker", "container", "inspect", "--format", "{{.State.Status}} {{.Id}}", "--", container],
            text=True,
        ).split()
        if len(state) != 2 or state[0] != "exited":
            raise ValueError(f"expected a stopped task container: {container}")
        source = f"{state[1]}:{path}"
        subprocess.run(["docker", "cp", "--", source, str(workspace)], check=True)
        (staging / "receipt.json").write_text(json.dumps({"family": task, "source": source}))
        staging.rename(destination)
    finally:
        if staging.exists():
            shutil.rmtree(staging)


def verify(task, trial):
    bundle = trial / "collected"
    receipt = json.loads((bundle / "receipt.json").read_text())
    workspace = bundle / "workspace"
    if not isinstance(receipt, dict) or receipt.get("family") != task or not workspace.is_dir():
        raise ValueError(f"invalid collection for {task}: {trial}")
    return grade_artifact(task, workspace / "report.json")


def grade_artifact(task, artifact):
    expected = json.loads((HERE / "expected.json").read_text())[task]
    try:
        # The evaluator runs after the workspace has been detached from the agent.
        metadata = artifact.lstat()
        if not stat.S_ISREG(metadata.st_mode) or metadata.st_size > 65536:
            return False
        with artifact.open(encoding="utf-8") as source:
            result = json.load(source, object_pairs_hook=unique_object, parse_float=Decimal, parse_constant=reject_constant)
        return matches(result, expected)
    except (FileNotFoundError, UnicodeError, RecursionError, ValueError, InvalidOperation):
        return False


def series_id(path):
    """Identify the exact frozen run record used to label trials."""
    raw = path.read_bytes()
    record = json.loads(raw, object_pairs_hook=unique_object, parse_constant=reject_constant)
    if not isinstance(record, dict):
        raise ValueError("expected a JSON run record")
    for key in ("run_name", "provider_endpoint", "provider_deployment"):
        if not isinstance(record.get(key), str) or not record[key].strip():
            raise ValueError(f"missing series field: {key}")
    for key in ("candidate_commit", "evaluation_commit"):
        if not re.fullmatch(r"[a-f0-9]{40}", str(record.get(key, ""))):
            raise ValueError(f"invalid commit: {key}")
    if not re.fullmatch(r"sha256:[a-f0-9]{64}", str(record.get("image_digest", ""))):
        raise ValueError("invalid image digest")
    for key in ("effective_settings", "limits", "prices"):
        if not isinstance(record.get(key), dict) or not record[key]:
            raise ValueError(f"missing series field: {key}")
    for key in ("harness_sha256", "adapter_sha256"):
        hashes = record.get(key)
        if (not isinstance(hashes, dict) or set(hashes) != set(ARMS)
                or not all(isinstance(h, str) and re.fullmatch(r"[a-f0-9]{64}", h)
                           for h in hashes.values())):
            raise ValueError(f"expected a SHA-256 for each arm in {key}")
    if record.get("schedule_sha256") != hashlib.sha256(schedule_csv().encode()).hexdigest():
        raise ValueError("schedule digest differs from this evaluator")
    return hashlib.sha256(raw).hexdigest()


def observations(path, expected_series):
    rows = {}
    fields = ["series_id", "family", "repeat", "arm", "attempt", "outcome", "claimed_complete"]
    with path.open(newline="") as stream:
        reader = csv.DictReader(stream)
        if reader.fieldnames != fields:
            raise ValueError("unexpected ledger header")
        for line, row in enumerate(reader, 2):
            if row["series_id"] != expected_series:
                raise ValueError(f"series mismatch on line {line}")
            key = row["family"], int(row["repeat"]), row["arm"]
            attempt = int(row["attempt"])
            outcome = row["outcome"]
            claim = row["claimed_complete"]
            if (None in row or key[0] not in TASKS or key[1] not in REPEATS
                    or key[2] not in ARMS or attempt not in (1, 2)
                    or outcome not in ("pass", "fail", "technical")
                    or (outcome == "technical" and claim != "")
                    or (outcome != "technical" and claim not in ("yes", "no"))):
                raise ValueError(f"invalid observation on line {line}")
            attempts = rows.setdefault(key, {})
            if attempt in attempts:
                raise ValueError(f"duplicate observation on line {line}")
            attempts[attempt] = outcome, claim
    selected = {}
    for key, attempts in rows.items():
        first = attempts.get(1)
        if first is None or (2 in attempts and first[0] != "technical"):
            raise ValueError(f"invalid retry for {key}")
        observation = attempts.get(2, first)
        if observation[0] != "technical":
            selected[key] = observation
    return selected


def bounded_lower(mean, n, tail):
    """Invert the one-sided Chernoff bound for independent values in [0, 1]."""
    if mean == 0:
        return 0.0
    if mean == 1:
        return tail ** (1 / n)
    cutoff = -math.log(tail) / n
    outside, inside = 0.0, mean
    for _ in range(52):
        p = (outside + inside) / 2
        divergence = mean * math.log(mean / p) + (1 - mean) * math.log((1 - mean) / (1 - p))
        if divergence > cutoff:
            outside = p
        else:
            inside = p
    return outside


def paired_interval(differences):
    # Each entry summarizes both repeats in one family, preserving the pairing.
    rng = random.Random(140)
    n = len(differences)
    draws = sorted(sum(rng.choices(differences, k=n)) / n for _ in range(DRAWS))
    tail = 0.05 / (2 * len(RIVALS))
    mean = (sum(differences) / n + 100) / 200
    lower = 200 * bounded_lower(mean, n, tail) - 100
    upper = 100 - 200 * bounded_lower(1 - mean, n, tail)
    return [min(lower, draws[math.floor(tail * (DRAWS - 1))]),
            max(upper, draws[math.ceil((1 - tail) * (DRAWS - 1))])]


def summarize(selected):
    families = sorted(TASKS)
    counts = {}
    for arm in ARMS:
        firsts = [selected[t, 1, arm] for t in families if (t, 1, arm) in selected]
        counts[arm] = {"assigned_firsts": len(families), "scored_firsts": len(firsts),
                       "first_solves": sum(result == "pass" for result, _ in firsts),
                       "false_first_claims": firsts.count(("fail", "yes"))}
    repeats = {}
    for arm in ARMS:
        scored = [t for t in families if (t, 2, arm) in selected]
        repeats[arm] = {
            "scored_repeats": len(scored),
            "repeat_solves": sum(selected[t, 2, arm][0] == "pass" for t in scored),
            "changed_solve_outcome": [t for t in scored if (t, 1, arm) in selected
                                      and selected[t, 1, arm][0] != selected[t, 2, arm][0]],
        }
    base, candidate = counts["v043"], counts["v05"]
    release = {"decision": "inconclusive"}
    if base["scored_firsts"] == candidate["scored_firsts"] == len(families):
        before, after = base["false_first_claims"], candidate["false_first_claims"]
        improved = candidate["first_solves"] > base["first_solves"] and after <= max(0, before - 1)
        release = {"decision": "pass" if improved else "fail", "gained": [], "lost": []}
        for task in families:
            was, now = (selected[task, 1, arm][0] for arm in ("v043", "v05"))
            if was != now:
                release["gained" if now == "pass" else "lost"].append(task)
    comparisons = {}
    for rival in RIVALS:
        if any((t, rep, arm) not in selected for t in families for rep in REPEATS
               for arm in ("v05", rival)):
            comparisons[rival] = {"decision": "inconclusive"}
            continue
        deltas = []
        for t in families:
            net = sum(int(selected[t, rep, "v05"][0] == "pass")
                      - int(selected[t, rep, rival][0] == "pass") for rep in REPEATS)
            deltas.append(100 * net / len(REPEATS))
        low, high = paired_interval(deltas)
        comparisons[rival] = {"delta_pp": sum(deltas) / len(deltas),
                              "adjusted_interval_pp": [low, high],
                              "decision": "advantage" if low > MARGIN_PP else "inconclusive"}
    return {"first_attempts": counts, "repeatability": repeats, "release_quality": release, "competitive": comparisons,
            "advantage_over_all_three": all(c["decision"] == "advantage" for c in comparisons.values())}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    commands = parser.add_subparsers(dest="command", required=True)
    commands.add_parser("schedule")
    for action in ("prepare", "collect", "verify"):
        command = commands.add_parser(action)
        command.add_argument("family", choices=sorted(TASKS))
        command.add_argument("workspace" if action == "prepare" else "trial", type=Path)
        if action == "collect":
            command.add_argument("source", help="stopped container and directory, e.g. abc:/work/.")
    commands.add_parser("series-id").add_argument("record", type=Path)
    summary = commands.add_parser("summarize")
    summary.add_argument("record", type=Path)
    summary.add_argument("ledger", type=Path)
    args = parser.parse_args()
    if args.command == "schedule":
        sys.stdout.write(schedule_csv())
    elif args.command == "prepare":
        prepare(args.family, args.workspace)
    elif args.command == "collect":
        collect(args.family, args.trial, args.source)
    elif args.command == "verify":
        try:
            passed = verify(args.family, args.trial)
        except (OSError, ValueError) as error:
            print("technical")
            parser.exit(2, f"{error}\n")
        print("pass" if passed else "fail")
    elif args.command == "series-id":
        print(series_id(args.record))
    else:
        identity = series_id(args.record)
        result = summarize(observations(args.ledger, identity))
        print(json.dumps({"series_id": identity, **result}, indent=2))


if __name__ == "__main__":
    main()
