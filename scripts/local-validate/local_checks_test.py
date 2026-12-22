#!/usr/bin/env python3
"""Focused tests for the local CI runner: pin contract, plan, needs, verdict.

The pin-drift test reads the real .github/workflows/ci.yml: if CI bumps a
tool pin, this suite fails and forces the local runner pins to follow, which
is the guard against local green that CI would not reproduce.

Run via:
    cd scripts/local-validate && python3 -B -m unittest discover -p '*_test.py' -v
"""
from __future__ import annotations

import contextlib
import io
import json
import os
import re
import shlex
import shutil
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path
from unittest import mock

sys.path.insert(0, str(Path(__file__).resolve().parent))

import local_checks  # noqa: E402

REPO_ROOT = Path(__file__).resolve().parents[2]
CI_YML = (REPO_ROOT / ".github" / "workflows" / "ci.yml").read_text(encoding="utf-8")
CI_REQUIRED = REPO_ROOT / ".github" / "scripts" / "ci_required.py"


def _git(repo: Path, *args: str) -> None:
    """Run git in a throwaway fixture repo; raise on failure (fixtures must
    be exact). Mirrors the hermetic pattern in local_scope_test.py."""
    subprocess.run(
        ["git", *args],
        cwd=str(repo),
        check=True,
        stdout=subprocess.DEVNULL,
        stderr=subprocess.DEVNULL,
    )

LOGICAL_KEYS = ("lint", "security", "test-build", "bridge-typecheck")
ALL_KEYS = LOGICAL_KEYS + ("desktop-rune", "tui")


def selected_selection(jobs: tuple[str, ...]) -> dict:
    return {
        "version": 1,
        "mode": "selected",
        "selection": {key: key in jobs for key in ALL_KEYS},
        "reasons": ["test"],
    }


def all_skipped_needs() -> dict:
    needs = {"changes": {"result": "success"}}
    for job in LOGICAL_KEYS:
        needs[job] = {"result": "skipped"}
    for job in local_checks.TUI_JOBS:
        needs[job] = {"result": "skipped"}
    return needs


class PinContractTests(unittest.TestCase):
    """Every local pin must equal the literal ci.yml declares."""

    def test_tool_pins_match_ci_yml(self) -> None:
        self.assertEqual(local_checks.GO_SECURITY_TOOLCHAIN, "1.27.5")
        self.assertEqual(local_checks.GO_LINT_TOOLCHAIN, "1.27.0")
        self.assertEqual(local_checks.GOLANGCI_LINT_VERSION, "v2.13.2")
        self.assertEqual(local_checks.GOSEC_VERSION, "v2.30.0")
        self.assertEqual(local_checks.GOVULNCHECK_VERSION, "v1.11.0")
        self.assertEqual(local_checks.NODE_VERSION, "26.14.0")
        self.assertEqual(local_checks.RUST_TOOLCHAIN, "1.100.1")
        self.assertIn("go-version: '1.27.5'", CI_YML)
        self.assertIn("go-version: '1.27.0'", CI_YML)
        self.assertIn("version: v2.13.2", CI_YML)
        self.assertIn("gosec@v2.30.0", CI_YML)
        self.assertIn("govulncheck@v1.11.0", CI_YML)
        self.assertIn("node-version: '26.14.0'", CI_YML)
        self.assertIn("toolchain: '1.100.1'", CI_YML)

    def test_command_pins_match_ci_yml(self) -> None:
        self.assertIn(local_checks.LINT_ARGS, CI_YML)
        self.assertIn(f"-include={local_checks.GOSEC_INCLUDES} ./...", CI_YML)
        self.assertIn(
            f"go test -race {local_checks.RACE_PKGS}", CI_YML
        )
        self.assertIn(local_checks.GO_BUILD_CMD, CI_YML)
        self.assertIn(
            "go test -coverprofile=coverage.out ./...", CI_YML
        )
        self.assertIn(
            "cargo test --locked --manifest-path desktop-rune/Cargo.toml", CI_YML
        )
        self.assertIn(
            "cargo test --manifest-path desktop-rune/crates/aurelia-ipc/Cargo.toml",
            CI_YML,
        )

    def test_job_ids_match_ci_yml(self) -> None:
        for job in local_checks.TUI_JOBS:
            self.assertIn(f"{job}:", CI_YML)
        self.assertEqual(
            local_checks.TUI_JOBS,
            (
                "tui-linux-amd64",
                "tui-linux-arm64",
                "tui-darwin-amd64",
                "tui-darwin-arm64",
            ),
        )
        self.assertEqual(len(local_checks.JOB_ORDER), 9)
        self.assertEqual(local_checks.JOB_ORDER[0], "lint")
        self.assertEqual(local_checks.JOB_ORDER[-1], "tui-darwin-arm64")

    def test_gitleaks_scan_stays_remote(self) -> None:
        self.assertIn("gitleaks", local_checks.REMOTE_ONLY_JOBS)
        self.assertNotIn("gitleaks", local_checks.JOB_ORDER)


