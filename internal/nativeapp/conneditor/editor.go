package conneditor

import (
	"context"
	"fmt"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"catdb/internal/dbdriver"
	"catdb/internal/nativeapp/core"
	"catdb/internal/nativeapp/widgets"
	"catdb/internal/services"
	"catdb/internal/storage"
	"catdb/locales"
)

// The connection editor: a native window with the driver rail, the
// name/group/environment header, the driver's ConnectionSchema fields grouped
// in tabs, and the test/save action bar. The window draws its own title bar
// band (a hidden title bar), so the rail and the form run to the top edge
// under the system's window controls.
var (
	editorRoot   = s.Of(s.Direction(s.Horizontal), s.Width(s.Fill), s.Height(s.Fill), s.Background(widgets.ColorContent))
	editorMain   = s.Of(s.Direction(s.Vertical), s.Grow(1), s.MinWidth(0), s.Gap(0))
	editorHeader = s.Of(s.NoShrink(true), widgets.Pad(8, 22, 14), widgets.Gap(10))
	editorTabs   = s.Of(s.Height(core.TabStripHeight), s.NoShrink(true), s.Align(s.Stretch), widgets.Gap(2), widgets.Pad(0, 12),
		s.Background(widgets.ColorChrome), s.BorderWidth(0, 0, 1, 0), s.BorderColor(widgets.ColorSeparator))
	editorBody      = s.Of(s.Grow(1), s.MinHeight(0), s.MinWidth(0))
	editorPaneStyle = s.Of(s.Grow(1), widgets.Pad(14, 22, 16))
	editorAction    = s.Of(s.NoShrink(true), widgets.Pad(10, 22), widgets.Gap(8), s.Background(widgets.ColorChrome),
		s.BorderWidth(1, 0, 0, 0), s.BorderColor(widgets.ColorSeparator))
	editorRail = s.Of(s.Width(152), s.NoShrink(true), widgets.Pad(0, 8, 16, 8), widgets.Gap(2),
		s.Background(widgets.ColorSidebar), s.BorderWidth(0, 1, 0, 0), s.BorderColor(widgets.ColorSeparator))
	railLabel  = s.Of(widgets.GroupTitle, widgets.Pad(0, 6, 8, 6))
	railItem   = s.Of(s.Height(30), widgets.Pad(0, 8), s.Radius(6), widgets.Gap(8), s.Align(s.Center))
	railName   = s.Of(widgets.Fs(13), s.SingleLine(true), s.MinWidth(0), s.Grow(1))
	editorHint = s.Of(widgets.Fs(11), s.TextColor(widgets.ColorTextSecondary), s.LineHeight(1.35))
	linkButton = s.Of(s.Height(18), widgets.Pad(0, 2), s.Background(s.Transparent), s.BorderWidth(0),
		widgets.Fs(11), s.TextColor(widgets.ColorAccent), s.Hover(s.Opacity(0.8)))

	editorStatus  = s.Of(s.NoShrink(true), widgets.Gap(8), s.Align(s.Center), widgets.Pad(0, 2, 4, 2))
	actionButtons = s.Of(s.Direction(s.Horizontal), s.Width(s.Fill), widgets.Gap(8), s.Align(s.Center))
)

// editorTitleBarHeight is the band left for the window controls above the
// content on Windows and Linux (macOS reports its own TitleBar room).
const editorTitleBarHeight = 40

// fieldValue is one driver-schema field and the signal its control writes.
type EditorField struct {
	def           dbdriver.ConnParamField
	Text          *ui.Signal[string] // text, number and select fields
	flag          *ui.Signal[bool]
	cleared       *ui.Signal[bool] // password fields only
	savedPassword string
	input         ui.Element
}

func (f *EditorField) isSecret() bool { return f.def.Type == "password" }

type ConnectionEditor struct {
	app     *core.App
	win     *mygo.Window
	ctx     *ui.Context
	profile *storage.ConnectionProfile // nil for a new connection
	drivers []services.DriverInfo
	groups  []storage.Group

	targetDriver string
	targetID     string

	driverName string
	fields     []*EditorField
	groupKeys  []string
	envKeys    []string
	envLabels  []string

	driver     *ui.Signal[string]
	Name       *ui.Signal[string]
	group      *ui.Signal[string]
	envLabel   *ui.Signal[string]
	groupIdx   *ui.Signal[int]
	nameError  *ui.Signal[string]
	nameInput  ui.Element
	focusField *EditorField

	TestState   *ui.Signal[int]
	TestMessage *ui.Signal[string]
	testMs      *ui.Signal[int]
	saving      *ui.Signal[bool]

	cancelTest context.CancelFunc
}

