package sub

import (
	"fmt"

	"github.com/Shu1t3/rospanel-shu1t3/internal/model"
)

// ClashCore is the mihomo core a Clash client names in its User-Agent, and what that core
// version gets — for the rule editor's preview, so an operator sees why a lane is in or
// out of a mihomo or Prizrak-Box profile.
type ClashCore struct {
	Name    string     `json:"name"`    // "mihomo" or "Prizrak-Core"
	Version string     `json:"version"` // as the client names it, e.g. "1.19.33"
	Gates   []CoreGate `json:"gates"`
}

// CoreGate is one lane a mihomo core reads only from some version on.
type CoreGate struct {
	Proto   string `json:"proto"`             // a model.SubProtoKeys key
	Variant string `json:"variant,omitempty"` // "v5"/"v6" for Snell
	Since   string `json:"since"`             // the first core version with it; "" never
	OK      bool   `json:"ok"`                // this core gets it (the same check the profile makes)
}

// clashCoreGates are the mihomo versions the clash* checks hold the lanes to, in order.
// TestClashCoreGatesMatchChecks keeps them in step with the checks themselves.
var clashCoreGates = []struct {
	proto, variant string
	since          [3]int
}{
	{model.LaneMieru, "", [3]int{1, 19, 0}},
	{model.LaneAnyTLS, "", [3]int{1, 19, 3}},
	{model.SubProtoVLESSEnc, "", [3]int{1, 19, 14}},
	{model.LaneTrustTunnel, "", [3]int{1, 19, 21}},
	{model.LaneXHTTP, "", [3]int{1, 19, 22}},
	{model.LaneReality, "", [3]int{1, 19, 22}},
	{model.LaneSnell, "v5", [3]int{1, 19, 26}},
	{model.LaneAWG, "", [3]int{1, 19, 30}},
	{model.LaneSnell, "v6", [3]int{1, 19, 34}},
}

// ClashCoreFor is the core a User-Agent names (mihomo itself, ClashMi, FlClashX,
// Prizrak-Box), nil for one that names none — a client judged by its own version.
func ClashCoreFor(userAgent string) *ClashCore {
	var m []string
	for _, re := range clashCoreREs {
		if m = re.FindStringSubmatch(userAgent); m != nil {
			break
		}
	}
	if m == nil {
		return nil
	}
	core := &ClashCore{Name: "mihomo", Version: m[1] + "." + m[2] + "." + m[3]}
	prizrak := prizrakUA.MatchString(userAgent)
	if prizrak {
		core.Name = "Prizrak-Core"
	}
	c := clashCapsFor(userAgent)
	ok := map[string]bool{
		model.LaneMieru: c.mieru, model.LaneAnyTLS: c.anytls, model.SubProtoVLESSEnc: c.vlessEnc,
		model.LaneTrustTunnel: c.trusttunnel, model.LaneXHTTP: c.xhttp, model.LaneReality: c.reality,
		model.LaneSnell + "v5": c.snell5, model.LaneAWG: c.awg, model.LaneSnell + "v6": c.snell6,
	}
	for _, g := range clashCoreGates {
		since := fmt.Sprintf("%d.%d.%d", g.since[0], g.since[1], g.since[2])
		if prizrak && g.proto == model.LaneSnell && g.variant == "v6" {
			since = "" // Prizrak-Core documents Snell v1–v5 only
		}
		core.Gates = append(core.Gates, CoreGate{Proto: g.proto, Variant: g.variant, Since: since, OK: ok[g.proto+g.variant]})
	}
	return core
}
