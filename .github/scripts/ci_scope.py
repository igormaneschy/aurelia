#!/usr/bin/env python3
"""Conservative CI impact selector for the Aurelia CI migration.

The script emits a small versioned JSON contract with only the execution mode
and logical job selection. It is deterministic, uses only the Python standard
library, performs no network access and never executes repository paths.
"""

from __future__ import annotations

import argparse
import json
import os
import re
import subprocess
import sys
from typing import Any

CONTRACT_VERSION = 1
JOB_KEYS = (
    "lint",
    "security",
    "test-build",
    "bridge-typecheck",
    "desktop-rune",
    "tui",
)
DOCS_PREFIXES = ("docs/", ".specs/", "openspec/", "notes/")
SHARED_GO_FILES = {"go.mod", "go.sum"}
GO_PREFIXES = ("cmd/", "internal/", "pkg/", "e2e/")
GO_IPC_PREFIXES = ("internal/ipc/", "internal/transport/")
TUI_PREFIXES = ("cmd/aurelia-tui/", "internal/tui/", "internal/tuisessions/")
BRIDGE_PREFIX = "bridge/"
BRIDGE_GO_SYNC_FILES = {"bridge/index.ts", "bridge/package.json"}
EMBEDDED_BRIDGE_FILES = {"internal/bridge/bundle.ts", "internal/bridge/bundle.js"}
RUNE_PREFIX = "desktop-rune/"
RUNE_IPC_PREFIX = "desktop-rune/crates/aurelia-ipc/"
RUNE_GO_SYNC_FILES = {
    "desktop-rune/Cargo.toml",
    "desktop-rune/Cargo.lock",
    "desktop-rune/crates/aurelia-ipc/Cargo.toml",
}
RUNE_BUILD_OUTPUT_PREFIX = "desktop-rune/target/"
OWN_CI_FILES = {"Makefile"}
OWN_CI_PREFIXES = (".github/", "scripts/")
SHA_RE = re.compile(r"^[0-9a-fA-F]{7,64}$")
ZERO_SHA_RE = re.compile(r"^0+$")


def _empty_selection() -> dict[str, bool]:
    return {key: False for key in JOB_KEYS}


def _full(reason: str) -> dict[str, Any]:
    return {
        "version": CONTRACT_VERSION,
        "mode": "full",
        "selection": {key: True for key in JOB_KEYS},
        "reasons": [reason],
    }


def _selected(jobs: set[str], reasons: set[str]) -> dict[str, Any]:
    selection = _empty_selection()
    for job in jobs:
        selection[job] = True
    ordered_reasons = sorted(reasons) if reasons else ["no-impact"]
    return {
        "version": CONTRACT_VERSION,
        "mode": "selected",
        "selection": selection,
        "reasons": ordered_reasons,
    }


def _is_safe_path(path: str) -> bool:
    if not path or path.startswith("/") or "\\" in path or "\x00" in path:
        return False
    segments = path.split("/")
    if any(segment in ("", ".", "..") for segment in segments):
        return False
    return True


def _is_docs_only(path: str) -> bool:
    if path.endswith(".md") and "/" not in path:
        return True
    return path.startswith(DOCS_PREFIXES)


def _early_classification(path: str) -> tuple[str, set[str], set[str]] | None:
    if not _is_safe_path(path):
        return "full", set(), {"invalid-path"}
    if path in OWN_CI_FILES or path.startswith(OWN_CI_PREFIXES):
        return "full", set(), {"own-ci"}
    if path.startswith(RUNE_BUILD_OUTPUT_PREFIX):
        return "full", set(), {"rune-build-output"}
    if _is_docs_only(path):
        return "docs", set(), {"docs-only"}
    return None


def _collect_go_jobs(path: str, jobs: set[str], reasons: set[str]) -> None:
    go_input = (
        path.endswith(".go")
        or path in SHARED_GO_FILES
        or path.startswith(GO_PREFIXES)
    )
    if go_input:
        jobs.update(("lint", "security", "test-build", "tui"))
        reasons.add("go")
    if path.startswith(TUI_PREFIXES):
        jobs.add("tui")
        reasons.add("tui")
    if path.startswith(GO_IPC_PREFIXES):
        jobs.add("desktop-rune")
        reasons.add("ipc-go")


