package rospanel

import (
	"bytes"
	"os"
	"testing"
)

func TestExtendedLogosMatch(t *testing.T) {
	want, err := os.ReadFile("docs/img/logo.svg")
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"internal/branding/default-logo.svg", "internal/sub/logo.svg", "web/src/assets/logo.svg"} {
		got, err := os.ReadFile(path)
		if err != nil {
			t.Error(err)
		} else if !bytes.Equal(got, want) {
			t.Errorf("%s differs from docs/img/logo.svg", path)
		}
	}
}
