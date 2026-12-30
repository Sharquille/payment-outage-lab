# Each machine in the lab has its own target:
#   docker build --target bank -t payment-lab-bank:0.6.6 .
# The desk target also runs the whole lab by itself, without EVE-NG, and
# scripts/docker.sh runs every machine.
FROM golang:1.27.5-trixie@sha256:9e90ede802d84ae4c908cea5ebd9751386bd5c925d94e51c45b38844341e4e50 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/ ./cmd/...
# scripts/clean.sh finds older builds by this mark, when they have lost their name.
LABEL made-by=payment-outage-lab

# A real server would do without a shell and a packet recorder. Here people have
# to be able to look around, so every machine has them.
FROM alpine:3.25.1@sha256:deacde40308b959536d03736c06b3d40e090189155a25fe244ec5c606cf9dc2e AS machine
# This nc says what went wrong. The one that comes with Alpine keeps quiet.
RUN apk add --no-cache netcat-openbsd openssh-server su-exec tcpdump && adduser -D -H -u 10001 lab && mkdir /lab && : >/etc/motd
COPY network/profile.sh /etc/profile.d/name.sh
COPY network/sshd_config /etc/ssh/sshd_config
COPY network/machine.sh /machine.sh
# EVE-NG only starts programs given by their full path.
CMD ["/bin/sh", "/machine.sh"]
LABEL made-by=payment-outage-lab

FROM machine AS bank
COPY --from=build /out/bank /app

FROM machine AS gateway
COPY --from=build /out/gateway /app

FROM machine AS pos
COPY --from=build /out/pos /app

FROM machine AS switch
COPY --from=build /out/switch /app

FROM machine AS settings
COPY --from=build /out/settings-server /app

# A laptop on the guest Wi-Fi that keeps trying to reach the payment machines.
FROM machine AS guest
COPY network/attack.sh /attack.sh

# An internet provider: FRR with only BGP and BFD switched on.
FROM quay.io/frrouting/frr:10.7.1@sha256:e995beaa50fdc9edb35eadcfefa29b7f062cc06f2b812613789b68fa541554d2 AS isp
RUN apk add --no-cache openssh-server tcpdump && \
	sed -i 's/^\(bgpd\|bfdd\)=no/\1=yes/' /etc/frr/daemons && touch /etc/frr/vtysh.conf && : >/etc/motd
COPY network/profile.sh /etc/profile.d/name.sh
COPY network/sshd_config /etc/ssh/sshd_config
LABEL made-by=payment-outage-lab

# The two routers of scripts/docker.sh, for a lab without Cisco's software.
FROM isp AS router
COPY network/router-login.sh /usr/local/bin/router-login
RUN apk add --no-cache nano nftables && chmod 755 /usr/local/bin/router-login && \
	adduser -D -s /usr/local/bin/router-login -G frrvty desk && echo 'desk:*' | chpasswd -e

# The support desk: the drills page, Firefox, Wireshark and a terminal.
FROM alpine:3.25.1@sha256:deacde40308b959536d03736c06b3d40e090189155a25fe244ec5c606cf9dc2e AS desk
RUN apk add --no-cache firefox-esr font-dejavu jq jwm libcap-setcap lsof lxterminal mousepad nano \
	openssh-client-default openssl su-exec tcpdump tigervnc tshark wireshark xrdp && \
	setcap cap_net_raw+ep /usr/bin/tcpdump && adduser -D -u 10001 desk
COPY desk/policies.json /etc/firefox/policies/policies.json
COPY desk/jwmrc /etc/system.jwmrc
COPY desk/xrdp.ini /etc/xrdp/xrdp.ini
COPY desk/ssh_config /etc/ssh/ssh_config.d/lab.conf
COPY desk/profile.sh /etc/profile.d/lab.sh
COPY network/profile.sh /etc/profile.d/name.sh
COPY desk/desk.sh /desk.sh
WORKDIR /lab
COPY scripts/trace.sh scripts/wireshark.sh scripts/
COPY packets/card-messages.lua packets/
COPY network/ /network/
COPY --from=build /out/ bin/
CMD ["/bin/sh", "/desk.sh"]
LABEL made-by=payment-outage-lab
