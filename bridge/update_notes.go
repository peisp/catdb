package bridge

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"path"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/netproxy"
	"github.com/egoist/mygo/plugins/updater"
)

// localizedNotes selects a section of one release in CHANGELOG.md.
func localizedNotes(notes, locale string) string {
	sections := map[string]*strings.Builder{}
	var section *strings.Builder
	var preamble strings.Builder
	for line := range strings.SplitAfterSeq(notes, "\n") {
		switch strings.TrimRight(line, " \t\r\n") {
		case "### 中文":
			section = new(strings.Builder)
			sections["zh"] = section
		case "### English":
			section = new(strings.Builder)
			sections["en"] = section
		default:
			if section != nil {
				section.WriteString(line)
			} else {
				preamble.WriteString(line)
			}
		}
	}
	lang, _, _ := strings.Cut(locale, "-")
	for _, key := range []string{lang, "en", "zh"} {
		if s := sections[key]; s != nil && strings.TrimSpace(s.String()) != "" {
			return strings.TrimSpace(preamble.String() + s.String())
		}
	}
	return notes
}

// UpdatePlugin uses MyGo's standard updater window. The pinned plugin reads
// notes directly from the manifest, including each intervening release.
func UpdatePlugin() mygo.Plugin {
	updater.SetHTTPClient(&http.Client{Transport: updateNotesTransport{netproxy.Transport(), mygo.App.Locale}})
	return updater.Plugin
}

type updateNotesTransport struct {
	base   http.RoundTripper
	locale func() string
}

func (t updateNotesTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := t.base.RoundTrip(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		return resp, err
	}
	// Release assets redirect to a CDN. Identify the original asset so
	// that archives, deltas and GitHub API responses stream normally.
	for req.Response != nil && req.Response.Request != nil {
		req = req.Response.Request
	}
	name := path.Base(req.URL.Path)
	if !strings.HasPrefix(name, "update-") || !strings.HasSuffix(name, ".json") {
		return resp, nil
	}
	defer resp.Body.Close()
	const maxManifest = 1 << 20 // MyGo's manifest size limit
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxManifest+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxManifest {
		return nil, fmt.Errorf("update manifest exceeds %d bytes", maxManifest)
	}
	data = localizedManifest(data, t.locale())
	resp.Body = io.NopCloser(bytes.NewReader(data))
	resp.ContentLength = int64(len(data))
	resp.Header.Del("Content-Length")
	return resp, nil
}

func localizedManifest(data []byte, locale string) []byte {
	type object map[string]jsontext.Value
	var manifest object
	if err := json.Unmarshal(data, &manifest); err != nil {
		return data
	}
	selectNotes := func(entry object) bool {
		var notes string
		if err := json.Unmarshal(entry["notes"], &notes); err != nil {
			return false
		}
		selected := localizedNotes(notes, locale)
		if selected == notes {
			return false
		}
		entry["notes"], _ = json.Marshal(selected)
		return true
	}
	changed := selectNotes(manifest)
	var history []object
	if err := json.Unmarshal(manifest["changelog"], &history); err == nil {
		historyChanged := false
		for _, entry := range history {
			if selectNotes(entry) {
				historyChanged = true
			}
		}
		if historyChanged {
			manifest["changelog"], _ = json.Marshal(history)
			changed = true
		}
	}
	if changed {
		if selected, err := json.Marshal(manifest); err == nil {
			return selected
		}
	}
	return data
}
