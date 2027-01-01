package bridge

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/netproxy"
)

const githubReleases = "https://api.github.com/repos/peisp/catdb/releases"

var updateClient = &http.Client{Transport: netproxy.Transport()}

type machineUpdateRelease struct {
	version string
	notes   string
}

type githubRelease struct {
	Tag        string `json:"tag_name"`
	Body       string `json:"body"`
	Draft      bool   `json:"draft"`
	Prerelease bool   `json:"prerelease"`
	Assets     []struct {
		Name  string `json:"name"`
		State string `json:"state"`
	} `json:"assets"`
}

// Discover an update with public release metadata. The elevated MyGo
// updater independently resolves the feed and verifies the signed archive.
func checkGitHubUpdate(ctx context.Context, current, manifest string, beta bool) (machineUpdateRelease, error) {
	var selected githubRelease
	var version string
	if !beta {
		if err := getUpdateReleases(ctx, githubReleases+"/latest", &selected); err != nil {
			return machineUpdateRelease{}, err
		}
		version = releaseVersion(selected, false)
	} else {
		// Match MyGo's beta feed: choose the highest version through the
		// first page containing a stable release.
		for page := 1; page <= 10; page++ {
			var releases []githubRelease
			endpoint := fmt.Sprintf("%s?per_page=100&page=%d", githubReleases, page)
			if err := getUpdateReleases(ctx, endpoint, &releases); err != nil {
				return machineUpdateRelease{}, err
			}
			stable := false
			for _, release := range releases {
				if v := releaseVersion(release, true); v != "" {
					stable = stable || !release.Prerelease
					if version == "" || mygo.CompareUpdateVersions(v, version) > 0 {
						version, selected = v, release
					}
				}
			}
			if stable || len(releases) < 100 {
				break
			}
		}
	}
	if version == "" || mygo.CompareUpdateVersions(version, current) <= 0 {
		return machineUpdateRelease{}, nil
	}
	for _, asset := range selected.Assets {
		if asset.Name == manifest && asset.State == "uploaded" {
			return machineUpdateRelease{version: version, notes: strings.TrimSpace(selected.Body)}, nil
		}
	}
	return machineUpdateRelease{}, fmt.Errorf("release %s is missing %s", selected.Tag, manifest)
}

func releaseVersion(release githubRelease, beta bool) string {
	v, ok := strings.CutPrefix(release.Tag, "v")
	if release.Draft || (release.Prerelease && !beta) || !ok || v == "" || v[0] < '0' || v[0] > '9' {
		return ""
	}
	return v
}

func getUpdateReleases(ctx context.Context, endpoint string, dst any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "catdb-updater")
	res, err := updateClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("GitHub returned %s", res.Status)
	}
	return json.NewDecoder(io.LimitReader(res.Body, 8<<20)).Decode(dst)
}
