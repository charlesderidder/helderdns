package main

import (
	"crypto/tls"
	"html"
	"net"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

func TestBlockMailDraft(t *testing.T) {
	cfg := testStore(t)
	must(t, cfg.rule(Rule{Domain: "blocked.test", Action: "block", Sub: true}))
	for _, feed := range cfg.cur.Load().Lists {
		if feed.Name == "StevenBlack · Unified" {
			must(t, cfg.publish(feed.ID, []byte("ad.twinrdengine.com\n"), 1, nil))
			break
		}
	}
	allow, err := newACL(privateLAN)
	must(t, err)
	a := &app{cfg: cfg, dns: newResolver(cfg, nil, allow)}
	a.dns.portalIP = net.ParseIP("192.0.2.44")
	for _, tc := range []struct {
		scheme string
		host   string
		show   bool
		want   string
	}{
		{"https", "blocked.test", true, "Website: https://blocked.test\r\nReden: Regel: blocked.test"},
		{"http", "blocked.test", true, "Website: http://blocked.test\r\nReden: Regel: blocked.test"},
		{"https", "blocked.test", false, "Website: https://blocked.test"},
		{"https", "ad.twinrdengine.com", true, "Website: https://ad.twinrdengine.com\r\nReden: De website staat op een blokkeerlijst.\r\nBlacklist: StevenBlack · Unified"},
		{"https", "ad.twinrdengine.com", false, "Website: https://ad.twinrdengine.com"},
	} {
		must(t, cfg.update(false, func(c *Config) error {
			c.Settings.Response = "portal"
			c.Settings.HTTPSPortal = true
			c.Settings.PortalShowReason = tc.show
			c.Settings.PortalMessage = `<a href="mailto:admin@example.org?SUBJECT=Reactie">beheerder</a>`
			return nil
		}))
		r := httptest.NewRequest("GET", tc.scheme+"://"+tc.host+"/private?token=secret", nil)
		r.RemoteAddr = "192.168.178.20:4242"
		if tc.scheme == "https" {
			r.TLS = &tls.ConnectionState{ServerName: tc.host}
		}
		w := httptest.NewRecorder()
		a.blockPage(w, r)
		_, after, _ := strings.Cut(w.Body.String(), `href="`)
		link, _, _ := strings.Cut(after, `"`)
		u, err := url.Parse(html.UnescapeString(link))
		must(t, err)
		if w.Code != 451 || u.Scheme != "mailto" || u.Opaque != "admin@example.org" || u.Query().Get("SUBJECT") != "Reactie" || u.Query().Get("body") != tc.want {
			t.Fatalf("unexpected block mail link for %s (status %d): %s", tc.host, w.Code, link)
		}
	}
}

func TestBlockMailPreservesDraftAndEncodesReason(t *testing.T) {
	body := "Reden: café &bcc=example+test #1"
	link := blockMailHref("mailto:admin@example.org?BODY=Hallo%20beheerder", body)
	u, err := url.Parse(link)
	must(t, err)
	if len(u.Query()) != 1 || strings.Contains(link, "+") || u.Query().Get("body") != "Hallo beheerder\r\n\r\n"+body {
		t.Fatal(link)
	}
}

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
