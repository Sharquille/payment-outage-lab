# EVE-NG runs the lines starting with "ip " from outside the machine. It then runs
# this whole file inside, where there is no ip command, so ip() skips them.
ip() { :; }
ip addr add 10.70.1.10/24 dev eth0
ip link set eth0 up
ip route add default {{if .Small}}dev eth0{{else}}via 10.70.1.1{{end}}
echo '{{.Cert}}' >/lab/certs/gateway.pem
echo '{{.Key}}' >/lab/certs/gateway-key.pem
echo '{{.GatewayKeys}}' >/lab/certs/gateway.json
