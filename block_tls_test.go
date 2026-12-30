package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

type remoteConn struct {
	net.Conn
	remote net.Addr
}

func (c remoteConn) RemoteAddr() net.Addr { return c.remote }

func TestEnsureBlockCAAndIssueTrustedHostCertificate(t *testing.T) {
	dir := t.TempDir()
	ca, err := ensureBlockCA(dir)
	if err != nil {
		t.Fatal(err)
	}
	crt, key := blockCAPaths(dir)
	cs, err := os.Stat(crt)
	if err != nil {
		t.Fatal(err)
	}
	ks, err := os.Stat(key)
	if err != nil {
		t.Fatal(err)
	}
	if cs.Mode().Perm() != 0644 || ks.Mode().Perm() != 0600 {
		t.Fatalf("unsafe CA file modes: cert=%o key=%o", cs.Mode().Perm(), ks.Mode().Perm())
	}
	if ca.fingerprint() == "" {
		t.Fatal("missing root certificate fingerprint")
	}
	pair, err := ca.certificate("blocked.example")
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(ca.pemBytes()) {
		t.Fatal("root CA PEM did not parse")
	}
	if _, err = pair.Leaf.Verify(x509.VerifyOptions{DNSName: "blocked.example", Roots: roots, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}); err != nil {
		t.Fatalf("leaf cert does not chain to trusted CA: %v", err)
	}
	if _, err = pair.Leaf.Verify(x509.VerifyOptions{DNSName: "other.example", Roots: roots}); err == nil {
		t.Fatal("leaf cert was valid for another host")
	}
	again, err := ca.certificate("blocked.example")
	if err != nil || string(pair.Certificate[0]) != string(again.Certificate[0]) {
		t.Fatal("leaf cert cache missed")
	}
	if _, err = ca.certificate("127.0.0.1"); err == nil {
		t.Fatal("IP address accepted as a domain certificate")
	}
	ca2, err := ensureBlockCA(dir)
	if err != nil || ca.fingerprint() != ca2.fingerprint() {
		t.Fatal("CA did not persist across reload")
	}
}

func TestBlockCertificateOnlyForBlockedLANNames(t *testing.T) {
	cfg := testStore(t)
	must(t, cfg.rule(Rule{Domain: "blocked.example", Action: "block", Sub: true}))
	must(t, cfg.update(false, func(c *Config) error { c.Settings.Response = "portal"; c.Settings.HTTPSPortal = true; return nil }))
	allow, err := newACL("192.168.178.0/24")
	must(t, err)
	dns := newResolver(cfg, nil, allow)
	ca, err := ensureBlockCA(cfg.dir)
	must(t, err)
	a := &app{cfg: cfg, dns: dns}
	a.setBlockCA(ca)
	remote := remoteConn{remote: &net.TCPAddr{IP: net.ParseIP("192.168.178.20"), Port: 43210}}
	cert, err := a.blockCertificate(&tls.ClientHelloInfo{ServerName: "blocked.example", Conn: remote})
	if err != nil || cert == nil {
		t.Fatalf("blocked LAN hostname got no cert: %v", err)
	}
	if _, err = a.blockCertificate(&tls.ClientHelloInfo{ServerName: "allowed.example", Conn: remote}); err == nil {
		t.Fatal("unblocked hostname got an interception certificate")
	}
	outside := remoteConn{remote: &net.TCPAddr{IP: net.ParseIP("203.0.113.20"), Port: 43210}}
	if _, err = a.blockCertificate(&tls.ClientHelloInfo{ServerName: "blocked.example", Conn: outside}); err == nil {
		t.Fatal("client outside HD_LAN got a certificate")
	}
}

