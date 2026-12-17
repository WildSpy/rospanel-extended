package extsub_test

import (
	"encoding/base64"
	"strings"
	"testing"

	"github.com/Shu1t3/rospanel-shu1t3/internal/awg"
	"github.com/Shu1t3/rospanel-shu1t3/internal/extsub"
	"github.com/Shu1t3/rospanel-shu1t3/internal/link"
	"github.com/Shu1t3/rospanel-shu1t3/internal/model"
	"github.com/Shu1t3/rospanel-shu1t3/internal/sub"
	pb "github.com/enfein/mieru/v3/pkg/appctl/appctlpb"
	"google.golang.org/protobuf/proto"
)

func checkExtended(t *testing.T, raw, protocol string) extsub.Endpoint {
	t.Helper()
	e, ok := extsub.Parse(raw)
	if !ok || e.Protocol != protocol || e.Link != raw {
		t.Fatalf("invalid %s round trip", protocol)
	}
	user, pass, q, ok := extsub.ExtendedCredentials(e)
	if !ok || pass == "" {
		t.Fatal("missing credentials")
	}
	for _, body := range []string{raw, base64.StdEncoding.EncodeToString([]byte(raw)), base64.RawURLEncoding.EncodeToString([]byte(raw))} {
		lines := extsub.Decode([]byte(body))
		if len(lines) != 1 || lines[0] != raw {
			t.Fatal("subscription decode")
		}
	}
	name := strings.Repeat("новое # %20 + ", 6) + "end"
	renamed, ok := extsub.Parse(extsub.WithName(raw, name))
	if !ok || renamed.Name != name || renamed.Key() != e.Key() {
		t.Fatal("rename changed identity or lost label")
	}
	u, p, opts, ok := extsub.ExtendedCredentials(renamed)
	if !ok || u != user || p != pass {
		t.Fatal("credentials changed")
	}
	if protocol == "mieru" {
		if opts.Get("profile") != name {
			t.Fatal("profile not renamed")
		}
		q.Set("profile", name)
	}
	if q.Encode() != opts.Encode() {
		t.Fatal("options changed")
	}
	return e
}

func TestExtendedNativeLinks(t *testing.T) {
	key := base64.StdEncoding.EncodeToString([]byte(strings.Repeat("\xfb", 32)))
	u := model.User{ID: 7, UUID: "5783a3e7-e373-51cd-8642-c83782b807c5", SnellSlot: 1, WGPrivateKey: key, AWGSlot: awg.FirstSlot}
	s := &model.Settings{Host: "2001:db8::1", SNI: "example.org", VLESSPort: 443, MieruPort: 1234, SnellEnabled: true, SnellPortBase: 40000, SnellVersion: 5, SnellObfs: "http", MTProtoEnabled: true, MTProtoWeb: true, MTProtoPort: 8443, AWGPort: 51820, AWGPublicKey: base64.StdEncoding.EncodeToString(make([]byte, 32)), AWGParams: awg.ToModel(awg.RandomParams())}
	v5 := link.Snell(u, s)
	s.SnellVersion = 6
	for protocol, links := range map[string][]string{
		"mieru":       {link.Mieru(u, s), strings.Replace(link.Mieru(u, s), "mierus:", "mieru:", 1)},
		"anytls":      {link.AnyTLS(u, s)},
		"snell":       {v5, link.Snell(u, s)},
		"naive":       {link.Naive(u, s), link.NaiveUoT(u, s), link.NaiveShadowrocket(u, s), strings.Replace(link.Naive(u, s), "+https", "+quic", 1)},
		"trusttunnel": {link.TrustTunnel(u, s), link.TrustTunnelURL(u, s)},
		"mtproto":     {link.MTProto(u, s), link.MTProtoWebProxy(u, s)},
		"amneziawg":   {sub.AWGIncyLink(u, s), sub.AWGThroneLink(u, s), sub.AWGShadowrocketLink(u, s)},
	} {
		for _, raw := range links {
			t.Run(protocol, func(t *testing.T) {
				e := checkExtended(t, raw, protocol)
				user, pass, _, _ := extsub.ExtendedCredentials(e)
				if protocol == "amneziawg" && pass != key || protocol != "amneziawg" && protocol != "mtproto" && pass != u.UUID {
					t.Fatal("incorrect password")
				}
				if (protocol == "snell" || protocol == "anytls") && user != "" {
					t.Fatal("unexpected username")
				}
			})
		}
	}
	conf := sub.AWGClientConf(u, s)
	for _, cmd := range []string{"PostUp = id", "PreDown = id", "SaveConfig = true", "DNS = $(id)", "[Peer]", "I1 = ;id"} {
		bad := strings.Replace(conf, "[Interface]\n", "[Interface]\n"+cmd+"\n", 1)
		if _, ok := extsub.Parse("amneziawg://" + base64.RawURLEncoding.EncodeToString([]byte(bad))); ok {
			t.Fatal("unsafe inline config")
		}
	}
}

func TestMieruQueryPort(t *testing.T) {
	checkExtended(t, "mierus://user:pass@host:1234", "mieru")
	for _, host := range []string{"host", "[2001:db8::1]"} {
		e := checkExtended(t, "mierus://user:pass@"+host+"?port=1234&protocol=TCP&profile=abc", "mieru")
		if e.Port != 1234 || e.Host != strings.Trim(host, "[]") || e.Name != "abc" {
			t.Fatal("wrong query endpoint")
		}
	}
}

func TestMieruOpaque(t *testing.T) {
	server := &pb.ServerEndpoint{IpAddress: proto.String("2001:db8::1"), PortBindings: []*pb.PortBinding{{Port: proto.Int32(1234), Protocol: pb.TransportProtocol_TCP.Enum()}}}
	profile := &pb.ClientProfile{ProfileName: proto.String("abc"), User: &pb.User{Name: proto.String("user"), Password: proto.String("pass")}, Servers: []*pb.ServerEndpoint{server}}
	cfg := &pb.ClientConfig{Profiles: []*pb.ClientProfile{profile}, ActiveProfile: proto.String("abc")}
	encode := func() string {
		data, err := proto.Marshal(cfg)
		if err != nil {
			t.Fatal("marshal")
		}
		return "mieru://" + base64.StdEncoding.EncodeToString(data)
	}
	e := checkExtended(t, encode(), "mieru")
	if e.Name != "abc" || e.Port != 1234 || e.Host != "2001:db8::1" {
		t.Fatal("wrong native profile")
	}
	cfg.Socks5ListenLAN = proto.Bool(true)
	if _, ok := extsub.Parse(encode()); ok {
		t.Fatal("unsafe listener")
	}
}

func TestExtendedRejectInvalid(t *testing.T) {
	for _, raw := range []string{
		"https://example.org", "tg://resolve?domain=test", "tg://proxy?server=a&port=1&secret=ee", "tg://webproxy?server=a&secret=abcd",
		"mierus://u:p@a?port=0", "mierus://u:p@a:1?port=2", "mierus://u:p@a?port=1&port=2", "mieru://AQID",
		"anytls://@a:443", "snell://garbage@a:123?version=5", "naive+https://user@a:443", "http2://YWJj?padding=1", "tt://?AP_______w", "tt://?AAEB",
		"amneziawg://YWJj", "wg://a:443?enable_amnezia=true", "wg://a:443?obfs=amneziawg&obfsParam=%7B%7D",
	} {
		if _, ok := extsub.Parse(raw); ok {
			t.Fatal("accepted invalid endpoint")
		}
	}
}
