package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"database/sql"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestHistory(t *testing.T) {
	ctx := context.Background()
	h, err := openHistory(t.TempDir(), 3)
	must(t, err)
	defer h.close()
	now := time.Now().Unix()
	for i := 0; i < 54; i++ {
		h.record(event{At: now - 2, IP: "10.1.2.3", Domain: "www.test", Type: "AAAA", Status: "cached", Micros: 430})
	}
	h.record(event{At: now - 1, IP: "10.1.2.4", Domain: "phishing.test", Type: "A", Status: "blocked", Risk: true})
	h.record(event{At: now - 4*86400, Domain: "too.old"})
	must(t, h.cleanup(false))
	all := parseFilter(nil)
	stats, err := h.stats(ctx, all)
	must(t, err)
	if s := stats.Summary; s.N != 55 || s.Clients != 2 || s.Blocked != 1 || s.Cached != 54 || s.Risk != 1 || s.Domains != 2 {
		t.Fatalf("bad summary: %+v", s)
	}
	if stats.Domains[0].Key != "www.test" || stats.Devices[0].N != 54 || stats.Blocked[0].Key != "phishing.test" {
		t.Error("bad rankings")
	}
	g, err := h.groups(ctx, all, "domain", 0)
	must(t, err)
	if g.Total != 2 || g.Rows[0].Unique != 1 {
		t.Fatalf("bad groups: %+v", g)
	}
	q := parseFilter(url.Values{"client": {"10.1.2.3"}, "page": {"3"}})
	p, err := h.events(ctx, q, false)
	must(t, err)
	if p.Total != 54 || len(p.Rows) != 4 {
		t.Error(p.Total, len(p.Rows))
	}
	q = parseFilter(url.Values{"q": {"%_"}})
	p, err = h.events(ctx, q, false)
	must(t, err)
	if p.Total != 0 {
		t.Fatal("search treated literal as wildcard")
	}
	q = parseFilter(url.Values{"status": {"risk"}})
	p, err = h.events(ctx, q, false)
	must(t, err)
	if p.Total != 1 {
		t.Fatal("risk filter")
	}
	h.days.Store(0)
	must(t, h.cleanup(false))
	h.record(event{At: now, IP: "10.1.2.3"})
	must(t, h.cleanup(false))
	stats, err = h.stats(ctx, all)
	must(t, err)
	if stats.Summary.N != 0 {
		t.Error("history not disabled")
	}
	var ip string
	if err = h.db.QueryRow("SELECT ip FROM events LIMIT 1").Scan(&ip); err != sql.ErrNoRows {
		t.Error("old IP persisted")
	}
}
func TestExtensionArchiveContainsBothBrowserBuilds(t *testing.T) {
	w := httptest.NewRecorder()
	sendExtension(w)
	archive, err := zip.NewReader(bytes.NewReader(w.Body.Bytes()), int64(w.Body.Len()))
	must(t, err)
	files := map[string]bool{}
	for _, f := range archive.File {
		files[f.Name] = true
	}
	for _, name := range []string{"manifest.json", "manifest.firefox.json", "popup.html", "popup.js", "options.html", "options.js", "adblock.js"} {
		if !files[name] {
			t.Errorf("extension archive missing %s", name)
		}
	}
}

func TestBrowserExtensionOriginValidation(t *testing.T) {
	for _, origin := range []string{
		"chrome-extension://abcdefghijklmnopabcdefghijklmnop",
		"moz-extension://12345678-abcd-1234-abcd-123456789012",
		"moz-extension://{12345678-abcd-1234-abcd-123456789012}",
	} {
		if !browserExtensionOrigin(origin) {
			t.Errorf("valid extension origin rejected: %s", origin)
		}
	}
	for _, origin := range []string{"https://example.com", "chrome-extension://abcdefghijklmnopabcdefghijklmnop/path", "chrome-extension://abcdefghijklmnopabcdefghijklmnop.evil", "moz-extension://id/path"} {
		if browserExtensionOrigin(origin) {
			t.Errorf("invalid extension origin accepted: %s", origin)
		}
	}
}

