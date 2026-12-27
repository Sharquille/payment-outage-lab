#!/bin/sh
# Records network packets until you press Ctrl-C, saves them in captures/ on
# this computer, and opens them in Wireshark.
#   scripts/packets.sh                          the lab on this computer
#   scripts/packets.sh <server> <machine> [port]   a machine in EVE-NG
# <server> is the name you use with ssh. A machine's first port is eth0.
set -eu
cd "$(dirname "$0")/.."
mkdir -p captures
if [ "$(du -sk captures | cut -f1)" -gt 1048576 ]; then
	echo "The folder captures holds more than 1 GB. Delete the files you don't need, then try again." >&2
	exit 1
fi
# A recording ends at 200 MB. Bash counts in kilobytes, other shells in halves.
blocks=409600
[ -z "${BASH_VERSION:-}" ] || blocks=204800
# Then the system ends the recorder. It needs no crash file for that.
limit() { ulimit -c 0; ulimit -f "$blocks"; }
ended="The recorder has stopped. A recording ends at 200 MB."
machine=${2:-this-computer}
port=${3:-eth0}
file=captures/$machine${2:+-$port}-$(date +%Y%m%d-%H%M%S).pcap
recorder=""
# --immediate-mode below: without it, the last second before Ctrl-C is lost.
finish() {
	trap - EXIT INT TERM
	sleep 0.3 # Ctrl-C has also reached the recorder, so let it finish
	[ -z "$recorder" ] || { kill "$recorder" 2>/dev/null || true; wait "$recorder" 2>/dev/null || true; }
	[ $# -eq 0 ] || on_server rm -f "$tap" >/dev/null 2>&1 || true
	# A recording always starts with a 24 byte header.
	if [ "$(wc -c <"$file")" -le 24 ]; then
		echo "Nothing was recorded."
		rm -f "$file"
		exit 1
	fi
	echo "Saved $file"
	scripts/wireshark.sh "$file"
	exit 0
}

if [ $# -eq 0 ]; then
	case $(uname) in Darwin) loopback=lo0 ;; *) loopback=lo ;; esac
	trap finish EXIT INT TERM
	: >"$file"
	(limit && exec tcpdump --immediate-mode -i "$loopback" -U -w - 'tcp portrange 8443-8445 or tcp portrange 5001-5003 or tcp port 5010') >"$file" &
	recorder=$!
	echo "Recording. Press Ctrl-C to stop."
	wait "$recorder" || echo "$ended"
	exit
fi

server=$1
: "${2:?"which machine? For example: scripts/packets.sh $server bank"}"
for word in "$machine" "$port"; do
	case $word in *[!a-z0-9-]*) echo "\"$word\" isn't a machine or port name" >&2; exit 1 ;; esac
done
on_server() { ssh -o BatchMode=yes -o ConnectTimeout=10 -o ServerAliveInterval=15 "$server" docker -H tcp://127.0.0.1:4243 "$@"; }
tap=payment-lab-tap-$$

found=$(on_server ps -q | while read -r id; do
	[ "$(on_server inspect --format '{{.Config.Hostname}}' "$id" </dev/null)" != "$machine" ] || echo "$id"
done)
case $(echo "$found" | grep -c .) in
0) echo "No running machine is called $machine. The Cisco routers can't be recorded this way: use the machine at the other end of the line." >&2; exit 1 ;;
1) ;;
*) echo "More than one lab is running a machine called $machine. Stop the others first." >&2; exit 1 ;;
esac
if ! on_server image inspect payment-lab-tap:0.5.0 >/dev/null 2>&1; then
	echo "Building the recorder on $server. This happens once."
	on_server build -q -t payment-lab-tap:0.5.0 - <packets/Dockerfile >/dev/null 2>&1
fi

trap 'finish remote' EXIT INT TERM
: >"$file"
# Nothing is kept on the server. The recorder stops by itself after 12 hours, in
# case the connection is lost.
(limit && on_server run --rm --name "$tap" --network "container:$found" --log-driver none \
	--cap-drop ALL --cap-add NET_RAW --entrypoint timeout payment-lab-tap:0.5.0 43200 tcpdump --immediate-mode -i "$port" -U -w -) >"$file" &
recorder=$!
echo "Recording $machine $port. Press Ctrl-C to stop."
wait "$recorder" || echo "$ended"