def _collect_bridge_jobs(path: str, jobs: set[str], reasons: set[str]) -> None:
    if path.startswith(BRIDGE_PREFIX):
        jobs.add("bridge-typecheck")
        reasons.add("bridge")
        if path in BRIDGE_GO_SYNC_FILES:
            jobs.add("test-build")
            reasons.add("bridge-go-sync")
    if path in EMBEDDED_BRIDGE_FILES:
        jobs.update(("lint", "security", "test-build", "tui", "bridge-typecheck"))
        reasons.update(("go", "bridge", "embedded-bridge"))


def _collect_rune_jobs(path: str, jobs: set[str], reasons: set[str]) -> None:
    if path.startswith(RUNE_IPC_PREFIX) or path in RUNE_GO_SYNC_FILES:
        jobs.update(("test-build", "desktop-rune"))
        reasons.add("rune-ipc")
    elif path.startswith(RUNE_PREFIX):
        jobs.add("desktop-rune")
        reasons.add("rune")


def _classify_path(path: str) -> tuple[str, set[str], set[str]]:
    """Return (kind, jobs, reasons); kind is ok, full or docs."""
    early = _early_classification(path)
    if early is not None:
        return early
    jobs: set[str] = set()
    reasons: set[str] = set()
    _collect_go_jobs(path, jobs, reasons)
    _collect_bridge_jobs(path, jobs, reasons)
    _collect_rune_jobs(path, jobs, reasons)
    if not jobs:
        return "full", set(), {"unknown-path"}
    return "ok", jobs, reasons


def _classify_paths(paths: list[str]) -> dict[str, Any]:
    jobs: set[str] = set()
    reasons: set[str] = set()
    saw_docs = False
    for path in paths:
        kind, path_jobs, path_reasons = _classify_path(path)
        if kind == "full":
            return _full(sorted(path_reasons)[0])
        if kind == "docs":
            saw_docs = True
            reasons.update(path_reasons)
            continue
        jobs.update(path_jobs)
        reasons.update(path_reasons)
    if not paths:
        return _full("empty-diff")
    if not jobs and not saw_docs:
        return _full("unknown-path")
    return _selected(jobs, reasons)


def _decode_path(raw: bytes) -> str | None:
    try:
        return raw.decode("utf-8")
    except UnicodeDecodeError:
        return None


def _parse_status_tokens(tokens: list[bytes]) -> tuple[list[str], str | None]:
    paths: list[str] = []
    index = 0
    count = len(tokens)
    while index < count:
        raw_status = tokens[index]
        index += 1
        if raw_status == b"" and index == count:
            break
        if raw_status == b"":
            return [], "malformed-input"
        status = _decode_path(raw_status)
        if status is None:
            return [], "non-utf8"
        code = status[:1]
        if code in ("R", "C"):
            if index + 2 > count:
                return [], "malformed-input"
            raw_a, raw_b = tokens[index], tokens[index + 1]
            index += 2
            decoded = (_decode_path(raw_a), _decode_path(raw_b))
            if decoded[0] is None or decoded[1] is None:
                return [], "non-utf8"
            paths.extend(decoded)
        elif code in ("A", "M", "D"):
            if index + 1 > count:
                return [], "malformed-input"
            decoded = _decode_path(tokens[index])
            index += 1
            if decoded is None:
                return [], "non-utf8"
            paths.append(decoded)
        else:
            return [], "unknown-status"
    return paths, None


def parse_name_status(data: bytes) -> tuple[list[str], str | None]:
    if b"\x00" in data:
        tokens = data.split(b"\x00")
        return _parse_status_tokens(tokens)
    if not data:
        return [], None
    paths: list[str] = []
    for line in data.split(b"\n"):
        if line.endswith(b"\r"):
            line = line[:-1]
        if line == b"":
            continue
        try:
            text = line.decode("utf-8")
        except UnicodeDecodeError:
            return [], "non-utf8"
        fields = text.split("\t")
        if len(fields) < 2:
            return [], "malformed-input"
        code = fields[0][:1]
        if code in ("R", "C"):
            if len(fields) != 3:
                return [], "malformed-input"
            paths.extend(fields[1:3])
        elif code in ("A", "M", "D"):
            if len(fields) != 2:
                return [], "malformed-input"
            paths.append(fields[1])
        else:
            return [], "unknown-status"
    return paths, None


def _valid_sha(value: Any) -> bool:
    return (
        isinstance(value, str)
        and bool(SHA_RE.match(value))
        and not bool(ZERO_SHA_RE.match(value))
    )


def _load_event_payload() -> dict[str, Any]:
    path = os.environ.get("GITHUB_EVENT_PATH")
    if not path:
        return {}
    try:
        with open(path, "r", encoding="utf-8") as handle:
            payload = json.load(handle)
    except (OSError, ValueError):
        return {}
    return payload if isinstance(payload, dict) else {}