const (
	TestIdle = iota
	testRunning
	TestOK
	TestFailed
	testCanceled
)

var driverOrder = []string{"mysql", "mariadb", "postgres", "sqlite"}

// NewConnectionEditor loads what the window needs. It runs on the main thread
// (the window is created right after).
func NewConnectionEditor(a *core.App, driver string, profile *storage.ConnectionProfile) (*ConnectionEditor, error) {
	ctx := context.Background()
	ed := &ConnectionEditor{
		app:         a,
		profile:     profile,
		drivers:     a.Deps.Connections.ListDrivers(ctx),
		groups:      a.M.Groups.Peek(),
		driver:      ui.NewSignal(""),
		Name:        ui.NewSignal(""),
		group:       ui.NewSignal(""),
		envLabel:    ui.NewSignal(""),
		groupIdx:    ui.NewSignal(0),
		nameError:   ui.NewSignal(""),
		TestState:   ui.NewSignal(TestIdle),
		TestMessage: ui.NewSignal(""),
		testMs:      ui.NewSignal(0),
		saving:      ui.NewSignal(false),
	}
	ed.envKeys = []string{"", "dev", "test", "staging", "prod"}
	for _, k := range ed.envKeys {
		ed.envLabels = append(ed.envLabels, core.EnvLabel(k))
	}

	if profile != nil {
		ed.targetID = profile.ID
		ed.targetDriver = profile.Driver
		ed.Name.Set(profile.Name)
		ed.envLabel.Set(core.EnvLabel(profile.Environment))
		ed.group.Set(profile.GroupID)
		driver = profile.Driver
	} else {
		ed.envLabel.Set(core.EnvLabel(""))
	}
	if driver == "" {
		driver = ed.firstDriver()
	}
	ed.targetDriver = driver
	ed.resetFields(driver)
	if profile != nil && slices.ContainsFunc(ed.fields, (*EditorField).isSecret) {
		secret, err := a.Deps.Connections.GetConnectionSecret(ctx, profile.ID)
		if err != nil {
			return nil, err
		}
		ed.prefillPassword("password", secret.Password)
		ed.prefillPassword("sshTunnel.password", secret.SSHPassword)
		ed.prefillPassword("sshTunnel.privateKeyPass", secret.SSHKeyPassword)
	}
	return ed, nil
}

func (ed *ConnectionEditor) prefillPassword(key, value string) {
	if f := ed.Field(key); f != nil {
		f.savedPassword = value
		f.Text.Set(value)
	}
}

func (ed *ConnectionEditor) firstDriver() string {
	rank := func(n string) int {
		for i, d := range driverOrder {
			if d == n {
				return i
			}
		}
		return len(driverOrder)
	}
	sorted := append([]services.DriverInfo(nil), ed.drivers...)
	sort.SliceStable(sorted, func(i, j int) bool { return rank(sorted[i].Name) < rank(sorted[j].Name) })
	if len(sorted) == 0 {
		return ""
	}
	return sorted[0].Name
}

// driverInfo finds the schema of a driver by name.
func (ed *ConnectionEditor) driverInfo(name string) (services.DriverInfo, bool) {
	for _, d := range ed.drivers {
		if d.Name == name {
			return d, true
		}
	}
	return services.DriverInfo{}, false
}

// resetFields builds the field signals for driverName, seeding the profile's
// values when it belongs to the same driver. Main thread only.
func (ed *ConnectionEditor) resetFields(driverName string) {
	ed.driverName = driverName
	ed.driver.Set(driverName)
	ed.fields = nil
	ed.groupKeys = nil

	info, ok := ed.driverInfo(driverName)
	if !ok {
		ed.groupIdx.Set(0)
		return
	}
	groupSet := map[string]bool{}
	for i := range info.Schema {
		def := info.Schema[i]
		if def.Group == "" {
			def.Group = "general"
		}
		fv := &EditorField{def: def}
		switch def.Type {
		case "bool":
			fv.flag = ui.NewSignal(ed.initialBool(def))
		default:
			fv.Text = ui.NewSignal(ed.initialText(def))
		}
		if fv.isSecret() {
			fv.cleared = ui.NewSignal(false)
		}
		ed.fields = append(ed.fields, fv)
		group := def.Group
		if !groupSet[group] {
			groupSet[group] = true
			ed.groupKeys = append(ed.groupKeys, group)
		}
	}
	ed.sortGroupKeys()
	ed.groupIdx.Set(0)
}

