package extsub

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Shu1t3/rospanel-shu1t3/internal/awg"
	"github.com/Shu1t3/rospanel-shu1t3/internal/model"
	pb "github.com/enfein/mieru/v3/pkg/appctl/appctlpb"
	"google.golang.org/protobuf/proto"
)

func extendedProtocol(s string) string {
	switch s {
	case "mierus", "mieru":
		return "mieru"
	case "anytls", "snell", "amneziawg":
		return s
	case "naive+https", "naive+quic", "http2":
		return "naive"
	case "tt":
		return "trusttunnel"
	case "tg":
		return "mtproto"
	case "wg":
		return "amneziawg"
	}
	return ""
}

type extendedLink struct {
	Endpoint
	user, pass string
	q          url.Values
}

// ExtendedCredentials returns decoded userinfo and client options. Single secrets
// (including the AWG private key) occupy password. Never log these values.
func ExtendedCredentials(e Endpoint) (username, password string, options url.Values, ok bool) {
	x, ok := readExtended(e.Link)
	if !ok || x.Protocol != e.Protocol {
		return "", "", nil, false
	}
	return x.user, x.pass, x.q, true
}

func parseExtended(raw string) (Endpoint, bool) {
	x, ok := readExtended(raw)
	if !ok {
		return Endpoint{}, false
	}
	return x.Endpoint, true
}

func cleanField(s string) bool {
	return utf8.ValidString(s) && strings.IndexFunc(s, unicode.IsControl) < 0
}

func readExtended(raw string) (extendedLink, bool) {
	scheme, body, _ := strings.Cut(raw, "://")
	scheme = strings.ToLower(scheme)
	var x extendedLink
	x.Protocol = extendedProtocol(scheme)
	if x.Protocol == "" || !cleanField(raw) {
		return x, false
	}
	x.Link = raw
	body, label, _ := strings.Cut(body, "#")
	name, err := url.PathUnescape(label)
	if err != nil {
		return x, false
	}
	x.Name = name
	authority, query, _ := strings.Cut(body, "?")
	x.q = url.Values{}
	if scheme == "tt" && authority == "" {
		if !x.trustBinary(query, nil) {
			return x, false
		}
	} else {
		// Shadowrocket leaves Snell plugin separators literal. Throne leaves
		// standard base64 keys intact, including their plus signs.
		if scheme == "snell" {
			query = strings.ReplaceAll(query, ";", "%3B")
		}
		if scheme == "wg" {
			query = strings.ReplaceAll(query, "+", "%2B")
		}
		x.q, err = url.ParseQuery(query)
		if err != nil {
			return x, false
		}
		for k, vs := range x.q {
			if !cleanField(k) || len(vs) != 1 || !cleanField(vs[0]) {
				return x, false
			}
		}
		if !x.authority(scheme, authority) {
			return x, false
		}
	}
	if !model.ValidServerHost(x.Host) || x.Port < 1 || x.Port > 65535 || strings.TrimSpace(x.pass) == "" || !cleanField(x.pass) || !cleanField(x.user) || !cleanField(x.Name) {
		return x, false
	}
	if strings.TrimSpace(x.Name) == "" {
		x.Name = labelOr("", x.Protocol, x.Host, x.Port)
	}
	return x, true
}

func (x *extendedLink) authority(s, a string) bool {
	var ok bool
	switch s {
	case "mieru":
		if !strings.Contains(a, "@") {
			return len(x.q) == 0 && x.mieruConfig(a, nil)
		}
	case "amneziawg":
		return len(x.q) == 0 && x.inlineAWG(a)
	case "wg":
		x.Host, x.Port, ok = hostPort(a)
		return ok && x.queryAWG()
	case "tg":
		return x.telegram(a)
	case "http2":
		data, err := happBase64(a)
		if err != nil {
			return false
		}
		i := strings.LastIndexByte(string(data), '@')
		if i < 0 {
			return false
		}
		x.Host, x.Port, ok = hostPort(string(data[i+1:]))
		x.user, x.pass, _ = strings.Cut(string(data[:i]), ":")
		return ok && x.user != "" && x.q.Get("padding") == "1"
	}
	u, err := url.Parse(s + "://" + a)
	if err != nil || u.User == nil || u.Path != "" && u.Path != "/" {
		return false
	}
	x.Host, x.Port, ok = hostPort(u.Host)
	if !ok && x.Protocol == "mieru" && u.Port() == "" && !strings.HasSuffix(u.Host, ":") {
		x.Host, x.Port, ok = hostPort(net.JoinHostPort(u.Hostname(), x.q.Get("port")))
	}
	if !ok {
		return false
	}
	x.user = u.User.Username()
	var hasPass bool
	x.pass, hasPass = u.User.Password()
	switch s {
	case "snell":
		data, err := happBase64(x.user)
		method, key, _ := strings.Cut(string(data), ":")
		v := x.q.Get("version")
		if hasPass || err != nil || method != "chacha20-ietf-poly1305" || v != "5" && v != "6" {
			return false
		}
		x.user, x.pass = "", key
	case "anytls":
		if !hasPass {
			x.pass, x.user = x.user, ""
		} else if x.user != "" {
			return false
		}
	default:
		if strings.TrimSpace(x.user) == "" {
			return false
		}
		if x.Protocol == "mieru" {
			if p := x.q.Get("port"); p != "" && p != strconv.Itoa(x.Port) {
				return false
			}
			switch strings.ToUpper(x.q.Get("protocol")) {
			case "", "TCP", "UDP":
			default:
				return false
			}
			if x.Name == "" {
				x.Name = x.q.Get("profile")
			}
		}
	}
	return true
}

