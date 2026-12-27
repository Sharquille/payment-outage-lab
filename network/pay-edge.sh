# The payment company's router and firewall when the lab runs in Docker: Linux,
# with FRR for the routes and nftables for the rules. pay-edge.cfg is the same
# router from Cisco.
ip() { :; }
ip addr add 203.0.113.6/30 dev eth0
ip addr add 198.51.100.6/30 dev eth1
ip addr add 10.70.1.1/24 dev eth2
ip addr add 10.70.2.1/24 dev eth3
ip addr add 10.99.0.3/24 dev eth4
ip link set eth0 up
ip link set eth1 up
ip link set eth2 up
ip link set eth3 up
ip link set eth4 up
echo "ListenAddress 10.99.0.3" >/etc/ssh/listen.conf
{{template "ssh.inc" .}}cat >/etc/nftables.conf <<'CONF'
# The payment company's firewall. After a change: nft -f /etc/nftables.conf
# It remembers each connection, so only the answers to an allowed one may come
# back. "counter" counts what a rule matched.
flush ruleset
table ip lab {
	chain FORWARD {
		type filter hook forward priority filter; policy drop;
		ct direction reply ct state established accept
		ct state related accept
		iifname { "eth0", "eth1" } oifname "eth2" jump CHECKOUT-TO-GATEWAY
		iifname "eth2" oifname "eth3" jump GATEWAY-TO-BANK
		counter drop
	}
	# Many shops use this company over the internet. Certificates tell them apart.
	chain CHECKOUT-TO-GATEWAY {
		ip daddr 10.70.1.10 tcp dport 8443 counter accept
		ip daddr 10.70.1.20 tcp dport 8444-8445 counter accept
	}
	# The bank, the switch and Harbour Bank share the card network.
	chain GATEWAY-TO-BANK {
		ip saddr 10.70.1.10 ip daddr 10.70.2.0/24 tcp dport 5001-5010 counter accept
	}
	chain TO-ROUTER {
		type filter hook input priority filter; policy drop;
		iifname "lo" accept
		iifname "eth4" ip saddr 10.99.0.1 tcp dport 22 accept
		iifname { "eth0", "eth1" } ip saddr . ip daddr { 203.0.113.5 . 203.0.113.6, 198.51.100.5 . 198.51.100.6 } jump ROUTES
		counter drop
	}
	# The router itself only talks to the providers about routes. It may also tell
	# a sender that its packet is too big, or that packet is lost in silence.
	chain FROM-ROUTER {
		type filter hook output priority filter; policy accept;
		oifname { "eth0", "eth1" } jump TO-PROVIDER
	}
	chain TO-PROVIDER {
		ip saddr . ip daddr { 203.0.113.6 . 203.0.113.5, 198.51.100.6 . 198.51.100.5 } jump ROUTES
		icmp code frag-needed counter accept
		counter drop
	}
	chain ROUTES {
		tcp dport 179 counter accept
		tcp sport 179 counter accept
		udp dport 3784 counter accept
	}
}
CONF
cat >/etc/frr/frr.conf <<'CONF'
hostname pay-edge
bfd
 profile lab
  transmit-interval 500
  receive-interval 500
 exit
exit
ip prefix-list OURS seq 5 permit 10.70.1.0/24
route-map PREFER permit 10
 set local-preference 200
exit
router bgp 65020
 bgp router-id 10.70.1.1
 bgp log-neighbor-changes
 no bgp ebgp-requires-policy
 timers bgp 3 9
 neighbor 203.0.113.5 remote-as 65101
 neighbor 203.0.113.5 description Provider A
 neighbor 203.0.113.5 bfd profile lab
 neighbor 198.51.100.5 remote-as 65102
 neighbor 198.51.100.5 description Provider B
 neighbor 198.51.100.5 bfd profile lab
 address-family ipv4 unicast
  network 10.70.1.0/24
  neighbor 203.0.113.5 route-map PREFER in
  neighbor 203.0.113.5 prefix-list OURS out
  neighbor 198.51.100.5 prefix-list OURS out
 exit-address-family
exit
CONF
{{template "router.inc"}}
