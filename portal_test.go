package main

import (
	"net"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestBlockPageRendersOnlyForBlockedLANHost(t *testing.T) {
	cfg := testStore(t)
	must(t, cfg.rule(Rule{Domain: "blocked.test", Action: "block", Sub: true}))
	hist, err := openHistory(cfg.dir, 7)
	must(t, err)
	t.Cleanup(hist.close)
	allow, err := newACL(privateLAN)
	must(t, err)
	dns := newResolver(cfg, hist, allow)
	dns.portalIP = net.ParseIP("192.0.2.44")
	a := &app{cfg: cfg, hist: hist, dns: dns, start: time.Now()}
	must(t, cfg.update(false, func(c *Config) error { c.Settings.Response = "portal"; return nil }))
	r := httptest.NewRequest("GET", "http://blocked.test/secret?q=one", nil)
	r.RemoteAddr = "192.168.178.20:4242"
	w := httptest.NewRecorder()
	a.blockPage(w, r)
	if w.Code != 451 {
		t.Fatalf("got HTTP %d: %s", w.Code, w.Body.String())
	}
	for _, want := range []string{"Sorry: Je hebt geen toestemming", "De website is geblokkeerd.", "http://blocked.test/secret?q=one", "Regel: blocked.test"} {
		if !strings.Contains(w.Body.String(), want) {
			t.Errorf("block page omitted %q", want)
		}
	}
	if !strings.Contains(w.Header().Get("Content-Security-Policy"), "default-src 'none'") {
		t.Fatal("block page missing restrictive CSP")
	}

	for _, tc := range []struct {
		name, host, remote string
		want               int
	}{
		{"allowed domain", "allowed.test", "192.168.178.20:4242", 404},
		{"outside LAN", "blocked.test", "203.0.113.8:4242", 403},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest("GET", "http://"+tc.host+"/", nil)
			r.RemoteAddr = tc.remote
			w := httptest.NewRecorder()
			a.blockPage(w, r)
			if w.Code != tc.want {
				t.Fatalf("got %d, want %d", w.Code, tc.want)
			}
		})
	}

	must(t, cfg.update(false, func(c *Config) error { c.Settings.PortalShowReason = false; return nil }))
	r = httptest.NewRequest("GET", "http://blocked.test/", nil)
	r.RemoteAddr = "192.168.178.20:4242"
	w = httptest.NewRecorder()
	a.blockPage(w, r)
	if strings.Contains(w.Body.String(), "Regel: blocked.test") {
		t.Fatal("hidden policy reason leaked")
	}
}

func TestPortalSettingsValidateAndMigrate(t *testing.T) {
	s := defaults().Settings
	s.Response = "portal"
	s.PortalTitle = `<script>alert(1)</script>`
	if err := s.validate(); err != nil {
		t.Fatal(err)
	}
	if len(s.PortalTitle) == 0 || s.PortalMessage == "" {
		t.Fatal("portal defaults were not populated")
	}
	s.PortalMessage = strings.Repeat("x", 16001)
	if err := s.validate(); err == nil {
		t.Fatal("oversized portal message accepted")
	}
}
