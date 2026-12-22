#!/usr/bin/env python3
"""Run the .github/workflows/ci.yml check matrix locally.

`=make validate` mirrors the CI selector: only the jobs ci_scope.py selects
for the current change set run, with the exact tool pins ci.yml declares (Go
1.27.5 for security/test-build/TUI; Go 1.27.0 + golangci-lint v2.13.2 for
lint; Node 26.14.0 for bridge; Rust 1.100.1 for desktop-rune).
`=make validate-full` runs every CI job regardless of the change set.

Fail-closed by contract (no false green):

- Tool pins are enforced, never silently substituted: a missing or drifted
  local tool fails the job with remediation text instead of producing a
  green CI would not reproduce. Pinned binaries install into the git-
  ignored tmp/local-validate/bin cache; nothing global is touched.
- The verdict comes from the real aggregator
  .github/scripts/ci_required.py --profile final, fed with the selector JSON
  and per-job results: a selected job failure fails the run, unselected
  jobs must be reported skipped, and a job that was selected but never
  ran counts as failure.
- desktop-rune is deliberately absent from ci_required's needs (non-blocking
  in CI), but the LOCAL verdict is stricter: any selected job -- Rune/IPC
  included -- that fails or is absent blocks make validate even when
  ci_required passes.
- The gitleaks secret scan (gitleaks.yml) stays remote and is never run here.

Bridge checks never write to tracked files: the bundle build is isolated
(output redirected into the git-ignored tool cache) and sync is verified
with cmp and `git diff --stat --exit-code`, so pre-existing local edits
to bridge/bundle.js are detected, never overwritten.

The standalone IPC crate test is isolated the same way and ALWAYS from a
copy: the source tree's Cargo.lock and target/ residue is never consumed,
deleted or modified. Only a versioned (tracked/staged) lock is carried into
the copy, there with --locked; an untracked local lock stays in place and
out of the run, matching the lock-less CI checkout (CI parity). When the
tracked state cannot be determined (git probe failure), the job fails
BEFORE copying or running cargo: indeterminate is never treated as
untracked.

Local-only additions (supersets of CI, never replacements): `go vet` inside
test-build and a hard `openspec validate --all --strict` gate (CI has no
openspec job; the repo convention requires it).

A short TMPDIR under /tmp is exported for the whole run because macOS unix
socket paths (sun_path, 104 bytes) do not fit the default long per-user temp
dir; IPC tests rely on unix sockets.
"""
from __future__ import annotations

import argparse
import json
import os
import shlex
import shutil
import subprocess
import sys
import tempfile
import time
from pathlib import Path
from typing import Any, Callable

REPO_ROOT = Path(__file__).resolve().parents[2]
CI_REQUIRED_SCRIPT = REPO_ROOT / ".github" / "scripts" / "ci_required.py"

# --- CI pins: contract-tested against ci.yml by local_checks_test.py ---
GO_SECURITY_TOOLCHAIN = "1.27.5"
GO_LINT_TOOLCHAIN = "1.27.0"
GOLANGCI_LINT_VERSION = "v2.13.2"
GOSEC_VERSION = "v2.30.0"
GOVULNCHECK_VERSION = "v1.11.0"
NODE_VERSION = "26.14.0"
RUST_TOOLCHAIN = "1.100.1"
LINT_ARGS = "--timeout=5m ./..."
GOSEC_INCLUDES = "G401,G402,G404,G501,G502,G503,G504,G505,G506,G507,G601,G602"
RACE_PKGS = "./internal/pipeline ./internal/telegram ./internal/bridge"
GO_BUILD_CMD = 'go build -trimpath -ldflags "-s -w" -o ./build/aurelia ./cmd/aurelia'

