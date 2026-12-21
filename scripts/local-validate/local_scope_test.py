#!/usr/bin/env python3
"""Focused tests for the local scope builder: selection and fallbacks.

Hermetic: temp git repos + the real .github/scripts/ci_scope.py in fixture
mode (no network, no repo build execution). Run via:
    cd scripts/local-validate && python3 -B -m unittest discover -p '*_test.py' -v
"""
from __future__ import annotations

import importlib.util
import json
import os
import shutil
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path
from unittest import mock

sys.path.insert(0, str(Path(__file__).resolve().parent))

import local_scope  # noqa: E402


def git(repo: str, *args: str) -> str:
    result = subprocess.run(
        ["git", *args], cwd=repo, capture_output=True, text=True, check=True,
    )
    return result.stdout


class RepoFixture(unittest.TestCase):
    def setUp(self) -> None:
        os.environ.pop("AURELIA_VALIDATE_MAIN_REF", None)
        self.tmp = tempfile.mkdtemp(prefix="lsv-")
        self.repo = os.path.join(self.tmp, "repo")
        os.makedirs(self.repo)
        git(self.repo, "init", "-b", "main", "--template=")
        # Hermetic against the operator's global git config (e.g. the
        # protected-branch pre-commit hook): point hooksPath at a dir that
        # does not exist, local to this temp repo only.
        git(self.repo, "config", "core.hooksPath", "hooks-disabled")
        git(self.repo, "config", "user.email", "test@example.invalid")
        git(self.repo, "config", "user.name", "Test")
        git(self.repo, "config", "commit.gpgsign", "false")
        self.write("base.txt", "base\n")
        git(self.repo, "add", ".")
        git(self.repo, "commit", "-m", "base")

    def tearDown(self) -> None:
        shutil.rmtree(self.tmp, ignore_errors=True)

    def write(self, rel: str, content: str) -> None:
        path = Path(self.repo) / rel
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(content, encoding="utf-8")

    def commit_all(self, message: str) -> None:
        git(self.repo, "add", ".")
        git(self.repo, "commit", "-m", message)

    def branch(self, name: str) -> None:
        git(self.repo, "checkout", "-b", name)

    def new_repo(self, initial_branch: str) -> str:
        repo = os.path.join(self.tmp, initial_branch.replace("/", "-"))
        os.makedirs(repo)
        git(repo, "init", "-b", initial_branch, "--template=")
        git(repo, "config", "core.hooksPath", "hooks-disabled")
        git(repo, "config", "user.email", "test@example.invalid")
        git(repo, "config", "user.name", "Test")
        git(repo, "config", "commit.gpgsign", "false")
        return repo


