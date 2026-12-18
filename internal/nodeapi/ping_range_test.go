package nodeapi

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/net/icmp"
)

func TestTemporaryPing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "range")
	write := func(v string) {
		if err := os.WriteFile(path, []byte(v), 0600); err != nil {
			t.Fatal(err)
		}
	}
	check := func(want string) {
		b, err := os.ReadFile(path)
		if err != nil || string(b) != want {
			t.Fatal(string(b), err)
		}
	}
	write("1\t0\n")
	_, err := temporaryPing(path, func() (*icmp.PacketConn, error) { check("0 0\n"); return nil, os.ErrPermission })
	if err == nil {
		t.Fatal("missing error")
	}
	check("1 0\n")
	_, err = temporaryPing(path, func() (*icmp.PacketConn, error) { write("10 20"); return nil, nil })
	if err != nil {
		t.Fatal(err)
	}
	check("10 20")
	_, err = temporaryPing(path, func() (*icmp.PacketConn, error) { t.Fatal("changed admin policy"); return nil, nil })
	if err == nil {
		t.Fatal("expected refusal")
	}
	check("10 20")
}
