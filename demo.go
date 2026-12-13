package main

// The demo only runs in an ephemeral directory. No real DNS sockets, logins,
// upstream queries or remote list downloads are used in this mode.
import (
	"bytes"
	"context"
	"fmt"
	"math/rand/v2"
	"strings"
	"time"
)

var demoClients = []Client{
	{Name: "MacBook Pro", Kind: "laptop"}, {Name: "iPhone van Lisa", Kind: "smartphone"}, {Name: "Samsung Smart TV", Kind: "tv"}, {Name: "Desktop kantoor", Kind: "monitor"}, {Name: "iPad Air", Kind: "tablet"}, {Name: "Home Assistant", Kind: "server"}, {Name: "Pixel 9", Kind: "smartphone"}, {Name: "Sonos One", Kind: "speaker"}, {Name: "PlayStation 5", Kind: "gamepad-2"}, {Name: "Apple Watch", Kind: "watch"}, {Name: "MikroTik", Kind: "router"}, {Name: "NAS", Kind: "server"}, {Name: "iPhone 15", Kind: "smartphone"}, {Name: "Laptop werk", Kind: "laptop"}, {Name: "Apple TV", Kind: "tv"}, {Name: "Chromecast", Kind: "tv"}, {Name: "iPad mini", Kind: "tablet"}, {Name: "Smart Display", Kind: "monitor"},
}
var demoNames = []string{"www.google.com", "api.spotify.com", "www.youtube.com", "gateway.icloud.com", "www.netflix.com", "teams.microsoft.com", "graph.instagram.com", "www.reddit.com", "maps.google.nl", "images.apple.com", "api.github.com", "www.nu.nl", "store.steampowered.com", "cdn.cloudflare.com", "www.wikipedia.org", "www.bol.com", "fonts.gstatic.com", "clients4.google.com", "www.tweakers.net", "www.nos.nl", "www.knmi.nl", "login.live.com", "www.npo.nl", "outlook.office365.com", "www.twitch.tv", "mqtt.homeassistant.io", "i.ytimg.com", "www.kpn.com", "discovery.meethue.com", "static.whatsapp.net", "www.amazon.nl", "www.ziggo.nl", "time.apple.com", "push.services.mozilla.com", "www.dumpert.nl", "www.rijksmuseum.nl", "play.google.com", "www.ad.nl", "www.rotterdam.nl", "www.ikea.com", "www.anwb.nl", "www.debijenkorf.nl", "bol.com", "www.ah.nl", "www.marktplaats.nl", "www.ing.nl", "www.coolblue.nl", "cdn.discordapp.com", "api.smartthings.com", "download.windowsupdate.com", "www.rabobank.nl", "photos.google.com", "www.hilton.com", "ec.europa.eu", "www.buienradar.nl"}
var ads = []string{"doubleclick.net", "googleadservices.com", "adservice.google.com", "ads.example.net", "analytics.example.com", "metrics.example.org", "ads.test", "tracking.example.net", "pixel.example.com", "stats.example.org", "banner.example.net", "telemetry.example.org"}
var threats = []string{"pakket-controle.test", "account-melding.example", "spoedbetaling.test", "factuur-help.test", "loterij-prijs.example"}

