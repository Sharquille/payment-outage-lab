#!/bin/sh
# Runs the lab on this computer: normal sales, PINs, an outage and a crash.
. "$(dirname "$0")/lab.sh"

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
