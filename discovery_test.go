package main

import (
	"net/netip"
	"sync"
	"testing"
)

func TestDiscoveryMarkRespectsPrivateACLAndMergesSignals(t *testing.T) {
	allowed, err := newACL("192.168.178.0/24")
	if err != nil {
		t.Fatal(err)
	}
	d := newDiscoveryStore(allowed)
	d.mark(netip.MustParseAddr("192.168.178.20"), true, false, false)
	d.mark(netip.MustParseAddr("192.168.178.20"), false, true, true)
	d.mark(netip.MustParseAddr("192.168.1.20"), true, false, false)
	d.mark(netip.MustParseAddr("8.8.8.8"), true, false, false)
	got := d.list()
	if len(got) != 1 {
		t.Fatalf("want one allowed private client, got %#v", got)
	}
	if !got[0].DNSSeen || !got[0].PingSeen || !got[0].DNSPort {
		t.Fatalf("signals were not merged: %#v", got[0])
	}
	if got[0].FirstSeen <= 0 || got[0].LastSeen < got[0].FirstSeen {
		t.Fatalf("invalid timestamps: %#v", got[0])
	}
}

func TestDiscoveryMarkConcurrent(t *testing.T) {
	allowed, err := newACL("192.168.178.0/24")
	if err != nil {
		t.Fatal(err)
	}
	d := newDiscoveryStore(allowed)
	ip := netip.MustParseAddr("192.168.178.40")
	var wg sync.WaitGroup
	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); d.mark(ip, true, false, false); _ = d.list() }()
	}
	wg.Wait()
	if got := d.list(); len(got) != 1 || !got[0].DNSSeen {
		t.Fatalf("unexpected discovery state: %#v", got)
	}
}
