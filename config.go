package main

import (
	"bufio"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	"golang.org/x/net/idna"
)

var buildCommit = "unknown"

const (
	version      = "1.8.2"
	maxFeeds     = 13
	maxRules     = 5000
	maxNames     = 3_000_000
	fakeFeedURL  = "https://cdn.jsdelivr.net/gh/hagezi/dns-blocklists@latest/adblock/fake.txt"
	fakeFeedName = "HaGeZi · Fake-domeinen"
)

// Config is the serializable part of a policy. The admin hash lives in a separate file.
type Config struct {
	Settings        Settings          `json:"settings"`
	PausedUntil     int64             `json:"pausedUntil"`
	Rules           []Rule            `json:"rules"`
	Records         []Record          `json:"records"`
	Clients         map[string]Client `json:"clients"`
	Lists           []Feed            `json:"lists"`
	PolicyProfiles  []PolicyProfile   `json:"policyProfiles"`
	Schedules       []PolicySchedule  `json:"schedules"`
	DefaultSchedule string            `json:"defaultSchedule"`
}
type Settings struct {
	Upstream         string `json:"upstream"`
	Custom           string `json:"custom"`
	Days             int    `json:"days"`
	Cache            bool   `json:"cache"`
	Response         string `json:"response"`
	PortalTitle      string `json:"portalTitle"`
	PortalMessage    string `json:"portalMessage"`
	PortalShowReason bool   `json:"portalShowReason"`
	HTTPSPortal      bool   `json:"httpsPortal"`
}
type Rule struct {
	ID     string `json:"id"`
	Domain string `json:"domain"`
	Action string `json:"action"`
	Sub    bool   `json:"sub"`
	Client string `json:"client"`
}
type Record struct {
	ID     string `json:"id"`
	Domain string `json:"domain"`
	IP     string `json:"ip"`
}
type Client struct {
	Name       string `json:"name"`
	Kind       string `json:"kind"`
	Bypass     bool   `json:"bypass"`
	ScheduleID string `json:"scheduleId,omitempty"`
}
type Feed struct {
	SmartResponse string `json:"smartResponse,omitempty"`
	ID            string `json:"id"`
	Name          string `json:"name"`
	URL           string `json:"url"`
	Kind          string `json:"kind"`
	Category      string `json:"category"`
	Enabled       bool   `json:"enabled"`
	Count         int    `json:"count"`
	Updated       int64  `json:"updated"`
	Error         string `json:"error"`
}

func defaults() Config {
	return Config{
		Settings: Settings{Upstream: "quad9", Days: 7, Cache: true, Response: "portal", PortalTitle: "Sorry: Je hebt geen toestemming om deze website te bezoeken.", PortalMessage: `<div style="padding:18px;background-color:#f5f6f8;border:1px solid #d8dce3;border-radius:8px">De website is geblokkeerd.</div>`, PortalShowReason: true},
		Rules:    []Rule{{ID: rand.Text(), Domain: "blokkeer.helderdns.test", Action: "block", Sub: true}},
		Records:  []Record{{ID: rand.Text(), Domain: "controle.helderdns.test", IP: "192.0.2.53"}},
		Clients:  make(map[string]Client),
		Lists: []Feed{
			{ID: rand.Text(), Name: "StevenBlack · Unified", URL: "https://raw.githubusercontent.com/StevenBlack/hosts/master/hosts", Kind: "general", Category: "general", Enabled: true},
			{ID: rand.Text(), Name: "KADhosts", URL: "https://raw.githubusercontent.com/PolishFiltersTeam/KADhosts/master/KADhosts.txt", Kind: "security", Category: "security", Enabled: true},
			{ID: rand.Text(), Name: fakeFeedName, URL: fakeFeedURL, Kind: "security", Category: "security", Enabled: true},
			{ID: rand.Text(), Name: "HaGeZi · Threat Intelligence", URL: "https://cdn.jsdelivr.net/gh/hagezi/dns-blocklists@latest/adblock/tif.medium.txt", Kind: "security", Category: "threat"},
			{ID: rand.Text(), Name: "HaGeZi · Adult/NSFW", URL: "https://cdn.jsdelivr.net/gh/hagezi/dns-blocklists@latest/adblock/nsfw.txt", Kind: "general", Category: "adult"},
			{ID: rand.Text(), Name: "HaGeZi · Gokken", URL: "https://cdn.jsdelivr.net/gh/hagezi/dns-blocklists@latest/adblock/gambling.medium.txt", Kind: "general", Category: "gambling"},
			{ID: rand.Text(), Name: "HaGeZi · Sociale netwerken", URL: "https://cdn.jsdelivr.net/gh/hagezi/dns-blocklists@latest/adblock/social.txt", Kind: "general", Category: "social"},
			{ID: rand.Text(), Name: "HaGeZi · Anti-piraterij", URL: "https://cdn.jsdelivr.net/gh/hagezi/dns-blocklists@latest/adblock/anti.piracy.txt", Kind: "general", Category: "piracy"},
		},
		PolicyProfiles:  func() []PolicyProfile { p, _, _ := defaultPolicies(); return p }(),
		Schedules:       func() []PolicySchedule { _, s, _ := defaultPolicies(); return s }(),
		DefaultSchedule: func() string { _, _, id := defaultPolicies(); return id }(),
	}
}

