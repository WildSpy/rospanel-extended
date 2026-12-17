package extsub_test

import (
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/Shu1t3/rospanel-shu1t3/internal/awg"
	"github.com/Shu1t3/rospanel-shu1t3/internal/extsub"
	"github.com/Shu1t3/rospanel-shu1t3/internal/link"
	"github.com/Shu1t3/rospanel-shu1t3/internal/model"
	"github.com/Shu1t3/rospanel-shu1t3/internal/sub"
)

func convertedProxy(t *testing.T, ep extsub.Endpoint) map[string]any {
	t.Helper()
	ep.Name = "a\", injected: true}\n- {b: c"
	name, line, ok := extsub.ClashProxy(ep)
	var rows []map[string]any
	if !ok || name != ep.Name || yaml.Unmarshal([]byte(line), &rows) != nil || len(rows) != 1 ||
		rows[0]["name"] != name || rows[0]["injected"] != nil || rows[0]["skip-cert-verify"] == true {
		t.Fatalf("invalid Clash output for %s", ep.Protocol)
	}
	return rows[0]
}

func TestConvertExtendedPanelLinks(t *testing.T) {
	u := model.User{ID: 7, UUID: "5783a3e7-e373-51cd-8642-c83782b807c5", SnellSlot: 1}
	s := &model.Settings{Host: "203.0.113.5", SNI: "edge.example.org", VLESSPort: 443,
		MieruPort: 5555, MieruTransport: "UDP", SnellEnabled: true, SnellPortBase: 40000,
		SnellVersion: 5, SnellObfs: "tls"}
	v5 := link.Snell(u, s)
	s.SnellVersion, s.SnellMode = 6, "unshaped"
	for _, tc := range []struct {
		name, raw, protocol string
		clash, sing         bool
	}{
		{"mieru", link.Mieru(u, s), "mieru", true, false},
		{"anytls", link.AnyTLS(u, s), "anytls", true, true},
		{"v5", v5, "snell", true, false},
		{"v6", link.Snell(u, s), "snell", true, false},
		{"tt", link.TrustTunnel(u, s), "trusttunnel", true, false},
		{"tt-url", link.TrustTunnelURL(u, s), "trusttunnel", true, false},
		{"https", link.Naive(u, s), "naive", false, true},
		{"http2", link.NaiveShadowrocket(u, s), "naive", false, true},
		{"quic", strings.Replace(link.Naive(u, s), "+https", "+quic", 1), "naive", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ep, ok := extsub.Parse(tc.raw)
			if !ok || ep.Protocol != tc.protocol || ep.Link != tc.raw {
				t.Fatal("panel link did not round-trip")
			}
			if tc.clash {
				p := convertedProxy(t, ep)
				if p["type"] != ep.Protocol || p["udp"] != true || (p["password"] != u.UUID && p["psk"] != u.UUID) {
					t.Fatal("incorrect proxy or credentials")
				}
				switch tc.name {
				case "v5":
					opts, _ := p["obfs-opts"].(map[string]any)
					if opts["mode"] != "tls" || p["version"] != 5 {
						t.Fatal("missing obfuscation")
					}
				case "v6":
					if p["mode"] != "unshaped" || p["version"] != 6 {
						t.Fatal("missing mode")
					}
				case "mieru":
					if p["transport"] != "TCP" || p["multiplexing"] != "MULTIPLEXING_LOW" {
						t.Fatal("incorrect mieru options")
					}
				default:
					if p["sni"] != s.SNI {
						t.Fatal("missing SNI")
					}
				}
			} else if _, _, ok := extsub.ClashProxy(ep); ok {
				t.Fatal("unexpected Clash conversion")
			}
			out, ok := extsub.SingBoxOutbound(ep, "tag")
			if ok != tc.sing {
				t.Fatal("incorrect sing-box support")
			}
			if ok {
				tls, _ := out["tls"].(map[string]any)
				if out["tag"] != "tag" || out["type"] != ep.Protocol || out["password"] != u.UUID ||
					tls["enabled"] != true || tls["server_name"] != s.SNI || tls["insecure"] == true ||
					(out["quic"] == true) != (tc.name == "quic") {
					t.Fatal("incorrect sing-box outbound")
				}
			}
		})
	}
}

func TestConvertExtendedAWG(t *testing.T) {
	priv, pub, err := awg.GenerateKey()
	if err != nil {
		t.Fatal("key generation failed")
	}
	u := model.User{WGPrivateKey: priv, AWGSlot: 2}
	params := awg.RandomParams()
	s := &model.Settings{Host: "edge.example.org", AWGPort: 51999, AWGPublicKey: pub, AWGParams: awg.ToModel(params)}
	for _, raw := range []string{sub.AWGIncyLink(u, s), sub.AWGThroneLink(u, s), sub.AWGShadowrocketLink(u, s)} {
		ep, ok := extsub.Parse(raw)
		if !ok || ep.Protocol != "amneziawg" || ep.Link != raw {
			t.Fatal("AWG link did not round-trip")
		}
		p := convertedProxy(t, ep)
		opts, _ := p["amnezia-wg-option"].(map[string]any)
		if p["type"] != "wireguard" || p["private-key"] != priv || p["public-key"] != pub ||
			opts["version"] != 3 || opts["header-protection-key"] != params.HeaderKey ||
			opts["h1"] != params.H1.String() || opts["random-trailers"] != true {
			t.Fatal("incorrect AWG options")
		}
		if _, ok := extsub.SingBoxOutbound(ep, "tag"); ok {
			t.Fatal("unexpected AWG outbound")
		}
	}
}

func TestConvertExtendedOptions(t *testing.T) {
	ep, ok := extsub.Parse("mieru://user:pass@example.org:5555?protocol=UDP&multiplexing=MULTIPLEXING_HIGH")
	if !ok {
		t.Fatal("external mieru link rejected")
	}
	p := convertedProxy(t, ep)
	if p["transport"] != "UDP" || p["multiplexing"] != "MULTIPLEXING_HIGH" {
		t.Fatal("external mieru settings lost")
	}
	ep.Link += "&traffic-pattern=invalid!"
	if _, _, ok := extsub.ClashProxy(ep); ok {
		t.Fatal("invalid traffic pattern accepted")
	}
	ep, ok = extsub.Parse("anytls://a%40b@example.org:443?sni=edge.example.org&insecure=1&allowInsecure=true&fp=chrome&alpn=h2")
	if !ok {
		t.Fatal("external AnyTLS link rejected")
	}
	p = convertedProxy(t, ep)
	out, ok := extsub.SingBoxOutbound(ep, "tag")
	tls, _ := out["tls"].(map[string]any)
	if !ok || tls["insecure"] == true || tls["enabled"] != true || p["client-fingerprint"] != "chrome" ||
		p["password"] != "a@b" || out["password"] != "a@b" {
		t.Fatal("incorrect AnyTLS security or credentials")
	}
}

func TestConvertExtendedRejectUnsupported(t *testing.T) {
	for _, ep := range []extsub.Endpoint{
		{Protocol: "wireguard", Link: "wg://user:pass@example.org:443"},
		{Protocol: "mtproto", Link: "tg://proxy?server=example.org&port=443"},
		{Protocol: "snell", Link: "snell://secret@example.org:443?version=6&mode=unsafe-raw"},
		{Protocol: "anytls", Link: "https://secret@example.org:443"},
	} {
		if _, _, ok := extsub.ClashProxy(ep); ok {
			t.Fatal("unexpected Clash conversion")
		}
		if _, ok := extsub.SingBoxOutbound(ep, "tag"); ok {
			t.Fatal("unexpected sing-box conversion")
		}
	}
}
