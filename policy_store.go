package main

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"crypto/rand"
)

func (s *store) savePolicyProfile(profile PolicyProfile) error {
	if profile.ID == "" {
		profile.ID = rand.Text()
	}
	profile.Name = strings.TrimSpace(profile.Name)
	return s.update(true, func(c *Config) error {
		for i, current := range c.PolicyProfiles {
			if current.ID == profile.ID {
				c.PolicyProfiles[i] = profile
				return nil
			}
		}
		if len(c.PolicyProfiles) >= 32 {
			return errors.New("maximaal 32 beleidsprofielen")
		}
		c.PolicyProfiles = append(c.PolicyProfiles, profile)
		return nil
	})
}

func (s *store) savePolicySchedule(schedule PolicySchedule) error {
	if schedule.ID == "" {
		schedule.ID = rand.Text()
	}
	schedule.Name = strings.TrimSpace(schedule.Name)
	return s.update(true, func(c *Config) error {
		for i, current := range c.Schedules {
			if current.ID == schedule.ID {
				c.Schedules[i] = schedule
				return nil
			}
		}
		if len(c.Schedules) >= 32 {
			return errors.New("maximaal 32 tijdschema's")
		}
		c.Schedules = append(c.Schedules, schedule)
		return nil
	})
}

func (s *store) setDefaultSchedule(id string) error {
	return s.update(false, func(c *Config) error {
		if _, ok := policyScheduleByID(c.Schedules, id); !ok {
			return errors.New("onbekend tijdschema")
		}
		c.DefaultSchedule = id
		return nil
	})
}

func (s *store) removePolicy(kind, id string) error {
	return s.update(true, func(c *Config) error {
		switch kind {
		case "policyProfile":
			if id == "standard" {
				return errors.New("het standaardprofiel kan niet worden verwijderd")
			}
			for _, schedule := range c.Schedules {
				if schedule.DefaultProfile == id {
					return errors.New("dit profiel is nog het standaardprofiel van een tijdschema")
				}
				for _, window := range schedule.Windows {
					if window.Profile == id {
						return errors.New("dit profiel wordt nog door een tijdschema gebruikt")
					}
				}
			}
			for i, profile := range c.PolicyProfiles {
				if profile.ID == id {
					c.PolicyProfiles = slices.Delete(c.PolicyProfiles, i, i+1)
					return nil
				}
			}
		case "schedule":
			if id == c.DefaultSchedule {
				return errors.New("stel eerst een ander standaardschema in")
			}
			for ip, client := range c.Clients {
				if client.ScheduleID == id {
					return fmt.Errorf("dit schema is nog toegewezen aan apparaat %s", ip)
				}
			}
			for i, schedule := range c.Schedules {
				if schedule.ID == id {
					c.Schedules = slices.Delete(c.Schedules, i, i+1)
					return nil
				}
			}
		}
		return errors.New("niet gevonden; vernieuw de pagina")
	})
}

func (s *store) assignClientSchedule(ip, id string) error {
	ip, err := cleanIP(ip)
	if err != nil {
		return err
	}
	return s.update(false, func(c *Config) error {
		client, ok := c.Clients[ip]
		if !ok {
			client = Client{}
		}
		if id != "" {
			if _, exists := policyScheduleByID(c.Schedules, id); !exists {
				return errors.New("onbekend tijdschema")
			}
		}
		client.ScheduleID = id
		if client.Name == "" && client.Kind == "" && !client.Bypass && id == "" {
			delete(c.Clients, ip)
		} else {
			c.Clients[ip] = client
		}
		return nil
	})
}