class CollectionTests(RepoFixture):
    def test_clean_tree_yields_empty_payload(self) -> None:
        payload, error = local_scope.collect_status_payload(self.repo)
        self.assertIsNone(error)
        self.assertEqual(payload, b"")

    def test_missing_main_ref_is_conservative_full(self) -> None:
        repo = self.new_repo("feature/only")
        payload, error = local_scope.collect_status_payload(repo)
        self.assertIsNone(payload)
        self.assertEqual(error, "missing-base")
        selection = local_scope.full_selection(error)
        self.assertEqual(selection["mode"], "full")
        self.assertTrue(all(selection["selection"].values()))
        self.assertEqual(selection["reasons"], ["missing-base"])

    def test_explicit_missing_main_ref_overrides_default(self) -> None:
        payload, error = local_scope.collect_status_payload(
            self.repo, main_ref="no/such/ref"
        )
        self.assertIsNone(payload)
        self.assertEqual(error, "missing-base")

    def test_main_ref_override_uses_named_base(self) -> None:
        repo = self.new_repo("trunk")
        Path(repo, "seed.txt").write_text("seed\n", encoding="utf-8")
        git(repo, "add", ".")
        git(repo, "commit", "-m", "seed")
        git(repo, "checkout", "-b", "feature/x")
        internal = Path(repo) / "internal"
        internal.mkdir()
        (internal / "y.go").write_text("package y\n", encoding="utf-8")
        git(repo, "add", ".")
        git(repo, "commit", "-m", "go change")
        payload, error = local_scope.collect_status_payload(repo, main_ref="trunk")
        self.assertIsNone(error)
        self.assertIn(b"internal/y.go", payload)
        selection = local_scope.select(payload)
        self.assertTrue(selection["selection"]["lint"])

    def test_rename_expands_to_deleted_and_added_paths(self) -> None:
        # old.go must exist in the base (main) so the base..HEAD diff with
        # --no-renames shows both the deleted and the added side.
        self.write("internal/old.go", "package a\n")
        self.commit_all("add old")
        self.branch("feature/rename")
        git(self.repo, "mv", "internal/old.go", "internal/new.go")
        self.commit_all("rename")
        payload, error = local_scope.collect_status_payload(self.repo)
        self.assertIsNone(error)
        self.assertIn(b"internal/old.go", payload)
        self.assertIn(b"internal/new.go", payload)
        selection = local_scope.select(payload)
        self.assertEqual(selection["mode"], "selected")
        self.assertTrue(selection["selection"]["lint"])

    def test_staged_unstaged_and_untracked_are_all_in_scope(self) -> None:
        self.branch("feature/combined")
        self.write("internal/tracked.go", "package t\n")
        self.commit_all("tracked")
        # unstaged modification
        self.write("internal/tracked.go", "package t // dirty\n")
        # staged addition
        self.write("internal/staged.go", "package s\n")
        git(self.repo, "add", "internal/staged.go")
        # untracked addition
        self.write("internal/untracked.go", "package u\n")
        payload, error = local_scope.collect_status_payload(self.repo)
        self.assertIsNone(error)
        self.assertIn(b"internal/tracked.go", payload)
        self.assertIn(b"internal/staged.go", payload)
        self.assertIn(b"internal/untracked.go", payload)
        selection = local_scope.select(payload)
        self.assertEqual(selection["mode"], "selected")
        self.assertTrue(selection["selection"]["test-build"])

    def test_gitignored_untracked_files_stay_out_of_scope(self) -> None:
        self.branch("feature/ignored")
        # The temp repo does not inherit the real repo's .gitignore; create one.
        Path(self.repo, ".gitignore").write_text("tmp/\n", encoding="utf-8")
        Path(self.repo, "tmp").mkdir()
        Path(self.repo, "tmp", "cache.bin").write_bytes(b"\x00")
        payload, error = local_scope.collect_status_payload(self.repo)
        self.assertIsNone(error)
        self.assertNotIn(b"tmp/cache.bin", payload)


class SelectionTests(RepoFixture):
    def selection_for(self, mutate) -> dict:
        self.branch("feature/change")
        mutate()
        self.commit_all("change")
        payload, error = local_scope.collect_status_payload(self.repo)
        self.assertIsNone(error)
        return local_scope.select(payload)

    def test_empty_tree_is_conservative_full(self) -> None:
        payload, error = local_scope.collect_status_payload(self.repo)
        self.assertIsNone(error)
        selection = local_scope.select(payload)
        self.assertEqual(selection["mode"], "full")
        self.assertIn("empty-diff", selection["reasons"])

    def test_go_change_selects_go_jobs_only(self) -> None:
        selection = self.selection_for(lambda: self.write("internal/x.go", "package x\n"))
        self.assertEqual(selection["mode"], "selected")
        self.assertTrue(selection["selection"]["lint"])
        self.assertTrue(selection["selection"]["security"])
        self.assertTrue(selection["selection"]["test-build"])
        self.assertTrue(selection["selection"]["tui"])
        self.assertFalse(selection["selection"]["bridge-typecheck"])
        self.assertFalse(selection["selection"]["desktop-rune"])

    def test_go_ipc_change_also_selects_desktop_rune(self) -> None:
        selection = self.selection_for(lambda: self.write("internal/ipc/x.go", "package ipc\n"))
        self.assertTrue(selection["selection"]["desktop-rune"])
        self.assertTrue(selection["selection"]["test-build"])

    def test_bridge_sync_files_select_test_build_too(self) -> None:
        selection = self.selection_for(lambda: self.write("bridge/index.ts", "export {}\n"))
        self.assertTrue(selection["selection"]["bridge-typecheck"])
        self.assertTrue(selection["selection"]["test-build"])

    def test_rust_ipc_change_selects_rune_and_test_build(self) -> None:
        selection = self.selection_for(
            lambda: self.write("desktop-rune/crates/aurelia-ipc/src/lib.rs", "// x\n")
        )
        self.assertTrue(selection["selection"]["desktop-rune"])
        self.assertTrue(selection["selection"]["test-build"])
        self.assertFalse(selection["selection"]["lint"])

    def test_makefile_change_forces_full_own_ci(self) -> None:
        selection = self.selection_for(
            lambda: self.write("Makefile", "# touched\n")
        )
        self.assertEqual(selection["mode"], "full")
        self.assertIn("own-ci", selection["reasons"])

    def test_untracked_scripts_change_forces_full_own_ci(self) -> None:
        self.branch("feature/tools")
        self.write("scripts/local-validate/tool.py", "print(1)\n")
        payload, error = local_scope.collect_status_payload(self.repo)
        self.assertIsNone(error)
        selection = local_scope.select(payload)
        self.assertEqual(selection["mode"], "full")
        self.assertIn("own-ci", selection["reasons"])

    def test_docs_only_selects_nothing(self) -> None:
        def mutate() -> None:
            self.write("docs/notes.md", "note\n")
            self.write("openspec/changes/foo/proposal.md", "why\n")

        selection = self.selection_for(mutate)
        self.assertEqual(selection["mode"], "selected")
        self.assertFalse(any(selection["selection"].values()))
        self.assertIn("docs-only", selection["reasons"])


