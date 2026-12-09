package nativeapp

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"catdb/bridge"
	"catdb/internal/dbdriver"
	"catdb/internal/storage"
)

func TestEditorDefaultsBuildDraft(t *testing.T) {
	a := newTestApp(t, &fakeConnections{})
	ed := newConnectionEditor(a, "mysql", nil)
	tt := ui.NewTester(ed.view, 760, 640)

	for _, want := range []string{"Type", "mysql", "Name", "Group", "Environment", "General", "SSL", "Host", "Port", "User", "Password", "Database", "Test Connection", "Save"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in editor: %q", want, tt.Texts())
		}
	}

	tt.Type("My DB")
	d := ed.draft()
	if d.Name != "My DB" || d.Driver != "mysql" {
		t.Fatalf("draft = %+v", d)
	}
	if d.Host != "127.0.0.1" || d.Port != 3306 || d.User != "root" {
		t.Fatalf("defaults not applied: %+v", d)
	}
	if d.SSL != nil {
		t.Fatalf("SSL should be off by default: %+v", d.SSL)
	}
	if got := tt.Untracked(); len(got) > 0 {
		t.Fatalf("signals read once, outside any binding: %v", got)
	}
}

func TestEditorEditingPrefillsAndKeepsSecretsBlank(t *testing.T) {
	profile := testConn("1", "Local", "g1")
	profile.Environment = "prod"
	profile.SSL = &dbdriver.SSLConfig{Mode: "require", CACert: "ca.pem"}
	a := newTestApp(t, &fakeConnections{groups: []storage.Group{{ID: "g1", Name: "Work"}}})
	ed := newConnectionEditor(a, "", &profile)
	ui.NewTester(ed.view, 760, 640)

	d := ed.draft()
	if d.ID != "1" || d.Name != "Local" || d.GroupID != "g1" || d.Environment != "prod" {
		t.Fatalf("draft = %+v", d)
	}
	if d.SSL == nil || d.SSL.Mode != "require" || d.SSL.CACert != "ca.pem" {
		t.Fatalf("ssl = %+v", d.SSL)
	}
	if d.Password != "" || d.ClearPassword {
		t.Fatalf("secrets should not round-trip: password=%q clear=%v", d.Password, d.ClearPassword)
	}
}

func TestEditorClearsStoredPassword(t *testing.T) {
	profile := testConn("1", "Local", "")
	a := newTestApp(t, &fakeConnections{})
	ed := newConnectionEditor(a, "", &profile)
	tt := ui.NewTester(ed.view, 760, 640)

	if !tt.HasText(bridge.Tr("connection.form.passwordKeepHint")) {
		t.Fatalf("missing password hint: %q", tt.Texts())
	}
	if err := tt.Click(bridge.Tr("connection.form.passwordClear")); err != nil {
		t.Fatal(err)
	}
	if d := ed.draft(); !d.ClearPassword {
		t.Fatal("clear flag not set on the draft")
	}
	if !tt.HasText(bridge.Tr("connection.form.passwordWillClear")) {
		t.Fatalf("missing clearing hint: %q", tt.Texts())
	}
	if err := tt.Click(bridge.Tr("connection.form.passwordClearUndo")); err != nil {
		t.Fatal(err)
	}
	if d := ed.draft(); d.ClearPassword {
		t.Fatal("clear flag not withdrawn")
	}
}
