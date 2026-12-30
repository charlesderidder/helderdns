package main

import (
	stdhtml "html"
	"html/template"
	"net"
	"net/http"
	"net/url"
	"strings"
	"unicode"

	xhtml "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

var blockHTMLTags = map[string]bool{
	"a": true, "article": true, "b": true, "blockquote": true, "br": true,
	"div": true, "em": true, "footer": true, "h1": true, "h2": true,
	"h3": true, "h4": true, "header": true, "hr": true, "i": true,
	"li": true, "main": true, "ol": true, "p": true, "section": true,
	"small": true, "span": true, "strong": true, "ul": true,
}
var blockHTMLDrop = map[string]bool{"script": true, "style": true, "iframe": true, "object": true, "embed": true, "svg": true, "math": true, "template": true, "form": true}
var blockCSSProps = map[string]bool{
	"background-color": true, "border": true, "border-color": true, "border-radius": true,
	"border-style": true, "border-width": true, "box-shadow": true, "color": true,
	"font-size": true, "font-weight": true, "line-height": true, "margin": true,
	"margin-bottom": true, "margin-top": true, "max-width": true, "padding": true,
	"text-align": true,
}

func safeBlockStyle(raw string) string {
	var out []string
	for _, part := range strings.Split(raw, ";") {
		name, value, ok := strings.Cut(part, ":")
		name, value = strings.ToLower(strings.TrimSpace(name)), strings.TrimSpace(value)
		if !ok || !blockCSSProps[name] || value == "" {
			continue
		}
		low := strings.ToLower(value)
		if strings.Contains(low, "url") || strings.Contains(low, "expression") || strings.ContainsAny(value, `\\{}<>;@`) {
			continue
		}
		safe := true
		for _, r := range value {
			if !(unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune("#(),.% -", r)) {
				safe = false
				break
			}
		}
		if safe {
			out = append(out, name+":"+value)
		}
	}
	return strings.Join(out, ";")
}

func sanitizedBlockHTML(input string) string {
	return renderBlockHTML(input, "")
}

// Keep the configured recipient, subject and any existing draft text.
// Mail clients expect percent-encoded spaces and CRLF line breaks.
func blockMailHref(raw, body string) string {
	u, err := url.Parse(raw)
	if err != nil || !strings.EqualFold(u.Scheme, "mailto") {
		return raw
	}
	encoded := strings.ReplaceAll(url.QueryEscape(body), "+", "%20")
	fields := strings.Split(u.RawQuery, "&")
	for i, field := range fields {
		key, value, _ := strings.Cut(field, "=")
		if !strings.EqualFold(key, "body") {
			continue
		}
		if value != "" {
			value += "%0D%0A%0D%0A"
		}
		fields[i] = "body=" + value + encoded
		u.RawQuery = strings.Join(fields, "&")
		return u.String()
	}
	if u.RawQuery != "" {
		u.RawQuery += "&"
	}
	u.RawQuery += "body=" + encoded
	return u.String()
}

func renderBlockHTML(input, mailBody string) string {
	ctx := &xhtml.Node{Type: xhtml.ElementNode, Data: "div", DataAtom: atom.Div}
	nodes, err := xhtml.ParseFragment(strings.NewReader(input), ctx)
	if err != nil {
		return ""
	}
	var b strings.Builder
	var write func(*xhtml.Node)
	write = func(n *xhtml.Node) {
		switch n.Type {
		case xhtml.TextNode:
			b.WriteString(stdhtml.EscapeString(n.Data))
		case xhtml.ElementNode:
			tag := strings.ToLower(n.Data)
			if blockHTMLDrop[tag] {
				return
			}
			if !blockHTMLTags[tag] {
				for c := n.FirstChild; c != nil; c = c.NextSibling {
					write(c)
				}
				return
			}
			b.WriteByte('<')
			b.WriteString(tag)
			for _, a := range n.Attr {
				key, val := strings.ToLower(a.Key), strings.TrimSpace(a.Val)
				switch key {
				case "style":
					if css := safeBlockStyle(val); css != "" {
						b.WriteString(` style="`)
						b.WriteString(stdhtml.EscapeString(css))
						b.WriteByte('"')
					}
				case "title":
					if len(val) <= 120 && !strings.ContainsAny(val, "\r\n") {
						b.WriteString(` title="`)
						b.WriteString(stdhtml.EscapeString(val))
						b.WriteByte('"')
					}
				case "href":
					if tag == "a" && safeBlockHref(val) {
						if mailBody != "" {
							val = blockMailHref(val, mailBody)
						}
						b.WriteString(` href="`)
						b.WriteString(stdhtml.EscapeString(val))
						b.WriteByte('"')
					}
				}
			}
			if tag == "a" {
				b.WriteString(` rel="noopener noreferrer"`)
			}
			b.WriteByte('>')
			if tag != "br" && tag != "hr" {
				for c := n.FirstChild; c != nil; c = c.NextSibling {
					write(c)
				}
				b.WriteString("</" + tag + ">")
			}
		case xhtml.DocumentNode:
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				write(c)
			}
		}
	}
	for _, n := range nodes {
		write(n)
	}
	return b.String()
}

