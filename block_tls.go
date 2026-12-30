package main

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"log"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/netutil"
)

const blockCARootName = "HelderDNS HTTPS Block Page Root CA"

// blockCA contains an installation-specific trust anchor and a bounded cache of
// short-lived certificates. The private CA key is never returned by API routes.
type blockCA struct {
	certPEM []byte
	root    *x509.Certificate
	key     *ecdsa.PrivateKey
	mu      sync.Mutex
	leafs   map[string]tls.Certificate
}

func blockCAPaths(dir string) (string, string) {
	return filepath.Join(dir, "blokkeer-ca.crt"), filepath.Join(dir, "blokkeer-ca.key")
}

func ensureBlockCA(dir string) (*blockCA, error) {
	certPath, keyPath := blockCAPaths(dir)
	certData, certErr := os.ReadFile(certPath)
	keyData, keyErr := os.ReadFile(keyPath)
	if errors.Is(certErr, os.ErrNotExist) && errors.Is(keyErr, os.ErrNotExist) {
		return createBlockCA(certPath, keyPath)
	}
	if certErr != nil || keyErr != nil {
		return nil, errors.New("de HTTPS-blokkeer-CA ontbreekt of is niet leesbaar; herstel de volledige LXC-backup of schakel HTTPS-blokkade uit")
	}
	certInfo, err := os.Lstat(certPath)
	if err != nil || !certInfo.Mode().IsRegular() || certInfo.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("CA-certificaatbestand is geen normaal bestand")
	}
	keyInfo, err := os.Lstat(keyPath)
	if err != nil || !keyInfo.Mode().IsRegular() || keyInfo.Mode()&os.ModeSymlink != 0 || keyInfo.Mode().Perm()&0077 != 0 {
		return nil, errors.New("private CA-sleutel moet een normaal bestand zijn met rechten 0600")
	}
	return parseBlockCA(certData, keyData)
}

func createBlockCA(certPath, keyPath string) (*blockCA, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return nil, err
	}
	now := time.Now()
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: blockCARootName, Organization: []string{"HelderDNS"}},
		NotBefore:    now.Add(-5 * time.Minute), NotAfter: now.AddDate(10, 0, 0),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign | x509.KeyUsageDigitalSignature,
		BasicConstraintsValid: true, IsCA: true, MaxPathLen: 0, MaxPathLenZero: true,
		SubjectKeyId: make([]byte, 20),
	}
	if _, err = rand.Read(tmpl.SubjectKeyId); err != nil {
		return nil, err
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return nil, err
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, err
	}
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})
	if err = writeAtomic(certPath, certPEM); err != nil {
		return nil, err
	}
	if err = os.Chmod(certPath, 0644); err != nil {
		return nil, err
	}
	if err = writeAtomic(keyPath, keyPEM); err != nil {
		return nil, err
	}
	if err = os.Chmod(keyPath, 0600); err != nil {
		return nil, err
	}
	return parseBlockCA(certPEM, keyPEM)
}

func parseBlockCA(certPEM, keyPEM []byte) (*blockCA, error) {
	cb, rest := pem.Decode(certPEM)
	if cb == nil || cb.Type != "CERTIFICATE" || len(bytes.TrimSpace(rest)) != 0 {
		return nil, errors.New("ongeldig PEM-bestand voor HTTPS-blokkeer-CA")
	}
	root, err := x509.ParseCertificate(cb.Bytes)
	if err != nil || !root.IsCA || !root.BasicConstraintsValid || root.KeyUsage&x509.KeyUsageCertSign == 0 || time.Until(root.NotAfter) < 30*24*time.Hour {
		return nil, errors.New("HTTPS-blokkeer-CA is ongeldig of bijna verlopen; draai de CA gecontroleerd opnieuw")
	}
	if err = root.CheckSignatureFrom(root); err != nil {
		return nil, errors.New("HTTPS-blokkeer-CA is niet zelfondertekend")
	}
	kb, rest := pem.Decode(keyPEM)
	if kb == nil || len(bytes.TrimSpace(rest)) != 0 {
		return nil, errors.New("ongeldig PEM-bestand voor private CA-sleutel")
	}
	parsed, err := x509.ParsePKCS8PrivateKey(kb.Bytes)
	if err != nil {
		return nil, errors.New("private CA-sleutel is ongeldig")
	}
	key, ok := parsed.(*ecdsa.PrivateKey)
	if !ok || key.Curve.Params().Name != elliptic.P256().Params().Name {
		return nil, errors.New("private CA-sleutel moet ECDSA P-256 zijn")
	}
	pub, ok := root.PublicKey.(*ecdsa.PublicKey)
	if !ok || pub.X.Cmp(key.X) != 0 || pub.Y.Cmp(key.Y) != 0 {
		return nil, errors.New("CA-certificaat en private sleutel horen niet bij elkaar")
	}
	return &blockCA{certPEM: append([]byte(nil), certPEM...), root: root, key: key, leafs: make(map[string]tls.Certificate)}, nil
}

func (ca *blockCA) fingerprint() string {
	if ca == nil || ca.root == nil {
		return ""
	}
	sum := sha256.Sum256(ca.root.Raw)
	return strings.ToUpper(hex.EncodeToString(sum[:]))
}

func (ca *blockCA) pemBytes() []byte {
	if ca == nil {
		return nil
	}
	return append([]byte(nil), ca.certPEM...)
}

func blockCACertFingerprint(data []byte) (string, error) {
	cb, _ := pem.Decode(data)
	if cb == nil || cb.Type != "CERTIFICATE" {
		return "", errors.New("ongeldig CA-certificaat")
	}
	cert, err := x509.ParseCertificate(cb.Bytes)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(cert.Raw)
	return strings.ToUpper(hex.EncodeToString(sum[:])), nil
}

