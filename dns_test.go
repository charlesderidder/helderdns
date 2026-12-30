package main

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/miekg/dns"
)

func testStore(t *testing.T) *store {
	t.Helper()
	s, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return s
}
func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
func TestRulesAndSnapshots(t *testing.T) {
	s := testStore(t)
	id := s.cur.Load().Lists[1].ID
	must(t, s.publish(id, []byte("ongewenst.test\n"), 1, nil))
	const ip = "192.168.2.5"
	assert := func(d, x, want string, security bool) {
		t.Helper()
		got := s.cur.Load().check(d, x)
		if got.Action != want || got.Security != security {
			t.Errorf("%s, %s: %#v, expected %s, danger: %v", d, x, got, want, security)
		}
	}
	assert("x.ongewenst.test", ip, "block", true)
	assert("nietongewenst.test", ip, "pass", false)
	old := s.cur.Load()
	must(t, s.rule(Rule{Domain: "Ongewenst.Test.", Sub: true, Action: "allow"}))
	assert("x.ongewenst.test", ip, "allow", false)
	must(t, s.rule(Rule{Domain: "x.ongewenst.test", Action: "block"}))
	assert("x.ongewenst.test", ip, "block", false)
	assert("y.x.ongewenst.test", ip, "allow", false)
	must(t, s.rule(Rule{Client: ip, Domain: "ongewenst.test", Sub: true, Action: "allow"}))
	assert("x.ongewenst.test", ip, "allow", false)
	assert("x.ongewenst.test", "192.168.2.6", "block", false)
	if !old.check("x.ongewenst.test", ip).Security {
		t.Fatal("immutable state was modified")
	}
	must(t, s.profile(ip, Client{Name: "TV", Kind: "tv", Bypass: true}))
	assert("blokkeer.helderdns.test", ip, "allow", false)
	must(t, s.update(false, func(c *Config) error { c.PausedUntil = time.Now().Unix() + 60; return nil }))
	assert("blokkeer.helderdns.test", "", "allow", false)
	loaded, err := openStore(s.dir)
	must(t, err)
	if loaded.cur.Load().Clients[ip].Name != "TV" || !loaded.cur.Load().byName["ongewenst.test"].Security {
		t.Fatal("failed to persist settings/list")
	}
	for _, invalid := range []string{"http://wrong.test", "a..b", "foo.test/path", "*.wild.test", "127.0.0.1", "x\x00.test", "single", "host.test:80"} {
		if _, err = normalizeName(invalid); err == nil {
			t.Errorf("accepted %q", invalid)
		}
	}
	d, err := normalizeName("Bücher.example")
	must(t, err)
	if d != "xn--bcher-kva.example" {
		t.Error(d)
	}
}
func TestFeedToggleQueue(t *testing.T) {
	cfg := testStore(t)
	a := &app{cfg: cfg, refresh: make(chan struct{}, 1)}
	lists := cfg.cur.Load().Lists
	first, second := lists[0].ID, lists[1].ID
	a.queueFeeds(second, true)
	a.queueFeeds(second, true)
	if status := a.feeds.status(); len(status) != 1 || status[second] != "queued" {
		t.Fatalf("one toggle should only queue its own list: %v", status)
	}
	l, ok := a.nextFeed()
	if !ok || l.ID != second || a.feeds.status()[second] != "scanning" {
		t.Fatal("expected second list to be scanned")
	}
	a.queueFeeds(second, true)
	if _, ok := a.nextFeed(); ok || len(a.feeds.status()) != 0 {
		t.Fatal("active scan was duplicated or not cleared")
	}
	a.requestRefresh()
	a.queueFeeds(second, true)
	if l, ok := a.nextFeed(); !ok || l.ID != second {
		t.Fatal("newly enabled list should precede background updates")
	}
	must(t, cfg.toggleFeed(first, false))
	a.queueFeeds(first, true)
	if a.feeds.status()[first] != "" {
		t.Fatal("disabled list still queued")
	}
}

