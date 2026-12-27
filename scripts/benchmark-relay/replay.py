"""Correlate one trial's tool turns without persisting identifiers or content."""

import hashlib
import json


def digest(text):
    return hashlib.sha256(text.encode()).digest() if text else b""


def linkage(calls):
    """Use the whole parallel call group, independent of delivery order."""
    if not isinstance(calls, list):
        return None
    ids = [call.get("id") for call in calls if isinstance(call, dict)]
    if not ids or len(ids) != len(calls) or not all(isinstance(i, str) and i for i in ids):
        return None
    if len(set(ids)) != len(ids):
        return None
    return tuple(sorted(map(digest, ids)))


class Replay:
    def __init__(self, enabled):
        self.enabled = enabled
        self.requests = {}
        self.turns = {}
        self.compaction_boundaries = set()

    def inspect(self, payload):
        # A retry can follow a successful flush. Only a subsequent assistant
        # message identifies which response the client actually retained.
        key = digest(json.dumps(payload, sort_keys=True))
        retry = key in self.requests
        logical = self.requests.setdefault(key, len(self.requests) + 1)
        messages = [m for m in payload["messages"] if m["role"] == "assistant"]
        path = tuple(linkage(m.get("tool_calls")) for m in messages)
        counts = dict(missing=0, unexpected=0, unequal=0, unknown=0, available=0)
        compacted = False
        linked_replay = False
        replayed = 0
        for index, (message, calls) in enumerate(zip(messages, path)):
            sent = digest(message.get("reasoning_content") or message.get("reasoning"))
            replayed += bool(sent)
            turn = self.turns.get(calls)
            if turn is None:
                counts["unknown"] += 1
                continue
            parents, observed = turn
            # A retained suffix after compaction is comparable. A reordered
            # history or a different branch cannot establish this turn's origin.
            if index > len(parents) or parents[len(parents) - index:] != path[:index]:
                counts["unknown"] += 1
                continue
            compacted |= index < len(parents)
            counts["available"] += bool(observed)
            linked_replay |= bool(observed and sent)
            expected = observed if self.enabled else b""
            if expected and not sent:
                counts["missing"] += 1
            elif sent and not expected:
                counts["unexpected"] += 1
            elif expected != sent:
                counts["unequal"] += 1
        # Later requests can extend the same retained suffix. Only its first
        # linked turn identifies the cut, regardless of retries or tail growth.
        compacted = compacted and not counts["unknown"]
        new_compaction = compacted and path[0] not in self.compaction_boundaries
        if new_compaction:
            self.compaction_boundaries.add(path[0])
        mismatch = any(counts[k] for k in ("missing", "unexpected", "unequal"))
        match = False if mismatch else None if counts["unknown"] else True
        return path, dict(logical_request=logical, retry=retry, prior=len(path),
                          compacted=compacted, new_compaction=new_compaction,
                          replayed=replayed, linked_replay=linked_replay, match=match, **counts)

    def remember(self, path, calls, observed):
        if calls:
            # Reused IDs are ambiguous, even if the latest response succeeded.
            self.turns[calls] = None if calls in self.turns else (path, observed)