class PlanTests(unittest.TestCase):
    def test_full_plan_runs_everything_in_ci_order(self) -> None:
        selection = local_checks.build_full_selection()
        self.assertEqual(selection["mode"], "full")
        self.assertTrue(all(selection["selection"][key] for key in ALL_KEYS))
        self.assertEqual(local_checks.selection_to_jobs(selection), list(local_checks.JOB_ORDER))

    def test_selected_plan_contains_only_selected_jobs(self) -> None:
        selection = selected_selection(("lint", "bridge-typecheck"))
        self.assertEqual(
            local_checks.selection_to_jobs(selection), ["lint", "bridge-typecheck"]
        )

    def test_selected_tui_expands_to_four_targets(self) -> None:
        selection = selected_selection(("tui",))
        self.assertEqual(
            local_checks.selection_to_jobs(selection), list(local_checks.TUI_JOBS)
        )

    def test_docs_only_plan_is_empty(self) -> None:
        selection = selected_selection(())
        self.assertEqual(local_checks.selection_to_jobs(selection), [])


class NeedsTests(unittest.TestCase):
    def test_needs_shape_excludes_desktop_rune(self) -> None:
        needs = local_checks.build_needs(selected_selection(("lint",)), {"lint": True})
        expected = {
            "changes",
            "lint",
            "security",
            "test-build",
            "bridge-typecheck",
            *local_checks.TUI_JOBS,
        }
        self.assertEqual(set(needs), expected)
        self.assertNotIn("desktop-rune", needs)

    def test_unselected_jobs_are_skipped(self) -> None:
        needs = local_checks.build_needs(selected_selection(("lint",)), {"lint": True})
        self.assertEqual(needs["lint"], {"result": "success"})
        self.assertEqual(needs["security"], {"result": "skipped"})
        self.assertEqual(needs["tui-linux-amd64"], {"result": "skipped"})

    def test_selected_failure_is_reported_not_skipped(self) -> None:
        needs = local_checks.build_needs(
            selected_selection(("lint", "tui")), {"lint": False, "tui-linux-amd64": False}
        )
        self.assertEqual(needs["lint"], {"result": "failure"})
        self.assertEqual(needs["tui-linux-amd64"], {"result": "failure"})
        self.assertEqual(needs["tui-darwin-arm64"], {"result": "failure"})

    def test_selected_job_without_result_fails_closed(self) -> None:
        needs = local_checks.build_needs(selected_selection(("security",)), {})
        self.assertEqual(needs["security"], {"result": "failure"})

    def test_full_needs_all_success(self) -> None:
        results = {job: True for job in local_checks.JOB_ORDER}
        needs = local_checks.build_needs(local_checks.build_full_selection(), results)
        self.assertTrue(
            all(entry["result"] == "success" for entry in needs.values())
        )


class AggregatorIntegrationTests(unittest.TestCase):
    def run_aggregator(self, selection: dict, needs: dict) -> subprocess.CompletedProcess:
        return subprocess.run(
            [
                sys.executable,
                str(CI_REQUIRED),
                "--profile",
                "final",
                "--selection-json",
                json.dumps(selection),
                "--needs-json",
                json.dumps(needs),
            ],
            capture_output=True,
            text=True,
            check=False,
        )

    def test_success_verdict(self) -> None:
        selection = selected_selection(("lint",))
        needs = local_checks.build_needs(selection, {"lint": True})
        result = self.run_aggregator(selection, needs)
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)

    def test_selected_job_failure_blocks(self) -> None:
        selection = selected_selection(("lint",))
        needs = local_checks.build_needs(selection, {"lint": False})
        result = self.run_aggregator(selection, needs)
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("lint", result.stdout + result.stderr)

    def test_docs_only_verdict_passes_with_skips(self) -> None:
        selection = selected_selection(())
        result = self.run_aggregator(selection, all_skipped_needs())
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)


class BlockingVerdictTests(unittest.TestCase):
    """Local verdict is stricter than CI: selected failures block, rune included."""

    def test_failed_selected_rune_blocks_even_if_aggregator_passes(self) -> None:
        plan = list(local_checks.JOB_ORDER)
        results = {job: True for job in plan}
        results["desktop-rune"] = False
        self.assertEqual(local_checks.blocking_job_failures(plan, results), ["desktop-rune"])

    def test_absent_selected_job_blocks(self) -> None:
        blocked = local_checks.blocking_job_failures(
            ["lint", "desktop-rune"], {"lint": True}
        )
        self.assertEqual(blocked, ["desktop-rune"])

    def test_all_selected_passing_yields_no_blockers(self) -> None:
        self.assertEqual(
            local_checks.blocking_job_failures(
                ["lint", "security"], {"lint": True, "security": True}
            ),
            [],
        )

    def test_results_outside_plan_are_ignored(self) -> None:
        self.assertEqual(
            local_checks.blocking_job_failures(
                ["lint"], {"lint": True, "security": False, "openspec": False}
            ),
            [],
        )

    def test_rune_failure_blocks_while_ci_parity_needs_stay_unchanged(self) -> None:
        selection = local_checks.build_full_selection()
        plan = local_checks.selection_to_jobs(selection)
        results = {job: True for job in plan}
        results["desktop-rune"] = False
        needs = local_checks.build_needs(selection, results)
        self.assertNotIn("desktop-rune", needs)
        self.assertEqual(
            local_checks.blocking_job_failures(plan, results), ["desktop-rune"]
        )


