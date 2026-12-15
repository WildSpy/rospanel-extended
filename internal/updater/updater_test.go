package updater

import (
	"net/http"
	"reflect"
	"testing"
	"time"
)

func TestRepoConstant(t *testing.T) {
	const want = "WildSpy/rospanel-extended"
	if Repo != want {
		t.Errorf("Repo = %q, want %q", Repo, want)
	}
}

func TestIsNewer(t *testing.T) {
	tests := []struct {
		latest  string
		current string
		want    bool
	}{
		{latest: "2.10.1", current: "2.10.0", want: true},
		{latest: "2.11.0", current: "2.10.9", want: true},
		{latest: "3.0.0", current: "2.10.0", want: true},
		{latest: "v2.10.1", current: "2.10.0", want: true},
		{latest: "2.10.1", current: "v2.10.0", want: true},
		{latest: "v2.10.1", current: "v2.10.0", want: true},
		{latest: "2.10.0", current: "2.10.0", want: false},
		{latest: "v2.10.0", current: "v2.10.0", want: false},
		{latest: "2.9.1", current: "2.10.0", want: false},
		{latest: "1.0.0", current: "2.0.0", want: false},
		{latest: "2.10.0-beta.1", current: "2.10.0", want: false},
		{latest: "2.10.1-rc1", current: "2.10.0", want: true},
		{latest: "2.10.0.1", current: "2.10.0", want: true},
		{latest: "2.10", current: "2.10.0", want: false},
	}

	for _, tt := range tests {
		t.Run(tt.latest+"_vs_"+tt.current, func(t *testing.T) {
			got := IsNewer(tt.latest, tt.current)
			if got != tt.want {
				t.Errorf("IsNewer(%q, %q) = %v, want %v", tt.latest, tt.current, got, tt.want)
			}
		})
	}
}

func TestSplitVer(t *testing.T) {
	tests := []struct {
		input string
		want  []int
	}{
		{input: "2.10.1", want: []int{2, 10, 1}},
		{input: "v2.10.1", want: []int{2, 10, 1}},
		{input: "  v1.2.3-beta.1  ", want: []int{1, 2, 3}},
		{input: "v2.0.0+build123", want: []int{2, 0, 0}},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got := splitVer(tt.input)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("splitVer(%q) = %v, want %v", tt.input, got, tt.want)
			}
		})
	}
}

// A release is published before its binaries are uploaded to it; until both the
// asset and the checksums are there it cannot be installed.
func TestReleaseComplete(t *testing.T) {
	for _, tc := range []struct {
		asset, sums string
		want        bool
	}{
		{"", "", false},
		{"https://x/a", "", false},
		{"", "https://x/s", false},
		{"https://x/a", "https://x/s", true},
	} {
		r := &Release{AssetURL: tc.asset, ChecksumURL: tc.sums}
		if got := r.Complete(); got != tc.want {
			t.Errorf("Complete(%q, %q) = %v, want %v", tc.asset, tc.sums, got, tc.want)
		}
	}
}

func TestDevChannel(t *testing.T) {
	releases := []githubRelease{{TagName: "v5.18.0.9-dev", Prerelease: true}, {TagName: "v5.18.0.11-dev", Prerelease: true}, {TagName: "v5.19.0"}, {TagName: "v5.20.0.20-dev", Prerelease: true, Draft: true}, {TagName: "v5.21.0-beta", Prerelease: true}}
	r, err := newestDev(releases)
	if err != nil || r.Version != "5.18.0.11-dev" || !IsNewer(r.Version, "5.18.0") || !IsNewer("5.18.1", r.Version) || IsNewer("5.18.0", r.Version) {
		t.Fatalf("unexpected dev release %+v %v", r, err)
	}
	if _, err := newestDev(releases[2:]); err == nil {
		t.Fatal("unexpected fallback")
	}
}

func TestGitHubRateLimit(t *testing.T) {
	now := time.Unix(1700000000, 0)
	for _, tc := range []struct {
		code                    int
		remaining, reset, after string
		wait                    time.Duration
	}{
		{403, "0", "1700003600", "", time.Hour},
		{403, "1", "1700003600", "", 0},
		{403, "", "", "", 0},
		{403, "0", "invalid", "", time.Minute},
		{429, "", "", "90", 90 * time.Second},
		{403, "0", "1700000010", "120", 2 * time.Minute},
		{429, "", "", now.UTC().Add(2 * time.Minute).Format(http.TimeFormat), 2 * time.Minute},
		{200, "0", "1700003600", "", 0},
	} {
		h := http.Header{}
		h.Set("X-RateLimit-Remaining", tc.remaining)
		h.Set("X-RateLimit-Reset", tc.reset)
		h.Set("Retry-After", tc.after)
		got := githubRateLimit(tc.code, h, now)
		if tc.wait == 0 {
			if got != nil {
				t.Errorf("%+v: unexpected %v", tc, got)
			}
		} else if got == nil || !got.RetryAt.Equal(now.Add(tc.wait)) {
			t.Errorf("%+v: got %v", tc, got)
		}
	}
}
