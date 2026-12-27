#!/bin/sh
# Opens the drills: a payment system that breaks on purpose, for you to repair.
set -eu
cd "$(dirname "$0")/.."
mkdir -p bin
go build -o bin/ ./cmd/...
page=http://127.0.0.1:8090
# Two pairs of brackets: the drills program below doesn't know this one, and would
# leave it in the list of programs as a dead one.
( (
	sleep 1
	case $(uname) in Darwin) open "$page" ;; *) xdg-open "$page" 2>/dev/null || true ;; esac
) & )
exec bin/drills