class SelectorContractTests(unittest.TestCase):
    def test_non_utf8_payload_is_full(self) -> None:
        selection = local_scope.select(b"M\tdocs/\xff.md\n")
        self.assertEqual(selection["mode"], "full")
        self.assertIn("non-utf8", selection["reasons"])

    def test_empty_payload_is_full(self) -> None:
        selection = local_scope.select(b"")
        self.assertEqual(selection["mode"], "full")
        self.assertIn("empty-diff", selection["reasons"])

    def test_selector_output_is_versioned_contract(self) -> None:
        selection = local_scope.select(b"M\tdocs/a.md\n")
        self.assertEqual(selection["version"], 1)
        self.assertEqual(
            set(selection), {"version", "mode", "selection", "reasons"}
        )
        json.dumps(selection)  # must stay serializable


class FallbackContractTests(unittest.TestCase):
    """L2: the local full-selection fallback must equal the real selector's
    own conservative full contract (version, mode, job keys, all-true)."""

    def _load_selector_module(self):
        spec = importlib.util.spec_from_file_location(
            "ci_scope_under_test", local_scope.CI_SCOPE_SCRIPT
        )
        module = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(module)
        return module

    def test_job_keys_match_real_selector(self):
        ci_scope = self._load_selector_module()
        self.assertEqual(local_scope.JOB_KEYS, ci_scope.JOB_KEYS)

    def test_full_selection_equals_selector_empty_diff_fallback(self):
        result = subprocess.run(
            [
                sys.executable,
                str(local_scope.CI_SCOPE_SCRIPT),
                "--files-from",
                "-",
                "--event",
                "pull_request",
            ],
            input=b"",
            capture_output=True,
            check=False,
        )
        self.assertEqual(result.returncode, 0, result.stderr.decode("utf-8", errors="replace"))
        real = json.loads(result.stdout)
        local = local_scope.full_selection("local-fallback")
        self.assertEqual(set(real), set(local))
        self.assertEqual(real["version"], 1)
        self.assertEqual(local["version"], 1)
        self.assertEqual(real["mode"], "full")
        self.assertEqual(local["mode"], "full")
        self.assertEqual(real["selection"], local["selection"])
        self.assertTrue(local["reasons"])


