package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
)

const maxFeedSize = 24 << 20

func validateFeedURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || !cleanText(raw, 1024) || u.Scheme != "https" || !validName(strings.ToLower(u.Hostname())) || net.ParseIP(u.Hostname()) != nil || u.User != nil || u.Fragment != "" || (u.Port() != "" && u.Port() != "443") {
		return errors.New("gebruik een openbare HTTPS-link met een domeinnaam, zonder inloggegevens of afwijkende poort")
	}
	return nil
}

var reserved = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"), netip.MustParsePrefix("192.0.0.0/24"), netip.MustParsePrefix("192.0.2.0/24"), netip.MustParsePrefix("198.18.0.0/15"), netip.MustParsePrefix("198.51.100.0/24"), netip.MustParsePrefix("203.0.113.0/24"), netip.MustParsePrefix("240.0.0.0/4"), netip.MustParsePrefix("192.88.99.0/24"), netip.MustParsePrefix("2001:db8::/32"), netip.MustParsePrefix("2001::/32"), netip.MustParsePrefix("2002::/16"),
}

func publicIP(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.Is6() && !netip.MustParsePrefix("2000::/3").Contains(ip) {
		return false
	}
	for _, n := range reserved {
		if n.Contains(ip) {
			return false
		}
	}
	return true
}

// Pin every connection (including redirects) to a vetted public address.
// Never pass an admin-supplied host back to a second DNS lookup or proxy.
func publicDial(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil || port != "443" {
		return nil, errors.New("alleen HTTPS")
	}
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return nil, err
	}
	local := localIPs()
	for _, ip := range ips {
		if !publicIP(ip) || slices.Contains(local, ip.Unmap().String()) {
			return nil, errors.New("geen openbaar adres")
		}
	}
	d := net.Dialer{Timeout: 6 * time.Second}
	for _, ip := range ips {
		conn, err := d.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		if err == nil {
			return conn, nil
		}
	}
	return nil, errors.New("lijstserver onbereikbaar")
}
func download(ctx context.Context, raw string) ([]byte, int, error) {
	if err := validateFeedURL(raw); err != nil {
		return nil, 0, err
	}
	tr := &http.Transport{DialContext: publicDial, TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12}, TLSHandshakeTimeout: 10 * time.Second, MaxResponseHeaderBytes: 1 << 16}
	defer tr.CloseIdleConnections()
	client := http.Client{Timeout: 60 * time.Second, Transport: tr, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) > 3 {
			return errors.New("te veel omleidingen")
		}
		return validateFeedURL(req.URL.String())
	}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return nil, 0, errors.New("ongeldige URL")
	}
	req.Header.Set("User-Agent", "HelderDNS/"+version)
	resp, err := client.Do(req)
	if err != nil {
		return nil, 0, errors.New("download mislukt; controleer internet, TLS en de openbare HTTPS-link")
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, 0, fmt.Errorf("download mislukt (HTTP %d)", resp.StatusCode)
	}
	if strings.Contains(strings.ToLower(resp.Header.Get("Content-Type")), "text/html") {
		return nil, 0, errors.New("deze pagina is HTML; gebruik een directe link naar een tekstbestand")
	}
	return parseFeed(resp.Body)
}
func parseFeed(in io.Reader) ([]byte, int, error) {
	limited := &io.LimitedReader{R: in, N: maxFeedSize + 1}
	sc := bufio.NewScanner(limited)
	sc.Buffer(make([]byte, 4096), 256<<10)
	seen := map[string]struct{}{}
	var result bytes.Buffer
	for sc.Scan() {
		s, _, _ := strings.Cut(sc.Text(), "#")
		s = strings.TrimSpace(strings.TrimPrefix(s, "\ufeff"))
		if s == "" || strings.HasPrefix(s, "!") || strings.HasPrefix(s, "@@") {
			continue
		}
		fields := strings.Fields(s)
		if len(fields) > 1 {
			switch fields[0] {
			case "0.0.0.0", "127.0.0.1", "::", "::1":
				fields = fields[1:]
			default:
				continue
			}
		}
		for _, d := range fields {
			d = strings.ToLower(d)
			if strings.HasPrefix(d, "||") && strings.HasSuffix(d, "^") {
				d = d[2 : len(d)-1]
			}
			d = strings.TrimSuffix(d, ".")
			if !validName(d) || net.ParseIP(d) != nil || strings.HasSuffix(d, ".localhost") || strings.HasPrefix(d, "localhost.") || d == "broadcasthost.local" {
				continue
			}
			if _, ok := seen[d]; ok {
				continue
			}
			seen[d] = struct{}{}
			result.WriteString(d)
			result.WriteByte('\n')
			if len(seen) > maxNames {
				return nil, 0, errors.New("te veel domeinen in één lijst")
			}
		}
	}
	if limited.N == 0 {
		return nil, 0, errors.New("de lijst is groter dan 24 MiB")
	}
	if sc.Err() != nil || len(seen) == 0 {
		return nil, 0, errors.New("geen bruikbare lijst; verwacht hosts of één domeinnaam per regel")
	}
	return result.Bytes(), len(seen), nil
}
func (s *store) addFeed(f Feed) (string, error) {
	f.Name = strings.TrimSpace(f.Name)
	f.URL = strings.TrimSpace(f.URL)
	if !cleanText(f.Name, 64) || (f.Kind != "general" && f.Kind != "security") {
		return "", errors.New("ongeldige naam of type lijst")
	}
	if f.Category == "" {
		f.Category = f.Kind
	}
	if _, ok := policyCategories[f.Category]; !ok {
		return "", errors.New("kies een geldige categorie")
	}
	if err := validateFeedURL(f.URL); err != nil {
		return "", err
	}
	id := rand.Text()
	err := s.update(false, func(c *Config) error {
		if len(c.Lists) >= maxFeeds {
			return fmt.Errorf("maximaal %d lijsten", maxFeeds)
		}
		for _, r := range c.Lists {
			if r.URL == f.URL {
				return errors.New("deze lijst is al toegevoegd")
			}
		}
		c.Lists = append(c.Lists, Feed{ID: id, Name: f.Name, URL: f.URL, Kind: f.Kind, Category: f.Category, Enabled: f.Enabled})
		return nil
	})
	if err != nil {
		return "", err
	}
	return id, nil
}
func (s *store) setFeedResponse(id, response string) error {
	return s.update(true, func(c *Config) error {
		for i, l := range c.Lists {
			if l.ID == id {
				c.Lists[i].SmartResponse = response
				return nil
			}
		}
		return errors.New("onbekende lijst")
	})
}

