#!/usr/bin/env python3
"""Aggregate AUR-108 continuity pre-turn scan logs (slog text and JSONL)."""

import json
import re
import sys
from datetime import datetime, timedelta, timezone

SCAN_MSG = "continuity pre-turn scan"
ALLOWED_OUTCOMES = ("confirmed", "none", "unknown")
MIN_SAMPLES = 100
INT64_MAX = (1 << 63) - 1
INT64_MAX_DECIMAL = str(INT64_MAX)
INT64_MIN_MAGNITUDE_DECIMAL = str(1 << 63)
NON_NEGATIVE_INTEGER_RE = re.compile(r"^[0-9]+$")
TIMESTAMP_RE = re.compile(
    r"^(\d{4})-(\d{2})-(\d{2})[T ](\d{2}):(\d{2}):(\d{2})"
    r"(?:\.(\d+))?(Z|z|[+-]\d{2}:?\d{2})?$"
)
USAGE = "usage: scan_window.py START_UTC END_UTC [INPUT|-]"


class InputError(Exception):
    """Raised when the input source cannot be read completely."""


def parse_timestamp(value):
    if not isinstance(value, str):
        raise ValueError("invalid timestamp")
    match = TIMESTAMP_RE.match(value.strip())
    if not match:
        raise ValueError("invalid timestamp")
    parts = [int(match.group(index)) for index in range(1, 7)]
    fraction = match.group(7) or ""
    microsecond = int((fraction + "000000")[:6]) if fraction else 0
    zone = match.group(8)
    if zone is None or zone in ("Z", "z"):
        tzinfo = timezone.utc
    else:
        sign = 1 if zone[0] == "+" else -1
        digits = zone[1:].replace(":", "")
        hours = int(digits[:2])
        minutes = int(digits[2:])
        if hours > 23 or minutes > 59:
            raise ValueError("invalid timestamp")
        tzinfo = timezone(sign * timedelta(hours=hours, minutes=minutes))
    try:
        timestamp = datetime(*parts, microsecond, tzinfo=tzinfo)
        return timestamp.astimezone(timezone.utc)
    except (ValueError, OverflowError) as exc:
        raise ValueError("invalid timestamp") from exc


def _reject_duplicate_keys(pairs):
    record = {}
    for key, value in pairs:
        if key in record:
            raise ValueError("duplicate key")
        record[key] = value
    return record


def _reject_constant(_value):
    raise ValueError("non-finite number")


def _parse_json_int(token):
    negative = token.startswith("-")
    digits = token[1:] if negative else token
    if not digits.isdigit():
        raise ValueError("invalid integer")
    limit = INT64_MIN_MAGNITUDE_DECIMAL if negative else INT64_MAX_DECIMAL
    if len(digits) > len(limit) or (len(digits) == len(limit) and digits > limit):
        return None
    return int(token)


def parse_json_line(line):
    try:
        record = json.loads(
            line,
            object_pairs_hook=_reject_duplicate_keys,
            parse_constant=_reject_constant,
            parse_int=_parse_json_int,
        )
    except (ValueError, TypeError, RecursionError):
        return None
    return record if isinstance(record, dict) else None


def _parse_quoted(line, index):
    try:
        value, end = json.JSONDecoder().raw_decode(line, index)
    except (ValueError, TypeError):
        return None
    if not isinstance(value, str):
        return None
    return value, end


def _parse_key(line, index, length):
    start = index
    while index < length and line[index] not in " \t=":
        index += 1
    if index == start or index >= length or line[index] != "=":
        return None
    return line[start:index], index + 1


def _parse_value(line, index, length):
    if index < length and line[index] == '"':
        decoded = _parse_quoted(line, index)
        if decoded is None:
            return None
        value, end = decoded
        if end < length and line[end] not in " \t":
            return None
        return value, end, True
    start = index
    while index < length and line[index] not in " \t":
        index += 1
    if index == start:
        return None
    return line[start:index], index, False


def parse_text_line(line):
    record = {}
    index = 0
    length = len(line)
    while True:
        while index < length and line[index] in " \t":
            index += 1
        if index >= length:
            return record
        parsed_key = _parse_key(line, index, length)
        if parsed_key is None:
            return None
        key, index = parsed_key
        parsed_value = _parse_value(line, index, length)
        if parsed_value is None:
            return None
        value, index, quoted = parsed_value
        if key in record:
            return None
        record[key] = (value, quoted)


def _text_entry(record, key):
    entry = record.get(key)
    if not isinstance(entry, tuple) or len(entry) != 2:
        return None, None
    return entry[0], entry[1]


def string_field(record, key, text_mode):
    if text_mode:
        value, _quoted = _text_entry(record, key)
        return value if isinstance(value, str) else None
    value = record.get(key)
    return value if isinstance(value, str) else None


def _parse_non_negative_int64(text):
    if len(text) > len(INT64_MAX_DECIMAL):
        return None
    if not NON_NEGATIVE_INTEGER_RE.match(text):
        return None
    if len(text) == len(INT64_MAX_DECIMAL) and text > INT64_MAX_DECIMAL:
        return None
    return int(text)


