package xray

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/Shu1t3/rospanel-shu1t3/internal/model"
)

// What the entry's own routing names leaves by the entry; the rest goes down the chain
// and nowhere else. The two are told apart by stopping the exit.
func TestMultiHopEntryRoutingAgainstRealXray(t *testing.T) {
	bin, ip := os.Getenv("RP_XRAY_BIN"), os.Getenv("RP_MULTI_HOP_TEST_IP")
	if bin == "" || ip == "" {
		t.Skip("set RP_XRAY_BIN and RP_MULTI_HOP_TEST_IP")
	}
	target, err := net.Listen("tcp", net.JoinHostPort(ip, "0"))
	if err != nil {
		t.Fatal(err)
	}
	origin := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "origin") })}
	go func() { _ = origin.Serve(target) }()
	t.Cleanup(func() { _ = origin.Close() })
	_, originPort, _ := net.SplitHostPort(target.Addr().String())

	dir := t.TempDir()
	cert, key, pin := selfSignedCert(t, dir)
	exitPort, entryPort, clientPort := freePort(t, "tcp"), freePort(t, "tcp"), freePort(t, "tcp")
	link := func(port int, id string) string {
		return fmt.Sprintf("vless://%s@127.0.0.1:%d?security=tls&sni=test&flow=%s&pcs=%s", id, port, VisionFlow, pin)
	}
	start := func(name string, port int, cfg any) (stop func()) {
		t.Helper()
		data, err := json.Marshal(cfg)
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, name+".json")
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
		out := &tailWriter{}
		cmd := exec.Command(bin, "run", "-c", path)
		cmd.Stdout, cmd.Stderr = out, out
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		stopped := false
		stop = func() {
			if !stopped {
				stopped = true
				_ = cmd.Process.Kill()
				_ = cmd.Wait()
			}
		}
		t.Cleanup(func() {
			stop()
			if t.Failed() {
				t.Logf("%s: %s", name, out.String())
			}
		})
		for range 100 {
			if c, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), time.Second); err == nil {
				_ = c.Close()
				return stop
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatalf("%s did not start", name)
		return stop
	}
	names := []string{"direct.test", "warp-off.test", "blocked.test", "other.test"}
	generate := func(vlessPort int, rc model.RoutingConfig, users []model.User, opts Options) map[string]any {
		t.Helper()
		rc.DirectStrategy = "UseIPv4" // by Xray's DNS, which knows the test names
		opts.PanelDest = "127.0.0.1:1"
		cfg, err := Generate(&model.Settings{Host: "test", SNI: "test", CertPath: cert, KeyPath: key,
			VLESSEnabled: true, VLESSPort: vlessPort, Routing: rc}, users, opts, nil)
		if err != nil {
			t.Fatal(err)
		}
		for i := range cfg.Inbounds {
			if cfg.Inbounds[i].Tag == "api" {
				cfg.Inbounds[i].Port = freePort(t, "tcp")
			}
		}
		hosts := map[string]string{}
		for _, n := range names {
			hosts[n] = ip
		}
		var doc map[string]any
		raw, err := json.Marshal(cfg)
		if err == nil {
			err = json.Unmarshal(raw, &doc)
		}
		if err != nil {
			t.Fatal(err)
		}
		doc["dns"] = map[string]any{"hosts": hosts, "servers": []string{"127.0.0.1"}}
		return doc
	}

	const serviceID = "33333333-3333-4333-8333-000000000001"
	stopExit := start("exit", exitPort, generate(exitPort, model.RoutingConfig{}, nil, Options{Bridges: []Bridge{{
		Email: "bridge-multi-hop-3-exit", UUID: serviceID, Lane: model.BridgeVision,
		Sources: []string{"127.0.0.1"}, MultiHop: &MultiHopBridge{Exit: true},
	}}}))
	user := model.User{ID: 1, UUID: "11111111-1111-4111-8111-111111111111"}
	in := model.Inbound{
		ID: 3, Name: "multi-hop", Port: entryPort, Protocol: model.InbVLESS, Enabled: true,
		Opts: model.InboundOpts{Transport: model.TrTCP, Security: model.SecTLS, MultiHop: &model.MultiHop{Via: &[]int64{1}}},
	}
	in.Normalize()
	start("entry", entryPort, generate(freePort(t, "tcp"), model.RoutingConfig{
		BlockDomains: []string{"blocked.test"}, WarpDomains: []string{"warp-off.test"}, DirectDomains: []string{"direct.test"},
		RoutingOrder: []string{"warp", "opera", "direct"},
	}, []model.User{user}, Options{
		Custom: []model.Inbound{in}, MultiHopLinks: map[int64]string{in.ID: link(exitPort, serviceID)},
		Access: map[int64]model.Access{user.ID: {Tokens: map[string]bool{model.InboundToken(in.ID): true}}},
	}))
	out, ok := linkOutbound(link(entryPort, in.VLESSUUID(user.UUID)), "entry", false)
	if !ok {
		t.Fatal("cannot generate client outbound")
	}
	start("client", clientPort, map[string]any{
		"inbounds":  []any{map[string]any{"listen": "127.0.0.1", "port": clientPort, "protocol": "http"}},
		"outbounds": []any{out},
	})

	check := func(when string, want map[string]bool) {
		t.Helper()
		client := &http.Client{Timeout: 4 * time.Second, Transport: &http.Transport{DisableKeepAlives: true,
			Proxy: http.ProxyURL(&url.URL{Scheme: "http", Host: fmt.Sprintf("127.0.0.1:%d", clientPort)})}}
		for _, name := range names {
			resp, err := client.Get("http://" + name + ":" + originPort)
			got := false
			if err == nil {
				body, _ := io.ReadAll(resp.Body)
				_ = resp.Body.Close()
				got = string(body) == "origin"
			}
			if got != want[name] {
				t.Errorf("%s: %s reached the origin = %v, want %v (%v)", when, name, got, want[name], err)
			}
		}
	}
	check("exit up", map[string]bool{"direct.test": true, "warp-off.test": true, "other.test": true})
	stopExit()
	check("exit down", map[string]bool{"direct.test": true})
}
