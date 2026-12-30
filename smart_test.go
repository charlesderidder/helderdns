package main

import (
	"crypto/tls"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/miekg/dns"
)

func TestSmartBlocking(t *testing.T) {
	cfg := testStore(t)
	lists := cfg.cur.Load().Lists
	must(t, cfg.publish(lists[0].ID, []byte("ads.example\nshared.example\n"), 2, nil))
	must(t, cfg.publish(lists[1].ID, []byte("shared.example\n"), 1, nil))
	allow, err := newACL(privateLAN)
	must(t, err)
	r := newResolver(cfg, nil, allow)
	r.portalIP = net.ParseIP("192.168.178.83")
	a := &app{cfg: cfg, dns: r}
	ca, err := ensureBlockCA(cfg.dir)
	must(t, err)
	a.setBlockCA(ca)
	const client = "192.168.178.20"
	remote := remoteConn{remote: &net.TCPAddr{IP: net.ParseIP(client), Port: 43210}}
	check := func(host string, portal bool) {
		t.Helper()
		for _, typ := range []uint16{dns.TypeA, dns.TypeAAAA, dns.TypeHTTPS, dns.TypeSVCB} {
			m, event := r.answer(new(dns.Msg).SetQuestion(host+".", typ), client)
			if event.Status != "blocked" || event.Reason == "" {
				t.Fatalf("missing block event for %s: %+v", host, event)
			}
			if !portal {
				if m.Rcode != dns.RcodeNameError || len(m.Answer) != 0 {
					t.Fatalf("expected silent block: %v", m)
				}
			} else if m.Rcode != dns.RcodeSuccess || (typ == dns.TypeA && (len(m.Answer) != 1 || !m.Answer[0].(*dns.A).A.Equal(r.portalIP))) || (typ != dns.TypeA && len(m.Answer) != 0) {
				t.Fatalf("unexpected portal answer: %v", m)
			}
		}
		req := httptest.NewRequest("GET", "http://"+host+"/", nil)
		req.RemoteAddr = remote.RemoteAddr().String()
		w := httptest.NewRecorder()
		a.blockPage(w, req)
		if (portal && w.Code != http.StatusUnavailableForLegalReasons) || (!portal && w.Code != http.StatusNotFound) {
			t.Fatalf("unexpected HTTP status for %s: %d", host, w.Code)
		}
		cert, err := a.blockCertificate(&tls.ClientHelloInfo{ServerName: host, Conn: remote})
		if (err == nil) != portal || (cert != nil) != portal {
			t.Fatalf("unexpected TLS decision for %s: %v", host, err)
		}
	}
	setMode := func(mode string) {
		t.Helper()
		must(t, cfg.update(false, func(c *Config) error {
			c.Settings.Response = mode
			c.Settings.HTTPSPortal = true
			return c.Settings.validate()
		}))
	}
	setMode("portal")
	check("ads.example", true)
	setMode("smart")
	check("ads.example", false)
	check("sub.ads.example", false)
	check("shared.example", true)
	must(t, cfg.setFeedResponse(lists[1].ID, "nxdomain"))
	check("shared.example", false)
	must(t, cfg.setFeedResponse(lists[0].ID, "portal"))
	check("ads.example", true)
	must(t, cfg.setFeedResponse(lists[0].ID, ""))
	if cfg.setFeedResponse(lists[0].ID, "invalid") == nil {
		t.Fatal("invalid feed response accepted")
	}
	check("ads.example", false)
	must(t, cfg.rule(Rule{Domain: "ads.example", Action: "block", Sub: true}))
	check("sub.ads.example", true)
	setMode("portal")
	check("shared.example", true)
}
