# EVE-NG runs the lines starting with "ip " from outside the machine. It then runs
# this whole file inside, where ip() skips them.
ip() { :; }
ip addr add 10.99.0.1/24 dev eth0
ip link set eth0 up
{{if .DeskKey}}mkdir -p /home/desk/.ssh
(umask 077; echo '{{.DeskKey}}' >/home/desk/.ssh/lab)
echo '* {{.HostPublic}}' >/home/desk/.ssh/known_hosts
chown -R desk /home/desk/.ssh
cat >>/etc/hosts <<'HOSTS'
10.99.0.2 store-edge
10.99.0.3 pay-edge
10.99.0.10 checkout
10.99.0.11 payment-processor
10.99.0.12 settings-server
10.99.0.13 bank
10.99.0.14 harbour-bank
10.99.0.15 switch
10.99.0.21 provider-a
10.99.0.22 provider-b
10.99.0.30 guest-wifi
HOSTS
{{end}}touch /run/desk-ready
