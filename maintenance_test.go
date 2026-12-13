package main

import (
	"os"
	"testing"
)

func TestNumericVersionComparison(t *testing.T) {
	latest, ok := numericVersion("v1.7.0")
	if !ok || compareNumericVersion(latest, []int{1, 6, 9}) <= 0 {
		t.Fatal("newer numeric version was not detected")
	}
	if compareNumericVersion([]int{1, 6}, []int{1, 6, 0}) != 0 {
		t.Fatal("zero-padded versions should compare equally")
	}
	if _, ok := numericVersion("main"); ok {
		t.Fatal("branch name should not be treated as a version")
	}
}

func TestLatestStableGitHubTag(t *testing.T) {
	tags := []githubTag{{Name: "v1.9.9"}, {Name: "v1.10.0"}, {Name: "v1.11.0-rc.1"}, {Name: "nightly"}}
	got, ok := latestStableGitHubTag(tags)
	if !ok || got.Name != "v1.10.0" {
		t.Fatalf("expected highest stable semver tag v1.10.0, got %#v", got)
	}
	current, _ := numericVersion("1.10.0")
	latest, _ := numericVersion(got.Name)
	if compareNumericVersion(latest, current) != 0 {
		t.Fatal("same installed tag version should not be considered newer")
	}
}

func TestBackupStatusPersistsGenerationAndRestore(t *testing.T) {
	cfg, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a := &app{cfg: cfg}
	if err := a.recordBackup(false); err != nil {
		t.Fatal(err)
	}
	created := a.backupStatus().LastCreated
	if created <= 0 {
		t.Fatal("backup creation time was not saved")
	}
	if err := a.recordBackup(true); err != nil {
		t.Fatal(err)
	}
	status := a.backupStatus()
	if status.LastCreated != created || status.LastRestored <= 0 {
		t.Fatalf("unexpected metadata: %#v", status)
	}
	if _, err := os.Stat(cfg.dir + "/maintenance.json"); err != nil {
		t.Fatal(err)
	}
}

func TestGitHubVersionPatternFindsConfigVersion(t *testing.T) {
	got := githubVersionPattern.FindSubmatch([]byte("const (\n version = \"1.7.0\"\n)"))
	if len(got) != 2 || string(got[1]) != "1.7.0" {
		t.Fatalf("unexpected match: %q", got)
	}
}
