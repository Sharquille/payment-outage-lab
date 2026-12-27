# Starts the support desk. In EVE-NG that is a screen with a browser, Wireshark
# and a terminal. Anywhere else it is only the drills page, for your own browser.
# LAB=machines is scripts/docker.sh, where every part has its own machine.
set -eu
chown desk /lab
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
keep xrdp --nodaemon >/var/log/xrdp.log 2>&1 &
# The screen only answers xrdp, on this machine.
keep su-exec desk Xvnc :0 -localhost -SecurityTypes None -AlwaysShared -geometry 1440x860 >/var/log/screen.log 2>&1 &
until [ -S /tmp/.X11-unix/X0 ]; do sleep 0.2; done
keep su-exec desk jwm >/var/log/jwm.log 2>&1 &
where=-container
[ ! -f /home/desk/.ssh/lab ] || where=-machines
keep su-exec desk bin/drills "$where" >/var/log/drills.log 2>&1 &
until nc -z 127.0.0.1 8090; do sleep 0.3; done
su-exec desk firefox-esr >/dev/null 2>&1 &
wait
