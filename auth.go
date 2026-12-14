package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base32"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	cookieName    = "__Host-hdns"
	sessionLength = 12 * time.Hour
	iterations    = 600000
	maxUsers      = 32
	maxAPITokens  = 32
)

var usernamePattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{2,31}$`)
var apiTokenIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{16,64}$`)

func validAPITokenID(id string) bool { return apiTokenIDPattern.MatchString(id) }

type credential struct {
	Salt string `json:"salt"`
	Hash []byte `json:"hash"`
}
type account struct {
	Username     string     `json:"username"`
	Role         string     `json:"role"`
	Password     credential `json:"password"`
	TOTPSecret   string     `json:"totpSecret,omitempty"`
	TOTPEnabled  bool       `json:"totpEnabled,omitempty"`
	PendingTOTP  string     `json:"pendingTOTP,omitempty"`
	LastTOTPStep int64      `json:"lastTOTPStep,omitempty"`
}
type apiToken struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Owner   string `json:"owner"`
	Hash    string `json:"hash"`
	Created int64  `json:"created"`
}
type apiTokenSummary struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Owner   string `json:"owner"`
	Created int64  `json:"created"`
}
type authDatabase struct {
	Version   int        `json:"version"`
	Accounts  []account  `json:"accounts"`
	APITokens []apiToken `json:"apiTokens,omitempty"`
}
type accountSummary struct {
	Username    string `json:"username"`
	Role        string `json:"role"`
	TOTPEnabled bool   `json:"totpEnabled"`
}
type webSession struct {
	Username string
	Expires  time.Time
}
type auth struct {
	path         string
	mu           sync.Mutex
	users        map[string]*account
	apiTokens    map[string]apiToken
	sessions     map[string]webSession
	attempts     *limiter
	totpAttempts *limiter
	dummy        credential
}

