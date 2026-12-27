# EVE-NG runs the lines starting with "ip " from outside the machine. It then runs
# this whole file inside, where ip() skips them.
ip() { :; }
ip addr add 198.51.100.2/30 dev eth0
ip addr add 198.51.100.5/30 dev eth1
ip addr add 10.99.0.22/24 dev eth2
ip link set eth0 up
ip link set eth1 up
ip link set eth2 up
echo "ListenAddress 10.99.0.22" >/etc/ssh/listen.conf
{{template "ssh.inc" .}}/usr/sbin/sshd
cat >/etc/frr/frr.conf <<'CONF'
hostname provider-b
router bgp 65102
 bgp router-id 198.51.100.2
 no bgp ebgp-requires-policy
 timers bgp 3 9
 neighbor 198.51.100.1 remote-as 65010
 neighbor 198.51.100.1 bfd
 neighbor 198.51.100.6 remote-as 65020
 neighbor 198.51.100.6 bfd
CONF
tries=0
until vtysh -c 'show bfd peers' >/dev/null 2>&1; do
	tries=$((tries + 1))
	[ $tries -lt 120 ] || { echo "FRR didn't start"; exit 1; }
	sleep 1
done
vtysh -f /etc/frr/frr.conf
