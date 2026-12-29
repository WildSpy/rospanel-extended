#!/usr/bin/env bash
# Real torrent clients (libtorrent, Transmission, aria2) against the BitTorrent block:
# they must download a file made here with it off, and must not with it on, while another
# protocol that looks random goes on. The network is closed; about two minutes.
# Usage: run.sh DIR, a folder with the linux/arm64 xray and its geosite.dat
# (scripts/integration-lab.sh calls it). Needs Docker and Go.
set -euo pipefail
bin=$(cd "$1" && pwd)
cd "$(dirname "$0")/../.."
GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go test -c -o "$bin/btguard.test" ./internal/btguard
chmod 755 "$bin/btguard.test"
image=rospanel-torrent-lab:arm64
docker build --platform linux/arm64 -t "$image" - <<'DOCKER'
FROM debian:stable-slim
RUN apt-get update && apt-get install -y --no-install-recommends aria2 iproute2 nftables procps python3-libtorrent transmission-cli transmission-daemon && rm -rf /var/lib/apt/lists/*
DOCKER
# Privileged: it makes network namespaces and loads nftables rules, all inside itself.
docker run --rm --platform linux/arm64 --privileged --network none --tmpfs /tmp:rw \
  -v "$bin:/binlab:ro" -v "$PWD/scripts/torrent-lab:/lab:ro" "$image" bash /lab/inside.sh
