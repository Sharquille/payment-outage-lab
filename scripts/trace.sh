#!/bin/sh
# Prints one sale's journey, in time order, from every log.
#   scripts/trace.sh <sale ID> [log files]
set -eu
id=${1:?"use: scripts/trace.sh <sale ID> [log files]"}
shift
[ $# -gt 0 ] || set -- "$(dirname "$0")"/../logs/*.log
# Every line starts with its time, so sorting the lines orders the events. The
# logs drop trailing zeros from the time, and "Z" would sort after a digit.
grep -hF "\"sale\":\"$id\"" "$@" | sed 's/^\({"time":"[^"]*\)Z"/\1+00:00"/' | LC_ALL=C sort