TUI_TARGETS = (
    ("linux", "amd64"),
    ("linux", "arm64"),
    ("darwin", "amd64"),
    ("darwin", "arm64"),
)
TUI_JOBS = tuple(f"tui-{goos}-{arch}" for goos, arch in TUI_TARGETS)
JOB_ORDER = (
    "lint",
    "security",
    "test-build",
    "bridge-typecheck",
    "desktop-rune",
    *TUI_JOBS,
)
LOGICAL_JOBS = ("lint", "security", "test-build", "bridge-typecheck")
SELECTION_KEYS = LOGICAL_JOBS + ("desktop-rune", "tui")
REMOTE_ONLY_JOBS = ("gitleaks",)

TOOL_CACHE_DIR = REPO_ROOT / "tmp" / "local-validate" / "bin"

# The standalone IPC crate sits outside the desktop-rune workspace. Its
# source-tree Cargo.lock and target/ are local build residue: the CI
# checkout has no lock, and run_ipc_crate_tests always tests from an
# isolated tool-cache copy (never in place). local_scope.py mirrors these
# paths to keep untracked residue out of the local selection.
IPC_CRATE_REL_DIR = "desktop-rune/crates/aurelia-ipc"
IPC_CRATE_LOCK_REL_PATH = f"{IPC_CRATE_REL_DIR}/Cargo.lock"

# Tracked-state classification of the IPC crate lock, returned by
# _probe_ipc_lock_tracking. A git probe failure is INDETERMINATE -- never
# silently untracked: a versioned lock must never be dropped from the
# isolated copy or run without --locked on a guess, so the IPC job fails
# before copying or running cargo when the state is unknown.
IPC_LOCK_TRACKED = "tracked"
IPC_LOCK_UNTRACKED = "untracked"
IPC_LOCK_INDETERMINATE = "indeterminate"
STEP_TIMEOUT_SECONDS = 3600
INSTALL_TIMEOUT_SECONDS = 1800

# Set by main() before jobs run; merged into every step environment.
_RUN_ENV: dict[str, str] = {}


class ToolProvisionError(RuntimeError):
    pass


# --- selection / plan / needs (pure, unit-tested) ---


def build_full_selection() -> dict[str, Any]:
    return {
        "version": 1,
        "mode": "full",
        "selection": {key: True for key in SELECTION_KEYS},
        "reasons": ["validate-full"],
    }


def selection_to_jobs(selection: dict[str, Any]) -> list[str]:
    """Expand a selector contract into the ordered local job plan."""
    if selection["mode"] == "full":
        return list(JOB_ORDER)
    chosen = selection["selection"]
    jobs: list[str] = []
    for job in JOB_ORDER:
        if job in TUI_JOBS:
            if chosen["tui"]:
                jobs.append(job)
        elif chosen[job]:
            jobs.append(job)
    return jobs


def build_needs(
    selection: dict[str, Any], results: dict[str, bool]
) -> dict[str, dict[str, str]]:
    """Build the ci_required final-profile needs map.

    desktop-rune stays out (non-blocking by contract). A selected job
    without a recorded result is a failure, never a skip.
    """
    chosen = selection["selection"]
    needs: dict[str, dict[str, str]] = {"changes": {"result": "success"}}
    for job in (*LOGICAL_JOBS, *TUI_JOBS):
        selected = chosen["tui"] if job in TUI_JOBS else chosen[job]
        if selected:
            needs[job] = {"result": "success" if results.get(job) else "failure"}
        else:
            needs[job] = {"result": "skipped"}
    return needs


def blocking_job_failures(selected_jobs: list[str], results: dict[str, bool]) -> list[str]:
    """Selected local jobs that failed or never recorded a result.

    The local verdict is intentionally stricter than CI's ci-required: a
    selected job (desktop-rune included) failing or being absent blocks the
    local result even when ci_required passes. Keys outside the plan (e.g.
    the openspec gate) are ignored here.
    """
    return [job for job in selected_jobs if not results.get(job)]


# --- environment helpers ---


