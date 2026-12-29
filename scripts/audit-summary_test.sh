#!/bin/sh
# Runs audit-summary.sh on committed fixtures and compares its output with hand-counted results.
# The contract with the real writer is in bridge/audit-summary-contract.test.ts (npm test).
# Manual run: AUDIT_TEST_TMP=$(mktemp -d) sh scripts/audit-summary_test.sh; npm test in bridge/ runs it too.
set -eu
here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/.." && pwd)
testdata="$root/bridge/testdata"
fixture="$testdata/audit-sample.log"
summary="$here/audit-summary.sh"

"$summary" "$fixture" | diff -u "$testdata/audit-sample.summary.txt" -

# expect_line LABEL LINE OUTPUT: fails unless LINE is a whole line of OUTPUT.
expect_line() {
  if ! printf '%s\n' "$3" | grep -qxF "$2"; then
    echo "audit-summary_test: $1: missing line '$2'" >&2
    exit 1
  fi
}

# expect_no_line LABEL TEXT OUTPUT: fails when TEXT appears anywhere in OUTPUT.
expect_no_text() {
  if printf '%s\n' "$3" | grep -qF "$2"; then
    echo "audit-summary_test: $1: '$2' must not appear in the output" >&2
    exit 1
  fi
}

# expect_failure LABEL COMMAND...: the command must exit non-zero and print nothing on stdout.
expect_failure() {
  label=$1
  shift
  status=0
  out=$("$@" 2>/dev/null) || status=$?
  if [ "$status" -eq 0 ]; then
    echo "audit-summary_test: $label: expected a non-zero exit" >&2
    exit 1
  fi
  if [ -n "$out" ]; then
    echo "audit-summary_test: $label: no totals may be printed, got output" >&2
    exit 1
  fi
}

# An empty file is a valid log with nothing in it.
empty_out=$("$summary" "$testdata/audit-empty.log")
expect_line "empty file" "Lines: 0 parsed, 0 malformed skipped" "$empty_out"
expect_line "empty file" "Period: none" "$empty_out"
expect_line "empty file" "Blocked (enforced): 0" "$empty_out"
expect_line "empty file" "Would block (recorded): 0" "$empty_out"

# A rotated set is read as one log: the counts add up and the period covers both files.
rotated_out=$("$summary" "$fixture" "$fixture")
expect_line "rotated set" "Files: 2" "$rotated_out"
expect_line "rotated set" "Read: audit-sample.log audit-sample.log" "$rotated_out"
expect_line "rotated set" "Lines: 14 parsed, 4 malformed skipped" "$rotated_out"
expect_line "rotated set" "Blocked (enforced): 4" "$rotated_out"
expect_line "rotated set" "Would block (recorded): 8" "$rotated_out"
expect_line "rotated set" "Period: 2026-12-24T09:00:00.000Z to 2026-12-24T09:11:00.000Z" "$rotated_out"
expect_no_text "rotated set" "Warning:" "$rotated_out"

# A single file with a rotated sibling that was not passed warns that the totals may be partial.
rot_out=$("$summary" "$testdata/audit-rotation.log")
expect_line "rotated sibling" "Warning: rotated copy audit-rotation.log.1 exists but is not passed; totals may be partial" "$rot_out"
# A rotated copy passed without its current file also warns.
rot_only_out=$("$summary" "$testdata/audit-rotation.log.1")
expect_line "rotated copy only" "Warning: only the rotated copy audit-rotation.log.1 is passed; the current file is missing; totals may be partial" "$rot_only_out"

# A missing file, a directory, or no argument fails with no totals.
expect_failure "missing file" "$summary" "$testdata/does-not-exist.log"
expect_failure "directory" "$summary" "$testdata"
status=0
"$summary" >/dev/null 2>&1 || status=$?
[ "$status" -eq 2 ] || { echo "audit-summary_test: no arguments must exit 2, got $status" >&2; exit 1; }

