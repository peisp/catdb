package nativeapp

import (
	"context"
	"fmt"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"catdb/bridge"
	"catdb/internal/dbdriver"
	"catdb/internal/services"
	"catdb/internal/storage"
)

// The connection editor: a native window with the driver rail, the
// name/group/environment header, the driver's ConnectionSchema fields grouped
// in tabs, and the test/save action bar. The window draws its own title bar
// band (a hidden title bar), so the rail and the form run to the top edge
// under the system's window controls.
var (
	editorRoot   = s.Of(s.Direction(s.Horizontal), s.Width(s.Fill), s.Height(s.Fill), s.Background(colorContent))
	editorMain   = s.Of(s.Direction(s.Vertical), s.Grow(1), s.MinWidth(0))
	editorHeader = s.Of(s.NoShrink(true), pad(2, 24, 10, 24), gap(10))
	editorTabs   = s.Of(s.Height(tabStripHeight), s.NoShrink(true), s.Align(s.Stretch), gap(2), pad(0, 12),
		s.Background(colorChrome), s.BorderWidth(0, 0, 1, 0), s.BorderColor(colorSeparator))
	editorBody   = s.Of(s.Grow(1), s.MinHeight(0), s.MinWidth(0))
	editorPane   = s.Of(s.Grow(1), pad(10, 24, 16, 24))
	editorAction = s.Of(s.NoShrink(true), pad(10, 16), gap(8), s.Background(colorChrome),
		s.BorderWidth(1, 0, 0, 0), s.BorderColor(colorSeparator))
	editorRail = s.Of(s.Width(152), s.NoShrink(true), pad(0, 8, 16, 8), gap(2),
		s.Background(colorSidebar), s.BorderWidth(0, 1, 0, 0), s.BorderColor(colorSeparator))
	railLabel = s.Of(fs(11), tracking(0.5), s.TextColor(colorTextSecondary), s.Opacity(0.75),
		s.NoWrap(true), pad(0, 6, 6, 6))
	railItem   = s.Of(s.Height(26), pad(0, 6), s.Radius(6), gap(8), s.Align(s.Center))
	railName   = s.Of(fs(13), s.NoWrap(true), s.Grow(1))
	editorHint = s.Of(fs(11), s.TextColor(colorTextSecondary), s.LineHeight(1.35))
	linkButton = s.Of(s.Height(18), pad(0, 2), s.Background(s.Transparent), s.BorderWidth(0),
		fs(11), s.TextColor(colorAccent), s.Hover(s.Opacity(0.8)))
	statusDot     = s.Of(s.Width(6), s.Height(6), s.Radius(3))
	editorStatus  = s.Of(s.NoShrink(true), gap(8), s.Align(s.Center), pad(0, 2, 4, 2))
	actionButtons = s.Of(s.Direction(s.Horizontal), s.Width(s.Fill), gap(8), s.Align(s.Center))
)

// editorTitleBarHeight is the band left for the window controls above the
// content on Windows and Linux (macOS reports its own TitleBar room).
const editorTitleBarHeight = 40

// fieldValue is one driver-schema field and the signal its control writes.
type editorField struct {
	def     dbdriver.ConnParamField
	text    *ui.Signal[string] // text, number and select fields
	flag    *ui.Signal[bool]
	cleared *ui.Signal[bool] // password fields only
}

func (f *editorField) isSecret() bool { return f.def.Type == "password" }

type connectionEditor struct {
	app     *App
	win     *mygo.Window
	ctx     *ui.Context
	profile *storage.ConnectionProfile // nil for a new connection
	drivers []services.DriverInfo
	groups  []storage.Group

	targetDriver string
	targetID     string

	driverName string
	fields     []*editorField
	groupKeys  []string
	envKeys    []string
	envLabels  []string

	driver    *ui.Signal[string]
	name      *ui.Signal[string]
	group     *ui.Signal[string]
	envLabel  *ui.Signal[string]
	groupIdx  *ui.Signal[int]
	nameError *ui.Signal[string]

	testState   *ui.Signal[int]
	testMessage *ui.Signal[string]
	testMs      *ui.Signal[int]
	saving      *ui.Signal[bool]

	cancelTest context.CancelFunc
}

const (
	testIdle = iota
	testRunning
	testOK
	testFailed
	testCanceled
)

