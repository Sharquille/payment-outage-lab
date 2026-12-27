# EVE-NG runs the lines starting with "ip " from outside the machine. It then runs
# this whole file inside, where ip() skips them.
ip() { :; }
ip addr add 10.50.30.10/24 dev eth0
ip addr add 10.99.0.30 peer 10.99.0.1/32 dev eth1
ip link set eth0 up
ip link set eth1 up
ip route add default via 10.50.30.1
echo "ListenAddress 10.99.0.30" >/etc/ssh/listen.conf
{{template "ssh.inc" .}}