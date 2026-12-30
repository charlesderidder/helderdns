package main

import (
	"testing"
	"time"
)

func policyFixture() *policy {
	c := defaults()
	c.PolicyProfiles = []PolicyProfile{
		{ID: "standard", Name: "Standaard", AllowWins: true},
		{ID: "strict", Name: "Nacht", Categories: []string{"adult"}, AllowWins: false},
	}
	c.Schedules = []PolicySchedule{{ID: "thuis", Name: "Thuis", Enabled: true, DefaultProfile: "standard", Windows: []ScheduleWindow{{Day: int(time.Monday), Start: "22:00", End: "06:00", Profile: "strict"}}}}
	c.DefaultSchedule = "thuis"
	return &policy{Config: c, sources: []*source{{Name: "Adult feed", Category: "adult", domains: map[string]struct{}{"risk.example": {}}}}, rules: map[string]Rule{"/risk.example": {Domain: "risk.example", Action: "allow", Sub: true}}}
}

func TestPolicyScheduleUsesAmsterdamTimeAndSpansMidnight(t *testing.T) {
	p := policyFixture()
	loc, err := time.LoadLocation(scheduleTimezone)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		at   string
		want string
	}{
		{"2026-01-05T21:59:00+01:00", "standard"},
		{"2026-01-05T22:00:00+01:00", "strict"},
		{"2026-01-06T05:59:00+01:00", "strict"},
		{"2026-01-06T06:00:00+01:00", "standard"},
		{"2026-03-30T20:00:00Z", "strict"}, // 22:00 after the spring DST change.
	}
	for _, tc := range cases {
		at, err := time.Parse(time.RFC3339, tc.at)
		if err != nil {
			t.Fatal(err)
		}
		got := p.profileAt("192.168.178.20", at.In(loc)).ID
		if got != tc.want {
			t.Errorf("at %s got profile %s, want %s", tc.at, got, tc.want)
		}
	}
}

func TestPolicyScheduleCanBeAssignedPerClient(t *testing.T) {
	p := policyFixture()
	p.Schedules = append(p.Schedules, PolicySchedule{ID: "work", Name: "Werk", Enabled: true, DefaultProfile: "standard"})
	p.Clients = map[string]Client{"192.168.178.21": {ScheduleID: "work"}}
	at := time.Date(2026, 1, 5, 23, 0, 0, 0, time.FixedZone("CET", 3600))
	if got := p.profileAt("192.168.178.20", at).ID; got != "strict" {
		t.Fatalf("default client got %s", got)
	}
	if got := p.profileAt("192.168.178.21", at).ID; got != "standard" {
		t.Fatalf("assigned client got %s", got)
	}
}

func TestPolicyProfileCategoryAndAllowPrecedence(t *testing.T) {
	p := policyFixture()
	loc, _ := time.LoadLocation(scheduleTimezone)
	night := time.Date(2026, 1, 5, 23, 0, 0, 0, loc)
	day := time.Date(2026, 1, 5, 12, 0, 0, 0, loc)
	if got := p.checkAt("risk.example", "192.168.178.20", day); got.Action != "allow" {
		t.Fatalf("daytime explicit allow got %s", got.Action)
	}
	if got := p.checkAt("risk.example", "192.168.178.20", night); got.Action != "block" || got.Reason != "Adult feed" {
		t.Fatalf("strict profile should override allow for its category: %#v", got)
	}
	p.PolicyProfiles[1].AllowWins = true
	if got := p.checkAt("risk.example", "192.168.178.20", night); got.Action != "allow" {
		t.Fatalf("profile with allow precedence got %s", got.Action)
	}
	p.PolicyProfiles[1].AllowWins = false
	p.rules["/risk.example"] = Rule{Domain: "risk.example", Action: "block", Sub: true}
	if got := p.checkAt("risk.example", "192.168.178.20", night); got.Action != "block" || got.Reason != "Regel: risk.example" {
		t.Fatalf("manual block should always win: %#v", got)
	}
}

func TestCategoryFeedOnlyBlocksDuringAssignedSchedule(t *testing.T) {
	s := testStore(t)
	f := Feed{Name: "Test volwassen inhoud", URL: "https://example.com/adult.txt", Kind: "general", Category: "adult", Enabled: false}
	_, err := s.addFeed(f)
	must(t, err)
	var added Feed
	for _, candidate := range s.cur.Load().Lists {
		if candidate.URL == f.URL {
			added = candidate
			break
		}
	}
	if added.ID == "" {
		t.Fatal("category feed was not added")
	}
	must(t, s.publish(added.ID, []byte("risk.example\n"), 1, nil))
	loc, _ := time.LoadLocation(scheduleTimezone)
	night := time.Date(2026, 1, 5, 23, 0, 0, 0, loc)
	if got := s.cur.Load().checkAt("risk.example", "192.168.178.20", night); got.Action != "pass" {
		t.Fatalf("inactive schedule blocked category: %#v", got)
	}
	schedule := s.cur.Load().Schedules[0]
	schedule.Enabled = true
	must(t, s.savePolicySchedule(schedule))
	if got := s.cur.Load().checkAt("risk.example", "192.168.178.20", night); got.Action != "block" || got.Reason != added.Name {
		t.Fatalf("active category was not enforced: %#v", got)
	}
	day := time.Date(2026, 1, 5, 12, 0, 0, 0, loc)
	if got := s.cur.Load().checkAt("risk.example", "192.168.178.20", day); got.Action != "pass" {
		t.Fatalf("night category leaked into daytime: %#v", got)
	}
}

func TestPolicyScheduleValidationRejectsOverlaps(t *testing.T) {
	c := defaults()
	c.Schedules[0].Windows = append(c.Schedules[0].Windows, ScheduleWindow{Day: int(time.Tuesday), Start: "05:30", End: "07:00", Profile: "nacht-veilig"})
	if err := validatePolicyConfig(&c); err == nil {
		t.Fatal("overlapping overnight windows were accepted")
	}
	c = defaults()
	c.Schedules[0].Windows[0] = ScheduleWindow{Day: int(time.Sunday), Start: "22:00", End: "06:00", Profile: "nacht-veilig"}
	c.Schedules[0].Windows = append(c.Schedules[0].Windows, ScheduleWindow{Day: int(time.Monday), Start: "05:30", End: "07:00", Profile: "standard"})
	if err := validatePolicyConfig(&c); err == nil {
		t.Fatal("Sunday-to-Monday overlap was accepted")
	}
	c = defaults()
	c.Schedules[0].Windows[0].Start = "25:00"
	if err := validatePolicyConfig(&c); err == nil {
		t.Fatal("invalid time was accepted")
	}
}