def resolve_tmpdir() -> tuple[str, bool]:
    """Return `(path, created)`. Short on purpose: macOS unix sockets cap
    at 104 bytes (sun_path) and the default per-user temp dir burns most."""
    override = os.environ.get("AURELIA_VALIDATE_TMPDIR")
    if override:
        Path(override).mkdir(parents=True, exist_ok=True)
        return override, False
    return tempfile.mkdtemp(prefix="av-", dir="/tmp"), True


def _probe_output(cmd: list[str]) -> bytes | None:
    """Run a probe command, return merged output, or None when it fails."""
    try:
        probe = subprocess.run(
            cmd,
            stdout=subprocess.PIPE,
            stderr=subprocess.STDOUT,
            timeout=60,
            check=False,
        )
    except (OSError, subprocess.SubprocessError):
        return None
    return probe.stdout


def _output_contains(cmd: list[str], needle: str) -> bool:
    output = _probe_output(cmd)
    return output is not None and needle in output.decode("utf-8", errors="replace")


def require_version(label: str, cmd: list[str], needle: str, remediation: str) -> bool:
    """Exact-token version check: the needle must appear as a whole
    whitespace-separated token, so `1.100.1` never matches `1.100.10` and
    `v26.14.0` never matches inside `v126.14.0` or a `-rc` suffix.
    """
    output = _probe_output(cmd)
    tokens = output.decode("utf-8", errors="replace").split() if output is not None else []
    if needle in tokens:
        return True
    print(
        f"ERROR: {label} does not match the CI pin ({needle!r}). {remediation}",
        file=sys.stderr,
    )
    return False


def pinned_tool(
    name: str, module_path: str, install_spec: str, version: str, go_toolchain: str
) -> str:
    """Return the CI-pinned tool binary path, installing into the git-ignored
    tool cache when missing or drifted. Never touches global installs.

    Version identity is verified from the binary's embedded build info
    (`go version -m`), not `--version`: gosec prints "Version: dev" for
    go-installed binaries (its version string comes from ldflags), so
    --version cannot distinguish the pinned release from any other build.

    The install runs exactly once with the pinned toolchain (no silent
    retry with the default toolchain, which would build the tool with a Go
    version CI never used), and the result is verified to have been built by
    that embedded toolchain (`go version <exe>` reports go<toolchain>).
    """
    exe = TOOL_CACHE_DIR / name
    probe = ["go", "version", "-m", str(exe)]
    needle = f"mod\t{module_path}\t{version}\t"
    toolchain_probe = ["go", "version", str(exe)]
    # A cache hit must pass the build-info check AND the embedded-toolchain
    # check: entries cached before the pinned-toolchain-only install existed
    # may have been built by another toolchain, and reinstalling below
    # overwrites them with the CI-matching build.
    if (
        exe.exists()
        and _output_contains(probe, needle)
        and _output_contains(toolchain_probe, f"go{go_toolchain}")
    ):
        return str(exe)
    TOOL_CACHE_DIR.mkdir(parents=True, exist_ok=True)
    env = dict(os.environ)
    env["GOBIN"] = str(TOOL_CACHE_DIR)
    # Single attempt with the pinned toolchain: the go command fetches (and
    # caches in the shared module cache, `go env GOMODCACHE`) the embedded
    # toolchain. Failing loudly beats a silent default-toolchain retry that
    # would produce a binary CI does not reproduce.
    env["GOTOOLCHAIN"] = f"go{go_toolchain}"
    try:
        install = subprocess.run(
            ["go", "install", f"{install_spec}@{version}"],
            env=env,
            stdout=subprocess.PIPE,
            stderr=subprocess.STDOUT,
            timeout=INSTALL_TIMEOUT_SECONDS,
            check=False,
        )
    except (OSError, subprocess.SubprocessError) as exc:
        raise ToolProvisionError(f"failed to install {name}: {exc}") from exc
    if install.returncode != 0:
        tail = install.stdout.decode("utf-8", errors="replace")[-2000:]
        raise ToolProvisionError(
            f"go install {install_spec}@{version} with the pinned toolchain "
            f"go{go_toolchain} failed (no silent fallback to another "
            "toolchain). Repair the embedded toolchain cache/download "
            f"(GOTOOLCHAIN, `go env GOMODCACHE`) and retry:\n{tail}"
        )
    if not exe.exists() or not _output_contains(probe, needle):
        raise ToolProvisionError(
            f"{name} installed but build info does not show "
            f"{module_path}@{version}"
        )
    if not _output_contains(["go", "version", str(exe)], f"go{go_toolchain}"):
        raise ToolProvisionError(
            f"{name} was not built by the pinned toolchain go{go_toolchain}; "
            "GOTOOLCHAIN resolved to a different toolchain. Check "
            "`go env GOTOOLCHAIN` and the module cache, then retry."
        )
    return str(exe)


