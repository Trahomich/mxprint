# syntax=docker/dockerfile:1
# Two images for a Linux machine with Bluetooth: "printd" (mxprintd with mxprint) and "keep"
# (mxkeep). Both reach the host's Bluetooth (BlueZ) through D-Bus: mount the system bus socket,
# see docker-compose.yml. They cannot work in Docker Desktop on macOS or Windows, which does not
# pass Bluetooth into containers.

FROM --platform=$BUILDPLATFORM golang:1.27 AS build
WORKDIR /src
COPY cli/go.mod cli/go.sum cli/
COPY server/go.mod server/go.sum server/
RUN cd cli && go mod download && cd ../server && go mod download
COPY cli ./cli
COPY server ./server
ARG TARGETOS TARGETARCH
ARG VERSION=v0.1.0+feed
ENV CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH
RUN cd cli && go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/mxprint . \
 && cd ../server && go build -trimpath -ldflags "-s -w" -o /out/ ./cmd/mxkeep ./cmd/mxprintd

FROM alpine:3.20 AS base
RUN apk add --no-cache ca-certificates && mkdir -p /data
WORKDIR /data

# The print service, listening on 8080. mxprint inside needs BlueZ too, so this runs as root:
# BlueZ only talks to root and to the "bluetooth" group.
FROM base AS printd
COPY --from=build /out/mxprint /out/mxprintd /usr/local/bin/
EXPOSE 8080
ENTRYPOINT ["mxprintd"]

# The keep-awake pinger.
FROM base AS keep
COPY --from=build /out/mxkeep /usr/local/bin/
ENTRYPOINT ["mxkeep"]
