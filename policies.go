package main

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	_ "time/tzdata"
)

const scheduleTimezone = "Europe/Amsterdam"

var scheduleLocation = func() *time.Location {
	loc, err := time.LoadLocation(scheduleTimezone)
	if err != nil {
		return time.UTC
	}
	return loc
}()

var policyCategories = map[string]string{
	"general":  "Algemene lijst",
	"security": "Veiligheid · algemeen",
	"threat":   "Dreigingsinformatie",
	"adult":    "Volwassen inhoud",
	"gambling": "Gokken",
	"social":   "Sociale netwerken",
	"piracy":   "Piraterij en illegale streaming",
}

type PolicyProfile struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Categories []string `json:"categories"`
	AllowWins  bool     `json:"allowWins"`
}

type PolicySchedule struct {
	ID             string           `json:"id"`
	Name           string           `json:"name"`
	Enabled        bool             `json:"enabled"`
	DefaultProfile string           `json:"defaultProfile"`
	Windows        []ScheduleWindow `json:"windows"`
}

type ScheduleWindow struct {
	Day     int    `json:"day"` // Sunday=0, matching time.Weekday.
	Start   string `json:"start"`
	End     string `json:"end"`
	Profile string `json:"profile"`
}

func defaultPolicies() ([]PolicyProfile, []PolicySchedule, string) {
	profiles := []PolicyProfile{
		{ID: "standard", Name: "Standaard", Categories: []string{}, AllowWins: true},
		{ID: "nacht-veilig", Name: "Strenger · nacht", Categories: []string{"threat", "adult", "gambling", "social", "piracy"}, AllowWins: true},
	}
	schedule := PolicySchedule{ID: "thuis", Name: "Thuis", Enabled: false, DefaultProfile: "standard"}
	for day := 0; day < 7; day++ {
		schedule.Windows = append(schedule.Windows, ScheduleWindow{Day: day, Start: "22:00", End: "06:00", Profile: "nacht-veilig"})
	}
	return profiles, []PolicySchedule{schedule}, schedule.ID
}

func policyProfileByID(profiles []PolicyProfile, id string) (PolicyProfile, bool) {
	for _, p := range profiles {
		if p.ID == id {
			return p, true
		}
	}
	return PolicyProfile{}, false
}
func policyScheduleByID(schedules []PolicySchedule, id string) (PolicySchedule, bool) {
	for _, s := range schedules {
		if s.ID == id {
			return s, true
		}
	}
	return PolicySchedule{}, false
}

func upgradePolicyDefaults(c *Config) bool {
	changed := false
	profiles, schedules, defaultSchedule := defaultPolicies()
	legacy := c.PolicyProfiles == nil || c.Schedules == nil
	if c.PolicyProfiles == nil {
		c.PolicyProfiles = profiles
		changed = true
	}
	if c.Schedules == nil {
		c.Schedules = schedules
		changed = true
	}
	if c.DefaultSchedule == "" {
		c.DefaultSchedule = defaultSchedule
		changed = true
	}
	for i := range c.Lists {
		if c.Lists[i].Category == "" {
			c.Lists[i].Category = c.Lists[i].Kind
			changed = true
		}
	}
	if legacy {
		for _, preset := range defaults().Lists {
			found := false
			for _, existing := range c.Lists {
				if existing.URL == preset.URL {
					found = true
					break
				}
			}
			if !found && len(c.Lists) < maxFeeds {
				c.Lists = append(c.Lists, preset)
				changed = true
			}
		}
	}
	return changed
}

func validPolicyID(id string) bool {
	return cleanText(id, 64) && !strings.ContainsAny(id, "/\\")
}