func writeAtomic(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".nieuw-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}
func saveJSON(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(path, append(data, '\n'))
}

func normalizeName(input string) (string, error) {
	x := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(input)), ".")
	if strings.IndexFunc(x, func(r rune) bool { return r > 127 }) != -1 {
		var err error
		x, err = idna.Lookup.ToASCII(x)
		if err != nil {
			return "", errors.New("ongeldige domeinnaam")
		}
	}
	if !validName(x) || net.ParseIP(x) != nil {
		return "", errors.New("gebruik een volledige domeinnaam, zonder protocol, pad, poort of jokerteken")
	}
	return x, nil
}

// Fast path for ASCII names, including service-record labels.
func validName(x string) bool {
	if len(x) < 3 || len(x) > 253 || !strings.Contains(x, ".") {
		return false
	}
	for _, label := range strings.Split(x, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for i := 0; i < len(label); i++ {
			c := label[i]
			if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
				return false
			}
		}
	}
	return true
}
func cleanText(x string, n int) bool {
	return len(x) > 0 && len(x) <= n && strings.IndexFunc(x, unicode.IsControl) == -1
}
func cleanMultiline(x string, n int) bool {
	return len(x) > 0 && len(x) <= n && strings.IndexFunc(x, func(r rune) bool { return unicode.IsControl(r) && r != '\n' }) == -1
}
func cleanIP(x string) (string, error) {
	ip, err := netip.ParseAddr(strings.TrimSpace(x))
	if err != nil || ip.Zone() != "" || ip.IsMulticast() || ip.IsUnspecified() {
		return "", errors.New("ongeldig IP-adres")
	}
	return ip.Unmap().String(), nil
}
func (s Settings) usesPortal() bool {
	return s.Response == "portal" || s.Response == "smart"
}

func (s Settings) blockResponse(d decision) string {
	if s.Response != "smart" {
		return s.Response
	}
	if d.list != nil && d.list.Silent {
		return "nxdomain"
	}
	return "portal"
}

func (s Settings) showPortal(d decision) bool {
	return d.Action == "block" && s.blockResponse(d) == "portal"
}

func (s *Settings) validate() error {
	if !slices.Contains([]int{0, 1, 3, 7, 14, 30}, s.Days) {
		return errors.New("ongeldige bewaartermijn")
	}
	if !slices.Contains([]string{"nxdomain", "zero", "portal", "smart"}, s.Response) {
		return errors.New("ongeldig blokkeerantwoord")
	}
	if s.HTTPSPortal && !s.usesPortal() {
		return errors.New("HTTPS vereist de HelderDNS-blokkeerpagina of Slim blokkeren")
	}
	s.PortalTitle = strings.TrimSpace(s.PortalTitle)
	if s.PortalTitle == "" && s.PortalMessage == "" && !s.PortalShowReason {
		// Older config files predate the portal fields; preserve the useful default.
		s.PortalShowReason = true
	}
	if s.PortalTitle == "" {
		s.PortalTitle = defaults().Settings.PortalTitle
	}
	if !cleanText(s.PortalTitle, 120) {
		return errors.New("titel van de blokkeerpagina is ongeldig of langer dan 120 bytes")
	}
	s.PortalMessage = strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(strings.ReplaceAll(s.PortalMessage, "\r\n", "\n"), "\r", "\n"), "\t", " "))
	if s.PortalMessage == "De website is geblokkeerd." {
		// Upgrade the original plain-text default to a simple styled, safe HTML card.
		s.PortalMessage = defaults().Settings.PortalMessage
	}
	if s.PortalMessage == "" {
		s.PortalMessage = defaults().Settings.PortalMessage
	}
	if !cleanMultiline(s.PortalMessage, 16000) {
		return errors.New("bericht van de blokkeerpagina is ongeldig of te lang")
	}
	s.PortalMessage = sanitizedBlockHTML(s.PortalMessage)
	if len(s.PortalMessage) > 16000 {
		return errors.New("opgeschoonde HTML van de blokkeerpagina is te lang")
	}
	if strings.TrimSpace(s.PortalMessage) == "" {
		s.PortalMessage = sanitizedBlockHTML(defaults().Settings.PortalMessage)
	}
	if s.Upstream == "custom" {
		ip, err := cleanIP(s.Custom)
		if err != nil {
			return err
		}
		addr := netip.MustParseAddr(ip)
		if !addr.IsGlobalUnicast() || slices.Contains(localIPs(), ip) {
			return errors.New("gebruik het IP van een andere DNS-server; geen lus naar HelderDNS")
		}
		s.Custom = ip
	} else if _, ok := providers[s.Upstream]; !ok {
		return errors.New("onbekende DNS-provider")
	} else {
		s.Custom = ""
	}
	return nil
}

