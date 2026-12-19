#!/usr/bin/env python3
"""Synthetic regression tests for scripts/scan_window.py (AUR-108)."""

import json
import os
import subprocess
import sys
import tempfile
import unittest

HELPER = os.path.join(os.path.dirname(os.path.abspath(__file__)), "scan_window.py")
START = "2026-12-17T00:00:00Z"
END = "2026-12-19T00:00:00Z"
SENSITIVE = "SYNTHETIC_SENSITIVE_MARKER_DO_NOT_LEAK"
INT64_MAX = (1 << 63) - 1


def scan_text(time, duration, bytes_read, entries, truncated, outcome, errors):
    return (
        f'time={time} level=INFO msg="continuity pre-turn scan" '
        f"duration_ms={duration} bytes_read={bytes_read} entries_read={entries} "
        f"truncated={truncated} outcome={outcome} errors={errors}"
    )


def scan_json(time, duration, bytes_read, entries, truncated, outcome, errors, extra=None):
    record = {
        "time": time,
        "level": "INFO",
        "msg": "continuity pre-turn scan",
        "duration_ms": duration,
        "bytes_read": bytes_read,
        "entries_read": entries,
        "truncated": truncated,
        "outcome": outcome,
        "errors": errors,
    }
    if extra:
        record.update(extra)
    return json.dumps(record, separators=(",", ":"))


def valid_mixed_lines():
    return [
        "",
        scan_text("2026-12-17T10:00:00.123Z", 10, 100, 2, "false", "confirmed", 0),
        scan_json(
            "2026-12-17T10:00:01Z",
            20,
            200,
            3,
            True,
            "unknown",
            1,
            extra={"extra_field": SENSITIVE},
        ),
        scan_text("2026-12-17T00:00:00Z", 30, 300, 4, "false", "none", 0),
        scan_text("2026-12-17T01:30:00-03:00", 40, 400, 5, "false", "none", 0),
    ]


def ignored_mixed_lines():
    return [
        scan_text("2026-12-19T00:00:00Z", 901, 901, 9, "true", "confirmed", 1),
        scan_text("2026-12-16T23:59:59.999999999Z", 902, 902, 9, "true", "confirmed", 1),
        scan_text("2026-12-17T01:00:00+02:00", 903, 903, 9, "true", "confirmed", 1),
        'time=2026-12-17T11:00:00Z level=INFO msg="continuity pre-turn scan extra" duration_ms=904 bytes_read=904 entries_read=9 truncated=true outcome=confirmed errors=1',
        'time=2026-12-17T11:00:00Z level=INFO msg="prefix continuity pre-turn scan" duration_ms=905 bytes_read=905 entries_read=9 truncated=true outcome=confirmed errors=1',
        'time=2026-12-17T11:00:00Z level=INFO msg="Continuity pre-turn scan" duration_ms=906 bytes_read=906 entries_read=9 truncated=true outcome=confirmed errors=1',
        'time=2026-12-17T11:00:00Z level=INFO msg="other" note="continuity pre-turn scan" duration_ms=907 bytes_read=907 entries_read=9 truncated=true outcome=confirmed errors=1',
        scan_json(
            "2026-12-17T11:00:00Z",
            908,
            908,
            9,
            True,
            "confirmed",
            1,
            extra={"msg": "other", "note": "continuity pre-turn scan"},
        ),
        json.dumps(["continuity pre-turn scan"]),
        '{"time":"2026-12-17T10:00:00Z","msg":"continuity pre-turn scan",' + SENSITIVE,
        "garbage " + SENSITIVE + " without key value structure",
        'time=2026-12-17T10:00:00Z level=INFO msg="continuity pre-turn scan" duration_ms=abc bytes_read=1 entries_read=1 truncated=false outcome=none errors=0',
        'time=2026-12-17T10:00:00Z level=INFO msg="continuity pre-turn scan" duration_ms=1 bytes_read=1 entries_read=1 truncated="false" outcome=none errors=0',
        'time=2026-12-17T10:00:00Z level=INFO msg="continuity pre-turn scan" duration_ms=1 bytes_read=1 entries_read=1 truncated=false outcome="mystery" errors=0',
        'time=2026-12-17T10:00:00Z level=INFO msg="continuity pre-turn scan" duration_ms=1 bytes_read=1 entries_read=1 truncated=false outcome=none errors=2',
        'time=2026-12-17T10:00:00Z level=INFO msg="continuity pre-turn scan" duration_ms=1 bytes_read=1 truncated=false outcome=none errors=0',
        'time=not-a-time level=INFO msg="continuity pre-turn scan" duration_ms=1 bytes_read=1 entries_read=1 truncated=false outcome=none errors=0',
        'time=0001-01-01T00:00:00+23:00 level=INFO msg="continuity pre-turn scan" duration_ms=1 bytes_read=1 entries_read=1 truncated=false outcome=none errors=0',
        'time=2026-12-17T10:00:00Z level=INFO msg="continuity pre-turn scan" duration_ms=' + "9" * 5000 + ' bytes_read=1 entries_read=1 truncated=false outcome=none errors=0',
        '{"time":"2026-12-17T10:00:00Z","msg":"continuity pre-turn scan","msg":"continuity pre-turn scan","duration_ms":1,"bytes_read":1,"entries_read":1,"truncated":false,"outcome":"none","errors":0}',
        '{"time":"2026-12-17T10:00:00Z","msg":"continuity pre-turn scan","duration_ms":1,"duration_ms":2,"bytes_read":1,"entries_read":1,"truncated":false,"outcome":"none","errors":0}',
        scan_json("2026-12-17T10:00:00Z", "50", 1, 1, False, "none", 0),
        scan_json("2026-12-17T10:00:00Z", True, 1, 1, False, "none", 0),
        scan_json("2026-12-17T10:00:00Z", 1, 1.5, 1, False, "none", 0),
        scan_json("2026-12-17T10:00:00Z", 1, 1, 1, "false", "none", 0),
        scan_json("2026-12-17T10:00:00Z", 1, 1, 1, False, "mystery", 0),
        scan_json("2026-12-17T10:00:00Z", 1, 1, 1, False, "none", 2),
        scan_json(123, 1, 1, 1, False, "none", 0),
        '{"time":"2026-12-17T10:00:00Z","msg":"other","note":"' + SENSITIVE + '"}',
    ]


