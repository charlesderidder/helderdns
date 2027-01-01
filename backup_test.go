package main

import (
	"strings"
	"testing"
)

func TestConfigBackupEncryptsAndRoundTrips(t *testing.T) {
	cfg := defaults()
	cfg.Settings.HTTPSPortal = true
	cfg.Settings.Response = "smart"
	cfg.Lists[0].SmartResponse = "portal"
	cfg.Clients["192.168.178.20"] = Client{Name: "Test-laptop", Kind: "laptop", ScheduleID: "thuis"}
	cfg.Rules = append(cfg.Rules, Rule{Domain: "blocked.example", Action: "block", Sub: true})
	password := "a-long-backup-passphrase"
	encoded, err := makeConfigBackup(cfg, password)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(encoded, backupPrefix) || strings.Contains(encoded, "blocked.example") {
		t.Fatal("backup is not opaque ciphertext")
	}
	got, err := openConfigBackup(encoded, password)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Settings.HTTPSPortal || len(got.Rules) != len(cfg.Rules) || got.Rules[len(got.Rules)-1].Domain != "blocked.example" {
		t.Fatalf("configuration was not restored: %#v", got.Rules)
	}
	if got.Lists[0].Count != 0 || got.Lists[0].ID == cfg.Lists[0].ID {
		t.Fatal("feed caches must be reset and get safe new IDs on restore")
	}
	if got.Settings.Response != "smart" || got.Lists[0].SmartResponse != "portal" {
		t.Fatal("smart blocking settings not restored")
	}
	if len(got.PolicyProfiles) != len(cfg.PolicyProfiles) || len(got.Schedules) != len(cfg.Schedules) || got.Clients["192.168.178.20"].ScheduleID != "thuis" {
		t.Fatal("policy profiles, schedules or device assignment were not backed up")
	}
}

func TestConfigBackupDashboardFiles(t *testing.T) {
	const password = "a-long-backup-passphrase"
	encoded, err := makeConfigBackup(defaults(), password)
	if err != nil {
		t.Fatal(err)
	}
	for _, suffix := range []string{"\\n", "\n", "\r\n"} {
		if _, err := openConfigBackup(encoded+suffix, password); err != nil {
			t.Errorf("dashboard file with suffix %q: %v", suffix, err)
		}
	}
}

func TestConfigBackupRejectsWrongPasswordAndTampering(t *testing.T) {
	encoded, err := makeConfigBackup(defaults(), "a-long-backup-passphrase")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = openConfigBackup(encoded, "a-different-passphrase"); err == nil {
		t.Fatal("wrong password accepted")
	}
	idx := len(encoded) / 2
	mutated := encoded[:idx] + string(encoded[idx]^1) + encoded[idx+1:]
	if _, err = openConfigBackup(mutated, "a-long-backup-passphrase"); err == nil {
		t.Fatal("tampered backup accepted")
	}
}

func TestBackupConfigRejectsUnsafeRecords(t *testing.T) {
	cfg := defaults()
	cfg.Lists[0].URL = "http://127.0.0.1/private"
	if _, err := validateBackupConfig(cfg); err == nil {
		t.Fatal("unsafe feed URL accepted")
	}
}
