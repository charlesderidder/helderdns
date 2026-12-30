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
	RetryAt        int64  `json:"retryAt,omitempty"`
	ViaGit         bool   `json:"viaGit,omitempty"`
	CheckFailed    bool   `json:"checkFailed,omitempty"`
	CurrentVersion string `json:"currentVersion"`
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
func githubGet(ctx context.Context, url string, dst any, retryAt *int64) error {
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
		if req.URL.Host != via[0].URL.Host {
			return errors.New("onverwachte GitHub-host")
		}
		return nil
	}}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if retryAt != nil {
		*retryAt = githubRetryAt(resp, time.Now().Unix())
	}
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
	if raw, ok := dst.(*[]byte); ok {
		*raw = body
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

func githubRetryAt(resp *http.Response, now int64) int64 {
	exhausted := resp.Header.Get("X-RateLimit-Remaining") == "0"
	limited := resp.StatusCode == 429 || (resp.StatusCode == 403 && resp.Header.Get("Retry-After") != "")
	if !exhausted && !limited {
		return 0
	}
	reset, _ := strconv.ParseInt(resp.Header.Get("X-RateLimit-Reset"), 10, 64)
	delay, _ := strconv.ParseInt(resp.Header.Get("Retry-After"), 10, 64)
	if delay > 0 {
		reset = max(reset, now+delay)
	}
	if reset <= now {
		return now + 60
	}
	return reset
}

func (a *app) githubTags(ctx context.Context, status *githubStatus) ([]githubTag, error) {
	var tags []githubTag
	path := a.cfg.dir + "/github-retry.json"
	if prev := a.github.Load(); prev != nil {
		status.RetryAt = prev.RetryAt
	} else if b, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(b, &status.RetryAt)
	}
	if status.RetryAt <= time.Now().Unix() {
		status.RetryAt = 0
		err := githubGet(ctx, "https://api.github.com/repos/"+githubRepo+"/tags?per_page=100", &tags, &status.RetryAt)
		if status.RetryAt > 0 {
			_ = saveJSON(path, status.RetryAt)
		}
		if err == nil {
			return tags, nil
		}
	}
	// Git's v0 advertisement lists both lightweight and peeled annotated tags.
	var refs []byte
	if err := githubGet(ctx, "https://github.com/"+githubRepo+".git/info/refs?service=git-upload-pack", &refs, nil); err != nil {
		return nil, err
	}
	tags = nil
	pattern := regexp.MustCompile(`(?m)^[0-9a-f]{4}([0-9a-f]{40}) refs/tags/(v?[0-9]+\.[0-9]+\.[0-9]+)(\^\{\})?$`)
	for _, m := range pattern.FindAllStringSubmatch(string(refs), -1) {
		tag := githubTag{Name: m[2]}
		tag.Commit.SHA = m[1]
		if m[3] != "" && len(tags) > 0 && tags[len(tags)-1].Name == tag.Name {
			tags[len(tags)-1] = tag
		} else {
			tags = append(tags, tag)
		}
	}
	if len(tags) == 0 {
		return nil, errors.New("geen stabiele Git-tags gevonden")
	}
	status.ViaGit = true
	return tags, nil
}

func (a *app) checkGitHub(ctx context.Context) (githubStatus, error) {
	status := githubStatus{CurrentVersion: version, InstalledCommit: buildCommit, CheckedAt: time.Now().Unix()}
	tags, err := a.githubTags(ctx, &status)
	if err != nil {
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
	status.CommitComparable = status.Commit != "" && buildCommitPattern.MatchString(buildCommit)
	if status.LatestTag != "" {
		sourceVersion, sourceErr := githubSourceVersion(ctx, status.LatestTag)
		if sourceErr != nil {
			return status, sourceErr
		}
		status.TagSourceVersion = sourceVersion
	}
	status.resolveUpdate()
	return status, nil
}

// A different commit at the same version is not a newer release.
func (s *githubStatus) resolveUpdate() {
	current, currentOK := numericVersion(s.CurrentVersion)
	main, mainOK := numericVersion(s.GitHubVersion)
	tag, tagOK := numericVersion(s.LatestTag)
	s.TagVersionMismatch = s.LatestTag != "" && !stableTagMatchesSource(s.LatestTag, s.TagSourceVersion)
	s.VersionRecognized = currentOK && mainOK && !s.TagVersionMismatch
	s.TagUpdateAvailable = currentOK && tagOK && !s.TagVersionMismatch && compareNumericVersion(tag, current) > 0
	s.MainUpdateAvailable = currentOK && mainOK && compareNumericVersion(main, current) > 0
	s.AvailableVersion = availableGitHubVersion(s.CurrentVersion, s.GitHubVersion, s.LatestTag, s.TagUpdateAvailable)
	s.UpdateAvailable = s.AvailableVersion != ""
	s.UpdateTarget = ""
	if s.TagUpdateAvailable {
		s.UpdateTarget = s.LatestTag
	} else if s.MainUpdateAvailable {
		s.UpdateTarget = "main"
	}
}

func (a *app) refreshGitHub(ctx context.Context) (githubStatus, error) {
	if !a.githubMu.TryLock() {
		return githubStatus{}, errors.New("GitHub-controle is al bezig")
	}
	defer a.githubMu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	status, err := a.checkGitHub(ctx)
	if err != nil {
		retry := status.RetryAt
		status = githubStatus{CurrentVersion: version}
		if previous := a.github.Load(); previous != nil {
			status = *previous
		}
		status.RetryAt = retry
		status.CheckFailed = true
	}
	a.github.Store(&status)
	return status, err
}

func (a *app) githubLoop(ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	next := int64(0)
	for {
		now := time.Now().Unix()
		prev := a.github.Load()
		if now >= next || (prev != nil && prev.RetryAt > 0 && now >= prev.RetryAt) {
			_, _ = a.refreshGitHub(ctx)
			next = now + 3600
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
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

// The oneshot unit stays in "activating" during installation. Its progress
// file survives the service restart and already handles stale updates.
func (p updateProgress) active() bool {
	return p.State == "queued" || p.State == "running"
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
	return nil
}