def run_step(
    cmd: list[str],
    env: dict[str, str] | None = None,
    cwd: Path = REPO_ROOT,
) -> bool:
    """Run one CI step with output streamed to the console; return success."""
    step_env = dict(os.environ)
    step_env.update(_RUN_ENV)
    if env:
        step_env.update(env)
    print(f"  $ {' '.join(cmd)}", flush=True)
    try:
        result = subprocess.run(
            cmd,
            cwd=str(cwd),
            env=step_env,
            timeout=STEP_TIMEOUT_SECONDS,
            check=False,
        )
    except subprocess.TimeoutExpired:
        print(
            f"ERROR: step timed out after {STEP_TIMEOUT_SECONDS}s: {' '.join(cmd)}",
            file=sys.stderr,
        )
        return False
    except OSError as exc:
        print(f"ERROR: failed to run {' '.join(cmd)}: {exc}", file=sys.stderr)
        return False
    return result.returncode == 0


# --- CI job mirrors ---


def job_lint() -> bool:
    try:
        lint_bin = pinned_tool(
            "golangci-lint",
            "github.com/golangci/golangci-lint/v2",
            "github.com/golangci/golangci-lint/v2/cmd/golangci-lint",
            GOLANGCI_LINT_VERSION,
            GO_LINT_TOOLCHAIN,
        )
    except ToolProvisionError as exc:
        print(f"ERROR: {exc}", file=sys.stderr)
        return False
    return run_step(
        [lint_bin, "run", *shlex.split(LINT_ARGS)],
        env={"GOTOOLCHAIN": f"go{GO_LINT_TOOLCHAIN}"},
    )


def job_security() -> bool:
    try:
        gosec_bin = pinned_tool(
            "gosec",
            "github.com/securego/gosec/v2",
            "github.com/securego/gosec/v2/cmd/gosec",
            GOSEC_VERSION,
            GO_SECURITY_TOOLCHAIN,
        )
    except ToolProvisionError as exc:
        print(f"ERROR: {exc}", file=sys.stderr)
        return False
    security_env = {"GOTOOLCHAIN": f"go{GO_SECURITY_TOOLCHAIN}"}
    # Both scanners run even if the first fails: more signal, still fail-closed.
    gosec_ok = run_step(
        [gosec_bin, f"-include={GOSEC_INCLUDES}", "./..."], env=security_env
    )
    vuln_ok = run_step(
        ["go", "run", f"golang.org/x/vuln/cmd/govulncheck@{GOVULNCHECK_VERSION}", "./..."],
        env=security_env,
    )
    return gosec_ok and vuln_ok


