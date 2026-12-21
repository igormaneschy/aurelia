#!/usr/bin/env python3
"""Local change-scope builder for `=make validate` (reuses the CI selector).

The CI selection contract lives in .github/scripts/ci_scope.py (versioned
JSON: mode + per-job booleans + reasons). This module never modifies that
contract: it collects the local change set -- committed branch-vs-merge-base
diff, staged changes, unstaged changes and untracked files -- encodes it as a
git name-status payload and feeds it to ci_scope.py's hermetic fixture mode
(`--files-from -`). Every failure path (missing main ref, merge-base failure,
git errors, selector errors) degrades to the conservative full selection the
selector itself defines, so local validation can never go green on a guess.

Untracked files are listed with `git ls-files --others --exclude-standard`,
so .gitignore (including the tmp/ tool cache) keeps build output out of the
scope. Renames are deliberately expanded: diffs run with `--no-renames`, so a
rename contributes both the deleted and the added path, matching how the CI
selector's git mode treats renames. An empty change set is reported by the
selector as full(empty-diff); that conservative verdict is kept as-is.

The single exception to ".gitignore keeps build output out of the scope" is
the standalone IPC crate's generated residue, which has no gitignore rule:
the untracked lock at the exact path desktop-rune/crates/aurelia-ipc/Cargo.lock
and the crate's untracked target/ tree are dropped from the UNTRACKED list
only. local_checks.py always tests that crate from an isolated tool-cache
copy, so the residue is regenerated build output the CI checkout never has.
Nothing else is ever filtered: tracked/staged locks, crate sources, other
locks and every diff path reach the real CI selector untouched, so local
selection never becomes narrower than CI's.
"""
from __future__ import annotations

import argparse
import json
import os
import subprocess
import sys
from pathlib import Path
from typing import Any

REPO_ROOT = Path(__file__).resolve().parents[2]
CI_SCOPE_SCRIPT = REPO_ROOT / ".github" / "scripts" / "ci_scope.py"

JOB_KEYS = (
    "lint",
    "security",
    "test-build",
    "bridge-typecheck",
    "desktop-rune",
    "tui",
)

# Generated build residue of the standalone IPC crate: the untracked lock at
# this exact path and the crate's untracked target/ tree are dropped from the
# untracked list only (module docstring). Tracked/staged paths and every
# other path are never filtered here. local_checks.py mirrors these paths
# when it decides whether the isolated IPC copy may carry a lock.
IPC_RESIDUE_LOCK_PATH = "desktop-rune/crates/aurelia-ipc/Cargo.lock"
IPC_RESIDUE_TARGET_PREFIX = "desktop-rune/crates/aurelia-ipc/target/"


def _is_ipc_build_residue(path: bytes) -> bool:
    """True only for the untracked IPC lock/target paths excluded from
    selection: the exact generated lock path, or the crate's generated
    target/ tree. Paths are compared as bytes, matching git's -z output
    (repo-relative, no quoting).
    """
    return path == IPC_RESIDUE_LOCK_PATH.encode("utf-8") or path.startswith(
        IPC_RESIDUE_TARGET_PREFIX.encode("utf-8")
    )


def full_selection(reason: str) -> dict[str, Any]:
    """Conservative full selection in the exact ci_scope.py contract shape."""
    return {
        "version": 1,
        "mode": "full",
        "selection": {key: True for key in JOB_KEYS},
        "reasons": [reason],
    }


def _run_git(args: list[str], cwd: str) -> subprocess.CompletedProcess[bytes] | None:
    try:
        return subprocess.run(
            ["git", *args],
            cwd=cwd,
            stdout=subprocess.PIPE,
            stderr=subprocess.PIPE,
            timeout=30,
            check=False,
        )
    except (OSError, subprocess.SubprocessError):
        return None