var driverOrder = []string{"mysql", "mariadb", "postgres", "sqlite"}

// newConnectionEditor loads what the window needs. It runs on the main thread
// (the window is created right after).
func newConnectionEditor(a *App, driver string, profile *storage.ConnectionProfile) *connectionEditor {
	ctx := context.Background()
	ed := &connectionEditor{
		app:         a,
		profile:     profile,
		drivers:     a.deps.Connections.ListDrivers(ctx),
		groups:      a.m.groups.Peek(),
		driver:      ui.NewSignal(""),
		name:        ui.NewSignal(""),
		group:       ui.NewSignal(""),
		envLabel:    ui.NewSignal(""),
		groupIdx:    ui.NewSignal(0),
		nameError:   ui.NewSignal(""),
		testState:   ui.NewSignal(testIdle),
		testMessage: ui.NewSignal(""),
		testMs:      ui.NewSignal(0),
		saving:      ui.NewSignal(false),
	}
	ed.envKeys = []string{"", "dev", "test", "staging", "prod"}
	for _, k := range ed.envKeys {
		ed.envLabels = append(ed.envLabels, envLabel(k))
	}

	if profile != nil {
		ed.targetID = profile.ID
		ed.targetDriver = profile.Driver
		ed.name.Set(profile.Name)
		ed.envLabel.Set(envLabel(profile.Environment))
		ed.group.Set(ed.groupNameByID(profile.GroupID))
		driver = profile.Driver
	} else {
		ed.group.Set(bridge.Tr("connection.form.ungrouped"))
		ed.envLabel.Set(envLabel(""))
	}
	if driver == "" {
		driver = ed.firstDriver()
	}
	ed.targetDriver = driver
	ed.resetFields(driver)
	return ed
}

func (ed *connectionEditor) firstDriver() string {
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
func (ed *connectionEditor) driverInfo(name string) (services.DriverInfo, bool) {
	for _, d := range ed.drivers {
		if d.Name == name {
			return d, true
		}
	}
	return services.DriverInfo{}, false
}

// resetFields builds the field signals for driverName, seeding the profile's
// values when it belongs to the same driver. Main thread only.
func (ed *connectionEditor) resetFields(driverName string) {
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
		fv := &editorField{def: def}
		switch def.Type {
		case "bool":
			fv.flag = ui.NewSignal(ed.initialBool(def))
		default:
			fv.text = ui.NewSignal(ed.initialText(def))
		}
		if fv.isSecret() {
			fv.cleared = ui.NewSignal(false)
		}
		ed.fields = append(ed.fields, fv)
		group := def.Group
		if group == "" {
			group = "general"
		}
		if !groupSet[group] {
			groupSet[group] = true
			ed.groupKeys = append(ed.groupKeys, group)
		}
	}
	ed.sortGroupKeys()
	ed.groupIdx.Set(0)
}