class IpcResidueSelectionTests(RepoFixture):
    """The standalone IPC crate's generated residue -- the untracked
    Cargo.lock at the exact path and the crate's untracked target/ tree --
    is dropped from local selection, and ONLY that. Tracked/staged locks,
    crate sources, other locks and every diff path still reach the real CI
    selector, so local selection never becomes narrower than CI's."""

    def _seed_residue(self) -> None:
        self.write("desktop-rune/crates/aurelia-ipc/Cargo.lock", "# generated\n")
        self.write("desktop-rune/crates/aurelia-ipc/target/debug/sentinel", "x\n")

    def test_residue_only_is_empty_and_docs_stays_docs_only(self):
        # Residue alone: after filtering, the change set is empty and the
        # selector's conservative empty-diff full verdict is kept.
        self._seed_residue()
        payload, error = local_scope.collect_status_payload(self.repo)
        self.assertIsNone(error)
        self.assertEqual(payload, b"")
        self.assertIn("empty-diff", local_scope.select(payload)["reasons"])
        # A docs change next to the residue stays docs-only: the residue no
        # longer forces test-build + desktop-rune (rune-ipc).
        self.write("docs/validate-proof.md", "proof\n")
        payload, error = local_scope.collect_status_payload(self.repo)
        self.assertIsNone(error)
        self.assertNotIn(b"aurelia-ipc", payload)
        selection = local_scope.select(payload)
        self.assertEqual(selection["mode"], "selected")
        self.assertEqual(selection["reasons"], ["docs-only"])
        self.assertFalse(any(selection["selection"].values()))

    def test_staged_and_committed_lock_still_select_rune_ipc(self):
        self._seed_residue()
        git(self.repo, "add", "desktop-rune/crates/aurelia-ipc/Cargo.lock")
        payload, error = local_scope.collect_status_payload(self.repo)
        self.assertIsNone(error)
        self.assertIn(b"desktop-rune/crates/aurelia-ipc/Cargo.lock", payload)
        self.assertNotIn(b"target/debug/sentinel", payload)
        selection = local_scope.select(payload)
        self.assertIn("rune-ipc", selection["reasons"])
        self.assertTrue(selection["selection"]["test-build"])
        self.assertTrue(selection["selection"]["desktop-rune"])
        # Committed on top of main, the lock arrives through the committed
        # diff and selects exactly the same way (the untracked target
        # residue stays filtered).
        self.branch("feature/ipc-lock")
        git(self.repo, "commit", "-m", "track the ipc lock")
        payload, error = local_scope.collect_status_payload(self.repo)
        self.assertIsNone(error)
        self.assertIn(b"desktop-rune/crates/aurelia-ipc/Cargo.lock", payload)
        selection = local_scope.select(payload)
        self.assertIn("rune-ipc", selection["reasons"])
        self.assertTrue(selection["selection"]["desktop-rune"])

    def test_sources_and_other_locks_are_never_excluded(self):
        # An untracked crate source still selects (rune-ipc).
        self.write("desktop-rune/crates/aurelia-ipc/src/extra.rs", "// new\n")
        payload, error = local_scope.collect_status_payload(self.repo)
        self.assertIsNone(error)
        self.assertIn(b"desktop-rune/crates/aurelia-ipc/src/extra.rs", payload)
        selection = local_scope.select(payload)
        self.assertIn("rune-ipc", selection["reasons"])
        self.assertTrue(selection["selection"]["test-build"])
        # Another crate's untracked lock is never excluded (rune).
        self.write("desktop-rune/crates/other-crate/Cargo.lock", "# other\n")
        payload, error = local_scope.collect_status_payload(self.repo)
        self.assertIsNone(error)
        self.assertIn(b"desktop-rune/crates/other-crate/Cargo.lock", payload)
        selection = local_scope.select(payload)
        self.assertIn("rune", selection["reasons"])
        self.assertTrue(selection["selection"]["desktop-rune"])

    def test_tracked_source_modification_is_never_excluded(self):
        self.write("desktop-rune/crates/aurelia-ipc/src/lib.rs", "// base\n")
        self.commit_all("seed ipc crate source")
        self.branch("feature/ipc-change")
        self.write("desktop-rune/crates/aurelia-ipc/src/lib.rs", "// modified\n")
        payload, error = local_scope.collect_status_payload(self.repo)
        self.assertIsNone(error)
        self.assertIn(b"desktop-rune/crates/aurelia-ipc/src/lib.rs", payload)
        selection = local_scope.select(payload)
        self.assertIn("rune-ipc", selection["reasons"])
        self.assertTrue(selection["selection"]["test-build"])
        self.assertTrue(selection["selection"]["desktop-rune"])

    def test_workspace_target_paths_reach_the_selector(self):
        # desktop-rune/target/ is the CI selector's rune-build-output full
        # verdict; the local residue filter must not silently drop it (it is
        # not the crate's generated target).
        self.write("desktop-rune/target/debug/stray", "x\n")
        payload, error = local_scope.collect_status_payload(self.repo)
        self.assertIsNone(error)
        self.assertIn(b"desktop-rune/target/debug/stray", payload)
        selection = local_scope.select(payload)
        self.assertEqual(selection["mode"], "full")
        self.assertIn("rune-build-output", selection["reasons"])


