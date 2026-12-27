#!/bin/sh
# Runs the full lab in Docker, for anyone without EVE-NG: the same twelve
# machines, with Linux routers in place of the Cisco ones.
#   scripts/docker.sh start     builds what is missing and starts the lab
#   scripts/docker.sh stop      stops it and keeps your record
#   scripts/docker.sh remove    deletes its machines, and your record with them
set -eu
cd "$(dirname "$0")/.."
version=$(sed -n 's/^const version = "\([^"]*\)".*/\1/p' cmd/labfile/main.go)
page=http://127.0.0.1:8090
mark=payment-lab=docker.sh # on everything this script makes, and it touches nothing else

on_desk() { docker exec payment-lab-desk "$@"; }
all() { docker "$@" -q --filter "label=$mark"; }
halt() {
	running=$(all ps)
	[ -z "$running" ] || docker stop -t 1 $running >/dev/null
}

# ours <container or network> <name> says if it exists, and stops if somebody
# else made it.
ours() {
	found=$(docker "$1" ls -q --filter "name=^$2\$" ${3:-})
	[ -n "$found" ] || return 1
	[ -n "$(docker "$1" ls -q --filter "name=^$2\$" --filter "label=$mark" ${3:-})" ] && return
	echo "There is already a $1 called $2 that isn't from this script. Rename or remove it first." >&2
	exit 1
}

# network <name> makes one of the lab's cables. Its addresses in Docker are never
# used, except the desk's. They are from a range that is set aside for tests.
subnets=0
network() {
	subnets=$((subnets + 1))
	ours network "payment-lab-$1" ||
		docker network create --label "$mark" --subnet "198.19.$subnets.0/28" "payment-lab-$1" >/dev/null
}

# machine <name> <image> <network>... [-- <more options>] makes a machine, or
# starts it again. Only the routers and providers may change more than their own
# network: FRR doesn't start without that. They also pass packets on, whichever
# side these come from. The limits keep a mistake inside its own machine: no
# machine can fill the memory or the disk, or use more than one processor.
machine() {
	box=payment-lab-$1 made_from=payment-lab-$2:$version first=payment-lab-$3 more="" rights=""
	shift 3
	while [ $# -gt 0 ] && [ "$1" != -- ]; do
		more="$more payment-lab-$1"
		shift
	done
	[ $# -eq 0 ] || shift
	case $made_from in payment-lab-isp:* | payment-lab-router:*) rights="--cap-add SYS_ADMIN --sysctl net.ipv4.ip_forward=1
		--sysctl net.ipv4.conf.all.rp_filter=0 --sysctl net.ipv4.conf.default.rp_filter=0" ;; esac
	ours container "$box" -a ||
		docker create --label "$mark" --name "$box" --hostname "${box#payment-lab-}" --cap-add NET_ADMIN $rights \
			--cpus 1 --pids-limit 500 --log-driver json-file --log-opt max-size=1m --log-opt max-file=2 --network "$first" "$@" "$made_from" >/dev/null
	joined=$(docker inspect -f '{{range $name, $_ := .NetworkSettings.Networks}}{{$name}} {{end}}' "$box")
	for cable in $more; do
		case " $joined" in *" $cable "*) ;; *) docker network connect "$cable" "$box" ;; esac
	done
	docker start "$box" >/dev/null
}

# plug <machine> <network>... does what EVE-NG does when a machine starts. The
# ports get their names in the order of the map. Then the lines of the machine's
# file that start with "ip " run, and after them the whole file.
plug() {
	plugged=$1 ports="" n=0
	shift
	file=$(on_desk cat "/run/machines/$plugged.sh")
	for cable; do
		mac=$(docker inspect -f "{{(index .NetworkSettings.Networks \"payment-lab-$cable\").MacAddress}}" "payment-lab-$plugged")
		ports="$ports $mac"
	done
	said=$({
		for mac in $ports; do
			echo "port=\$(ip -o link | awk -F '[:@] *' '/$mac/ { print \$2 }')"
			echo "ip link set \$port down; ip addr flush dev \$port; ip link set \$port name wire$n"
			n=$((n + 1))
		done
		while [ $n -gt 0 ]; do
			n=$((n - 1))
			echo "ip link set wire$n name eth$n"
		done
		printf '%s\n' "$file" | grep -E '^ip (addr|link|route) '
		printf '%s\n' "$file"
	} | docker exec -i "payment-lab-$plugged" sh -e 2>&1) || {
		echo "$plugged didn't start: $said" >&2
		exit 1
	}
}

start() {
	if made=$(docker inspect -f '{{.Config.Image}}' payment-lab-desk 2>/dev/null) && [ "$made" != "payment-lab-desk:$version" ]; then
		echo "There is an older lab here, $made. Download your case file from it if you want to keep it, then type: scripts/docker.sh remove" >&2
		exit 1
	fi
	running=$(all ps)
	if [ "$(echo "$running" | wc -l)" -ge 12 ] && on_desk test -f /run/lab-started; then
		echo "The lab is already running: $page"
		return
	fi
	# An earlier start that failed half way leaves some machines running.
	halt
	docker_version=$(docker version -f '{{.Server.Version}}')
	if [ "${docker_version%%.*}" -lt 28 ] 2>/dev/null; then
		echo "Careful: before version 28, Docker can also show the lab to other computers on your network. You have $docker_version." >&2
	fi
	for target in desk router isp guest pos gateway settings switch bank; do
		docker image inspect "payment-lab-$target:$version" >/dev/null 2>&1 && continue
		echo "Building $target. The first one can take a few minutes."
		docker build -q --target "$target" -t "payment-lab-$target:$version" . >/dev/null
	done
	echo "Starting twelve machines."
	trap 'echo "The start has failed, so the machines are stopped again." >&2; halt' EXIT
	trap 'exit 1' INT TERM
	network desk
	# --init clears away programs that have ended.
	machine desk desk desk -- --init --memory 2g -e LAB=machines -p 127.0.0.1:8090:8090 -p 127.0.0.1:8080:8080 -p 127.0.0.1:8092:8092
	on_desk rm -f /run/lab-started
	on_desk test -f /run/machines/machines || on_desk sh -c 'cd / && /lab/bin/labfile -docker /run/machines'
	machines=$(on_desk cat /run/machines/machines)
	for cable in $(echo "$machines" | cut -d' ' -f4- | tr ' ' '\n' | grep -v '^desk$' | awk '!seen[$0]++'); do network "$cable"; done
	echo "$machines" | while read -r name image memory links; do
		[ "$name" != desk ] || continue
		machine "$name" "$image" $links -- --memory "${memory}m" </dev/null
		plug "$name" $links </dev/null
	done
	plug desk
	on_desk touch /run/lab-started
	trap - EXIT INT TERM
	echo "The lab: $page"
	echo "For a terminal on the desk: docker exec -it -u desk -w /lab/drill-lab payment-lab-desk sh -l"
	echo "To stop: scripts/docker.sh stop"
}

case ${1:-} in
start) start ;;
stop)
	halt
	echo "Stopped. Your record is still there for the next start."
	;;
remove)
	boxes=$(all ps -a)
	cables=$(all network ls)
	[ -z "$boxes" ] || docker rm -f $boxes >/dev/null
	[ -z "$cables" ] || docker network rm $cables >/dev/null
	echo "Removed the lab's machines, networks and record. The images are still there: scripts/clean.sh deletes them."
	;;
*)
	echo "use: scripts/docker.sh start, stop or remove" >&2
	exit 2
	;;
esac