def _nested(payload: dict[str, Any], *keys: str) -> str | None:
    current: Any = payload
    for key in keys:
        if not isinstance(current, dict):
            return None
        current = current.get(key)
    return current if isinstance(current, str) else None


def _resolve_git_shas(
    event: str,
    args: argparse.Namespace,
    payload: dict[str, Any],
) -> tuple[str | None, str | None]:
    if event == "pull_request":
        base = (
            args.base
            or os.environ.get("PR_BASE_SHA")
            or _nested(payload, "pull_request", "base", "sha")
        )
        head = (
            args.head
            or os.environ.get("PR_HEAD_SHA")
            or _nested(payload, "pull_request", "head", "sha")
        )
        return base, head
    base = (
        args.base
        or os.environ.get("PUSH_BEFORE_SHA")
        or (payload.get("before") if isinstance(payload.get("before"), str) else None)
    )
    head = (
        args.head
        or os.environ.get("PUSH_AFTER_SHA")
        or (payload.get("after") if isinstance(payload.get("after"), str) else None)
        or os.environ.get("GITHUB_SHA")
    )
    return base, head


def _run_git(arguments: list[str]) -> subprocess.CompletedProcess[bytes] | None:
    try:
        result = subprocess.run(
            ["git", *arguments],
            stdout=subprocess.PIPE,
            stderr=subprocess.PIPE,
            timeout=30,
            check=False,
        )
    except (OSError, subprocess.SubprocessError):
        return None
    return result


def _select_from_git(
    event: str,
    args: argparse.Namespace,
    payload: dict[str, Any],
) -> dict[str, Any]:
    base, head = _resolve_git_shas(event, args, payload)
    if not _valid_sha(base):
        return _full("missing-base")
    if not _valid_sha(head):
        return _full("missing-head")
    diff_base = base
    if event == "pull_request":
        merge = _run_git(["merge-base", base, head])
        if merge is None:
            return _full("git-error")
        if merge.returncode != 0:
            return _full("missing-merge-base")
        candidate = merge.stdout.decode("utf-8", errors="replace").strip()
        if not _valid_sha(candidate):
            return _full("missing-merge-base")
        diff_base = candidate
    diff = _run_git(["diff", "--name-status", "--no-renames", "-z", diff_base, head])
    if diff is None:
        return _full("git-error")
    if diff.returncode != 0:
        return _full("diff-failed")
    paths, error = parse_name_status(diff.stdout)
    if error is not None:
        return _full(error)
    if not paths:
        return _full("empty-diff")
    return _classify_paths(paths)


def _select_fixture(
    args: argparse.Namespace,
    fixture_path: str,
) -> dict[str, Any]:
    try:
        if fixture_path == "-":
            data = sys.stdin.buffer.read()
        else:
            with open(fixture_path, "rb") as handle:
                data = handle.read()
    except OSError:
        return _full("input-error")
    paths, error = parse_name_status(data)
    if error is not None:
        return _full(error)
    if not paths:
        return _full("empty-diff")
    return _classify_paths(paths)


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description="Conservative Aurelia CI selector")
    parser.add_argument("--files-from", metavar="PATH")
    parser.add_argument("--event")
    parser.add_argument("--ref")
    parser.add_argument("--base")
    parser.add_argument("--head")
    args = parser.parse_args(argv)

    if args.files_from is not None:
        payload: dict[str, Any] = {}
        event = args.event or "pull_request"
        ref = args.ref or ""
    else:
        payload = _load_event_payload()
        event = args.event or os.environ.get("GITHUB_EVENT_NAME", "")
        ref = (
            args.ref
            or os.environ.get("GITHUB_REF")
            or (payload.get("ref") if isinstance(payload.get("ref"), str) else "")
        )

    if event in ("release", "workflow_dispatch"):
        result = _full("always-full-event")
    elif event == "push" and ref.startswith("refs/tags/"):
        result = _full("tag")
    elif event not in ("pull_request", "push"):
        result = _full("unknown-event")
    elif args.files_from is not None:
        result = _select_fixture(args, args.files_from)
    else:
        result = _select_from_git(event, args, payload)

    sys.stdout.write(
        json.dumps(result, sort_keys=True, separators=(",", ":")) + "\n"
    )
    sys.stdout.flush()
    return 0


if __name__ == "__main__":
    raise SystemExit(main())