def job_test_build() -> bool:
    env = {"GOTOOLCHAIN": f"go{GO_SECURITY_TOOLCHAIN}"}
    # go vet is a local addition: CI covers govet inside golangci-lint, the
    # explicit run gives faster, independent signal (superset, never a
    # replacement for the lint job).
    ok = run_step(["go", "vet", "./..."], env=env)
    ok &= run_step(["go", "test", "-coverprofile=coverage.out", "./..."], env=env)
    ok &= run_step(["go", "test", "-race", *shlex.split(RACE_PKGS)], env=env)
    cover = subprocess.run(
        ["go", "tool", "cover", "-func=coverage.out"],
        cwd=str(REPO_ROOT),
        env={**os.environ, **_RUN_ENV, **env},
        stdout=subprocess.PIPE,
        stderr=subprocess.STDOUT,
        timeout=STEP_TIMEOUT_SECONDS,
        check=False,
    )
    cover_ok = cover.returncode == 0
    tail = cover.stdout.decode("utf-8", errors="replace").strip().splitlines()
    if tail:
        print(f"  coverage total: {tail[-1]}")
    ok &= cover_ok
    ok &= run_step(shlex.split(GO_BUILD_CMD), env=env)
    return ok


def _cmp_sync(
    left: str,
    right: str,
    hint: str = "Run 'make bridge' and commit; local validation never overwrites files.",
) -> bool:
    """Check-only sync verification (CI parity): never copies or overwrites."""
    result = subprocess.run(
        ["cmp", "-s", left, right], cwd=str(REPO_ROOT), check=False
    )
    if result.returncode == 0:
        return True
    print(f"ERROR: {left} is out of sync with {right}. {hint}", file=sys.stderr)
    return False


BRIDGE_BUILD_OUTFILE_TOKEN = "--outfile=bundle.js"


def isolated_build_command(script: str, outfile: Path) -> list[str] | None:
    """Rewrite the package.json build script to emit into the tool cache.

    Returns None when the expected outfile token is missing, so a changed
    build script fails loudly instead of silently running a different build.
    """
    if BRIDGE_BUILD_OUTFILE_TOKEN not in script:
        return None
    return shlex.split(script.replace(BRIDGE_BUILD_OUTFILE_TOKEN, f"--outfile={outfile}"))


def _isolated_bridge_build(outfile: Path) -> bool:
    """Run the bridge build with output redirected to the tool cache so the
    committed bridge/bundle.js is never overwritten (pre-existing local
    edits to it are detected read-only by the sync checks below)."""
    package_json = REPO_ROOT / "bridge" / "package.json"
    try:
        script = json.loads(package_json.read_text(encoding="utf-8"))["scripts"]["build"]
    except (OSError, ValueError, KeyError) as exc:
        print(f"ERROR: cannot read bridge build script: {exc}", file=sys.stderr)
        return False
    cmd = isolated_build_command(script, outfile)
    if cmd is None:
        print(
            "ERROR: bridge build script no longer contains "
            f"{BRIDGE_BUILD_OUTFILE_TOKEN!r}; update the isolated-build "
            "guard in local_checks.py.",
            file=sys.stderr,
        )
        return False
    TOOL_CACHE_DIR.mkdir(parents=True, exist_ok=True)
    env = dict(os.environ)
    env["PATH"] = os.pathsep.join(
        [str(REPO_ROOT / "bridge" / "node_modules" / ".bin"), env.get("PATH", "")]
    )
    print(f"  $ {cmd[0]} ... --outfile={outfile} (isolated, committed bundle untouched)", flush=True)
    try:
        result = subprocess.run(
            cmd,
            cwd=str(REPO_ROOT / "bridge"),
            env=env,
            timeout=STEP_TIMEOUT_SECONDS,
            check=False,
        )
    except (subprocess.TimeoutExpired, OSError) as exc:
        print(f"ERROR: isolated bridge build failed: {exc}", file=sys.stderr)
        return False
    return result.returncode == 0


