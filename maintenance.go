package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

const githubRepo = "charlesderidder/helderdns"

type backupStatus struct {
	LastCreated  int64 `json:"lastCreated"`
	LastRestored int64 `json:"lastRestored"`
}

type githubStatus struct {
	CurrentVersion      string `json:"currentVersion"`
	// AvailableVersion is set only for a numerically newer, version-consistent
	// release. The dashboard must never present a branch name or commit as a
	// release version.
	AvailableVersion    string `json:"availableVersion,omitempty"`
	InstalledCommit     string `json:"installedCommit,omitempty"`
	GitHubVersion       string `json:"githubVersion,omitempty"`
	LatestTag           string `json:"latestTag,omitempty"`
	TagCommit           string `json:"tagCommit,omitempty"`
	TagSourceVersion    string `json:"tagSourceVersion,omitempty"`
	TagVersionMismatch  bool   `json:"tagVersionMismatch"`
	UpdateTarget        string `json:"updateTarget,omitempty"`
	Commit              string `json:"commit,omitempty"`
	CommitDate          string `json:"commitDate,omitempty"`
	UpdateAvailable     bool   `json:"updateAvailable"`
	TagUpdateAvailable  bool   `json:"tagUpdateAvailable"`
	MainUpdateAvailable bool   `json:"mainUpdateAvailable"`
	CommitComparable    bool   `json:"commitComparable"`
	VersionRecognized   bool   `json:"versionRecognized"`
	CheckedAt           int64  `json:"checkedAt"`
}

type updateProgress struct {
	State     string `json:"state"`
	Phase     string `json:"phase"`
	Progress  int    `json:"progress"`
	Message   string `json:"message"`
	Target    string `json:"target"`
	UpdatedAt int64  `json:"updatedAt"`
}

type githubTag struct {
	Name   string `json:"name"`
	Commit struct {
		SHA string `json:"sha"`
	} `json:"commit"`
}

var githubVersionPattern = regexp.MustCompile(`(?m)version\s*=\s*"([0-9]+(?:\.[0-9]+){1,3}(?:[-+][A-Za-z0-9.-]+)?)"`)
var stableTagPattern = regexp.MustCompile(`^v?[0-9]+\.[0-9]+\.[0-9]+$`)
var buildCommitPattern = regexp.MustCompile(`^[0-9a-fA-F]{40}$`)

func (a *app) backupStatus() backupStatus {
	var status backupStatus
	data, err := os.ReadFile(a.cfg.dir + "/maintenance.json")
	if err == nil {
		_ = json.Unmarshal(data, &status)
	}
	return status
}

func (a *app) recordBackup(restored bool) error {
	a.maintenanceMu.Lock()
	defer a.maintenanceMu.Unlock()
	status := a.backupStatus()
	now := time.Now().Unix()
	if restored {
		status.LastRestored = now
	} else {
		status.LastCreated = now
	}
	return saveJSON(a.cfg.dir+"/maintenance.json", status)
}

// githubGet only contacts fixed GitHub HTTPS endpoints and caps untrusted response bodies.
func githubGet(ctx context.Context, url string, dst any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "HelderDNS/"+version)
	req.Header.Set("Accept", "application/vnd.github+json, text/plain;q=0.9")
	client := &http.Client{Timeout: 7 * time.Second, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 3 || req.URL.Scheme != "https" {
			return errors.New("onveilige GitHub-redirect")
		}
		if req.URL.Host != "raw.githubusercontent.com" && req.URL.Host != "api.github.com" {
			return errors.New("onverwachte GitHub-host")
		}
		return nil
	}}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("GitHub antwoordde met HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
	if err != nil {
		return err
	}
	if len(body) >= 256<<10 {
		return errors.New("GitHub-antwoord is onverwacht groot")
	}
	if dst == nil {
		return nil
	}
	return json.Unmarshal(body, dst)
}

