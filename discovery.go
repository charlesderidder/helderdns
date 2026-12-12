package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os/exec"
	"sort"
	"sync"
	"time"
)

type discoveredDevice struct {
	IP        string `json:"ip"`
	FirstSeen int64  `json:"firstSeen"`
	LastSeen  int64  `json:"lastSeen"`
	DNSSeen   bool   `json:"dnsSeen"`
	PingSeen  bool   `json:"pingSeen"`
	DNSPort   bool   `json:"dnsPort"`
}
type discoveryStore struct {
	mu       sync.Mutex
	scanMu   sync.Mutex
	entries  map[string]discoveredDevice
	allowed  acl
	scanning bool
}

func newDiscoveryStore(allowed acl) *discoveryStore {
	return &discoveryStore{entries: make(map[string]discoveredDevice), allowed: allowed}
}
func (d *discoveryStore) mark(ip netip.Addr, dnsSeen, pingSeen, dnsPort bool) {
	if !ip.IsValid() || !ip.IsPrivate() || !d.allowed.allows(ip) {
		return
	}
	ip = ip.Unmap()
	key := ip.String()
	now := time.Now().Unix()
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.entries) >= 4096 && d.entries[key].IP == "" {
		for k, e := range d.entries {
			if now-e.LastSeen > int64(30*24*time.Hour/time.Second) {
				delete(d.entries, k)
			}
		}
		if len(d.entries) >= 4096 {
			return
		}
	}
	e := d.entries[key]
	if e.IP == "" {
		e = discoveredDevice{IP: key, FirstSeen: now}
	}
	e.LastSeen = now
	e.DNSSeen = e.DNSSeen || dnsSeen
	e.PingSeen = e.PingSeen || pingSeen
	e.DNSPort = e.DNSPort || dnsPort
	d.entries[key] = e
}
func (d *discoveryStore) list() []discoveredDevice {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := make([]discoveredDevice, 0, len(d.entries))
	for _, e := range d.entries {
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].IP < out[j].IP })
	return out
}
func (d *discoveryStore) scan(ctx context.Context) ([]discoveredDevice, int, error) {
	if !d.scanMu.TryLock() {
		return nil, 0, errors.New("er loopt al een netwerkscan")
	}
	defer d.scanMu.Unlock()
	pingPath, _ := exec.LookPath("ping") // TCP/53 probing still works if ping is unavailable.
	var targets []netip.Addr
	seen := map[netip.Addr]bool{}
	for _, p := range d.allowed {
		// Scan only IPv4 prefixes /24 or narrower. Broader LANs need an explicit
		// smaller HD_LAN range rather than silently scanning just the first slice.
		if !p.Addr().Is4() || p.Bits() < 24 {
			continue
		}
		masked := p.Masked().Addr()
		base := masked.As4()
		start, end := uint32(base[0])<<24|uint32(base[1])<<16|uint32(base[2])<<8|uint32(base[3]), uint32(0)
		count := uint32(1) << (32 - p.Bits())
		if p.Bits() <= 30 {
			if count <= 2 {
				continue
			}
			start++
			end = start + count - 2 // Skip network and broadcast addresses.
		} else {
			end = start + count // /31 and /32 have no reserved broadcast host.
		}
		for n := start; n < end; n++ {
			ip := netip.AddrFrom4([4]byte{byte(n >> 24), byte(n >> 16), byte(n >> 8), byte(n)})
			if !ip.IsPrivate() || !d.allowed.allows(ip) || seen[ip] {
				continue
			}
			seen[ip] = true
			if len(targets) >= 2048 {
				return nil, len(targets), errors.New("scan is begrensd tot 2048 adressen; verklein HD_LAN of scan per subnet")
			}
			targets = append(targets, ip)
		}
	}
	if len(targets) == 0 {
		return nil, 0, errors.New("scan vereist een privaat IPv4-subnet met maximaal 254 hosts in HD_LAN; gebruik bijvoorbeeld 192.168.178.0/24")
	}
	local := map[netip.Addr]bool{}
	for _, raw := range localIPs() {
		if ip, err := netip.ParseAddr(raw); err == nil {
			local[ip.Unmap()] = true
		}
	}
	sem := make(chan struct{}, 32)
	var wg sync.WaitGroup
	var countMu sync.Mutex
	responded := make([]discoveredDevice, 0)
	scheduled := 0
scanLoop:
	for _, ip := range targets {
		if local[ip] {
			continue
		}
		ip := ip
		select {
		case sem <- struct{}{}:
		case <-ctx.Done():
			break scanLoop
		}
		scheduled++
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			pingSeen := false
			if pingPath != "" {
				pingCtx, cancel := context.WithTimeout(ctx, 1300*time.Millisecond)
				cmd := exec.CommandContext(pingCtx, pingPath, "-n", "-c", "1", "-W", "1", ip.String())
				pingSeen = cmd.Run() == nil
				cancel()
			}
			conn, _ := net.DialTimeout("tcp", net.JoinHostPort(ip.String(), "53"), 250*time.Millisecond)
			dnsPort := conn != nil
			if conn != nil {
				_ = conn.Close()
			}
			if !pingSeen && !dnsPort {
				return
			}
			d.mark(ip, false, pingSeen, dnsPort)
			countMu.Lock()
			responded = append(responded, discoveredDevice{IP: ip.String(), FirstSeen: time.Now().Unix(), LastSeen: time.Now().Unix(), PingSeen: pingSeen, DNSPort: dnsPort})
			countMu.Unlock()
		}()
	}
	wg.Wait()
	sort.Slice(responded, func(i, j int) bool { return responded[i].IP < responded[j].IP })
	if ctx.Err() != nil {
		return responded, scheduled, fmt.Errorf("scan afgebroken: %w", ctx.Err())
	}
	return responded, scheduled, nil
}
