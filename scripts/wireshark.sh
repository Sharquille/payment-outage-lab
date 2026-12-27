#!/bin/sh
# Opens a recording in Wireshark with the card message decoder switched on.
#   scripts/wireshark.sh               the newest one you downloaded from the lab
#   scripts/wireshark.sh <recording>   any other
set -eu
file=${1:-$(ls -t "$HOME"/Downloads/payment-lab-*.pcap* 2>/dev/null | head -n 1)}
if [ -z "$file" ]; then
	echo "There is no recording from the lab in your downloads folder. If it is somewhere else, type scripts/wireshark.sh and its name." >&2
	exit 1
fi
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
