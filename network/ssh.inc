mkdir -p /root/.ssh
echo '{{.DeskPublic}}' >/root/.ssh/authorized_keys
(umask 077; echo '{{.HostKey}}' >/etc/ssh/host_key.new; mv /etc/ssh/host_key.new /etc/ssh/host_key)