func (ca *blockCA) certificate(host string) (*tls.Certificate, error) {
	host, err := normalizeName(host)
	if err != nil || net.ParseIP(host) != nil {
		return nil, errors.New("ongeldige TLS-hostnaam")
	}
	now := time.Now()
	ca.mu.Lock()
	defer ca.mu.Unlock()
	if cached, ok := ca.leafs[host]; ok && cached.Leaf != nil && time.Until(cached.Leaf.NotAfter) > time.Hour {
		return &cached, nil
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return nil, err
	}
	end := now.Add(24 * time.Hour)
	if end.After(ca.root.NotAfter) {
		end = ca.root.NotAfter
	}
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: host, Organization: []string{"HelderDNS Block Page"}},
		DNSNames:     []string{host}, NotBefore: now.Add(-2 * time.Minute), NotAfter: end,
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, ca.root, &key.PublicKey, ca.key)
	if err != nil {
		return nil, err
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, err
	}
	pair := tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: leaf}
	if len(ca.leafs) >= 512 {
		for name := range ca.leafs {
			delete(ca.leafs, name)
			break
		}
	}
	ca.leafs[host] = pair
	return &pair, nil
}

func (a *app) getBlockCA() *blockCA {
	a.blockCAMu.RLock()
	defer a.blockCAMu.RUnlock()
	return a.blockCA
}

func (a *app) setBlockCA(ca *blockCA) {
	a.blockCAMu.Lock()
	a.blockCA = ca
	a.blockCAMu.Unlock()
}

func (a *app) blockCertificate(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
	ca := a.getBlockCA()
	if a.demo || !a.cfg.cur.Load().Settings.HTTPSPortal || ca == nil {
		return nil, errors.New("HTTPS-blokkeerpagina staat uit")
	}
	if hello == nil || hello.Conn == nil {
		return nil, errors.New("TLS-clientverbinding ontbreekt")
	}
	ip := peer(hello.Conn.RemoteAddr().String())
	if !a.dns.acl.allows(ip) {
		return nil, errors.New("client valt buiten HD_LAN")
	}
	if a.blockTLSLimiter != nil && !a.blockTLSLimiter.take(ip) {
		return nil, errors.New("te veel HTTPS-blokkeerverbindingen")
	}
	host, err := normalizeName(hello.ServerName)
	if err != nil {
		return nil, errors.New("TLS SNI ontbreekt of is ongeldig")
	}
	if d := a.cfg.cur.Load().check(host, ip.String()); d.Action != "block" {
		return nil, errors.New("TLS-portaal geeft alleen certificaten uit voor geblokkeerde domeinen")
	}
	return ca.certificate(host)
}

func blockHTTPSAddr() string { return env("HD_BLOCK_HTTPS", ":443") }

func validateBlockHTTPSAddr() error {
	_, port, err := net.SplitHostPort(blockHTTPSAddr())
	if err != nil || port != "443" {
		return errors.New("HD_BLOCK_HTTPS moet een geldig bindadres op poort 443 zijn")
	}
	return nil
}

type portalServer struct {
	server *http.Server
	ln     net.Listener
}

// Called at startup or with a.mutate held. Bind before committing settings.
func (a *app) configureBlockTLS(enabled bool, save func() error) error {
	var ln net.Listener
	if enabled && !a.demo && a.blockTLS.Load() == nil {
		if err := validateBlockHTTPSAddr(); err != nil {
			return err
		}
		var err error
		ln, err = net.Listen("tcp", blockHTTPSAddr())
		if err != nil {
			return fmt.Errorf("TCP-poort 443 is niet beschikbaar voor de HTTPS-blokkeerpagina: %w", err)
		}
		defer func() {
			if ln != nil {
				_ = ln.Close()
			}
		}()
	}
	if enabled && !a.demo && a.getBlockCA() == nil {
		ca, err := ensureBlockCA(a.cfg.dir)
		if err != nil {
			return fmt.Errorf("HTTPS-blokkeer-CA kan niet worden ingesteld: %w", err)
		}
		a.setBlockCA(ca)
	}
	if save != nil {
		if err := save(); err != nil {
			return err
		}
	}
	if !enabled {
		a.stopBlockTLS()
	} else if ln != nil {
		a.startBlockTLS(ln)
		ln = nil // ownership transferred to the server
	}
	return nil
}

func (a *app) startBlockTLS(ln net.Listener) {
	cfg := &tls.Config{MinVersion: tls.VersionTLS12, GetCertificate: a.blockCertificate}
	server := &http.Server{Handler: http.HandlerFunc(a.blockPage), TLSConfig: cfg,
		ReadHeaderTimeout: 4 * time.Second, ReadTimeout: 8 * time.Second,
		WriteTimeout: 8 * time.Second, IdleTimeout: 20 * time.Second, MaxHeaderBytes: 8192}
	p := &portalServer{server, ln}
	a.blockTLS.Store(p)
	log.Printf("HTTPS-blokkeerpagina actief op %s (root-CA vereist op clients)", ln.Addr())
	go func() {
		err := server.Serve(tls.NewListener(netutil.LimitListener(ln, 128), cfg))
		if a.blockTLS.CompareAndSwap(p, nil) {
			log.Printf("HTTPS-blokkeerpagina gestopt: %v", err)
			_ = server.Close()
		}
	}()
}

func (a *app) stopBlockTLS() {
	if p := a.blockTLS.Swap(nil); p != nil {
		_ = p.server.Close()
		_ = p.ln.Close() // Serve may not have registered the listener yet.
	}
}
