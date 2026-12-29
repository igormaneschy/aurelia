#!/bin/sh
# audit-summary.sh: read-only summary of Aurelia's audit files.
# Usage: audit-summary.sh FILE [FILE...]
# Pass audit-enforcement.log and its rotated copies (audit-enforcement.log.1, ...); a single file is
# checked for rotated siblings only, so pass the full set. Prints the blocked and would-block counts
# by rule, tool, program and composition; the period covered by every record read, including records
# left out of the sections; the base names of the files passed (directories are refused, and control
# characters print as "?"); and counts of malformed, legacy, incompatible and truncated records. A
# name outside its fixed list prints as "other"; no command, argument or path is printed. Uses only
# POSIX sh, awk and sort; it changes nothing. bridge/audit-summary-contract.test.ts checks the lists.
set -eu

# Fixed lists. They mirror the writer: programs (bridge/bash-policy.ts AUDIT_PROGRAMS), tools
# (bridge/tool-policy-map.ts ENTRIES), rules (rule literals in bridge/*.ts) and compositions
# (bridge/bash-composition.ts CompositionShape).
programs='go npm npx git make ls cat grep rg find sed head tail wc
python3 node jq sqlite3 curl wget nc ssh scp rsync sftp cp mv
mkdir touch echo printf cd awk sh bash aurelia'
tools='read Read write Write edit Edit grep Grep find Glob ls LS List bash Bash
fetch_content WebFetch web_search WebSearch web_search_premium WebSearchPremium
get_search_content code_search mcp mcpScript'
rules='daemon_binary daemon_cli exfiltration git_sensitive_args nested_shell path_unresolved
policy_error private_url sensitive_path url_missing state_file destructive env_access
dangerous_git unsafe_make bash_allowlist composition outside_cwd unlisted_tool'
compositions='simple pipe sequence conditional redirect mixed unknown'

if [ "$#" -lt 1 ]; then
  echo "usage: $0 FILE [FILE...]" >&2
  exit 2
fi
# stderr names each path exactly as it was passed, so the operator sees which file failed.
names=""
for file in "$@"; do
  if [ ! -f "$file" ] || [ ! -r "$file" ]; then
    echo "audit-summary: cannot read $file" >&2
    exit 1
  fi
  names="$names ${file##*/}"
done
names=${names# }

# Only a single passed file is checked for rotated copies: the writer keeps up to three.
warning=""
if [ "$#" -eq 1 ]; then
  case $1 in
    *.[0-9]) warning="only the rotated copy ${1##*/} is passed; the current file is missing" ;;
    *) if [ -f "$1.1" ]; then warning="rotated copy ${1##*/}.1 exists but is not passed"; fi ;;
  esac
fi

