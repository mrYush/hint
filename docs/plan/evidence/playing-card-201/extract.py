"""Reconcile the private Hub evidence and export counts for issue #201."""

import base64
import csv
import json
from pathlib import Path
import re
import sys

CARD = "playing-card-recognition"
IMAGE = "sha256:ac0b473cd95738f518adcf34ca4400e9a794cb96ce5913824b566a681b4a12f0"
BUFFERED_RELAY = "6228a2da70c39c626806bee557ec8bd17cafbcf7d24a8aa07db8751d7df13ba0"
STREAMING_RELAY = "7f6465fcc83bfbc81140582a01e6559e7e2ee6e307f6a84a5faa1c4d7c48ade8"
GRADER = "b9823e275c57c73b3dc07fbf29c3a61d9967be1b71014029c0d4281f5ed65898"


def read(path):
    return json.loads(path.read_text())


def selected(root):
    original = root / "diagnostic"
    with (original / "results.csv").open() as source:
        for row in csv.DictReader(source):
            if row["variant"] not in ("A", "C", "E"):
                continue
            folder = original / "evidence" / row["trial"]
            result = read(folder / "result.json")
            for key in ("task", "repetition", "variant", "version", "requests", "input",
                        "output", "reasoning_tokens", "total_tokens", "reward", "agent_seconds",
                        "finished_at"):
                if str(result[key]) != row[key]:
                    raise ValueError(f"{folder.name}: inconsistent {key}")
            yield "24", folder, result

    for day, series in (("27", "replay10-f415adb"), ("28", "full-180df0d")):
        for path in sorted((root / series / "evidence").glob("*/result.json")):
            result = read(path)
            if result["task"] == CARD and result["variant"] in ("D", "E"):
                yield day, path.parent, result


def tools(folder, arm):
    # A failed-tool diagnostic is not a second invocation.
    if arm != "E":
        calls = re.findall(r"^hint: (\w+) (\{.*)$", (folder / "client.err").read_text(), re.M)
        shell = [args for name, args in calls if name == "bash"]
        probes = sum("PIL" in args or "cv2" in args for args in shell)
        checks = sum("card_analysis.json" in args for args in shell)
        writes = [i for i, (name, args) in enumerate(calls, 1)
                  if name == "write_file" and "card_analysis.json" in args]
        return len(calls), len(shell), probes, checks, writes, None, None, None

    events = map(json.loads, (folder / "client.out").read_text().splitlines())
    calls = [event["part"] for event in events if event["type"] == "tool_use"]
    paths = []
    writes = []
    text_bytes = image_bytes = checks = 0
    for i, call in enumerate(calls, 1):
        state = call["state"]
        text_bytes += len(state.get("output", "").encode())
        args = state["input"]
        if call["tool"] == "shell" and "card_analysis.json" in args["command"]:
            checks += 1
        if call["tool"] == "write" and args["path"].endswith("card_analysis.json"):
            writes.append(i)
        if call["tool"] == "read" and args["path"].startswith("/workdir/data/cards/"):
            paths.append(args["path"])
            images = [part for part in state["metadata"]["content"]
                      if part["type"] == "file" and part["mime"] == "image/png"]
            if len(images) != 1 or state["status"] != "completed":
                raise ValueError(f"{folder.name}: incomplete image delivery to client")
            image_bytes += len(base64.b64decode(images[0]["uri"].split(",", 1)[1], validate=True))
    if sorted(paths) != [f"/workdir/data/cards/card_{i}.png" for i in range(1, 7)]:
        raise ValueError(f"{folder.name}: check original image reads")
    shell = sum(c["tool"] == "shell" for c in calls)
    return len(calls), shell, None, checks, writes, len(paths), text_bytes, image_bytes


