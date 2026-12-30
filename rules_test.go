package main

import (
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBulkRules(t *testing.T) {
	s := testStore(t)
	a := &app{cfg: s}
	post := func(body string) error {
		r := httptest.NewRequest("POST", "/api/rules", strings.NewReader(body))
		return a.writeAPI(httptest.NewRecorder(), r)
	}
	const ip = "192.168.178.20"
	must(t, s.rule(Rule{Domain: "one.example", Action: "allow", Client: ip}))
	before := s.cur.Load()
	must(t, post(`{"domains":["ONE.example.","two.example","one.example","Bücher.example","xn--bcher-kva.example"],"action":"block","sub":true,"client":"192.168.178.20"}`))
	p := s.cur.Load()
	if len(p.Rules) != len(before.Rules)+2 || p.rules[ip+"/one.example"].ID != before.rules[ip+"/one.example"].ID {
		t.Fatal("duplicate rule or changed ID")
	}
	for _, host := range []string{"one.example", "two.example", "xn--bcher-kva.example"} {
		if p.check("sub."+host, ip).Action != "block" || p.check(host, "192.168.178.21").Action != "pass" {
			t.Fatalf("incorrect scope for %s", host)
		}
	}
	for _, body := range []string{
		`{"domains":["ok.example","bad..example"],"action":"block"}`,
		`{"domains":[],"action":"block"}`,
		`{"domains":["ok.example"],"action":"invalid"}`,
		`{"domains":["ok.example"],"client":"invalid","action":"block"}`,
	} {
		if post(body) == nil || s.cur.Load() != p {
			t.Fatal("invalid batch modified the policy")
		}
	}
	must(t, post(`{"domains":["one.example","two.example"],"action":"allow","sub":false}`))
	loaded, err := openStore(s.dir)
	must(t, err)
	p = loaded.cur.Load()
	if p.check("two.example", "").Action != "allow" || p.check("sub.two.example", "").Action != "pass" || p.check("two.example", ip).Action != "block" {
		t.Fatal("stored rules lost their action or scope")
	}
}

func TestBulkRuleLimitIsAtomic(t *testing.T) {
	s := testStore(t)
	must(t, s.update(false, func(c *Config) error {
		for i := len(c.Rules); i < maxRules-1; i++ {
			c.Rules = append(c.Rules, Rule{ID: fmt.Sprint(i), Domain: fmt.Sprintf("host%d.example", i), Action: "block"})
		}
		return nil
	}))
	before := s.cur.Load()
	if s.saveRules(Rule{Action: "block"}, []string{"one.example", "two.example"}) == nil || s.cur.Load() != before {
		t.Fatal("batch exceeded rule limit or saved a partial result")
	}
}