def int_field(record, key, text_mode):
    if text_mode:
        value, quoted = _text_entry(record, key)
        if quoted or not isinstance(value, str):
            return None
        return _parse_non_negative_int64(value)
    parsed = record.get(key)
    if type(parsed) is not int or parsed < 0 or parsed > INT64_MAX:
        return None
    return parsed


def bool_field(record, key, text_mode):
    if text_mode:
        value, quoted = _text_entry(record, key)
        if quoted or value not in ("true", "false"):
            return None
        return value == "true"
    value = record.get(key)
    return value if type(value) is bool else None


def parse_scan(raw, text_mode, start, end):
    if string_field(raw, "msg", text_mode) != SCAN_MSG:
        return None
    time_value = string_field(raw, "time", text_mode)
    if time_value is None:
        return None
    try:
        timestamp = parse_timestamp(time_value)
    except (ValueError, OverflowError):
        return None
    if not start <= timestamp < end:
        return None
    duration = int_field(raw, "duration_ms", text_mode)
    bytes_read = int_field(raw, "bytes_read", text_mode)
    entries_read = int_field(raw, "entries_read", text_mode)
    truncated = bool_field(raw, "truncated", text_mode)
    outcome = string_field(raw, "outcome", text_mode)
    errors = int_field(raw, "errors", text_mode)
    if (
        duration is None
        or bytes_read is None
        or entries_read is None
        or truncated is None
        or outcome not in ALLOWED_OUTCOMES
        or errors is None
        or errors not in (0, 1)
    ):
        return None
    return {
        "duration_ms": duration,
        "bytes_read": bytes_read,
        "entries_read": entries_read,
        "truncated": truncated,
        "outcome": outcome,
        "errors": errors,
    }


def parse_line(line, start, end):
    text = line.strip()
    if not text:
        return None
    if text.startswith("{"):
        record = parse_json_line(text)
        return parse_scan(record, False, start, end) if record is not None else None
    record = parse_text_line(text)
    return parse_scan(record, True, start, end) if record is not None else None


def iter_input(path):
    if path == "-":
        stream = getattr(sys.stdin, "buffer", sys.stdin)
        try:
            for raw_line in stream:
                if isinstance(raw_line, bytes):
                    yield raw_line.decode("utf-8", errors="replace")
                else:
                    yield raw_line
        except OSError as exc:
            raise InputError("input read failed") from exc
        return
    try:
        handle = open(path, "r", encoding="utf-8", errors="replace")
    except OSError as exc:
        raise InputError("cannot read input") from exc
    try:
        for line in handle:
            yield line
    except OSError as exc:
        raise InputError("input read failed") from exc
    finally:
        handle.close()


def collect(lines, start, end):
    scans = []
    for line in lines:
        record = parse_line(line, start, end)
        if record is not None:
            scans.append(record)
    return scans


def nearest_rank_percentile(values, percent):
    ordered = sorted(values)
    rank = (percent * len(ordered) + 99) // 100
    return ordered[rank - 1]


def count_scans(scans):
    totals = {
        "bytes_read_total": 0,
        "entries_read_total": 0,
        "truncated": 0,
        "confirmed": 0,
        "none": 0,
        "unknown": 0,
        "errors": 0,
    }
    for scan in scans:
        totals["bytes_read_total"] += scan["bytes_read"]
        totals["entries_read_total"] += scan["entries_read"]
        totals["truncated"] += int(scan["truncated"])
        totals[scan["outcome"]] += 1
        totals["errors"] += scan["errors"]
    return totals


def build_report(start_arg, end_arg, scans):
    count = len(scans)
    sufficient = count >= MIN_SAMPLES
    durations = [scan["duration_ms"] for scan in scans]
    report = {
        "window_start": start_arg,
        "window_end": end_arg,
        "scans": count,
        "duration_ms_p50": nearest_rank_percentile(durations, 50) if sufficient else None,
        "duration_ms_p95": nearest_rank_percentile(durations, 95) if sufficient else None,
        "sample_status": "ok" if sufficient else "amostra insuficiente",
    }
    report.update(count_scans(scans))
    return report


def main(argv):
    if argv and argv[0] in ("-h", "--help"):
        print(USAGE)
        return 0
    if len(argv) not in (2, 3):
        print(USAGE, file=sys.stderr)
        return 2
    start_arg, end_arg = argv[0], argv[1]
    input_path = argv[2] if len(argv) == 3 else "-"
    try:
        start = parse_timestamp(start_arg)
        end = parse_timestamp(end_arg)
    except ValueError:
        print("scan_window: invalid UTC window boundary", file=sys.stderr)
        return 2
    if not start < end:
        print("scan_window: window start must precede end", file=sys.stderr)
        return 2
    try:
        scans = collect(iter_input(input_path), start, end)
    except (InputError, OSError) as exc:
        print("scan_window: %s" % exc, file=sys.stderr)
        return 1
    print(json.dumps(build_report(start_arg, end_arg, scans), sort_keys=True))
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))