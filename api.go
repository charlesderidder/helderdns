package main

import (
	"archive/zip"
	"context"
	"embed"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"net"
	"net/http"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

//go:embed web/* extensie/*
var files embed.FS

type app struct {
	cfg             *store
	hist            *history
	dns             *resolver
	blockCAMu       sync.RWMutex
	blockCA         *blockCA
	blockTLSActive  atomic.Bool
	blockTLSLimiter *limiter
	auth            *auth
	admin           acl
	demo            bool
	start           time.Time
	refresh         chan struct{}
	busy            atomic.Bool
	updating        atomic.Bool
	mutate          sync.Mutex
	maintenanceMu   sync.Mutex
}

func jsonOut(w http.ResponseWriter, code int, data any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(data)
}
func fail(w http.ResponseWriter, code int, err string) {
	jsonOut(w, code, map[string]string{"error": err})
}
func decode(r *http.Request, v any) error {
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil || d.Decode(new(any)) != io.EOF {
		return errors.New("ongeldige invoer")
	}
	return nil
}
func validWebHost(host string) bool {
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.ToLower(strings.Trim(host, "[]"))
	return net.ParseIP(host) != nil || host == "helderdns" || host == "localhost" || host == "helderdns.home.arpa"
}
func (a *app) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
	csp := "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; connect-src 'self'; object-src 'none'; base-uri 'none'; form-action 'self'"
	if !a.demo {
		if !a.admin.allows(peer(r.RemoteAddr)) || !validWebHost(r.Host) {
			http.Error(w, "Beheer niet toegestaan vanaf dit adres", 403)
			return
		}
		h.Set("X-Frame-Options", "DENY")
		csp += "; frame-ancestors 'none'"
	}
	h.Set("Content-Security-Policy", csp)
	path := r.URL.Path
	if !strings.HasPrefix(path, "/api/") {
		if r.Method != "GET" && r.Method != "HEAD" {
			w.WriteHeader(405)
			return
		}
		if path == "/" {
			path = "/index.html"
		}
		switch path {
		case "/index.html", "/stijl.css", "/app.js", "/icons.js", "/inter.woff2", "/logo.svg":
			data, err := files.ReadFile("web" + path)
			if err != nil {
				http.NotFound(w, r)
				return
			}
			h.Set("Content-Type", mime.TypeByExtension(filepath.Ext(path)))
			w.Write(data)
		default:
			http.NotFound(w, r)
		}
		return
	}
	if r.Method != "GET" && r.Method != "POST" {
		fail(w, 405, "methode niet toegestaan")
		return
	}
	if r.Method == "POST" {
		origin := r.Header.Get("Origin")
		ct, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if r.Header.Get("X-HelderDNS") != "1" || ct != "application/json" || !a.demo && (origin != "" && origin != "https://"+r.Host || r.Header.Get("Sec-Fetch-Site") == "cross-site") {
			fail(w, 403, "ongeldige herkomst")
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 4<<20)
		if path == "/api/login" && !a.demo {
			a.login(w, r)
			return
		}
	}
	username, role := "demo", "admin"
	if !a.demo {
		var ok bool
		username, role, ok = a.auth.sessionUser(r)
		if !ok {
			fail(w, 401, "log in om verder te gaan")
			return
		}
		if r.Method == "GET" && r.URL.Path == "/api/users" && role != "admin" {
			fail(w, 403, "alleen een beheerder kan accounts bekijken")
			return
		}
		if r.Method == "POST" && role != "admin" && !slices.Contains([]string{"/api/logout", "/api/password", "/api/totp/setup", "/api/totp/enable", "/api/totp/disable", "/api/discovery/scan"}, r.URL.Path) {
			fail(w, 403, "alleen een beheerder kan deze wijziging uitvoeren")
			return
		}
		if r.Method == "POST" && r.URL.Path == "/api/users" {
			a.createUserAPI(w, r)
			return
		}
		if r.Method == "POST" && r.URL.Path == "/api/totp/setup" {
			a.setupTOTPAPI(w, r, username)
			return
		}
		if r.Method == "POST" && r.URL.Path == "/api/discovery/scan" {
			a.scanNetworkAPI(w, r)
			return
		}
	}
	if r.Method == "GET" && r.URL.Path == "/api/block-ca.crt" {
		if a.demo || role != "admin" {
			fail(w, 403, "alleen een beheerder kan de HTTPS-blokkeer-CA downloaden")
			return
		}
		ca := a.getBlockCA()
		if ca == nil {
			fail(w, 404, "HTTPS-blokkeer-CA is nog niet aangemaakt; schakel de HTTPS-blokkeerpagina eerst in")
			return
		}
		w.Header().Set("Content-Type", "application/x-pem-file")
		w.Header().Set("Content-Disposition", `attachment; filename="helderdns-block-ca.crt"`)
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		_, _ = w.Write(ca.pemBytes())
		return
	}
	if r.Method == "POST" && (r.URL.Path == "/api/backup/export" || r.URL.Path == "/api/backup/import") {
		if a.demo {
			fail(w, 403, "backup is alleen beschikbaar in een eigen HelderDNS-installatie")
			return
		}
		if role != "admin" {
			fail(w, 403, "alleen een beheerder kan een configuratieback-up maken of herstellen")
			return
		}
		a.mutate.Lock()
		defer a.mutate.Unlock()
		if !a.auth.session(r) {
			fail(w, 401, "log in om verder te gaan")
			return
		}
		if r.URL.Path == "/api/backup/export" {
			a.exportBackupAPI(w, r)
		} else {
			a.restoreBackupAPI(w, r)
		}
		return
	}
	if r.Method == "GET" {
		a.readAPI(w, r)
		return
	}
	a.mutate.Lock()
	defer a.mutate.Unlock()
	// A simultaneous password rotation or logout may have invalidated this session.
	if !a.demo && !a.auth.session(r) {
		fail(w, 401, "log in om verder te gaan")
		return
	}
	if err := a.writeAPI(w, r); err != nil {
		fail(w, 400, err.Error())
		return
	}
	jsonOut(w, 200, map[string]bool{"ok": true})
}
func (a *app) login(w http.ResponseWriter, r *http.Request) {
	if !a.auth.attempts.take(peer(r.RemoteAddr)) {
		fail(w, 429, "te veel pogingen; wacht 30 seconden")
		return
	}
	var p struct {
		Username string `json:"username"`
		Password string `json:"password"`
		Code     string `json:"code"`
	}
	if decode(r, &p) != nil {
		fail(w, 400, "ongeldige invoer")
		return
	}
	// Atomically authenticate and issue a session with respect to password changes.
	a.mutate.Lock()
	defer a.mutate.Unlock()
	if !a.auth.authenticate(p.Username, p.Password, p.Code) {
		fail(w, 401, "gebruikersnaam, wachtwoord of authenticatorcode onjuist")
		return
	}
	a.auth.signIn(w, strings.ToLower(strings.TrimSpace(p.Username)))
	jsonOut(w, 200, map[string]bool{"ok": true})
}
func (a *app) scanNetworkAPI(w http.ResponseWriter, r *http.Request) {
	_, role, ok := a.auth.sessionUser(r)
	if !ok {
		fail(w, 401, "log in om verder te gaan")
		return
	}
	if role != "admin" {
		fail(w, 403, "alleen een beheerder kan een actieve scan starten")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	devices, scanned, err := a.dns.discovery.scan(ctx)
	if err != nil {
		jsonOut(w, http.StatusServiceUnavailable, map[string]any{"error": err.Error(), "scanned": scanned, "devices": devices})
		return
	}
	jsonOut(w, 200, map[string]any{"scanned": scanned, "responded": len(devices), "devices": devices})
}
func (a *app) exportBackupAPI(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Password string `json:"password"`
	}
	if decode(r, &input) != nil {
		fail(w, 400, "ongeldige invoer")
		return
	}
	backup, err := makeConfigBackup(a.cfg.cur.Load().Config, input.Password)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	if err := a.recordBackup(false); err != nil {
		log.Printf("back-upstatus opslaan: %v", err)
	}
	w.Header().Set("Cache-Control", "no-store")
	jsonOut(w, 200, map[string]string{"backup": backup})
}