# Stage 1 emits records per kind and sort groups them. The shell adds "Z" only when awk exits 0.
# BSD awk rejects a newline inside -v, so the lists are passed space-separated.
records=$({ awk -v programs="$(printf '%s ' $programs)" -v tools="$(printf '%s ' $tools)" -v rules="$(printf '%s ' $rules)" -v compositions="$(printf '%s ' $compositions)" '
function load(list, set,   a, i, n) {
  n = split(list, a, /[ \t\n]+/)
  for (i = 1; i <= n; i++) if (a[i] != "") set[a[i]] = 1
}
function field(key,   m) {
  if (match(line, "\"" key "\":\"[^\"]*\"")) {
    m = substr(line, RSTART, RLENGTH)
    sub("^\"" key "\":\"", "", m)
    sub("\"$", "", m)
    return m
  }
  return ""
}
BEGIN { load(programs, PROG); load(tools, TOOL); load(rules, RULE); load(compositions, COMP) }
{
  line = $0
  sub(/^\[security\] /, "", line)
  if (line ~ /^[ \t]*$/) next
  if (line !~ /^\{.*\}[ \t]*$/ || line !~ /"decision":"/ || line !~ /"timestamp":"/) {
    print "M"
    next
  }
  print "P"
  ts = field("timestamp")
  valid = (ts ~ /^[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]T[0-9][0-9]:[0-9][0-9]:[0-9][0-9]\.[0-9][0-9][0-9]Z$/)
  if (valid) print "T\t" ts
  if (index(line, "\"audit_truncated\":true")) print "U"
  # No enforcement key marks an allowed call. An unknown enforcement value has no section, so it is
  # only counted as incompatible. Any other defect is counted once as incompatible and still counted.
  if (index(line, "\"enforcement\":") == 0) next
  enforcement = field("enforcement")
  if (enforcement != "enforced" && enforcement != "recorded") { print "I"; next }
  tool = field("tool_name"); rule = field("rule"); program = field("program"); composition = field("composition")
  if (!valid || tool == "" || rule == "" || (composition != "" && !(composition in COMP))) print "I"
  # The writer sets composition and program only for "bash"; "Bash" is an alias it does not handle,
  # so both spellings lack them. Other tools without them are normal.
  if ((tool == "bash" || tool == "Bash") && index(line, "\"composition\":") == 0) print "L"
  tool_name = tool == "" ? "(none)" : (tool in TOOL ? tool : (tool ~ /^memory_/ ? "memory_*" : "other"))
  rule_name = rule == "" ? "(none)" : (rule in RULE ? rule : "other")
  program_name = program == "" ? "-" : (program in PROG ? program : "other")
  print "S\t" enforcement
  print "K\t" enforcement "\trule\t" rule_name
  print "K\t" enforcement "\ttool\t" tool_name
  print "K\t" enforcement "\tprogram\t" program_name
  if (composition in COMP) {
    print "K\t" enforcement "\tcomposition\t" composition
    print "X\t" enforcement "\t" program_name "\t" composition
  }
}
' "$@" && printf 'Z\n'; } | LC_ALL=C sort) || { echo "audit-summary: cannot read the audit files completely; no totals printed" >&2; exit 1; }

summary=$(printf '%s\n' "$records" | AUDIT_NAMES="$names" AUDIT_WARNING="$warning" awk -v files="$#" '
BEGIN {
  FS = "\t"
  kinds[1] = "rule"; kinds[2] = "tool"; kinds[3] = "program"; kinds[4] = "composition"
}
$1 == "Z" { complete = 1; next }
$1 == "M" { malformed++; next }
$1 == "P" { parsed++; next }
$1 == "T" {
  if (min == "" || $2 < min) min = $2
  if ($2 > max) max = $2
  next
}
$1 == "U" { truncated++; next }
$1 == "L" { legacy++; next }
$1 == "I" { incompatible++; next }
$1 == "S" { total[$2]++; next }
$1 == "K" {
  key = $2 "\t" $3 "\t" $4
  if (!(key in count)) order[++n] = key
  count[key]++
  if ($3 == "composition") comp_seen = 1
  next
}
$1 == "X" {
  key = $2 "\t" $3 "\t" $4
  if (!(key in cross)) xorder[++xn] = key
  cross[key]++
  next
}
END {
  if (!complete) exit 1
  names = ENVIRON["AUDIT_NAMES"]; warning = ENVIRON["AUDIT_WARNING"]
  gsub(/[\001-\037\177]/, "?", names); gsub(/[\001-\037\177]/, "?", warning)
  print "Aurelia audit summary"
  print "Files: " files
  print "Read: " names
  if (min != "") print "Period: " min " to " max
  else print "Period: none"
  print "Lines: " parsed + 0 " parsed, " malformed + 0 " malformed skipped"
  print "Legacy: " legacy + 0 " (bash or Bash records without composition: older writer or a call named Bash; counted in totals)"
  print "Incompatible: " incompatible + 0 " (bad timestamp, missing rule or tool, bad composition, or unknown enforcement; only unknown enforcement is left out of the totals)"
  print "Truncated: " truncated + 0 " (over-long records written as a fallback)"
  if (warning != "") print "Warning: " warning "; totals may be partial"
  print ""
  title["enforced"] = "Blocked (enforced)"
  title["recorded"] = "Would block (recorded)"
  for (s = 1; s <= 2; s++) {
    sec = (s == 1) ? "enforced" : "recorded"
    if (s == 2) print ""
    print title[sec] ": " total[sec] + 0
    for (k = 1; k <= (comp_seen ? 4 : 3); k++) {
      print "  by " kinds[k]
      for (i = 1; i <= n; i++) {
        split(order[i], part, "\t")
        if (part[1] == sec && part[2] == kinds[k]) printf "    %-18s %3d\n", part[3], count[order[i]]
      }
    }
    if (comp_seen) {
      print "  by program x composition"
      for (i = 1; i <= xn; i++) {
        split(xorder[i], part, "\t")
        if (part[1] == sec) printf "    %-18s %-12s %3d\n", part[2], part[3], cross[xorder[i]]
      }
    }
  }
}
') || { echo "audit-summary: incomplete read; no totals printed" >&2; exit 1; }
printf '%s\n' "$summary"
