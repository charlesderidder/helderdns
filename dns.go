package main

import (
	"container/list"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/miekg/dns"
	"golang.org/x/sync/singleflight"
)

type provider struct {
	name, serverName string
	addresses        []string
}

var providers = map[string]provider{
	"quad9":          {"Quad9", "", []string{"9.9.9.9:53", "149.112.112.112:53"}},
	"quad9-tls":      {"Quad9 · TLS", "dns.quad9.net", []string{"9.9.9.9:853", "149.112.112.112:853"}},
	"cloudflare":     {"Cloudflare", "", []string{"1.1.1.1:53", "1.0.0.1:53"}},
	"cloudflare-tls": {"Cloudflare · TLS", "one.one.one.one", []string{"1.1.1.1:853", "1.0.0.1:853"}},
}

func (s Settings) provider() provider {
	if s.Upstream == "custom" {
		return provider{s.Custom, "", []string{net.JoinHostPort(s.Custom, "53")}}
	}
	return providers[s.Upstream]
}

type acl []netip.Prefix

func newACL(raw string) (acl, error) {
	l := acl{netip.MustParsePrefix("127.0.0.0/8"), netip.MustParsePrefix("::1/128")}
	for _, str := range strings.Split(raw, ",") {
		p, err := netip.ParsePrefix(strings.TrimSpace(str))
		if err != nil || p.Bits() == 0 {
			return nil, fmt.Errorf("ongeldig of te ruim subnet: %s", str)
		}
		l = append(l, p.Masked())
	}
	return l, nil
}
func peer(addr string) netip.Addr {
	host, _, _ := net.SplitHostPort(addr)
	ip, _ := netip.ParseAddr(host)
	return ip.WithZone("").Unmap()
}
func (l acl) allows(ip netip.Addr) bool {
	for _, n := range l {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

// Simple, bounded per-source token buckets. They are also used to protect the login.
type bucket struct {
	tokens float64
	last   time.Time
}
type limiter struct {
	mu          sync.Mutex
	buckets     map[netip.Addr]bucket
	burst, rate float64
}

func newLimiter(burst, rate float64) *limiter {
	return &limiter{buckets: map[netip.Addr]bucket{}, burst: burst, rate: rate}
}
func (l *limiter) take(ip netip.Addr) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	b, ok := l.buckets[ip]
	if !ok {
		if len(l.buckets) >= 8192 {
			for k, x := range l.buckets {
				if now.Sub(x.last) > time.Minute {
					delete(l.buckets, k)
				}
			}
			if len(l.buckets) >= 8192 {
				return false
			}
		}
		b = bucket{l.burst, now}
	}
	b.tokens = min(l.burst, b.tokens+now.Sub(b.last).Seconds()*l.rate)
	b.last = now
	ok = b.tokens >= 1
	if ok {
		b.tokens--
	}
	l.buckets[ip] = b
	return ok
}

const cacheLimit = 8192

type entry struct {
	key string
	msg *dns.Msg
	at  time.Time
	ttl uint32
}
type dnsCache struct {
	mu         sync.Mutex
	lru        list.List
	items      map[string]*list.Element
	generation atomic.Uint64
}

func (c *dnsCache) clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.items = map[string]*list.Element{}
	c.lru.Init()
	c.generation.Add(1)
}
func (c *dnsCache) count() int { c.mu.Lock(); defer c.mu.Unlock(); return len(c.items) }
func (c *dnsCache) get(k string) *dns.Msg {
	c.mu.Lock()
	el := c.items[k]
	if el == nil {
		c.mu.Unlock()
		return nil
	}
	x := el.Value.(*entry)
	age := uint32(time.Since(x.at) / time.Second)
	if age >= x.ttl {
		delete(c.items, k)
		c.lru.Remove(el)
		c.mu.Unlock()
		return nil
	}
	c.lru.MoveToFront(el)
	c.mu.Unlock()
	m := x.msg.Copy()
	for _, rrs := range [][]dns.RR{m.Answer, m.Ns, m.Extra} {
		for _, rr := range rrs {
			rr.Header().Ttl -= age
		}
	}
	return m
}

