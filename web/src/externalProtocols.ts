// Canonical protocol names from ExtServer.RelayVias. URI aliases only apply at import.
const relayProtocols = new Set(["vless", "vmess", "trojan", "ss", "hysteria2", "wireguard"]);

export function canRelay(protocol: string) {
  return relayProtocols.has(protocol);
}

const labels = new Map([
  ["vless", "VLESS"],
  ["vmess", "VMess"],
  ["trojan", "Trojan"],
  ["ss", "Shadowsocks"],
  ["hysteria2", "Hysteria 2"],
  ["wireguard", "WireGuard"],
  ["mieru", "Mieru"],
  ["anytls", "AnyTLS"],
  ["snell", "Snell"],
  ["naive", "NaiveProxy"],
  ["trusttunnel", "TrustTunnel"],
  ["mtproto", "MTProto"],
  ["amneziawg", "AmneziaWG"],
]);

export function externalLabel(protocol: string) {
  return labels.get(protocol) ?? protocol;
}

const directLink = /^(?:(?:mierus?|anytls|snell|naive\+(?:https|quic)|http2|tt|amneziawg):\/\/\S|tg:\/\/(?:webproxy|proxy)\?\S)/i;

export function isTelegramProxy(line: string) {
  return /^https:\/\/t\.me\/(?:webproxy|proxy)\?/i.test(line);
}

function isShareLink(line: string) {
  if (isTelegramProxy(line)) return /\?\S+$/.test(line);
  const scheme = /^(\w+):\/\/\S/.exec(line)?.[1]?.toLowerCase();
  return directLink.test(line) || (!!scheme && (canRelay(scheme) || ["wg", "hysteria", "hy2"].includes(scheme)));
}

function decodeList(value: string) {
  try {
    return atob(value.replace(/-/g, "+").replace(/_/g, "/"));
  } catch {
    return "";
  }
}

// Inspect the format only. The server validates credentials and receives the original input.
export function validExternalSource(source: string) {
  const value = source.trim();
  if (!isTelegramProxy(value) && /^(?:https?:\/\/|happ:\/\/crypt[2-5]?\/)\S+$/i.test(value)) return true;
  const body = value.includes("://") || value.includes("[") ? value : decodeList(value);
  const config = /^\s*\[Interface\]\s*$/im.test(body) && /^\s*\[Peer\]\s*$/im.test(body);
  let found = false;
  for (const raw of body.split("\n")) {
    const line = raw.trim();
    if (!line || line.startsWith("#")) continue;
    if (isShareLink(line)) found = true;
    else if (!config || line.includes("://")) return false;
  }
  return found || config;
}

export function containsDirectLink(value: string) {
  const body = value.includes("://") ? value : decodeList(value);
  return body.split("\n").some((raw) => {
    const line = raw.trim();
    if (directLink.test(line) || isTelegramProxy(line)) return true;
    // Both Throne and Shadowrocket reuse the plain WireGuard scheme for AWG.
    return /^wg:\/\//i.test(line) && /[?&](?:enable_amnezia=true|obfs=amneziawg)(?:[&#]|$)/i.test(line);
  });
}
