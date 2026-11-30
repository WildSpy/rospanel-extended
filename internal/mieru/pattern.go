package mieru

import (
	"encoding/base64"
	"fmt"

	"github.com/enfein/mieru/v3/apis/trafficpattern"
	"github.com/enfein/mieru/v3/pkg/appctl/appctlpb"
	"google.golang.org/protobuf/proto"

	"github.com/Shu1t3/rospanel-shu1t3/internal/model"
)

// A traffic pattern changes how mieru's bytes look on the wire — what a filter of
// "fully encrypted traffic" judges by — not what they mean: each side shapes what it
// sends and reads whatever the other sends, so the server's pattern and its clients'
// need not match (mieru docs/traffic-pattern.md). The panel stores one per server in
// mieru's own encoding — base64 of the TrafficPattern message, what `mieru export
// traffic-pattern` prints and what the clients read (the mierus:// link's
// traffic-pattern, mihomo's traffic-pattern) — and serves it on that server's lane.
//
// Only what the editor offers is set; mieru fills the rest itself, as it does with no
// pattern at all (conservative choices, a printable nonce among them).

var lowEntropyModes = map[int]appctlpb.LowEntropyMode{
	32: appctlpb.LowEntropyMode_LOW_ENTROPY_MODE_32,
	40: appctlpb.LowEntropyMode_LOW_ENTROPY_MODE_40,
	48: appctlpb.LowEntropyMode_LOW_ENTROPY_MODE_48,
	56: appctlpb.LowEntropyMode_LOW_ENTROPY_MODE_56,
}

var nonceTypes = map[string]appctlpb.NonceType{
	model.MieruNonceRandom:          appctlpb.NonceType_NONCE_TYPE_RANDOM,
	model.MieruNoncePrintable:       appctlpb.NonceType_NONCE_TYPE_PRINTABLE,
	model.MieruNoncePrintableSubset: appctlpb.NonceType_NONCE_TYPE_PRINTABLE_SUBSET,
}

// EncodePattern is p in mieru's encoding; "" for the zero pattern (mieru's defaults),
// so a server nobody changed hands out the links it always did.
func EncodePattern(p model.MieruPattern) (string, error) {
	if !p.Valid() {
		return "", fmt.Errorf("mieru: invalid traffic pattern %+v", p)
	}
	if p == (model.MieruPattern{}) {
		return "", nil
	}
	tp := &appctlpb.TrafficPattern{}
	if p.TCPFragment {
		tp.TcpFragment = &appctlpb.TCPFragment{Enable: proto.Bool(true)}
	}
	if t, ok := nonceTypes[p.Nonce]; ok {
		tp.Nonce = &appctlpb.NoncePattern{Type: t.Enum()}
	}
	if m, ok := lowEntropyModes[p.LowEntropy]; ok {
		tp.LowEntropy = &appctlpb.LowEntropyPattern{Mode: m.Enum()}
	}
	// Deterministic: the same choice is the same link, so clients see no change.
	b, err := proto.MarshalOptions{Deterministic: true}.Marshal(tp)
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(b), nil
}

// DecodePattern is what the editor shows for a stored pattern: the zero pattern for
// "" and for anything it cannot read.
func DecodePattern(enc string) model.MieruPattern {
	var p model.MieruPattern
	if enc == "" {
		return p
	}
	tp, err := trafficpattern.Decode(enc)
	if err != nil {
		return p
	}
	p.TCPFragment = tp.GetTcpFragment().GetEnable()
	if n := tp.GetNonce(); n != nil && n.Type != nil {
		for name, t := range nonceTypes {
			if t == n.GetType() {
				p.Nonce = name
			}
		}
	}
	if le := tp.GetLowEntropy(); le != nil && le.Mode != nil {
		for bits, m := range lowEntropyModes {
			if m == le.GetMode() {
				p.LowEntropy = bits
			}
		}
	}
	return p
}

// patternConfig is the server's traffic pattern for an encoded one ("" ⇒ mieru's
// defaults).
func patternConfig(enc string) (*trafficpattern.Config, error) {
	if enc == "" {
		return trafficpattern.NewConfig(nil)
	}
	tp, err := trafficpattern.Decode(enc)
	if err != nil {
		return nil, fmt.Errorf("mieru: traffic pattern: %w", err)
	}
	return trafficpattern.NewConfig(tp)
}
