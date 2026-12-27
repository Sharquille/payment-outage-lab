# Starts the support desk. In EVE-NG that is a screen with a browser, Wireshark
# and a terminal. Anywhere else it is only the drills page, for your own browser.
# LAB=machines is scripts/docker.sh, where every part has its own machine.
set -eu
chown desk /lab
su-exec desk mkdir -p /lab/drill-lab # a terminal can open there before the drills run
if [ ! -e /eve-net-gate ]; then # the program EVE-NG starts its containers with
	export HOME=/home/desk
	[ "${LAB:-}" != machines ] || until [ -f /run/desk-ready ]; do sleep 0.5; done
	exec su-exec desk bin/drills -container ${LAB:+-machines}
fi
# EVE-NG runs the desk's own settings after this has started.
until [ -f /run/desk-ready ]; do sleep 0.5; done
rm -f /tmp/.X0-lock /tmp/.X11-unix/X0 /run/xrdp.pid /var/run/xrdp/*.pid
export HOME=/home/desk DISPLAY=:0
[ -f /etc/xrdp/rsakeys.ini ] || xrdp-keygen xrdp /etc/xrdp/rsakeys.ini >/dev/null

# keep starts a program again when it stops, so closing a window by mistake
# doesn't end the lab.
keep() { while :; do "$@" || true; sleep 1; done; }
# log saves what a program says, up to 1 MB. Nobody empties these files.
log() { awk 'size < 1000000 { size += length($0) + 1; print; fflush() }' >"/var/log/$1.log"; }
# screen lets EVE-NG's console in, over the port that EVE-NG adds to this machine.
# The desk's other port stays shut: a guest on the Wi-Fi can reach that one, and
# the screen has no password.
screen() {
	console=$(ip -4 -o addr | awk '$2 != "lo" && $4 !~ /^10\.99\.0\./ { sub("/.*", "", $4); print $4; exit }')
	[ -n "$console" ] || return 0 # not there yet, so keep comes back in a second
	sed -i "s|^port=.*3389$|port=tcp://$console:3389|" /etc/xrdp/xrdp.ini
	ln -sf /dev/null sesman.log # xrdp writes there too, and never stops
	xrdp --nodaemon
}
keep screen 2>&1 | log xrdp &
# The screen only answers xrdp, on this machine.
keep su-exec desk Xvnc :0 -localhost -SecurityTypes None -AlwaysShared -geometry 1440x860 2>&1 | log screen &
until [ -S /tmp/.X11-unix/X0 ]; do sleep 0.2; done
keep su-exec desk jwm 2>&1 | log jwm &
where=-container
[ ! -f /home/desk/.ssh/lab ] || where=-machines
keep su-exec desk bin/drills "$where" 2>&1 | log drills &
until nc -z 127.0.0.1 8090; do sleep 0.3; done
su-exec desk firefox-esr >/dev/null 2>&1 &
wait
