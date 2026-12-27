mkdir -p /home/desk/.ssh /etc/good
cp /root/.ssh/authorized_keys /home/desk/.ssh/
cp /etc/nftables.conf /etc/frr/frr.conf /etc/good/
nft -f /etc/nftables.conf
/usr/sbin/sshd
until vtysh -c 'show bfd peers' >/dev/null 2>&1; do sleep 1; done
vtysh -f /etc/frr/frr.conf
