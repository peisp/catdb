package bridge

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

type releaseTransport func(*http.Request) (*http.Response, error)

func (f releaseTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestCheckGitHubUpdate(t *testing.T) {
	const manifest = "update-windows-arm64.json"
	const stable = `{"tag_name":"v1.2.0","body":"- Stable notes","assets":[{"name":"update-windows-arm64.json","state":"uploaded"}]}`
	const beta = `{"tag_name":"v1.3.0-beta.10","body":"\n- 测试版\n- Beta notes\n","prerelease":true,"assets":[{"name":"update-windows-arm64.json","state":"uploaded"}]}`
	const draft = `{"tag_name":"v1.4.0","draft":true}`
	const earlierBeta = `{"tag_name":"v1.3.0-beta.9","prerelease":true}`
	const wrongArch = `{"tag_name":"v1.3.0","assets":[{"name":"update-windows-amd64.json","state":"uploaded"}]}`

	oldClient := updateClient
	t.Cleanup(func() { updateClient = oldClient })
	for _, tc := range []struct {
		name     string
		current  string
		beta     bool
		endpoint string
		body     string
		want     machineUpdateRelease
		wantErr  bool
	}{
		{"stable", "1.1.0", false, "/latest", stable, machineUpdateRelease{"1.2.0", "- Stable notes"}, false},
		{"current", "1.2.0", false, "/latest", stable, machineUpdateRelease{}, false},
		{"beta selects highest published tag", "1.2.0", true, "?per_page=100&page=1", "[" + draft + "," + earlierBeta + "," + beta + "," + stable + "]", machineUpdateRelease{"1.3.0-beta.10", "- 测试版\n- Beta notes"}, false},
		{"missing target", "1.2.0", false, "/latest", wrongArch, machineUpdateRelease{}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			updateClient = &http.Client{Transport: releaseTransport(func(req *http.Request) (*http.Response, error) {
				if got, want := req.URL.String(), githubReleases+tc.endpoint; got != want {
					t.Fatalf("request URL = %q, want %q", got, want)
				}
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
			})}
			got, err := checkGitHubUpdate(context.Background(), tc.current, manifest, tc.beta)
			if (err != nil) != tc.wantErr || got != tc.want {
				t.Fatalf("checkGitHubUpdate = %+v, %v, want %+v, error = %v", got, err, tc.want, tc.wantErr)
			}
		})
	}
}
