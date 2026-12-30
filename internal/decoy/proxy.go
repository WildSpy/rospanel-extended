package decoy

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"net/http/httputil"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/Shu1t3/rospanel-shu1t3/internal/auth"
	"github.com/Shu1t3/rospanel-shu1t3/internal/model"
)

// proxyCheckEvery is how long an answer about a site that is down holds before it is
// asked again.
const proxyCheckEvery = 20 * time.Second

// proxyVia marks this process's own proxied requests (the Via header), so an address that
// leads back to this server is recognised instead of being followed round and round.
var proxyVia = sync.OnceValue(func() string {
	token, err := auth.RandomToken()
	if err != nil {
		return "1.1 Caddy"
	}
	return "1.1 " + strings.ToLower(token[:12])
})

// proxySite hands every request to the operator's own web server — a site with PHP and a
// database, which stays entirely theirs. The visitor's Host goes along, and the address
// and scheme they came with in the usual X-Forwarded headers.
//
// A site that is down is a 502 with no body, which is Caddy's own answer: falling back
// to a template would swap the whole site for another at every restart of the backend.
type proxySite struct {
	target *url.URL
	rp     *httputil.ReverseProxy

	mu       sync.Mutex
	problem  *model.DecoyProblem
	checked  time.Time
	checking chan struct{} // closed when the check in flight is done; nil when none is
}

func newProxy(raw string) (*proxySite, error) {
	target, err := url.Parse(raw)
	if err != nil {
		return nil, err
	}
	p := &proxySite{target: target}
	p.rp = &httputil.ReverseProxy{
		Rewrite:        p.rewrite,
		ModifyResponse: p.modify,
		ErrorHandler:   p.fail,
		Transport:      proxyTransport(target),
	}
	p.mu.Lock()
	p.check()
	p.mu.Unlock()
	return p, nil
}

func proxyTransport(target *url.URL) *http.Transport {
	dialer := &net.Dialer{Timeout: 5 * time.Second, Control: refuseLinkLocal}
	t := &http.Transport{
		Proxy:                 nil, // never the environment's
		DialContext:           dialer.DialContext,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 2 * time.Minute,
		MaxIdleConnsPerHost:   32,
		IdleConnTimeout:       90 * time.Second,
		DisableCompression:    true, // the visitor's Accept-Encoding is passed on as it is
	}
	// A web server on this same machine has nobody's certificate, and there is no
	// network in between to check it for.
	if ip := net.ParseIP(target.Hostname()); target.Hostname() == "localhost" || (ip != nil && ip.IsLoopback()) {
		t.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} //nolint:gosec // loopback only
	}
	return t
}

// refuseLinkLocal keeps the public site away from the link-local range, where clouds keep
// the machine's own credentials (169.254.169.254).
func refuseLinkLocal(_, address string, _ syscall.RawConn) error {
	ap, err := netip.ParseAddrPort(address)
	if err != nil {
		return err
	}
	if ap.Addr().Unmap().IsLinkLocalUnicast() {
		return errors.New("link-local address refused")
	}
	return nil
}

func (p *proxySite) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodConnect {
		w.Header().Set("Server", ServerName)
		emptyAnswer(w, http.StatusMethodNotAllowed)
		return
	}
	for _, via := range r.Header.Values("Via") {
		if strings.Contains(via, proxyVia()) {
			p.fail(w, r, errors.New("the address leads back to this server"))
			return
		}
	}
	p.rp.ServeHTTP(w, r)
}

func (p *proxySite) rewrite(pr *httputil.ProxyRequest) {
	pr.SetURL(p.target)
	pr.Out.Host = pr.In.Host
	pr.SetXForwarded()
	// TLS ended in Xray: the request is plain here, the visitor's was not.
	pr.Out.Header.Set("X-Forwarded-Proto", "https")
	pr.Out.Header.Del("X-Real-Ip")
	if ip, _, err := net.SplitHostPort(pr.In.RemoteAddr); err == nil {
		pr.Out.Header.Set("X-Real-Ip", ip)
	}
	pr.Out.Header.Add("Via", proxyVia())
}

func (p *proxySite) modify(resp *http.Response) error {
	p.note(nil)
	resp.Header.Set("Server", ServerName)
	// An HTTP/3 offer locks a browser out of the panel (see h3.go).
	resp.Header.Del("Alt-Svc")
	// A redirect to the address the site knows itself by would show it to the visitor.
	if loc, err := url.Parse(resp.Header.Get("Location")); err == nil && loc.Host != "" && strings.EqualFold(loc.Host, p.target.Host) {
		loc.Scheme, loc.Host = "", ""
		if loc.Path == "" {
			loc.Path = "/"
		}
		resp.Header.Set("Location", loc.String())
	}
	return nil
}

func (p *proxySite) fail(w http.ResponseWriter, r *http.Request, err error) {
	if r.Context().Err() == nil { // not the visitor hanging up
		p.note(err)
	}
	w.Header().Set("Server", ServerName)
	emptyAnswer(w, http.StatusBadGateway)
}

// note records how the site last answered; nil is well.
func (p *proxySite) note(err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.checked, p.problem = time.Now(), nil
	if err != nil {
		p.problem = &model.DecoyProblem{Code: "proxy", Detail: err.Error()}
	}
}

// check asks the site for its front page in the background; any answer will do. Called
// with mu held.
func (p *proxySite) check() {
	if p.checking != nil {
		return
	}
	done := make(chan struct{})
	p.checking = done
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.target.String()+"/", nil)
		if err == nil {
			var resp *http.Response
			if resp, err = p.rp.Transport.RoundTrip(req); err == nil {
				_ = resp.Body.Close()
			}
		}
		p.note(err)
		p.mu.Lock()
		p.checking = nil
		p.mu.Unlock()
		close(done)
	}()
}

// Problem is the last failure to reach the site. It waits, briefly, for the check that
// a new site starts with.
func (p *proxySite) Problem() *model.DecoyProblem {
	p.mu.Lock()
	first := p.checked.IsZero()
	if p.problem != nil && time.Since(p.checked) > proxyCheckEvery {
		p.check()
	}
	wait := p.checking
	p.mu.Unlock()
	if first && wait != nil {
		select {
		case <-wait:
		case <-time.After(2 * time.Second):
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.problem
}