def job_bridge() -> bool:
    if not require_version(
        "node",
        ["node", "--version"],
        f"v{NODE_VERSION}",
        f"CI pins Node {NODE_VERSION}; use a version manager so local "
        "results match CI.",
    ):
        return False
    bridge = REPO_ROOT / "bridge"
    built = TOOL_CACHE_DIR / "bridge-bundle-check.js"
    ok = run_step(["npm", "ci"], cwd=bridge)
    if ok:
        ok &= run_step(["npm", "run", "typecheck"], cwd=bridge)
    if ok:
        ok &= _isolated_bridge_build(built)
    if ok:
        ok &= _cmp_sync(
            str(built),
            "bridge/bundle.js",
            hint="index.ts no longer builds to the committed bundle; run "
            "'make bridge' and commit.",
        )
    if ok:
        ok &= _cmp_sync(
            "bridge/bundle.js",
            "internal/bridge/bundle.ts",
            hint="the embedded fallback is the generated bundle; run "
            "'make bridge' and commit.",
        )
    if ok:
        ok &= _cmp_sync("bridge/bundle.js", "internal/bridge/bundle.js")
    if ok:
        ok &= run_step(["npm", "test"], cwd=bridge)
    if ok:
        ok &= run_step(
            ["git", "diff", "--stat", "--exit-code", "bridge/bundle.js", "internal/bridge/bundle.js"]
        )
    return ok


def _probe_ipc_lock_tracking() -> tuple[str, str | None]:
    """Classify the IPC crate's Cargo.lock: returns (state, diagnostic).

    Decides whether the isolated test copy may carry a lock:

    - IPC_LOCK_TRACKED: the lock is in the git index (committed or staged);
      the copy may carry it and cargo runs --locked, so the lock is
      verified and never rewritten. diagnostic is None.
    - IPC_LOCK_UNTRACKED: the lock is not in the index; it is local build
      residue the CI checkout never has, so the copy excludes it and cargo
      resolves fresh (CI parity). The original stays untouched. diagnostic
      is None.
    - IPC_LOCK_INDETERMINATE: the git probe failed (git missing, timeout,
      not a repository, non-zero status) and the tracked state is UNKNOWN.
      Never folded into untracked: a versioned lock would be silently
      dropped from the copy and run without --locked, a green the CI
      checkout does not reproduce. diagnostic carries the git failure so
      the caller can emit an actionable error and fail BEFORE copying or
      running cargo.
    """
    try:
        result = subprocess.run(
            ["git", "ls-files", "--", IPC_CRATE_LOCK_REL_PATH],
            cwd=str(REPO_ROOT),
            stdout=subprocess.PIPE,
            stderr=subprocess.PIPE,
            timeout=30,
            check=False,
        )
    except FileNotFoundError as exc:
        return IPC_LOCK_INDETERMINATE, f"git executable not found: {exc}"
    except (OSError, subprocess.SubprocessError) as exc:
        return IPC_LOCK_INDETERMINATE, f"git ls-files probe failed: {exc}"
    if result.returncode != 0:
        stderr_tail = result.stderr.decode("utf-8", errors="replace").strip()
        return (
            IPC_LOCK_INDETERMINATE,
            f"git ls-files exited {result.returncode}"
            + (f": {stderr_tail}" if stderr_tail else ""),
        )
    if result.stdout.strip():
        return IPC_LOCK_TRACKED, None
    return IPC_LOCK_UNTRACKED, None


