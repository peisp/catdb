package nativeapp

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"catdb/internal/dbdriver"
	"catdb/internal/nativeapp/conneditor"
	"catdb/internal/nativeapp/core"
	"catdb/internal/services"
	"catdb/internal/storage"
	"catdb/locales"
)

func newTestEditor(t *testing.T, a *core.App, driver string, profile *storage.ConnectionProfile) *conneditor.ConnectionEditor {
	t.Helper()
	ed, err := conneditor.NewConnectionEditor(a, driver, profile)
	if err != nil {
		t.Fatal(err)
	}
	return ed
}

func TestEditorDefaultsBuildDraft(t *testing.T) {
	a := newTestApp(t, &fakeConnections{})
	ed := newTestEditor(t, a, "mysql", nil)
	tt := ui.NewTester(ed.View, 760, 640)

	for _, want := range []string{"Type", "mysql", "Name", "Group", "Environment", "General", "SSL", "Host", "Port", "User", "Password", "Database", "Test Connection", "Save"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in editor: %q", want, tt.Texts())
		}
	}

	tt.Type("My DB")
	d := ed.Draft()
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

func TestEditorNumberFieldsAreTypedNotStepped(t *testing.T) {
	conns := &fakeConnections{}
	a := newTestApp(t, conns)
	ed := newTestEditor(t, a, "mysql", nil)
	tt := ui.NewTester(ed.View, 720, 600)

	for _, stepper := range []string{"Decrease", "Increase", "−", "+"} {
		if tt.HasText(stepper) {
			t.Fatalf("number fields show a stepper (%q): %q", stepper, tt.Texts())
		}
	}

	ed.Name.Set("Local")
	ed.Field("port").Text.Set("abc")
	tt.Frame()
	if !tt.HasText(locales.ConnectionFormNumberInvalid()) {
		t.Fatalf("missing the number error: %q", tt.Texts())
	}
	ed.Save()
	if len(conns.saved) != 0 {
		t.Fatalf("saved while the port was not a number: %+v", conns.saved)
	}

	ed.Field("port").Text.Set("3306")
	tt.Frame()
	if tt.HasText(locales.ConnectionFormNumberInvalid()) {
		t.Fatalf("the number error outlived the fix: %q", tt.Texts())
	}
}

