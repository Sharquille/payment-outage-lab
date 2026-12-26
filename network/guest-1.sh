# EVE-NG runs the lines starting with "ip " from outside the machine. It then runs
# this whole file inside, where there is no ip command, so ip() skips them.
ip() { :; }
ip addr add 10.50.30.10/24 dev eth0
ip link set eth0 up
ip route add default via 10.50.30.1