type source struct {
	ID       string
	domains  map[string]struct{}
	Silent   bool
	Name     string
	Security bool
	Category string
	Always   bool
}
type policy struct {
	Config
	nameCount int
	sources   []*source
	rules     map[string]Rule
	records   map[string]string
}

// Writers serialize mutations and publish an immutable snapshot; the DNS path
// never waits for a download, a file write or a database query.
type store struct {
	dir string
	mu  sync.Mutex
	cur atomic.Pointer[policy]
}

func (s *store) file(id string) string { return filepath.Join(s.dir, "list-"+id+".txt") }
func openStore(dir string) (*store, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	s := &store{dir: dir}
	var c Config
	path := filepath.Join(dir, "config.json")
	data, err := os.ReadFile(path)
	isNew := os.IsNotExist(err)
	changed := false
	if isNew {
		c = defaults()
		err = saveJSON(path, c)
	} else if err == nil {
		err = json.Unmarshal(data, &c)
	}
	if err != nil {
		return nil, err
	}
	if c.Clients == nil {
		c.Clients = make(map[string]Client)
		changed = !isNew
	}
	if upgradePolicyDefaults(&c) {
		changed = true
	}
	if err = validatePolicyConfig(&c); err != nil {
		return nil, err
	}
	oldPortalMessage := c.Settings.PortalMessage
	if err = c.Settings.validate(); err != nil {
		return nil, err
	}
	changed = changed || oldPortalMessage != c.Settings.PortalMessage
	for i, f := range c.Lists {
		if _, ok := policyCategories[f.Category]; !ok {
			return nil, fmt.Errorf("onbekende categorie voor blokkeerlijst %s", f.Name)
		}
		if !cleanText(f.ID, 64) || strings.ContainsAny(f.ID, `/\\`) {
			return nil, errors.New("ongeldig lijst-ID")
		}
		if _, statErr := os.Stat(s.file(f.ID)); os.IsNotExist(statErr) {
			changed = changed || c.Lists[i].Count != 0 || c.Lists[i].Updated != 0
			c.Lists[i].Count = 0
			c.Lists[i].Updated = 0
		}
	}

	hasFakeFeed := false
	for _, f := range c.Lists {
		if f.URL == fakeFeedURL {
			hasFakeFeed = true
			break
		}
	}
	if !hasFakeFeed && len(c.Lists) < maxFeeds {
		c.Lists = append(c.Lists, Feed{ID: rand.Text(), Name: fakeFeedName, URL: fakeFeedURL, Kind: "security", Category: "security", Enabled: true})
		changed = true
	}
	p, err := s.compile(c, nil, "")
	if err != nil {
		return nil, err
	}
	if changed {
		if err = saveJSON(path, c); err != nil {
			return nil, err
		}
	}
	s.cur.Store(p)
	return s, nil
}

// Each feed owns an immutable index. Count a name once across overlapping
// lists without walking the unchanged indexes when a feed is added.
func (p *policy) containsDomain(name string) bool {
	for _, src := range p.sources {
		if _, ok := src.domains[name]; ok {
			return true
		}
	}
	return false
}

