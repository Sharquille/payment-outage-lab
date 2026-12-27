#!/bin/sh
# What desk gets when it signs in on a Linux router: the router's own command
# line, as on a Cisco router. The rules are set as root.
[ "${1:-}" != -c ] || exec vtysh -c "$2"
exec vtysh