// A native mieru:// payload is a whole ClientConfig. Only a single,
// unambiguous endpoint without listener overrides can be handed on.
func (x *extendedLink) mieruConfig(payload string, rename *string) bool {
	b, err := base64.StdEncoding.DecodeString(payload)
	var cfg pb.ClientConfig
	if err != nil || len(b) > 65536 || proto.Unmarshal(b, &cfg) != nil || len(cfg.Profiles) != 1 ||
		cfg.GetSocks5ListenLAN() || cfg.GetHttpProxyListenLAN() || len(cfg.GetSocks5Authentication()) != 0 ||
		cfg.AdvancedSettings != nil || cfg.RpcPort != nil || cfg.HttpProxyPort != nil || cfg.Socks5Port != nil {
		return false
	}
	p := cfg.Profiles[0]
	x.Name = p.GetProfileName()
	if x.Name == "" || cfg.GetActiveProfile() != "" && cfg.GetActiveProfile() != x.Name || len(p.GetServers()) != 1 || p.GetDialer() != nil {
		return false
	}
	server := p.GetServers()[0]
	if len(server.GetPortBindings()) != 1 || server.GetDomainName() != "" && server.GetIpAddress() != "" {
		return false
	}
	x.Host = server.GetDomainName()
	if x.Host == "" {
		x.Host = server.GetIpAddress()
	}
	port := server.GetPortBindings()[0]
	x.Port = int(port.GetPort())
	transport := port.GetProtocol().String()
	if port.GetPortRange() != "" || transport != "TCP" && transport != "UDP" {
		return false
	}
	x.user, x.pass = p.GetUser().GetName(), p.GetUser().GetPassword()
	if x.user == "" || p.GetUser().GetHashedPassword() != "" {
		return false
	}
	x.q.Set("profile", x.Name)
	x.q.Set("protocol", transport)
	x.q.Set("port", strconv.Itoa(x.Port))
	if p.Mtu != nil {
		x.q.Set("mtu", strconv.Itoa(int(p.GetMtu())))
	}
	if p.Multiplexing != nil {
		x.q.Set("multiplexing", p.Multiplexing.GetLevel().String())
	}
	if p.HandshakeMode != nil {
		x.q.Set("handshake-mode", p.GetHandshakeMode().String())
	}
	if tp := p.GetTrafficPattern(); tp != nil {
		data, err := proto.Marshal(tp)
		if err != nil {
			return false
		}
		x.q.Set("traffic-pattern", base64.StdEncoding.EncodeToString(data))
	}
	if rename != nil {
		p.ProfileName = rename
		if cfg.GetActiveProfile() != "" {
			cfg.ActiveProfile = rename
		}
		data, err := proto.Marshal(&cfg)
		if err != nil {
			return false
		}
		x.Link = "mieru://" + base64.StdEncoding.EncodeToString(data)
	}
	return true
}

func (x *extendedLink) telegram(action string) bool {
	x.Host = x.q.Get("server")
	x.pass = x.q.Get("secret")
	b, err := hex.DecodeString(x.pass)
	if err != nil {
		return false
	}
	switch action {
	case "webproxy":
		x.Port = 443
		return len(x.q) == 2 && len(b) == 17 && b[0] == 0xdd && net.ParseIP(x.Host) == nil
	case "proxy":
		x.Port, err = strconv.Atoi(x.q.Get("port"))
		return err == nil && len(x.q) == 3 && (len(b) == 16 || len(b) == 17 && b[0] == 0xdd || len(b) > 17 && b[0] == 0xee && model.ValidServerHost(string(b[17:])))
	}
	return false
}