// Cache complete, sanitized upstream messages only. The smallest TTL wins;
// RFC 2308 negative responses require an SOA. Policy is rechecked on every hit.
func (c *dnsCache) put(k string, m *dns.Msg, generation uint64) {
	if m.Truncated || m.Len() > 4096 || (m.Rcode != dns.RcodeSuccess && m.Rcode != dns.RcodeNameError) {
		return
	}
	ttl := uint32(3600)
	negative := m.Rcode == dns.RcodeNameError || len(m.Answer) == 0
	soa := false
	for _, rrs := range [][]dns.RR{m.Answer, m.Ns, m.Extra} {
		for _, rr := range rrs {
			ttl = min(ttl, rr.Header().Ttl)
			if x, ok := rr.(*dns.SOA); ok && negative {
				soa = true
				ttl = min(ttl, x.Minttl, 300)
			}
		}
	}
	if ttl == 0 || negative && !soa {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.generation.Load() != generation {
		return
	}
	if el := c.items[k]; el != nil {
		c.lru.Remove(el)
	} else if len(c.items) >= cacheLimit {
		el := c.lru.Back()
		delete(c.items, el.Value.(*entry).key)
		c.lru.Remove(el)
	}
	c.items[k] = c.lru.PushFront(&entry{k, m.Copy(), time.Now(), ttl})
}

type resolver struct {
	cfg       *store
	hist      *history
	acl       acl
	limiter   *limiter
	cache     dnsCache
	inflight  singleflight.Group
	slots     chan struct{}
	tlsCache  tls.ClientSessionCache
	portalIP  net.IP
	discovery *discoveryStore
}

func newResolver(s *store, h *history, allow acl) *resolver {
	r := &resolver{cfg: s, hist: h, acl: allow, limiter: newLimiter(400, 150), slots: make(chan struct{}, 256), tlsCache: tls.NewLRUClientSessionCache(16), portalIP: portalIPv4(), discovery: newDiscoveryStore(allow)}
	r.cache.clear()
	return r
}
func ask(ctx context.Context, req *dns.Msg, up provider, sessions tls.ClientSessionCache) (*dns.Msg, error) {
	for _, addr := range up.addresses {
		if ctx.Err() != nil {
			break
		}
		client := dns.Client{Net: "udp", Timeout: 2 * time.Second}
		if up.serverName != "" {
			client.Net = "tcp-tls"
			client.TLSConfig = &tls.Config{ServerName: up.serverName, MinVersion: tls.VersionTLS12, ClientSessionCache: sessions}
		}
		req.Id = dns.Id()
		resp, _, err := client.ExchangeContext(ctx, req, addr)
		if err == nil && resp.Truncated && client.Net == "udp" {
			client.Net = "tcp"
			req.Id = dns.Id()
			resp, _, err = client.ExchangeContext(ctx, req, addr)
		}
		if err != nil || resp == nil || !resp.Response || resp.Truncated || resp.Id != req.Id || resp.Opcode != dns.OpcodeQuery || len(resp.Question) != 1 || resp.Rcode == dns.RcodeServerFailure {
			continue
		}
		q := resp.Question[0]
		if q.Qclass != dns.ClassINET || q.Qtype != req.Question[0].Qtype || !strings.EqualFold(q.Name, req.Question[0].Name) {
			continue
		}
		// Only the resolver, never the end client, is party to upstream EDNS options.
		resp.Extra = slices.DeleteFunc(resp.Extra, func(rr dns.RR) bool { _, opt := rr.(*dns.OPT); return opt })
		return resp, nil
	}
	return nil, errors.New("geen bruikbaar antwoord van de upstream")
}
func (r *resolver) forward(q *dns.Msg, name string, s Settings) (*dns.Msg, string, string) {
	up := s.provider()
	opt := q.IsEdns0()
	do := opt != nil && opt.Do()
	typ := q.Question[0].Qtype
	gen := r.cache.generation.Load()
	key := fmt.Sprintf("%d/%s/%s/%s/%d/%t/%t", gen, s.Upstream, s.Custom, name, typ, do, q.CheckingDisabled)
	if s.Cache {
		if hit := r.cache.get(key); hit != nil {
			return hit, "cached", "DNS-cache"
		}
	}
	result, err, _ := r.inflight.Do(key, func() (any, error) {
		// Rebuild the query. Do not forward client subnets, cookies or other identifying EDNS options.
		request := new(dns.Msg).SetQuestion(dns.Fqdn(name), typ)
		request.CheckingDisabled = q.CheckingDisabled
		request.AuthenticatedData = true
		request.SetEdns0(1232, do)
		ctx, cancel := context.WithTimeout(context.Background(), 4500*time.Millisecond)
		defer cancel()
		m, err := ask(ctx, request, up, r.tlsCache)
		if err != nil {
			return nil, err
		}
		if s.Cache {
			r.cache.put(key, m, gen)
		}
		return m, nil
	})
	if err != nil {
		return new(dns.Msg).SetRcode(q, dns.RcodeServerFailure), "error", up.name + " niet bereikbaar of SERVFAIL"
	}
	m := result.(*dns.Msg).Copy()
	if m.Rcode != dns.RcodeSuccess && m.Rcode != dns.RcodeNameError {
		return m, "error", up.name
	}
	return m, "forwarded", up.name
}
func ipAnswer(q *dns.Msg, ip net.IP, ttl uint32) *dns.Msg {
	m := new(dns.Msg).SetReply(q)
	x := q.Question[0]
	h := dns.RR_Header{Name: x.Name, Rrtype: x.Qtype, Class: dns.ClassINET, Ttl: ttl}
	switch {
	case x.Qtype == dns.TypeA && ip.To4() != nil:
		m.Answer = []dns.RR{&dns.A{Hdr: h, A: ip.To4()}}
	case x.Qtype == dns.TypeAAAA && ip.To4() == nil:
		m.Answer = []dns.RR{&dns.AAAA{Hdr: h, AAAA: ip.To16()}}
	}
	return m
}
func blocked(q *dns.Msg, mode string, portalIP net.IP) *dns.Msg {
	if mode == "portal" {
		if q.Question[0].Qtype == dns.TypeA && portalIP != nil {
			return ipAnswer(q, portalIP, 5)
		}
		// NODATA for AAAA and other record types encourages browsers to fall back
		// to A, without falsely claiming that the blocked name does not exist.
		return new(dns.Msg).SetReply(q)
	}
	if mode == "zero" {
		if q.Question[0].Qtype == dns.TypeAAAA {
			return ipAnswer(q, net.IPv6zero, 30)
		}
		return ipAnswer(q, net.IPv4zero, 30)
	}
	return new(dns.Msg).SetRcode(q, dns.RcodeNameError)
}
func (r *resolver) answer(q *dns.Msg, client string) (*dns.Msg, *event) {
	start := time.Now()
	if q.Opcode != dns.OpcodeQuery || len(q.Question) != 1 || q.Response || q.Question[0].Qclass != dns.ClassINET || q.IsTsig() != nil {
		return new(dns.Msg).SetRcode(q, dns.RcodeRefused), nil
	}
	question := q.Question[0]
	switch question.Qtype {
	case dns.TypeAXFR, dns.TypeIXFR, dns.TypeANY, dns.TypeTKEY, dns.TypeTSIG, dns.TypeOPT, 0:
		return new(dns.Msg).SetRcode(q, dns.RcodeRefused), nil
	}
	name := strings.ToLower(strings.TrimSuffix(question.Name, "."))
	if len(name) > 253 || strings.ContainsAny(name, "\\\x00\t\r\n") {
		return new(dns.Msg).SetRcode(q, dns.RcodeFormatError), nil
	}
	p := r.cfg.cur.Load()
	dec := p.check(name, client)
	typ := dns.TypeToString[question.Qtype]
	if typ == "" {
		typ = fmt.Sprintf("TYPE%d", question.Qtype)
	}
	ev := &event{At: start.Unix(), IP: client, Domain: name, Type: typ}
	if name == "" {
		ev.Domain = "."
	}
	var m *dns.Msg
	if dec.Action != "block" {
		if ip, ok := p.records[name]; ok {
			m = ipAnswer(q, net.ParseIP(ip), 60)
			ev.Status = "local"
			ev.Reason = "Lokaal DNS-record"
		} else {
			m, ev.Status, ev.Reason = r.forward(q, name, p.Settings)
			// Evaluate aliases even on cache hits. An explicit allow on the
			// requested name is an intentional exception to the alias check.
			if dec.Action == "pass" {
				for _, rr := range m.Answer {
					var alias string
					switch x := rr.(type) {
					case *dns.CNAME:
						alias = x.Target
					case *dns.DNAME:
						alias = x.Target
					case *dns.HTTPS:
						alias = x.Target
					case *dns.SVCB:
						alias = x.Target
					}
					if alias == "" || alias == "." {
						continue
					}
					if d := p.check(strings.ToLower(strings.TrimSuffix(alias, ".")), client); d.Action == "block" {
						dec = d
						dec.Reason = "Alias · " + d.Reason
						break
					}
				}
			}
		}
	}
	if dec.Action == "block" {
		m = blocked(q, p.Settings.blockResponse(dec), r.portalIP)
		ev.Status = "blocked"
		ev.Reason = dec.Reason
		ev.Risk = dec.Security
	}
	m.Id = q.Id
	m.Question = []dns.Question{question}
	m.RecursionDesired = q.RecursionDesired
	m.RecursionAvailable = true
	m.Compress = true
	opt := q.IsEdns0()
	if !q.AuthenticatedData && (opt == nil || !opt.Do()) {
		m.AuthenticatedData = false
	}
	if opt != nil {
		m.SetEdns0(1232, opt.Do())
	} else if m.Rcode > 15 {
		m = new(dns.Msg).SetRcode(q, dns.RcodeServerFailure)
		ev.Status = "error"
	}
	ev.RCode = dns.RcodeToString[m.Rcode]
	ev.Micros = time.Since(start).Microseconds()
	return m, ev
}
func (r *resolver) ServeDNS(w dns.ResponseWriter, q *dns.Msg) {
	ip := peer(w.RemoteAddr().String())
	if !r.acl.allows(ip) || !r.limiter.take(ip) {
		return
	}
	r.discovery.mark(ip, true, false, false)
	select {
	case r.slots <- struct{}{}:
		defer func() { <-r.slots }()
	default:
		_ = w.WriteMsg(new(dns.Msg).SetRcode(q, dns.RcodeServerFailure))
		return
	}
	m, ev := r.answer(q, ip.String())
	if strings.HasPrefix(w.RemoteAddr().Network(), "udp") {
		n := 512
		if opt := q.IsEdns0(); opt != nil {
			n = max(512, min(int(opt.UDPSize()), 1232))
		}
		m.Truncate(n)
	}
	_ = w.WriteMsg(m)
	if ev != nil && r.hist != nil {
		r.hist.record(*ev)
	}
}
