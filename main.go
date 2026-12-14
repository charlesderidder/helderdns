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
	"net/netip"
	"os"
	"os/exec"
	"os/signal"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/miekg/dns"
	"golang.org/x/net/netutil"
)

const privateLAN = "192.168.178.0/24"

func env(key, fallback string) string {
	if x := os.Getenv(key); x != "" {
		return x
	}
	return fallback
}
func requireRootLXC() error {
	if os.Geteuid() != 0 {
		return errors.New("voer deze beheeropdracht als root uit in de LXC")
	}
	virt, err := exec.Command("systemd-detect-virt", "--container").Output()
	if err != nil || strings.TrimSpace(string(virt)) != "lxc" {
		return errors.New("voer dit in de HelderDNS-LXC uit; vanaf Proxmox gebruik: pct exec <CTID> -- /usr/local/bin/helderdns")
	}
	return nil
}
func restoreAuthOwner(dir string) error {
	serviceUser, err := user.Lookup("helderdns")
	if err != nil {
		return fmt.Errorf("servicegebruiker helderdns ontbreekt: %w", err)
	}
	uid, err := strconv.Atoi(serviceUser.Uid)
	if err != nil {
		return errors.New("ongeldige servicegebruikers-ID")
	}
	gid, err := strconv.Atoi(serviceUser.Gid)
	if err != nil {
		return errors.New("ongeldige servicegroep-ID")
	}
	path := filepath.Join(dir, "beheer.json")
	if err = os.Chown(path, uid, gid); err != nil {
		return err
	}
	return os.Chmod(path, 0600)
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
	if cmd == "build-commit" {
		fmt.Println(buildCommit)
		return nil
	}
	if cmd == "block-ca-fingerprint" {
		certPath, _ := blockCAPaths(dir)
		data, err := os.ReadFile(certPath)
		if err != nil {
			return errors.New("HTTPS-blokkeer-CA ontbreekt; schakel de HTTPS-blokkeerpagina eerst in")
		}
		fingerprint, err := blockCACertFingerprint(data)
		if err != nil {
			return err
		}
		fmt.Printf("SHA-256 HelderDNS HTTPS-blokkeer-CA: %s\n", fingerprint)
		return nil
	}
	if cmd == "users" {
		if err := requireRootLXC(); err != nil {
			return err
		}
		a, err := loadAuth(dir)
		if err != nil {
			return err
		}
		if err = restoreAuthOwner(dir); err != nil {
			return fmt.Errorf("kon accountbestand niet aan de service teruggeven: %w", err)
		}
		fmt.Printf("\n%-24s %-12s %s\n", "GEBRUIKERSNAAM", "ROL", "2FA")
		for _, account := range a.allAccounts() {
			mfa := "uit"
			if account.TOTPEnabled {
				mfa = "aan"
			}
			fmt.Printf("%-24s %-12s %s\n", account.Username, account.Role, mfa)
		}
		return nil
	}
	if cmd == "reset-password" || cmd == "reset-login" {
		username := "beheerder"
		if cmd == "reset-login" {
			if len(os.Args) != 3 {
				return errors.New("gebruik: helderdns reset-login <gebruikersnaam>")
			}
			username = os.Args[2]
		}
		if err := requireRootLXC(); err != nil {
			return errors.New("voer dit in de HelderDNS-LXC uit; vanaf Proxmox gebruik: pct exec <CTID> -- /usr/local/bin/helderdns reset-login <gebruikersnaam>")
		}
		serviceRunning := exec.Command("systemctl", "is-active", "--quiet", "helderdns.service").Run() == nil
		if serviceRunning {
			if err := exec.Command("systemctl", "stop", "helderdns.service").Run(); err != nil {
				return fmt.Errorf("kon de dienst niet veilig stoppen voor accountreset: %w", err)
			}
		}
		restarted := false
		defer func() {
			if serviceRunning && !restarted {
				if err := exec.Command("systemctl", "start", "helderdns.service").Run(); err != nil {
					log.Printf("kon HelderDNS na accountreset niet starten: %v", err)
				}
			}
		}()
		a, err := loadAuth(dir)
		if err != nil {
			return err
		}
		password, err := a.resetLogin(username)
		if err != nil {
			return err
		}
		fmt.Printf("\n  Gebruikersnaam: %s\n  Nieuw eenmalig wachtwoord: %s\n  2FA is uitgeschakeld; stel deze opnieuw in na het aanmelden.\n  Bewaar het wachtwoord veilig.\n\n", username, password)
		if err = restoreAuthOwner(dir); err != nil {
			return fmt.Errorf("wachtwoord staat hierboven, maar accountbestand kon niet aan de service worden teruggegeven: %w", err)
		}
		if serviceRunning {
			if err := exec.Command("systemctl", "start", "helderdns.service").Run(); err != nil {
				return fmt.Errorf("logingegevens zijn hersteld (nieuw wachtwoord staat hierboven), maar de dienst kon niet starten: %w", err)
			}
			restarted = true
		}
		return nil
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
		return errors.New("gebruik: helderdns init | serve | check | users | reset-login <gebruikersnaam> | reset-password | block-ca-fingerprint | version | build-commit | demo")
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
	a := &app{cfg: cfg, demo: demo, start: time.Now(), refresh: make(chan struct{}, 1), blockTLSLimiter: newLimiter(32, 5)}
	if !demo {
		if a.auth, err = loadAuth(dir); err != nil {
			return fmt.Errorf("beheer niet ingesteld; gebruik helderdns init: %w", err)
		}
		if cfg.cur.Load().Settings.HTTPSPortal {
			ca, caErr := ensureBlockCA(dir)
			if caErr != nil {
				return caErr
			}
			a.setBlockCA(ca)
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
	if !demo && cfg.cur.Load().Settings.Response == "portal" && a.dns.portalIP == nil {
		return errors.New("blokkeerpagina vereist een bruikbaar IPv4-adres; stel HD_BLOCK_IP in /etc/default/helderdns in")
	}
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
	failures := make(chan error, 5)
	servers := []*dns.Server{}
	workerDone := make(chan struct{})
	var blockWeb *http.Server
	var blockLn net.Listener
	var blockTLSWeb *http.Server
	var blockTLSLn net.Listener
	if !a.demo {
		blockLn, err = net.Listen("tcp", env("HD_BLOCK_WEB", ":80"))
		if err != nil {
			return fmt.Errorf("HTTP-blokkeerpagina op poort 80: %w", err)
		}
		defer blockLn.Close()
		blockWeb = &http.Server{Handler: http.HandlerFunc(a.blockPage), ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 5 * time.Second, WriteTimeout: 5 * time.Second, IdleTimeout: 15 * time.Second, MaxHeaderBytes: 8192}
		go func() { failures <- blockWeb.Serve(blockLn) }()
		if a.cfg.cur.Load().Settings.HTTPSPortal {
			if err = validateBlockHTTPSAddr(); err != nil {
				return err
			}
			if a.getBlockCA() == nil {
				return errors.New("HTTPS-blokkeer-CA ontbreekt; schakel de functie uit of herstel de CA")
			}
			blockTLSLn, err = net.Listen("tcp", blockHTTPSAddr())
			if err != nil {
				return fmt.Errorf("HTTPS-blokkeerpagina op %s: %w", blockHTTPSAddr(), err)
			}
			defer blockTLSLn.Close()
			tlsConfig := &tls.Config{MinVersion: tls.VersionTLS12, GetCertificate: a.blockCertificate}
			blockTLSWeb = &http.Server{Handler: http.HandlerFunc(a.blockPage), TLSConfig: tlsConfig, ReadHeaderTimeout: 4 * time.Second, ReadTimeout: 8 * time.Second, WriteTimeout: 8 * time.Second, IdleTimeout: 20 * time.Second, MaxHeaderBytes: 8192}
			a.blockTLSActive.Store(true)
			tlsLn := tls.NewListener(netutil.LimitListener(blockTLSLn, 128), tlsConfig)
			go func() { failures <- blockTLSWeb.Serve(tlsLn) }()
		}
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
		log.Printf("HelderDNS %s · DNS %s (UDP/TCP), HTTP-blokkade :80, HTTPS-dashboard %s", version, dnsAddr, addr)
		if blockTLSWeb != nil {
			log.Printf("HTTPS-blokkeerpagina actief op %s (root-CA vereist op clients)", blockHTTPSAddr())
		}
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
	if blockWeb != nil {
		_ = blockWeb.Shutdown(shut)
	}
	if blockTLSWeb != nil {
		_ = blockTLSWeb.Shutdown(shut)
		a.blockTLSActive.Store(false)
	}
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
	_, bp, err := net.SplitHostPort(env("HD_BLOCK_WEB", ":80"))
	if err != nil {
		return err
	}
	portalReq, err := http.NewRequest(http.MethodGet, "http://127.0.0.1:"+bp+"/", nil)
	if err != nil {
		return err
	}
	portalReq.Host = "blokkeer.helderdns.test"
	portalResp, err := http.DefaultClient.Do(portalReq)
	if err != nil {
		return err
	}
	defer portalResp.Body.Close()
	if portalResp.StatusCode != http.StatusNotFound && portalResp.StatusCode != http.StatusUnavailableForLegalReasons {
		return errors.New("onverwachte status HTTP-blokkeerpagina")
	}
	if err := selfTestHTTPSBlockPage(dir); err != nil {
		return err
	}
	fmt.Println("OK · DNS via UDP en TCP, HTTPS-dashboard, HTTP-blokkeerpagina, optioneel HTTPS-blokkeerportaal en aanmeldbeveiliging")
	return nil
}

func selfTestHTTPSBlockPage(dir string) error {
	cfg, err := openStore(dir)
	if err != nil {
		return err
	}
	if !cfg.cur.Load().Settings.HTTPSPortal {
		return nil
	}
	ca, err := ensureBlockCA(dir)
	if err != nil {
		return err
	}
	p := cfg.cur.Load()
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(ca.pemBytes()) {
		return errors.New("ongeldige HTTPS-blokkeer-CA")
	}
	bindHost, port, err := net.SplitHostPort(blockHTTPSAddr())
	if err != nil {
		return err
	}
	acl, err := newACL(env("HD_LAN", privateLAN))
	if err != nil {
		return err
	}
	var clientIP netip.Addr
	for _, raw := range localIPs() {
		ip, parseErr := netip.ParseAddr(raw)
		if parseErr == nil && acl.allows(ip) {
			clientIP = ip
			break
		}
	}
	if !clientIP.IsValid() {
		return errors.New("HTTPS-blokkeerportaal kan niet zelf worden getest: geen lokaal IP valt binnen HD_LAN")
	}
	host := ""
	for _, rule := range p.Rules {
		if rule.Action == "block" && p.check(rule.Domain, clientIP.String()).Action == "block" {
			host = rule.Domain
			break
		}
	}
	if host == "" {
		for name := range p.byName {
			if p.check(name, clientIP.String()).Action == "block" {
				host = name
				break
			}
		}
	}
	if host == "" {
		fmt.Println("SKIP · HTTPS-portaal aan maar er is geen voor de lokale client geblokkeerd domein om te testen")
		return nil
	}
	testHost := bindHost
	if testHost == "" || testHost == "0.0.0.0" || testHost == "::" {
		testHost = clientIP.String()
	}
	transport := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}, DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
		return (&net.Dialer{Timeout: 2 * time.Second, LocalAddr: &net.TCPAddr{IP: net.IP(clientIP.AsSlice())}}).DialContext(ctx, network, net.JoinHostPort(testHost, port))
	}}
	client := &http.Client{Timeout: 5 * time.Second, Transport: transport}
	defer transport.CloseIdleConnections()
	resp, err := client.Get("https://" + net.JoinHostPort(host, port) + "/")
	if err != nil {
		return fmt.Errorf("HTTPS-blokkeerpagina: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnavailableForLegalReasons {
		return fmt.Errorf("HTTPS-blokkeerpagina gaf HTTP %d, verwacht 451", resp.StatusCode)
	}
	return nil
}