class IsolatedBridgeBuildTests(unittest.TestCase):
    """The bridge build must never write the committed bundle.js."""

    def test_rewrites_outfile_and_preserves_other_flags(self) -> None:
        script = (
            'esbuild index.ts --bundle --outfile=bundle.js --format=esm '
            '--banner:js="a b c"'
        )
        cmd = local_checks.isolated_build_command(script, Path("/tmp/x/bundle.js"))
        self.assertEqual(cmd[0], "esbuild")
        self.assertIn("--outfile=/tmp/x/bundle.js", cmd)
        self.assertNotIn("--outfile=bundle.js", cmd)
        self.assertIn("--banner:js=a b c", cmd)

    def test_missing_outfile_token_returns_none(self) -> None:
        self.assertIsNone(
            local_checks.isolated_build_command("esbuild index.ts", Path("x"))
        )

    def test_real_package_json_build_script_has_token(self) -> None:
        pkg = json.loads((REPO_ROOT / "bridge" / "package.json").read_text(encoding="utf-8"))
        cmd = local_checks.isolated_build_command(
            pkg["scripts"]["build"], Path("/tmp/x/bundle.js")
        )
        self.assertIsNotNone(
            cmd, "bridge build script changed; update BRIDGE_BUILD_OUTFILE_TOKEN"
        )
        self.assertIn("--outfile=/tmp/x/bundle.js", cmd)


class TmpdirTests(unittest.TestCase):
    def test_default_tmpdir_is_short_for_unix_sockets(self) -> None:
        previous = os.environ.pop("AURELIA_VALIDATE_TMPDIR", None)
        try:
            path, created = local_checks.resolve_tmpdir()
            self.assertTrue(created)
            self.assertTrue(path.startswith("/tmp/"))
            self.assertLessEqual(len(path), 32)
        finally:
            if created:
                shutil.rmtree(path, ignore_errors=True)
            if previous is not None:
                os.environ["AURELIA_VALIDATE_TMPDIR"] = previous

    def test_override_tmpdir_is_honored(self) -> None:
        target = os.path.join(
            os.environ.get("AURELIA_VALIDATE_TMPDIR_TEST_DIR", "/tmp"),
            "av-override-check",
        )
        os.environ["AURELIA_VALIDATE_TMPDIR"] = target
        try:
            path, created = local_checks.resolve_tmpdir()
            self.assertEqual(path, target)
            self.assertFalse(created)
            self.assertTrue(os.path.isdir(target))
        finally:
            os.environ.pop("AURELIA_VALIDATE_TMPDIR", None)
            shutil.rmtree(target, ignore_errors=True)


class ExactTokenVersionTests(unittest.TestCase):
    """N1: version pins match whole tokens only — no substring drift."""

    def _probe_with(self, output):
        payload = None if output is None else output.encode("utf-8")
        return mock.patch.object(
            local_checks, "_probe_output", mock.Mock(return_value=payload)
        )

    def _require(self, label, needle):
        with contextlib.redirect_stderr(io.StringIO()):
            return local_checks.require_version(label, [label], needle, "remediation")

    def test_exact_tokens_pass(self):
        with self._probe_with("rustc 1.100.1 (20ddd0171 2026-11-25) (Homebrew)\n"):
            self.assertTrue(self._require("rustc", "1.100.1"))
        with self._probe_with("v26.14.0\n"):
            self.assertTrue(self._require("node", "v26.14.0"))

    def test_longer_versions_fail_as_substrings(self):
        with self._probe_with("rustc 1.100.10 (x)\n"):
            self.assertFalse(self._require("rustc", "1.100.1"))
        with self._probe_with("v126.14.0\n"):
            self.assertFalse(self._require("node", "v26.14.0"))

    def test_prerelease_and_suffix_variants_fail(self):
        with self._probe_with("v26.14.0-rc.1\n"):
            self.assertFalse(self._require("node", "v26.14.0"))
        with self._probe_with("rustc 1.100.1-nightly (x)\n"):
            self.assertFalse(self._require("rustc", "1.100.1"))

    def test_probe_failure_fails_closed(self):
        with self._probe_with(None):
            self.assertFalse(self._require("node", "v26.14.0"))


