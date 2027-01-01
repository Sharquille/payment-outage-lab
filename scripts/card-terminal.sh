#!/bin/sh
# Opens the practice card terminal in a browser. Press Enter here to cut the line to the
# payment processor, and again to mend it.
. "$(dirname "$0")/lab.sh"
till=""
trap 'stop $till 2>/dev/null; stop $gateway 2>/dev/null; stop $bank 2>/dev/null; rm -rf "$tmp"' EXIT
trap 'exit 0' INT TERM

start_bank
start_gateway
bin/pos till -certs "$tmp/certs" -data "$tmp/data" 2>logs/checkout.log >/dev/null &
till=$!
wait_for logs/checkout.log "till open"
sleep 0.2
kill -0 "$till" 2>/dev/null || { cat logs/checkout.log >&2; echo "The card terminal didn't start. Is port 8080 in use?" >&2; exit 1; }

page=http://localhost:8080
echo "Card terminal: $page"
case $(uname) in Darwin) open "$page" ;; *) xdg-open "$page" 2>/dev/null || true ;; esac
echo "Press Enter to cut the line. Press Ctrl-C to stop."
while read -r _; do
	if [ -n "$gateway" ]; then
		stop "$gateway"
		gateway=""
		echo "Line cut. Press Enter to mend it."
	else
		start_gateway
		echo "Line mended. Press Enter to cut it."
	fi
done
