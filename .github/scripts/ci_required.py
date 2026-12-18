#!/usr/bin/env python3
"""Fail-closed ci-required aggregator for the Aurelia CI migration.

Receives only the selector's logical JSON contract and the GitHub ``needs``
results. Pure Python standard library: no network, no repository secrets and
no execution of repository build code.

The selector still emits the `desktop-rune` boolean because it drives the
visible, conditional macOS Rune/IPC job. That job is intentionally outside both
profiles and ``needs``: it is non-blocking, like the legacy non-required
`desktop-rune`, so its cancellation or runner unavailability never fails the
aggregator.
"""

from __future__ import annotations

import argparse
import json
import os
import sys
from typing import Any

# `desktop-rune` stays a valid selector key for the visible conditional job
# even though it is deliberately absent from every profile below.
ALLOWED_SELECTION_KEYS = frozenset(
    {
        "lint",
        "security",
        "test-build",
        "bridge-typecheck",
        "desktop-rune",
        "tui",
    }
)
ALLOWED_MODES = frozenset({"full", "selected"})
ALLOWED_RESULTS = frozenset({"success", "failure", "cancelled", "skipped"})
ALLOWED_TOP_KEYS = frozenset({"version", "mode", "selection", "reasons"})
REQUIRED_TOP_KEYS = frozenset({"version", "mode", "selection"})
ALLOWED_NEED_FIELDS = frozenset({"result", "outputs"})

PROFILES: dict[str, dict[str, Any]] = {
    "next": {
        "selector": "next-changes",
        "jobs": {
            "lint": "next-lint",
            "security": "next-security",
            "test-build": "next-test-build",
            "bridge-typecheck": "next-bridge-typecheck",
        },
        "tui": [
            "next-tui-linux-amd64",
            "next-tui-linux-arm64",
            "next-tui-darwin-amd64",
            "next-tui-darwin-arm64",
        ],
    },
    "final": {
        "selector": "changes",
        "jobs": {
            "lint": "lint",
            "security": "security",
            "test-build": "test-build",
            "bridge-typecheck": "bridge-typecheck",
        },
        "tui": [
            "tui-linux-amd64",
            "tui-linux-arm64",
            "tui-darwin-amd64",
            "tui-darwin-arm64",
        ],
    },
}


def _no_duplicate_keys(pairs: list[tuple[str, Any]]) -> dict[str, Any]:
    result: dict[str, Any] = {}
    for key, value in pairs:
        if key in result:
            raise ValueError(f"duplicate JSON key: {key}")
        result[key] = value
    return result


def _load_json(text: str, label: str) -> Any:
    if not isinstance(text, str) or not text.strip():
        raise ValueError(f"missing {label} JSON")
    try:
        return json.loads(text, object_pairs_hook=_no_duplicate_keys)
    except ValueError as exc:
        if "duplicate JSON key" in str(exc):
            raise
        raise ValueError(f"{label} JSON is invalid: {exc}") from exc


def _validate_selection_header(obj: Any) -> tuple[str, dict[str, Any]]:
    if not isinstance(obj, dict):
        raise ValueError("selection JSON must be an object")
    keys = set(obj)
    missing = REQUIRED_TOP_KEYS - keys
    if missing:
        raise ValueError(f"selection JSON missing keys: {sorted(missing)}")
    unexpected = keys - ALLOWED_TOP_KEYS
    if unexpected:
        raise ValueError(f"selection JSON has unexpected keys: {sorted(unexpected)}")
    version = obj["version"]
    if type(version) is not int or version != 1:
        raise ValueError(f"selection version must be integer 1, got {version!r}")
    mode = obj["mode"]
    if not isinstance(mode, str) or mode not in ALLOWED_MODES:
        raise ValueError(f"selection mode is invalid: {mode!r}")
    selection = obj["selection"]
    if not isinstance(selection, dict):
        raise ValueError("selection.selection must be an object")
    return mode, selection


def _validate_selection_values(mode: str, selection: dict[str, Any]) -> None:
    selection_keys = set(selection)
    missing = ALLOWED_SELECTION_KEYS - selection_keys
    unexpected = selection_keys - ALLOWED_SELECTION_KEYS
    if missing or unexpected:
        raise ValueError(
            "selection keys mismatch: "
            f"missing={sorted(missing)} unexpected={sorted(unexpected)}"
        )
    for key, value in selection.items():
        if type(value) is not bool:
            raise ValueError(f"selection[{key}] must be boolean")
    if mode == "full" and not all(selection.values()):
        raise ValueError("mode full requires every logical job selected")


def _validate_selection_reasons(obj: dict[str, Any]) -> None:
    if "reasons" not in obj:
        return
    reasons = obj["reasons"]
    if not isinstance(reasons, list) or any(not isinstance(item, str) for item in reasons):
        raise ValueError("selection reasons must be a list of strings")


