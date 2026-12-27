#!/bin/sh
# Opens a recording in Wireshark with the card message decoder switched on.
#   scripts/wireshark.sh <recording>
set -eu
file=${1:?"use: scripts/wireshark.sh <recording>"}
decoder=$(cd "$(dirname "$0")/../packets" && pwd)/card-messages.lua
file=$(cd "$(dirname "$file")" && pwd)/$(basename "$file")
if [ -d /Applications/Wireshark.app ]; then
	open -na Wireshark --args -X "lua_script:$decoder" "$file"
elif command -v wireshark >/dev/null; then
	wireshark -X "lua_script:$decoder" "$file" >/dev/null 2>&1 &
else
	echo "Wireshark isn't installed. Get it from https://www.wireshark.org" >&2
	exit 1
fi
