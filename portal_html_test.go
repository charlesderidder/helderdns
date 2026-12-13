package main

import (
	"net"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestSanitizedBlockHTMLKeepsBasicLayoutAndDropsActiveContent(t *testing.T) {
	input := `<section style="padding:18px;background-color:#f5f6f8;border:1px solid #d8dce3;border-radius:8px"><h2>Geblokkeerd</h2><p>Neem contact op.</p><script>alert(1)</script><img src="https://tracker.invalid/a" onerror="alert(2)"><a href="javascript:alert(3)" onclick="alert(4)">link</a></section>`
	got := sanitizedBlockHTML(input)
	for _, want := range []string{`<section`, `background-color:#f5f6f8`, `border:1px solid #d8dce3`, `<h2>Geblokkeerd</h2>`, `Neem contact op.`} {
		if !strings.Contains(got, want) {
			t.Errorf("sanitized HTML missing %q: %s", want, got)
		}
	}
	for _, forbidden := range []string{"<script", "alert(", "onerror", "onclick", "javascript:", "tracker.invalid"} {
		if strings.Contains(got, forbidden) {
			t.Errorf("unsafe content %q survived: %s", forbidden, got)
		}
	}
}

func TestPortalMessageValidationSanitizesAndAllowsHTML(t *testing.T) {
	legacy := defaults().Settings
	legacy.PortalMessage = "De website is geblokkeerd."
	if err := legacy.validate(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(legacy.PortalMessage, "background-color:#f5f6f8") {
		t.Fatal("legacy default was not upgraded to the styled sample")
	}
	s := defaults().Settings
	s.PortalMessage = `<div style="padding:12px;background-color:#f5f6f8;border:1px solid #ddd"><strong>Veilig</strong><script>alert(1)</script></div>`
	if err := s.validate(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(s.PortalMessage, `<strong>Veilig</strong>`) || strings.Contains(s.PortalMessage, "script") {
		t.Fatalf("unexpected sanitized message: %s", s.PortalMessage)
	}
	s.PortalMessage = strings.Repeat("x", 16001)
	if err := s.validate(); err == nil {
		t.Fatal("oversized HTML accepted")
	}
}

func TestFakeFeedReasonIsAlwaysShownOnBlockPage(t *testing.T) {
	cfg := testStore(t)
	var fake Feed
	for _, feed := range cfg.cur.Load().Lists {
		if feed.URL == fakeFeedURL {
			fake = feed
			break
		}
	}
	if fake.ID == "" {
		t.Fatal("default Fake feed missing")
	}
	if err := os.WriteFile(cfg.file(fake.ID), []byte("fake.example\n"), 0600); err != nil {
		t.Fatal(err)
	}
	must(t, cfg.update(true, func(c *Config) error {
		c.Settings.Response = "portal"
		c.Settings.PortalShowReason = false
		for i := range c.Lists {
			if c.Lists[i].ID == fake.ID {
				c.Lists[i].Count = 1
				c.Lists[i].Updated = time.Now().Unix()
			}
		}
		return nil
	}))
	hist, err := openHistory(cfg.dir, 7)
	must(t, err)
	t.Cleanup(hist.close)
	allow, err := newACL(privateLAN)
	must(t, err)
	dns := newResolver(cfg, hist, allow)
	dns.portalIP = net.ParseIP("192.0.2.44")
	a := &app{cfg: cfg, hist: hist, dns: dns, start: time.Now()}
	r := httptest.NewRequest("GET", "http://fake.example/", nil)
	r.RemoteAddr = "192.168.178.20:4242"
	w := httptest.NewRecorder()
	a.blockPage(w, r)
	if w.Code != 451 || !strings.Contains(w.Body.String(), fakeFeedName) {
		t.Fatalf("fake list reason missing: status=%d body=%s", w.Code, w.Body.String())
	}
}