func validatePolicyConfig(c *Config) error {
	for _, f := range c.Lists {
		if !slices.Contains([]string{"", "nxdomain", "portal"}, f.SmartResponse) {
			return errors.New("ongeldig antwoord voor Slim blokkeren")
		}
	}
	if len(c.PolicyProfiles) == 0 || len(c.PolicyProfiles) > 32 || len(c.Schedules) == 0 || len(c.Schedules) > 32 {
		return errors.New("er zijn 1–32 beleidsprofielen en 1–32 tijdschema's vereist")
	}
	profileIDs := make(map[string]bool, len(c.PolicyProfiles))
	profileNames := make(map[string]bool, len(c.PolicyProfiles))
	for i := range c.PolicyProfiles {
		p := &c.PolicyProfiles[i]
		p.Name = strings.TrimSpace(p.Name)
		if !validPolicyID(p.ID) || profileIDs[p.ID] || !cleanText(p.Name, 48) {
			return errors.New("ongeldig of dubbel beleidsprofiel")
		}
		if profileNames[strings.ToLower(p.Name)] {
			return errors.New("profielnamen moeten uniek zijn")
		}
		profileNames[strings.ToLower(p.Name)] = true
		profileIDs[p.ID] = true
		if len(p.Categories) > len(policyCategories) {
			return errors.New("te veel categorieën in beleidsprofiel")
		}
		seen := make(map[string]bool, len(p.Categories))
		for _, category := range p.Categories {
			if _, ok := policyCategories[category]; !ok || seen[category] {
				return fmt.Errorf("onbekende of dubbele beleidsprofielcategorie: %s", category)
			}
			seen[category] = true
		}
		slices.Sort(p.Categories)
	}
	if !profileIDs[c.DefaultProfileID()] || !profileIDs["standard"] {
		return errors.New("het standaard beleidsprofiel ontbreekt")
	}
	scheduleIDs := make(map[string]bool, len(c.Schedules))
	scheduleNames := make(map[string]bool, len(c.Schedules))
	for i := range c.Schedules {
		s := &c.Schedules[i]
		s.Name = strings.TrimSpace(s.Name)
		if !validPolicyID(s.ID) || scheduleIDs[s.ID] || !cleanText(s.Name, 48) {
			return errors.New("ongeldig of dubbel beleidsschema")
		}
		if scheduleNames[strings.ToLower(s.Name)] {
			return errors.New("schemanamen moeten uniek zijn")
		}
		scheduleNames[strings.ToLower(s.Name)] = true
		scheduleIDs[s.ID] = true
		if !profileIDs[s.DefaultProfile] {
			return fmt.Errorf("standaardprofiel ontbreekt in schema %s", s.Name)
		}
		if len(s.Windows) > 7*4 {
			return errors.New("maximaal vier tijdvakken per dag per schema")
		}
		var occupied [7 * 24 * 60]string
		for _, w := range s.Windows {
			start, err1 := time.Parse("15:04", w.Start)
			end, err2 := time.Parse("15:04", w.End)
			if w.Day < 0 || w.Day > 6 || err1 != nil || err2 != nil || w.Start == w.End || !profileIDs[w.Profile] {
				return fmt.Errorf("ongeldig tijdvak in schema %s", s.Name)
			}
			from, to := start.Hour()*60+start.Minute(), end.Hour()*60+end.Minute()
			for minute := from; minute != to; minute = (minute + 1) % (24 * 60) {
				day := w.Day
				m := minute
				if minute < from {
					day = (day + 1) % 7
				}
				idx := day*24*60 + m
				if occupied[idx] != "" {
					return fmt.Errorf("overlappende tijdvakken in schema %s", s.Name)
				}
				occupied[idx] = w.Profile
			}
		}
	}
	if !scheduleIDs[c.DefaultSchedule] {
		return errors.New("standaard tijdschema ontbreekt")
	}
	for ip, cl := range c.Clients {
		if cl.ScheduleID != "" && !scheduleIDs[cl.ScheduleID] {
			return fmt.Errorf("onbekend tijdschema voor apparaat %s", ip)
		}
	}
	return nil
}

func (c Config) activeCategories() map[string]bool {
	used := make(map[string]bool)
	addProfile := func(profileID string) {
		if p, ok := policyProfileByID(c.PolicyProfiles, profileID); ok {
			for _, category := range p.Categories {
				used[category] = true
			}
		}
	}
	for _, schedule := range c.Schedules {
		if !schedule.Enabled {
			continue
		}
		addProfile(schedule.DefaultProfile)
		for _, window := range schedule.Windows {
			addProfile(window.Profile)
		}
	}
	return used
}

func (c Config) categoryUsed(category string) bool { return c.activeCategories()[category] }

func (c Config) DefaultProfileID() string {
	// All schedules have an explicit default. This method returns the stable
	// baseline used when a malformed/legacy client has no assigned schedule.
	if _, ok := policyProfileByID(c.PolicyProfiles, "standard"); ok {
		return "standard"
	}
	if len(c.PolicyProfiles) != 0 {
		return c.PolicyProfiles[0].ID
	}
	return ""
}

func (p *policy) profileAt(client string, now time.Time) PolicyProfile {
	baseline, ok := policyProfileByID(p.PolicyProfiles, p.DefaultProfileID())
	if !ok {
		return PolicyProfile{}
	}
	cl := p.Clients[client]
	scheduleID := cl.ScheduleID
	if scheduleID == "" {
		scheduleID = p.DefaultSchedule
	}
	schedule, ok := policyScheduleByID(p.Schedules, scheduleID)
	if !ok || !schedule.Enabled {
		return baseline
	}
	profileID := schedule.DefaultProfile
	local := now.In(scheduleLocation)
	minute := local.Hour()*60 + local.Minute()
	weekday := int(local.Weekday())
	for _, window := range schedule.Windows {
		start, _ := time.Parse("15:04", window.Start)
		end, _ := time.Parse("15:04", window.End)
		from, to := start.Hour()*60+start.Minute(), end.Hour()*60+end.Minute()
		active := false
		if from < to {
			active = weekday == window.Day && minute >= from && minute < to
		} else {
			active = weekday == window.Day && minute >= from || weekday == (window.Day+1)%7 && minute < to
		}
		if active {
			profileID = window.Profile
			break
		}
	}
	if selected, exists := policyProfileByID(p.PolicyProfiles, profileID); exists {
		return selected
	}
	return baseline
}