def run_ipc_crate_tests() -> bool:
    """Run the standalone aurelia-ipc crate tests from an isolated copy.

    The crate sits outside the desktop-rune workspace and has no committed
    Cargo.lock (verified: all its dependencies are crates.io, so a directory
    copy is complete); CI tests it from a lock-less checkout, resolving
    dependencies fresh. The source tree's Cargo.lock and target/ are local
    build residue, and the source tree is never the test root: an in-place
    run would consume a stale local lock (diverging from CI) and leave
    target/ residue that re-selects rune-ipc jobs on later local runs. The
    original residue is never deleted or modified.

    Every run:

    - refreshes a copy of the crate inside the git-ignored tool cache
      (runner-owned derived cache, never user data; a stale copy would test
      code the repo no longer has), excluding the generated target/;
    - excludes Cargo.lock from the copy unless git tracks it: an untracked
      local lock stays in place, untouched and unconsumed (CI parity), while
      a versioned lock is preserved in the copy and cargo runs --locked so
      the lock is verified, never rewritten;
    - fails BEFORE copying or running cargo when the git probe is
      indeterminate (git missing, timeout, non-repository, non-zero status):
      an unknown tracked state is never folded into untracked, because a
      versioned lock must be preserved in the copy with --locked;
    - shares one CARGO_TARGET_DIR in the tool cache so dependency builds
      stay warm across runs.
    """
    crate_dir = REPO_ROOT / IPC_CRATE_REL_DIR
    if not crate_dir.is_dir():
        print(f"ERROR: IPC crate directory not found: {crate_dir}", file=sys.stderr)
        return False
    lock_state, diagnostic = _probe_ipc_lock_tracking()
    if lock_state == IPC_LOCK_INDETERMINATE:
        print(
            "ERROR: cannot determine whether the IPC crate Cargo.lock is "
            "versioned: the git probe is indeterminate, and a versioned lock "
            "must be preserved in the isolated copy with --locked. Refusing "
            "to copy the crate or run cargo tests. "
            f"diagnostic: {diagnostic}. Repair the probe -- is the working "
            "tree a git repository, is git installed and working? Verify "
            f"manually with `git ls-files -- {IPC_CRATE_LOCK_REL_PATH}` and "
            "retry.",
            file=sys.stderr,
        )
        return False
    lock_tracked = lock_state == IPC_LOCK_TRACKED
    ignore = ("target",) if lock_tracked else ("target", "Cargo.lock")
    copy_dir = TOOL_CACHE_DIR / "cargo" / "aurelia-ipc-crate"
    if copy_dir.exists():
        shutil.rmtree(copy_dir)
    copy_dir.parent.mkdir(parents=True, exist_ok=True)
    shutil.copytree(crate_dir, copy_dir, ignore=shutil.ignore_patterns(*ignore))
    cmd = ["cargo", "test"]
    if lock_tracked:
        cmd.append("--locked")
    cmd += ["--manifest-path", str(copy_dir / "Cargo.toml")]
    return run_step(
        cmd, env={"CARGO_TARGET_DIR": str(TOOL_CACHE_DIR / "cargo" / "aurelia-ipc")}
    )


def job_desktop_rune() -> bool:
    if not require_version(
        "rustc",
        ["rustc", "--version"],
        RUST_TOOLCHAIN,
        f"CI pins Rust toolchain {RUST_TOOLCHAIN}.",
    ):
        return False
    ok = run_step(["cargo", "test", "--locked", "--manifest-path", "desktop-rune/Cargo.toml"])
    return ok and run_ipc_crate_tests()


def make_tui_job(goos: str, arch: str) -> Callable[[], bool]:
    def run() -> bool:
        return run_step(
            ["bash", ".github/scripts/build_tui.sh"],
            env={
                "GOOS": goos,
                "GOARCH": arch,
                "CGO_ENABLED": "0",
                "GOTOOLCHAIN": f"go{GO_SECURITY_TOOLCHAIN}",
            },
        )

    return run


def job_openspec() -> bool:
    """Local-only gate: CI has no openspec job, the repo convention does."""
    if shutil.which("openspec") is None:
        print(
            "ERROR: openspec CLI not found. Install it; local validation "
            "never skips this gate silently.",
            file=sys.stderr,
        )
        return False
    return run_step(["openspec", "validate", "--all", "--strict", "--no-interactive"])


LOGICAL_JOB_FUNCS: dict[str, Callable[[], bool]] = {
    "lint": job_lint,
    "security": job_security,
    "test-build": job_test_build,
    "bridge-typecheck": job_bridge,
    "desktop-rune": job_desktop_rune,
}


