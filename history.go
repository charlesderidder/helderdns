package main

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	_ "github.com/mattn/go-sqlite3"
)

const (
	maxRows  = 500000
	pageSize = 25
	binCount = 48
)

type event struct {
	At     int64  `json:"at"`
	IP     string `json:"ip"`
	Domain string `json:"domain"`
	Type   string `json:"type"`
	Status string `json:"status"`
	Reason string `json:"reason"`
	RCode  string `json:"rcode"`
	Micros int64  `json:"us"`
	Risk   bool   `json:"risk"`
}
type item struct {
	e     event
	purge bool
	ack   chan error
}
type history struct {
	db      *sql.DB
	queue   chan item
	done    chan struct{}
	days    atomic.Int32
	dropped atomic.Uint64
}

func openHistory(dir string, days int) (*history, error) {
	uri := url.URL{Scheme: "file", Path: filepath.Join(dir, "verzoeken.sqlite3")}
	db, err := sql.Open("sqlite3", uri.String()+"?_journal_mode=WAL&_busy_timeout=5000&_synchronous=NORMAL&_secure_delete=on")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(4)
	_, err = db.Exec(`CREATE TABLE IF NOT EXISTS events(
		id INTEGER PRIMARY KEY, ts INTEGER NOT NULL, ip TEXT NOT NULL, domain TEXT NOT NULL,
		qtype TEXT NOT NULL, status TEXT NOT NULL, reason TEXT NOT NULL, rcode TEXT NOT NULL,
		us INTEGER NOT NULL, risk INTEGER NOT NULL);
		CREATE INDEX IF NOT EXISTS by_time ON events(ts);
		CREATE INDEX IF NOT EXISTS by_client ON events(ip,ts);
		CREATE INDEX IF NOT EXISTS by_domain ON events(domain,ts);
		CREATE INDEX IF NOT EXISTS by_risk ON events(ts) WHERE risk=1;`)
	if err != nil {
		db.Close()
		return nil, err
	}
	h := &history{db: db, queue: make(chan item, 4096), done: make(chan struct{})}
	h.days.Store(int32(days))
	if err = h.trim(false); err != nil {
		db.Close()
		return nil, err
	}
	go h.writer()
	return h, nil
}
func (h *history) close() { close(h.queue); <-h.done; h.db.Close() }
func (h *history) record(e event) {
	if h.days.Load() == 0 {
		return
	}
	select {
	case h.queue <- item{e: e}:
	default:
		h.dropped.Add(1)
	}
}
func (h *history) cleanup(purge bool) error {
	ack := make(chan error, 1)
	h.queue <- item{purge: purge, ack: ack}
	return <-ack
}
func (h *history) trim(all bool) error {
	d := h.days.Load()
	if all || d == 0 {
		if _, err := h.db.Exec(`DELETE FROM events`); err != nil {
			return err
		}
		_, err := h.db.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`)
		return err
	}
	if _, err := h.db.Exec(`DELETE FROM events WHERE ts < ?`, time.Now().Unix()-86400*int64(d)); err != nil {
		return err
	}
	_, err := h.db.Exec(`DELETE FROM events WHERE id <= (SELECT id FROM events ORDER BY id DESC LIMIT 1 OFFSET ?)`, maxRows)
	return err
}
func (h *history) insert(batch []event) error {
	if len(batch) == 0 || h.days.Load() == 0 {
		return nil
	}
	tx, err := h.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	stmt, err := tx.Prepare(`INSERT INTO events(ts,ip,domain,qtype,status,reason,rcode,us,risk) VALUES(?,?,?,?,?,?,?,?,?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for _, e := range batch {
		if _, err = stmt.Exec(e.At, e.IP, e.Domain, e.Type, e.Status, e.Reason, e.RCode, e.Micros, e.Risk); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Logging is best effort. A slow or full disk must never hold up a DNS reply.
func (h *history) writer() {
	defer close(h.done)
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	clean := time.NewTicker(10 * time.Minute)
	defer clean.Stop()
	batch := make([]event, 0, 256)
	since := 0
	flush := func() {
		if err := h.insert(batch); err != nil {
			log.Printf("DNS-log niet opgeslagen: %v", err)
			h.dropped.Add(uint64(len(batch)))
		}
		since += len(batch)
		batch = batch[:0]
	}
	prune := func() {
		if err := h.trim(false); err != nil {
			log.Printf("Opschonen mislukt: %v", err)
		}
		since = 0
	}
	for {
		select {
		case m, ok := <-h.queue:
			if !ok {
				flush()
				return
			}
			if m.ack != nil {
				flush()
				m.ack <- h.trim(m.purge)
				since = 0
				continue
			}
			batch = append(batch, m.e)
			if len(batch) >= cap(batch) {
				flush()
			}
		case <-ticker.C:
			flush()
		case <-clean.C:
			flush()
			prune()
		}
		if since >= 10000 {
			prune()
		}
	}
}

type filter struct {
	start, end                            int64
	page                                  int
	client, domain, status, search, qtype string
}

func parseFilter(p url.Values) filter {
	duration := map[string]int64{"1h": 3600, "24h": 86400, "7d": 604800, "30d": 2592000}[p.Get("window")]
	if duration == 0 {
		duration = 86400
	}
	page, _ := strconv.Atoi(p.Get("page"))
	now := time.Now().Unix() + 1
	return filter{start: now - duration, end: now, page: min(max(page, 1), 1+maxRows/pageSize), client: p.Get("client"), domain: p.Get("domain"), status: p.Get("status"), search: strings.TrimSpace(strings.ToLower(p.Get("q"))), qtype: p.Get("type")}
}
func (f filter) where() (string, []any) {
	parts := []string{"ts>=?", "ts<?"}
	args := []any{f.start, f.end}
	add := func(s string, v any) { parts = append(parts, s); args = append(args, v) }
	if f.client != "" {
		add("ip=?", f.client)
	}
	if f.domain != "" {
		add("domain=?", f.domain)
	}
	if f.qtype != "" {
		add("qtype=?", f.qtype)
	}
	switch f.status {
	case "":
	case "risk":
		parts = append(parts, "risk=1")
	case "passed":
		parts = append(parts, "status IN ('forwarded','local','cached')")
	default:
		add("status=?", f.status)
	}
	if f.search != "" {
		parts = append(parts, "(instr(domain,?)>0 OR instr(ip,?)>0)")
		args = append(args, f.search, f.search)
	}
	return " WHERE " + strings.Join(parts, " AND "), args
}

type page[T any] struct {
	Rows  []T `json:"rows"`
	Page  int `json:"page"`
	Size  int `json:"size"`
	Total int `json:"total"`
}

func (h *history) events(ctx context.Context, f filter, export bool) (page[event], error) {
	out := page[event]{Rows: []event{}, Page: f.page, Size: pageSize}
	if export {
		out.Page = 1
		out.Size = 20000
	}
	where, args := f.where()
	if err := h.db.QueryRowContext(ctx, "SELECT count(*) FROM events"+where, args...).Scan(&out.Total); err != nil {
		return out, err
	}
	rows, err := h.db.QueryContext(ctx, "SELECT ts,ip,domain,qtype,status,reason,rcode,us,risk FROM events"+where+" ORDER BY ts DESC,id DESC LIMIT ? OFFSET ?", append(args, out.Size, (out.Page-1)*out.Size)...)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var e event
		if err = rows.Scan(&e.At, &e.IP, &e.Domain, &e.Type, &e.Status, &e.Reason, &e.RCode, &e.Micros, &e.Risk); err != nil {
			return out, err
		}
		out.Rows = append(out.Rows, e)
	}
	return out, rows.Err()
}

type group struct {
	Key     string `json:"key"`
	N       int    `json:"n"`
	Blocked int    `json:"blocked"`
	Unique  int    `json:"unique"`
	Risk    int    `json:"risk"`
	Last    int64  `json:"last"`
}

func (h *history) groups(ctx context.Context, f filter, by string, top int) (page[group], error) {
	out := page[group]{Rows: []group{}, Page: f.page, Size: pageSize}
	column, other := "domain", "ip"
	if by == "client" {
		column, other = "ip", "domain"
	} else if by == "type" {
		column = "qtype"
	}
	where, args := f.where()
	unique := "count(DISTINCT " + other + ")"
	if top > 0 {
		out.Size = top
		out.Page = 1
		unique = "0"
	} else if err := h.db.QueryRowContext(ctx, "SELECT count(DISTINCT "+column+") FROM events"+where, args...).Scan(&out.Total); err != nil {
		return out, err
	}
	// All column names and clauses above are constants, filter data is always bound.
	query := fmt.Sprintf("SELECT %s,count(*) n,sum(status='blocked'),%s,sum(risk),max(ts) FROM events%s GROUP BY %s ORDER BY n DESC,%s LIMIT ? OFFSET ?", column, unique, where, column, column)
	rows, err := h.db.QueryContext(ctx, query, append(args, out.Size, (out.Page-1)*out.Size)...)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var g group
		if err = rows.Scan(&g.Key, &g.N, &g.Blocked, &g.Unique, &g.Risk, &g.Last); err != nil {
			return out, err
		}
		out.Rows = append(out.Rows, g)
	}
	return out, rows.Err()
}

type bucketStat struct {
	N       int `json:"n"`
	Blocked int `json:"blocked"`
	Clients int `json:"clients"`
	Errors  int `json:"errors"`
}
type totals struct {
	bucketStat
	Cached  int     `json:"cached"`
	Local   int     `json:"local"`
	Risk    int     `json:"risk"`
	Domains int     `json:"domains"`
	MS      float64 `json:"ms"`
}
type analytics struct {
	Start   int64                `json:"start"`
	End     int64                `json:"end"`
	Summary totals               `json:"summary"`
	Bins    [binCount]bucketStat `json:"bins"`
	Devices []group              `json:"devices"`
	Domains []group              `json:"domains"`
	Blocked []group              `json:"blocked"`
	Types   []group              `json:"types"`
}

func (h *history) stats(ctx context.Context, f filter) (analytics, error) {
	a := analytics{Start: f.start, End: f.end}
	s := &a.Summary
	where, args := f.where()
	err := h.db.QueryRowContext(ctx, `SELECT count(*),total(status='blocked'),total(status='error'),total(status='local'),total(status='cached'),total(risk),count(DISTINCT ip),count(DISTINCT domain),coalesce(avg(us)/1000,0) FROM events`+where, args...).Scan(&s.N, &s.Blocked, &s.Errors, &s.Local, &s.Cached, &s.Risk, &s.Clients, &s.Domains, &s.MS)
	if err != nil {
		return a, err
	}
	rows, err := h.db.QueryContext(ctx, `SELECT (ts-?)*?/? idx,count(*),sum(status='blocked'),count(DISTINCT ip),sum(status='error') FROM events`+where+" GROUP BY idx", append([]any{f.start, binCount, f.end - f.start}, args...)...)
	if err != nil {
		return a, err
	}
	for rows.Next() {
		var i int
		var b bucketStat
		if err = rows.Scan(&i, &b.N, &b.Blocked, &b.Clients, &b.Errors); err != nil {
			rows.Close()
			return a, err
		}
		if i >= 0 && i < binCount {
			a.Bins[i] = b
		}
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return a, err
	}
	for _, task := range []struct {
		by     string
		out    *[]group
		blocks bool
	}{{"client", &a.Devices, false}, {"domain", &a.Domains, false}, {"type", &a.Types, false}, {"domain", &a.Blocked, true}} {
		q := f
		if task.blocks {
			q.status = "blocked"
		}
		g, err := h.groups(ctx, q, task.by, 6)
		if err != nil {
			return a, err
		}
		*task.out = g.Rows
	}
	return a, nil
}