def _validate_selection(obj: Any) -> dict[str, Any]:
    mode, selection = _validate_selection_header(obj)
    _validate_selection_values(mode, selection)
    _validate_selection_reasons(obj)
    return obj


def _validate_needs(obj: Any, profile_name: str) -> dict[str, str]:
    if not isinstance(obj, dict):
        raise ValueError("needs JSON must be an object")
    profile = PROFILES[profile_name]
    expected_ids = [
        profile["selector"],
        *profile["jobs"].values(),
        *profile["tui"],
    ]
    expected_set = set(expected_ids)
    present = set(obj)
    missing = expected_set - present
    unexpected = present - expected_set
    if missing:
        raise ValueError(f"needs is missing jobs: {sorted(missing)}")
    if unexpected:
        raise ValueError(f"needs contains unexpected jobs: {sorted(unexpected)}")
    results: dict[str, str] = {}
    for job_id in sorted(expected_set):
        entry = obj[job_id]
        if not isinstance(entry, dict):
            raise ValueError(f"needs[{job_id}] must be an object")
        entry_keys = set(entry)
        unknown_fields = entry_keys - ALLOWED_NEED_FIELDS
        if unknown_fields:
            raise ValueError(
                f"needs[{job_id}] has unexpected keys: {sorted(unknown_fields)}"
            )
        if "result" not in entry:
            raise ValueError(f"needs[{job_id}] missing result")
        if "outputs" in entry and not isinstance(entry["outputs"], dict):
            raise ValueError(f"needs[{job_id}].outputs must be an object")
        result = entry["result"]
        if not isinstance(result, str) or result not in ALLOWED_RESULTS:
            raise ValueError(f"needs[{job_id}] has unknown result: {result!r}")
        results[job_id] = result
    return results


def evaluate(selection_obj: Any, needs_obj: Any, profile_name: str) -> list[str]:
    selection = _validate_selection(selection_obj)
    results = _validate_needs(needs_obj, profile_name)
    profile = PROFILES[profile_name]
    errors: list[str] = []

    selector_job = profile["selector"]
    if results[selector_job] != "success":
        errors.append(
            f"selector job {selector_job} result={results[selector_job]}, expected success"
        )

    logical = selection["selection"]
    for logical_key, job_id in sorted(profile["jobs"].items()):
        result = results[job_id]
        if logical[logical_key]:
            if result != "success":
                errors.append(
                    f"expected job {job_id} result={result}, expected success"
                )
        elif result not in ("skipped", "success"):
            errors.append(
                f"unexpected job {job_id} result={result} when not selected"
            )

    tui_expected = logical["tui"]
    for job_id in profile["tui"]:
        result = results[job_id]
        if tui_expected:
            if result != "success":
                errors.append(
                    f"TUI target {job_id} result={result}, expected success"
                )
        elif result != "skipped":
            errors.append(
                f"TUI target {job_id} result={result}, expected skipped when not selected"
            )
    return errors


def _read_input(
    json_arg: str | None,
    file_arg: str | None,
    env_name: str,
    label: str,
) -> str:
    if json_arg is not None and file_arg is not None:
        raise ValueError(f"provide only one of --{label}-json/--{label}-file")
    if json_arg is not None:
        return json_arg
    if file_arg is not None:
        if file_arg == "-":
            return sys.stdin.read()
        with open(file_arg, "r", encoding="utf-8") as handle:
            return handle.read()
    env_value = os.environ.get(env_name)
    if env_value is None:
        raise ValueError(f"missing {label} JSON")
    return env_value


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description="Fail-closed ci-required aggregator")
    parser.add_argument("--profile", required=True, choices=sorted(PROFILES))
    parser.add_argument("--selection-json")
    parser.add_argument("--selection-file")
    parser.add_argument("--needs-json")
    parser.add_argument("--needs-file")
    args = parser.parse_args(argv)

    try:
        selection_text = _read_input(
            args.selection_json, args.selection_file, "SELECTION_JSON", "selection"
        )
        needs_text = _read_input(
            args.needs_json, args.needs_file, "NEEDS_JSON", "needs"
        )
        selection_obj = _load_json(selection_text, "selection")
        needs_obj = _load_json(needs_text, "needs")
        errors = evaluate(selection_obj, needs_obj, args.profile)
    except (ValueError, OSError) as exc:
        print(f"ci-required: FAIL profile={args.profile}: {exc}", file=sys.stderr)
        return 1

    if errors:
        for error in errors:
            print(f"ci-required: FAIL profile={args.profile}: {error}", file=sys.stderr)
        return 1
    mode = selection_obj["mode"]
    print(f"ci-required: PASS profile={args.profile} mode={mode}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())