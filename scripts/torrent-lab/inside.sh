#!/usr/bin/env bash
# Runs inside the container: /binlab has xray, geosite.dat and btguard.test, /lab this folder.
# Two clients' networks: "tun" goes through Xray, as VLESS users do, "awg" is forwarded by
# the kernel from an interface named awg0, as AmneziaWG users are.
set -euo pipefail
trap 'kill $(jobs -p) 2>/dev/null || true' EXIT
cd /tmp
export XRAY_LOCATION_ASSET=/binlab
swarm() { local ns=$1; shift; ip netns exec "$ns" python3 /lab/swarm.py "$@"; }

echo 1 > /proc/sys/net/ipv4/ip_forward
for ns in tun awg wan; do ip netns add $ns; ip -n $ns link set lo up; done
ip link add t0 type veth peer name c0 netns tun
ip link add awg0 type veth peer name c0 netns awg
ip link add w0 type veth peer name w1 netns wan
ip addr add 10.66.0.1/24 dev t0; ip addr add 10.67.0.1/24 dev awg0; ip addr add 11.0.0.1/24 dev w0
for l in t0 awg0 w0; do ip link set $l up; done
ip -n tun addr add 10.66.0.2/24 dev c0; ip -n awg addr add 10.67.0.2/24 dev c0
for ns in tun awg; do ip -n $ns link set c0 up; done
ip -n awg route add default via 10.67.0.1
for i in 2 3 4; do ip -n wan addr add 11.0.0.$i/24 dev w1; done
ip -n wan link set w1 up
# As internal/awg does: without it the seeds could connect to the client themselves.
nft 'add table ip nat; add chain ip nat post { type nat hook postrouting priority 100; }; add rule ip nat post ip saddr 10.67.0.0/24 oifname "w0" masquerade'

head -c 20000000 /dev/urandom > t.bin
transmission-create -t http://11.0.0.2:8080/announce -o t.torrent t.bin > /dev/null
swarm wan tracker & swarm wan ss-server & swarm wan seed 11.0.0.2 42001 & swarm wan seed 11.0.0.4 42003 &
transmission() { # namespace, folder, extra settings
  printf '{"dht-enabled":false,"lpd-enabled":false,"utp-enabled":true,"port-forwarding-enabled":false,"download-dir":"%s","rpc-port":9091%s}' "$2" "$3" > "$2/settings.json"
  ip netns exec "$1" transmission-daemon -f -g "$2" > "$2/log" 2>&1 &
  for _ in {1..20}; do ip netns exec "$1" transmission-remote 9091 -a t.torrent -w "$4" > /dev/null 2>&1 && return; sleep 0.3; done
  echo "transmission did not start in $1"; return 1
}
mkdir seed; transmission wan /tmp/seed ',"bind-address-ipv4":"11.0.0.3","peer-port":42002' /tmp

id=11111111-1111-1111-1111-111111111111
server() { # routing rules
  cat <<J
{"log":{"loglevel":"warning"},"inbounds":[{"listen":"10.66.0.1","port":21001,"protocol":"vless","settings":{"clients":[{"id":"$id"}],"decryption":"none"},"sniffing":{"enabled":true,"destOverride":["http","tls","quic"]}}],"outbounds":[{"tag":"direct","protocol":"freedom"},{"tag":"block","protocol":"blackhole"}],"routing":{"domainStrategy":"IPIfNonMatch","rules":[$1]}}
J
}
server '' > off.json
server '{"type":"field","outboundTag":"block","protocol":["bittorrent"]},{"type":"field","outboundTag":"block","domain":["geosite:category-public-tracker"]}' > on.json
cat > client.json <<J
{"log":{"loglevel":"warning"},"inbounds":[{"protocol":"tun","port":0,"settings":{"name":"xtun","MTU":1500},"sniffing":{"enabled":true,"destOverride":["http","tls","quic"]}}],"outbounds":[{"protocol":"vless","settings":{"vnext":[{"address":"10.66.0.1","port":21001,"users":[{"id":"$id","encryption":"none"}]}]}}]}
J
ip netns exec tun /binlab/xray run -c client.json > client.log 2>&1 &
for _ in {1..30}; do ip -n tun link show xtun > /dev/null 2>&1 && break; sleep 0.2; done
ip -n tun addr add 172.19.0.1/30 dev xtun; ip -n tun link set xtun up; ip -n tun route add default dev xtun

# Every client in both networks at once; results are lines "<net> <client> <percent>".
download() { # seconds
  local t=$1 ns m pids=()
  for ns in tun awg; do
    for m in default encrypted encrypted-tcp; do
      { p=$(swarm $ns get $m "$t"); echo "$ns libtorrent-$m $p" >> results; } & pids+=($!)
    done
    { d=$(mktemp -d); p=0; ip netns exec $ns timeout "$t" aria2c -q --enable-dht=false --seed-time=0 -d "$d" t.torrent && p=100; echo "$ns aria2 $p" >> results; } & pids+=($!)
    { d=$(mktemp -d); transmission $ns "$d" '' "$d"; p=0
      for ((i = 0; i < t; i++)); do
        p=$(ip netns exec $ns transmission-remote 9091 -t1 -i | awk '/Percent Done/{print int($3)}')
        [[ $p == 100 ]] && break; sleep 1
      done
      # Its connections, for a failure: "I" among the flags is one the other side opened.
      ip netns exec $ns transmission-remote 9091 -t1 -ip > "peers-$ns" || true
      # Gone for good, or the next phase would be told about this one's download.
      ip netns exec $ns transmission-remote 9091 --exit > /dev/null
      while pgrep -f "transmission-daemon -f -g $d" > /dev/null; do sleep 0.2; done
      echo "$ns transmission $p" >> results; } & pids+=($!)
  done
  wait "${pids[@]}"
}
phase() { # name, seconds, condition on the percentage
  : > results; download "$2"; sort results
  [[ $(wc -l < results) == 10 ]] || { echo "FAIL $1: a client gave no result"; exit 1; }
  awk -v bad=0 "!($3){bad=1} END{exit bad}" results || { echo "FAIL $1: expected $3"; cat peers-*; exit 1; }
}

echo "== blocking off: every client downloads"
/binlab/xray run -c off.json > server-off.log 2>&1 & xray=$!; sleep 1
phase off 45 '$3 == 100'
kill $xray; wait $xray 2>/dev/null || true
echo "== blocking on: none does, and the Shadowsocks-like connections live on"
ip netns exec wan tc qdisc add dev w1 root tbf rate 40mbit burst 256k latency 100ms
/binlab/xray run -c on.json > server-on.log 2>&1 &
RP_BTGUARD_HOLD=50s /binlab/btguard.test -test.v -test.run '^TestHoldForLab$' > guard.log 2>&1 & guard=$!
sleep 1
swarm tun ss-client 40 > ss-tun & a=$!; swarm awg ss-client 40 > ss-awg & b=$!
phase on 42 '$3 < 50'
wait $a $b
for net in tun awg; do
  read -r ok failed < ss-$net; echo "$net shadowsocks-like: $ok ok, $failed failed"
  ((ok > 50 && failed == 0)) || { echo "FAIL: another protocol was hurt"; exit 1; }
done
nft list table inet rospanel_btpeers | grep -A3 'set peers4' || true
wait $guard || { cat guard.log; exit 1; }
grep -q -- '--- PASS: TestHoldForLab' guard.log || { cat guard.log; exit 1; }
if nft list tables | grep rospanel_bt; then echo "FAIL: tables left behind"; exit 1; fi
echo "PASS: torrent lab"