func (ed *ConnectionEditor) sortGroupKeys() {
	rank := func(g string) int {
		for i, k := range []string{"general", "advanced", "ssl", "ssh"} {
			if k == g {
				return i
			}
		}
		return len(driverOrder)
	}
	sort.SliceStable(ed.groupKeys, func(i, j int) bool {
		ri, rj := rank(ed.groupKeys[i]), rank(ed.groupKeys[j])
		if ri != rj {
			return ri < rj
		}
		return ed.groupKeys[i] < ed.groupKeys[j]
	})
}

// initialText reads the schema default or, for the saved profile's driver,
// the profile's value. Passwords are loaded separately from the keyring.
func (ed *ConnectionEditor) initialText(def dbdriver.ConnParamField) string {
	if def.Type == "password" {
		return ""
	}
	if v, ok := ed.profileValue(def.Key); ok {
		switch x := v.(type) {
		case string:
			return x
		case float64:
			return strconv.FormatFloat(x, 'f', -1, 64)
		}
	}
	return def.Default
}

func (ed *ConnectionEditor) initialBool(def dbdriver.ConnParamField) bool {
	if v, ok := ed.profileValue(def.Key); ok {
		if b, isBool := v.(bool); isBool {
			return b
		}
	}
	return def.Default == "true"
}

// profileValue returns the saved profile's value for a schema key.
func (ed *ConnectionEditor) profileValue(key string) (any, bool) {
	p := ed.profile
	if p == nil {
		return nil, false
	}
	switch key {
	case "host":
		return p.Host, true
	case "port":
		return float64(p.Port), true
	case "user":
		return p.User, true
	case "database":
		return p.Database, true
	}
	if rest, ok := strings.CutPrefix(key, "params."); ok {
		if v, ok := p.Params[rest]; ok {
			return v, true
		}
		return nil, false
	}
	if rest, ok := strings.CutPrefix(key, "ssl."); ok && p.SSL != nil {
		switch rest {
		case "mode":
			return p.SSL.Mode, true
		case "caCert":
			return p.SSL.CACert, true
		case "clientCert":
			return p.SSL.ClientCert, true
		case "clientKey":
			return p.SSL.ClientKey, true
		case "serverName":
			return p.SSL.ServerName, true
		}
	}
	if rest, ok := strings.CutPrefix(key, "sshTunnel."); ok && p.SSHTunnel != nil {
		switch rest {
		case "host":
			return p.SSHTunnel.Host, true
		case "port":
			return float64(p.SSHTunnel.Port), true
		case "user":
			return p.SSHTunnel.User, true
		case "privateKey":
			return p.SSHTunnel.PrivateKey, true
		case "useAgent":
			return p.SSHTunnel.UseAgent, true
		case "knownHostsPath":
			return p.SSHTunnel.KnownHostsPath, true
		}
	}
	return nil, false
}

func (ed *ConnectionEditor) groupNameByID(id string) string {
	for _, g := range ed.groups {
		if g.ID == id {
			return g.Name
		}
	}
	return locales.ConnectionFormUngrouped()
}

func (ed *ConnectionEditor) Field(key string) *EditorField {
	for _, f := range ed.fields {
		if f.def.Key == key {
			return f
		}
	}
	return nil
}

func (ed *ConnectionEditor) str(key string) string {
	f := ed.Field(key)
	if f == nil || f.Text == nil {
		return ""
	}
	return f.Text.Peek()
}

// Num reads a numeric field, 0 while it holds no number.
func (ed *ConnectionEditor) Num(key string) float64 {
	f := ed.Field(key)
	if f == nil || f.Text == nil {
		return 0
	}
	v, err := strconv.ParseFloat(strings.TrimSpace(f.Text.Peek()), 64)
	if err != nil {
		return 0
	}
	return v
}

