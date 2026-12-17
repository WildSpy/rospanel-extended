package nodeapi

import (
	"strings"
	"testing"
)

func TestListenerStatus(t *testing.T) {
	ports := map[int]bool{443: false, 8443: false, 80: false}
	input := "sl local_address rem_address st\n0: 00000000:01BB 0:0 0A\n1: 0100007F:20FB 0:0 0A\n2: 00000000:0050 0:0 01\n"
	if !readListeners(strings.NewReader(input), "0A", ports) || !ports[443] || ports[8443] || ports[80] {
		t.Fatal(ports)
	}
	if readListeners(strings.NewReader(""), "0A", ports) {
		t.Fatal("empty procfs reported as complete")
	}
}
