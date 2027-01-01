"""Adapter for the Hub diagnostic's existing per-attempt SQLite reservations."""

import http.client
import json
import time

from forwarding import Exchange
from replay import Replay
from stream_diag_v1 import identifier, StreamFailure


def reserve(ledger, trial):
    """Check the operator stop inside the same critical section as the paid reservation."""
    with ledger.lock, ledger.db:
        if (ledger.stop.is_set() or (ledger.BASE / "pause").exists()
                or ledger.balance()["remaining"] < ledger.CONTEXT):
            ledger.stop.set()
            raise StopIteration("paused")
        return ledger.db.execute(
            "insert into usage(trial,at,status) values(?,?,'reserved')",
            (trial, ledger.R.now())).lastrowid


def usage_counts(usage):
    """Keep scalar counters only. Cache hits and reasoning are subsets."""
    def count(value):
        if type(value) is int and value >= 0:
            return value
        if isinstance(value, str) and value.isascii() and value.isdigit() and len(value) <= 20:
            return int(value)
        return None

    def detail(key, field):
        obj = usage.get(key)
        return count(obj.get(field)) if isinstance(obj, dict) else None

    prompt = count(usage.get("prompt_tokens", usage.get("input_tokens")))
    hits = count(usage.get("prompt_cache_hit_tokens"))
    misses = count(usage.get("prompt_cache_miss_tokens"))
    # Match the ledger's usage_total fallback. Both parts are required,
    # and a reported prompt total already includes any cache hits.
    if prompt is None and hits is not None and misses is not None:
        prompt = hits + misses
    cached = detail("prompt_tokens_details", "cached_tokens")
    return dict(input=prompt,
                output=count(usage.get("completion_tokens", usage.get("output_tokens"))),
                cached_input=hits if cached is None else cached,
                reasoning=detail("completion_tokens_details", "reasoning_tokens"))


class HubSession:
    """Keep replay hashes in memory and persist only counters and safe metadata."""

    def __init__(self, ledger, row, folder, connect=http.client.HTTPSConnection):
        self.ledger = ledger
        self.row = row
        self.folder = folder
        self.connect = connect
        self.key = ledger.key_for(row)
        self.replay = Replay(row["replay"])

    def stream(self, request, deadline, relay):
        ledger = self.ledger
        fields = ("messages", "tools", "tool_choice", "stop", "parallel_tool_calls", "top_p", "max_tokens")
        payload = {k: request[k] for k in fields if request.get(k) is not None}
        payload.update(model=ledger.R.MODEL, thinking={"type": "enabled"},
                       chat_template_kwargs=ledger.P["chat_template_kwargs"],
                       stream=True, stream_options={"include_usage": True})
        path, record = self.replay.inspect(payload)
        record.update(tools=len(request.get("tools") or []), at=ledger.R.now(),
                      status="interrupted", trace={})
        body = json.dumps(payload).encode()
        remaining = deadline - time.monotonic()
        if remaining <= 1:
            raise StopIteration("timeout")
        conn = self.connect("hub.api-bar.online", timeout=min(240, remaining))
        idx = ledger.reserve(self.row["trial"])
        record["id"] = idx
        trace = record["trace"]

        high_water = 0

        def receipt(usage):
            nonlocal high_water
            # A cumulative final counter replaces the previous snapshot for this
            # attempt only. Never release a reservation on an invalid receipt.
            try:
                total = ledger.usage_total(usage)
            except (TypeError, ValueError, KeyError):
                # A later snapshot may settle this attempt. Until then keep
                # the original reservation even if an earlier total was valid.
                for field in ("total", "input", "output", "cached_input", "reasoning"):
                    record.pop(field, None)
                return False
            if total < high_water:
                record.pop("total", None)
                ledger.stop.set()
                raise StreamFailure("invalid_usage")
            high_water = total
            record.update(total=total, **usage_counts(usage))
            if total > ledger.CONTEXT:
                ledger.stop.set()
                raise StreamFailure("over_budget")
            return True

        try:
            value, model, fp, calls = Exchange(relay, deadline).forward(
                conn, "/models/v1/chat/completions", body, self.key, trace, receipt)
            record.update(fp=identifier(fp, self.key), model=identifier(model, self.key))
            if model != ledger.R.MODEL or fp != ledger.FP:
                ledger.stop.set()
                raise RuntimeError("Provider drift")
            record.update(observed=bool(value), status="complete")
            self.replay.remember(path, calls, value)
        except (OSError, http.client.HTTPException, StreamFailure) as exc:
            record["status"] = type(exc).__name__
            if trace.get("http") in (401, 403, 429) or ledger.balance()["held"] > 12:
                ledger.stop.set()
            # The relay has already ended or aborted this exchange. Let the
            # client decide whether to retry with a new reservation.
        finally:
            record["finished_at"] = ledger.R.now()
            detail = json.dumps(record)
            with ledger.lock, ledger.db:
                ledger.db.execute("update usage set status=?,tokens=?,detail=? where id=?",
                                  (record["status"], record.get("total"), detail, idx))
            with (self.folder / "requests.jsonl").open("a") as out:
                print(detail, file=out)