func TestFeedParsingAndFailure(t *testing.T) {
	data, n, err := parseFeed(strings.NewReader("# Comment\n0.0.0.0 BLOCK.example trailing.test # comment\n127.0.0.1 localhost\n::1 block.example\n||track.example^\n@@||ok.test^\n!test\nsub.test\n*.ignored.test\n"))
	must(t, err)
	if n != 4 || string(data) != "block.example\ntrailing.test\ntrack.example\nsub.test\n" {
		t.Fatalf("unexpected feed %q", data)
	}
	if _, _, err := parseFeed(strings.NewReader("<html>missing</html>")); err == nil {
		t.Error("accepted empty feed")
	}
	s := testStore(t)
	id := s.cur.Load().Lists[0].ID
	must(t, s.publish(id, data, n, nil))
	must(t, s.publish(id, nil, 0, errors.New("offline")))
	if s.cur.Load().check("track.example", "").Action != "block" || s.cur.Load().Lists[0].Error != "offline" {
		t.Fatal("last known-good list lost")
	}
	must(t, s.toggleFeed(id, false))
	if len(s.cur.Load().byName) != 0 {
		t.Fatal("list still active")
	}
	must(t, s.toggleFeed(id, true))
	must(t, s.remove("list", id))
	if len(s.cur.Load().byName) != 0 {
		t.Error("list not removed")
	}
}
func TestNetworks(t *testing.T) {
	allowed, err := newACL(privateLAN)
	must(t, err)
	for _, ip := range []string{"192.168.178.1", "127.0.0.1", "::1"} {
		addr := netip.MustParseAddr(ip)
		if !allowed.allows(addr) || publicIP(addr) {
			t.Error(ip)
		}
	}
	for _, ip := range []string{"192.0.2.1", "100.64.6.1", "::ffff:127.0.0.1", "169.254.169.254", "2001:db8::1", "64:ff9b::1"} {
		if publicIP(netip.MustParseAddr(ip)) {
			t.Error(ip)
		}
	}
	if allowed.allows(netip.MustParseAddr("1.1.1.1")) {
		t.Fatal("public DNS access allowed")
	}
	if _, err = newACL("0.0.0.0/0"); err == nil {
		t.Fatal("open resolver ACL accepted")
	}
	for _, raw := range []string{"file:///etc/hosts", "http://example.org/test", "https://example.org:9443/test", "https://localhost/test", "https://127.0.0.1/", "https://u@example.org/list"} {
		if validateFeedURL(raw) == nil {
			t.Error(raw)
		}
	}
	for _, l := range defaults().Lists {
		must(t, validateFeedURL(l.URL))
	}
	c := defaults().Settings
	c.Upstream = "custom"
	c.Custom = "127.0.0.1"
	if c.validate() == nil {
		t.Error("loop accepted")
	}
}
func TestCacheAgingAndGeneration(t *testing.T) {
	r := new(dns.Msg).SetQuestion("cache.test.", dns.TypeA)
	m := ipAnswer(r, net.ParseIP("192.0.2.9"), 30)
	var c dnsCache
	c.clear()
	gen := c.generation.Load()
	c.put("a", m, gen)
	x := c.items["a"].Value.(*entry)
	x.at = time.Now().Add(-10 * time.Second)
	hit := c.get("a")
	if hit == nil || hit.Answer[0].Header().Ttl != 20 {
		t.Fatalf("wrong ttl: %v", hit)
	}
	hit.Answer[0].Header().Ttl = 0
	if c.get("a").Answer[0].Header().Ttl == 0 {
		t.Fatal("copy was shallow")
	}
	x.at = time.Now().Add(-time.Minute)
	if c.get("a") != nil {
		t.Error("expired hit")
	}
	neg := new(dns.Msg).SetRcode(r, dns.RcodeNameError)
	c.put("negative", neg, gen)
	if c.count() != 0 {
		t.Fatal("cached negative without SOA")
	}
	neg.Ns = []dns.RR{&dns.SOA{Hdr: dns.RR_Header{Rrtype: dns.TypeSOA, Ttl: 60}, Minttl: 3}}
	c.put("negative", neg, gen)
	if c.items["negative"].Value.(*entry).ttl != 3 {
		t.Fatal("negative ttl not respected")
	}
	c.clear()
	c.put("a", m, gen)
	if c.count() != 0 {
		t.Fatal("old response repopulated cache")
	}
}

