# The shop's router when the lab runs in Docker: Linux, with FRR for the routes
# and nftables for the rules. store-edge.cfg is the same router from Cisco.
ip() { :; }
ip addr add 10.50.10.1/24 dev eth0
ip addr add 10.50.30.1/24 dev eth1
ip addr add 203.0.113.1/30 dev eth2
ip addr add 198.51.100.1/30 dev eth3
ip addr add 10.99.0.2/24 dev eth4
ip link set eth0 up
ip link set eth1 up
ip link set eth2 up
ip link set eth3 up
ip link set eth4 up
echo "ListenAddress 10.99.0.2" >/etc/ssh/listen.conf
{{template "ssh.inc" .}}cat >/etc/nftables.conf <<'CONF'
# The rules of the shop's router. After a change: nft -f /etc/nftables.conf
# "counter" counts what a rule matched, and what no rule accepts is thrown away.
flush ruleset
table ip lab {
	chain ARRIVING {
		type filter hook prerouting priority filter; policy drop;
		iifname vmap { "lo" : accept, "eth0" : jump FROM-CHECKOUT, "eth1" : jump FROM-GUEST, "eth2" : jump FROM-INTERNET, "eth3" : jump FROM-INTERNET, "eth4" : jump FROM-DESK }
	}
	chain FROM-CHECKOUT {
		ip saddr 10.50.10.10 ip daddr 10.70.1.10 tcp dport 8443 counter accept
		ip saddr 10.50.10.10 ip daddr 10.70.1.20 tcp dport 8444-8445 counter accept
		counter drop
	}
	# The ping shows the guest is connected; everything else is refused.
	chain FROM-GUEST {
		ip daddr 10.50.30.1 icmp type echo-request counter accept
		counter drop
	}
	chain FROM-INTERNET {
		ip saddr 10.70.1.10 ip daddr 10.50.10.10 tcp sport 8443 tcp flags & (ack | rst) != 0 counter accept
		ip saddr 10.70.1.20 ip daddr 10.50.10.10 tcp sport 8444-8445 tcp flags & (ack | rst) != 0 counter accept
		ip saddr . ip daddr { 203.0.113.2 . 203.0.113.1, 198.51.100.2 . 198.51.100.1 } jump FROM-PROVIDER
		counter drop
	}
	chain FROM-PROVIDER {
		icmp type echo-reply counter accept
		tcp dport 179 counter accept
		tcp sport 179 counter accept
		udp dport 3784 counter accept
	}
	chain FROM-DESK {
		ip saddr 10.99.0.1 ip daddr 10.99.0.2 tcp dport 22 accept
		drop
	}
}
CONF
cat >/etc/frr/frr.conf <<'CONF'
hostname store-edge
bfd
 profile lab
  transmit-interval 500
  receive-interval 500
 exit
exit
ip prefix-list OURS seq 5 permit 10.50.10.0/24
route-map PREFER permit 10
 set local-preference 200
exit
router bgp 65010
 bgp router-id 10.50.10.1
 bgp log-neighbor-changes
 no bgp ebgp-requires-policy
 timers bgp 3 9
 neighbor 203.0.113.2 remote-as 65101
 neighbor 203.0.113.2 description Provider A
 neighbor 203.0.113.2 bfd profile lab
 neighbor 198.51.100.2 remote-as 65102
 neighbor 198.51.100.2 description Provider B
 neighbor 198.51.100.2 bfd profile lab
 address-family ipv4 unicast
  network 10.50.10.0/24
  neighbor 203.0.113.2 route-map PREFER in
  neighbor 203.0.113.2 prefix-list OURS out
  neighbor 198.51.100.2 prefix-list OURS out
 exit-address-family
exit
CONF
{{template "router.inc"}}