func (a *app) restoreBackupAPI(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Password string `json:"password"`
		Backup   string `json:"backup"`
	}
	if decode(r, &input) != nil {
		fail(w, 400, "ongeldige invoer")
		return
	}
	config, err := openConfigBackup(input.Backup, input.Password)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	if config.Settings.Response == "portal" && a.dns.portalIP == nil {
		fail(w, 400, "de herstelde configuratie vraagt om de HTTP-blokkeerpagina, maar deze installatie heeft geen lokaal IPv4-adres")
		return
	}
	if config.Settings.HTTPSPortal && !a.blockTLSActive.Load() {
		if caErr := probeBlockHTTPSAddr(); caErr != nil {
			fail(w, 400, caErr.Error())
			return
		}
	}
	if config.Settings.HTTPSPortal && a.getBlockCA() == nil {
		ca, caErr := ensureBlockCA(a.cfg.dir)
		if caErr != nil {
			fail(w, 400, "HTTPS-blokkeer-CA kan niet worden ingesteld: "+caErr.Error())
			return
		}
		a.setBlockCA(ca)
	}
	oldDays := a.hist.days.Load()
	if err = a.cfg.update(true, func(c *Config) error { *c = config; return nil }); err != nil {
		fail(w, 400, "configuratie kan niet worden hersteld: "+err.Error())
		return
	}
	a.dns.cache.clear()
	a.hist.days.Store(int32(config.Settings.Days))
	if oldDays != int32(config.Settings.Days) {
		if cleanupErr := a.hist.cleanup(false); cleanupErr != nil {
			log.Printf("DNS-historie na configuratieherstel: %v", cleanupErr)
		}
	}
	a.requestRefresh()
	if err := a.recordBackup(true); err != nil {
		log.Printf("herstelstatus opslaan: %v", err)
	}
	w.Header().Set("Cache-Control", "no-store")
	jsonOut(w, 200, map[string]any{"ok": true, "listsRefreshing": true, "httpsRestartRequired": config.Settings.HTTPSPortal != a.blockTLSActive.Load()})
}