def summary(records):
    completed = [r for r in records if r.get("status") == "complete"]
    billed = [r for r in records if r.get("total") is not None]

    # Count each logical request once, but charge every upstream receipt.
    logical = {}
    for record in records:
        if "logical_request" in record:
            logical.setdefault(record["logical_request"], record)
    checks = logical.values()

    def aggregate(key):
        return sum(int(r.get(key) or 0) for r in billed)

    return dict(requests=len(records), receipts=len(billed), input=aggregate("input"),
                output=aggregate("output"), total_tokens=aggregate("total"),
                reasoning_tokens=aggregate("reasoning"),
                reasoning_replay_attempts=sum(r.get("replayed", 0) > 0 for r in records),
                reasoning_replay_requests=sum(r["linked_replay"] for r in checks),
                logical_requests=len(logical),
                mismatches=sum(r["match"] is False for r in checks),
                legacy_ambiguous=sum("logical_request" not in r and not r["match"] for r in completed),
                retries=sum(bool(r.get("retry")) for r in records),
                disconnects=sum(r.get("trace", {}).get("termination") == "disconnect" for r in records),
                deadline_reached=any(r.get("trace", {}).get("termination") == "deadline" for r in records),
                compactions=sum(r["new_compaction"] for r in checks),
                compacted_requests=sum(r["compacted"] for r in checks),
                **{k + "_traces": sum(r[k] for r in checks)
                   for k in ("missing", "unexpected", "unequal", "unknown")},
                opportunities=sum(r["available"] > 0 for r in checks),
                empty_tool_turns=sum(r["trace"]["finish_reason"] == "tool_calls" and
                                     not r["observed"] for r in completed),
                transport_failures=len(records) - len(completed))


def outcome(info, grade, stats, reason, error):
    """Keep the workspace grade independent of client exit and transport status."""
    timed_out = info.get("reason") == "timeout" if info.get("reason") else None
    if stats.get("deadline_reached"):
        timed_out = True
    if stats["transport_failures"]:
        reason = "transport_failure"
    valid = (not stats["transport_failures"] and not error and grade.get("reward") is not None
             and not grade.get("exception") and stats["receipts"] == stats["requests"]
             and reason != "paused")
    status = "solved" if grade.get("solved") else "unsolved"
    return dict(status=status if valid else "technical", reason=reason,
                client_exit=info.get("client_exit"), client_reason=info.get("reason"),
                timed_out=timed_out,
                verifier_solved=grade.get("solved"), verifier_exception=grade.get("exception"),
                reward=grade.get("reward"), exception=error or grade.get("exception") or "")