func TestWebAuthPrivacyAndConfig(t *testing.T) {
	cfg := testStore(t)
	dir := cfg.dir
	pw := rand.Text()
	_, err := makePassword(filepath.Join(dir, "beheer.json"), pw)
	must(t, err)
	auth, err := loadAuth(dir)
	must(t, err)
	allow, err := newACL(privateLAN)
	must(t, err)
	hist, err := openHistory(dir, 7)
	must(t, err)
	defer hist.close()
	a := &app{cfg: cfg, hist: hist, auth: auth, dns: newResolver(cfg, hist, allow), admin: allow, start: time.Now(), refresh: make(chan struct{}, 1)}
	if err = a.setUpdateProgress(updateProgress{State: "running", Phase: "compile", Progress: 62, Message: "Compileren", Target: "v1.7.4"}); err != nil {
		t.Fatal(err)
	}
	const origin = "https://192.168.178.10:8443"
	var cookie *http.Cookie
	req := func(path, body, from string, expected int) *httptest.ResponseRecorder {
		t.Helper()
		method := "GET"
		if body != "" {
			method = "POST"
		}
		r := httptest.NewRequest(method, origin+path, strings.NewReader(body))
		r.RemoteAddr = "192.168.178.25:1234"
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-HelderDNS", "1")
		r.Header.Set("Origin", from)
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		a.ServeHTTP(w, r)
		if w.Code != expected {
			t.Fatalf("%s: got %d want %d: %.150s", path, w.Code, expected, w.Body.String())
		}
		return w
	}
	req("/", "", origin, 200)
	req("/api/state", "", origin, 401)
	req("/api/extensie.zip", "", origin, 401)
	req("/api/login", `{"username":"beheerder","password":""}`, origin, 401)
	login := fmt.Sprintf(`{"username":"beheerder","password":%q}`, pw)
	w := req("/api/login", login, origin, 200)
	cookie = w.Result().Cookies()[0]
	if !cookie.HttpOnly || !cookie.Secure || cookie.SameSite != http.SameSiteStrictMode {
		t.Fatal("unsafe cookie")
	}
	state := req("/api/state", "", origin, 200).Body.String()
	if !strings.Contains(state, `"updateProgress":{"state":"running","phase":"compile","progress":62`) {
		t.Fatal("update progress missing from dashboard state")
	}
	progressReply := req("/api/update-progress", "", origin, 200).Body.String()
	if !strings.Contains(progressReply, `"phase":"compile"`) {
		t.Fatal("dedicated update progress endpoint missing current phase")
	}
	if strings.Contains(state, pw) || strings.Contains(state, "\"hash\"") || strings.Contains(state, "totpSecret") {
		t.Fatal("credentials in API state")
	}
	created := req("/api/users", `{"username":"view-1","role":"viewer"}`, origin, 201)
	var viewer struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	must(t, json.Unmarshal(created.Body.Bytes(), &viewer))
	if viewer.Username != "view-1" || len(viewer.Password) < 30 {
		t.Fatal("invalid one-time account credentials")
	}
	usersReply := req("/api/users", "", origin, 200).Body.String()
	if strings.Contains(usersReply, "password") || strings.Contains(usersReply, "hash") || strings.Contains(usersReply, "Secret") {
		t.Fatal("private auth material in user list")
	}
	req("/api/users/role", `{"username":"view-1","role":"admin"}`, origin, 200)
	req("/api/users/role", `{"username":"view-1","role":"viewer"}`, origin, 200)
	tokenReply := req("/api/tokens", `{"name":"test-extensie"}`, origin, 201)
	var tokenResult struct {
		Token string          `json:"token"`
		Item  apiTokenSummary `json:"item"`
	}
	must(t, json.Unmarshal(tokenReply.Body.Bytes(), &tokenResult))
	if tokenResult.Token == "" || tokenResult.Item.Name != "test-extensie" {
		t.Fatal("API token response missing one-time secret or metadata")
	}
	tokenList := req("/api/tokens", "", origin, 200).Body.String()
	if strings.Contains(tokenList, tokenResult.Token) || strings.Contains(tokenList, "hash") {
		t.Fatal("token listing exposed secret material")
	}
	preflight := httptest.NewRequest(http.MethodOptions, origin+"/api/state", nil)
	preflight.RemoteAddr = "192.168.178.25:1234"
	preflight.Header.Set("Origin", "chrome-extension://abcdefghijklmnopabcdefghijklmnop")
	preflight.Header.Set("Access-Control-Request-Method", "POST")
	preflight.Header.Set("Access-Control-Request-Headers", "authorization,content-type,x-helderdns")
	preflightW := httptest.NewRecorder()
	a.ServeHTTP(preflightW, preflight)
	if preflightW.Code != http.StatusNoContent {
		t.Fatalf("extension preflight returned %d", preflightW.Code)
	}
	if got := preflightW.Header().Get("Access-Control-Allow-Origin"); got != "chrome-extension://abcdefghijklmnopabcdefghijklmnop" {
		t.Fatalf("unexpected extension CORS origin: %q", got)
	}
	extensionReq := httptest.NewRequest(http.MethodPost, origin+"/api/pause", strings.NewReader(`{"minutes":30}`))
	extensionReq.RemoteAddr = "192.168.178.25:1234"
	extensionReq.Header.Set("Origin", "chrome-extension://abcdefghijklmnopabcdefghijklmnop")
	extensionReq.Header.Set("Sec-Fetch-Site", "cross-site")
	extensionReq.Header.Set("Authorization", "Bearer "+tokenResult.Token)
	extensionReq.Header.Set("Content-Type", "application/json")
	extensionReq.Header.Set("X-HelderDNS", "1")
	extensionW := httptest.NewRecorder()
	a.ServeHTTP(extensionW, extensionReq)
	if extensionW.Code != 200 {
		t.Fatalf("token-authenticated extension API request returned %d: %s", extensionW.Code, extensionW.Body.String())
	}
	allowedRule := httptest.NewRequest(http.MethodPost, origin+"/api/rule", strings.NewReader(`{"domain":"extension.test","action":"block","sub":true,"client":""}`))
	allowedRule.RemoteAddr = "192.168.178.25:1234"
	allowedRule.Header.Set("Origin", "chrome-extension://abcdefghijklmnopabcdefghijklmnop")
	allowedRule.Header.Set("Sec-Fetch-Site", "cross-site")
	allowedRule.Header.Set("Authorization", "Bearer "+tokenResult.Token)
	allowedRule.Header.Set("Content-Type", "application/json")
	allowedRule.Header.Set("X-HelderDNS", "1")
	allowedRuleW := httptest.NewRecorder()
	a.ServeHTTP(allowedRuleW, allowedRule)
	if allowedRuleW.Code != 200 {
		t.Fatalf("limited token could not create site rule: %d %s", allowedRuleW.Code, allowedRuleW.Body.String())
	}
	if _, ok := cfg.cur.Load().rules["/extension.test"]; !ok {
		t.Fatal("extension site rule was not saved")
	}
	extensionGet := func(path string, expected int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(http.MethodGet, origin+path, nil)
		r.RemoteAddr = "192.168.178.25:1234"
		r.Header.Set("Origin", "chrome-extension://abcdefghijklmnopabcdefghijklmnop")
		r.Header.Set("Authorization", "Bearer "+tokenResult.Token)
		w := httptest.NewRecorder()
		a.ServeHTTP(w, r)
		if w.Code != expected {
			t.Fatalf("extension GET %s: got %d want %d: %s", path, w.Code, expected, w.Body.String())
		}
		return w
	}
	limitedState := extensionGet("/api/extension/state", 200).Body.String()
	if strings.Contains(limitedState, "config") || strings.Contains(limitedState, "users") {
		t.Fatal("extension status leaked full dashboard state")
	}
	extensionGet("/api/state", 403)
	extensionGet("/api/users", 403)
	badRule := httptest.NewRequest(http.MethodPost, origin+"/api/rule", strings.NewReader(`{"domain":"ads.test","action":"block","sub":true,"client":"192.168.178.2"}`))
	badRule.RemoteAddr = "192.168.178.25:1234"
	badRule.Header.Set("Origin", "chrome-extension://abcdefghijklmnopabcdefghijklmnop")
	badRule.Header.Set("Sec-Fetch-Site", "cross-site")
	badRule.Header.Set("Authorization", "Bearer "+tokenResult.Token)
	badRule.Header.Set("Content-Type", "application/json")
	badRule.Header.Set("X-HelderDNS", "1")
	badRuleW := httptest.NewRecorder()
	a.ServeHTTP(badRuleW, badRule)
	if badRuleW.Code != http.StatusForbidden {
		t.Fatalf("extension token should not create per-client rules: %d", badRuleW.Code)
	}
	req("/api/pause", `{"minutes":5}`, "https://other.example", 403)
	req("/api/pause", `{"minutes":5}`, origin, 200)
	req("/api/pause", `{"minutes":0}`, origin, 200)
	req("/api/client", `{"ip":"10.0.0.8","name":"Telefoon","kind":"smartphone"}`, origin, 200)
	req("/api/rule", `{"domain":"ads.test","action":"block","sub":true}`, origin, 200)
	req("/api/rule", `{"domain":"t.test","action":"block","extra":true}`, origin, 400)
	req("/api/record", `{"domain":"nas.home.arpa","ip":"192.168.178.18"}`, origin, 200)
	req("/api/policy-profile", `{"id":"night-test","name":"Test nacht","categories":["adult"],"allowWins":false}`, origin, 200)
	req("/api/policy-schedule", `{"id":"test-week","name":"Test week","enabled":true,"defaultProfile":"standard","windows":[{"day":1,"start":"22:00","end":"06:00","profile":"night-test"}]}`, origin, 200)
	req("/api/policy-default", `{"id":"test-week"}`, origin, 200)
	req("/api/client", `{"ip":"10.0.0.8","name":"Telefoon","kind":"smartphone","scheduleId":"test-week"}`, origin, 200)
	if cfg.cur.Load().Clients["10.0.0.8"].ScheduleID != "test-week" || cfg.cur.Load().DefaultSchedule != "test-week" {
		t.Fatal("policy schedule assignment was not saved")
	}
	a.dns.portalIP = net.ParseIP("192.0.2.55")
	backupPassword := "correct-horse-battery"
	backupReply := req("/api/backup/export", fmt.Sprintf(`{"password":%q}`, backupPassword), origin, 200)
	var exported struct {
		Backup string `json:"backup"`
	}
	must(t, json.Unmarshal(backupReply.Body.Bytes(), &exported))
	if !strings.HasPrefix(exported.Backup, backupPrefix) {
		t.Fatal("encrypted backup missing")
	}
	req("/api/rule", `{"domain":"temporary.test","action":"block","sub":true}`, origin, 200)
	req("/api/backup/import", fmt.Sprintf(`{"password":%q,"backup":%q}`, backupPassword, exported.Backup), origin, 200)
	if _, ok := cfg.cur.Load().rules["/ads.test"]; !ok {
		t.Fatal("backup restore did not restore DNS rules")
	}
	if _, ok := cfg.cur.Load().rules["/temporary.test"]; ok {
		t.Fatal("backup restore left later rule changes in place")
	}
	w = req("/api/check?domain=x.ads.test", "", origin, 200)
	var d decision
	must(t, json.Unmarshal(w.Body.Bytes(), &d))
	if d.Action != "block" {
		t.Fatal(d)
	}
	req("/api/list", `{"name":"Intranet","url":"http://localhost","kind":"security"}`, origin, 400)
	w = req("/api/extensie.zip", "", origin, 200)
	z, err := zip.NewReader(bytes.NewReader(w.Body.Bytes()), int64(w.Body.Len()))
	must(t, err)
	if _, err = z.Open("manifest.json"); err != nil {
		t.Fatal(err)
	}
	req("/api/settings", `{"days":0,"upstream":"quad9-tls","cache":true,"response":"zero","custom":""}`, origin, 200)
	if hist.days.Load() != 0 {
		t.Error("logging remained enabled")
	}
	a.dns.portalIP = nil
	req("/api/settings", `{"days":0,"upstream":"quad9","cache":true,"response":"portal","custom":""}`, origin, 400)
	a.dns.portalIP = net.ParseIP("192.0.2.55")
	portalLn, err := net.Listen("tcp", "127.0.0.1:0")
	must(t, err)
	a.startBlockTLS(portalLn)
	t.Cleanup(a.stopBlockTLS)
	req("/api/settings", `{"days":0,"upstream":"quad9","cache":true,"response":"portal","custom":"","portalTitle":"Geblokkeerd","portalMessage":"Test","portalShowReason":false,"httpsPortal":true}`, origin, 200)
	caReply := req("/api/block-ca.crt", "", origin, 200)
	if !strings.Contains(caReply.Body.String(), "BEGIN CERTIFICATE") || strings.Contains(caReply.Body.String(), "PRIVATE KEY") {
		t.Fatal("CA download was not public certificate-only PEM")
	}
	newPW := rand.Text()
	w = req("/api/password", fmt.Sprintf(`{"old":%q,"password":%q}`, pw, newPW), origin, 200)
	req("/api/state", "", origin, 401)
	cookie = w.Result().Cookies()[0]
	req("/api/state", "", origin, 200)
	req("/api/logout", "{}", origin, 200)
	req("/api/state", "", origin, 401)
	if auth.matches("beheerder", pw) || !auth.matches("beheerder", newPW) {
		t.Fatal("password rotation failed")
	}
	cookie = nil
	viewerLogin := fmt.Sprintf(`{"username":%q,"password":%q}`, viewer.Username, viewer.Password)
	w = req("/api/login", viewerLogin, origin, 200)
	cookie = w.Result().Cookies()[0]
	state = req("/api/state", "", origin, 200).Body.String()
	if !strings.Contains(state, `"role":"viewer"`) {
		t.Fatal("read-only role missing from state")
	}
	req("/api/users", "", origin, 403)
	req("/api/block-ca.crt", "", origin, 403)
	req("/api/backup/export", `{"password":"correct-horse-battery"}`, origin, 403)
	req("/api/update", `{}`, origin, 403)
	req("/api/pause", `{"minutes":5}`, origin, 403)
	req("/api/policy-profile", `{"id":"x","name":"Viewer edit","categories":[],"allowWins":true}`, origin, 403)
	secretReply := req("/api/totp/setup", fmt.Sprintf(`{"password":%q}`, viewer.Password), origin, 200)
	var setup struct {
		Secret string `json:"secret"`
		URI    string `json:"uri"`
	}
	must(t, json.Unmarshal(secretReply.Body.Bytes(), &setup))
	if setup.Secret == "" || !strings.Contains(setup.URI, "otpauth://totp/") {
		t.Fatal("missing TOTP enrollment secret")
	}
	code, _ := totpCode(setup.Secret, time.Now().Unix()/30)
	req("/api/totp/enable", fmt.Sprintf(`{"code":%q}`, code), origin, 200)
	if info, ok := auth.accountInfo("view-1"); !ok || !info.TOTPEnabled {
		t.Fatal("viewer failed to enable TOTP")
	}
	viewerCookie := cookie
	cookie = nil
	req("/api/login", fmt.Sprintf(`{"username":%q,"password":%q,"code":%q}`, viewer.Username, viewer.Password, code), origin, 401)
	cookie = viewerCookie
	next, _ := totpCode(setup.Secret, time.Now().Unix()/30+1)
	req("/api/totp/disable", fmt.Sprintf(`{"password":%q,"code":%q}`, viewer.Password, next), origin, 200)
	if info, _ := auth.accountInfo("view-1"); info.TOTPEnabled {
		t.Fatal("viewer failed to disable TOTP")
	}
	for _, host := range []string{"example.org:8443", "untrusted.local"} {
		if validWebHost(host) {
			t.Error(host)
		}
	}
	r := httptest.NewRequest("GET", origin+"/", nil)
	r.RemoteAddr = "203.0.113.99:443"
	rec := httptest.NewRecorder()
	a.ServeHTTP(rec, r)
	if rec.Code != 403 {
		t.Error("public request accepted")
	}
}
func TestCertAndExport(t *testing.T) {
	dir := t.TempDir()
	must(t, ensureCert(dir))
	crt, key := certFiles(dir)
	info, err := os.Stat(key)
	must(t, err)
	if info.Mode().Perm()&0077 != 0 {
		t.Fatal("key permissions")
	}
	pair, err := tls.LoadX509KeyPair(crt, key)
	must(t, err)
	a, err := os.ReadFile(crt)
	must(t, err)
	must(t, ensureCert(dir))
	b, err := os.ReadFile(crt)
	must(t, err)
	if len(pair.Certificate) != 1 || !bytes.Equal(a, b) {
		t.Fatal("certificate not stable")
	}
	w := httptest.NewRecorder()
	exportCSV(w, []event{{IP: "10.1.1.1", Domain: "=example", Reason: "@example"}})
	if !strings.Contains(w.Body.String(), "'=example") || !strings.Contains(w.Body.String(), "'@example") {
		t.Fatal("CSV formula guard missing")
	}
}
