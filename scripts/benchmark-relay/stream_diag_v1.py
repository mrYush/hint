"""Inspect a DeepSeek SSE response without logging message text or changing its bytes."""
import hashlib
import http.client
import json
import re
import time

from replay import linkage

MAX_REPLY = 128 * 1024**2
MAX_ERROR = 64 * 1024
READ_SIZE = 65536


class StreamFailure(ValueError):
    """The upstream response did not contain a complete, usable receipt."""


def identifier(value, key):
    """Only keep bounded machine identifiers. Discard prose, secrets and control bytes."""
    if type(value) not in (int, str):
        return None
    token = str(value)
    if not re.fullmatch(r"[a-zA-Z0-9._:-]{1,160}", token):
        return None
    if (key and key in token) or re.search(r"(?i)(?:sk-|bearer|api[_-]?key|authorization)", token):
        return None
    return token


def transport_failure(trace, error):
    if isinstance(error, http.client.IncompleteRead):
        reason = "truncated_http"
    elif isinstance(error, TimeoutError):
        reason = "timeout"
    elif isinstance(error, http.client.RemoteDisconnected):
        reason = "remote_disconnected"
    elif isinstance(error, ConnectionResetError):
        reason = "connection_reset"
    elif isinstance(error, BrokenPipeError):
        reason = "broken_pipe"
    elif isinstance(error, http.client.HTTPException):
        reason = "http_protocol_error"
    else:
        reason = "transport_error"
    trace["termination"] = reason
    if isinstance(getattr(error, "errno", None), int):
        trace["errno"] = error.errno