class PinnedToolProvisionTests(unittest.TestCase):
    """L1: one pinned-toolchain attempt (no silent default-toolchain retry)
    and the installed binary must report the embedded pinned toolchain."""

    NAME = "gosec"
    MODULE = "github.com/securego/gosec/v2"
    SPEC = "github.com/securego/gosec/v2/cmd/gosec"
    VERSION = "v2.30.0"
    TOOLCHAIN = "1.27.5"

    def setUp(self):
        self.tmp = tempfile.mkdtemp(prefix="lsv-pin-")
        self.addCleanup(shutil.rmtree, self.tmp, True)
        self.cache = Path(self.tmp) / "bin"
        patcher = mock.patch.object(local_checks, "TOOL_CACHE_DIR", self.cache)
        patcher.start()
        self.addCleanup(patcher.stop)
        self.exe = self.cache / self.NAME

    def _fake_run(self, install_rc, install_output, toolchain_probe):
        calls = []

        def fake_run(cmd, **kwargs):
            calls.append((list(cmd), kwargs))
            if cmd[:2] == ["go", "install"]:
                if install_rc == 0:
                    self.cache.mkdir(parents=True, exist_ok=True)
                    self.exe.write_bytes(b"fake")
                return mock.Mock(returncode=install_rc, stdout=install_output)
            if cmd[:2] == ["go", "version"]:
                if "-m" in cmd:
                    text = f"mod\t{self.MODULE}\t{self.VERSION}\t\n"
                else:
                    text = toolchain_probe
                return mock.Mock(returncode=0, stdout=text.encode("utf-8"))
            raise AssertionError(f"unexpected command: {cmd}")

        return fake_run, calls

    def _provision(self):
        return local_checks.pinned_tool(self.NAME, self.MODULE, self.SPEC, self.VERSION, self.TOOLCHAIN)

    def test_failed_install_does_not_retry_with_default_toolchain(self):
        fake_run, calls = self._fake_run(1, b"toolchain download failed\n", "")
        with mock.patch.object(local_checks.subprocess, "run", fake_run):
            with self.assertRaises(local_checks.ToolProvisionError) as ctx:
                self._provision()
        installs = [c for c, _ in calls if c[:2] == ["go", "install"]]
        self.assertEqual(len(installs), 1, "must not retry with the default toolchain")
        self.assertIn("no silent fallback", str(ctx.exception))

    def test_successful_install_uses_pinned_toolchain_env(self):
        fake_run, calls = self._fake_run(0, b"", f"{self.exe}: go{self.TOOLCHAIN}")
        with mock.patch.object(local_checks.subprocess, "run", fake_run):
            result = self._provision()
        self.assertEqual(result, str(self.exe))
        install_env = next(kw["env"] for c, kw in calls if c[:2] == ["go", "install"])
        self.assertEqual(install_env["GOTOOLCHAIN"], f"go{self.TOOLCHAIN}")
        self.assertEqual(install_env["GOBIN"], str(self.cache))

    def test_binary_from_other_toolchain_is_rejected(self):
        self.cache.mkdir(parents=True)
        self.exe.write_bytes(b"fake")
        fake_run, _ = self._fake_run(0, b"", f"{self.exe}: go1.27.0")
        with mock.patch.object(local_checks.subprocess, "run", fake_run):
            with self.assertRaises(local_checks.ToolProvisionError) as ctx:
                self._provision()
        self.assertIn("not built by the pinned toolchain", str(ctx.exception))


