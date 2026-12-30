package main

import (
	"os"
	"testing"
	"time"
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

func TestStableTagMustMatchDeclaredSourceVersion(t *testing.T) {
	if !stableTagMatchesSource("v1.7.3", "1.7.3") {
		t.Fatal("matching release source rejected")
	}
	if stableTagMatchesSource("v1.7.3", "1.7.1") {
		t.Fatal("mislabeled tag accepted as a release")
	}
	if stableTagMatchesSource("nightly", "1.7.3") {
		t.Fatal("non-semver ref accepted")
	}
}

func TestUpdateProgressPersistsAndRejectsCorruptState(t *testing.T) {
	cfg, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a := &app{cfg: cfg}
	want := updateProgress{State: "running", Phase: "compile", Progress: 62, Message: "Nieuwe binary compileren.", Target: "v1.7.3"}
	if err := a.setUpdateProgress(want); err != nil {
		t.Fatal(err)
	}
	got := a.updateProgress()
	if got.State != want.State || got.Phase != want.Phase || got.Progress != want.Progress || got.Target != want.Target || got.UpdatedAt == 0 {
		t.Fatalf("unexpected persisted progress: %#v", got)
	}
	if err := os.WriteFile(cfg.dir+"/update-status.json", []byte(`{"state":"running","progress":900}`), 0600); err != nil {
		t.Fatal(err)
	}
	got = a.updateProgress()
	if got.State != "failed" {
		t.Fatalf("invalid progress was not rejected: %#v", got)
	}
	stale := updateProgress{State: "running", Phase: "compile", Progress: 62, Message: "Compileren", Target: "main", UpdatedAt: time.Now().Add(-31 * time.Minute).Unix()}
	if err := saveJSON(cfg.dir+"/update-status.json", stale); err != nil {
		t.Fatal(err)
	}
	got = a.updateProgress()
	if got.State != "failed" || got.Phase != "stale" {
		t.Fatalf("stale updater status did not fail clearly: %#v", got)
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

func TestUpdateRequiresNewerVersion(t *testing.T) {
	for _, tc := range []struct {
		main, tag, source, want string
	}{
		{"1.7.6", "v1.7.6", "1.7.6", ""},
		{"1.7.5", "v1.7.5", "1.7.5", ""},
		{"1.7.6", "v1.7.7", "1.7.6", ""},
		{"1.7.6", "v1.7.7", "1.7.7", "v1.7.7"},
		{"1.10.0", "v1.7.6", "1.7.6", "v1.10.0"},
	} {
		s := githubStatus{CurrentVersion: "1.7.6", InstalledCommit: "aaaaaaaaaaaa", Commit: "bbbbbbbbbbbb",
			CommitComparable: true, GitHubVersion: tc.main, LatestTag: tc.tag, TagSourceVersion: tc.source}
		s.resolveUpdate()
		if s.AvailableVersion != tc.want || s.UpdateAvailable != (tc.want != "") || (s.UpdateTarget != "") != s.UpdateAvailable {
			t.Errorf("expected %q, got %+v", tc.want, s)
		}
	}
}

func TestProgressSurvivesServiceRestart(t *testing.T) {
	cfg := testStore(t)
	p := updateProgress{State: "running", Phase: "restart", Progress: 88, UpdatedAt: time.Now().Add(-time.Minute).Unix()}
	must(t, saveJSON(cfg.dir+"/update-status.json", p))
	restarted := &app{cfg: cfg}
	if got := restarted.updateProgress(); !got.active() || got.Phase != "restart" {
		t.Fatalf("update interrupted: %+v", got)
	}
	must(t, restarted.setUpdateProgress(updateProgress{State: "succeeded", Progress: 100}))
	if got := restarted.updateProgress(); got.active() || got.State != "succeeded" {
		t.Fatalf("completion not recognized: %+v", got)
	}
}

func TestAvailableGitHubVersion(t *testing.T) {
	if got := availableGitHubVersion("1.7.4", "1.7.5", "v1.7.5", true); got != "v1.7.5" {
		t.Fatalf("stable update display = %q", got)
	}
	if got := availableGitHubVersion("1.7.4", "1.7.5", "", false); got != "v1.7.5" {
		t.Fatalf("main update display = %q", got)
	}
	if got := availableGitHubVersion("1.7.4", "1.7.4", "", false); got != "" {
		t.Fatalf("same version must not be displayed as an update: %q", got)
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
