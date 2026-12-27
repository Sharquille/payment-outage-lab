#!/bin/sh
# Opens the drills: a payment system that breaks on purpose, for you to repair.
set -eu
cd "$(dirname "$0")/.."
mkdir -p bin
go build -o bin/ ./cmd/...
page=http://127.0.0.1:8090
(
	sleep 1
	case $(uname) in Darwin) open "$page" ;; *) xdg-open "$page" 2>/dev/null || true ;; esac
) &
exec bin/drills