func TestHTTPSBlockPageChecksSNIAndDoesNotReflectPathOrQuery(t *testing.T) {
	cfg := testStore(t)
	must(t, cfg.rule(Rule{Domain: "blocked.example", Action: "block", Sub: true}))
	must(t, cfg.update(false, func(c *Config) error {
		c.Settings.Response = "portal"
		c.Settings.HTTPSPortal = true
		c.Settings.PortalShowReason = true
		return nil
	}))
	allow, err := newACL("192.168.178.0/24")
	must(t, err)
	dns := newResolver(cfg, nil, allow)
	dns.portalIP = net.ParseIP("192.168.178.10")
	a := &app{cfg: cfg, dns: dns, start: time.Now()}
	r := httptest.NewRequest("GET", "https://blocked.example/login?token=secret", nil)
	r.RemoteAddr = "192.168.178.20:43210"
	r.TLS = &tls.ConnectionState{ServerName: "blocked.example"}
	w := httptest.NewRecorder()
	a.blockPage(w, r)
	if w.Code != 451 || !strings.Contains(w.Body.String(), "https://blocked.example") || strings.Contains(w.Body.String(), "secret") {
		t.Fatalf("unexpected HTTPS portal response: %d %s", w.Code, w.Body.String())
	}
	r = httptest.NewRequest("GET", "https://blocked.example/", nil)
	r.RemoteAddr = "192.168.178.20:43210"
	r.TLS = &tls.ConnectionState{ServerName: "other.example"}
	w = httptest.NewRecorder()
	a.blockPage(w, r)
	if w.Code != http.StatusMisdirectedRequest {
		t.Fatalf("Host/SNI mismatch got %d", w.Code)
	}
}

func TestHTTPSBlockListenerTrustedClientRoundTrip(t *testing.T) {
	cfg := testStore(t)
	must(t, cfg.rule(Rule{Domain: "blocked.example", Action: "block", Sub: true}))
	must(t, cfg.update(false, func(c *Config) error { c.Settings.Response = "portal"; c.Settings.HTTPSPortal = true; return nil }))
	allow, err := newACL("192.168.178.0/24")
	must(t, err)
	dns := newResolver(cfg, nil, allow)
	dns.portalIP = net.ParseIP("192.168.178.10")
	ca, err := ensureBlockCA(cfg.dir)
	must(t, err)
	a := &app{cfg: cfg, dns: dns, start: time.Now()}
	a.setBlockCA(ca)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	must(t, err)
	a.startBlockTLS(listener)
	t.Cleanup(a.stopBlockTLS)
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(ca.pemBytes()) {
		t.Fatal("could not trust test root")
	}
	transport := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}, DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{Timeout: time.Second}).DialContext(ctx, network, listener.Addr().String())
	}}
	client := &http.Client{Timeout: 3 * time.Second, Transport: transport}
	defer transport.CloseIdleConnections()
	resp, err := client.Get("https://blocked.example:" + strings.Split(listener.Addr().String(), ":")[1] + "/path?private=secret")
	if err != nil {
		t.Fatalf("trusted TLS handshake failed: %v", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	must(t, err)
	if !strings.Contains(string(body), "Sorry: Je hebt geen toestemming om deze website te bezoeken.") || resp.StatusCode != http.StatusUnavailableForLegalReasons || !strings.Contains(string(body), fakeFeedName) && !strings.Contains(string(body), "Regel: blocked.example") || strings.Contains(string(body), "secret") {
		t.Fatalf("unexpected HTTPS block response: status=%d body=%s", resp.StatusCode, body)
	}
	if err := a.configureBlockTLS(false, func() error { return io.ErrUnexpectedEOF }); err == nil || a.blockTLS.Load() == nil {
		t.Fatal("failed save must leave HTTPS running")
	}
	must(t, a.configureBlockTLS(false, func() error {
		return cfg.update(false, func(c *Config) error { c.Settings.HTTPSPortal = false; return nil })
	}))
	if a.blockTLS.Load() != nil {
		t.Fatal("HTTPS still active after disabling")
	}
	rebound, err := net.Listen("tcp", listener.Addr().String())
	must(t, err)
	_ = rebound.Close()
}

func TestBlockTLSInvalidPortDoesNotSave(t *testing.T) {
	t.Setenv("HD_BLOCK_HTTPS", "127.0.0.1:8443")
	a := &app{}
	err := a.configureBlockTLS(true, func() error {
		t.Fatal("settings saved despite invalid port")
		return nil
	})
	if err == nil || a.blockTLS.Load() != nil {
		t.Fatal("expected port validation failure")
	}
}