def integer_range_lines():
    max_value = str(INT64_MAX)
    overflow = "9223372036854775808"
    huge = "9" * 5000
    return [
        scan_text("2026-12-17T10:00:00Z", max_value, max_value, max_value, "false", "confirmed", 0)
        + ' extra="' + SENSITIVE + '"',
        '{"time":"2026-12-17T10:00:01Z","level":"INFO","msg":"continuity pre-turn scan",'
        f'"duration_ms":{max_value},"bytes_read":{max_value},"entries_read":{max_value},'
        f'"truncated":false,"outcome":"none","errors":0,"extra_huge":{huge}}}',
        scan_text("2026-12-17T10:00:00Z", overflow, 1, 1, "false", "none", 0),
        scan_text("2026-12-17T10:00:00Z", 1, overflow, 1, "false", "none", 0),
        scan_text("2026-12-17T10:00:00Z", huge, 1, 1, "false", "none", 0),
        scan_text("2026-12-17T10:00:00Z", "-1", 1, 1, "false", "none", 0),
        '{"time":"2026-12-17T10:00:00Z","msg":"continuity pre-turn scan","duration_ms":' + overflow + ',"bytes_read":1,"entries_read":1,"truncated":false,"outcome":"none","errors":0}',
        '{"time":"2026-12-17T10:00:00Z","msg":"continuity pre-turn scan","duration_ms":1,"bytes_read":' + overflow + ',"entries_read":1,"truncated":false,"outcome":"none","errors":0}',
        '{"time":"2026-12-17T10:00:00Z","msg":"continuity pre-turn scan","duration_ms":1,"bytes_read":1,"entries_read":' + huge + ',"truncated":false,"outcome":"none","errors":0}',
        '{"time":"2026-12-17T10:00:00Z","msg":"continuity pre-turn scan","duration_ms":1,"bytes_read":-1,"entries_read":1,"truncated":false,"outcome":"none","errors":0}',
    ]


