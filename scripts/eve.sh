#!/bin/sh
# Opens the lab that runs in EVE-NG in this computer's browser.
#   scripts/eve.sh [server]
# The server is the name you use with ssh. Without one it is eve-ng.
set -eu
cd "$(dirname "$0")/.."
mkdir -p bin
go build -o bin/ ./cmd/eve
exec bin/eve "${1:-eve-ng}"
