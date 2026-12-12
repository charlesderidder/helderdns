// HelderDNS is a LAN-only filtering DNS forwarder with a Dutch web console.
package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/miekg/dns"
	"golang.org/x/net/netutil"
)

const privateLAN = "10.0.0.0/8,172.16.0.0/12,192.168.0.0/16,fc00::/7,fe80::/10"

func env(key, fallback string) string {
	if x := os.Getenv(key); x != "" {
		return x
	}
	return fallback
}
func main() {
	syscall.Umask(0077)
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
func run() error {
	cmd := "serve"
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	dir, err := filepath.Abs(env("HD_DATA", "/var/lib/helderdns"))
	if err != nil {
		return err
	}
	if cmd == "version" {
		fmt.Println(version)
		return nil
	}
	if cmd == "reset-password" {
		return generatePassword(dir, true)
	}
	if cmd == "check" {
		return selfTest(dir)
	}
	demo := cmd == "demo"
	if demo {
		dir, err = os.MkdirTemp("", "helderdns-demo-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(dir)
	} else if cmd != "init" && cmd != "serve" {
		return errors.New("gebruik: helderdns init | serve | check | reset-password | version | demo")
	}
	cfg, err := openStore(dir)
	if err != nil {
		return err
	}
	if !demo {
		if err = ensureCert(dir); err != nil {
			return err
		}
		if cmd == "init" {
			return generatePassword(dir, false)
		}
	}
	a := &app{cfg: cfg, demo: demo, start: time.Now(), refresh: make(chan struct{}, 1)}
	if !demo {
		if a.auth, err = loadAuth(dir); err != nil {
			return fmt.Errorf("beheer niet ingesteld; gebruik helderdns init: %w", err)
		}
	}
	allow, err := newACL(env("HD_LAN", privateLAN))
	if err != nil {
		return err
	}
	a.admin, err = newACL(env("HD_ADMIN", env("HD_LAN", privateLAN)))
	if err != nil {
		return err
	}
	a.hist, err = openHistory(dir, cfg.cur.Load().Settings.Days)
	if err != nil {
		return err
	}
	defer a.hist.close()
	a.dns = newResolver(cfg, a.hist, allow)
	if demo {
		if err = a.seedDemo(); err != nil {
			return err
		}
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	return a.serve(ctx)
}
func (a *app) serve(parent context.Context) error {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	addr := env("HD_WEB", ":8443")
	if a.demo {
		addr = env("HD_WEB", "127.0.0.1:8080")
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	defer ln.Close()
	web := &http.Server{Handler: a, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 12 * time.Second, WriteTimeout: 25 * time.Second, IdleTimeout: 45 * time.Second, MaxHeaderBytes: 16384, TLSConfig: &tls.Config{MinVersion: tls.VersionTLS12}}
	failures := make(chan error, 3)
	servers := []*dns.Server{}
	workerDone := make(chan struct{})
	if !a.demo {
		dnsAddr := env("HD_DNS", ":53")
		udp, err := net.ListenPacket("udp", dnsAddr)
		if err != nil {
			return err
		}
		defer udp.Close()
		tcp, err := net.Listen("tcp", dnsAddr)
		if err != nil {
			return err
		}
		defer tcp.Close()
		servers = []*dns.Server{
			{PacketConn: udp, Net: "udp", Handler: a.dns, UDPSize: 4096},
			{Listener: netutil.LimitListener(tcp, 256), Net: "tcp", Handler: a.dns, ReadTimeout: 5 * time.Second, WriteTimeout: 5 * time.Second},
		}
		for _, s := range servers {
			go func() { failures <- s.ActivateAndServe() }()
		}
		crt, key := certFiles(a.cfg.dir)
		go func() { failures <- web.ServeTLS(ln, crt, key) }()
		go func() { defer close(workerDone); a.feedLoop(ctx) }()
		log.Printf("HelderDNS %s · DNS %s (UDP/TCP), HTTPS %s", version, dnsAddr, addr)
	} else {
		go func() { failures <- web.Serve(ln) }()
		go func() { defer close(workerDone); a.demoLoop(ctx) }()
		log.Printf("HelderDNS %s · DEMO op %s · alleen fictieve gegevens, geen DNS-server", version, addr)
	}
	select {
	case err = <-failures:
	case <-ctx.Done():
	}
	cancel()
	shut, done := context.WithTimeout(context.Background(), 20*time.Second)
	defer done()
	for _, s := range servers {
		_ = s.ShutdownContext(shut)
	}
	_ = web.Shutdown(shut)
	<-workerDone
	return err
}

// Local installer check. No external network, and works even if both sample
// entries have been removed. Non-IN requests must always be refused.
func selfTest(dir string) error {
	_, dp, err := net.SplitHostPort(env("HD_DNS", ":53"))
	if err != nil {
		return err
	}
	for _, network := range []string{"udp", "tcp"} {
		cl := dns.Client{Net: network, Timeout: 2 * time.Second}
		q := new(dns.Msg).SetQuestion("controle.helderdns.test.", dns.TypeTXT)
		q.Question[0].Qclass = dns.ClassCHAOS
		resp, _, err := cl.Exchange(q, net.JoinHostPort("127.0.0.1", dp))
		if err != nil {
			return err
		}
		if resp.Rcode != dns.RcodeRefused {
			return fmt.Errorf("onverwacht antwoord op %s", network)
		}
	}
	crt, _ := certFiles(dir)
	pem, err := os.ReadFile(crt)
	if err != nil {
		return err
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(pem) {
		return errors.New("ongeldig certificaat")
	}
	client := http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}}}
	_, hp, err := net.SplitHostPort(env("HD_WEB", ":8443"))
	if err != nil {
		return err
	}
	r, err := client.Get("https://127.0.0.1:" + hp + "/api/state")
	if err != nil {
		return err
	}
	defer r.Body.Close()
	if r.StatusCode != 401 {
		return errors.New("onverwachte loginstatus")
	}
	fmt.Println("OK · DNS via UDP en TCP, HTTPS en aanmeldbeveiliging")
	return nil
}