func TestEditorEditingPrefillsSavedPasswords(t *testing.T) {
	profile := testConn("1", "Local", "g1")
	profile.Environment = "prod"
	profile.SSL = &dbdriver.SSLConfig{Mode: "require", CACert: "ca.pem"}
	drivers := fakeDrivers()
	drivers[0].Schema = append(drivers[0].Schema,
		dbdriver.ConnParamField{Key: "sshTunnel.password", Type: "password", Group: "ssh"},
		dbdriver.ConnParamField{Key: "sshTunnel.privateKeyPass", Type: "password", Group: "ssh"},
	)
	a := newTestApp(t, &fakeConnections{
		drivers: drivers, groups: []storage.Group{{ID: "g1", Name: "Work"}},
		secret: storage.Secret{Password: "db-test", SSHPassword: "ssh-test", SSHKeyPassword: "passphrase-test"},
	})
	ed := newTestEditor(t, a, "", &profile)
	tt := ui.NewTester(ed.View, 760, 640)
	if tt.HasExactText("db-test") {
		t.Fatal("credential visible before reveal")
	}
	if err := tt.Click(locales.CommonShowCredential()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("db-test") || ed.Field("sshTunnel.password").Text.Peek() != "ssh-test" ||
		ed.Field("sshTunnel.privateKeyPass").Text.Peek() != "passphrase-test" {
		t.Fatal("saved passwords were not filled in")
	}
	d := ed.Draft()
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
	a := newTestApp(t, &fakeConnections{secret: storage.Secret{Password: "db-test"}})
	ed := newTestEditor(t, a, "", &profile)
	tt := ui.NewTester(ed.View, 760, 640)

	if !tt.HasText(locales.ConnectionFormPasswordKeepHint()) {
		t.Fatalf("missing password hint: %q", tt.Texts())
	}
	if err := tt.Click(locales.ConnectionFormPasswordClear()); err != nil {
		t.Fatal(err)
	}
	if d := ed.Draft(); !d.ClearPassword {
		t.Fatal("clear flag not set on the draft")
	}
	if !tt.HasText(locales.ConnectionFormPasswordWillClear()) {
		t.Fatalf("missing clearing hint: %q", tt.Texts())
	}
	if err := tt.Click(locales.ConnectionFormPasswordClearUndo()); err != nil {
		t.Fatal(err)
	}
	if d := ed.Draft(); d.ClearPassword || ed.Field("password").Text.Peek() != "db-test" {
		t.Fatal("clear flag not withdrawn")
	}
}

func TestEditorRailFollowsClick(t *testing.T) {
	twoDrivers := append(fakeDrivers(), services.DriverInfo{
		Name: "postgres",
		Schema: []dbdriver.ConnParamField{
			{Key: "host", Label: "Host", Type: "text", Default: "127.0.0.1", Required: true, Group: "general"},
			{Key: "port", Label: "Port", Type: "number", Default: "5432", Required: true, Group: "general"},
		},
	})
	a := newTestApp(t, &fakeConnections{drivers: twoDrivers})
	ed := newTestEditor(t, a, "mysql", nil)
	tt := ui.NewTester(ed.View, 720, 600)

	if !tt.Checked("mysql") || tt.Checked("postgres") {
		t.Fatal("the initial driver is not the chosen one")
	}
	if err := tt.Click("postgres"); err != nil {
		t.Fatal(err)
	}
	if !tt.Checked("postgres") || tt.Checked("mysql") {
		t.Fatal("the rail did not follow the click")
	}
	if got := ed.Draft().Driver; got != "postgres" {
		t.Fatalf("draft driver = %q, want postgres", got)
	}
	if got := ed.Num("port"); got != 5432 {
		t.Fatalf("the form did not switch to postgres: port = %v", got)
	}
	if got := tt.Untracked(); len(got) > 0 {
		t.Fatalf("signals read once, outside any binding: %v", got)
	}
}

func TestEditorTestMessageIsSelectable(t *testing.T) {
	a := newTestApp(t, &fakeConnections{})
	ed := newTestEditor(t, a, "mysql", nil)
	tt := ui.NewTester(ed.View, 720, 600)

	msg := "dial tcp 127.0.0.1:3306: connect: connection refused"
	ed.TestState.Set(conneditor.TestFailed)
	ed.TestMessage.Set(msg)
	tt.Frame()

	r, ok := tt.Find(msg)
	if !ok {
		t.Fatalf("the test message does not show: %q", tt.Texts())
	}
	tt.ClickAt(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(ui.Cmd, ui.KeyC)
	if got := tt.Clipboard(); got != msg {
		t.Fatalf("copied %q, want %q", got, msg)
	}
}

func TestEditorClearsTestResultOnEdit(t *testing.T) {
	a := newTestApp(t, &fakeConnections{})
	ed := newTestEditor(t, a, "mysql", nil)
	tt := ui.NewTester(ed.View, 720, 600)
	ed.TestState.Set(conneditor.TestOK)
	ed.TestMessage.Set(locales.ConnectionFormTestSuccess())
	tt.Frame()
	ed.Name.Set("edited")
	tt.Frame()
	if ed.TestState.Peek() != conneditor.TestIdle || ed.TestMessage.Peek() != "" {
		t.Fatalf("stale test result kept: state=%d message=%q", ed.TestState.Peek(), ed.TestMessage.Peek())
	}
}

func TestEditorKeepsGroupIDWithDuplicateLabels(t *testing.T) {
	groups := []storage.Group{
		{ID: "first", Name: "Work"}, {ID: "second", Name: "Work"},
		{ID: "named", Name: locales.ConnectionFormUngrouped()},
	}
	a := newTestApp(t, &fakeConnections{groups: groups})
	profile := testConn("1", "Local", "second")
	ed := newTestEditor(t, a, "", &profile)
	tt := ui.NewTester(ed.View, 760, 640)
	if ed.Draft().GroupID != "second" {
		t.Fatal("lost the saved group")
	}
	for _, label := range []string{"Work (second)", locales.ConnectionFormUngrouped() + " (named)"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	if got := ed.Draft().GroupID; got != "named" {
		t.Fatalf("selected group = %q", got)
	}
}
