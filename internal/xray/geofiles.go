package xray

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Shu1t3/rospanel-shu1t3/internal/geo"
)

// ruleGeoFiles lists the extra databases the rules read.
func ruleGeoFiles(rules []RouteRule) []string {
	lists := make([][]string, 0, 2*len(rules))
	for _, r := range rules {
		lists = append(lists, r.Domain, r.IP)
	}
	return geo.ExtraFiles(lists...)
}

// dropMissingGeo leaves out the entries read from databases that are not in have, and a
// rule that loses a whole list of them: without its domains (or its addresses) it would
// match more than it says. A nil have is not known, and leaves out nothing. skipped are
// the databases that were wanted.
func dropMissingGeo(rules []RouteRule, have []string) (kept []RouteRule, skipped []string) {
	if have == nil {
		return rules, nil
	}
	absent := func(e string) bool {
		f := geo.FileOf(e)
		if f == "" || slices.Contains(have, f) {
			return false
		}
		if !slices.Contains(skipped, f) {
			skipped = append(skipped, f)
		}
		return true
	}
	kept = make([]RouteRule, 0, len(rules))
	for _, r := range rules {
		drop := false
		for _, list := range []*[]string{&r.Domain, &r.IP} {
			if slices.ContainsFunc(*list, absent) {
				// A copy: the list may be the stored settings' own.
				*list = slices.DeleteFunc(slices.Clone(*list), absent)
				drop = drop || len(*list) == 0
			}
		}
		if !drop {
			kept = append(kept, r)
		}
	}
	if len(skipped) > 0 {
		slices.Sort(skipped)
		log.Printf("xray: not downloaded yet: %s — the routing entries that read it are skipped", strings.Join(skipped, ", "))
	}
	return kept, skipped
}

// DropMissingGeoRaw is dropMissingGeo for a config that arrives finished, a node's:
// missing are the databases the node lacks. The config as given when it reads none of
// them, or does not parse.
func DropMissingGeoRaw(data []byte, missing []string) []byte {
	if !slices.ContainsFunc(missing, func(n string) bool { return configReads(data, n) }) {
		return data
	}
	cfg, err := decodeRaw(data)
	if err != nil {
		return data
	}
	routing, _ := cfg["routing"].(map[string]any)
	rules, _ := routing["rules"].([]any)
	absent := func(e any) bool {
		s, _ := e.(string)
		return slices.Contains(missing, geo.FileOf(s))
	}
	kept := make([]any, 0, len(rules))
	hit := false
	for _, raw := range rules {
		r, _ := raw.(map[string]any)
		drop := false
		for _, key := range []string{"domain", "ip"} {
			if list, _ := r[key].([]any); slices.ContainsFunc(list, absent) {
				list = slices.DeleteFunc(list, absent)
				r[key], hit, drop = list, true, drop || len(list) == 0
			}
		}
		if !drop {
			kept = append(kept, raw)
		}
	}
	if !hit {
		return data
	}
	routing["rules"] = kept
	out, err := json.Marshal(cfg)
	if err != nil {
		return data
	}
	log.Printf("xray: not downloaded yet: %s — the routing entries that read it are skipped", strings.Join(missing, ", "))
	return out
}

// ValidateRules asks Xray whether it can read these routing entries, on a config of
// nothing else — so what it refuses is an entry, whatever state the server is in.
func (s *Supervisor) ValidateRules(domains, ips []string) error {
	rt := &Routing{}
	addDomainRule(rt, "block", domains)
	addIPRule(rt, "block", ips)
	if len(rt.Rules) == 0 {
		return nil
	}
	data, err := json.Marshal(map[string]any{
		"outbounds": []Outbound{{Tag: "block", Protocol: "blackhole"}},
		"routing":   rt,
	})
	if err != nil {
		return err
	}
	return s.ValidateBytes(data)
}

// configReads reports whether a config reads a geo database.
func configReads(config []byte, name string) bool {
	switch name {
	case "geosite.dat":
		return bytes.Contains(config, []byte(`geosite:`))
	case "geoip.dat":
		return bytes.Contains(config, []byte(`geoip:`))
	}
	return bytes.Contains(config, []byte(":"+name+":"))
}

// CheckGeo asks Xray whether the config on disk still loads with staged in place of the
// geo database called name: a new version may lack a category the rules read, and Xray
// would not start on it. nil when it does, when nothing reads the database, and when the
// config does not load on the present ones either — that is not the new file's doing.
func (s *Supervisor) CheckGeo(name, staged string) error {
	if s == nil || s.bin == "" || s.assetDir == "" {
		return nil
	}
	config, err := os.ReadFile(s.configPath)
	if err != nil || !configReads(config, name) {
		return nil
	}
	// Named after the file, whose updates are made one at a time: what an interrupted
	// check left behind is cleared here.
	dir := filepath.Join(s.assetDir, ".check-"+name)
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	if err := os.Mkdir(dir, 0o700); err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	entries, err := os.ReadDir(s.assetDir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.Name() != name && e.Type().IsRegular() && strings.HasSuffix(e.Name(), ".dat") {
			if err := linkOrCopy(filepath.Join(s.assetDir, e.Name()), filepath.Join(dir, e.Name())); err != nil {
				return err
			}
		}
	}
	if err := linkOrCopy(staged, filepath.Join(dir, name)); err != nil {
		return err
	}
	refusal := s.testWithAssets(config, dir)
	if refusal == nil || s.testWithAssets(config, s.assetDir) != nil {
		return nil
	}
	return refusal
}

// testWithAssets runs `xray -test` on config with the geo databases of dir.
func (s *Supervisor) testWithAssets(config []byte, dir string) error {
	ctx, cancel := context.WithTimeout(context.Background(), validateTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, s.bin, "run", "-test", "-format", "json", "-c", "stdin:")
	cmd.Stdin = bytes.NewReader(config)
	cmd.Env = append(s.env(), "XRAY_LOCATION_ASSET="+dir) // the last one wins
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		return errors.New("xray took too long to read the config")
	}
	if err != nil {
		return errors.New(cleanValidationError(string(out)))
	}
	return nil
}

func linkOrCopy(from, to string) error {
	if os.Link(from, to) == nil {
		return nil
	}
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(to)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	return errors.Join(err, out.Close())
}

// ReadsGeo reports whether the config on disk reads any of these databases: whether a
// new version of one means anything to this Xray.
func (s *Supervisor) ReadsGeo(names []string) bool {
	if s == nil {
		return false
	}
	config, err := os.ReadFile(s.configPath)
	return err == nil && slices.ContainsFunc(names, func(n string) bool { return configReads(config, n) })
}

// GeoChanged tells the supervisor that these databases were replaced. Xray reads them
// only when it starts, so if its config reads one, the next Apply restarts it even
// though the config is the same.
func (s *Supervisor) GeoChanged(names []string) {
	if !s.ReadsGeo(names) {
		return
	}
	s.runMu.Lock()
	defer s.runMu.Unlock()
	s.mu.Lock()
	s.appliedCfg = nil
	s.mu.Unlock()
}
