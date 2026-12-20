#!/usr/bin/env bash
# Required before a dev or stable publication. Run from a clean candidate checkout.
set -euo pipefail
cd "$(dirname "$0")/.."
: "${BASELINE_IMAGE:?Set BASELINE_IMAGE to the previous stable RosPanel image}"
mkdir -p .agent-work
work=$(mktemp -d "$PWD/.agent-work/preflight.XXXXXXXX")
trap 'rm -rf -- "$work"' EXIT
npm --prefix web ci --no-audit
npm --prefix web run typecheck
npm --prefix web run lint
npm --prefix web run build
go test ./...
bash scripts/integration-lab.sh
for arch in arm64 amd64; do
  bin="$work/rospanel-linux-$arch"
  CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go build -trimpath -ldflags "-s -w" -o "$bin" ./cmd/rospanel
  FORCE_BUILD=0 DOCKER_DEFAULT_PLATFORM="linux/$arch" CANDIDATE_BIN="$bin" \
    bash scripts/release-lab.sh
done
echo "PASS: release preflight (integration, linux/arm64, linux/amd64)"