func githubSourceVersion(ctx context.Context, ref string) (string, error) {
	if !regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,79}$`).MatchString(ref) {
		return "", errors.New("ongeldige GitHub-ref")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://raw.githubusercontent.com/"+githubRepo+"/"+ref+"/config.go", nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "HelderDNS/"+version)
	client := &http.Client{Timeout: 7 * time.Second, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if req.URL.Scheme != "https" || req.URL.Host != "raw.githubusercontent.com" || len(via) >= 3 {
			return errors.New("onveilige GitHub-redirect")
		}
		return nil
	}}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("GitHub bronbestand antwoordde met HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 128<<10))
	if err != nil {
		return "", err
	}
	match := githubVersionPattern.FindSubmatch(body)
	if len(match) != 2 {
		return "", errors.New("versie ontbreekt in config.go")
	}
	return string(match[1]), nil
}

func (a *app) checkGitHub(ctx context.Context) (githubStatus, error) {
	status := githubStatus{CurrentVersion: version, InstalledCommit: buildCommit, CheckedAt: time.Now().Unix()}
	var commit struct {
		SHA    string `json:"sha"`
		Commit struct {
			Committer struct {
				Date string `json:"date"`
			} `json:"committer"`
		} `json:"commit"`
	}
	if err := githubGet(ctx, "https://api.github.com/repos/"+githubRepo+"/commits/main", &commit); err != nil {
		return status, err
	}
	if len(commit.SHA) < 12 {
		return status, errors.New("GitHub gaf geen geldige commit-id terug")
	}
	status.Commit = commit.SHA[:12]
	status.CommitDate = commit.Commit.Committer.Date

	var tags []githubTag
	if err := githubGet(ctx, "https://api.github.com/repos/"+githubRepo+"/tags?per_page=100", &tags); err != nil {
		return status, err
	}
	if tag, ok := latestStableGitHubTag(tags); ok {
		status.LatestTag = tag.Name
		if len(tag.Commit.SHA) >= 12 {
			status.TagCommit = tag.Commit.SHA[:12]
		}
	}

	githubMainVersion, err := githubSourceVersion(ctx, "main")
	if err != nil {
		return status, err
	}
	status.GitHubVersion = githubMainVersion
	current, currentOK := numericVersion(version)
	mainVersion, mainOK := numericVersion(status.GitHubVersion)
	if currentOK && mainOK && compareNumericVersion(mainVersion, current) > 0 {
		status.MainUpdateAvailable = true
	}
	if buildCommitPattern.MatchString(buildCommit) {
		status.CommitComparable = true
		if !strings.EqualFold(buildCommit, commit.SHA) {
			status.MainUpdateAvailable = true
		}
	}
	if status.LatestTag != "" {
		sourceVersion, sourceErr := githubSourceVersion(ctx, status.LatestTag)
		if sourceErr == nil {
			status.TagSourceVersion = sourceVersion
		}
		tagVersion, tagOK := numericVersion(status.LatestTag)
		_, sourceOK := numericVersion(status.TagSourceVersion)
		status.TagVersionMismatch = !stableTagMatchesSource(status.LatestTag, status.TagSourceVersion)
		status.VersionRecognized = currentOK && tagOK && sourceOK && !status.TagVersionMismatch
		status.TagUpdateAvailable = status.VersionRecognized && compareNumericVersion(tagVersion, current) > 0
	} else {
		status.VersionRecognized = currentOK && mainOK
	}
	status.UpdateAvailable = status.TagUpdateAvailable || status.MainUpdateAvailable
	status.UpdateTarget = "main"
	if status.TagUpdateAvailable {
		status.UpdateTarget = status.LatestTag
	}
	status.AvailableVersion = availableGitHubVersion(status.CurrentVersion, status.GitHubVersion, status.LatestTag, status.TagUpdateAvailable)
	return status, nil
}

func availableGitHubVersion(current, main, latestTag string, tagUpdateAvailable bool) string {
	if tagUpdateAvailable {
		return latestTag
	}
	currentVersion, currentOK := numericVersion(current)
	mainVersion, mainOK := numericVersion(main)
	if currentOK && mainOK && compareNumericVersion(mainVersion, currentVersion) > 0 {
		return "v" + main
	}
	return ""
}

func latestStableGitHubTag(tags []githubTag) (githubTag, bool) {
	var best githubTag
	var bestVersion []int
	found := false
	for _, tag := range tags {
		if !stableTagPattern.MatchString(tag.Name) {
			continue
		}
		v, ok := numericVersion(tag.Name)
		if !ok {
			continue
		}
		if !found || compareNumericVersion(v, bestVersion) > 0 {
			best, bestVersion, found = tag, v, true
		}
	}
	return best, found
}

func stableTagMatchesSource(tag, sourceVersion string) bool {
	tagVersion, tagOK := numericVersion(tag)
	source, sourceOK := numericVersion(sourceVersion)
	return tagOK && sourceOK && compareNumericVersion(tagVersion, source) == 0
}

func numericVersion(s string) ([]int, bool) {
	s = strings.TrimPrefix(s, "v")
	parts := strings.SplitN(s, "-", 2)[0]
	parts = strings.SplitN(parts, "+", 2)[0]
	fields := strings.Split(parts, ".")
	if len(fields) < 2 || len(fields) > 4 {
		return nil, false
	}
	out := make([]int, len(fields))
	for i, part := range fields {
		n, err := strconv.Atoi(part)
		if err != nil || n < 0 {
			return nil, false
		}
		out[i] = n
	}
	return out, true
}

func compareNumericVersion(a, b []int) int {
	for i := 0; i < max(len(a), len(b)); i++ {
		av, bv := 0, 0
		if i < len(a) {
			av = a[i]
		}
		if i < len(b) {
			bv = b[i]
		}
		if av < bv {
			return -1
		}
		if av > bv {
			return 1
		}
	}
	return 0
}

func (a *app) updateProgress() updateProgress {
	idle := updateProgress{State: "idle", Message: "Nog geen GitHub-update uitgevoerd."}
	data, err := os.ReadFile(a.cfg.dir + "/update-status.json")
	if errors.Is(err, os.ErrNotExist) {
		return idle
	}
	if err != nil || len(data) > 16<<10 {
		return updateProgress{State: "failed", Phase: "status", Message: "Update-status kan niet worden gelezen; controleer de LXC-journal."}
	}
	var p updateProgress
	if json.Unmarshal(data, &p) != nil {
		return updateProgress{State: "failed", Phase: "status", Message: "Update-statusbestand is ongeldig; controleer de LXC-journal."}
	}
	if !slices.Contains([]string{"queued", "running", "succeeded", "failed"}, p.State) || p.Progress < 0 || p.Progress > 100 || len(p.Message) > 240 || len(p.Target) > 80 {
		return updateProgress{State: "failed", Phase: "status", Message: "Update-statusbestand is ongeldig; controleer de LXC-journal.", UpdatedAt: p.UpdatedAt}
	}
	if p.UpdatedAt > 0 && p.State == "queued" && time.Since(time.Unix(p.UpdatedAt, 0)) > 2*time.Minute {
		p.State, p.Phase, p.Message = "failed", "stale", "Updatehelper is niet gestart; controleer helderdns-update.service."
	}
	if p.State == "running" && p.UpdatedAt > 0 && time.Since(time.Unix(p.UpdatedAt, 0)) > 30*time.Minute {
		p.State, p.Phase, p.Message = "failed", "stale", "Geen voortgang in 30 minuten; controleer helderdns-update.service."
	}
	return p
}

func (a *app) setUpdateProgress(p updateProgress) error {
	p.UpdatedAt = time.Now().Unix()
	return saveJSON(a.cfg.dir+"/update-status.json", p)
}

func (a *app) requestGitHubUpdate(ctx context.Context) error {
	if a.demo {
		return errors.New("bijwerken is uitgeschakeld in de demo")
	}
	if _, err := os.Stat("/etc/systemd/system/helderdns-update.service"); err != nil {
		return errors.New("de GitHub-updatehelper ontbreekt; voer eerst een eenmalige normale update uit via de LXC-terminal")
	}
	if _, err := exec.LookPath("systemctl"); err != nil {
		return errors.New("systemd-updatehelper ontbreekt; voer eerst een normale HelderDNS-update uit")
	}
	if err := a.setUpdateProgress(updateProgress{State: "queued", Phase: "queued", Progress: 1, Message: "Update wordt aan de LXC-updatehelper aangeboden.", Target: "latest"}); err != nil {
		return fmt.Errorf("updatevoortgang kan niet worden opgeslagen: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "systemctl", "start", "--no-block", "helderdns-update.service")
	if output, err := cmd.CombinedOutput(); err != nil {
		text := strings.TrimSpace(string(output))
		if text == "" {
			text = err.Error()
		}
		_ = a.setUpdateProgress(updateProgress{State: "failed", Phase: "start", Progress: 0, Message: "Updatehelper kon niet starten. Controleer helderdns-update.service.", Target: "latest"})
		return fmt.Errorf("GitHub-update kon niet worden gestart: %s", text)
	}
	go func() {
		deadline := time.Now().Add(30 * time.Minute)
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for time.Now().Before(deadline) {
			<-ticker.C
			check, stop := context.WithTimeout(context.Background(), 3*time.Second)
			active := exec.CommandContext(check, "systemctl", "is-active", "--quiet", "helderdns-update.service").Run() == nil
			stop()
			if !active {
				p := a.updateProgress()
				if p.State == "queued" || p.State == "running" {
					if p.UpdatedAt > 0 && time.Since(time.Unix(p.UpdatedAt, 0)) <= 20*time.Second {
						continue
					}
					_ = a.setUpdateProgress(updateProgress{State: "failed", Phase: "start", Progress: p.Progress, Message: "Updatehelper is gestopt voordat hij een resultaat rapporteerde. Controleer helderdns-update.service.", Target: p.Target})
				}
				a.updating.Store(false)
				return
			}
		}
		a.updating.Store(false)
	}()
	return nil
}
