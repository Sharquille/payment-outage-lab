#!/bin/sh
# Runs the lab on this computer: normal sales, PINs, an outage and a crash.
# It keeps its certificates, keys and saved sales in a temporary folder.
set -eu
cd "$(dirname "$0")/.."
mkdir -p bin logs
rm -f logs/*.log
go build -o bin/ ./cmd/...
tmp=$(mktemp -d)
gateway="" bank=""
trap 'stop $gateway 2>/dev/null; stop $bank 2>/dev/null; rm -rf "$tmp"' EXIT
bin/labcert -dir "$tmp/certs"

# wait_for <log> <message>
wait_for() {
	for _ in 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15; do
		grep -q "\"msg\":\"$2\"" "$1" && return
		sleep 0.2
	done
	cat "$1" >&2
	exit 1
}
starts=0 # every start gets its own log
start_bank() {
	starts=$((starts + 1))
	bank_log=logs/bank-$starts.log
	bin/bank -addr 127.0.0.1:5001 -settings "$tmp/certs/bank.json" "$@" >"$bank_log" &
	bank=$!
	[ -z "$gateway" ] || wait_for "$bank_log" "line opened"
}
start_gateway() {
	starts=$((starts + 1))
	gateway_log=logs/gateway-$starts.log
	bin/gateway -addr 127.0.0.1:8443 -cert "$tmp/certs/gateway.pem" -key "$tmp/certs/gateway-key.pem" \
		-keys "$tmp/certs/gateway.json" >"$gateway_log" &
	gateway=$!
	wait_for "$gateway_log" "bank line up"
}
stop() {
	kill "$1" || true
	wait "$1" 2>/dev/null || true
}
pos() {
	command=$1
	shift
	bin/pos "$command" -certs "$tmp/certs" -data "$tmp/data" "$@" 2>>logs/checkout.log
}
say() { printf '%-32s %s\n' "$1" "$2"; }

start_bank
start_gateway

echo "Line up"
say "Card checks the PIN" "$(pos pay)"
say "Bank checks the PIN" "$(pos pay -card bankpin)"
say "Wrong PIN, bank checks" "$(pos pay -card bankpin -pin 9999)"
say "Wrong PIN, card checks" "$(pos pay -pin 9999)"
say "No money" "$(pos pay -card decline)"

echo
echo "Line down"
stop "$gateway"
saved=$(pos pay)
say "Small sale" "$saved"
say "Over the \$50 limit" "$(pos pay -amount 50.01)"
say "Card that needs the bank" "$(pos pay -card bankpin)"
say "Card with no money" "$(pos pay -card decline)"
echo "Still on the disk after the checkout restarted:"
pos list | sed 's/^/  /'

echo
echo "Line back"
start_gateway
pos send | sed 's/^/  /'

echo
echo "Checkout killed in the middle of a sale"
stop "$bank"
start_bank -lose-replies 1
bin/pos pay -id CRASHEDSALE1 -certs "$tmp/certs" -data "$tmp/data" 2>>logs/checkout.log &
victim=$!
for _ in 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16 17 18 19 20; do
	grep -q CRASHEDSALE1 "$bank_log" && break
	sleep 0.1
done
kill -9 "$victim"
wait "$victim" 2>/dev/null || true
echo "  bank took the money: $(grep -c '"sale":"CRASHEDSALE1".*"code":"00"' "$bank_log") time"
pos send | grep CRASHEDSALE1 | sed 's/^/  /'
echo "  bank gave it back:   $(grep -c '"sale":"CRASHEDSALE1".*"refunded":2000' "$bank_log") time"

echo
echo "Journey of the sale that was saved offline:"
scripts/trace.sh "${saved%% *}"