func (s *store) compile(c Config, reuse *policy, changed string) (*policy, error) {
	if err := validatePolicyConfig(&c); err != nil {
		return nil, err
	}
	p := &policy{Config: c, rules: make(map[string]Rule), records: make(map[string]string)}
	for _, r := range c.Rules {
		p.rules[r.Client+"/"+r.Domain] = r
	}
	for _, r := range c.Records {
		p.records[r.Domain] = r.IP
	}
	if reuse != nil {
		p.nameCount = reuse.nameCount
		if changed == "" || slices.ContainsFunc(c.Lists, func(f Feed) bool { return f.ID == changed && f.Error != "" }) {
			p.sources = reuse.sources
			return p, nil
		}
		// Remove only the previous version of this feed from the new snapshot.
		var replaced *source
		for _, src := range reuse.sources {
			if src.ID == changed {
				replaced = src
			} else {
				p.sources = append(p.sources, src)
			}
		}
		if replaced != nil {
			for name := range replaced.domains {
				if !p.containsDomain(name) {
					p.nameCount--
				}
			}
		}
	}
	needed := c.activeCategories()
	for i, f := range c.Lists {
		if reuse != nil && f.ID != changed {
			continue
		}
		if (!f.Enabled && !needed[f.Category]) || f.Count == 0 {
			continue
		}
		file, err := os.Open(s.file(f.ID))
		if err != nil {
			return nil, err
		}
		silent := f.SmartResponse == "nxdomain" || (f.SmartResponse == "" && f.Category == "general" && f.Kind != "security")
		src := &source{ID: f.ID, domains: make(map[string]struct{}, min(f.Count, maxNames)), Name: f.Name, Security: f.Kind == "security", Category: f.Category, Always: f.Enabled, Silent: silent}
		sc := bufio.NewScanner(file)
		for sc.Scan() {
			x := sc.Text()
			if _, duplicate := src.domains[x]; duplicate {
				continue
			}
			src.domains[x] = struct{}{}
			if !p.containsDomain(x) {
				p.nameCount++
			}
			if p.nameCount > maxNames || len(src.domains) > maxNames {
				file.Close()
				return nil, errors.New("te veel unieke domeinen in actieve beleidslijsten")
			}
		}
		file.Close()
		if err = sc.Err(); err != nil {
			return nil, err
		}
		// Keep the configured order for policy precedence after a refresh.
		pos := len(p.sources)
		if reuse != nil {
			pos = 0
			for _, earlier := range c.Lists[:i] {
				if pos < len(p.sources) && p.sources[pos].ID == earlier.ID {
					pos++
				}
			}
		}
		p.sources = slices.Insert(p.sources, pos, src)
	}
	return p, nil
}
func (s *store) update(reindex bool, mutate func(*Config) error) error {
	return s.updateIndex(reindex, "", mutate)
}

func (s *store) updateIndex(reindex bool, changed string, mutate func(*Config) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	old := s.cur.Load()
	var next Config
	b, err := json.Marshal(&old.Config)
	if err != nil {
		return err
	}
	if err = json.Unmarshal(b, &next); err != nil {
		return err
	}
	if err = mutate(&next); err != nil {
		return err
	}
	reuse := old
	if reindex {
		reuse = nil
	}
	p, err := s.compile(next, reuse, changed)
	if err != nil {
		return err
	}
	if err = saveJSON(filepath.Join(s.dir, "config.json"), next); err != nil {
		return err
	}
	s.cur.Store(p)
	return nil
}
func (s *store) rule(r Rule) error {
	return s.saveRules(r, []string{r.Domain})
}

