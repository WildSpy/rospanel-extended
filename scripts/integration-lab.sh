#!/usr/bin/env bash
# Run the environment-dependent tests on Linux/arm64 (Docker with TUN).
# Requires Go from go.mod, Docker, curl, tar, unzip, gzip, shasum and a built web/dist.
# Optional RP_FIREHOL_FILE: use a previously downloaded FireHOL snapshot.
set -euo pipefail
cd "$(dirname "$0")/.."
mkdir -p .agent-work
work=$(mktemp -d "$PWD/.agent-work/integration.XXXXXXXX")
trap 'rm -rf -- "$work"' EXIT
image=rospanel-integration:arm64
docker build --platform linux/arm64 -t "$image" - <<'DOCKER'
FROM golang:1.27
RUN apt-get update && apt-get install -y --no-install-recommends libnss3-tools iproute2 iptables openssl
DOCKER
fetch() {
  curl -fsSL --retry 2 --max-time 120 "$1" -o "$work/$2"
  (cd "$work" && echo "$3  $2" | shasum -a 256 -c -)
}
fetch https://github.com/XTLS/Xray-core/releases/download/v26.11.9/Xray-linux-arm64-v8a.zip x.zip 64ed6858982a7f5eb85d88b811089063bd4f17561f4c8f44e0f1dc8e6f6430be
fetch https://github.com/MetaCubeX/mihomo/releases/download/v1.19.35/mihomo-linux-arm64-v1.19.35.gz mihomo.gz c905e5b269be631c0b0335ea23e26693d168f01ffc6bedcd818f6e7fa86fcf94
fetch https://github.com/klzgrad/naiveproxy/releases/download/v154.0.8037.49-5/naiveproxy-v154.0.8037.49-5-linux-arm64.tar.xz naive.tar.xz 8f4d917fa39a5d8cf1c17fc12ffd99ba84c015b62b43461d09cc074ca4114d8d
unzip -oq "$work/x.zip" xray geoip.dat geosite.dat -d "$work"
tar -xf "$work/naive.tar.xz" -C "$work" --strip-components=1 naiveproxy-v154.0.8037.49-5-linux-arm64/naive
gzip -dc "$work/mihomo.gz" > "$work/mihomo"
if [[ -n ${RP_FIREHOL_FILE:-} ]]; then
  cp "$RP_FIREHOL_FILE" "$work/feed"
else
  curl -fsSL --retry 2 --max-time 60 https://raw.githubusercontent.com/firehol/blocklist-ipsets/master/firehol_level1.netset -o "$work/feed"
fi
for pkg in abuse sub xray naive core; do
  GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go test -c -o "$work/$pkg.test" "./internal/$pkg"
done
chmod 755 "$work" "$work"/{naive,mihomo,xray,*.test}
chmod 644 "$work/feed"
run=(docker run --rm --platform linux/arm64 --network none --read-only --tmpfs /tmp:rw,nosuid,nodev --cap-drop ALL -v "$work:/binlab:ro")
# Missing fixtures must not turn a skipped test into a successful lab.
check() {
  local name=$1
  shift
  "$@" 2>&1 | tee "$work/output"
  grep -q "^--- PASS: $name " "$work/output"
}
check TestRealFireholFeed "${run[@]}" --user 65534:65534 "$image" sh -ec 'cp /binlab/feed /tmp/firehol_level1.netset; /binlab/abuse.test -test.v -test.run "^TestRealFireholFeed$"'
check TestClashAWGAgainstRealMihomo "${run[@]}" --cap-add NET_ADMIN --device /dev/net/tun -e RP_MIHOMO_BIN=/binlab/mihomo "$image" /binlab/sub.test -test.v -test.run '^TestClashAWGAgainstRealMihomo$'
check TestCDNPresetsCarryTraffic "${run[@]}" --user 65534:65534 -e RP_XRAY_BIN=/binlab/xray -e RP_MIHOMO_BIN=/binlab/mihomo "$image" /binlab/core.test -test.v -test.run '^TestCDNPresetsCarryTraffic$' -test.timeout 100s
# The test target must be outside reserved ranges. Only loopback exists.
check TestMultiHopAgainstRealXray "${run[@]}" --cap-add NET_ADMIN -e RP_XRAY_BIN=/binlab/xray -e RP_MULTI_HOP_TEST_IP=11.0.0.10 "$image" sh -ec 'ip addr add 11.0.0.10/32 dev lo; /binlab/xray.test -test.v -test.run "^Test(MultiHop|ReverseMultiHop|MultiHopEntryRouting)AgainstRealXray$" -test.timeout 150s'
grep -q '^--- PASS: TestReverseMultiHopAgainstRealXray ' "$work/output"
grep -q '^--- PASS: TestMultiHopEntryRoutingAgainstRealXray ' "$work/output"
# Ephemeral trust for the Go test harness, Chromium NSS and the Xray client.
check TestAgainstRealXrayAndNaive "${run[@]}" --user 65534:65534 -i "$image" sh -s <<'INSIDE'
set -eu
export HOME=/tmp/lab RP_NAIVE_E2E_DIR=/tmp/lab SSL_CERT_FILE=/tmp/lab/ca.pem
export RP_NAIVE_E2E_CA=$SSL_CERT_FILE
umask 077
mkdir -p "$HOME/.pki/nssdb"
cd "$HOME"
ln -s /binlab/xray xray
ln -s /binlab/naive naive
openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes -days 1 -subj /CN=RosPanel-Test -addext basicConstraints=critical,CA:TRUE -keyout ca.key -out ca.pem
openssl req -new -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes -subj /CN=naive.test -keyout key.pem -out leaf.csr
printf 'subjectAltName=DNS:naive.test\nextendedKeyUsage=serverAuth\nbasicConstraints=CA:FALSE\n' > extensions
openssl x509 -req -in leaf.csr -CA ca.pem -CAkey ca.key -CAcreateserial -days 1 -extfile extensions -out cert.pem
certutil -N --empty-password -d sql:"$HOME/.pki/nssdb"
certutil -A -d sql:"$HOME/.pki/nssdb" -n lab -t C,, -i ca.pem
for mode in '' 1; do
 RP_NAIVE_E2E_VLESS_OFF="$mode" /binlab/naive.test -test.v -test.run '^TestAgainstRealXrayAndNaive$' -test.timeout 100s
done
INSIDE
[[ $(grep -c '^--- PASS: TestAgainstRealXrayAndNaive ' "$work/output") == 2 ]]
bash scripts/torrent-lab/run.sh "$work" 2>&1 | tee "$work/output"
grep -q '^PASS: torrent lab$' "$work/output"
echo "PASS: seven integration tests, including both NaiveProxy modes, and the torrent lab"
