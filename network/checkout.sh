# EVE-NG runs the lines starting with "ip " from outside the machine. It then runs
# this whole file inside, where ip() skips them.
ip() { :; }
ip addr add 10.50.10.10/24 dev eth0
ip addr add 10.99.0.10/24 dev eth1
ip link set eth0 up
ip link set eth1 up
ip route add default via 10.50.10.1
echo "ListenAddress 10.99.0.10" >/etc/ssh/listen.conf
{{template "ssh.inc" .}}