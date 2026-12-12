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
	cfg     *store
	hist    *history
	dns     *resolver
	auth    *auth
	admin   acl
	demo    bool
	start   time.Time
	refresh chan struct{}
	busy    atomic.Bool
	mutate  sync.Mutex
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
		r.Body = http.MaxBytesReader(w, r.Body, 16384)
		if path == "/api/login" && !a.demo {
			a.login(w, r)
			return
		}
	}
	if !a.demo && !a.auth.session(r) {
		fail(w, 401, "log in om verder te gaan")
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
		Password string `json:"password"`
	}
	if decode(r, &p) != nil {
		fail(w, 400, "ongeldige invoer")
		return
	}
	// Atomically authenticate and issue a session with respect to password changes.
	a.mutate.Lock()
	defer a.mutate.Unlock()
	if !a.auth.matches(p.Password) {
		fail(w, 401, "onjuist beheerwachtwoord")
		return
	}
	a.auth.signIn(w)
	jsonOut(w, 200, map[string]bool{"ok": true})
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
		if a.demo {
			ips = []string{"192.168.88.10"}
		}
		data = map[string]any{"config": p.Config, "version": version, "demo": a.demo, "started": a.start.Unix(), "now": time.Now().Unix(), "updating": a.busy.Load() || len(a.refresh) > 0, "names": len(p.byName), "ips": ips, "cache": a.dns.cache.count(), "dropped": a.hist.dropped.Load(), "upstream": p.Settings.provider().name}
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
	if a.demo && slices.Contains([]string{"/api/password", "/api/list", "/api/refresh", "/api/login", "/api/logout"}, r.URL.Path) {
		return errors.New("alleen beschikbaar in je eigen installatie")
	}
	var err error
	switch r.URL.Path {
	case "/api/logout":
		a.auth.signOut(w, r)
	case "/api/password":
		var x struct {
			Old      string `json:"old"`
			Password string `json:"password"`
		}
		if err = decode(r, &x); err != nil {
			return err
		}
		if !a.auth.attempts.take(peer(r.RemoteAddr)) || !a.auth.matches(x.Old) {
			return errors.New("onjuist huidig wachtwoord of te veel pogingen")
		}
		if err = a.auth.change(x.Password); err == nil {
			a.auth.signIn(w)
		}
	case "/api/settings":
		var s Settings
		if err = decode(r, &s); err != nil {
			return err
		}
		if err = s.validate(); err != nil {
			return err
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
	case "/api/list":
		var x Feed
		if err = decode(r, &x); err == nil {
			err = a.cfg.addFeed(x)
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
