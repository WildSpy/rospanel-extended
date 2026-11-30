package server

import (
	"bytes"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Shu1t3/rospanel-shu1t3/internal/branding"
	"github.com/Shu1t3/rospanel-shu1t3/internal/model"
)

// The device cap is told to the client in Remnawave's headers on the subscription and
// on the refusal alike: under the cap, no device named, no room for another.
func TestSubscriptionHWIDHeaders(t *testing.T) {
	t.Parallel()
	h, mgr, st := nodeAPITestServer(t)
	u := hwidUser(t, mgr, st, 2, true)
	headers := func(rec *httptest.ResponseRecorder) (active, unsupported, full bool) {
		return rec.Header().Get("X-Hwid-Active") == "true",
			rec.Header().Get("X-Hwid-Not-Supported") == "true",
			rec.Header().Get("X-Hwid-Max-Devices-Reached") == "true"
	}

	// The first device: served, under the cap, room left.
	rec := fetchSub(h, u.SubToken, "dev-a")
	if a, n, f := headers(rec); rec.Code != http.StatusOK || !a || n || f {
		t.Fatalf("first device: %d active=%v unsupported=%v full=%v", rec.Code, a, n, f)
	}
	// The second takes the last slot: served, and told there is no room for a third.
	rec = fetchSub(h, u.SubToken, "dev-b")
	if a, n, f := headers(rec); rec.Code != http.StatusOK || !a || n || !f {
		t.Fatalf("last slot: %d active=%v unsupported=%v full=%v", rec.Code, a, n, f)
	}
	// A third is refused, and the refusal says why.
	rec = fetchSub(h, u.SubToken, "dev-c")
	if a, n, f := headers(rec); rec.Code != http.StatusForbidden || !a || n || !f {
		t.Fatalf("over the cap: %d active=%v unsupported=%v full=%v", rec.Code, a, n, f)
	}
	// A client that names no device, with an id required: refused as unidentified.
	rec = fetchSub(h, u.SubToken, "")
	if a, n, _ := headers(rec); rec.Code != http.StatusForbidden || !a || !n {
		t.Fatalf("no id: %d active=%v unsupported=%v", rec.Code, a, n)
	}
}

func TestSetHWIDHeadersOff(t *testing.T) {
	t.Parallel()
	rec := httptest.NewRecorder()
	setHWIDHeaders(rec, &model.Settings{}, "", 0, 0)
	for _, k := range []string{"X-Hwid-Active", "X-Hwid-Not-Supported", "X-Hwid-Max-Devices-Reached"} {
		if v := rec.Header().Get(k); v != "" {
			t.Errorf("cap off, %s = %q", k, v)
		}
	}
}

// The move goes out as Prizrak-Box's new-url beside Happ's moved-permanently-to; the
// renewal page only while the panel takes payments on a page the user can reach.
func TestSubHeadersMoveAndRenew(t *testing.T) {
	t.Parallel()
	u := model.User{SubToken: "tok123"}
	set := &model.Settings{Host: "vpn.example.com", SubMovedTo: "https://new.example.com/sub/{token}",
		SubPageEnabled: true}
	rec := httptest.NewRecorder()
	setSubHeaders(rec, u, set, "")
	if got := rec.Header().Get("new-url"); got != "https://new.example.com/sub/tok123" {
		t.Errorf("new-url = %q", got)
	}
	if got := rec.Header().Get("Subscription-Renew-Url"); got != "" {
		t.Errorf("renew URL without billing: %q", got)
	}

	set.BillingEnabled = true
	rec = httptest.NewRecorder()
	setSubHeaders(rec, u, set, "")
	if got := rec.Header().Get("Subscription-Renew-Url"); got != "https://vpn.example.com/sub/tok123#renew" {
		t.Errorf("Subscription-Renew-Url = %q", got)
	}

	set.SubPageEnabled = false
	rec = httptest.NewRecorder()
	setSubHeaders(rec, u, set, "")
	if got := rec.Header().Get("Subscription-Renew-Url"); got != "" {
		t.Errorf("renew URL with no page to open: %q", got)
	}
}

// The reminders follow the operator's user notices and are sent only to a user with a
// term or a quota to run out of.
func TestSubHeadersNotify(t *testing.T) {
	t.Parallel()
	limited := model.User{SubToken: "t", ExpireAt: time.Now().Add(30 * 24 * time.Hour).Unix(), DataLimit: 10 << 30}
	cases := []struct {
		name           string
		events         int64
		days           int
		u              model.User
		expire, quotas string
	}{
		{"all on (the default)", -1, 5, limited, "5", "80,100"},
		{"horizon clamped", -1, 0, limited, "1", "80,100"},
		{"only running low", model.UserNotifyTrafficLow, 3, limited, "", "80"},
		{"only used up", model.UserNotifyLimited | model.UserNotifyExpiring, 3, limited, "3", "100"},
		{"all off", 0, 3, limited, "", ""},
		{"no term, no quota", -1, 3, model.User{SubToken: "t"}, "", ""},
	}
	for _, c := range cases {
		rec := httptest.NewRecorder()
		setSubHeaders(rec, c.u, &model.Settings{TGUserEvents: c.events, TGUserExpiringDays: c.days}, "")
		if got := rec.Header().Get("Notify-Expire-Days"); got != c.expire {
			t.Errorf("%s: Notify-Expire-Days = %q, want %q", c.name, got, c.expire)
		}
		if got := rec.Header().Get("Notify-Traffic-Percent"); got != c.quotas {
			t.Errorf("%s: Notify-Traffic-Percent = %q, want %q", c.name, got, c.quotas)
		}
	}
}

// The operator's own PNG logo is offered by URL, and that URL serves it; the built-in
// mark and a JPEG are not offered.
func TestSubscriptionProfileLogo(t *testing.T) {
	t.Parallel()
	h, mgr, _ := nodeAPITestServer(t)
	rt := h.(*Router)
	u, err := mgr.CreateUser(t.Context(), "logo", 0, 0)
	if err != nil {
		t.Fatalf("create user: %v", err)
	}
	logoHeader := func() string { return fetchSubUA(h, u.SubToken, "prizrak-box/1.0.21").Header().Get("Profile-Logo") }

	if got := logoHeader(); got != "" {
		t.Fatalf("built-in mark offered: %q", got)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	if err := branding.SaveLogo(rt.dataDir, &buf); err != nil {
		t.Fatalf("save logo: %v", err)
	}
	got := logoHeader()
	if !strings.HasSuffix(got, "/"+u.SubToken+"/logo.png") {
		t.Fatalf("Profile-Logo = %q", got)
	}
	img := httptest.NewRecorder()
	h.ServeHTTP(img, httptest.NewRequest(http.MethodGet, "/sub/"+u.SubToken+"/logo.png", nil))
	if img.Code != http.StatusOK || img.Header().Get("Content-Type") != "image/png" {
		t.Errorf("logo.png: %d %s", img.Code, img.Header().Get("Content-Type"))
	}
}
