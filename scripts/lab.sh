# Shared by demo.sh and card-terminal.sh: builds the programs, and starts and stops the
# bank and the payment processor on this computer. Certificates, keys and saved
# sales go in a temporary folder.
set -eu
cd "$(dirname "$0")/.."
mkdir -p bin logs
rm -f logs/bank-*.log logs/gateway-*.log logs/checkout.log
go build -o bin/ ./cmd/...
# stop <process>, or nothing if it isn't running
stop() {
	[ $# -gt 0 ] || return 0
	kill "$1" || true
	wait "$1" 2>/dev/null || true
}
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
	wait_for "$bank_log" "listening" # it can't if another bank has the port
	[ -z "$gateway" ] || wait_for "$bank_log" "line opened"
}
start_gateway() {
	starts=$((starts + 1))
	gateway_log=logs/gateway-$starts.log
	bin/gateway -addr 127.0.0.1:8443 -cert "$tmp/certs/gateway.pem" -key "$tmp/certs/gateway-key.pem" \
		-keys "$tmp/certs/gateway.json" -used "$tmp/used-sales.json" >"$gateway_log" &
	gateway=$!
	wait_for "$gateway_log" "bank line up"
}
