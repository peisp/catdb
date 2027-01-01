package bridge

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestLocalizedUpdateNotes(t *testing.T) {
	const bilingual = "### 中文\r\n\r\n- 中文说明\r\n\r\n### English\r\n\r\n- English notes"
	for _, tc := range []struct{ notes, locale, want string }{
		{bilingual, "zh-CN", "- 中文说明"},
		{bilingual, "en", "- English notes"},
		{bilingual, "", "- English notes"},
		{"### English\n- Only English", "zh-CN", "- Only English"},
		{"### English\n\n### 中文\n- 仅中文", "en", "- 仅中文"},
		{"- Older release", "zh-CN", "- Older release"},
	} {
		if got := localizedNotes(tc.notes, tc.locale); got != tc.want {
			t.Errorf("localizedNotes(%q, %q) = %q, want %q", tc.notes, tc.locale, got, tc.want)
		}
	}
}

func TestLocalizedUpdateManifestAfterRedirect(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/asset" {
			http.Redirect(w, r, "/asset", http.StatusFound)
			return
		}
		fmt.Fprint(w, `{"version":"2","notes":"### 中文\n新版本\n### English\nNew","changelog":[{"version":"1","notes":"### English\nEarlier\n### 中文\n旧版本"}],"signature2":"fixture"}`)
	}))
	defer server.Close()
	client := server.Client()
	client.Transport = updateNotesTransport{client.Transport, func() string { return "zh-CN" }}
	resp, err := client.Get(server.URL + "/update-darwin-universal.json")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var manifest struct {
		Version, Notes, Signature2 string
		Changelog                  []struct{ Version, Notes string }
	}
	if err := json.NewDecoder(resp.Body).Decode(&manifest); err != nil {
		t.Fatal(err)
	}
	if manifest.Version != "2" || manifest.Notes != "新版本" || manifest.Signature2 != "fixture" ||
		len(manifest.Changelog) != 1 || manifest.Changelog[0].Version != "1" || manifest.Changelog[0].Notes != "旧版本" {
		t.Fatalf("unexpected manifest: %+v", manifest)
	}
}