// TrustTunnel encodes tags and lengths as QUIC variable-length integers.
func ttNumber(b []byte) (int, int) {
	if len(b) == 0 {
		return 0, 0
	}
	n := 1 << (b[0] >> 6)
	if n > len(b) {
		return 0, 0
	}
	v := uint64(b[0] & 63)
	for _, c := range b[1:n] {
		v = v<<8 | uint64(c)
	}
	if uint64(int(v)) != v || int(v) < 0 {
		return 0, 0
	}
	return int(v), n
}

func ttName(name string) []byte {
	n := len(name)
	b := []byte{12}
	switch {
	case n < 64:
		b = append(b, byte(n))
	case n < 16384:
		b = append(b, 64|byte(n>>8), byte(n))
	default:
		b = append(b, 128|byte(n>>24), byte(n>>16), byte(n>>8), byte(n))
	}
	return append(b, name...)
}

func (x *extendedLink) trustBinary(query string, rename *string) bool {
	b, err := base64.RawURLEncoding.DecodeString(query)
	if err != nil {
		return false
	}
	var seen [13]bool
	var out []byte
	for len(b) > 0 {
		tag, n := ttNumber(b)
		if n == 0 || tag >= len(seen) || seen[tag] {
			return false
		}
		seen[tag] = true
		size, m := ttNumber(b[n:])
		if m == 0 || size > len(b)-n-m {
			return false
		}
		end := n + m + size
		field := b[n+m : end]
		switch tag {
		case 0, 9:
			if v, k := ttNumber(field); v != 1 || k != size {
				return false
			}
		case 1:
			if !model.ValidServerHost(string(field)) {
				return false
			}
			x.q.Set("sni", string(field))
			x.q.Set("alpn", "h2")
		case 2:
			var ok bool
			x.Host, x.Port, ok = hostPort(string(field))
			if !ok {
				return false
			}
		case 5:
			x.user = string(field)
		case 6:
			x.pass = string(field)
		case 12:
			x.Name = string(field)
		default:
			return false
		}
		if rename != nil && tag != 12 {
			out = append(out, b[:end]...)
		}
		b = b[end:]
	}
	if rename != nil {
		x.Link = "tt://?" + base64.RawURLEncoding.EncodeToString(append(out, ttName(*rename)...))
	}
	return seen[0] && seen[1] && seen[9] && x.user != ""
}

func renameExtended(e Endpoint, name string) string {
	body, _, _ := strings.Cut(e.Link, "#")
	if strings.HasPrefix(strings.ToLower(body), "tt://?") {
		var x extendedLink
		x.q = url.Values{}
		if x.trustBinary(body[6:], &name) {
			return x.Link
		}
		return e.Link
	}
	if e.Protocol == "mieru" {
		if strings.HasPrefix(strings.ToLower(body), "mieru://") && !strings.Contains(body, "@") {
			x := extendedLink{q: url.Values{}}
			if x.mieruConfig(body[8:], &name) {
				return x.Link
			}
			return e.Link
		}
		base, query, _ := strings.Cut(body, "?")
		profile := "profile=" + strings.ReplaceAll(url.QueryEscape(name), "+", "%20")
		parts := strings.Split(query, "&")
		found := false
		for i, p := range parts {
			k, _, _ := strings.Cut(p, "=")
			if key, _ := url.QueryUnescape(k); key == "profile" {
				parts[i], found = profile, true
			}
		}
		if !found {
			parts = append(parts, profile)
		}
		body = base + "?" + strings.TrimLeft(strings.Join(parts, "&"), "&")
	}
	return body + "#" + url.PathEscape(name)
}

// Normalize only the parameter names emitted by ClientConfig.Render,
// AWGThroneLink and AWGShadowrocketLink.
func awgOption(k string) string {
	switch k {
	case "jc", "jmin", "jmax", "s1", "s2", "s3", "s4", "h1", "h2", "h3", "h4", "i1", "i2":
		return k
	}
	for _, key := range []string{"header_protection_key", "content_padding_addition", "random_trailers", "rekey_after_time", "rekey_timeout", "reject_after_time", "keepalive_timeout", "max_handshake_attempts"} {
		if k == key || k == strings.ReplaceAll(key, "_", "") {
			return key
		}
	}
	return ""
}

