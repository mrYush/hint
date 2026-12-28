"""Rolling Hub queue. Only the ledger stop event may interrupt model turns."""

from collections import Counter, deque
from concurrent.futures import ThreadPoolExecutor
from queue import Empty, Queue
import uuid

import hub
from arm_runtime import UnsafeIsolation

SLOTS = range(31, 39)


def attempt(client, ledger, row, slot, container):
    """Keep the original deadline, grade and receipts even during a drain."""
    remote = client.R
    trial = row["trial"]
    folder = client.BASE / "evidence" / trial
    folder.mkdir()
    started = remote.now()
    remote.write(folder / "start.json", dict(at=started, row=row, container=container, slot=slot))
    info, grade = {}, {}
    error = ""
    phase = "setup"
    try:
        client.setup(row, container, folder, slot, streaming=True)
        phase = "client"
        if ledger.stop.is_set():
            raise InterruptedError("Emergency stop")
        try:
            session = ledger.session(row, folder)
        except Exception:
            # Resolving the arm credential must fail closed for the whole queue.
            ledger.stop.set()
            raise
        try:
            info = remote.agent(row, slot, container, folder, invoke=session)
        except Exception as exc:
            error = type(exc).__name__
        if ledger.summary(trial)["requests"]:
            phase = "verifier"
            grade = client.verify_offline.verify(container, row["task"], folder)
            remote.write(folder / "grade.json", grade)
        else:
            error = error or "NoRequest"
    except Exception as exc:
        if isinstance(exc, UnsafeIsolation):
            ledger.stop.set()
        error = phase + "_" + type(exc).__name__
    finally:
        try:
            remote.cleanup(slot, container)
            remote.write(folder / "cleanup.json", dict(at=remote.now(), removed=True))
        except Exception:
            ledger.stop.set()
            error = "CleanupFailure"
    stats = ledger.summary(trial)
    reason = info.get("reason", error)
    stderr = folder / "client.err"
    if stderr.exists() and b"missing reasoning_content" in stderr.read_bytes():
        reason = "missing_reasoning"
    result = dict(row, **stats, **hub.outcome(info, grade, stats, reason, error),
                  agent_seconds=info.get("agent_s"), verifier_seconds=grade.get("seconds"),
                  started_at=started, finished_at=remote.now())
    remote.write(folder / "result.json", result)
    return result


def restore(client, ledger, rows):
    """Validate the frozen schedule and its explicit replacement links before publication."""
    done = {}
    seen, replaced = set(), set()
    for row in rows:
        trial = row["trial"]
        if trial in seen:
            raise ValueError(f"Duplicate trial {trial}")
        seen.add(trial)
        if "retry_of" in row:
            parent = row["retry_of"]
            original = done.get(parent)
            if (not original or original["status"] != "technical" or parent in replaced
                    or original["requests"] != original["receipts"]
                    or any(original.get(k) != v for k, v in row.items()
                           if k not in ("trial", "seq", "retry_of"))):
                raise ValueError(f"Invalid technical replacement {trial}")
            replaced.add(parent)
        folder = client.BASE / "evidence" / trial
        usage = ledger.summary(trial)
        if not folder.exists():
            if usage["requests"]:
                raise ValueError(f"Missing evidence for billed or reserved trial {trial}")
            continue
        result = client.read(folder / "result.json")
        start = client.read(folder / "start.json")
        if (not client.read(folder / "cleanup.json")["removed"] or start["row"] != row
                or any(result.get(k) != v for k, v in row.items())
                or any(result[k] != usage[k] for k in ("requests", "receipts", "total_tokens"))
                or result.get("retry_of") != row.get("retry_of")
                or result.get("started_at", start["at"]) != start["at"]
                or not result["finished_at"]):
            raise ValueError(f"Reconcile evidence for {trial}")
        done[trial] = result
    return done


def run(client, ledger, rows, publish, *, threshold, limit=None):
    """Run once under the launcher's exclusive lock. Restart only after operator review."""
    remote = client.R
    if ledger.balance()["held"]:
        raise RuntimeError("Review outstanding reservations first")
    done = restore(client, ledger, rows)
    for result in done.values():
        publish(result)
    pending = deque(r for r in rows[:limit] if r["trial"] not in done)
    free = set(SLOTS)
    active = {}
    completed = Queue()
    failures = 0
    pause = ""
    recovery = ""
    timeout = 0
    with ThreadPoolExecutor(len(SLOTS)) as pool:
        while True:
            while True:
                try:
                    future = completed.get(timeout=timeout)
                except Empty:
                    break
                timeout = 0
                row, slot, _ = active.pop(future)
                free.add(slot)
                result = future.result()
                publish(result)
                done[row["trial"]] = result
                failures = failures + 1 if result["status"] == "technical" else 0
                if not pause and failures >= threshold:
                    pause = f"{threshold} consecutive technical failures"
                    recovery = "Correct setup, recheck offline controls and restart missing positions."
                if limit is not None and (result["mismatches"] or result["unknown_traces"]
                                          or result["requests"] != result["receipts"]):
                    pause = "Supervised replay or receipt check failed"
                    recovery = "Reconcile receipts and replay evidence before restarting."

            if (client.BASE / "pause").exists():
                ledger.stop.set()
            # Wait for the other in-flight outcomes during a failure streak.
            # If none remain, probe one position until the streak clears.
            if pending and free and not (failures and active) and not pause and not ledger.stop.is_set():
                # Count starting workers even before their containers appear in Docker.
                names = remote.call(29, "docker", "ps", "--filter", "name=hint-",
                                    "--format", "{{.Names}}").decode().splitlines()
                occupied = set(names) | {name for _, _, name in active.values()}
                capacity = min(1 if failures else len(free), len(SLOTS) - len(occupied))
                if active and not completed.empty():
                    timeout = 0
                    continue
                for _ in range(min(capacity, len(pending))):
                    if ledger.stop.is_set() or (client.BASE / "pause").exists():
                        ledger.stop.set()
                        break
                    row, slot = pending.popleft(), free.pop()
                    name = f"hint-arm-trio-{row['trial']}-{uuid.uuid4().hex[:8]}"
                    future = pool.submit(attempt, client, ledger, row, slot, name)
                    active[future] = row, slot, name
                    future.add_done_callback(completed.put)

            if ledger.stop.is_set():
                pause = "Emergency stop"
                recovery = "Resolve the stop, check isolation, credentials and budget, then restart."
                state = "stopping" if active else "paused"
            elif pause:
                state = "draining" if active else "paused"
            elif active:
                state = "running"
            elif pending:
                state = "waiting"
            else:
                state = "finished" if len(done) == len(rows) else "supervised_stop"
            remote.write(client.BASE / "status.json", dict(
                at=remote.now(), state=state, done=len(done), queued=len(rows) - len(done) - len(active),
                pending=len(pending), pause_reason=pause, recovery=recovery,
                counts=Counter(r["status"] for r in done.values()), budget=ledger.balance(),
                active={r["trial"]: r["task"] for r, _, _ in active.values()}))
            if not active and state != "waiting":
                return
            timeout = 1