// numberError is what a numeric field shows below it while it is not the
// whole number the connection takes, "" while it is.
func (ed *ConnectionEditor) numberError(f *EditorField) string {
	s := strings.TrimSpace(f.Text.Get())
	if s == "" {
		if f.def.Required {
			return locales.ConnectionFormNumberRequired()
		}
		return ""
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 0 || n > 1<<30 {
		return locales.ConnectionFormNumberInvalid()
	}
	return ""
}

func (ed *ConnectionEditor) boolean(key string) bool {
	f := ed.Field(key)
	if f == nil || f.flag == nil {
		return false
	}
	return f.flag.Peek()
}

// passwordChange leaves unchanged passwords for the service to read at save/test time.
func (ed *ConnectionEditor) passwordChange(key string) (string, bool) {
	f := ed.Field(key)
	if f == nil {
		return "", false
	}
	value := f.Text.Peek()
	if value == f.savedPassword {
		value = ""
	}
	return value, f.cleared.Peek()
}

// Draft assembles the service's JSON shape from the current controls.
func (ed *ConnectionEditor) Draft() services.ConnectionDraft {
	d := services.ConnectionDraft{
		Name:     strings.TrimSpace(ed.Name.Peek()),
		Driver:   ed.driverName,
		GroupID:  ed.group.Peek(),
		Host:     ed.str("host"),
		Port:     int(ed.Num("port")),
		User:     ed.str("user"),
		Database: ed.str("database"),
	}
	if d.GroupID == "" {
		d.GroupID = ""
	}
	if env := ed.envKey(); env != "" {
		d.Environment = env
	}
	if ed.profile != nil {
		d.ID = ed.profile.ID
	}

	params := map[string]string{}
	for _, f := range ed.fields {
		rest, ok := strings.CutPrefix(f.def.Key, "params.")
		if !ok {
			continue
		}
		v := ed.fieldString(f)
		if v != "" {
			params[rest] = v
		}
	}
	if len(params) > 0 {
		d.Params = params
	}

	if mode := ed.str("ssl.mode"); mode != "" && mode != "disable" {
		d.SSL = &dbdriver.SSLConfig{
			Mode:       mode,
			CACert:     ed.str("ssl.caCert"),
			ClientCert: ed.str("ssl.clientCert"),
			ClientKey:  ed.str("ssl.clientKey"),
			ServerName: ed.str("ssl.serverName"),
		}
	}
	if ed.Field("sshTunnel.host") != nil && (ed.str("sshTunnel.host") != "" || ed.str("sshTunnel.user") != "") {
		d.SSHTunnel = &dbdriver.SSHConfig{
			Host:           ed.str("sshTunnel.host"),
			Port:           int(ed.Num("sshTunnel.port")),
			User:           ed.str("sshTunnel.user"),
			PrivateKey:     ed.str("sshTunnel.privateKey"),
			UseAgent:       ed.boolean("sshTunnel.useAgent"),
			KnownHostsPath: ed.str("sshTunnel.knownHostsPath"),
		}
	}
	d.Password, d.ClearPassword = ed.passwordChange("password")
	d.SSHPassword, d.ClearSSHPassword = ed.passwordChange("sshTunnel.password")
	d.SSHKeyPassword, d.ClearSSHKeyPassword = ed.passwordChange("sshTunnel.privateKeyPass")
	return d
}

func (ed *ConnectionEditor) fieldString(f *EditorField) string {
	if f.flag != nil {
		return strconv.FormatBool(f.flag.Peek())
	}
	return strings.TrimSpace(f.Text.Peek())
}

func (ed *ConnectionEditor) envKey() string {
	label := ed.envLabel.Peek()
	for i, l := range ed.envLabels {
		if l == label {
			return ed.envKeys[i]
		}
	}
	return ""
}

func (ed *ConnectionEditor) post(fn func()) {
	if ed.ctx != nil {
		ed.ctx.Post(fn)
	}
}

func (ed *ConnectionEditor) toast(message string) {
	if ed.ctx != nil {
		ed.ctx.Toast(message)
	}
}

// selectDriver switches the form to another driver (new connections only).
func (ed *ConnectionEditor) selectDriver(name string) {
	if ed.profile != nil || name == ed.driverName {
		return
	}
	ed.resetFields(name)
	if ed.win != nil {
		ed.win.SetTitle(locales.WindowNewConnection() + " — " + name)
	}
}

// test runs the draft against the server, with a cancelable context.
func (ed *ConnectionEditor) test() {
	if ed.TestState.Peek() == testRunning {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	ed.cancelTest = cancel
	ed.TestState.Set(testRunning)
	ed.TestMessage.Set(locales.ConnectionFormTesting())
	ed.testMs.Set(0)
	d := ed.Draft()
	go func() {
		start := time.Now()
		err := ed.app.Deps.Connections.TestConnection(ctx, d)
		ms := int(time.Since(start).Milliseconds())
		canceled := ctx.Err() != nil
		ed.post(func() {
			ed.cancelTest = nil
			ed.testMs.Set(ms)
			switch {
			case canceled:
				ed.TestState.Set(testCanceled)
				ed.TestMessage.Set(locales.ConnectionFormTestCanceled())
			case err != nil:
				ed.TestState.Set(TestFailed)
				ed.TestMessage.Set(err.Error())
			default:
				ed.TestState.Set(TestOK)
				ed.TestMessage.Set(locales.ConnectionFormTestSuccess())
			}
		})
	}()
}

func (ed *ConnectionEditor) cancelRunningTest() {
	if ed.cancelTest != nil {
		ed.cancelTest()
	}
}

// Save validates the draft and stores it, closing the window on success.
func (ed *ConnectionEditor) Save() {
	if ed.saving.Peek() {
		return
	}
	if strings.TrimSpace(ed.Name.Peek()) == "" {
		ed.nameError.Set(locales.ConnectionFormNameRequired())
		ed.nameInput.Focus()
		return
	}
	ed.nameError.Set("")
	if ed.driverName == "" {
		ed.toast(locales.ConnectionFormDriverRequired())
		return
	}
	// Numeric fields say below themselves what is wrong; saving waits for
	// them to be whole numbers.
	for _, f := range ed.fields {
		if f.def.Type == "number" && ed.numberError(f) != "" {
			// TabPanels mounts only the selected page. Focus the input as
			// it mounts when a different section contains the invalid field.
			if f.input.Valid() {
				f.input.Focus()
			} else if idx := slices.Index(ed.groupKeys, f.def.Group); idx >= 0 {
				ed.focusField = f
				ed.groupIdx.Set(idx)
			}
			return
		}
	}
	ed.saving.Set(true)
	d := ed.Draft()
	go func() {
		saved, err := ed.app.Deps.Connections.SaveConnection(context.Background(), d)
		ed.post(func() {
			ed.saving.Set(false)
			if err != nil {
				ed.toast(err.Error())
				return
			}
			ed.app.Actions.OnConnectionSaved(saved)
			ed.Close()
		})
	}()
}

func (ed *ConnectionEditor) Close() {
	if ed.win != nil {
		ed.win.Close()
	}
}

func (ed *ConnectionEditor) Focus() {
	if ed.win != nil {
		ed.win.Show()
		ed.win.Focus()
	}
}

func (ed *ConnectionEditor) Matches(driver, id string) bool {
	if id != "" {
		return ed.targetID == id
	}
	return ed.targetID == "" && ed.targetDriver == driver
}

// open creates the native child window. Called on the main thread.
func (ed *ConnectionEditor) open() {
	title := locales.WindowNewConnection()
	if ed.profile != nil {
		title = locales.WindowEditConnection()
		if ed.profile.Name != "" {
			title += " — " + ed.profile.Name
		}
	} else if ed.targetDriver != "" {
		title += " — " + ed.targetDriver
	}
	ed.win = mygo.NewWindow(mygo.WindowOptions{
		Title:     title,
		Width:     720,
		Height:    600,
		MinWidth:  620,
		MinHeight: 520,
		StateKey:  "connection-editor",
		// No visible title: the window controls float over the rail, as in
		// Finder's or Xcode's utility windows. The window is independent of
		// the main one: as a MyGo child window it would be ordered above the
		// main window every time that one came in front, so a click on the
		// main window would leave the editor on top.
		TitleBarStyle:   mygo.TitleBarHiddenInset,
		TitleBarHeight:  editorTitleBarHeight,
		AutoHideMenuBar: runtime.GOOS != "darwin",
		Content:         ui.View(ed.View),
	})
	ed.win.OnClosed(func() { editorClosed(ed.app, ed) })
}

func (ed *ConnectionEditor) View() {
	c := ui.Current()
	ed.ctx = c
	ui.OnCleanup(ed.cancelRunningTest)
	c.Root().Style(s.Background(widgets.ColorContent))

	bar := c.TitleBar()
	ui.Box().Style(editorRoot).Children(func() {
		ed.driverRail(bar)
		// One native form aligns the profile and driver fields across
		// the tab bar while only the driver fields scroll.
		ui.Form(func() {
			// The band the window controls take is the drag handle.
			ui.Box().Style(s.Dynamic(func() s.Attr {
				return s.Of(s.Height(bar.Get().Bottom), s.NoShrink(true))
			})).DragWindow()
			ui.Column().Style(editorHeader).Children(func() { ed.headerForm() })
			ui.Divider().Style(s.Background(widgets.ColorSeparator))
			ui.Column().Style(editorBody).Children(func() {
				ui.DynamicOn(func() string { return ed.driver.Get() }, func(string) { ed.fieldsArea() })
			})
			ed.actionBar()
		}).Style(editorMain)
	})
	// Editing any value makes an earlier test result stale.
	ui.WatchFunc(func() string {
		var b strings.Builder
		b.WriteString(ed.driver.Get())
		b.WriteByte(0)
		b.WriteString(ed.Name.Get())
		b.WriteString(ed.group.Get())
		b.WriteString(ed.envLabel.Get())
		for _, f := range ed.fields {
			if f.Text != nil {
				b.WriteString(f.Text.Get())
			}
			if f.flag != nil {
				if f.flag.Get() {
					b.WriteByte('1')
				} else {
					b.WriteByte('0')
				}
			}
			if f.cleared != nil {
				if f.cleared.Get() {
					b.WriteByte('1')
				} else {
					b.WriteByte('0')
				}
			}
		}
		return b.String()
	}, func(_, _ string) {
		if ed.TestState.Peek() == TestOK || ed.TestState.Peek() == TestFailed {
			ed.TestState.Set(TestIdle)
			ed.TestMessage.Set("")
			ed.testMs.Set(0)
		}
	}, func(a, b string) bool { return a == b })
	ui.Shortcut(ui.Cmd, ui.KeyS, ed.Save)
	ui.Shortcut(0, ui.KeyEscape, ed.Close)
	// Return runs the dialog's default action, as in a macOS sheet.
	ui.Shortcut(0, ui.KeyEnter, ed.Save)
}

func (ed *ConnectionEditor) driverRail(bar ui.Reader[ui.TitleBar]) {
	ui.Column().Style(editorRail).Children(func() {
		// Room for the window controls, which float over the rail.
		ui.Box().Style(s.Dynamic(func() s.Attr {
			return s.Of(s.Height(bar.Get().Bottom+8), s.NoShrink(true))
		})).DragWindow()
		ui.Text(locales.ConnectionFormDriverType()).Style(railLabel)
		if len(ed.drivers) == 0 {
			ui.Text(locales.ConnectionFormNoDrivers()).Style(editorHint)
			return
		}
		sorted := append([]services.DriverInfo(nil), ed.drivers...)
		rank := func(n string) int {
			for i, d := range driverOrder {
				if d == n {
					return i
				}
			}
			return len(driverOrder)
		}
		sort.SliceStable(sorted, func(i, j int) bool { return rank(sorted[i].Name) < rank(sorted[j].Name) })
		ui.Column().Style(widgets.Gap(2)).Role(ui.RoleRadioGroup).FocusGroup(ui.Vertical).
			Label(locales.ConnectionFormDriverType()).Children(func() {
			for _, d := range sorted {
				name := d.Name
				locked := ed.profile != nil && name != ed.targetDriver
				// The choice is a persistent one (a picker, not a source list):
				// it keeps the accent-soft chip look while the form has the focus.
				chosen := func() bool { return ed.driver.Get() == name }
				item := ui.Row().Style(railItem,
					s.When(chosen, s.Background(widgets.ColorAccentSoft)),
					s.When(func() bool { return !chosen() }, s.Hover(s.Background(widgets.ColorHoverFill))),
					s.When(func() bool { return locked }, s.Opacity(0.35)),
				).Focusable().Role(ui.RoleRadio).Label(name).Children(func() {
					ui.Icon(widgets.DriverIcon(d.Name)).Style(s.Width(14), s.Height(14), s.TextColor(func() s.Color {
						if chosen() {
							return widgets.ColorAccent
						}
						return widgets.ColorTextSecondary
					}))
					ui.Text(name).Style(railName, s.TextColor(func() s.Color {
						if chosen() {
							return widgets.ColorTextPrimary
						}
						return widgets.ColorTextSecondary
					}))
				})
				item.Checked(chosen)
				if locked {
					item.Disabled(true)
				} else {
					item.OnClick(func() { ed.selectDriver(name) })
				}
			}
		})
	})
}

func (ed *ConnectionEditor) headerForm() {
	groupIDs := []string{""}
	counts := map[string]int{locales.ConnectionFormUngrouped(): 1}
	for _, g := range ed.groups {
		groupIDs = append(groupIDs, g.ID)
		counts[g.Name]++
	}

	ui.Field(locales.ConnectionFormName()+" *", func() {
		input := ui.TextInput(ed.Name).Placeholder("My Database")
		input.Ref(&ed.nameInput)
		input.OnChange(func() {
			if strings.TrimSpace(ed.Name.Peek()) != "" {
				ed.nameError.Set("")
			}
		})
		input.Focus()
	}).Error(ed.nameError)
	ui.Field(locales.ConnectionFormGroup(), func() {
		ui.SelectNamed(ed.group, groupIDs, func(id string) string {
			label := ed.groupNameByID(id)
			if id != "" && counts[label] > 1 {
				return label + " (" + id + ")"
			}
			return label
		})
	})
	ui.Field(locales.ConnectionFormEnvironment(), func() {
		ui.Select(ed.envLabel, ed.envLabels)
	})
}

func (ed *ConnectionEditor) fieldsArea() {
	if len(ed.groupKeys) == 0 {
		ui.Column().Style(s.Grow(1), widgets.Pad(20)).Children(func() {
			ui.Text(locales.ConnectionFormNoDrivers()).Style(editorHint)
		})
		return
	}
	labels := make([]string, len(ed.groupKeys))
	for i, g := range ed.groupKeys {
		labels[i] = groupLabel(g)
	}
	// A tab bar, as macOS's tab views use: the chosen section in the label
	// color over an accent underline that meets the content below it. A
	// driver with one section shows no bar, as a single tab says nothing.
	if len(labels) > 1 {
		ui.Tabs(ed.groupIdx, labels...).
			Style(editorTabs).
			Label(locales.ConnectionFormSections())
	}
	panels := make([]func(), len(ed.groupKeys))
	for i, key := range ed.groupKeys {
		i, key := i, key
		panels[i] = func() { ed.fieldsPane(key) }
	}
	ui.TabPanels(ed.groupIdx, panels...).Style(s.Grow(1), s.MinHeight(0))
}

func (ed *ConnectionEditor) fieldsPane(groupKey string) {
	ui.ScrollView().Style(editorPaneStyle, s.Grow(1)).Children(func() {
		ui.Column().Style(widgets.Gap(10)).Children(func() {
			for _, f := range ed.fields {
				if f.def.Group == groupKey {
					ed.fieldRow(f)
				}
			}
		})
	})
}

func (ed *ConnectionEditor) fieldRow(f *EditorField) {
	label := fieldLabel(f.def)
	if f.def.Required {
		label += " *"
	}
	field := ui.Field(label, func() {
		switch f.def.Type {
		case "select":
			ui.Select(f.Text, f.def.Options)
		case "bool":
			ui.Checkbox(f.flag, "")
		case "password":
			ed.secretField(f)
		default:
			input := ui.TextInput(f.Text)
			input.Ref(&f.input)
			if ed.focusField == f {
				ed.focusField = nil
				input.Focus()
			}
		}
	})
	if f.def.Type == "number" {
		// A port or a byte count is typed, as on macOS: no stepper.
		field.Error(func() string { return ed.numberError(f) })
	}
	if help := fieldHelp(f.def); help != "" && f.def.Type != "password" {
		field.Description(help)
	}
}

// secretField draws a password input with the "saved in the keychain" hint
// and, when editing, the clear/undo affordance.
func (ed *ConnectionEditor) secretField(f *EditorField) {
	ui.Column().Style(widgets.Gap(4), s.Width(s.Fill)).Children(func() {
		visible := ui.NewSignal(false)
		ui.Row().Style(widgets.Gap(6), s.Width(s.Fill)).Children(func() {
			ui.TextInput(f.Text).Password(func() bool { return !visible.Get() }).Style(s.Grow(1), s.MinWidth(0)).OnChange(func() { f.cleared.Set(false) })
			widgets.CredentialToggle(visible)
		})
		if ed.profile == nil {
			if help := fieldHelp(f.def); help != "" {
				ui.Text(help).Style(editorHint)
			}
			return
		}
		ui.Row().Style(widgets.Gap(4), s.Align(s.Center)).Children(func() {
			ui.Text(func() string {
				if f.cleared.Get() {
					return locales.ConnectionFormPasswordWillClear()
				}
				return locales.ConnectionFormPasswordKeepHint()
			}).Style(editorHint)
			ui.Button(func() string {
				if f.cleared.Get() {
					return locales.ConnectionFormPasswordClearUndo()
				}
				return locales.ConnectionFormPasswordClear()
			}).Style(linkButton).OnClick(func() {
				f.cleared.Set(!f.cleared.Peek())
				if f.cleared.Peek() {
					f.Text.Set("")
				} else {
					f.Text.Set(f.savedPassword)
				}
			})
		})
	})
}

func (ed *ConnectionEditor) actionBar() {
	ui.Column().Style(editorAction).Children(func() {
		ui.Show(func() bool { return ed.TestState.Get() != TestIdle }, func() {
			ed.testStatusRow()
		}, func() {})
		ui.Row().Style(actionButtons).Children(func() {
			// Testing is secondary: it stays at the leading edge, away from
			// the dialog's own Cancel and Save.
			ui.Show(func() bool { return ed.TestState.Get() == testRunning }, func() {
				ui.Button(locales.ConnectionFormCancelTest()).OnClick(ed.cancelRunningTest)
			}, func() {
				ui.Button(locales.ConnectionFormTestConn()).Disabled(func() bool {
					return ed.saving.Get()
				}).OnClick(ed.test)
			})
			ui.Box().Style(s.Grow(1))
			ui.Button(locales.CommonCancel()).OnClick(ed.Close)
			ui.PrimaryButton(func() string {
				if ed.saving.Get() {
					return locales.CommonSave() + "…"
				}
				return locales.CommonSave()
			}).Disabled(func() bool { return ed.saving.Get() }).OnClick(ed.Save)
		})
	})
}

func (ed *ConnectionEditor) testStatusRow() {
	ui.Row().Style(editorStatus).Children(func() {
		ui.Show(func() bool { return ed.TestState.Get() == testRunning }, func() {
			ui.Spinner().Label(locales.ConnectionFormTesting()).Style(s.Width(12), s.Height(12))
		}, func() {
			ui.Box().Style(widgets.StatusDot, s.Background(func() s.Color {
				switch ed.TestState.Get() {
				case TestOK:
					return widgets.ColorSuccess
				case TestFailed:
					return widgets.ColorDanger
				default:
					return widgets.ColorTextTertiary
				}
			}))
		})
		// A failed test's message is copied into a search or a ticket: it
		// can be selected and copied like any text.
		ui.Text(func() string { return ed.TestMessage.Get() }).
			Style(widgets.Fs(12), s.TextColor(widgets.ColorTextPrimary), s.MinWidth(0), s.SingleLine(true)).
			Tooltip(func() string { return ed.TestMessage.Get() }).
			Selectable()
		ui.Show(func() bool {
			return ed.TestState.Get() == TestOK && ed.testMs.Get() > 0
		}, func() {
			ui.Text(func() string { return fmt.Sprintf("%d ms", ed.testMs.Get()) }).
				Style(widgets.Fs(11), s.Font("monospace"), s.TextColor(widgets.ColorTextSecondary))
		}, func() {})
		ui.Box().Style(s.Grow(1))
		ui.Show(func() bool { return ed.TestState.Get() != testRunning }, func() {
			widgets.ToolButton(widgets.Icons.Close, locales.CommonClose(), func() {
				ed.TestState.Set(TestIdle)
				ed.TestMessage.Set("")
			})
		}, func() {})
	})
}

// --- labels -----------------------------------------------------------------

func groupLabel(key string) string {
	return core.TrOr("connection.form.groups."+key, key)
}

func fieldLabel(def dbdriver.ConnParamField) string {
	return core.TrOr("connection.form.field."+underscoreKey(def.Key), def.Label)
}

func fieldHelp(def dbdriver.ConnParamField) string {
	if def.Help == "" {
		return ""
	}
	return core.TrOr("connection.form.help."+underscoreKey(def.Key), def.Help)
}

func underscoreKey(key string) string { return strings.ReplaceAll(key, ".", "_") }
