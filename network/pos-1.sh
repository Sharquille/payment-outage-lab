# EVE-NG runs the lines starting with "ip " from outside the machine. It then runs
# this whole file inside, where there is no ip command, so ip() skips them.
ip() { :; }
ip addr add 10.50.10.10/24 dev eth0
ip link set eth0 up
ip route add default {{if .Small}}dev eth0{{else}}via 10.50.10.1{{end}}
echo '{{.CA}}' >/lab/certs/ca.pem
echo '{{.Checkout}}' >/lab/certs/STORE001.json
echo '{{.Cards}}' >/lab/certs/cards.json