class PerJobPinTests(unittest.TestCase):
    """L3: every job runs with exactly the pins ci.yml declares for it."""

    def setUp(self):
        self.steps = []
        self.pins = []
        self.versions = []
        self.cmp_sync = mock.Mock(return_value=True)
        for patcher in (
            mock.patch.object(local_checks, "run_step", self._record_step),
            mock.patch.object(local_checks, "pinned_tool", self._record_pin),
            mock.patch.object(local_checks, "require_version", self._record_version),
            mock.patch.object(local_checks, "_isolated_bridge_build", mock.Mock(return_value=True)),
            mock.patch.object(local_checks, "_cmp_sync", self.cmp_sync),
        ):
            patcher.start()
            self.addCleanup(patcher.stop)

    def _record_step(self, cmd, env=None, cwd=local_checks.REPO_ROOT):
        self.steps.append((list(cmd), dict(env or {})))
        return True

    def _record_pin(self, name, module_path, install_spec, version, go_toolchain):
        self.pins.append((name, module_path, install_spec, version, go_toolchain))
        return f"/fake-bin/{name}"

    def _record_version(self, label, cmd, needle, remediation):
        self.versions.append((label, needle))
        return True

    def test_lint_job_uses_lint_toolchain_and_golangci_pin(self):
        local_checks.job_lint()
        self.assertEqual(self.pins[0][3], local_checks.GOLANGCI_LINT_VERSION)
        self.assertEqual(self.pins[0][4], local_checks.GO_LINT_TOOLCHAIN)
        cmd, env = self.steps[0]
        self.assertEqual(cmd[:2], ["/fake-bin/golangci-lint", "run"])
        self.assertEqual(cmd[2:], ["--timeout=5m", "./..."])
        self.assertEqual(env, {"GOTOOLCHAIN": "go1.27.0"})

    def test_security_job_uses_patched_toolchain_and_pinned_scanners(self):
        local_checks.job_security()
        self.assertEqual(self.pins[0][3], local_checks.GOSEC_VERSION)
        self.assertEqual(self.pins[0][4], local_checks.GO_SECURITY_TOOLCHAIN)
        self.assertEqual(len(self.steps), 2)
        gosec_cmd, gosec_env = self.steps[0]
        self.assertEqual(gosec_cmd, ["/fake-bin/gosec", f"-include={local_checks.GOSEC_INCLUDES}", "./..."])
        self.assertEqual(gosec_env, {"GOTOOLCHAIN": "go1.27.5"})
        vuln_cmd, vuln_env = self.steps[1]
        self.assertEqual(vuln_cmd, ["go", "run", "golang.org/x/vuln/cmd/govulncheck@v1.11.0", "./..."])
        self.assertEqual(vuln_env, {"GOTOOLCHAIN": "go1.27.5"})

    def test_test_build_job_uses_patched_toolchain_and_ci_commands(self):
        cover = mock.Mock(returncode=0, stdout=b"total:\t(statements)\n1.0s\n")
        with mock.patch.object(local_checks.subprocess, "run", mock.Mock(return_value=cover)):
            local_checks.job_test_build()
        self.assertEqual(len(self.steps), 4)
        expected = [
            ["go", "vet", "./..."],
            ["go", "test", "-coverprofile=coverage.out", "./..."],
            ["go", "test", "-race", *local_checks.RACE_PKGS.split()],
            shlex.split(local_checks.GO_BUILD_CMD),
        ]
        for (cmd, env), want in zip(self.steps, expected):
            self.assertEqual(cmd, want)
            self.assertEqual(env, {"GOTOOLCHAIN": "go1.27.5"})

    def test_tui_jobs_use_patched_toolchain_and_target_env(self):
        local_checks.make_tui_job("darwin", "arm64")()
        cmd, env = self.steps[0]
        self.assertEqual(cmd, ["bash", ".github/scripts/build_tui.sh"])
        self.assertEqual(
            env,
            {
                "GOOS": "darwin",
                "GOARCH": "arm64",
                "CGO_ENABLED": "0",
                "GOTOOLCHAIN": "go1.27.5",
            },
        )

    def test_bridge_job_checks_exact_node_pin(self):
        local_checks.job_bridge()
        self.assertIn(("node", f"v{local_checks.NODE_VERSION}"), self.versions)
        cmds = [cmd for cmd, _ in self.steps]
        self.assertIn(["npm", "ci"], cmds)
        self.assertIn(["npm", "run", "typecheck"], cmds)
        self.assertIn(["npm", "test"], cmds)
        self.assertIn(
            ["git", "diff", "--stat", "--exit-code", "bridge/bundle.js", "internal/bridge/bundle.js"],
            cmds,
        )
        # Sync contract after bridge-responsibility-split: the embedded
        # fallback (internal/bridge/bundle.ts) is a copy of the GENERATED
        # bundle, so it is compared against bridge/bundle.js — never against
        # bridge/index.ts.
        cmp_pairs = [
            (str(call.args[0]), str(call.args[1])) for call in self.cmp_sync.call_args_list
        ]
        self.assertIn(("bridge/bundle.js", "internal/bridge/bundle.ts"), cmp_pairs)
        self.assertIn(("bridge/bundle.js", "internal/bridge/bundle.js"), cmp_pairs)
        self.assertNotIn(("bridge/index.ts", "internal/bridge/bundle.ts"), cmp_pairs)

    def test_rune_job_checks_exact_rust_pin_and_delegates_ipc(self):
        with mock.patch.object(
            local_checks, "run_ipc_crate_tests", mock.Mock(return_value=True)
        ) as ipc:
            local_checks.job_desktop_rune()
        self.assertIn(("rustc", local_checks.RUST_TOOLCHAIN), self.versions)
        workspace_cmd, workspace_env = self.steps[0]
        self.assertEqual(
            workspace_cmd,
            ["cargo", "test", "--locked", "--manifest-path", "desktop-rune/Cargo.toml"],
        )
        self.assertEqual(workspace_env, {})
        ipc.assert_called_once()


