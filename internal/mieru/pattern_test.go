package mieru

import (
	"testing"

	"github.com/enfein/mieru/v3/apis/trafficpattern"
	"github.com/enfein/mieru/v3/pkg/appctl"
	"github.com/enfein/mieru/v3/pkg/appctl/appctlpb"

	"github.com/Shu1t3/rospanel-shu1t3/internal/link"
	"github.com/Shu1t3/rospanel-shu1t3/internal/model"
)

// What the editor offers reads back as it was set, in mieru's own decoder too, and
// the same choice is always the same string (so the links do not change by themselves).
func TestPatternRoundTrip(t *testing.T) {
	for _, p := range []model.MieruPattern{
		{LowEntropy: 32},
		{LowEntropy: 56, TCPFragment: true},
		{Nonce: model.MieruNoncePrintable},
		{Nonce: model.MieruNonceRandom, LowEntropy: 40},
		{Nonce: model.MieruNoncePrintableSubset, LowEntropy: 48, TCPFragment: true},
	} {
		enc, err := EncodePattern(p)
		if err != nil || enc == "" {
			t.Fatalf("%+v: %q, %v", p, enc, err)
		}
		if again, _ := EncodePattern(p); again != enc {
			t.Fatalf("%+v: %q then %q", p, enc, again)
		}
		if got := DecodePattern(enc); got != p {
			t.Fatalf("%+v came back as %+v", p, got)
		}
		tp, err := trafficpattern.Decode(enc)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := trafficpattern.NewConfig(tp); err != nil {
			t.Fatalf("%+v: mieru refuses it: %v", p, err)
		}
		if _, err := patternConfig(enc); err != nil {
			t.Fatal(err)
		}
	}
}

// The zero pattern is no pattern: a server nobody changed keeps its links as they were.
func TestPatternDefaultIsEmpty(t *testing.T) {
	if enc, err := EncodePattern(model.MieruPattern{}); enc != "" || err != nil {
		t.Fatalf("%q, %v", enc, err)
	}
	if p := DecodePattern(""); p != (model.MieruPattern{}) {
		t.Fatalf("%+v", p)
	}
	if p := DecodePattern("not base64!"); p != (model.MieruPattern{}) {
		t.Fatalf("garbage read as %+v", p)
	}
}

// mieru's own parser reads the panel's link — udp=1 and all — with the pattern in it.
func TestPatternInLinkParsesInMieru(t *testing.T) {
	enc, _ := EncodePattern(model.MieruPattern{LowEntropy: 48, Nonce: model.MieruNoncePrintable})
	set := &model.Settings{Host: "vpn.example.com", MieruEnabled: true, MieruPort: 34567, MieruPattern: enc}
	p, err := appctl.URLToClientProfile(link.Mieru(model.User{ID: 7, UUID: "11111111-2222-3333-4444-555555555555"}, set))
	if err != nil {
		t.Fatal(err)
	}
	if p.GetUser().GetName() != "u7" || len(p.GetServers()) != 1 ||
		p.GetServers()[0].GetPortBindings()[0].GetPort() != 34567 ||
		p.GetTrafficPattern().GetLowEntropy().GetMode() != appctlpb.LowEntropyMode_LOW_ENTROPY_MODE_48 ||
		p.GetTrafficPattern().GetNonce().GetType() != appctlpb.NonceType_NONCE_TYPE_PRINTABLE {
		t.Fatalf("mieru read %v", p)
	}
}

func TestPatternInvalid(t *testing.T) {
	for _, p := range []model.MieruPattern{{LowEntropy: 33}, {LowEntropy: -1}, {Nonce: "fixed"}} {
		if _, err := EncodePattern(p); err == nil {
			t.Errorf("%+v accepted", p)
		}
	}
}

// Low entropy as set reaches the effective pattern the server sends with; mieru does
// not turn it on by itself.
func TestPatternLowEntropyEffective(t *testing.T) {
	enc, _ := EncodePattern(model.MieruPattern{LowEntropy: 32})
	c, err := patternConfig(enc)
	if err != nil {
		t.Fatal(err)
	}
	if m := c.Effective().GetLowEntropy().GetMode(); m != appctlpb.LowEntropyMode_LOW_ENTROPY_MODE_32 {
		t.Fatalf("effective mode %v", m)
	}
	c, err = patternConfig("")
	if err != nil {
		t.Fatal(err)
	}
	if m := c.Effective().GetLowEntropy().GetMode(); m != appctlpb.LowEntropyMode_LOW_ENTROPY_MODE_OFF {
		t.Fatalf("default mode %v", m)
	}
}