func validUsername(name string) bool { return usernamePattern.MatchString(name) }
func newAuth(path string) *auth {
	return &auth{path: path, users: map[string]*account{}, apiTokens: map[string]apiToken{}, sessions: map[string]webSession{}, attempts: newLimiter(6, 1.0/30), totpAttempts: newLimiter(6, 1.0/10), dummy: credential{Salt: "helderdns-dummy-auth-salt", Hash: make([]byte, 32)}}
}
func loadAuth(dir string) (*auth, error) {
	a := newAuth(filepath.Join(dir, "beheer.json"))
	data, err := os.ReadFile(a.path)
	if err != nil {
		return nil, err
	}
	var db authDatabase
	if json.Unmarshal(data, &db) == nil && db.Version == 1 && len(db.Accounts) > 0 {
		if len(db.Accounts) > maxUsers {
			return nil, errors.New("te veel beheerdersaccounts")
		}
		for i := range db.Accounts {
			x := db.Accounts[i]
			x.Username = strings.ToLower(x.Username)
			if !validUsername(x.Username) || (x.Role != "admin" && x.Role != "viewer") || len(x.Password.Hash) != 32 || len(x.Password.Salt) < 16 || a.users[x.Username] != nil {
				return nil, errors.New("onleesbare login; gebruik `helderdns reset-login <gebruikersnaam>`")
			}
			if x.TOTPEnabled && !validTOTPSecret(x.TOTPSecret) {
				return nil, errors.New("onleesbare 2FA-instelling; gebruik `helderdns reset-login <gebruikersnaam>`")
			}
			copy := x
			a.users[x.Username] = &copy
		}
		for _, t := range db.APITokens {
			t.Owner = strings.ToLower(t.Owner)
			if !validAPITokenID(t.ID) || !validUsername(t.Owner) || a.users[t.Owner] == nil || !cleanText(t.Name, 48) || len(t.Hash) != 64 || t.Created <= 0 || a.apiTokens[t.ID].ID != "" {
				return nil, errors.New("ongeldig tokenbestand; herstel de aanmeldgegevens via de console")
			}
			if _, err := hex.DecodeString(t.Hash); err != nil {
				return nil, errors.New("ongeldig tokenbestand; herstel de aanmeldgegevens via de console")
			}
			a.apiTokens[t.ID] = t
		}
		return a, nil
	}
	// Backward-compatible migration from the original single-password file.
	var old credential
	if json.Unmarshal(data, &old) != nil || len(old.Hash) != 32 || len(old.Salt) < 16 {
		return nil, errors.New("onleesbare login; gebruik `helderdns reset-login beheerder`")
	}
	a.users["beheerder"] = &account{Username: "beheerder", Role: "admin", Password: old}
	if err := a.persistLocked(); err != nil {
		return nil, fmt.Errorf("oude login kan niet worden bijgewerkt: %w", err)
	}
	return a, nil
}
func derivePassword(password string) (credential, error) {
	c := credential{Salt: randTextSalt()}
	hash, err := pbkdf2.Key(sha256.New, password, []byte(c.Salt), iterations, 32)
	if err != nil {
		return c, err
	}
	c.Hash = hash
	return c, nil
}
func randTextSalt() string { return rand.Text() }
func makePassword(path, password string) (credential, error) {
	c, err := derivePassword(password)
	if err == nil {
		err = saveJSON(path, c)
	}
	return c, err
}
func generatePassword(dir string, force bool) error {
	path := filepath.Join(dir, "beheer.json")
	if _, err := os.Stat(path); !force && !os.IsNotExist(err) {
		_, err = loadAuth(dir)
		return err
	}
	pw := randToken() + randToken()[:8]
	c, err := derivePassword(pw)
	if err != nil {
		return err
	}
	a := newAuth(path)
	a.users["beheerder"] = &account{Username: "beheerder", Role: "admin", Password: c}
	if err = a.persistLocked(); err != nil {
		return err
	}
	fmt.Printf("\n  Gebruikersnaam: beheerder\n  Eenmalig wachtwoord: %s\n  Bewaar dit nu in je wachtwoordmanager.\n\n", pw)
	return nil
}
func randToken() string { return rand.Text() }
func (a *auth) persistLocked() error {
	db := authDatabase{Version: 1, Accounts: make([]account, 0, len(a.users)), APITokens: make([]apiToken, 0, len(a.apiTokens))}
	for _, u := range a.users {
		db.Accounts = append(db.Accounts, *u)
	}
	for _, token := range a.apiTokens {
		db.APITokens = append(db.APITokens, token)
	}
	return saveJSON(a.path, db)
}
func (a *auth) matches(username, password string) bool {
	if len(password) > 256 {
		return false
	}
	a.mu.Lock()
	u := a.users[strings.ToLower(username)]
	c := a.dummy
	if u != nil {
		c = u.Password
	}
	a.mu.Unlock()
	matched := matchesCredential(c, password)
	return u != nil && matched
}
func matchesCredential(c credential, password string) bool {
	if len(password) > 256 || len(c.Hash) != 32 || len(c.Salt) < 16 {
		return false
	}
	key, err := pbkdf2.Key(sha256.New, password, []byte(c.Salt), iterations, 32)
	return err == nil && subtle.ConstantTimeCompare(c.Hash, key) == 1
}
func (a *auth) sessionUser(r *http.Request) (string, string, bool) {
	if cookie, err := r.Cookie(cookieName); err == nil {
		a.mu.Lock()
		s, ok := a.sessions[cookie.Value]
		if ok && time.Now().Before(s.Expires) {
			u := a.users[s.Username]
			if u != nil {
				a.mu.Unlock()
				return s.Username, u.Role, true
			}
		}
		delete(a.sessions, cookie.Value)
		a.mu.Unlock()
	}
	return "", "", false
}
func apiTokenCredentialPresent(r *http.Request) bool {
	parts := strings.Fields(r.Header.Get("Authorization"))
	return len(parts) == 2 && strings.EqualFold(parts[0], "Bearer")
}
func (a *auth) apiTokenUser(r *http.Request) (string, string, bool) {
	parts := strings.Fields(r.Header.Get("Authorization"))
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") || len(parts[1]) > 256 {
		return "", "", false
	}
	got := sha256.Sum256([]byte(parts[1]))
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, token := range a.apiTokens {
		stored, err := hex.DecodeString(token.Hash)
		if err != nil || subtle.ConstantTimeCompare(got[:], stored) != 1 {
			continue
		}
		owner := a.users[token.Owner]
		if owner != nil && owner.Role == "admin" {
			return token.Owner, "extension", true
		}
	}
	return "", "", false
}
func (a *auth) createAPIToken(owner, name string) (apiTokenSummary, string, error) {
	owner = strings.ToLower(owner)
	name = strings.TrimSpace(name)
	if name == "" || !cleanText(name, 48) {
		return apiTokenSummary{}, "", errors.New("geef het token een naam van maximaal 48 tekens")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	user := a.users[owner]
	if user == nil || user.Role != "admin" {
		return apiTokenSummary{}, "", errors.New("alleen een beheerder kan een beheer-token aanmaken")
	}
	if len(a.apiTokens) >= maxAPITokens {
		return apiTokenSummary{}, "", errors.New("maximaal 32 actieve API-tokens")
	}
	secret := "hdns_" + rand.Text() + rand.Text()
	hash := sha256.Sum256([]byte(secret))
	token := apiToken{ID: rand.Text(), Name: name, Owner: owner, Hash: hex.EncodeToString(hash[:]), Created: time.Now().Unix()}
	for a.apiTokens[token.ID].ID != "" {
		token.ID = rand.Text()
	}
	a.apiTokens[token.ID] = token
	if err := a.persistLocked(); err != nil {
		delete(a.apiTokens, token.ID)
		return apiTokenSummary{}, "", err
	}
	return apiTokenSummary{ID: token.ID, Name: token.Name, Owner: token.Owner, Created: token.Created}, secret, nil
}
func (a *auth) apiTokenSummaries() []apiTokenSummary {
	a.mu.Lock()
	defer a.mu.Unlock()
	rows := make([]apiTokenSummary, 0, len(a.apiTokens))
	for _, t := range a.apiTokens {
		rows = append(rows, apiTokenSummary{ID: t.ID, Name: t.Name, Owner: t.Owner, Created: t.Created})
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Created > rows[j].Created })
	return rows
}
func (a *auth) revokeAPIToken(id string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	token, ok := a.apiTokens[id]
	if !ok {
		return errors.New("token niet gevonden")
	}
	delete(a.apiTokens, id)
	if err := a.persistLocked(); err != nil {
		a.apiTokens[id] = token
		return err
	}
	return nil
}
func (a *auth) session(r *http.Request) bool {
	_, _, ok := a.sessionUser(r)
	return ok
}
func (a *auth) signIn(w http.ResponseWriter, username string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := time.Now()
	oldest := ""
	for k, v := range a.sessions {
		if now.After(v.Expires) || a.users[v.Username] == nil {
			delete(a.sessions, k)
			continue
		}
		if oldest == "" || v.Expires.Before(a.sessions[oldest].Expires) {
			oldest = k
		}
	}
	if len(a.sessions) >= 64 {
		delete(a.sessions, oldest)
	}
	token := randToken() + randToken()
	a.sessions[token] = webSession{Username: username, Expires: now.Add(sessionLength)}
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
func (a *auth) revokeUserLocked(username string) {
	for token, s := range a.sessions {
		if s.Username == username {
			delete(a.sessions, token)
		}
	}
}
func (a *auth) changePassword(username, old, next string) error {
	if len([]rune(next)) < 12 || len(next) > 256 {
		return errors.New("kies minimaal 12 tekens en maximaal 256 bytes")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	u := a.users[username]
	if u == nil || !matchesCredential(u.Password, old) {
		return errors.New("onjuist huidig wachtwoord")
	}
	c, err := derivePassword(next)
	if err != nil {
		return err
	}
	oldCredential := u.Password
	u.Password = c
	if err = a.persistLocked(); err != nil {
		u.Password = oldCredential
		return err
	}
	a.revokeUserLocked(username)
	return nil
}
func (a *auth) createUser(username, role string) (string, error) {
	username = strings.ToLower(strings.TrimSpace(username))
	if !validUsername(username) {
		return "", errors.New("gebruik 3–32 letters, cijfers, punt, streepje of underscore")
	}
	if role != "admin" && role != "viewer" {
		return "", errors.New("onbekende rol")
	}
	password := randToken() + randToken()[:8]
	c, err := derivePassword(password)
	if err != nil {
		return "", err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.users) >= maxUsers {
		return "", errors.New("maximaal 32 accounts")
	}
	if a.users[username] != nil {
		return "", errors.New("deze gebruikersnaam bestaat al")
	}
	a.users[username] = &account{Username: username, Role: role, Password: c}
	if err = a.persistLocked(); err != nil {
		delete(a.users, username)
		return "", err
	}
	return password, nil
}
func (a *auth) deleteUser(username string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	u := a.users[username]
	if u == nil {
		return errors.New("account niet gevonden")
	}
	admins := 0
	for _, x := range a.users {
		if x.Role == "admin" {
			admins++
		}
	}
	if u.Role == "admin" && admins <= 1 {
		return errors.New("het laatste beheeraccount kan niet worden verwijderd")
	}
	delete(a.users, username)
	removedTokens := map[string]apiToken{}
	for id, token := range a.apiTokens {
		if token.Owner == username {
			removedTokens[id] = token
			delete(a.apiTokens, id)
		}
	}
	if err := a.persistLocked(); err != nil {
		a.users[username] = u
		for id, token := range removedTokens {
			a.apiTokens[id] = token
		}
		return err
	}
	a.revokeUserLocked(username)
	return nil
}
func (a *auth) setRole(username, role string) error {
	if role != "admin" && role != "viewer" {
		return errors.New("onbekende rol")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	u := a.users[username]
	if u == nil {
		return errors.New("account niet gevonden")
	}
	if u.Role == "admin" && role != "admin" {
		admins := 0
		for _, x := range a.users {
			if x.Role == "admin" {
				admins++
			}
		}
		if admins <= 1 {
			return errors.New("minimaal één beheeraccount is vereist")
		}
	}
	old := u.Role
	u.Role = role
	removedTokens := map[string]apiToken{}
	if old == "admin" && role != "admin" {
		for id, token := range a.apiTokens {
			if token.Owner == username {
				removedTokens[id] = token
				delete(a.apiTokens, id)
			}
		}
	}
	if err := a.persistLocked(); err != nil {
		u.Role = old
		for id, token := range removedTokens {
			a.apiTokens[id] = token
		}
		return err
	}
	a.revokeUserLocked(username)
	return nil
}
func (a *auth) accountInfo(username string) (account, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	u := a.users[username]
	if u == nil {
		return account{}, false
	}
	return account{Username: u.Username, Role: u.Role, TOTPEnabled: u.TOTPEnabled}, true
}
func (a *auth) allAccounts() []accountSummary {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make([]accountSummary, 0, len(a.users))
	for _, u := range a.users {
		out = append(out, accountSummary{Username: u.Username, Role: u.Role, TOTPEnabled: u.TOTPEnabled})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Username < out[j].Username })
	return out
}
func (a *auth) authenticate(username, password, code string) bool {
	username = strings.ToLower(strings.TrimSpace(username))
	a.mu.Lock()
	defer a.mu.Unlock()
	u := a.users[username]
	if u == nil {
		_ = matchesCredential(a.dummy, password)
		return false
	}
	if !matchesCredential(u.Password, password) {
		return false
	}
	if u.TOTPEnabled {
		step, ok := matchingTOTPStep(u.TOTPSecret, code, time.Now(), u.LastTOTPStep)
		if !ok {
			return false
		}
		old := u.LastTOTPStep
		u.LastTOTPStep = step
		if err := a.persistLocked(); err != nil {
			u.LastTOTPStep = old
			return false
		}
	} else if code != "" {
		return false
	}
	return true
}
func newTOTPSecret() (string, error) {
	b := make([]byte, 20)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b), nil
}
func validTOTPSecret(secret string) bool {
	b, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(strings.ToUpper(secret))
	return err == nil && len(b) >= 16
}
func totpCode(secret string, step int64) (string, bool) {
	key, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(strings.ToUpper(secret))
	if err != nil {
		return "", false
	}
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(step))
	mac := hmac.New(sha1.New, key)
	_, _ = mac.Write(msg[:])
	h := mac.Sum(nil)
	offset := h[len(h)-1] & 0x0f
	value := (uint32(h[offset])&0x7f)<<24 | uint32(h[offset+1])<<16 | uint32(h[offset+2])<<8 | uint32(h[offset+3])
	return fmt.Sprintf("%06d", value%1000000), true
}
func matchingTOTPStep(secret, code string, now time.Time, last int64) (int64, bool) {
	if len(code) != 6 {
		return 0, false
	}
	step := now.Unix() / 30
	for candidate := step - 1; candidate <= step+1; candidate++ {
		if candidate <= last {
			continue
		}
		expected, ok := totpCode(secret, candidate)
		if ok && subtle.ConstantTimeCompare([]byte(expected), []byte(code)) == 1 {
			return candidate, true
		}
	}
	return 0, false
}
func (a *auth) setupTOTP(username, password string) (string, string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	u := a.users[username]
	if u == nil || !matchesCredential(u.Password, password) {
		return "", "", errors.New("onjuiste gebruikersnaam of wachtwoord")
	}
	if u.TOTPEnabled {
		return "", "", errors.New("2FA staat al aan; schakel deze eerst uit met wachtwoord en authenticatorcode")
	}
	secret, err := newTOTPSecret()
	if err != nil {
		return "", "", err
	}
	old := u.PendingTOTP
	u.PendingTOTP = secret
	if err = a.persistLocked(); err != nil {
		u.PendingTOTP = old
		return "", "", err
	}
	label := url.QueryEscape("HelderDNS:" + username)
	uri := "otpauth://totp/" + label + "?secret=" + secret + "&issuer=HelderDNS&algorithm=SHA1&digits=6&period=30"
	return secret, uri, nil
}
func (a *auth) enableTOTP(username, code string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	u := a.users[username]
	if u == nil || u.PendingTOTP == "" {
		return errors.New("start eerst het instellen van 2FA")
	}
	step, ok := matchingTOTPStep(u.PendingTOTP, code, time.Now(), -1)
	if !ok {
		return errors.New("de code klopt niet of is verlopen")
	}
	oldSecret, oldEnabled, oldPending, oldStep := u.TOTPSecret, u.TOTPEnabled, u.PendingTOTP, u.LastTOTPStep
	u.TOTPSecret, u.TOTPEnabled, u.PendingTOTP, u.LastTOTPStep = u.PendingTOTP, true, "", step
	if err := a.persistLocked(); err != nil {
		u.TOTPSecret, u.TOTPEnabled, u.PendingTOTP, u.LastTOTPStep = oldSecret, oldEnabled, oldPending, oldStep
		return err
	}
	return nil
}
func (a *auth) disableTOTP(username, password, code string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	u := a.users[username]
	if u == nil || !matchesCredential(u.Password, password) {
		return errors.New("onjuist huidig wachtwoord")
	}
	if !u.TOTPEnabled {
		return errors.New("2FA staat niet aan")
	}
	step, ok := matchingTOTPStep(u.TOTPSecret, code, time.Now(), u.LastTOTPStep)
	if !ok {
		return errors.New("de authenticatorcode klopt niet of is verlopen")
	}
	oldSecret, oldEnabled, oldStep := u.TOTPSecret, u.TOTPEnabled, u.LastTOTPStep
	u.TOTPSecret, u.TOTPEnabled, u.LastTOTPStep = "", false, step
	if err := a.persistLocked(); err != nil {
		u.TOTPSecret, u.TOTPEnabled, u.LastTOTPStep = oldSecret, oldEnabled, oldStep
		return err
	}
	return nil
}
func (a *auth) resetLogin(username string) (string, error) {
	username = strings.ToLower(username)
	pw := randToken() + randToken()[:8]
	c, err := derivePassword(pw)
	if err != nil {
		return "", err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	u := a.users[username]
	if u == nil {
		return "", errors.New("account niet gevonden")
	}
	old := *u
	u.Password, u.TOTPSecret, u.TOTPEnabled, u.PendingTOTP, u.LastTOTPStep = c, "", false, "", 0
	removedTokens := map[string]apiToken{}
	for id, token := range a.apiTokens {
		if token.Owner == username {
			removedTokens[id] = token
			delete(a.apiTokens, id)
		}
	}
	if err = a.persistLocked(); err != nil {
		*u = old
		for id, token := range removedTokens {
			a.apiTokens[id] = token
		}
		return "", err
	}
	a.revokeUserLocked(username)
	return pw, nil
}
func (a *auth) revokeAll() {
	a.mu.Lock()
	clear(a.sessions)
	a.mu.Unlock()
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
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return err
	}
	serial, err := rand.Int(rand.Reader, big.NewInt(1<<62))
	if err != nil {
		return err
	}
	now := time.Now()
	template := x509.Certificate{
		SerialNumber: serial, Subject: pkix.Name{CommonName: "HelderDNS lokaal"},
		NotBefore: now.Add(-5 * time.Minute), NotAfter: now.Add(397 * 24 * time.Hour),
		KeyUsage:    x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, BasicConstraintsValid: true,
		IPAddresses: []net.IP{}, DNSNames: []string{"helderdns", "localhost", "helderdns.home.arpa"},
	}
	for _, text := range ips {
		if ip := net.ParseIP(text); ip != nil {
			template.IPAddresses = append(template.IPAddresses, ip)
		}
	}
	der, err := x509.CreateCertificate(rand.Reader, &template, &template, &priv.PublicKey, priv)
	if err != nil {
		return err
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyDER, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		return err
	}
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})
	if err = writeAtomic(crt, certPEM); err != nil {
		return err
	}
	return writeAtomic(key, keyPEM)
}
