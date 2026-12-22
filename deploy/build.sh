#!/bin/sh
# Build the Linux binaries in deploy/bin and, given a host, copy this folder to ~/mxprint there.
# Usage: deploy/build.sh [user@host]      GOOS and GOARCH default to linux and amd64.
set -e
cd "$(dirname "$0")/.."
export GOOS=${GOOS:-linux} GOARCH=${GOARCH:-amd64} CGO_ENABLED=0

mkdir -p deploy/bin
go -C cli build -trimpath -ldflags "-s -w -X main.version=v0.1.0+feed" -o ../deploy/bin/mxprint .
go -C server build -trimpath -ldflags "-s -w" -o ../deploy/bin/ ./cmd/mxkeep ./cmd/mxprintd
ls -la deploy/bin
[ $# -ge 1 ] || exit 0

host=$1
ssh "$host" 'mkdir -p ~/mxprint'
# COPYFILE_DISABLE keeps macOS tar from adding "._" files.
COPYFILE_DISABLE=1 tar -cf - -C deploy bin Dockerfile bluez.Dockerfile bluez-entrypoint.sh docker-compose.yml .env.example build.sh |
	ssh "$host" 'tar -xf - -C ~/mxprint'
echo "copied to ~/mxprint on $host. There: cp -n .env.example .env, set MXPRINTD_TOKEN, docker compose up -d --build"
