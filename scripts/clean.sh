#!/bin/sh
# Shows what the lab has left behind, and deletes it once you type yes.
#   scripts/clean.sh                this computer. Your own work stays
#   scripts/clean.sh --everything   this computer, and your own work with it
#   scripts/clean.sh <server>       the lab's images on an EVE-NG server
# <server> is the name you use with ssh. It only touches what carries the lab's
# own names or its mark, and never an image that a lab still needs.
set -eu
cd "$(dirname "$0")/.."
grep -qx 'module payment-outage-lab' go.mod 2>/dev/null || {
	echo "This isn't the lab's folder, so nothing was touched." >&2
	exit 1
}
server="" everything=""
case ${1:-} in
--everything) everything=yes ;;
-*)
	echo "use: scripts/clean.sh, scripts/clean.sh --everything or scripts/clean.sh <server>" >&2
	exit 2
	;;
*) server=${1:-} ;;
esac

# there runs something on the server, or here if there is none.
there() {
	if [ -n "$server" ]; then ssh -o BatchMode=yes -o ConnectTimeout=10 "$server" "$1"; else sh -c "$1"; fi </dev/null
}
dock() {
	if [ -n "$server" ]; then there "docker -H tcp://127.0.0.1:4243 $*"; else docker "$@" </dev/null; fi
}
line() { printf '  %-28s %8s  %s\n' "$1" "$2" "$3"; }
files="" images="" machines="" keep="" shown=""

# file <name> <what it is> puts something from the project's folder on the list.
file() {
	[ -e "$1" ] && [ -n "$(ls -A "$1")" ] || return 0
	files="$files $1"
	shown="$shown$(line "$1" "$(du -sh "$1" | cut -f1)" "$2")
"
}
# own does the same for your own work, but only if you asked for everything.
own() {
	[ -e "$1" ] && [ -n "$(ls -A "$1")" ] || return 0
	if [ -n "$everything" ]; then file "$@"; else keep="$keep$(line "$1" "$(du -sh "$1" | cut -f1)" "$2")
"; fi
}

docker=yes
if [ -n "$server" ]; then
	dock version >/dev/null || {
		echo "Docker on $server doesn't answer, so nothing was touched." >&2
		exit 1
	}
else
	if curl -s -m 5 http://127.0.0.1:8090/api/state 2>/dev/null | grep -q '"drills"'; then
		echo "The lab is still running. Stop it first, then try again." >&2
		exit 1
	fi
	file bin "programs, built from the code"
	file certs "test certificates"
	file data "test sales"
	file logs "logs"
	file drill-lab "the last case"
	file drills.test "a test program"
	own drill-progress.json "your record"
	own old-progress.json "your older record"
	own captures "your saved recordings"
	own eve "your EVE-NG lab files, with their keys"
	if ! command -v docker >/dev/null; then
		docker=""
	elif ! docker version >/dev/null 2>&1; then
		docker=""
		echo "Docker isn't running, so its images aren't in this list."
	fi
fi

if [ -n "$docker" ]; then
	needed=$(dock ps -a --format '{{.Image}},{{.ID}}')
	# A lab in EVE-NG that is stopped or wiped has no machines, but its file names
	# their images.
	labs=$(there "[ ! -d /opt/unetlab/labs ] || grep -rhoE 'payment-lab-[a-z]+:[0-9.]+' /opt/unetlab/labs --include='*.unl'") || [ $? -eq 1 ] || {
		echo "EVE-NG's lab files can't be read, so I can't tell which images they need. Nothing was touched." >&2
		exit 1
	}
	needed="$needed
$labs"
	if [ -z "$server" ]; then
		mark=label=payment-lab=docker.sh # what scripts/docker.sh puts on its machines
		if [ -n "$(docker ps -q --filter "$mark")" ]; then
			echo "The lab is still running. Type scripts/docker.sh stop first, then try again." >&2
			exit 1
		fi
		boxes=$(docker ps -aq --filter "$mark")
		if [ -n "$boxes" ] && [ -n "$everything" ]; then
			machines=yes
			shown="$shown$(line "the Docker lab's machines" "" "with your record in them")
"
			needed=$(echo "$needed" | grep -vF "$boxes" || true)
		elif [ -n "$boxes" ]; then
			keep="$keep$(line "the Docker lab's machines" "" "with your record in them")
"
		fi
	fi
	# The second list is of older builds, which lose their name to a newer one.
	for image in $(
		dock images --format '{{.Repository}}:{{.Tag}},{{.ID}},{{.Size}}' | grep '^payment-lab-' || true
		dock images --filter dangling=true --filter label=made-by=payment-outage-lab --format '{{.ID}},{{.ID}},{{.Size}}'
	); do
		name=${image%%,*} size=${image##*,}
		if echo "$needed" | cut -d, -f1 | grep -qxF "$name"; then
			keep="$keep$(line "$name" "$size" "image that a lab still needs")
"
		else
			images="$images $name"
			case $name in *:*) what="image" ;; *) what="older build, without a name" ;; esac
			shown="$shown$(line "$name" "$size" "$what")
"
		fi
	done
fi

# The build also downloads three images that others make. Your own projects may use
# them, so they stay, but you should know that they are there.
if [ -n "$docker" ]; then
	have=$(dock images -a --digests --format '{{.Repository}}@{{.Digest}},{{.Size}}')
	for from in $(sed -n 's/^FROM \([^ ]*\):[^@ ]*\(@sha256:[0-9a-f]*\).*/\1\2/p' Dockerfile | sort -u); do
		size=$(echo "$have" | awk -F, -v name="$from" '$1 == name { print $2; exit }')
		[ -z "$size" ] || keep="$keep$(line "${from%%@*}" "$size" "downloaded for the build. Other projects may use it")
"
	done
fi

[ -z "$keep" ] || printf 'These stay:\n%s\n' "$keep"
if [ -z "$shown" ]; then
	echo "There is nothing to clean up."
	exit
fi
printf 'These can go:\n%s' "$shown"
[ -z "$images" ] || echo "Images share parts, so you get back less than these sizes together."
[ -z "$everything" ] || echo "Your own work is in this list, and nobody can bring it back."
printf 'Type yes to delete what can go: '
read -r answer || answer=""
if [ "$answer" != yes ]; then
	echo "Nothing was deleted."
	exit
fi

[ -z "$machines" ] || scripts/docker.sh remove >/dev/null
for f in $files; do rm -rf "./$f"; done
left=""
for image in $images; do dock rmi "$image" >/dev/null 2>&1 || left="$left $image"; done
[ -z "$left" ] || echo "Docker kept these, because something still uses them:$left"
echo "Deleted. The next start builds again what it needs."
