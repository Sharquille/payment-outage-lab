#!/bin/sh
# Prints one sale's journey, in time order, from every log.
#   scripts/trace.sh <sale ID> [log files]
set -eu
id=${1:?"use: scripts/trace.sh <sale ID> [log files]"}
shift
[ $# -gt 0 ] || set -- "$(dirname "$0")"/../logs/*.log
# Every line starts with its time, so sorting the lines orders the events. The
# logs drop trailing zeros from the time, and "Z" would sort after a digit.
lines=$(grep -hF "\"sale\":\"$id\"" "$@" | sed 's/^\({"time":"[^"]*\)Z"/\1+00:00"/' | LC_ALL=C sort)
if [ -z "$lines" ]; then
	echo "No log mentions sale $id. Check the ID." >&2
	exit 1
fi
if ! command -v jq >/dev/null; then
	echo "Install jq to see this as a table." >&2
	printf '%s\n' "$lines"
	exit
fi
printf '%s\n' "$lines" | jq -rs '
def pad($n): (. + " " * $n)[0:([$n, length] | max)];
def dollars: "$\(. / 100 | floor).\("0\(. % 100)"[-2:])";
def clock: .[11:-6] | (if contains(".") then . else . + "." end + "000")[0:12];
def detail:
	if .key == "cents" then "amount: \(.value | dollars)"
	elif .key | . == "balance" or . == "refunded" or endswith("_cents") then "\(.key | rtrimstr("_cents")): \(.value | dollars)"
	elif .key == "approval" then "auth number: \(if .value == "" then "none" else .value end)"
	else "\(.key | gsub("_"; " ")): \(if .value == "" then "none" else .value end)" end;
# Puts as many details on a line as fit in 80 columns.
def wrap: reduce .[] as $d ([]; if length > 0 and (.[-1] + $d | length) < 53 then .[-1] += "   " + $d else . + [$d] end);

(map(.terminal) | unique) as $terminals
| "Sale \(.[0].sale), terminal \($terminals | join(" and ")). Times are UTC\(.[0].time[-6:] | if . == "+00:00" then "" else . end).",
"",
"TIME          PART      WHAT HAPPENED",
(.[]
	| "\(.time | clock)  \(.part | pad(8))  \(if .level == "INFO" then "" else "WARNING: " end)\(.msg)",
	(del(.time, .level, .msg, .part, .sale) | if $terminals | length == 1 then del(.terminal) else . end
		| to_entries | map(detail) | wrap[] | " " * 24 + .))'
