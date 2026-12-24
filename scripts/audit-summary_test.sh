#!/bin/sh
# Runs audit-summary.sh on fixtures and compares its output with hand-counted results.
set -eu
here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/.." && pwd)
fixture="$root/bridge/testdata/audit-sample.log"
summary="$here/audit-summary.sh"

"$summary" "$fixture" | diff -u "$root/bridge/testdata/audit-sample.summary.txt" -

# expect_line LABEL LINE OUTPUT: fails unless LINE is a whole line of OUTPUT.
expect_line() {
  if ! printf '%s\n' "$3" | grep -qxF "$2"; then
    echo "audit-summary_test: $1: missing line '$2'" >&2
    exit 1
  fi
}

# An empty file is a valid log with nothing in it.
empty_out=$("$summary" "$root/bridge/testdata/audit-empty.log")
expect_line "empty file" "Lines: 0 parsed, 0 malformed skipped" "$empty_out"
expect_line "empty file" "Period: none" "$empty_out"
expect_line "empty file" "Blocked (enforced): 0" "$empty_out"
expect_line "empty file" "Would block (recorded): 0" "$empty_out"

# A rotated set is read as one log: the counts add up and the period covers both files.
rotated_out=$("$summary" "$fixture" "$fixture")
expect_line "rotated set" "Files: 2" "$rotated_out"
expect_line "rotated set" "Lines: 14 parsed, 4 malformed skipped" "$rotated_out"
expect_line "rotated set" "Blocked (enforced): 4" "$rotated_out"
expect_line "rotated set" "Would block (recorded): 8" "$rotated_out"
expect_line "rotated set" "Period: 2026-12-24T09:00:00.000Z to 2026-12-24T09:11:00.000Z" "$rotated_out"

if "$summary" "$root/bridge/testdata/does-not-exist.log" >/dev/null 2>&1; then
  echo "audit-summary_test: a missing file must fail" >&2
  exit 1
fi
if "$summary" >/dev/null 2>&1; then
  echo "audit-summary_test: no arguments must fail" >&2
  exit 1
fi
echo "audit-summary_test: ok"