class PycacheIgnoreTests(RepoFixture):
    """M1: an existing __pycache__ under scripts/local-validate stays out of
    the change set via the repo's specific gitignore entry."""

    def test_specific_gitignore_entry_covers_existing_pycache(self):
        gitignore = (local_scope.REPO_ROOT / ".gitignore").read_text(encoding="utf-8")
        entry = next(
            line
            for line in gitignore.splitlines()
            if "__pycache__" in line and "local-validate" in line and not line.startswith("#")
        )
        self.assertEqual(entry, "scripts/local-validate/__pycache__/")
        self.write(".gitignore", entry + "\n")
        self.write("scripts/local-validate/__pycache__/local_scope.cpython-315.pyc", "stale")
        self.write("scripts/local-validate/local_scope.py", "print(1)\n")
        payload, error = local_scope.collect_status_payload(self.repo)
        self.assertIsNone(error)
        self.assertNotIn(b"__pycache__", payload)
        self.assertIn(b"scripts/local-validate/local_scope.py", payload)


class SelectorOutputValidationTests(unittest.TestCase):
    """L2: select() must validate the real contract — mode and exact boolean
    job keys — degrading to full("selector-error") on anything else, so a
    malfunctioning selector can never produce a narrower-than-full verdict."""

    def _select_with_output(self, payload_obj) -> dict:
        fake = mock.Mock(returncode=0, stdout=json.dumps(payload_obj).encode("utf-8"))
        with mock.patch.object(local_scope.subprocess, "run", mock.Mock(return_value=fake)):
            return local_scope.select(b"M\tdocs/a.md\n")

    def _valid(self, **overrides) -> dict:
        base = {
            "version": 1,
            "mode": "selected",
            "selection": {key: False for key in local_scope.JOB_KEYS},
            "reasons": ["test"],
        }
        base.update(overrides)
        return base

    def test_valid_outputs_pass_through_unchanged(self):
        selected = self._valid()
        self.assertEqual(self._select_with_output(selected), selected)
        full = self._valid(
            mode="full", selection={key: True for key in local_scope.JOB_KEYS}
        )
        self.assertEqual(self._select_with_output(full), full)

    def test_invalid_or_missing_mode_degrades_to_full(self):
        for mode in ("weird", "SELECTED", 1):
            result = self._select_with_output(self._valid(mode=mode))
            self.assertEqual(result, local_scope.full_selection("selector-error"))
        without_mode = self._valid()
        del without_mode["mode"]
        self.assertEqual(
            self._select_with_output(without_mode),
            local_scope.full_selection("selector-error"),
        )

    def test_non_boolean_selection_values_degrade_to_full(self):
        for bad in ("yes", 1, None, [], {}):
            selection = {key: False for key in local_scope.JOB_KEYS}
            selection["lint"] = bad
            result = self._select_with_output(self._valid(selection=selection))
            self.assertEqual(result, local_scope.full_selection("selector-error"))

    def test_missing_or_extra_keys_degrade_to_full(self):
        selection = {key: False for key in local_scope.JOB_KEYS}
        del selection["lint"]
        self.assertEqual(
            self._select_with_output(self._valid(selection=selection)),
            local_scope.full_selection("selector-error"),
        )
        selection_with_extra = {key: False for key in local_scope.JOB_KEYS}
        selection_with_extra["extra"] = False
        self.assertEqual(
            self._select_with_output(self._valid(selection=selection_with_extra)),
            local_scope.full_selection("selector-error"),
        )

    def test_wrong_version_degrades_to_full(self):
        self.assertEqual(
            self._select_with_output(self._valid(version=2)),
            local_scope.full_selection("selector-error"),
        )


if __name__ == "__main__":
    unittest.main()