class ResolveSelectionFallbackTests(unittest.TestCase):
    """L2: scope-collection failure degrades to the conservative full
    selection in the selector's contract shape."""

    def test_scope_error_degrades_to_conservative_full(self):
        import local_scope

        with mock.patch.object(
            local_scope, "collect_status_payload", return_value=(None, "missing-base")
        ):
            selection = local_checks.resolve_selection(full=False)
        self.assertEqual(selection["mode"], "full")
        self.assertEqual(selection["reasons"], ["missing-base"])
        self.assertEqual(set(selection["selection"]), set(local_scope.JOB_KEYS))
        self.assertTrue(all(selection["selection"].values()))


class BytecodeCacheHygieneTests(unittest.TestCase):
    """M1: runner entry points must not leave __pycache__ under scripts/."""

    def test_makefile_uses_dash_b_for_every_validate_target(self):
        makefile = (REPO_ROOT / "Makefile").read_text(encoding="utf-8")
        self.assertIn("python3 -B scripts/local-validate/local_checks.py", makefile)
        self.assertIn("python3 -B scripts/local-validate/local_checks.py --full", makefile)
        self.assertIn("python3 -B -m unittest discover", makefile)
        self.assertNotIn("\t@python3 scripts/", makefile)
        self.assertNotIn(
            "python3 -m unittest discover",
            makefile.replace("python3 -B -m unittest discover", ""),
        )