class ScanWindowTest(unittest.TestCase):
    def run_helper(self, content, start=START, end=END, stdin=False):
        with tempfile.TemporaryDirectory() as tmp:
            if stdin:
                return subprocess.run(
                    [sys.executable, HELPER, start, end, "-"],
                    input=content,
                    capture_output=True,
                    text=True,
                    timeout=30,
                )
            path = os.path.join(tmp, "synthetic-scan.log")
            with open(path, "w", encoding="utf-8") as handle:
                handle.write(content)
            return subprocess.run(
                [sys.executable, HELPER, start, end, path],
                capture_output=True,
                text=True,
                timeout=30,
            )

    def parse_success(self, content, **kwargs):
        result = self.run_helper(content, **kwargs)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(result.stderr, "")
        self.assertNotIn(SENSITIVE, result.stdout + result.stderr)
        return json.loads(result.stdout), result.stdout

    def test_mixed_stream_filters_exact_msg_window_and_types(self):
        content = "\n".join(valid_mixed_lines() + ignored_mixed_lines()) + "\n"
        result, first_output = self.parse_success(content)
        self.assertEqual(
            result,
            {
                "window_start": START,
                "window_end": END,
                "scans": 4,
                "duration_ms_p50": None,
                "duration_ms_p95": None,
                "bytes_read_total": 1000,
                "entries_read_total": 14,
                "truncated": 1,
                "confirmed": 1,
                "none": 2,
                "unknown": 1,
                "errors": 1,
                "sample_status": "amostra insuficiente",
            },
        )
        _, second_output = self.parse_success(content)
        _, stdin_output = self.parse_success(content, stdin=True)
        self.assertEqual(first_output, second_output)
        self.assertEqual(first_output, stdin_output)

    def test_percentiles_only_with_at_least_100_valid_scans(self):
        def fixture(count):
            lines = []
            for index in range(1, count + 1):
                if index % 2 == 0:
                    lines.append(
                        scan_text(
                            "2026-12-17T12:00:00Z", index, 2, 3, "false", "none", 0
                        )
                    )
                else:
                    lines.append(
                        scan_json(
                            "2026-12-17T12:00:00Z", index, 2, 3, False, "none", 0
                        )
                    )
            return "\n".join(lines) + ("\n" if lines else "")

        empty, _ = self.parse_success("")
        self.assertEqual(empty["scans"], 0)
        self.assertEqual(empty["duration_ms_p50"], None)
        self.assertEqual(empty["duration_ms_p95"], None)
        self.assertEqual(empty["sample_status"], "amostra insuficiente")
        self.assertEqual(empty["bytes_read_total"], 0)
        self.assertEqual(empty["entries_read_total"], 0)
        self.assertEqual(empty["truncated"], 0)
        self.assertEqual(empty["confirmed"], 0)
        self.assertEqual(empty["none"], 0)
        self.assertEqual(empty["unknown"], 0)
        self.assertEqual(empty["errors"], 0)

        partial, _ = self.parse_success(fixture(99))
        self.assertEqual(partial["scans"], 99)
        self.assertEqual(partial["duration_ms_p50"], None)
        self.assertEqual(partial["duration_ms_p95"], None)
        self.assertEqual(partial["sample_status"], "amostra insuficiente")
        self.assertEqual(partial["bytes_read_total"], 198)
        self.assertEqual(partial["entries_read_total"], 297)

        exact, _ = self.parse_success(fixture(100))
        self.assertEqual(exact["scans"], 100)
        self.assertEqual(exact["duration_ms_p50"], 50)
        self.assertEqual(exact["duration_ms_p95"], 95)
        self.assertEqual(exact["sample_status"], "ok")
        self.assertEqual(exact["bytes_read_total"], 200)
        self.assertEqual(exact["entries_read_total"], 300)
        self.assertEqual(exact["none"], 100)

        above, _ = self.parse_success(fixture(101))
        self.assertEqual(above["scans"], 101)
        self.assertEqual(above["duration_ms_p50"], 51)
        self.assertEqual(above["duration_ms_p95"], 96)
        self.assertEqual(above["sample_status"], "ok")

    def test_integer_fields_are_explicit_non_negative_int64(self):
        content = "\n".join(integer_range_lines()) + "\n"
        result, output = self.parse_success(content)
        self.assertEqual(
            result,
            {
                "window_start": START,
                "window_end": END,
                "scans": 2,
                "duration_ms_p50": None,
                "duration_ms_p95": None,
                "bytes_read_total": 2 * INT64_MAX,
                "entries_read_total": 2 * INT64_MAX,
                "truncated": 0,
                "confirmed": 1,
                "none": 1,
                "unknown": 0,
                "errors": 0,
                "sample_status": "amostra insuficiente",
            },
        )
        if not hasattr(sys.flags, "int_max_str_digits"):
            return
        env = dict(os.environ, PYTHONINTMAXSTRDIGITS="0")
        with tempfile.TemporaryDirectory() as tmp:
            path = os.path.join(tmp, "synthetic-int64.log")
            with open(path, "w", encoding="utf-8") as handle:
                handle.write(content)
            disabled = subprocess.run(
                [sys.executable, HELPER, START, END, path],
                capture_output=True,
                text=True,
                timeout=30,
                env=env,
            )
        self.assertEqual(disabled.returncode, 0, disabled.stderr)
        self.assertEqual(disabled.stdout, output)

    def test_input_errors_are_not_reported_as_zero_sample(self):
        with tempfile.TemporaryDirectory() as tmp:
            missing = os.path.join(tmp, "missing-synthetic.log")
            result = subprocess.run(
                [sys.executable, HELPER, START, END, missing],
                capture_output=True,
                text=True,
                timeout=30,
            )
            self.assertNotEqual(result.returncode, 0)
            self.assertEqual(result.stdout, "")
            self.assertTrue(result.stderr.strip())
            self.assertNotIn(SENSITIVE, result.stdout + result.stderr)
            self.assertNotIn(missing, result.stderr)

        for start, end in (
            (END, START),
            ("not-a-time", END),
            (START, "not-a-time"),
        ):
            result = self.run_helper("", start=start, end=end)
            self.assertNotEqual(result.returncode, 0)
            self.assertEqual(result.stdout, "")
            self.assertTrue(result.stderr.strip())


if __name__ == "__main__":
    unittest.main()