def _resolve_main_ref(cwd: str, main_ref: str | None) -> str | None:
    # An explicitly named ref (argument or env) is honored strictly: no silent
    # fallback to main, which could scope against the wrong base. Only the
    # default path degrades main -> origin/main.
    explicit = main_ref or os.environ.get("AURELIA_VALIDATE_MAIN_REF")
    if explicit:
        candidates = [explicit]
    else:
        candidates = ["main", "origin/main"]
    for candidate in candidates:
        probe = _run_git(["rev-parse", "--verify", candidate + "^{commit}"], cwd)
        if probe is not None and probe.returncode == 0 and probe.stdout.strip():
            return candidate
    return None


def collect_status_payload(
    cwd: str, main_ref: str | None = None
) -> tuple[bytes | None, str | None]:
    """Return `(payload, None)` or `(None, reason)`; never a partial payload.

    Payload layout is git name-status -z records: committed diff against
    merge-base(main, HEAD), then staged, then unstaged, then untracked files
    synthesized as added paths. The untracked synthesis drops only the IPC
    crate's generated residue (module docstring); diffs are never filtered.
    """
    ref = _resolve_main_ref(cwd, main_ref)
    if ref is None:
        return None, "missing-base"
    merge = _run_git(["merge-base", ref, "HEAD"], cwd)
    if merge is None or merge.returncode != 0:
        return None, "missing-merge-base"
    merge_base_sha = merge.stdout.decode("utf-8", errors="replace").strip()
    parts: list[bytes] = []
    diff_args_list = (
        ["diff", "--name-status", "--no-renames", "-z", merge_base_sha, "HEAD"],
        ["diff", "--cached", "--name-status", "--no-renames", "-z"],
        ["diff", "--name-status", "--no-renames", "-z"],
    )
    for diff_args in diff_args_list:
        result = _run_git(diff_args, cwd)
        if result is None:
            return None, "git-error"
        if result.returncode != 0:
            return None, "diff-failed"
        parts.append(result.stdout)
    listed = _run_git(["ls-files", "--others", "--exclude-standard", "-z"], cwd)
    if listed is None:
        return None, "git-error"
    if listed.returncode != 0:
        return None, "diff-failed"
    untracked = b"".join(
        b"A\x00" + path + b"\x00"
        for path in listed.stdout.split(b"\x00")
        if path and not _is_ipc_build_residue(path)
    )
    parts.append(untracked)
    return b"".join(parts), None


def _is_valid_contract(parsed: Any) -> bool:
    """Validate the real selector contract: version 1, mode selected|full,
    exact JOB_KEYS and boolean values only. Anything else is a malfunction."""
    if not isinstance(parsed, dict) or parsed.get("version") != 1:
        return False
    if parsed.get("mode") not in ("selected", "full"):
        return False
    selection = parsed.get("selection")
    if not isinstance(selection, dict) or set(selection) != set(JOB_KEYS):
        return False
    return all(isinstance(value, bool) for value in selection.values())


def select(payload: bytes) -> dict[str, Any]:
    """Feed a name-status payload to the real CI selector (fixture mode).

    Any selector malfunction degrades to full("selector-error"): the local
    verdict must never be narrower than the CI selector's conservative one.
    """
    try:
        result = subprocess.run(
            [
                sys.executable,
                str(CI_SCOPE_SCRIPT),
                "--files-from",
                "-",
                "--event",
                "pull_request",
            ],
            input=payload,
            stdout=subprocess.PIPE,
            stderr=subprocess.PIPE,
            timeout=30,
            check=False,
        )
    except (OSError, subprocess.SubprocessError):
        return full_selection("selector-error")
    if result.returncode != 0:
        return full_selection("selector-error")
    try:
        parsed = json.loads(result.stdout.decode("utf-8"))
    except (UnicodeDecodeError, ValueError):
        return full_selection("selector-error")
    if not _is_valid_contract(parsed):
        return full_selection("selector-error")
    return parsed


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(
        description="Local change scope via the CI selector (JSON on stdout)"
    )
    parser.add_argument("--cwd", default=str(REPO_ROOT))
    parser.add_argument("--main-ref", default=None)
    args = parser.parse_args(argv)
    payload, error = collect_status_payload(args.cwd, args.main_ref)
    selection = full_selection(error) if error is not None else select(payload)
    sys.stdout.write(
        json.dumps(selection, sort_keys=True, separators=(",", ":")) + "\n"
    )
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
