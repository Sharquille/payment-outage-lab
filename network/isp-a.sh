# EVE-NG runs the lines starting with "ip " from outside the machine. It then runs
# this whole file inside, where there is no ip command, so ip() skips them.
ip() { :; }
ip addr add 203.0.113.2/30 dev eth0
ip addr add 203.0.113.5/30 dev eth1
ip link set eth0 up
ip link set eth1 up
cat >/etc/frr/frr.conf <<'CONF'
hostname isp-a
router bgp 65101
 bgp router-id 203.0.113.2
 no bgp ebgp-requires-policy
 timers bgp 3 9
 neighbor 203.0.113.1 remote-as 65010
 neighbor 203.0.113.1 bfd
 neighbor 203.0.113.6 remote-as 65020
 neighbor 203.0.113.6 bfd
CONF
until vtysh -c 'show bfd peers' >/dev/null 2>&1; do sleep 1; done
vtysh -f /etc/frr/frr.conf
