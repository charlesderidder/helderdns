package main

import (
	"html/template"
	"net"
	"net/http"
	"strings"
)

var blockPageTemplate = template.Must(template.New("block-page").Parse(`<!doctype html>
<html lang="nl">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="robots" content="noindex,nofollow">
<title>{{.Title}} · HelderDNS</title>
<style>
:root{color-scheme:light;--ink:#14213a;--muted:#66758b;--line:#e2e8ef;--mint:#e7f8f2;--green:#008f70;--red:#c84348;--paper:#fff;--bg:#f3f6fa}
*{box-sizing:border-box}body{margin:0;min-height:100vh;display:grid;place-items:center;padding:24px;background:radial-gradient(ellipse at 50% 0%,#e3f6f0 0,transparent 45%),var(--bg);color:var(--ink);font:16px/1.6 system-ui,-apple-system,"Segoe UI",sans-serif}
main{width:min(100%,680px);background:var(--paper);border:1px solid var(--line);border-radius:20px;box-shadow:0 20px 70px #233b5510;padding:clamp(24px,6vw,48px)}
.brand{display:flex;align-items:center;gap:11px;color:#17233a;font-weight:750;font-size:18px;letter-spacing:-.04em}.brand svg{width:34px;height:34px}.brand span{color:var(--green)}
.label{display:inline-flex;align-items:center;gap:8px;margin:28px 0 8px;padding:5px 11px;border-radius:999px;background:#fff0ef;color:var(--red);font-size:13px;font-weight:700}.dot{width:8px;height:8px;border-radius:50%;background:currentColor}h1{margin:0 0 10px;font-size:clamp(24px,5vw,34px);line-height:1.2;letter-spacing:-.035em}p{margin:0;color:var(--muted)}.lead{font-size:17px;color:var(--ink)}dl{margin:28px 0 0;padding:20px 0 0;border-top:1px solid var(--line)}dt{font-size:12px;text-transform:uppercase;letter-spacing:.08em;color:var(--muted);font-weight:700}dd{margin:6px 0 18px;overflow-wrap:anywhere;font:14px/1.6 ui-monospace,SFMono-Regular,Consolas,monospace;color:#33445d;white-space:pre-wrap}.reason{padding:12px 14px;background:var(--mint);border-radius:10px;color:#176b56;white-space:pre-line}.foot{margin-top:26px;font-size:12px;color:#8290a2}
</style>
</head>
<body><main>
<div class="brand"><svg viewBox="0 0 40 40" fill="none" aria-hidden="true"><path d="M20 2.5 35 8v10.8c0 8.5-6 15-15 19-9-4-15-10.5-15-19V8L20 2.5Z" fill="#079873"/><path d="m10 21 5-5 4 8 5-12 3 8h4" stroke="white" stroke-width="2.6" stroke-linecap="round" stroke-linejoin="round"/></svg>Helder<span>DNS</span></div>
<div class="label"><i class="dot"></i>Toegang geblokkeerd</div>
<h1>{{.Title}}</h1>{{if .Message}}<p class="lead" style="white-space:pre-line">{{.Message}}</p>{{end}}
<dl><dt>Je probeerde te bezoeken</dt><dd>{{.URL}}</dd>{{if .Reason}}<dt>Reden</dt><dd class="reason">{{.Reason}}</dd>{{end}}</dl>
<p class="foot">Deze melding is gemaakt door HelderDNS. Denk je dat dit een vergissing is? Neem contact op met je netwerkbeheerder.</p>
</main></body></html>`))

type blockPageData struct {
	Title, Message, URL, Reason string
}

func portalIPv4() net.IP {
	if raw := env("HD_BLOCK_IP", ""); raw != "" {
		ip := net.ParseIP(strings.TrimSpace(raw)).To4()
		if ip == nil || ip.IsLoopback() || ip.IsUnspecified() || ip.IsLinkLocalUnicast() || ip.IsMulticast() {
			return nil
		}
		return ip
	}
	ips := localIPs()
	for _, raw := range ips {
		ip := net.ParseIP(raw).To4()
		if ip != nil && ip.IsPrivate() && !ip.IsLoopback() && !ip.IsLinkLocalUnicast() {
			return ip
		}
	}
	for _, raw := range ips {
		ip := net.ParseIP(raw).To4()
		if ip != nil && !ip.IsLoopback() && !ip.IsLinkLocalUnicast() {
			return ip
		}
	}
	return nil
}

func (a *app) blockPage(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store, max-age=0")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
	if a.demo || !a.dns.acl.allows(peer(r.RemoteAddr)) {
		http.Error(w, "Niet toegestaan", http.StatusForbidden)
		return
	}
	p := a.cfg.cur.Load()
	if p.Settings.Response != "portal" || a.dns.portalIP == nil {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	host := r.Host
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.TrimSuffix(strings.ToLower(strings.Trim(host, "[]")), ".")
	domain, err := normalizeName(host)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	client := peer(r.RemoteAddr).String()
	decision := p.check(domain, client)
	if decision.Action != "block" {
		http.NotFound(w, r)
		return
	}
	if !p.Settings.PortalShowReason {
		decision.Reason = ""
	}
	requestURI := r.URL.RequestURI()
	if requestURI == "" {
		requestURI = "/"
	}
	data := blockPageData{
		Title:   p.Settings.PortalTitle,
		Message: p.Settings.PortalMessage,
		URL:     "http://" + r.Host + requestURI,
		Reason:  decision.Reason,
	}
	w.WriteHeader(http.StatusUnavailableForLegalReasons)
	if r.Method == http.MethodGet {
		_ = blockPageTemplate.Execute(w, data)
	}
}
