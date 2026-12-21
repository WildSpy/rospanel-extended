package core

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/Shu1t3/rospanel-shu1t3/internal/model"
	"github.com/Shu1t3/rospanel-shu1t3/internal/sub"
	"go.yaml.in/yaml/v3"
)

// TestCDNPresetsCarryTraffic sends an upload through every preset with both client
// engines, each on the entry its own subscription format hands out, into a real Xray
// inbound with the preset's settings. Only the address and TLS are replaced: there is no
// CDN here. A config a client accepts may still carry nothing.
//
// Opt-in: RP_XRAY_BIN and RP_MIHOMO_BIN name the binaries.
func TestCDNPresetsCarryTraffic(t *testing.T) {
	xrayBin, mihomoBin := os.Getenv("RP_XRAY_BIN"), os.Getenv("RP_MIHOMO_BIN")
	if xrayBin == "" || mihomoBin == "" {
		t.Skip("RP_XRAY_BIN and RP_MIHOMO_BIN not set")
	}
	echo := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body) // all of it before answering: HTTP/1.1 here is half-duplex
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_, _ = w.Write(body)
	}))
	defer echo.Close()
	u := model.User{ID: 1, UUID: "11111111-2222-4333-8444-555555555555"}
	const path = "/static/media/live/segment2.ts"
	for name, extra := range CDNPresets {
		t.Run(name, func(t *testing.T) {
			set := &model.Settings{Host: "origin.example.com", SNI: "origin.example.com", VLESSPort: 443, XHTTPEnabled: true, XHTTPPath: path,
				CDN: &model.CDNCascade{Name: "CDN", CDNHost: "cdn.example.com", Path: path, XHTTPExtra: extra, HideDirect: true}}
			servers := []sub.Server{{Set: set, Access: model.UnrestrictedAccess()}}
			port := cdnFreePort(t)
			cdnRun(t, port, xrayBin, map[string]any{
				"inbounds": []any{map[string]any{"listen": "127.0.0.1", "port": port, "protocol": "vless",
					"settings":       map[string]any{"clients": []any{map[string]any{"id": u.UUID}}, "decryption": "none"},
					"streamSettings": map[string]any{"network": "xhttp", "xhttpSettings": map[string]any{"path": path, "mode": "packet-up", "extra": json.RawMessage(extra)}}}},
				"outbounds": []any{map[string]any{"protocol": "freedom", "settings": map[string]any{"finalRules": []any{map[string]any{"action": "allow"}}}}},
			})

			t.Run("xray", func(t *testing.T) {
				var profiles []struct {
					Outbounds []map[string]any `json:"outbounds"`
				}
				if err := json.Unmarshal([]byte(sub.XrayJSONMulti(u, servers, model.SubDPI{})), &profiles); err != nil || len(profiles) != 1 {
					t.Fatal(err, len(profiles))
				}
				stream := profiles[0].Outbounds[0]["streamSettings"].(map[string]any)
				proxyPort := cdnFreePort(t)
				cdnRun(t, proxyPort, xrayBin, map[string]any{
					"inbounds": []any{map[string]any{"listen": "127.0.0.1", "port": proxyPort, "protocol": "http"}},
					"outbounds": []any{map[string]any{"protocol": "vless",
						"settings":       map[string]any{"vnext": []any{map[string]any{"address": "127.0.0.1", "port": port, "users": []any{map[string]any{"id": u.UUID, "encryption": "none"}}}}},
						"streamSettings": map[string]any{"network": "xhttp", "xhttpSettings": stream["xhttpSettings"]}}},
				})
				cdnUpload(t, proxyPort, echo.URL)
			})
			t.Run("mihomo", func(t *testing.T) {
				var profile struct {
					Proxies []map[string]any `yaml:"proxies"`
				}
				if err := yaml.Unmarshal([]byte(sub.ClashYAMLFor(u, servers, "mihomo/1.19.35")), &profile); err != nil || len(profile.Proxies) != 1 {
					t.Fatal(err, profile.Proxies)
				}
				p := profile.Proxies[0]
				p["name"], p["server"], p["port"], p["tls"] = "cdn", "127.0.0.1", port, false
				proxyPort := cdnFreePort(t)
				cdnRun(t, proxyPort, mihomoBin, map[string]any{"mixed-port": proxyPort, "mode": "rule", "geo-auto-update": false,
					"proxies": []any{p}, "rules": []string{"MATCH,cdn"}})
				cdnUpload(t, proxyPort, echo.URL)
			})
		})
	}
}

func cdnFreePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

// cdnRun starts Xray or mihomo on config for the test and waits for its port. JSON is
// YAML too, so mihomo reads the same file.
func cdnRun(t *testing.T, port int, bin string, config map[string]any) {
	t.Helper()
	dir := t.TempDir()
	raw, err := json.Marshal(config)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "config.json")
	if err := os.WriteFile(file, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	args := []string{"run", "-c", file}
	if _, mihomo := config["mixed-port"]; mihomo {
		args = []string{"-d", dir, "-f", file}
	}
	var out bytes.Buffer
	cmd := exec.Command(bin, args...)
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		if t.Failed() {
			t.Logf("%s: %s", filepath.Base(bin), out.String())
		}
	})
	for range 100 {
		if c, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), time.Second); err == nil {
			_ = c.Close()
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("%s did not start", filepath.Base(bin))
}

// cdnUpload sends more than one upload chunk through the proxy and expects it back.
func cdnUpload(t *testing.T, port int, target string) {
	t.Helper()
	client := &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{
		Proxy: http.ProxyURL(&url.URL{Scheme: "http", Host: fmt.Sprintf("127.0.0.1:%d", port)})}}
	defer client.CloseIdleConnections()
	sent := bytes.Repeat([]byte("rospanel"), 4000)
	resp, err := client.Post(target, "application/octet-stream", bytes.NewReader(sent))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if got, err := io.ReadAll(resp.Body); err != nil || !bytes.Equal(got, sent) {
		t.Fatalf("sent %d bytes, got %d back: %v", len(sent), len(got), err)
	}
}