def consume(response, trace, key, forward, receipt):
    """Parse metadata as bytes arrive, including the last good event before a disconnect."""
    started = time.monotonic()
    status = response.status
    length = response.length
    framing = "chunked" if response.chunked else "content_length" if length is not None else "close"
    trace.update(http=status, phase="receive", http_framing=framing, content_length=length,
                 body_complete=False, body_bytes=0, events=0, keepalives=0,
                 done_seen=False, usage_seen=False, provider_error=False,
                 error_code=None, provider_request_id=None, completion_id=None,
                 finish_reason=None, first_byte_ms=None, last_event_ms=None)
    for name in ("X-Request-Id", "X-DS-Request-Id", "X-DeepSeek-Request-Id", "Request-Id"):
        request_id = identifier(response.getheader(name), key)
        if request_id:
            trace.update(provider_request_id=request_id, request_id_source=name.lower())
            break
    trace["provider_trace_id"] = identifier(response.getheader("X-DS-Trace-Id"), key)
    media_type = (response.getheader("Content-Type") or "").split(";", 1)[0].strip().lower()
    trace["content_type"] = media_type if media_type in ("text/event-stream", "application/json", "text/plain") else "other"
    pending = bytearray()
    calls = {}
    reasoning = hashlib.sha256()
    observed = False
    event_type = None
    done_record = False
    model = fingerprint = None
    invalid = False

    def elapsed():
        return round((time.monotonic() - started) * 1000)

    def decode(payload, error_event=False):
        nonlocal model, fingerprint, invalid, observed
        if payload == b"[DONE]":
            trace["done_seen"] = True
            return
        try:
            obj = json.loads(payload)
        except (ValueError, RecursionError):
            invalid = True
            return
        if not isinstance(obj, dict):
            invalid = True
            return
        trace["events"] += 1
        trace["last_event_ms"] = elapsed()
        error = obj.get("error")
        trace["provider_error"] |= (error_event or bool(error) or obj.get("type") == "error"
                                    or ("code" in obj and "choices" not in obj))
        fields = error if isinstance(error, dict) else obj
        if not trace["provider_request_id"]:
            event_id = identifier(obj.get("request_id") or fields.get("request_id"), key)
            if event_id:
                trace.update(provider_request_id=event_id, request_id_source="body")
        if trace["provider_error"] or status != 200:
            code = fields.get("code")
            if code is None:
                code = obj.get("code")
            trace["error_code"] = identifier(code, key) or trace["error_code"]
            trace["error_type"] = identifier(fields.get("type"), key) or trace.get("error_type")
        if not trace["completion_id"]:
            trace["completion_id"] = identifier(obj.get("id"), key)
        choices = obj.get("choices")
        if isinstance(choices, list):
            for choice in choices:
                if isinstance(choice, dict):
                    delta = choice.get("delta") or {}
                    for call in delta.get("tool_calls") or []:
                        if isinstance(call, dict):
                            index = call.get("index")
                            slot = index if isinstance(index, int) else call.get("id")
                            if isinstance(slot, (int, str)) and not calls.get(slot):
                                calls[slot] = call.get("id")
                    text = delta.get("reasoning_content") or delta.get("reasoning")
                    if text:
                        reasoning.update(text.encode())
                        observed = True
                if isinstance(choice, dict) and choice.get("finish_reason") is not None:
                    trace["finish_reason"] = identifier(choice["finish_reason"], key)
        if isinstance(obj.get("usage"), dict) and obj["usage"]:
            trace["usage_seen"] = True
            trace["usage_incomplete"] = receipt(obj["usage"]) is False
        model = obj.get("model") or model
        fingerprint = obj.get("system_fingerprint") or fingerprint

    def line(data):
        nonlocal event_type, done_record
        data = data.rstrip(b"\r")
        if not data:
            done_record = trace["done_seen"]
            event_type = None
        elif data.startswith(b":"):
            trace["keepalives"] += 1
        elif data.startswith(b"event:"):
            event_type = data[6:].strip()
            if event_type == b"error":
                trace["provider_error"] = True
        elif data.startswith(b"data:"):
            value = data[5:].strip()
            if value:
                decode(value, event_type == b"error")

    try:
        # Keep only an unfinished SSE line and the possible prefix of a split key.
        secret = key.encode()
        tail = b""
        while block := response.read1(READ_SIZE):
            if not trace["body_bytes"]:
                trace["first_byte_ms"] = elapsed()
            trace["body_bytes"] += len(block)
            if trace["body_bytes"] > (MAX_REPLY if status == 200 else MAX_ERROR):
                raise StreamFailure("oversized_reply")
            pending.extend(block)
            lines = pending.split(b"\n")
            pending = lines.pop()
            if len(pending) > 1024**2:
                raise StreamFailure("oversized_event")
            for item in lines:
                line(bytes(item))
            data = tail + block
            if secret and secret in data:
                raise StreamFailure("credential_echo")
            keep = min(len(secret) - 1, len(data))
            while keep > 0 and not data.endswith(secret[:keep]):
                keep -= 1
            cut = len(data) - max(keep, 0)
            if cut:
                forward(data[:cut])
            tail = data[cut:]
            # The SSE terminator closes the application stream even when the
            # provider keeps the HTTP connection open.
            if done_record:
                break
        if not done_record and length is not None and trace["body_bytes"] != length:
            raise http.client.IncompleteRead(b"", length - trace["body_bytes"])
        if pending:
            if pending.lstrip().startswith(b"{"):
                decode(bytes(pending))
            else:
                line(bytes(pending))
        if tail:
            forward(tail)
        trace["body_complete"] = True
        if status != 200:
            reason = "http_error"
        elif trace["provider_error"]:
            reason = "provider_error"
        elif invalid:
            reason = "invalid_json"
        elif not trace["done_seen"]:
            reason = "missing_done"
        elif not trace["usage_seen"]:
            reason = "missing_usage"
        elif trace.get("usage_incomplete"):
            reason = "incomplete_usage"
        else:
            reason = "complete"
        trace["termination"] = reason
        if reason != "complete":
            raise StreamFailure(reason)
        group = linkage([{"id": value} for value in calls.values()])
        return reasoning.digest() if observed else b"", model, fingerprint, group
    except StreamFailure as exc:
        trace["termination"] = str(exc)
        raise
    except (http.client.HTTPException, OSError) as exc:
        transport_failure(trace, exc)
        raise
    finally:
        trace["response_ms"] = elapsed()
