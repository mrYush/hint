"""Adapter for the Hub diagnostic's existing per-attempt SQLite reservations."""

import hashlib
import http.client
import json
import time

from forwarding import Exchange
from stream_diag_v1 import identifier, StreamFailure


def digest(text):
    return hashlib.sha256(text.encode()).hexdigest() if text else ""


class HubSession:
    """Keep replay hashes in memory and persist only counters and safe metadata."""

    def __init__(self, ledger, row, folder, connect=http.client.HTTPSConnection):
        self.ledger = ledger
        self.row = row
        self.folder = folder
        self.connect = connect
        self.key = ledger.key_for(row)
        self.history = []

    def stream(self, request, deadline, relay):
        ledger = self.ledger
        sent = [digest(m.get("reasoning_content") or m.get("reasoning"))
                for m in request["messages"] if m["role"] == "assistant"]
        expected = self.history if self.row["replay"] else [""] * len(self.history)
        record = dict(prior=len(sent), replayed=sum(map(bool, sent)),
                      available=sum(map(bool, self.history)), match=sent == expected,
                      tools=len(request.get("tools") or []), at=ledger.R.now(),
                      status="interrupted", trace={})
        fields = ("messages", "tools", "tool_choice", "stop", "parallel_tool_calls", "top_p", "max_tokens")
        payload = {k: request[k] for k in fields if request.get(k) is not None}
        payload.update(model=ledger.R.MODEL, thinking={"type": "enabled"},
                       chat_template_kwargs=ledger.P["chat_template_kwargs"],
                       stream=True, stream_options={"include_usage": True})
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
                for field in ("total", "input", "output", "reasoning"):
                    record.pop(field, None)
                return False
            if total < high_water:
                record.pop("total", None)
                ledger.stop.set()
                raise StreamFailure("invalid_usage")
            high_water = total
            record["total"] = total
            if total > ledger.CONTEXT:
                ledger.stop.set()
                raise StreamFailure("over_budget")
            record.update(input=usage.get("prompt_tokens"),
                          output=usage.get("completion_tokens"),
                          reasoning=(usage.get("completion_tokens_details") or {}).get("reasoning_tokens"))
            return True

        try:
            value, model, fp = Exchange(relay, deadline).forward(
                conn, "/models/v1/chat/completions", body, self.key, trace, receipt)
            record.update(fp=identifier(fp, self.key), model=identifier(model, self.key))
            if model != ledger.R.MODEL or fp != ledger.FP:
                ledger.stop.set()
                raise RuntimeError("Provider drift")
            record.update(observed=bool(value), status="complete")
            if request.get("tools"):
                self.history.append(value)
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

    def aggregate(key):
        return sum(int(r.get(key) or 0) for r in billed)

    return dict(requests=len(records), receipts=len(billed), input=aggregate("input"),
                output=aggregate("output"), total_tokens=aggregate("total"),
                reasoning_tokens=aggregate("reasoning"),
                reasoning_replay_requests=sum(r["replayed"] > 0 for r in completed),
                mismatches=sum(not r["match"] for r in completed),
                opportunities=sum(r["available"] > 0 for r in completed),
                empty_tool_turns=sum(r["trace"]["finish_reason"] == "tool_calls" and
                                     not r["observed"] for r in completed),
                transport_failures=len(records) - len(completed))