func (a *app) createUserAPI(w http.ResponseWriter, r *http.Request) {
	a.mutate.Lock()
	defer a.mutate.Unlock()
	_, role, ok := a.auth.sessionUser(r)
	if !ok {
		fail(w, 401, "log in om verder te gaan")
		return
	}
	if role != "admin" {
		fail(w, 403, "alleen een beheerder kan accounts toevoegen")
		return
	}
	var x struct {
		Username string `json:"username"`
		Role     string `json:"role"`
	}
	if err := decode(r, &x); err != nil {
		fail(w, 400, err.Error())
		return
	}
	password, err := a.auth.createUser(x.Username, x.Role)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	jsonOut(w, 201, map[string]string{"username": strings.ToLower(strings.TrimSpace(x.Username)), "password": password})
}
func (a *app) setupTOTPAPI(w http.ResponseWriter, r *http.Request, username string) {
	if !a.auth.totpAttempts.take(peer(r.RemoteAddr)) {
		fail(w, 429, "te veel 2FA-pogingen; wacht even")
		return
	}
	a.mutate.Lock()
	defer a.mutate.Unlock()
	current, _, ok := a.auth.sessionUser(r)
	if !ok || current != username {
		fail(w, 401, "log in om verder te gaan")
		return
	}
	var x struct {
		Password string `json:"password"`
	}
	if err := decode(r, &x); err != nil {
		fail(w, 400, err.Error())
		return
	}
	secret, uri, err := a.auth.setupTOTP(username, x.Password)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	jsonOut(w, 200, map[string]string{"secret": secret, "uri": uri})
}
func (a *app) readAPI(w http.ResponseWriter, r *http.Request) {
	if len(r.URL.RawQuery) > 2048 {
		fail(w, 400, "filter te lang")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	query := r.URL.Query()
	f := parseFilter(query)
	var data any
	var err error
	switch r.URL.Path {
	case "/api/state":
		p := a.cfg.cur.Load()
		ips := localIPs()
		portalIP := ""
		if a.demo {
			ips = []string{"192.168.178.10"}
			portalIP = "192.168.178.10"
		} else if a.dns.portalIP != nil {
			portalIP = a.dns.portalIP.String()
		}
		user, role := "demo", "admin"
		mfa := false
		if !a.demo {
			user, role, _ = a.auth.sessionUser(r)
			info, ok := a.auth.accountInfo(user)
			mfa = ok && info.TOTPEnabled
		}
		caFingerprint := ""
		if ca := a.getBlockCA(); ca != nil {
			caFingerprint = ca.fingerprint()
		}
		data = map[string]any{"config": p.Config, "version": version, "buildCommit": buildCommit, "demo": a.demo, "started": a.start.Unix(), "now": time.Now().Unix(), "updating": a.busy.Load() || a.updating.Load() || len(a.refresh) > 0, "names": len(p.byName), "ips": ips, "portalIP": portalIP, "blockCAFingerprint": caFingerprint, "httpsPortalListening": a.blockTLSActive.Load(), "cache": a.dns.cache.count(), "dropped": a.hist.dropped.Load(), "upstream": p.Settings.provider().name, "backup": a.backupStatus(), "user": map[string]any{"username": user, "role": role, "totpEnabled": mfa}}
	case "/api/users":
		if a.demo {
			data = []accountSummary{}
		} else {
			data = a.auth.allAccounts()
		}
	case "/api/discovery":
		data = map[string]any{"devices": a.dns.discovery.list(), "lan": env("HD_LAN", privateLAN)}
	case "/api/github-check":
		if a.demo {
			data = map[string]any{"disabled": true, "currentVersion": version}
		} else {
			data, err = a.checkGitHub(ctx)
		}
	case "/api/stats":
		data, err = a.hist.stats(ctx, f)
	case "/api/groups":
		data, err = a.hist.groups(ctx, f, query.Get("by"), 0)
	case "/api/log":
		data, err = a.hist.events(ctx, f, false)
	case "/api/log.csv":
		var result page[event]
		result, err = a.hist.events(ctx, f, true)
		if err == nil {
			exportCSV(w, result.Rows)
			return
		}
	case "/api/extensie.zip":
		sendExtension(w)
		return
	case "/api/check":
		domain, e := normalizeName(f.domain)
		if e != nil {
			fail(w, 400, e.Error())
			return
		}
		if f.client != "" {
			f.client, e = cleanIP(f.client)
			if e != nil {
				fail(w, 400, e.Error())
				return
			}
		}
		p := a.cfg.cur.Load()
		d := p.check(domain, f.client)
		if ip := p.records[domain]; ip != "" && d.Action != "block" {
			d = decision{"local", "Lokaal record: " + ip, false}
		}
		data = d
	default:
		fail(w, 404, "niet gevonden")
		return
	}
	if err != nil {
		log.Printf("statistieken: %v", err)
		fail(w, 500, "statistieken tijdelijk niet beschikbaar")
		return
	}
	jsonOut(w, 200, data)
}
func (a *app) writeAPI(w http.ResponseWriter, r *http.Request) error {
	if a.demo && slices.Contains([]string{"/api/password", "/api/list", "/api/refresh", "/api/login", "/api/logout", "/api/users", "/api/users/delete", "/api/users/role", "/api/totp/setup", "/api/totp/enable", "/api/totp/disable", "/api/discovery/scan"}, r.URL.Path) {
		return errors.New("alleen beschikbaar in je eigen installatie")
	}
	var err error
	username := "demo"
	if !a.demo {
		username, _, _ = a.auth.sessionUser(r)
	}
	switch r.URL.Path {
	case "/api/logout":
		a.auth.signOut(w, r)
	case "/api/update":
		if a.busy.Load() || !a.updating.CompareAndSwap(false, true) {
			return errors.New("er loopt al een update of lijstverversing")
		}
		if err = a.requestGitHubUpdate(r.Context()); err != nil {
			a.updating.Store(false)
			return err
		}
	case "/api/password":
		var x struct {
			Old      string `json:"old"`
			Password string `json:"password"`
		}
		if err = decode(r, &x); err != nil {
			return err
		}
		if !a.auth.attempts.take(peer(r.RemoteAddr)) {
			return errors.New("te veel pogingen; wacht 30 seconden")
		}
		if err = a.auth.changePassword(username, x.Old, x.Password); err == nil {
			a.auth.signIn(w, username)
		}
	case "/api/totp/enable":
		var x struct {
			Code string `json:"code"`
		}
		if !a.auth.totpAttempts.take(peer(r.RemoteAddr)) {
			return errors.New("te veel 2FA-pogingen; wacht even")
		}
		if err = decode(r, &x); err == nil {
			err = a.auth.enableTOTP(username, x.Code)
		}
	case "/api/totp/disable":
		var x struct {
			Password string `json:"password"`
			Code     string `json:"code"`
		}
		if !a.auth.totpAttempts.take(peer(r.RemoteAddr)) {
			return errors.New("te veel 2FA-pogingen; wacht even")
		}
		if err = decode(r, &x); err == nil {
			err = a.auth.disableTOTP(username, x.Password, x.Code)
		}
	case "/api/users/delete":
		var x struct {
			Username string `json:"username"`
		}
		if err = decode(r, &x); err == nil {
			if x.Username == username {
				err = errors.New("gebruik een ander beheeraccount om je eigen account te verwijderen")
			} else {
				err = a.auth.deleteUser(x.Username)
			}
		}
	case "/api/users/role":
		var x struct {
			Username string `json:"username"`
			Role     string `json:"role"`
		}
		if err = decode(r, &x); err == nil {
			if x.Username == username && x.Role != "admin" {
				err = errors.New("gebruik een ander beheeraccount om je eigen rechten te wijzigen")
			} else {
				err = a.auth.setRole(x.Username, x.Role)
			}
		}
	case "/api/settings":
		var s Settings
		if err = decode(r, &s); err != nil {
			return err
		}
		if err = s.validate(); err != nil {
			return err
		}
		if s.Response == "portal" && a.dns.portalIP == nil {
			return errors.New("geen IPv4-adres gevonden voor de HTTP-blokkeerpagina; stel HD_BLOCK_IP in")
		}
		if s.HTTPSPortal {
			if !a.blockTLSActive.Load() {
				if err = probeBlockHTTPSAddr(); err != nil {
					return err
				}
			}
			ca := a.getBlockCA()
			if ca == nil {
				ca, err = ensureBlockCA(a.cfg.dir)
				if err != nil {
					return fmt.Errorf("HTTPS-blokkeer-CA kan niet veilig worden ingesteld: %w", err)
				}
				a.setBlockCA(ca)
			}
		}
		old := a.cfg.cur.Load().Settings
		if err = a.cfg.update(false, func(c *Config) error { c.Settings = s; return nil }); err == nil {
			a.dns.cache.clear()
			a.hist.days.Store(int32(s.Days))
			if old.Days != s.Days {
				err = a.hist.cleanup(false)
			}
		}
	case "/api/clear":
		err = a.hist.cleanup(true)
	case "/api/cache":
		a.dns.cache.clear()
	case "/api/pause":
		var x struct {
			Minutes int `json:"minutes"`
		}
		if err = decode(r, &x); err != nil {
			return err
		}
		if !slices.Contains([]int{0, 5, 15, 30, 60, 120}, x.Minutes) {
			return errors.New("ongeldige pauzeduur")
		}
		err = a.cfg.update(false, func(c *Config) error {
			c.PausedUntil = 0
			if x.Minutes > 0 {
				c.PausedUntil = time.Now().Add(time.Duration(x.Minutes) * time.Minute).Unix()
			}
			return nil
		})
	case "/api/rule":
		var x Rule
		if err = decode(r, &x); err == nil {
			err = a.cfg.rule(x)
		}
	case "/api/record":
		var x Record
		if err = decode(r, &x); err == nil {
			err = a.cfg.record(x)
		}
	case "/api/client":
		var x struct {
			IP string `json:"ip"`
			Client
		}
		if err = decode(r, &x); err == nil {
			err = a.cfg.profile(x.IP, x.Client)
		}
	case "/api/policy-profile":
		var x PolicyProfile
		if err = decode(r, &x); err == nil {
			err = a.cfg.savePolicyProfile(x)
			if err == nil {
				a.requestRefresh()
			}
		}
	case "/api/policy-schedule":
		var x PolicySchedule
		if err = decode(r, &x); err == nil {
			err = a.cfg.savePolicySchedule(x)
			if err == nil {
				a.requestRefresh()
			}
		}
	case "/api/policy-default":
		var x struct {
			ID string `json:"id"`
		}
		if err = decode(r, &x); err == nil {
			err = a.cfg.setDefaultSchedule(x.ID)
			if err == nil {
				a.requestRefresh()
			}
		}
	case "/api/list":
		var x struct {
			Name     string `json:"name"`
			URL      string `json:"url"`
			Kind     string `json:"kind"`
			Category string `json:"category"`
			Enabled  *bool  `json:"enabled"`
		}
		if err = decode(r, &x); err == nil {
			feed := Feed{Name: x.Name, URL: x.URL, Kind: x.Kind, Category: x.Category, Enabled: true}
			if x.Enabled != nil {
				feed.Enabled = *x.Enabled
			}
			err = a.cfg.addFeed(feed)
			if err == nil {
				a.requestRefresh()
			}
		}
	case "/api/toggle":
		var x struct {
			ID      string `json:"id"`
			Enabled bool   `json:"enabled"`
		}
		if err = decode(r, &x); err == nil {
			err = a.cfg.toggleFeed(x.ID, x.Enabled)
			if err == nil && x.Enabled && !a.demo {
				a.requestRefresh()
			}
		}
	case "/api/refresh":
		a.requestRefresh()
	case "/api/delete":
		var x struct {
			Kind string `json:"kind"`
			ID   string `json:"id"`
		}
		if err = decode(r, &x); err == nil {
			err = a.cfg.remove(x.Kind, x.ID)
		}
	default:
		err = errors.New("onbekende opdracht")
	}
	return err
}
func exportCSV(w http.ResponseWriter, rows []event) {
	w.Header().Set("Content-Disposition", `attachment; filename="helderdns-verzoeken.csv"`)
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	out := csv.NewWriter(w)
	out.Comma = ';'
	defer out.Flush()
	_ = out.Write([]string{"Tijd UTC", "IP", "Domein", "Type", "Status", "Reden", "DNS-code", "Microseconden", "Veiligheidslijst"})
	for _, e := range rows {
		values := []string{time.Unix(e.At, 0).UTC().Format(time.RFC3339), e.IP, e.Domain, e.Type, e.Status, e.Reason, e.RCode, strconv.FormatInt(e.Micros, 10), strconv.FormatBool(e.Risk)}
		for i, v := range values {
			if strings.ContainsAny(first(strings.TrimSpace(v)), "=+-@\t\r\n") {
				values[i] = "'" + v
			}
		}
		if out.Write(values) != nil {
			return
		}
	}
}
func first(v string) string {
	if v == "" {
		return ""
	}
	return v[:1]
}
func sendExtension(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="HelderDNS-Formulierwacht.zip"`)
	z := zip.NewWriter(w)
	defer z.Close()
	entries, _ := files.ReadDir("extensie")
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		f, err := z.Create(e.Name())
		if err != nil {
			return
		}
		b, err := files.ReadFile("extensie/" + e.Name())
		if err != nil {
			return
		}
		if _, err = f.Write(b); err != nil {
			log.Print(fmt.Errorf("extensie: %w", err))
			return
		}
	}
}