func demoIP(i int) string {
	return fmt.Sprintf("192.168.178.%d", []int{21, 34, 17, 42, 29, 7, 35, 64, 56, 32, 1, 12, 51, 28, 14, 81, 76, 99}[i])
}
func (a *app) demoEvent(r *rand.Rand, ts int64, rate, active int) event {
	i := r.IntN(active)
	if r.IntN(100) < 78 {
		i = min(i, r.IntN(active), r.IntN(active))
	}
	if r.IntN(10) == 0 {
		i = 0
	}
	j := r.IntN(len(demoNames))
	if r.IntN(10) < 7 {
		j = min(j, r.IntN(len(demoNames)), r.IntN(len(demoNames)))
	}
	n := r.IntN(100)
	switch {
	case n < 9:
		j = 0
	case n < 16:
		j = 1
	case n < 21:
		j = 2
	case n < 25:
		j = 3
	case n < 28:
		j = 4
	case n < 30:
		j = 5
	}
	name := demoNames[j]
	if r.IntN(100) < rate {
		name = ads[min(r.IntN(len(ads)), r.IntN(len(ads)))]
		if r.IntN(250) == 0 {
			name = threats[r.IntN(len(threats))]
		}
	} else if r.IntN(80) == 0 {
		name = "nas.home.arpa"
	}
	ev := event{IP: demoIP(i), At: ts, Domain: name, RCode: "NOERROR", Type: []string{"A", "AAAA", "A", "HTTPS", "AAAA", "A", "A", "A", "A", "A", "AAAA"}[r.IntN(11)], Micros: int64(60 + r.IntN(500))}
	p := a.cfg.cur.Load()
	d := p.check(name, ev.IP)
	switch {
	case d.Action == "block":
		ev.Status = "blocked"
		ev.Risk = d.Security
		ev.Reason = d.Reason
		if p.Settings.Response == "nxdomain" {
			ev.RCode = "NXDOMAIN"
		}
	case p.records[name] != "":
		ev.Status = "local"
		ev.Reason = "Lokaal DNS-record"
	case p.Settings.Cache && r.IntN(100) < 34:
		ev.Status = "cached"
		ev.Reason = "DNS-cache"
	case r.IntN(1000) == 0:
		ev.Status = "error"
		ev.Reason = "Upstream"
		ev.RCode = "SERVFAIL"
	default:
		ev.Status = "forwarded"
		ev.Reason = p.Settings.provider().name
		ev.Micros = int64(4500 + r.IntN(24500))
	}
	return ev
}
func (a *app) seedDemo() error {
	err := a.cfg.update(false, func(c *Config) error {
		for i, d := range demoClients {
			c.Clients[demoIP(i)] = d
		}
		return nil
	})
	if err != nil {
		return err
	}
	for i, f := range a.cfg.cur.Load().Lists {
		var data bytes.Buffer
		names := []string{}
		n := 2000
		switch f.Category {
		case "general":
			names, n = ads, 87404
		case "security":
			names, n = threats, 53618
		case "threat":
			names = threats
		case "adult":
			names = []string{"adult-example.test", "nsfw-example.test"}
		case "gambling":
			names = []string{"casino-example.test", "bet-example.test"}
		case "social":
			names = []string{"social-example.test", "chat-example.test"}
		case "piracy":
			names = []string{"piracy-example.test", "torrent-example.test"}
		}
		data.WriteString(strings.Join(names, "\n") + "\n")
		for j := len(names); j < n; j++ {
			fmt.Fprintf(&data, "demo-%d-%d.test\n", i, j)
		}
		if err = a.cfg.publish(f.ID, data.Bytes(), n, nil); err != nil {
			return err
		}
	}
	for _, record := range []Record{{Domain: "nas.home.arpa", IP: "192.168.178.12"}, {Domain: "printer.home.arpa", IP: "192.168.178.30"}} {
		if err = a.cfg.record(record); err != nil {
			return err
		}
	}
	for _, r := range []Rule{{Domain: "nieuwsbrief.example", Sub: true, Action: "block"}, {Domain: "video.example.com", Sub: true, Action: "allow", Client: demoIP(2)}} {
		if err = a.cfg.rule(r); err != nil {
			return err
		}
	}
	// Synthetic half-hour volumes, including a quieter night.
	pattern := []int{700, 805, 723, 640, 880, 920, 825, 1050, 1490, 1340, 1550, 1190, 1250, 930, 1000, 746, 625, 696, 440, 380, 226, 315, 235, 170, 223, 180, 310, 280, 425, 735, 690, 940, 1290, 1020, 1160, 1020, 1320, 1850, 1690, 1460, 1630, 1230, 1420, 1200, 970, 1090, 1420, 1280}
	r := rand.New(rand.NewPCG(81, 43))
	now := time.Now().Unix()
	for day := 6; day >= 0; day-- {
		batch := make([]event, 0, 50000)
		for i, base := range pattern {
			n := base + r.IntN(70)
			if day > 0 {
				n = n * (50 + r.IntN(45)) / 100
			}
			start := now - int64(day+1)*86400 + int64(i*1800)
			rate := 12 + r.IntN(11)
			active := min(len(demoClients), 5+base/180+r.IntN(7))
			if i == 37 {
				active = len(demoClients)
			}
			for k := 0; k < n; k++ {
				batch = append(batch, a.demoEvent(r, start+int64(k*1800/n), rate, active))
			}
		}
		if err := a.hist.insert(batch); err != nil {
			return err
		}
	}
	return nil
}
func (a *app) demoLoop(ctx context.Context) {
	r := rand.New(rand.NewPCG(34, 982))
	tick := time.NewTicker(1350 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case t := <-tick.C:
			a.hist.record(a.demoEvent(r, t.Unix(), 18, len(demoClients)))
		}
	}
}
