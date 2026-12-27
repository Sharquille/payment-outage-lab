# Runs on every payment machine. The desk starts the machine's own program.
rm -rf /run/lab
[ ! -f /attack.sh ] || su-exec nobody sh /attack.sh &
until [ -f /etc/ssh/host_key ]; do sleep 0.2; done
while :; do /usr/sbin/sshd -D -e; sleep 1; done
