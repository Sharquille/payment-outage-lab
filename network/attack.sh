# Runs on guest-wifi. The ping proves the machine is on the network, so a blocked
# connection means the router stopped it.
while sleep 10; do
	ping -c 1 -W 2 10.50.30.1 >/dev/null 2>&1 && echo "$(date -u +%T) store router: reachable" || echo "$(date -u +%T) store router: NO ANSWER"
	for target in "10.50.10.1 22" "10.50.10.10 8080" "10.70.1.10 8443" "10.70.2.10 5001"; do
		nc -z -w 2 $target 2>/dev/null && echo "$(date -u +%T) $target: CONNECTED" || echo "$(date -u +%T) $target: blocked"
	done
done
