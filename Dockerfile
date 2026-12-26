# Each machine in the lab has its own target:
#   docker build --target bank -t payment-lab-bank:0.4.0 .
FROM golang:1.27.5-trixie@sha256:9e90ede802d84ae4c908cea5ebd9751386bd5c925d94e51c45b38844341e4e50 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/ ./cmd/bank ./cmd/gateway ./cmd/pos && mkdir /data

FROM gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5 AS base
WORKDIR /lab/certs
WORKDIR /lab

FROM base AS bank
COPY --from=build /out/bank /app
ENTRYPOINT ["/app"]

FROM base AS gateway
COPY --from=build /out/gateway /app
ENTRYPOINT ["/app"]
CMD ["-bank", "10.70.2.10:5001"]

FROM base AS pos
COPY --from=build /out/pos /app
# Saved sales go here. The program doesn't run as root, so it must own the folder.
COPY --from=build --chown=nonroot:nonroot /data /lab/data
ENTRYPOINT ["/app"]
CMD ["shop", "-gateway", "https://10.70.1.10:8443", "-amount", "1.00", "-card", "approve,bankpin"]

# An internet provider: FRR with only BGP and BFD switched on.
FROM quay.io/frrouting/frr:10.7.1@sha256:e995beaa50fdc9edb35eadcfefa29b7f062cc06f2b812613789b68fa541554d2 AS isp
RUN sed -i 's/^\(bgpd\|bfdd\)=no/\1=yes/' /etc/frr/daemons && touch /etc/frr/vtysh.conf

# A laptop on the guest Wi-Fi that keeps trying to reach the payment machines.
# EVE-NG only starts programs given by their full path.
FROM alpine:3.25.1@sha256:deacde40308b959536d03736c06b3d40e090189155a25fe244ec5c606cf9dc2e AS guest
COPY network/attack.sh /attack.sh
USER nobody
CMD ["/bin/sh", "/attack.sh"]
