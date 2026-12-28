package updater

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const CheckInterval = time.Hour

var (
	semverRe = regexp.MustCompile(`^v?(\d+)\.(\d+)\.(\d+)`)
	repoRe   = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)
)

// ReleaseInfo summarizes a published GitHub release.
type ReleaseInfo struct {
	Available bool   `json:"available"`
	Current   string `json:"current"`
	Version   string `json:"version,omitempty"`
	Tag       string `json:"tag,omitempty"`
	URL       string `json:"url,omitempty"`
	Command   string `json:"command,omitempty"`
}

// UpdateCommand returns the one-line installer/updater command for the current OS.
func UpdateCommand(repo string) string {
	if !repoRe.MatchString(repo) {
		return ""
	}
	if runtime.GOOS == "windows" {
		return fmt.Sprintf("irm https://raw.githubusercontent.com/%s/main/install.ps1 | iex", repo)
	}
	return fmt.Sprintf("curl -fsSL https://raw.githubusercontent.com/%s/main/install.sh | bash", repo)
}

// ParseVersion converts "v1.2.3" -> [1, 2, 3].
func ParseVersion(v string) ([3]int, bool) {
	m := semverRe.FindStringSubmatch(strings.TrimSpace(v))
	if m == nil {
		return [3]int{}, false
	}
	a, _ := strconv.Atoi(m[1])
	b, _ := strconv.Atoi(m[2])
	c, _ := strconv.Atoi(m[3])
	return [3]int{a, b, c}, true
}

// Compare returns -1 if a<b, 0 if equal/unparseable, 1 if a>b.
func Compare(a, b string) int {
	pa, oka := ParseVersion(a)
	pb, okb := ParseVersion(b)
	if !oka || !okb {
		return 0
	}
	for i := 0; i < 3; i++ {
		if pa[i] < pb[i] {
			return -1
		}
		if pa[i] > pb[i] {
			return 1
		}
	}
	return 0
}

// NeedsCheck reports whether enough time has elapsed since the previous check.
func NeedsCheck(lastCheckedMs int64, now time.Time) bool {
	if lastCheckedMs <= 0 {
		return true
	}
	return now.Sub(time.UnixMilli(lastCheckedMs)) >= CheckInterval
}

// AllowedReleaseURL ensures only official GitHub release pages for the configured repo can be opened.
func AllowedReleaseURL(repo, rawURL string) bool {
	if !repoRe.MatchString(repo) {
		return false
	}
	prefix := fmt.Sprintf("https://github.com/%s/releases/", repo)
	return strings.HasPrefix(rawURL, prefix)
}

// Evaluate decides whether to show an update banner given cached tag and ignored version.
func Evaluate(current, repo, cachedTag, cachedURL, ignored string) ReleaseInfo {
	if cachedTag == "" || Compare(cachedTag, current) <= 0 {
		return ReleaseInfo{Available: false, Current: current}
	}
	if ignored != "" && Compare(ignored, cachedTag) >= 0 {
		return ReleaseInfo{Available: false, Current: current}
	}
	u := cachedURL
	if !AllowedReleaseURL(repo, u) {
		u = fmt.Sprintf("https://github.com/%s/releases/tag/%s", repo, cachedTag)
	}
	return ReleaseInfo{
		Available: true,
		Current:   current,
		Version:   strings.TrimPrefix(strings.TrimPrefix(cachedTag, "v"), "V"),
		Tag:       cachedTag,
		URL:       u,
		Command:   UpdateCommand(repo),
	}
}

// FetchLatest queries the GitHub Releases API for the newest non-prerelease release.
func FetchLatest(ctx context.Context, repo string) (tag, url string, err error) {
	if !repoRe.MatchString(repo) {
		return "", "", fmt.Errorf("invalid update repository")
	}
	apiURL := fmt.Sprintf("https://api.github.com/repos/%s/releases/latest", repo)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
	if err != nil {
		return "", "", err
	}
	req.Header.Set("User-Agent", "CloudVaultDrive-UpdateCheck")
	req.Header.Set("Accept", "application/vnd.github+json")
	client := &http.Client{Timeout: 8 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", "", fmt.Errorf("GitHub API HTTP %d", resp.StatusCode)
	}
	var payload struct {
		TagName    string `json:"tag_name"`
		HTMLURL    string `json:"html_url"`
		Draft      bool   `json:"draft"`
		Prerelease bool   `json:"prerelease"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 512*1024)).Decode(&payload); err != nil {
		return "", "", err
	}
	if payload.Draft || payload.Prerelease {
		return "", "", fmt.Errorf("latest release is draft or prerelease")
	}
	if _, ok := ParseVersion(payload.TagName); !ok {
		return "", "", fmt.Errorf("unexpected release tag: %s", payload.TagName)
	}
	url = payload.HTMLURL
	if !AllowedReleaseURL(repo, url) {
		url = fmt.Sprintf("https://github.com/%s/releases/tag/%s", repo, payload.TagName)
	}
	return payload.TagName, url, nil
}
