# Runs on every payment machine. The desk starts the machine's own program.
rm -rf /run/lab
until [ -f /etc/ssh/host_key ]; do sleep 0.2; done
# What these say goes to Docker's log, up to 1 MB. EVE-NG never empties that.
{
	[ ! -f /attack.sh ] || su-exec nobody sh /attack.sh &
	while :; do /usr/sbin/sshd -D -e; sleep 1; done
} 2>&1 | awk 'size < 1000000 { size += length($0) + 1; print; fflush() }'