func (s *store) saveRules(r Rule, domains []string) error {
	if len(domains) == 0 || len(domains) > maxRules {
		return errors.New("geef 1 tot 5.000 domeinen op")
	}
	if r.Client != "" {
		var err error
		r.Client, err = cleanIP(r.Client)
		if err != nil {
			return err
		}
	}
	if r.Action != "block" && r.Action != "allow" {
		return errors.New("kies blokkeren of toestaan")
	}
	names := make([]string, 0, len(domains))
	seen := make(map[string]bool, len(domains))
	for i, raw := range domains {
		name, err := normalizeName(raw)
		if err != nil {
			return fmt.Errorf("domein %d: %w", i+1, err)
		}
		if !seen[name] {
			seen[name] = true
			names = append(names, name)
		}
	}
	// Publish one snapshot only after the whole batch passes validation.
	return s.update(false, func(c *Config) error {
		existing := make(map[string]int)
		for i, q := range c.Rules {
			if q.Client == r.Client {
				existing[q.Domain] = i
			}
		}
		for _, name := range names {
			r.Domain = name
			if i, ok := existing[name]; ok {
				r.ID = c.Rules[i].ID
				c.Rules[i] = r
				continue
			}
			if len(c.Rules) >= maxRules {
				return errors.New("maximaal 5.000 handmatige regels. Er is niets opgeslagen.")
			}
			r.ID = rand.Text()
			c.Rules = append(c.Rules, r)
		}
		return nil
	})
}
func (s *store) record(r Record) error {
	var err error
	r.Domain, err = normalizeName(r.Domain)
	if err != nil {
		return err
	}
	r.IP, err = cleanIP(r.IP)
	if err != nil {
		return err
	}
	r.ID = rand.Text()
	return s.update(false, func(c *Config) error {
		for i, q := range c.Records {
			if q.Domain == r.Domain {
				r.ID = q.ID
				c.Records[i] = r
				return nil
			}
		}
		if len(c.Records) >= 1000 {
			return errors.New("maximaal 1.000 lokale records")
		}
		c.Records = append(c.Records, r)
		return nil
	})
}
func (s *store) profile(ip string, cl Client) error {
	ip, err := cleanIP(ip)
	if err != nil {
		return err
	}
	cl.Name = strings.TrimSpace(cl.Name)
	if cl.Name != "" && !cleanText(cl.Name, 64) {
		return errors.New("kies een kortere apparaatnaam")
	}
	if !slices.Contains([]string{"", "monitor", "laptop", "smartphone", "tablet", "tv", "router", "speaker", "server", "gamepad-2", "watch"}, cl.Kind) {
		return errors.New("onbekend type apparaat")
	}
	return s.update(false, func(c *Config) error {
		if cl.Name == "" && !cl.Bypass && cl.ScheduleID == "" && (cl.Kind == "" || cl.Kind == "monitor") {
			delete(c.Clients, ip)
			return nil
		}
		if _, ok := c.Clients[ip]; !ok && len(c.Clients) >= 2000 {
			return errors.New("te veel apparaatprofielen")
		}
		c.Clients[ip] = cl
		return nil
	})
}
func (s *store) remove(kind, id string) error {
	if kind == "policyProfile" || kind == "schedule" {
		return s.removePolicy(kind, id)
	}
	err := s.update(kind == "list", func(c *Config) error {
		switch kind {
		case "rule":
			for i, r := range c.Rules {
				if r.ID == id {
					c.Rules = slices.Delete(c.Rules, i, i+1)
					return nil
				}
			}
		case "record":
			for i, r := range c.Records {
				if r.ID == id {
					c.Records = slices.Delete(c.Records, i, i+1)
					return nil
				}
			}
		case "list":
			for i, r := range c.Lists {
				if r.ID == id {
					c.Lists = slices.Delete(c.Lists, i, i+1)
					return nil
				}
			}
		}
		return fmt.Errorf("niet gevonden; vernieuw de pagina")
	})
	if err == nil && kind == "list" {
		_ = os.Remove(s.file(id))
	}
	return err
}

type decision struct {
	Action   string `json:"action"`
	Reason   string `json:"reason"`
	Security bool   `json:"security"`
	list     *source
}

func listBlock(src *source) decision {
	return decision{Action: "block", Reason: src.Name, Security: src.Security, list: src}
}

func parent(x string) string                         { _, tail, _ := strings.Cut(x, "."); return tail }
func (p *policy) check(name, client string) decision { return p.checkAt(name, client, time.Now()) }
func (p *policy) checkAt(name, client string, now time.Time) decision {
	if p.PausedUntil > now.Unix() {
		return decision{Action: "allow", Reason: "Filter gepauzeerd"}
	}
	if p.Clients[client].Bypass {
		return decision{Action: "allow", Reason: "Apparaat uitgezonderd"}
	}
	profile := p.profileAt(client, now)
	var allowRule *decision
	for _, scope := range []string{client, ""} {
		for d := name; strings.Contains(d, "."); d = parent(d) {
			if r, ok := p.rules[scope+"/"+d]; ok && (d == name || r.Sub) {
				msg := "Regel: "
				if scope != "" {
					msg = "Apparaatregel: "
				}
				matched := decision{Action: r.Action, Reason: msg + d}
				if r.Action == "block" {
					return matched
				}
				if !profile.AllowWins {
					allowRule = &matched
				} else {
					return matched
				}
			}
		}
		if scope == "" {
			break
		}
	}
	var match *source
	for d := name; strings.Contains(d, "."); d = parent(d) {
		for _, src := range p.sources {
			if _, ok := src.domains[d]; !ok {
				continue
			}
			if !src.Always && !slices.Contains(profile.Categories, src.Category) {
				continue
			}
			if src.Security || (allowRule != nil && !profile.AllowWins && !src.Always) {
				return listBlock(src)
			}
			if match == nil {
				match = src
			}
		}
	}
	if match != nil {
		return listBlock(match)
	}
	if allowRule != nil {
		return *allowRule
	}
	return decision{Action: "pass", Reason: "Geen blokkeerregel"}
}
