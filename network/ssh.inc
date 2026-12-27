# EVE-NG ends /etc/profile with a line for bash. In sh it is only an error.
sed -i 's/^trap res DEBUG/[ -z "$BASH_VERSION" ] || &/' /etc/profile
mkdir -p /root/.ssh
echo '{{.DeskPublic}}' >/root/.ssh/authorized_keys
(umask 077; echo '{{.HostKey}}' >/etc/ssh/host_key.new; mv /etc/ssh/host_key.new /etc/ssh/host_key)