func (x *extendedLink) inlineAWG(payload string) bool {
	if len(payload) > 65536 {
		return false
	}
	b, err := base64.RawURLEncoding.DecodeString(payload)
	if err != nil {
		return false
	}
	section := ""
	for line := range strings.SplitSeq(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n") {
		if !cleanField(line) {
			return false
		}
		line = strings.TrimSpace(line)
		switch line {
		case "":
			continue
		case "[Interface]":
			if section != "" {
				return false
			}
			section = "interface"
			continue
		case "[Peer]":
			if section != "interface" {
				return false
			}
			section = "peer"
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			return false
		}
		k = strings.ToLower(strings.TrimSpace(k))
		v = strings.TrimSpace(v)
		switch section {
		case "interface":
			switch k {
			case "privatekey":
				k = "private_key"
			case "address":
				k = "local_address"
			case "dns":
				for ip := range strings.SplitSeq(v, ",") {
					if a, err := netip.ParseAddr(strings.TrimSpace(ip)); err != nil || a.Zone() != "" {
						return false
					}
				}
			case "mtu":
			default:
				k = awgOption(k)
			}
		case "peer":
			switch k {
			case "publickey":
				k = "public_key"
			case "endpoint":
				x.Host, x.Port, ok = hostPort(v)
				if !ok {
					return false
				}
			case "allowedips":
				for prefix := range strings.SplitSeq(v, ",") {
					if _, err := netip.ParsePrefix(strings.TrimSpace(prefix)); err != nil {
						return false
					}
				}
			case "persistentkeepalive":
				k = "persistent_keepalive_interval"
			default:
				return false
			}
		default:
			return false
		}
		if k == "" || v == "" || x.q.Has(k) {
			return false
		}
		x.q.Set(k, v)
	}
	return x.validAWG()
}

func (x *extendedLink) queryAWG() bool {
	q := x.q
	x.q = url.Values{}
	switch {
	case q.Get("enable_amnezia") == "true":
		for k, vs := range q {
			switch k {
			case "private_key", "public_key", "local_address", "mtu", "persistent_keepalive_interval", "enable_amnezia":
			default:
				if awgOption(k) != k || k == "" {
					return false
				}
			}
			x.q[k] = vs
		}
	case q.Get("obfs") == "amneziawg":
		for k := range q {
			switch k {
			case "publicKey", "privateKey", "ip", "mtu", "keepalive", "udp", "reserved", "obfs", "obfsParam":
			default:
				return false
			}
		}
		if q.Has("reserved") && q.Get("reserved") != "0,0,0" || q.Has("udp") && q.Get("udp") != "1" {
			return false
		}
		var params map[string]string
		if json.Unmarshal([]byte(q.Get("obfsParam")), &params) != nil {
			return false
		}
		for k, v := range params {
			if k == "" || awgOption(k) != k || v == "" || !cleanField(v) {
				return false
			}
			x.q.Set(k, v)
		}
		x.q.Set("private_key", q.Get("privateKey"))
		x.q.Set("public_key", q.Get("publicKey"))
		x.q.Set("local_address", q.Get("ip"))
		x.q.Set("mtu", q.Get("mtu"))
		x.q.Set("persistent_keepalive_interval", q.Get("keepalive"))
	default:
		return false
	}
	return x.validAWG()
}

func (x *extendedLink) validAWG() bool {
	get := x.q.Get
	x.pass = get("private_key")
	if !validWGKey(x.pass) || !validWGKey(get("public_key")) {
		return false
	}
	if _, err := netip.ParsePrefix(get("local_address")); err != nil {
		return false
	}
	var m model.AWGParams
	for key, dst := range map[string]*int{"jc": &m.Jc, "jmin": &m.Jmin, "jmax": &m.Jmax, "s1": &m.S1, "s2": &m.S2, "s3": &m.S3, "s4": &m.S4, "mtu": nil, "persistent_keepalive_interval": nil} {
		if v := get(key); v != "" {
			n, err := strconv.ParseUint(v, 10, 16)
			if err != nil {
				return false
			}
			if dst != nil {
				*dst = int(n)
			}
		}
	}
	m.H1, m.H2, m.H3, m.H4 = get("h1"), get("h2"), get("h3"), get("h4")
	m.I1, m.I2 = get("i1"), get("i2")
	m.HeaderKey, m.Padding = get("header_protection_key"), get("content_padding_addition")
	m.RekeyAfter, m.RekeyTimeout = get("rekey_after_time"), get("rekey_timeout")
	m.RejectAfter, m.Keepalive, m.Handshakes = get("reject_after_time"), get("keepalive_timeout"), get("max_handshake_attempts")
	switch get("random_trailers") {
	case "on", "true":
		m.Trailers = true
	case "":
	default:
		return false
	}
	p, err := awg.FromModel(m)
	return err == nil && p.Validate() == nil
}