class IpcCrateIsolationTests(unittest.TestCase):
    """The standalone IPC crate test always runs from an isolated tool-cache
    copy: the source tree is never the test root, so a pre-existing local
    lock/target is never consumed, deleted or modified, and the run leaves no
    residue behind. An untracked lock stays out of the copy (CI parity); a
    versioned (staged/committed) lock is preserved in the copy and run with
    --locked. An indeterminate git probe (failure, timeout, not a repo)
    fails the job BEFORE copying or running cargo: indeterminate is never
    treated as untracked."""

    def setUp(self):
        self.tmp = Path(tempfile.mkdtemp(prefix="lsv-ipc-"))
        self.addCleanup(shutil.rmtree, self.tmp, True)
        self.fake_root = self.tmp / "root"
        self.fake_root.mkdir(parents=True)
        # A real throwaway git repo so the tracked-lock probe runs for real
        # (hermetic like the scope tests: no operator config, no hooks).
        _git(self.fake_root, "init", "-b", "main", "--template=")
        _git(self.fake_root, "config", "core.hooksPath", "hooks-disabled")
        _git(self.fake_root, "config", "user.email", "test@example.invalid")
        _git(self.fake_root, "config", "user.name", "Test")
        _git(self.fake_root, "config", "commit.gpgsign", "false")
        self.crate = self.fake_root / "desktop-rune" / "crates" / "aurelia-ipc"
        (self.crate / "src").mkdir(parents=True)
        (self.crate / "Cargo.toml").write_text('[package]\nname = "aurelia-ipc"\n')
        (self.crate / "src" / "lib.rs").write_text("// x\n")
        self.cache = self.tmp / "cache"
        self.copy_dir = self.cache / "cargo" / "aurelia-ipc-crate"
        self.steps = []
        for patcher in (
            mock.patch.object(local_checks, "REPO_ROOT", self.fake_root),
            mock.patch.object(local_checks, "TOOL_CACHE_DIR", self.cache),
            mock.patch.object(local_checks, "run_step", self._record),
        ):
            patcher.start()
            self.addCleanup(patcher.stop)

    def _record(self, cmd, env=None, cwd=local_checks.REPO_ROOT):
        self.steps.append((list(cmd), dict(env or {})))
        return True

    def _seed_residue(self, lock_text: str) -> tuple[Path, Path]:
        """Create the local residue an old in-place run left in the tree:
        a Cargo.lock plus a target/ tree with a known-bytes sentinel."""
        lock = self.crate / "Cargo.lock"
        lock.write_text(lock_text, encoding="utf-8")
        sentinel = self.crate / "target" / "debug" / "sentinel.bin"
        sentinel.parent.mkdir(parents=True, exist_ok=True)
        sentinel.write_bytes(b"\x00sentinel\x01")
        return lock, sentinel

    def _residue_state(self, lock: Path, sentinel: Path) -> tuple[bytes, bytes]:
        return (lock.read_bytes(), sentinel.read_bytes())

    def test_divergent_untracked_lock_is_never_consumed(self):
        """Regression: the pre-existing LOCAL lock (residue of an old
        in-place run, divergent from CI's fresh resolution) must not reach
        the test, and the original residue must survive byte-identical."""
        lock, sentinel = self._seed_residue("# divergent local lock\n")
        before = self._residue_state(lock, sentinel)
        state, diagnostic = local_checks._probe_ipc_lock_tracking()
        self.assertEqual(state, local_checks.IPC_LOCK_UNTRACKED)
        self.assertIsNone(diagnostic)
        self.assertTrue(local_checks.run_ipc_crate_tests())
        cmd, env = self.steps[0]
        self.assertEqual(
            cmd,
            ["cargo", "test", "--manifest-path", str(self.copy_dir / "Cargo.toml")],
        )
        self.assertNotIn("--locked", cmd)
        self.assertFalse(
            (self.copy_dir / "Cargo.lock").exists(),
            "an untracked local lock must not be copied into the isolated test",
        )
        self.assertEqual(self._residue_state(lock, sentinel), before)
        self.assertTrue(env["CARGO_TARGET_DIR"].startswith(str(self.cache)))

    def test_versioned_lock_is_copied_and_run_locked(self):
        """A staged lock is versioned: preserved in the isolated copy and
        verified with --locked; committing it changes nothing, and the
        original residue stays byte-identical throughout."""
        lock, sentinel = self._seed_residue("# versioned lock\n")
        before = self._residue_state(lock, sentinel)
        _git(self.fake_root, "add", "desktop-rune/crates/aurelia-ipc/Cargo.lock")
        self.assertTrue(local_checks.run_ipc_crate_tests())
        cmd, _ = self.steps[0]
        self.assertIn("--locked", cmd)
        self.assertEqual(
            (self.copy_dir / "Cargo.lock").read_text(), "# versioned lock\n"
        )
        self.assertEqual(self._residue_state(lock, sentinel), before)
        # Committed (tracked in HEAD) behaves identically.
        _git(self.fake_root, "commit", "-m", "track the ipc lock")
        self.steps.clear()
        self.assertTrue(local_checks.run_ipc_crate_tests())
        cmd, _ = self.steps[0]
        self.assertIn("--locked", cmd)
        self.assertEqual(
            (self.copy_dir / "Cargo.lock").read_text(), "# versioned lock\n"
        )
        self.assertEqual(self._residue_state(lock, sentinel), before)

    def test_lock_absent_runs_from_refreshed_tool_cache_copy(self):
        self.assertFalse((self.crate / "Cargo.lock").exists())
        self.assertTrue(local_checks.run_ipc_crate_tests())
        cmd, env = self.steps[0]
        copy_manifest = self.copy_dir / "Cargo.toml"
        self.assertEqual(cmd, ["cargo", "test", "--manifest-path", str(copy_manifest)])
        self.assertNotIn("--locked", cmd)
        self.assertTrue(env["CARGO_TARGET_DIR"].startswith(str(self.cache)))
        self.assertTrue(copy_manifest.exists())
        self.assertFalse(
            (self.crate / "Cargo.lock").exists(), "no lock residue in the source tree"
        )
        # The copy is refreshed from the repo every run, never accumulated.
        (self.crate / "src" / "lib.rs").write_text("// updated\n")
        self.steps.clear()
        self.assertTrue(local_checks.run_ipc_crate_tests())
        self.assertEqual((self.copy_dir / "src" / "lib.rs").read_text(), "// updated\n")

    def test_target_dir_shared_across_lock_states(self):
        self.assertTrue(local_checks.run_ipc_crate_tests())
        shared_target = self.steps[0][1]["CARGO_TARGET_DIR"]
        self._seed_residue("# divergent local lock\n")
        _git(self.fake_root, "add", "desktop-rune/crates/aurelia-ipc/Cargo.lock")
        self.assertTrue(local_checks.run_ipc_crate_tests())
        self.assertEqual(self.steps[1][1]["CARGO_TARGET_DIR"], shared_target)
        self.assertIn("--locked", self.steps[1][0])

    def test_indeterminate_git_probe_fails_before_copy_or_cargo(self):
        """Regression (High): a git probe failure (non-repository root,
        non-zero status) is INDETERMINATE, never untracked -- the job must
        fail BEFORE copying or running cargo: no copy dir, no cargo step,
        original residue untouched, actionable diagnostic on stderr."""
        plain_root = self.tmp / "nongit"
        plain_crate = plain_root / "desktop-rune" / "crates" / "aurelia-ipc"
        (plain_crate / "src").mkdir(parents=True)
        (plain_crate / "Cargo.toml").write_text('[package]\nname = "aurelia-ipc"\n')
        lock = plain_crate / "Cargo.lock"
        lock.write_text("# divergent local lock\n")
        stderr = io.StringIO()
        with mock.patch.object(local_checks, "REPO_ROOT", plain_root):
            state, diagnostic = local_checks._probe_ipc_lock_tracking()
            self.assertEqual(state, local_checks.IPC_LOCK_INDETERMINATE)
            self.assertTrue(diagnostic and "git" in diagnostic)
            with contextlib.redirect_stderr(stderr):
                self.assertFalse(local_checks.run_ipc_crate_tests())
        self.assertEqual(self.steps, [], "cargo must not run on indeterminate state")
        self.assertFalse(self.copy_dir.exists(), "no copy may be made")
        self.assertEqual(lock.read_text(), "# divergent local lock\n")
        message = stderr.getvalue()
        self.assertIn("indeterminate", message)
        self.assertIn("git ls-files", message, "error must be actionable")

    def test_probe_exceptions_are_indeterminate_and_block_the_run(self):
        """Git-missing, timeout and OSError are all indeterminate: the job
        fails before copy/cargo with no effects, and the diagnostic names
        the failure."""
        failures = (
            (FileNotFoundError(2, "No such file or directory: 'git'"), "not found"),
            (
                subprocess.TimeoutExpired(cmd=["git", "ls-files"], timeout=30),
                "probe failed",
            ),
            (OSError(5, "Input/output error"), "probe failed"),
        )
        for exc, expected_fragment in failures:
            with self.subTest(failure=type(exc).__name__):
                self.steps.clear()
                with mock.patch.object(
                    local_checks.subprocess, "run", mock.Mock(side_effect=exc)
                ):
                    state, diagnostic = local_checks._probe_ipc_lock_tracking()
                    self.assertEqual(state, local_checks.IPC_LOCK_INDETERMINATE)
                    self.assertIn(expected_fragment, diagnostic)
                with mock.patch.object(
                    local_checks.subprocess, "run", mock.Mock(side_effect=exc)
                ):
                    with contextlib.redirect_stderr(io.StringIO()) as stderr:
                        self.assertFalse(local_checks.run_ipc_crate_tests())
                self.assertEqual(self.steps, [], "cargo must not run")
                self.assertFalse(self.copy_dir.exists(), "no copy may be made")
                self.assertIn("indeterminate", stderr.getvalue())

    def test_missing_crate_dir_fails_loudly(self):
        empty_root = self.tmp / "empty"
        empty_root.mkdir()
        with mock.patch.object(local_checks, "REPO_ROOT", empty_root):
            self.assertFalse(local_checks.run_ipc_crate_tests())
        self.assertEqual(self.steps, [])


