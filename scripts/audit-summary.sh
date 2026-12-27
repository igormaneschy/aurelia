#!/bin/sh
# audit-summary.sh: read-only summary of Aurelia's audit files.
# Usage: audit-summary.sh FILE [FILE...]
# Pass audit-enforcement.log and any rotated copies (audit-enforcement.log.1, ...). Prints the
# blocked and would-block counts by rule, tool, program and composition shape, the period covered and the number
# of malformed lines skipped. Uses only POSIX sh, awk and sort; it changes nothing.
set -eu

if [ "$#" -lt 1 ]; then
  echo "usage: $0 FILE [FILE...]" >&2
  exit 2
fi
for file in "$@"; do
  if [ ! -r "$file" ]; then
    echo "audit-summary: cannot read $file" >&2
    exit 1
  fi
done

# Stage 1 emits one record per line and per kind; sort then groups each kind by name.
records=$(awk '
function field(key,   m) {
  if (match(line, "\"" key "\":\"[^\"]*\"")) {
    m = substr(line, RSTART, RLENGTH)
    sub("^\"" key "\":\"", "", m)
    sub("\"$", "", m)
    return m
  }
  return ""
}
{
  line = $0
  sub(/^\[security\] /, "", line)
  if (line ~ /^[ \t]*$/) next
  if (line !~ /^\{.*\}[ \t]*$/ || line !~ /"decision":"/ || line !~ /"timestamp":"/) {
    print "M"
    next
  }
  print "P"
  if (field("timestamp") != "") print "T\t" field("timestamp")
  enforcement = field("enforcement")
  if (enforcement == "enforced" || enforcement == "recorded") {
    rule = field("rule"); if (rule == "") rule = "(none)"
    tool = field("tool_name"); if (tool == "") tool = "(none)"
    program = field("program"); if (program == "") program = "-"
    print "S\t" enforcement
    print "K\t" enforcement "\trule\t" rule
    print "K\t" enforcement "\ttool\t" tool
    print "K\t" enforcement "\tprogram\t" program
    composition = field("composition")
    if (composition == "") composition = "-"
    else if (composition !~ /^(simple|pipe|sequence|conditional|redirect|mixed|unknown)$/) composition = "(invalid)"
    print "K\t" enforcement "\tcomposition\t" composition
  }
}' "$@" | LC_ALL=C sort)

printf '%s\n' "$records" | awk -v files="$#" '
BEGIN {
  FS = "\t"
  kinds[1] = "rule"; kinds[2] = "tool"; kinds[3] = "program"; kinds[4] = "composition"
}
$1 == "M" { malformed++; next }
$1 == "P" { parsed++; next }
$1 == "T" {
  if (min == "" || $2 < min) min = $2
  if ($2 > max) max = $2
  next
}
$1 == "S" { total[$2]++; next }
$1 == "K" {
  key = $2 "\t" $3 "\t" $4
  if (!(key in count)) order[++n] = key
  count[key]++
  if ($3 == "composition" && $4 != "-") comp_seen = 1
  next
}
END {
  print "Aurelia audit summary"
  print "Files: " files
  if (parsed > 0) print "Period: " min " to " max
  else print "Period: none"
  print "Lines: " parsed + 0 " parsed, " malformed + 0 " malformed skipped"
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
  }
}
'