# A reader that fails part-way must not produce a partial total: awk is replaced by a failing stub.
# The stubs need the real awk, resolved before PATH changes, and a scratch folder for markers.
real_awk=$(command -v awk) || real_awk=""
[ -n "$real_awk" ] || { echo "audit-summary_test: awk not found on PATH" >&2; exit 1; }
scratch=${AUDIT_TEST_TMP:?"audit-summary_test: set AUDIT_TEST_TMP to a writable folder (npm test sets it)"}
# marker_check NAME LABEL: the stub must leave NAME in this run (none may be left from before).
marker_check() {
  [ ! -e "$scratch/$1" ] || { echo "audit-summary_test: $2: stale marker $1" >&2; exit 1; }
}
marker_ran() {
  [ -e "$scratch/$1" ] || { echo "audit-summary_test: $2: the stub did not run (no $1)" >&2; exit 1; }
}
marker_check awk-stage1 "failed reader"
expect_failure "failed reader" env PATH="$testdata/audit-fail-awk:$PATH" AUDIT_REAL_AWK="$real_awk" AUDIT_TEST_TMP="$scratch" "$summary" "$fixture"
marker_ran awk-stage1 "failed reader"
marker_check sort-ran "failed sort"
expect_failure "failed sort" env PATH="$testdata/audit-fail-sort:$PATH" AUDIT_REAL_AWK="$real_awk" AUDIT_TEST_TMP="$scratch" "$summary" "$fixture"
marker_ran sort-ran "failed sort"

# A present enforcement value that is neither enforced nor recorded is incompatible: it is counted,
# left out of the totals and never printed. An allowed record has no enforcement key and stays normal.
odd_out=$("$summary" "$testdata/audit-unknown-enforcement.log")
expect_line "unknown enforcement" "Incompatible: 1 (bad timestamp, missing rule or tool, bad composition, or unknown enforcement; only unknown enforcement is left out of the totals)" "$odd_out"
expect_line "unknown enforcement" "Lines: 3 parsed, 0 malformed skipped" "$odd_out"
expect_line "unknown enforcement" "Blocked (enforced): 0" "$odd_out"
expect_line "unknown enforcement" "Would block (recorded): 1" "$odd_out"
expect_no_text "unknown enforcement" "maybe-secret-value" "$odd_out"

# Legacy records (bash without composition) are counted apart; non-bash records are not legacy.
legacy_out=$("$summary" "$testdata/audit-legacy.log")
expect_line "legacy" "Legacy: 1 (bash or Bash records without composition: older writer or a call named Bash; counted in totals)" "$legacy_out"
expect_line "truncated fallback" "Truncated: 1 (over-long records written as a fallback)" "$legacy_out"
expect_line "legacy totals" "Blocked (enforced): 2" "$legacy_out"
expect_line "legacy composition" "$(printf '    %-18s %3d' simple 1)" "$legacy_out"

# Composition shapes are counted per section. A value outside the enum is counted as incompatible
# and never printed; a record without composition is legacy, not a composition row.
comp_fixture="$testdata/audit-composition.log"
comp_out=$("$summary" "$comp_fixture")
expect_line "composition counts" "Blocked (enforced): 1" "$comp_out"
expect_line "composition counts" "Would block (recorded): 3" "$comp_out"
expect_line "composition header" "  by composition" "$comp_out"
expect_line "composition pipe" "$(printf '    %-18s %3d' pipe 1)" "$comp_out"
expect_line "composition sequence" "$(printf '    %-18s %3d' sequence 1)" "$comp_out"
expect_line "incompatible" "Incompatible: 1 (bad timestamp, missing rule or tool, bad composition, or unknown enforcement; only unknown enforcement is left out of the totals)" "$comp_out"
expect_line "legacy in composition log" "Legacy: 1 (bash or Bash records without composition: older writer or a call named Bash; counted in totals)" "$comp_out"
expect_line "program x composition" "  by program x composition" "$comp_out"
expect_no_text "invalid composition" "rm -rf" "$comp_out"

# Program names outside the writer's fixed list print as "other"; the raw name never appears.
sample_out=$("$summary" "$fixture")
expect_line "unlisted program" "$(printf '    %-18s %3d' other 1)" "$sample_out"
expect_no_text "unlisted program" "rm -rf" "$sample_out"

echo "audit-summary_test: ok"
