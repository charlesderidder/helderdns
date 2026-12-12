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

const (
	version  = "1.3.0"
	maxFeeds = 12
	maxNames = 1200000
)

// Config is the serializable part of a policy. The admin hash lives in a separate file.
type Config struct {
	Settings    Settings          `json:"settings"`
	PausedUntil int64             `json:"pausedUntil"`
	Rules       []Rule            `json:"rules"`
	Records     []Record          `json:"records"`
	Clients     map[string]Client `json:"clients"`
	Lists       []Feed            `json:"lists"`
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
	Name   string `json:"name"`
	Kind   string `json:"kind"`
	Bypass bool   `json:"bypass"`
}
type Feed struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	URL     string `json:"url"`
	Kind    string `json:"kind"`
	Enabled bool   `json:"enabled"`
	Count   int    `json:"count"`
	Updated int64  `json:"updated"`
	Error   string `json:"error"`
}

func defaults() Config {
	return Config{
		Settings: Settings{Upstream: "quad9", Days: 7, Cache: true, Response: "portal", PortalTitle: "Sorry: Je hebt geen toestemming om deze website te bezoeken.", PortalMessage: "De website is geblokkeerd.", PortalShowReason: true},
		Rules:    []Rule{{ID: rand.Text(), Domain: "blokkeer.helderdns.test", Action: "block", Sub: true}},
		Records:  []Record{{ID: rand.Text(), Domain: "controle.helderdns.test", IP: "192.0.2.53"}},
		Clients:  make(map[string]Client),
		Lists: []Feed{
			{ID: rand.Text(), Name: "StevenBlack · Unified", URL: "https://raw.githubusercontent.com/StevenBlack/hosts/master/hosts", Kind: "general", Enabled: true},
			{ID: rand.Text(), Name: "KADhosts", URL: "https://raw.githubusercontent.com/PolishFiltersTeam/KADhosts/master/KADhosts.txt", Kind: "security", Enabled: true},
		},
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
func (s *Settings) validate() error {
	if !slices.Contains([]int{0, 1, 3, 7, 14, 30}, s.Days) {
		return errors.New("ongeldige bewaartermijn")
	}
	if !slices.Contains([]string{"nxdomain", "zero", "portal"}, s.Response) {
		return errors.New("ongeldig blokkeerantwoord")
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
	s.PortalMessage = strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(s.PortalMessage, "\r\n", "\n"), "\r", "\n"))
	if s.PortalMessage == "" {
		s.PortalMessage = defaults().Settings.PortalMessage
	}
	if !cleanMultiline(s.PortalMessage, 600) {
		return errors.New("bericht van de blokkeerpagina is ongeldig of langer dan 600 bytes")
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
	Name     string
	Security bool
}
type policy struct {
	Config
	byName  map[string]*source
	rules   map[string]Rule
	records map[string]string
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
	if os.IsNotExist(err) {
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
	}
	if err = c.Settings.validate(); err != nil {
		return nil, err
	}
	for i, f := range c.Lists {
		if !cleanText(f.ID, 64) || strings.ContainsAny(f.ID, `/\`) {
			return nil, errors.New("ongeldig lijst-ID")
		}
		if _, err := os.Stat(s.file(f.ID)); os.IsNotExist(err) {
			c.Lists[i].Count = 0
			c.Lists[i].Updated = 0
		}
	}
	p, err := s.compile(c, nil)
	if err != nil {
		return nil, err
	}
	s.cur.Store(p)
	return s, nil
}
func (s *store) compile(c Config, index map[string]*source) (*policy, error) {
	p := &policy{Config: c, byName: index, rules: make(map[string]Rule), records: make(map[string]string)}
	for _, r := range c.Rules {
		p.rules[r.Client+"/"+r.Domain] = r
	}
	for _, r := range c.Records {
		p.records[r.Domain] = r.IP
	}
	if index != nil {
		return p, nil
	}
	p.byName = map[string]*source{}
	for _, f := range c.Lists {
		if !f.Enabled || f.Count == 0 {
			continue
		}
		file, err := os.Open(s.file(f.ID))
		if err != nil {
			return nil, err
		}
		src := &source{f.Name, f.Kind == "security"}
		sc := bufio.NewScanner(file)
		for sc.Scan() {
			x := sc.Text()
			if old := p.byName[x]; old == nil || !old.Security {
				p.byName[x] = src
			}
			if len(p.byName) > maxNames {
				file.Close()
				return nil, errors.New("te veel domeinen in actieve lijsten")
			}
		}
		file.Close()
		if err = sc.Err(); err != nil {
			return nil, err
		}
	}
	return p, nil
}
func (s *store) update(reindex bool, mutate func(*Config) error) error {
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
	index := old.byName
	if reindex {
		index = nil
	}
	p, err := s.compile(next, index)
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
	var err error
	r.Domain, err = normalizeName(r.Domain)
	if err != nil {
		return err
	}
	if r.Client != "" {
		r.Client, err = cleanIP(r.Client)
		if err != nil {
			return err
		}
	}
	if r.Action != "block" && r.Action != "allow" {
		return errors.New("kies blokkeren of toestaan")
	}
	r.ID = rand.Text()
	return s.update(false, func(c *Config) error {
		for i, q := range c.Rules {
			if q.Client == r.Client && q.Domain == r.Domain {
				r.ID = q.ID
				c.Rules[i] = r
				return nil
			}
		}
		if len(c.Rules) >= 5000 {
			return errors.New("maximaal 5.000 handmatige regels; gebruik een blokkeerlijst")
		}
		c.Rules = append(c.Rules, r)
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
		if cl.Name == "" && !cl.Bypass && (cl.Kind == "" || cl.Kind == "monitor") {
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
}

func parent(x string) string { _, tail, _ := strings.Cut(x, "."); return tail }
func (p *policy) check(name, client string) decision {
	if p.PausedUntil > time.Now().Unix() {
		return decision{"allow", "Filter gepauzeerd", false}
	}
	if p.Clients[client].Bypass {
		return decision{"allow", "Apparaat uitgezonderd", false}
	}
	for _, scope := range []string{client, ""} {
		for d := name; strings.Contains(d, "."); d = parent(d) {
			if r, ok := p.rules[scope+"/"+d]; ok && (d == name || r.Sub) {
				msg := "Regel: "
				if scope != "" {
					msg = "Apparaatregel: "
				}
				return decision{r.Action, msg + d, false}
			}
		}
		if scope == "" {
			break
		}
	}
	var match *source
	for d := name; strings.Contains(d, "."); d = parent(d) {
		if src := p.byName[d]; src != nil {
			if src.Security {
				return decision{"block", src.Name, true}
			}
			if match == nil {
				match = src
			}
		}
	}
	if match != nil {
		return decision{"block", match.Name, false}
	}
	return decision{"pass", "Geen blokkeerregel", false}
}