func (s *store) toggleFeed(id string, on bool) error {
	return s.update(true, func(c *Config) error {
		for i, l := range c.Lists {
			if l.ID == id {
				c.Lists[i].Enabled = on
				return nil
			}
		}
		return errors.New("onbekende lijst")
	})
}
func (s *store) publish(id string, data []byte, count int, downloadErr error) error {
	changed := ""
	if downloadErr == nil {
		changed = id
	}
	return s.updateIndex(false, changed, func(c *Config) error {
		total := count
		for _, l := range c.Lists {
			if l.ID != id {
				total += l.Count
			}
		}
		if total > maxNames {
			downloadErr = errors.New("limiet van 3 miljoen lijstregels bereikt")
		}
		for i, l := range c.Lists {
			if l.ID != id {
				continue
			}
			if downloadErr != nil {
				c.Lists[i].Error = downloadErr.Error()
				return nil
			}
			if err := writeAtomic(s.file(id), data); err != nil {
				return err
			}
			c.Lists[i].Count = count
			c.Lists[i].Updated = time.Now().Unix()
			c.Lists[i].Error = ""
			return nil
		}
		return nil // removed while downloading
	})
}

// The wake-up channel may coalesce signals, but each requested list keeps
// its place until the worker starts it. Only one download runs at a time.
type feedQueue struct {
	mu      sync.Mutex
	waiting []string
	current string
}

func (q *feedQueue) status() map[string]string {
	q.mu.Lock()
	defer q.mu.Unlock()
	status := make(map[string]string, len(q.waiting)+1)
	for _, id := range q.waiting {
		status[id] = "queued"
	}
	if q.current != "" {
		status[q.current] = "scanning"
	}
	return status
}

func (a *app) requestRefresh() { a.queueFeeds("", true) }

func (a *app) queueFeeds(target string, force bool) {
	q := &a.feeds
	q.mu.Lock()
	defer q.mu.Unlock()
	config := a.cfg.cur.Load().Config
	active := config.activeCategories()
	for _, l := range config.Lists {
		if target != "" && l.ID != target {
			continue
		}
		if !l.Enabled && !active[l.Category] {
			q.waiting = slices.DeleteFunc(q.waiting, func(id string) bool { return id == l.ID })
			continue
		}
		if l.ID == q.current || (!force && time.Since(time.Unix(l.Updated, 0)) < 24*time.Hour) {
			continue
		}
		if target != "" {
			// A newly enabled list goes ahead of routine background updates.
			q.waiting = slices.DeleteFunc(q.waiting, func(id string) bool { return id == l.ID })
			q.waiting = slices.Insert(q.waiting, 0, l.ID)
		} else if !slices.Contains(q.waiting, l.ID) {
			q.waiting = append(q.waiting, l.ID)
		}
	}
	select {
	case a.refresh <- struct{}{}:
	default:
	}
}

func (a *app) nextFeed() (Feed, bool) {
	q := &a.feeds
	q.mu.Lock()
	defer q.mu.Unlock()
	q.current = ""
	config := a.cfg.cur.Load().Config
	for len(q.waiting) > 0 {
		id := q.waiting[0]
		q.waiting = q.waiting[1:]
		for _, l := range config.Lists {
			if l.ID == id && (l.Enabled || config.categoryUsed(l.Category)) {
				q.current = id
				return l, true
			}
		}
	}
	return Feed{}, false
}

func (a *app) feedLoop(ctx context.Context) {
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	a.queueFeeds("", false)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			a.queueFeeds("", false)
		case <-a.refresh:
			for l, ok := a.nextFeed(); ok; l, ok = a.nextFeed() {
				data, n, err := download(ctx, l.URL)
				if ctx.Err() != nil {
					return
				}
				if e := a.cfg.publish(l.ID, data, n, err); e != nil {
					log.Printf("lijst opslaan mislukt: %v", e)
				}
			}
		}
	}
}
