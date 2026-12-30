package model

import "testing"

func TestDecoySiteNormalized(t *testing.T) {
	for _, c := range []struct {
		in   DecoySite
		want DecoySite
		ok   bool
	}{
		{in: DecoySite{}, ok: true},
		{in: DecoySite{Mode: "ftp"}},
		{in: DecoySite{Mode: DecoyArchive, Archive: "../../rospanel.db"}},
		{in: DecoySite{Mode: DecoyDir, Dir: "var/www"}},
		{in: DecoySite{Mode: DecoyDir, Dir: "/var/.."}},
		{in: DecoySite{Mode: DecoyDir, Dir: " /var/www/site/ "}, want: DecoySite{Mode: DecoyDir, Dir: "/var/www/site"}, ok: true},
		{in: DecoySite{Mode: DecoyProxy, Proxy: "127.0.0.1:8081"}},
		{in: DecoySite{Mode: DecoyProxy, Proxy: "file:///etc/passwd"}},
		{in: DecoySite{Mode: DecoyProxy, Proxy: "http://user:pw@127.0.0.1"}},
		{in: DecoySite{Mode: DecoyProxy, Proxy: "http://127.0.0.1:8081/"}, want: DecoySite{Mode: DecoyProxy, Proxy: "http://127.0.0.1:8081"}, ok: true},
		// Another mode's field does not get in the way: good is kept, bad is dropped.
		{in: DecoySite{Mode: DecoyDir, Dir: "/srv/a", Proxy: "http://[::1]:8081"}, want: DecoySite{Mode: DecoyDir, Dir: "/srv/a", Proxy: "http://[::1]:8081"}, ok: true},
		{in: DecoySite{Dir: "nope", Proxy: "nope"}, ok: true},
	} {
		got, err := c.in.Normalized()
		if (err == nil) != c.ok || (c.ok && got != c.want) {
			t.Errorf("%+v: got %+v, %v", c.in, got, err)
		}
	}
}