def check_card_controls(day, result, agent, verifier):
    """Match the agent and grader attestations to the original card protocol."""
    trial = result["trial"]
    streaming = day != "24"
    expected_agent = {
        "trial": trial, "id": IMAGE, "network": "none", "interfaces": ["lo"],
        "cpu": 2_000_000_000, "memory": 4096 * 1024 * 1024,
        "relay": STREAMING_RELAY if streaming else BUFFERED_RELAY,
    }
    expected_verifier = {
        "container": agent["name"], "task": CARD, "image_id": IMAGE,
        "agent_network": "none", "verifier_network": "none",
        "test_archive_sha256": GRADER, "timeout_sec": 3600,
    }
    for source, record, expected in (("agent", agent, expected_agent),
                                     ("verifier", verifier, expected_verifier)):
        for field, value in expected.items():
            if record.get(field) != value:
                raise ValueError(f"{trial}: changed {source} {field}")
    # Only the December 28 launcher recorded the mode separately from the relay digest.
    if (day == "28" or "streaming" in agent) and agent.get("streaming") is not streaming:
        raise ValueError(f"{trial}: changed streaming mode")
    expected_replay = day != "24" or result["variant"] == "E"
    if result["timeout"] != 3600 or result["replay"] is not expected_replay:
        raise ValueError(f"{trial}: changed timeout or replay policy")


def export(root):
    trials, receipts, activity = [], [], []
    for day, folder, result in selected(root):
        arm = result["variant"]
        key = f"{day}-{arm}{result['repetition']}"
        grade = read(folder / "grade.json")
        reward = float((folder / "verifier" / "reward.txt").read_text())
        if (grade["exception"] or grade["reward"] != reward or reward != result["reward"]
                or result["status"] not in ("solved", "unsolved")
                or (result["status"] == "solved") != (reward == 1)):
            raise ValueError(f"{folder.name}: invalid grade")
        events = list(map(json.loads, (folder / "requests.jsonl").read_text().splitlines()))
        if not (len({e["id"] for e in events}) == len(events) == result["requests"] == result["receipts"]):
            raise ValueError(f"{folder.name}: duplicate or missing receipt")
        for e in events:
            if (e["status"] != "complete" or e["model"] != "deepseek-v4.1-flash"
                    or e["fp"] != "vllm-0.35.0-tp8-9b365e02" or e["input"] + e["output"] != e["total"]
                    or not 0 <= e["reasoning"] <= e["output"]):
                raise ValueError(f"{folder.name}: unexpected receipt")
        for field in ("input", "output", "reasoning", "total"):
            name = field if field in ("input", "output") else field + "_tokens"
            if sum(e[field] for e in events) != result[name]:
                raise ValueError(f"{folder.name}: inconsistent {name}")
        timeout = b"awaiting response headers" in (folder / "client.err").read_bytes()
        trials.append((day, result["task"], result["repetition"], arm, result["version"],
                       int(reward == 1), int(timeout), result["agent_seconds"], len(events),
                       result["input"], result["output"], result["reasoning_tokens"], result["finished_at"]))
        if result["task"] != CARD:
            continue
        agent = read(folder / "attestation.json")
        verifier = read(folder / "verifier-attestation.json")
        check_card_controls(day, result, agent, verifier)
        if day != "24" and (result["transport_failures"] or not any(e["linked_replay"] for e in events)
                            or any(e["retry"] or e["compacted"] or e["match"] is not True for e in events)):
            raise ValueError(f"{key}: check replay and transport")
        for i, e in enumerate(events, 1):
            receipts.append((key, i, e["prior"], e["tools"], e["input"], e["output"], e["reasoning"]))
        calls, shell, probes, checks, writes, reads, text_bytes, image_bytes = tools(folder, arm)
        if len(writes) != int(grade["solved"]):
            raise ValueError(f"{key}: review artifact history")
        usage = {}
        if arm != "E" and grade["solved"]:
            usage = read(folder / "client.out")["usage"]
        activity.append((key, calls, shell, probes, checks, writes[0] if writes else None,
                         reads, text_bytes, image_bytes, usage.get("input_tokens"),
                         usage.get("output_tokens"), usage.get("reasoning_tokens")))
    return {
        "trials.csv": ("day,task,rep,arm,version,solved,header_timeout,seconds,requests,"
                       "input,output,reasoning,finished_at", trials),
        "receipts.csv": ("key,request,prior,tools,input,output,reasoning", receipts),
        "activity.csv": ("key,calls,shell,pil_or_cv2,checks,write,original_reads,text_bytes,"
                         "png_bytes,client_input,client_output,client_reasoning", activity),
    }


if __name__ == "__main__":
    for name, (header, rows) in export(Path(sys.argv[1])).items():
        with Path(name).open("x", newline="") as stream:
            stream.write(header + "\n")
            csv.writer(stream, lineterminator="\n").writerows(sorted(rows))
