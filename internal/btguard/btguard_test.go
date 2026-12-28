package btguard

import (
	"strings"
	"testing"
)

// Other protocols may use the ports torrents like, so nothing may match by port, and
// nothing may be dropped without a look at the payload.
func TestRulesetMatchesContentNotPorts(t *testing.T) {
	rs := Ruleset(0)
	if strings.Contains(rs, "port") {
		t.Errorf("a rule matches by port:\n%s", rs)
	}
	drops := 0
	for _, line := range strings.Split(rs, "\n") {
		if !strings.HasSuffix(line, " drop") {
			continue
		}
		drops++
		if !strings.Contains(line, "@th,") {
			t.Errorf("drops without looking at the payload: %s", line)
		}
		if !strings.Contains(line, `iifname "awg0"`) && !strings.Contains(line, `oifname != "lo" meta skuid 0 `) {
			t.Errorf("not limited to the users' traffic: %s", line)
		}
	}
	if drops != 2*len(matches) {
		t.Errorf("%d drops, want %d", drops, 2*len(matches))
	}
}
