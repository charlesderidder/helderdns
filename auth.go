package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const (
	cookieName    = "__Host-hdns"
	sessionLength = 12 * time.Hour
	iterations    = 600000
)

type credential struct {
	Salt string `json:"salt"`
	Hash []byte `json:"hash"`
}
type auth struct {
	path     string
	mu       sync.Mutex
	cred     credential
	sessions map[string]time.Time
	attempts *limiter
}

func loadAuth(dir string) (*auth, error) {
	a := &auth{path: filepath.Join(dir, "beheer.json"), sessions: map[string]time.Time{}, attempts: newLimiter(6, 1.0/30)}
	data, err := os.ReadFile(a.path)
	if err != nil {
		return nil, err
	}
	if err = json.Unmarshal(data, &a.cred); err != nil || len(a.cred.Hash) != 32 || len(a.cred.Salt) < 16 {
		return nil, errors.New("onleesbare login; gebruik reset-password")
	}
	return a, nil
}
func makePassword(path, password string) (credential, error) {
	c := credential{Salt: rand.Text()}
	hash, err := pbkdf2.Key(sha256.New, password, []byte(c.Salt), iterations, 32)
	if err != nil {
		return c, err
	}
	c.Hash = hash
	return c, saveJSON(path, c)
}
func generatePassword(dir string, force bool) error {
	path := filepath.Join(dir, "beheer.json")
	if _, err := os.Stat(path); !force && !os.IsNotExist(err) {
		_, err = loadAuth(dir)
		return err
	}
	pw := rand.Text()
	if _, err := makePassword(path, pw); err != nil {
		return err
	}
	fmt.Printf("\n  Beheerwachtwoord (één keer zichtbaar): %s\n  Bewaar het nu in je wachtwoordmanager.\n\n", pw)
	return nil
}
func (a *auth) matches(pw string) bool {
	if len(pw) > 256 || pw == "" {
		return false
	}
	a.mu.Lock()
	c := a.cred
	a.mu.Unlock()
	key, err := pbkdf2.Key(sha256.New, pw, []byte(c.Salt), iterations, 32)
	return err == nil && subtle.ConstantTimeCompare(c.Hash, key) == 1
}
func (a *auth) session(r *http.Request) bool {
	cookie, err := r.Cookie(cookieName)
	if err != nil {
		return false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return time.Now().Before(a.sessions[cookie.Value])
}
func (a *auth) signIn(w http.ResponseWriter) {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := time.Now()
	oldest := ""
	for k, v := range a.sessions {
		if now.After(v) {
			delete(a.sessions, k)
			continue
		}
		if oldest == "" || v.Before(a.sessions[oldest]) {
			oldest = k
		}
	}
	if len(a.sessions) >= 32 {
		delete(a.sessions, oldest)
	}
	token := rand.Text() + rand.Text()
	a.sessions[token] = now.Add(sessionLength)
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: token, Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode, MaxAge: int(sessionLength / time.Second)})
}
func (a *auth) signOut(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(cookieName); err == nil {
		a.mu.Lock()
		delete(a.sessions, cookie.Value)
		a.mu.Unlock()
	}
	http.SetCookie(w, &http.Cookie{Name: cookieName, Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode, MaxAge: -1})
}
func (a *auth) change(pw string) error {
	if len([]rune(pw)) < 12 || len(pw) > 256 {
		return errors.New("kies minimaal 12 tekens en maximaal 256 bytes")
	}
	c, err := makePassword(a.path, pw)
	if err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.cred = c
	clear(a.sessions)
	return nil
}
func localIPs() []string {
	out := []string{}
	addrs, _ := net.InterfaceAddrs()
	for _, addr := range addrs {
		ip, _, err := net.ParseCIDR(addr.String())
		if err == nil && ip.IsGlobalUnicast() {
			out = append(out, ip.String())
		}
	}
	return out
}
func certFiles(dir string) (string, string) {
	return filepath.Join(dir, "web.crt"), filepath.Join(dir, "web.key")
}
func ensureCert(dir string) error {
	crt, key := certFiles(dir)
	ips := append(localIPs(), "127.0.0.1", "::1")
	if pair, err := tls.LoadX509KeyPair(crt, key); err == nil {
		leaf, err := x509.ParseCertificate(pair.Certificate[0])
		ok := err == nil && time.Until(leaf.NotAfter) > 30*24*time.Hour
		for _, ip := range ips {
			if ok && leaf.VerifyHostname(ip) != nil {
				ok = false
			}
		}
		if ok {
			return nil
		}
	}
	secret, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return err
	}
	id, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return err
	}
	now := time.Now()
	cert := x509.Certificate{SerialNumber: id, Subject: pkix.Name{CommonName: "HelderDNS"}, NotBefore: now.Add(-time.Hour), NotAfter: now.AddDate(1, 0, 0), KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, DNSNames: []string{"helderdns", "helderdns.home.arpa", "localhost"}, BasicConstraintsValid: true}
	for _, ip := range ips {
		cert.IPAddresses = append(cert.IPAddresses, net.ParseIP(ip))
	}
	der, err := x509.CreateCertificate(rand.Reader, &cert, &cert, &secret.PublicKey, secret)
	if err != nil {
		return err
	}
	private, err := x509.MarshalPKCS8PrivateKey(secret)
	if err != nil {
		return err
	}
	if err = writeAtomic(key, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: private})); err != nil {
		return err
	}
	return writeAtomic(crt, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
}
