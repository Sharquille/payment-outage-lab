# Runs on guest-wifi. The ping proves the machine is on the network, so a blocked
# connection means the router stopped it. It tries every 10 seconds, but only says
# what has changed, and everything once an hour. Nobody empties this log.
last=""
while sleep 10; do
	now=$(
		ping -c 1 -W 2 10.50.30.1 >/dev/null 2>&1 && echo "store router: reachable" || echo "store router: NO ANSWER"
		for target in "10.50.10.1 22" "10.50.10.10 8080" "10.70.1.10 8443" "10.70.2.10 5001"; do
			nc -z -w 2 $target 2>/dev/null && echo "$target: CONNECTED" || echo "$target: blocked"
		done
	)
	hour=$(date -u +%H)
	[ "$now $hour" != "$last" ] || continue
	last="$now $hour"
	echo "$now" | sed "s/^/$(date -u +%T) /"
done