def _ci_job_blocks(ci_yml: str) -> dict[str, str]:
    """Split ci.yml into its top-level job blocks (the 2-space indented
    `name:` keys under `jobs:`), keeping each block's full text."""
    blocks: dict[str, str] = {}
    current: str | None = None
    buf: list[str] = []
    in_jobs = False
    job_re = re.compile(r"^  ([a-z][a-z0-9-]*):\s*$")
    for line in ci_yml.splitlines():
        if not in_jobs:
            in_jobs = line == "jobs:"
            continue
        match = job_re.match(line)
        if match:
            if current is not None:
                blocks[current] = "\n".join(buf)
            current = match.group(1)
            buf = [line]
        elif current is not None:
            buf.append(line)
    if current is not None:
        blocks[current] = "\n".join(buf)
    return blocks


class CiYmlJobBlockPinTests(unittest.TestCase):
    """L3: pins verified per job block in the real ci.yml, not just as
    whole-file literals — the runner constant must match the block of the
    job that actually declares it."""

    @classmethod
    def setUpClass(cls):
        cls.blocks = _ci_job_blocks(CI_YML)

    def test_all_runner_jobs_have_a_ci_block(self):
        for job in (
            "changes",
            *local_checks.LOGICAL_JOBS,
            "desktop-rune",
            "ci-required",
            *local_checks.TUI_JOBS,
        ):
            self.assertIn(job, self.blocks)

    def test_lint_block_pins_lint_toolchain_only(self):
        block = self.blocks["lint"]
        self.assertIn(f"go-version: '{local_checks.GO_LINT_TOOLCHAIN}'", block)
        self.assertIn(f"version: {local_checks.GOLANGCI_LINT_VERSION}", block)
        self.assertNotIn(f"go-version: '{local_checks.GO_SECURITY_TOOLCHAIN}'", block)

    def test_patched_toolchain_jobs_use_the_security_toolchain(self):
        for job in ("security", "test-build", *local_checks.TUI_JOBS):
            block = self.blocks[job]
            self.assertIn(f"go-version: '{local_checks.GO_SECURITY_TOOLCHAIN}'", block)
            self.assertNotIn(f"go-version: '{local_checks.GO_LINT_TOOLCHAIN}'", block)

    def test_bridge_block_pins_node(self):
        block = self.blocks["bridge-typecheck"]
        self.assertIn(f"node-version: '{local_checks.NODE_VERSION}'", block)
        self.assertNotIn(f"node-version: '{local_checks.RUST_TOOLCHAIN}'", block)

    def test_rune_block_pins_rust_toolchain(self):
        block = self.blocks["desktop-rune"]
        self.assertIn(f"toolchain: '{local_checks.RUST_TOOLCHAIN}'", block)
        self.assertNotIn(f"toolchain: '{local_checks.NODE_VERSION}'", block)


if __name__ == "__main__":
    unittest.main()