def run_job(job: str) -> bool:
    if job in LOGICAL_JOB_FUNCS:
        return LOGICAL_JOB_FUNCS[job]()
    for (goos, arch), tui_job in zip(TUI_TARGETS, TUI_JOBS):
        if job == tui_job:
            return make_tui_job(goos, arch)()
    raise ValueError(f"unknown job: {job}")


def print_summary(
    timings: dict[str, float], results: dict[str, bool], total_seconds: float
) -> None:
    """Print the per-job table; reporting only, never affects the verdict."""
    print("\n" + "=" * 30 + " local validation summary " + "=" * 30)
    for job in ("openspec", *JOB_ORDER):
        if job not in timings:
            print(f"{job:<22} SKIPPED (not selected)")
            continue
        state = "OK" if results[job] else "FAIL"
        note = " (CI: non-blocking; local: blocking)" if job == "desktop-rune" else ""
        print(f"{job:<22} {state:<6} {timings[job]:8.1f}s{note}")
    print(f"{'TOTAL':<22} {'':<6} {total_seconds:8.1f}s")


# --- orchestration ---


def resolve_selection(full: bool) -> dict[str, Any]:
    if full:
        return build_full_selection()
    import local_scope

    payload, error = local_scope.collect_status_payload(str(REPO_ROOT))
    if error is not None:
        print(f"scope fallback: {error} -> conservative full selection")
        return local_scope.full_selection(error)
    return local_scope.select(payload)


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description="Run the CI check matrix locally")
    parser.add_argument(
        "--full", action="store_true", help="run every CI job (make validate-full)"
    )
    args = parser.parse_args(argv)

    tmpdir, tmpdir_created = resolve_tmpdir()
    _RUN_ENV["TMPDIR"] = tmpdir
    started = time.monotonic()
    results: dict[str, bool] = {}
    timings: dict[str, float] = {}
    try:
        selection = resolve_selection(args.full)
        print(
            f"selection: mode={selection['mode']} reasons={','.join(selection['reasons'])}"
        )
        print(f"selection json: {json.dumps(selection, sort_keys=True)}")
        print(f"TMPDIR for unix sockets: {tmpdir}")
        print(
            f"remote-only, never run locally: {', '.join(REMOTE_ONLY_JOBS)} "
            "(secret scan stays in CI by design)"
        )

        plan = selection_to_jobs(selection)
        if not plan:
            print(
                "No CI jobs selected (e.g. docs-only change); "
                "only the local openspec gate runs."
            )

        print("\n=== openspec (local gate) ===")
        t0 = time.monotonic()
        openspec_ok = job_openspec()
        timings["openspec"] = time.monotonic() - t0
        results["openspec"] = openspec_ok

        for job in plan:
            print(f"\n=== {job} ===")
            t0 = time.monotonic()
            results[job] = run_job(job)
            timings[job] = time.monotonic() - t0

        needs = build_needs(selection, results)
        aggregator = subprocess.run(
            [
                sys.executable,
                str(CI_REQUIRED_SCRIPT),
                "--profile",
                "final",
                "--selection-json",
                json.dumps(selection),
                "--needs-json",
                json.dumps(needs),
            ],
            check=False,
        )

        total = time.monotonic() - started
        print_summary(timings, results, total)

        blocked_jobs = blocking_job_failures(plan, results)
        blocked = aggregator.returncode != 0 or not openspec_ok or bool(blocked_jobs)
        if blocked_jobs:
            print(
                "Local verdict is stricter than CI: failed/absent selected "
                f"job(s) block here: {', '.join(blocked_jobs)} "
                "(desktop-rune is non-blocking only in CI's ci-required)."
            )
        verdict = "FAIL" if blocked else "PASS"
        print(f"verdict: {verdict} (mode={selection['mode']})")
        return 1 if blocked else 0
    finally:
        if tmpdir_created:
            shutil.rmtree(tmpdir, ignore_errors=True)


if __name__ == "__main__":
    raise SystemExit(main())