func safeBlockHref(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.User != nil {
		return false
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https", "mailto":
		return true
	default:
		return false
	}
}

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
main{width:min(100%,760px);background:var(--paper);border:3px solid #f04d43;border-radius:12px;box-shadow:0 20px 70px #233b5510;padding:clamp(22px,5vw,40px)}
.brand{display:flex;align-items:center;gap:11px;color:#17233a;font-weight:750;font-size:18px;letter-spacing:-.04em}.brand svg{width:34px;height:34px}.brand span{color:var(--green)}
.label{display:inline-flex;align-items:center;gap:8px;margin:28px 0 8px;padding:5px 11px;border-radius:999px;background:#fff0ef;color:var(--red);font-size:13px;font-weight:700}.dot{width:8px;height:8px;border-radius:50%;background:currentColor}h1{margin:0 0 10px;font-size:clamp(24px,5vw,34px);line-height:1.2;letter-spacing:-.035em}p{margin:0;color:var(--muted)}.lead{font-size:17px;color:var(--ink)}dl{margin:28px 0 0;padding:20px 0 0;border-top:1px solid var(--line)}dt{font-size:12px;text-transform:uppercase;letter-spacing:.08em;color:var(--muted);font-weight:700}dd{margin:6px 0 18px;overflow-wrap:anywhere;font:14px/1.6 ui-monospace,SFMono-Regular,Consolas,monospace;color:#33445d;white-space:pre-wrap}.reason{padding:12px 14px;background:var(--mint);border-radius:10px;color:#176b56;white-space:pre-line}.foot{margin-top:26px;font-size:12px;color:#8290a2}
</style>
</head>
<body><main>
<div class="brand"><svg viewBox="0 0 40 40" fill="none" aria-hidden="true"><path d="M20 2.5 35 8v10.8c0 8.5-6 15-15 19-9-4-15-10.5-15-19V8L20 2.5Z" fill="#079873"/><path d="m10 21 5-5 4 8 5-12 3 8h4" stroke="white" stroke-width="2.6" stroke-linecap="round" stroke-linejoin="round"/></svg>Helder<span>DNS</span></div>
<div class="label"><i class="dot"></i>Toegang geblokkeerd</div>
<h1>{{.Title}}</h1>{{if .Message}}<div class="lead" style="white-space:pre-line">{{.Message}}</div>{{end}}
<dl><dt>Je probeerde te bezoeken</dt><dd>{{.URL}}</dd>{{if .Reason}}<dt>Reden</dt><dd class="reason">{{.Reason}}</dd>{{end}}</dl>
<p class="foot">Deze melding is gemaakt door HelderDNS. Denk je dat dit een vergissing is? Neem contact op met je netwerkbeheerder.</p>
</main></body></html>`))

type blockPageData struct {
	Title, URL, Reason string
	Message            template.HTML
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
	if !p.Settings.usesPortal() || a.dns.portalIP == nil || r.TLS != nil && !p.Settings.HTTPSPortal {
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
	if r.TLS != nil {
		sni, sniErr := normalizeName(r.TLS.ServerName)
		if sniErr != nil || sni != domain {
			http.Error(w, "Host/SNI mismatch", http.StatusMisdirectedRequest)
			return
		}
	}
	client := peer(r.RemoteAddr).String()
	decision := p.check(domain, client)
	if !p.Settings.showPortal(decision) {
		http.NotFound(w, r)
		return
	}
	if !p.Settings.PortalShowReason && !strings.Contains(decision.Reason, fakeFeedName) {
		decision.Reason = ""
	}
	scheme := "http"
	requestURI := r.URL.RequestURI()
	if requestURI == "" {
		requestURI = "/"
	}
	urlSeen := "http://" + r.Host + requestURI
	if r.TLS != nil {
		// HTTPS URLs may contain tokens in their path/query. Do not reflect these
		// onto the page; the host alone identifies the blocked site.
		scheme = "https"
		urlSeen = scheme + "://" + domain
	}
	// Never include paths or query parameters in an email, even for HTTP.
	message := p.Settings.PortalMessage
	if strings.Contains(strings.ToLower(message), "mailto:") {
		body := "Website: " + scheme + "://" + domain
		if decision.Reason != "" {
			reason := strings.ReplaceAll(decision.Reason, "\r\n", "\n")
			if decision.list != nil {
				reason = "De website staat op een blokkeerlijst.\nBlacklist: " + reason
			}
			body += "\r\nReden: " + strings.ReplaceAll(reason, "\n", "\r\n")
		}
		message = renderBlockHTML(message, body)
	}
	data := blockPageData{
		Title:   p.Settings.PortalTitle,
		Message: template.HTML(message),
		URL:     urlSeen,
		Reason:  decision.Reason,
	}
	w.WriteHeader(http.StatusUnavailableForLegalReasons)
	if r.Method == http.MethodGet {
		_ = blockPageTemplate.Execute(w, data)
	}
}