// Real UDP/TCP sockets on loopback. Neither the forwarder nor its fake
// upstream uses an Internet service or a privileged port in these tests.
func dnsPair(t *testing.T, h dns.Handler) string {
	t.Helper()
	tcp, err := net.Listen("tcp4", "127.0.0.1:0")
	must(t, err)
	address := tcp.Addr().String()
	udp, err := net.ListenPacket("udp4", address)
	must(t, err)
	for _, srv := range []*dns.Server{{Net: "tcp", Listener: tcp, Handler: h}, {Net: "udp", PacketConn: udp, Handler: h, UDPSize: 4096}} {
		ready := make(chan struct{})
		end := make(chan error, 1)
		srv.NotifyStartedFunc = func() { close(ready) }
		go func() { end <- srv.ActivateAndServe() }()
		select {
		case <-ready:
		case err := <-end:
			t.Fatal(err)
		case <-time.After(3 * time.Second):
			t.Fatal("timeout starting DNS server")
		}
		t.Cleanup(func() {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			must(t, srv.ShutdownContext(ctx))
			must(t, <-end)
		})
	}
	return address
}
func TestEndToEndDNS(t *testing.T) {
	var requests atomic.Int32
	up := dnsPair(t, dns.HandlerFunc(func(w dns.ResponseWriter, q *dns.Msg) {
		requests.Add(1)
		if opt := q.IsEdns0(); opt != nil && len(opt.Option) > 0 {
			t.Error("client EDNS options not stripped")
		}
		r := new(dns.Msg).SetReply(q)
		r.RecursionAvailable = true
		if w.RemoteAddr().Network() == "udp" {
			r.Truncated = true
		} else {
			r.Answer = []dns.RR{&dns.CNAME{Hdr: dns.RR_Header{Name: q.Question[0].Name, Rrtype: dns.TypeCNAME, Class: dns.ClassINET, Ttl: 120}, Target: "cdn.hidden.test."}, &dns.A{Hdr: dns.RR_Header{Name: "cdn.hidden.test.", Rrtype: dns.TypeA, Class: dns.ClassINET, Ttl: 60}, A: net.ParseIP("192.0.2.1")}}
		}
		if err := w.WriteMsg(r); err != nil {
			t.Error(err)
		}
	}))
	original := providers["quad9"]
	providers["quad9"] = provider{"local-test", "", []string{up}}
	defer func() { providers["quad9"] = original }()
	s := testStore(t)
	if s.cur.Load().Settings.Response != "portal" {
		t.Fatal("new installations should default to the HTTP block page")
	}
	must(t, s.update(false, func(c *Config) error { c.Settings.Response = "nxdomain"; return nil }))
	h, err := openHistory(s.dir, 7)
	must(t, err)
	t.Cleanup(h.close)
	allow, err := newACL(privateLAN)
	must(t, err)
	resolver := newResolver(s, h, allow)
	proxy := dnsPair(t, resolver)
	query := func(network, name string, typ uint16, rcode int) *dns.Msg {
		t.Helper()
		cl := dns.Client{Net: network, Timeout: 3 * time.Second}
		q := new(dns.Msg).SetQuestion(name, typ)
		q.SetEdns0(1232, false)
		q.IsEdns0().Option = []dns.EDNS0{&dns.EDNS0_PADDING{Padding: make([]byte, 20)}}
		m, _, err := cl.Exchange(q, proxy)
		must(t, err)
		if m.Id != q.Id || m.Rcode != rcode || m.Question[0] != q.Question[0] {
			t.Fatalf("bad response: %v", m)
		}
		return m
	}
	for _, n := range []string{"udp", "tcp"} {
		m := query(n, "controle.helderdns.test.", dns.TypeA, 0)
		if len(m.Answer) != 1 || m.Answer[0].(*dns.A).A.String() != "192.0.2.53" {
			t.Fatal(m)
		}
		query(n, "blokkeer.helderdns.test.", dns.TypeA, dns.RcodeNameError)
		query(n, "controle.helderdns.test.", dns.TypeANY, dns.RcodeRefused)
	}
	if requests.Load() != 0 {
		t.Fatal("blocked or local data left resolver")
	}
	m := query("udp", "Mixed.Test.", dns.TypeA, 0)
	if m.Truncated || len(m.Answer) != 2 {
		t.Fatal("UDP -> TCP fallback failed")
	}
	query("tcp", "mixed.test.", dns.TypeA, 0)
	id := s.cur.Load().Lists[1].ID
	must(t, s.publish(id, []byte("hidden.test\n"), 1, nil))
	query("udp", "mixed.test.", dns.TypeA, dns.RcodeNameError)
	must(t, s.rule(Rule{Domain: "mixed.test", Action: "allow", Client: "127.0.0.1"}))
	query("udp", "mixed.test.", dns.TypeA, 0)
	if requests.Load() != 2 {
		t.Errorf("unexpected upstream requests: %d", requests.Load())
	}
	must(t, s.update(false, func(c *Config) error { c.Settings.Response = "zero"; return nil }))
	m = query("tcp", "ads.hidden.test.", dns.TypeAAAA, 0)
	if len(m.Answer) != 1 || !m.Answer[0].(*dns.AAAA).AAAA.IsUnspecified() {
		t.Fatal("expected ::")
	}
	resolver.portalIP = net.ParseIP("192.0.2.44")
	must(t, s.update(false, func(c *Config) error { c.Settings.Response = "portal"; return nil }))
	m = query("udp", "ads.hidden.test.", dns.TypeA, 0)
	if len(m.Answer) != 1 || m.Answer[0].(*dns.A).A.String() != "192.0.2.44" {
		t.Fatalf("portal sinkhole answer: %v", m.Answer)
	}
	m = query("tcp", "ads.hidden.test.", dns.TypeAAAA, 0)
	if len(m.Answer) != 0 {
		t.Fatalf("portal mode must return NODATA for AAAA: %v", m.Answer)
	}
	must(t, h.cleanup(false))
	stats, err := h.stats(context.Background(), parseFilter(nil))
	must(t, err)
	if stats.Summary.N < 8 || stats.Summary.Risk < 1 || stats.Summary.Cached < 1 || stats.Summary.Local != 2 {
		t.Errorf("unexpected stats: %+v", stats.Summary)
	}
	must(t, s.rule(Rule{Domain: "facebook.com", Action: "block", Sub: true}))
	before := requests.Load()
	for _, qtype := range []uint16{dns.TypeA, dns.TypeAAAA, dns.TypeHTTPS} {
		q := new(dns.Msg).SetQuestion("www.facebook.com.", qtype)
		answer, event := resolver.answer(q, "127.0.0.1")
		if event == nil || event.Status != "blocked" || answer == nil {
			t.Fatalf("domain rule did not block DNS type %s: answer=%v event=%+v", dns.TypeToString[qtype], answer, event)
		}
	}
	if requests.Load() != before {
		t.Fatal("blocked A, AAAA or HTTPS query reached the upstream")
	}
}
func TestConcurrentPolicy(t *testing.T) {
	s := testStore(t)
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 1000; j++ {
				s.cur.Load().check("www.sample.test", "10.0.0.1")
			}
		}()
	}
	for i := 0; i < 20; i++ {
		must(t, s.rule(Rule{Domain: "sample.test", Sub: true, Action: []string{"block", "allow"}[i%2]}))
	}
	wg.Wait()
}