func (ed *connectionEditor) sortGroupKeys() {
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
// the profile's value. Secrets always start blank.
func (ed *connectionEditor) initialText(def dbdriver.ConnParamField) string {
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

func (ed *connectionEditor) initialBool(def dbdriver.ConnParamField) bool {
	if v, ok := ed.profileValue(def.Key); ok {
		if b, isBool := v.(bool); isBool {
			return b
		}
	}
	return def.Default == "true"
}

// profileValue returns the saved profile's value for a schema key.
func (ed *connectionEditor) profileValue(key string) (any, bool) {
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

func (ed *connectionEditor) groupNameByID(id string) string {
	for _, g := range ed.groups {
		if g.ID == id {
			return g.Name
		}
	}
	return bridge.Tr("connection.form.ungrouped")
}

func (ed *connectionEditor) field(key string) *editorField {
	for _, f := range ed.fields {
		if f.def.Key == key {
			return f
		}
	}
	return nil
}

func (ed *connectionEditor) str(key string) string {
	f := ed.field(key)
	if f == nil || f.text == nil {
		return ""
	}
	return f.text.Peek()
}

// num reads a numeric field, 0 while it holds no number.
func (ed *connectionEditor) num(key string) float64 {
	f := ed.field(key)
	if f == nil || f.text == nil {
		return 0
	}
	v, err := strconv.ParseFloat(strings.TrimSpace(f.text.Peek()), 64)
	if err != nil {
		return 0
	}
	return v
}

// numberError is what a numeric field shows below it while it is not the
// whole number the connection takes, "" while it is.
func (ed *connectionEditor) numberError(f *editorField) string {
	s := strings.TrimSpace(f.text.Get())
	if s == "" {
		if f.def.Required {
			return bridge.Tr("connection.form.numberRequired")
		}
		return ""
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 0 || n > 1<<30 {
		return bridge.Tr("connection.form.numberInvalid")
	}
	return ""
}

func (ed *connectionEditor) boolean(key string) bool {
	f := ed.field(key)
	if f == nil || f.flag == nil {
		return false
	}
	return f.flag.Peek()
}

func (ed *connectionEditor) isCleared(key string) bool {
	f := ed.field(key)
	return f != nil && f.cleared != nil && f.cleared.Peek()
}

// draft assembles the service's JSON shape from the current controls.
func (ed *connectionEditor) draft() services.ConnectionDraft {
	d := services.ConnectionDraft{
		Name:     strings.TrimSpace(ed.name.Peek()),
		Driver:   ed.driverName,
		GroupID:  ed.groupID(),
		Host:     ed.str("host"),
		Port:     int(ed.num("port")),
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
	if ed.field("sshTunnel.host") != nil && (ed.str("sshTunnel.host") != "" || ed.str("sshTunnel.user") != "") {
		d.SSHTunnel = &dbdriver.SSHConfig{
			Host:           ed.str("sshTunnel.host"),
			Port:           int(ed.num("sshTunnel.port")),
			User:           ed.str("sshTunnel.user"),
			PrivateKey:     ed.str("sshTunnel.privateKey"),
			UseAgent:       ed.boolean("sshTunnel.useAgent"),
			KnownHostsPath: ed.str("sshTunnel.knownHostsPath"),
		}
	}
	if ed.field("password") != nil {
		d.Password = (ed.str("password"))
		d.ClearPassword = ed.isCleared("password")
	}
	if ed.field("sshTunnel.password") != nil {
		d.SSHPassword = ed.str("sshTunnel.password")
		d.ClearSSHPassword = ed.isCleared("sshTunnel.password")
	}
	if ed.field("sshTunnel.privateKeyPass") != nil {
		d.SSHKeyPassword = ed.str("sshTunnel.privateKeyPass")
		d.ClearSSHKeyPassword = ed.isCleared("sshTunnel.privateKeyPass")
	}
	return d
}

func (ed *connectionEditor) fieldString(f *editorField) string {
	if f.flag != nil {
		return strconv.FormatBool(f.flag.Peek())
	}
	return strings.TrimSpace(f.text.Peek())
}

func (ed *connectionEditor) groupID() string {
	name := ed.group.Peek()
	if name == "" || name == bridge.Tr("connection.form.ungrouped") {
		return ""
	}
	for _, g := range ed.groups {
		if g.Name == name {
			return g.ID
		}
	}
	return ""
}

func (ed *connectionEditor) envKey() string {
	label := ed.envLabel.Peek()
	for i, l := range ed.envLabels {
		if l == label {
			return ed.envKeys[i]
		}
	}
	return ""
}

func (ed *connectionEditor) post(fn func()) {
	if ed.ctx != nil {
		ed.ctx.Post(fn)
	}
}

func (ed *connectionEditor) toast(message string) {
	if ed.ctx != nil {
		ed.ctx.Toast(message)
	}
}

// selectDriver switches the form to another driver (new connections only).
func (ed *connectionEditor) selectDriver(name string) {
	if ed.profile != nil || name == ed.driverName {
		return
	}
	ed.resetFields(name)
}

// test runs the draft against the server, with a cancelable context.
func (ed *connectionEditor) test() {
	if ed.testState.Peek() == testRunning {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	ed.cancelTest = cancel
	ed.testState.Set(testRunning)
	ed.testMessage.Set(bridge.Tr("connection.form.testing"))
	ed.testMs.Set(0)
	d := ed.draft()
	go func() {
		start := time.Now()
		err := ed.app.deps.Connections.TestConnection(ctx, d)
		ms := int(time.Since(start).Milliseconds())
		canceled := ctx.Err() != nil
		ed.post(func() {
			ed.cancelTest = nil
			ed.testMs.Set(ms)
			switch {
			case canceled:
				ed.testState.Set(testCanceled)
				ed.testMessage.Set(bridge.Tr("connection.form.testCanceled"))
			case err != nil:
				ed.testState.Set(testFailed)
				ed.testMessage.Set(err.Error())
			default:
				ed.testState.Set(testOK)
				ed.testMessage.Set(bridge.Tr("connection.form.testSuccess"))
			}
		})
	}()
}

func (ed *connectionEditor) cancelRunningTest() {
	if ed.cancelTest != nil {
		ed.cancelTest()
	}
}

// save validates the draft and stores it, closing the window on success.
func (ed *connectionEditor) save() {
	if ed.saving.Peek() {
		return
	}
	if strings.TrimSpace(ed.name.Peek()) == "" {
		ed.nameError.Set(bridge.Tr("connection.form.nameRequired"))
		return
	}
	ed.nameError.Set("")
	if ed.driverName == "" {
		ed.toast(bridge.Tr("connection.form.driverRequired"))
		return
	}
	// Numeric fields say below themselves what is wrong; saving waits for
	// them to be whole numbers.
	for _, f := range ed.fields {
		if f.def.Type == "number" && ed.numberError(f) != "" {
			return
		}
	}
	ed.saving.Set(true)
	d := ed.draft()
	go func() {
		saved, err := ed.app.deps.Connections.SaveConnection(context.Background(), d)
		ed.post(func() {
			ed.saving.Set(false)
			if err != nil {
				ed.toast(err.Error())
				return
			}
			ed.app.onConnectionSaved(saved)
			ed.close()
		})
	}()
}

func (ed *connectionEditor) close() {
	if ed.win != nil {
		ed.win.Close()
	}
}

func (ed *connectionEditor) focus() {
	if ed.win != nil {
		ed.win.Show()
		ed.win.Focus()
	}
}

func (ed *connectionEditor) matches(driver, id string) bool {
	if id != "" {
		return ed.targetID == id
	}
	return ed.targetID == "" && ed.targetDriver == driver
}

// open creates the native child window. Called on the main thread.
func (ed *connectionEditor) open() {
	title := bridge.Tr("window.newConnection")
	if ed.profile != nil {
		title = bridge.Tr("window.editConnection")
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
		Content:         ui.View(ed.view),
	})
	ed.win.OnClosed(func() { ed.app.editorClosed(ed) })
}

func (ed *connectionEditor) view() {
	c := ui.Current()
	ed.ctx = c
	c.Root().Style(s.Background(colorContent))

	bar := c.TitleBar()
	ui.Box().Style(editorRoot).Children(func() {
		ed.driverRail(bar)
		ui.Column().Style(editorMain).Children(func() {
			// The band the window controls take is the drag handle.
			ui.Box().Style(s.Dynamic(func() s.Attr {
				return s.Of(s.Height(bar.Get().Bottom), s.NoShrink(true))
			})).DragWindow()
			ui.Column().Style(editorHeader).Children(func() { ed.headerForm() })
			ui.Divider().Style(s.Background(colorSeparator))
			ui.Column().Style(editorBody).Children(func() {
				ui.DynamicOn(func() string { return ed.driver.Get() }, func(string) { ed.fieldsArea() })
			})
			ed.actionBar()
		})
	})
	// Editing any value makes an earlier test result stale.
	ui.WatchFunc(func() string {
		var b strings.Builder
		b.WriteString(ed.driver.Get())
		b.WriteByte(0)
		b.WriteString(ed.name.Get())
		b.WriteString(ed.group.Get())
		b.WriteString(ed.envLabel.Get())
		for _, f := range ed.fields {
			if f.text != nil {
				b.WriteString(f.text.Get())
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
		if ed.testState.Peek() == testOK || ed.testState.Peek() == testFailed {
			ed.testState.Set(testIdle)
			ed.testMessage.Set("")
			ed.testMs.Set(0)
		}
	}, func(a, b string) bool { return a == b })
	ui.Shortcut(ui.Cmd, ui.KeyS, ed.save)
	ui.Shortcut(0, ui.KeyEscape, ed.close)
	// Return runs the dialog's default action, as in a macOS sheet.
	ui.Shortcut(0, ui.KeyEnter, ed.save)
}

func (ed *connectionEditor) driverRail(bar ui.Reader[ui.TitleBar]) {
	ui.Column().Style(editorRail).Children(func() {
		// Room for the window controls, which float over the rail.
		ui.Box().Style(s.Dynamic(func() s.Attr {
			return s.Of(s.Height(bar.Get().Bottom+8), s.NoShrink(true))
		})).DragWindow()
		ui.Text(bridge.Tr("connection.form.driverType")).Style(railLabel)
		if len(ed.drivers) == 0 {
			ui.Text(bridge.Tr("connection.form.noDrivers")).Style(editorHint)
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
		ui.Column().Style(gap(2)).Role(ui.RoleRadioGroup).
			Label(bridge.Tr("connection.form.driverType")).Children(func() {
			for _, d := range sorted {
				name := d.Name
				locked := ed.profile != nil && name != ed.targetDriver
				// The choice is a persistent one (a picker, not a source list):
				// it keeps the accent-soft chip look while the form has the focus.
				chosen := func() bool { return ed.driver.Get() == name }
				item := ui.Row().Style(railItem,
					s.When(chosen, s.Background(colorAccentSoft)),
					s.When(func() bool { return !chosen() }, s.Hover(s.Background(colorHoverFill))),
					s.When(func() bool { return locked }, s.Opacity(0.35)),
				).Focusable().Role(ui.RoleRadio).Label(name).Children(func() {
					ui.Icon(icons.database).Style(s.Width(14), s.Height(14), s.TextColor(func() s.Color {
						if chosen() {
							return colorAccent
						}
						return colorTextSecondary
					}))
					ui.Text(name).Style(railName, s.TextColor(func() s.Color {
						if chosen() {
							return colorTextPrimary
						}
						return colorTextSecondary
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

func (ed *connectionEditor) headerForm() {
	groupNames := []string{bridge.Tr("connection.form.ungrouped")}
	for _, g := range ed.groups {
		groupNames = append(groupNames, g.Name)
	}
	ui.Form(func() {
		ui.Field(bridge.Tr("connection.form.name")+" *", func() {
			ui.TextInput(ed.name).Placeholder("My Database").Focus()
		}).Error(ed.nameError)
		ui.Field(bridge.Tr("connection.form.group"), func() {
			ui.Select(ed.group, groupNames)
		})
		ui.Field(bridge.Tr("connection.form.environment"), func() {
			ui.Select(ed.envLabel, ed.envLabels)
		})
	})
}

func (ed *connectionEditor) fieldsArea() {
	if len(ed.groupKeys) == 0 {
		ui.Column().Style(s.Grow(1), pad(20)).Children(func() {
			ui.Text(bridge.Tr("connection.form.noDrivers")).Style(editorHint)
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
			Label(bridge.Tr("connection.form.sections"))
	}
	panels := make([]func(), len(ed.groupKeys))
	for i, key := range ed.groupKeys {
		i, key := i, key
		panels[i] = func() { ed.fieldsPane(key) }
	}
	ui.TabPanels(ed.groupIdx, panels...).Style(s.Grow(1), s.MinHeight(0))
}

func (ed *connectionEditor) fieldsPane(groupKey string) {
	ui.ScrollView().Style(editorPane, s.Grow(1)).Children(func() {
		ui.Form(func() {
			for _, f := range ed.fields {
				key := f.def.Group
				if key == "" {
					key = "general"
				}
				if key != groupKey {
					continue
				}
				ed.fieldRow(f)
			}
		})
	})
}

func (ed *connectionEditor) fieldRow(f *editorField) {
	label := fieldLabel(f.def)
	if f.def.Required {
		label += " *"
	}
	field := ui.Field(label, func() {
		switch f.def.Type {
		case "select":
			ui.Select(f.text, f.def.Options)
		case "bool":
			ui.Checkbox(f.flag, "")
		case "password":
			ed.secretField(f)
		default:
			ui.TextInput(f.text)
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
func (ed *connectionEditor) secretField(f *editorField) {
	ui.Column().Style(gap(4), s.Width(s.Fill)).Children(func() {
		ui.TextInput(f.text).Password(true)
		if ed.profile == nil {
			if help := fieldHelp(f.def); help != "" {
				ui.Text(help).Style(editorHint)
			}
			return
		}
		ui.Row().Style(gap(4), s.Align(s.Center)).Children(func() {
			ui.Text(func() string {
				if f.cleared.Get() {
					return bridge.Tr("connection.form.passwordWillClear")
				}
				return bridge.Tr("connection.form.passwordKeepHint")
			}).Style(editorHint)
			ui.Button(func() string {
				if f.cleared.Get() {
					return bridge.Tr("connection.form.passwordClearUndo")
				}
				return bridge.Tr("connection.form.passwordClear")
			}).Style(linkButton).OnClick(func() {
				f.cleared.Set(!f.cleared.Peek())
				if f.cleared.Peek() {
					f.text.Set("")
				}
			})
		})
	})
}

func (ed *connectionEditor) actionBar() {
	ui.Column().Style(editorAction).Children(func() {
		ui.Show(func() bool { return ed.testState.Get() != testIdle }, func() {
			ed.testStatusRow()
		}, func() {})
		ui.Row().Style(actionButtons).Children(func() {
			// Testing is secondary: it stays at the leading edge, away from
			// the dialog's own Cancel and Save.
			ui.Show(func() bool { return ed.testState.Get() == testRunning }, func() {
				ui.Button(bridge.Tr("connection.form.cancelTest")).OnClick(ed.cancelRunningTest)
			}, func() {
				ui.Button(bridge.Tr("connection.form.testConn")).Disabled(func() bool {
					return ed.saving.Get()
				}).OnClick(ed.test)
			})
			ui.Box().Style(s.Grow(1))
			ui.Button(bridge.Tr("common.cancel")).OnClick(ed.close)
			ui.PrimaryButton(func() string {
				if ed.saving.Get() {
					return bridge.Tr("common.save") + "…"
				}
				return bridge.Tr("common.save")
			}).Disabled(func() bool { return ed.saving.Get() }).OnClick(ed.save)
		})
	})
}

func (ed *connectionEditor) testStatusRow() {
	ui.Row().Style(editorStatus).Children(func() {
		ui.Show(func() bool { return ed.testState.Get() == testRunning }, func() {
			ui.Spinner().Label(bridge.Tr("connection.form.testing")).Style(s.Width(12), s.Height(12))
		}, func() {
			ui.Box().Style(statusDot, s.Background(func() s.Color {
				switch ed.testState.Get() {
				case testOK:
					return colorSuccess
				case testFailed:
					return colorDanger
				default:
					return colorTextTertiary
				}
			}))
		})
		// A failed test's message is copied into a search or a ticket: it
		// can be selected and copied like any text.
		ui.Text(func() string { return ed.testMessage.Get() }).
			Style(fs(12), s.TextColor(colorTextPrimary), s.NoWrap(true)).
			Tooltip(func() string { return ed.testMessage.Get() }).
			Selectable()
		ui.Show(func() bool {
			return ed.testState.Get() == testOK && ed.testMs.Get() > 0
		}, func() {
			ui.Text(func() string { return fmt.Sprintf("%d ms", ed.testMs.Get()) }).
				Style(fs(11), s.Font("monospace"), s.TextColor(colorTextSecondary))
		}, func() {})
		ui.Box().Style(s.Grow(1))
		ui.Show(func() bool { return ed.testState.Get() != testRunning }, func() {
			ui.Box().Style(iconButton).Role(ui.RoleButton).Focusable().Label(bridge.Tr("common.close")).
				OnClick(func() {
					ed.testState.Set(testIdle)
					ed.testMessage.Set("")
				}).Children(func() { ui.Icon(icons.close).Style(s.Width(12), s.Height(12)) })
		}, func() {})
	})
}

// --- labels -----------------------------------------------------------------

func envLabel(key string) string {
	if key == "" {
		key = "unmarked"
	}
	return trOr("connection.form.environments."+key, key)
}

func groupLabel(key string) string {
	return trOr("connection.form.groups."+key, key)
}

func fieldLabel(def dbdriver.ConnParamField) string {
	return trOr("connection.form.field."+underscoreKey(def.Key), def.Label)
}

func fieldHelp(def dbdriver.ConnParamField) string {
	if def.Help == "" {
		return ""
	}
	return trOr("connection.form.help."+underscoreKey(def.Key), def.Help)
}

func underscoreKey(key string) string { return strings.ReplaceAll(key, ".", "_") }

// trOr translates key, falling back to fallback when the catalog has no entry
// (driver-provided English labels stay usable for future drivers).
func trOr(key, fallback string) string {
	if v := bridge.Tr(key); v != key {
		return v
	}
	return fallback
}
