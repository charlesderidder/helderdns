package main

import (
	"fmt"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestFeedAddAndRetryOnlyLoadRequestedList(t *testing.T) {
	s := testStore(t)
	a := &app{cfg: s, refresh: make(chan struct{}, 1)}
	first := s.cur.Load().Lists[0]
	must(t, s.publish(first.ID, []byte("first.test\nshared.test\n"), 2, nil))
	old := s.cur.Load()
	// If another list is scanned from disk this update will fail.
	must(t, os.Rename(s.file(first.ID), s.file(first.ID)+".offline"))
	post := func(path, body string) {
		t.Helper()
		req := httptest.NewRequest("POST", path, strings.NewReader(body))
		must(t, a.writeAPI(httptest.NewRecorder(), req))
	}
	post("/api/list", `{"name":"Extra","url":"https://example.org/domains.txt","kind":"security"}`)
	lists := s.cur.Load().Lists
	added := lists[len(lists)-1]
	checkQueue := func() {
		t.Helper()
		if status := a.feeds.status(); len(status) != 1 || status[added.ID] != "queued" {
			t.Fatalf("unexpected queue: %v", status)
		}
		if f, ok := a.nextFeed(); !ok || f.ID != added.ID {
			t.Fatal("wrong download selected")
		}
		if _, ok := a.nextFeed(); ok {
			t.Fatal("unrelated download queued")
		}
	}
	checkQueue()
	must(t, s.publish(added.ID, []byte("second.test\nshared.test\n"), 2, nil))
	p := s.cur.Load()
	if p.nameCount != 3 || p.sources[0] != old.sources[0] || !p.check("shared.test", "").Security || old.check("shared.test", "").Security {
		t.Fatal("overlap, priority or snapshot reuse failed")
	}
	post("/api/refresh", fmt.Sprintf(`{"id":%q}`, added.ID))
	checkQueue()
	must(t, s.publish(added.ID, []byte("third.test\n"), 1, nil))
	p = s.cur.Load()
	if p.nameCount != 3 || p.containsDomain("second.test") || !p.containsDomain("third.test") || p.check("shared.test", "").Reason != first.Name {
		t.Fatal("replacement damaged existing feed or retained stale entries")
	}
}

func TestFeedCombinedLimit(t *testing.T) {
	s := testStore(t)
	// Use a stored count to exercise the boundary without a huge test file.
	must(t, s.update(false, func(c *Config) error {
		c.Lists[0].Count = 2_999_998
		return nil
	}))
	id := s.cur.Load().Lists[1].ID
	must(t, s.publish(id, []byte("one.test\ntwo.test\n"), 2, nil))
	if f := s.cur.Load().Lists[1]; f.Error != "" || f.Count != 2 {
		t.Fatalf("exactly three million rejected: %+v", f)
	}
	must(t, s.publish(id, []byte("one.test\ntwo.test\nthree.test\n"), 3, nil))
	p := s.cur.Load()
	if !strings.Contains(p.Lists[1].Error, "3 miljoen") || p.Lists[1].Count != 2 || !p.containsDomain("two.test") || p.containsDomain("three.test") {
		t.Fatal("limit did not preserve the last good version")
	}
}
