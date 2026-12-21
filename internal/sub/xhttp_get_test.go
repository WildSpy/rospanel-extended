package sub

import (
	"bytes"
	"encoding/json"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Shu1t3/rospanel-shu1t3/internal/model"
	"go.yaml.in/yaml/v3"
)

func TestXrayOutboundXHTTPExtraAtTopLevel(t *testing.T) {
	for _, tc := range []struct{ name, placement, extra string }{
		{"Yandex", "header", `{"uplinkHTTPMethod":"GET","uplinkDataPlacement":"header","scMaxEachPostBytes":"4000"}`},
		{"Beget", "cookie", `{"uplinkHTTPMethod":"GET","uplinkDataPlacement":"cookie","uplinkDataKey":"x_data","scMaxEachPostBytes":4000,"sessionIDPlacement":"query","sessionIDKey":"sid","seqPlacement":"query","seqKey":"page","xPaddingBytes":"1-8","xPaddingKey":"_token","xPaddingPlacement":"query","xPaddingMethod":"tokenish","xmux":{"hKeepAlivePeriod":60000}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			u := model.User{ID: 1, Name: "test", UUID: "11111111-2222-4333-8444-555555555555"}
			set := testSet("origin.example.com")
			set.VLESSEnabled, set.RealityEnabled, set.HysteriaEnabled = false, false, false
			in := model.Inbound{ID: 4, Enabled: true, Name: "CDN", Protocol: model.InbVLESS, Port: 9443, Opts: model.InboundOpts{
				Transport: model.TrXHTTP, Security: model.SecTLS, CDNHost: "cdn.example.com", Host: "cdn.example.com", Path: "/x", Mode: "packet-up", XHTTPExtra: json.RawMessage(tc.extra)}}
			in.Normalize()
			servers := []Server{{Set: set, Custom: []model.Inbound{in}, Access: model.UnrestrictedAccess()}}
			links := ShareLinksAll(u, servers)
			if len(links) != 1 {
				t.Fatal(links)
			}
			l, err := url.Parse(links[0])
			if err != nil || l.Host != "cdn.example.com:443" || l.Query().Get("extra") != tc.extra || l.Query().Get("mode") != "packet-up" {
				t.Fatal(links)
			}
			var profile struct {
				Proxies []struct {
					Server string
					Opts   map[string]any `yaml:"xhttp-opts"`
				}
			}
			if err := yaml.Unmarshal([]byte(ClashYAMLFor(u, servers, "mihomo/1.19.34")), &profile); err != nil || len(profile.Proxies) != 1 || profile.Proxies[0].Server != l.Hostname() {
				t.Fatalf("Clash: %v %+v", err, profile)
			}
			if bin := os.Getenv("RP_MIHOMO_BIN"); bin != "" {
				// Validate just the generated proxies, without downloading rule sets or geodata.
				var standalone struct {
					Proxies []map[string]any `yaml:"proxies"`
				}
				if err := yaml.Unmarshal([]byte(ClashYAMLFor(u, servers, "mihomo/1.19.35")), &standalone); err != nil {
					t.Fatal(err)
				}
				raw, err := yaml.Marshal(standalone)
				if err != nil {
					t.Fatal(err)
				}
				// mihomo takes "-f stdin" for a file name and passes on a config of its own.
				file := filepath.Join(t.TempDir(), "config.yaml")
				if err := os.WriteFile(file, raw, 0o600); err != nil {
					t.Fatal(err)
				}
				cmd := exec.Command(bin, "-t", "-d", t.TempDir(), "-f", file)
				if out, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("%v: %s", err, out)
				}
			}
			opts := profile.Proxies[0].Opts
			if opts["uplink-http-method"] != "GET" || opts["uplink-data-placement"] != tc.placement || opts["sc-max-each-post-bytes"] != 4000 || opts["mode"] != "packet-up" {
				t.Fatal(opts)
			}
			if tc.name == "Yandex" && opts["uplink-data-key"] != "X-Data" {
				t.Fatal("mihomo needs the header named", opts)
			}
			if tc.name == "Beget" {
				for k, v := range map[string]any{"uplink-data-key": "x_data", "session-placement": "query", "session-key": "sid", "seq-placement": "query", "seq-key": "page", "x-padding-bytes": "1-8", "x-padding-key": "_token", "x-padding-placement": "query", "x-padding-method": "tokenish", "reuse-settings": map[string]any{"h-keep-alive-period": 60000}} {
					if !reflect.DeepEqual(opts[k], v) {
						t.Errorf("%s: %v", k, opts[k])
					}
				}
			}
			var configs []json.RawMessage
			if err := json.Unmarshal([]byte(XrayJSONMulti(u, servers, model.SubDPI{})), &configs); err != nil || len(configs) != 1 {
				t.Fatalf("configs: %v %s", err, configs)
			}
			var cfg struct {
				Outbounds []struct {
					StreamSettings struct{ XHTTPSettings map[string]any }
				}
			}
			if err := json.Unmarshal(configs[0], &cfg); err != nil || len(cfg.Outbounds) == 0 {
				t.Fatal(err)
			}
			x := cfg.Outbounds[0].StreamSettings.XHTTPSettings
			if _, nested := x["extra"]; nested || x["mode"] != "packet-up" || x["path"] != "/x" {
				t.Fatalf("%s", configs[0])
			}
			var want map[string]any
			if err := json.Unmarshal([]byte(tc.extra), &want); err != nil {
				t.Fatal(err)
			}
			for k, v := range want {
				if !reflect.DeepEqual(x[k], v) {
					t.Errorf("%s: %v", k, x[k])
				}
			}
			if bin := os.Getenv("RP_XRAY_BIN"); bin != "" {
				cmd := exec.Command(bin, "run", "-test", "-format", "json", "-config", "stdin:")
				cmd.Stdin = bytes.NewReader(configs[0])
				if out, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("%v: %s", err, out)
				}
			}
		})
	}
}

// A layout that hides the XHTTP lane leaves the way in through the CDN; a response rule
// for a client that cannot read XHTTP leaves neither.
func TestLayoutKeepsCDNLink(t *testing.T) {
	set := testSet("origin.example.com")
	set.VLESSEnabled, set.RealityEnabled, set.HysteriaEnabled = false, false, false
	set.XHTTPEnabled, set.XHTTPPath = true, "/static/media/live/segment2.ts"
	set.CDN = &model.CDNCascade{Name: "CDN", CDNHost: "cdn.example.com", Path: set.XHTTPPath, XHTTPExtra: `{"uplinkHTTPMethod":"GET"}`}
	servers := []Server{{Set: set, Access: model.UnrestrictedAccess()}}
	u := model.User{ID: 1, UUID: "11111111-2222-4333-8444-555555555555"}
	if links := ShareLinksAll(u, servers); len(links) != 2 {
		t.Fatal(links)
	}
	out, _ := ApplyLayout(servers, nil, &model.SubLayout{Items: []model.SubLayoutItem{{Kind: "server", ID: set.ServerID, HideProtocols: []string{model.LaneXHTTP}}}})
	if links := ShareLinksAll(u, out); len(links) != 1 || !strings.Contains(links[0], "cdn.example.com:443") {
		t.Fatal(links)
	}
	if yaml := ClashYAMLFor(u, out, "mihomo/1.19.35"); !strings.Contains(yaml, "cdn.example.com") || strings.Contains(yaml, "origin.example.com") {
		t.Fatal(yaml)
	}
	if set.CDN.HideDirect {
		t.Fatal("layout modified source")
	}
	off := Overrides{model.LaneXHTTP: model.SubProtoOff}
	if links := ShareLinksAll(u, off.Apply(servers)); len(links) != 0 {
		t.Fatal(links)
	}
}
