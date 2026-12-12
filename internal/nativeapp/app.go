package nativeapp

import (
	"context"
	"log"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/updater"
	"github.com/egoist/mygo/ui"

	"catdb/bridge"
	"catdb/internal/dbdriver"
	"catdb/internal/nativeapp/core"
	wtab "catdb/internal/nativeapp/tab"
	"catdb/internal/nativeapp/widgets"
	"catdb/internal/services"
	"catdb/internal/storage"
	"catdb/locales"
)

const (
	windowWidth  = 1200
	windowHeight = 760
	minWidth     = 600
	minHeight    = 500

	toolbarHeight  = 55
	tabStripHeight = 36
	// workspaceTabHeight is taller than the connection editor's tabs, so
	// that the strip's scroll bar, along its bottom edge, clears the tabs'
	// two lines of text.
	workspaceTabHeight = 42
	statusHeight       = 24
	defaultSidebar     = 210
	sidebarMin         = 180
	sidebarMax         = 480
	sidebarStep        = 10
)

// Start loads the saved connections and opens the window. It runs on the
// framework's main thread.
func Start(a *core.App) {
	// The appearance before the first window: MyGo paints it, and every
	// window after follows it.
	widgets.ApplyTheme(a, string(mygo.Theme.Source()))
	loadDrivers(a)
	a.UpdatesReady = true
	watchUpdates(a)

	conns, groups, live, err := fetch(a, context.Background())
	if err != nil {
		a.M.LoadErr.Set(err.Error())
	} else {
		a.M.Set(conns, groups, live)
	}

	openMainWindow(a)
	subscribeLaunchAuth(a)
}

// openMainWindow creates the shell window and installs its callbacks. It is
// called again when a language change rebuilds the window in place.
func openMainWindow(a *core.App) *mygo.Window {
	// The translucent sidebar material is macOS-only: Windows draws the
	// sidebar's own surface instead.
	vibrancy := mygo.VibrancyNone
	if runtime.GOOS == "darwin" {
		vibrancy = mygo.VibrancySidebar
	}

	w := mygo.NewWindow(mygo.WindowOptions{
		Title:     "catdb",
		Width:     windowWidth,
		Height:    windowHeight,
		MinWidth:  minWidth,
		MinHeight: minHeight,
		// Puts the window back where the user left it.
		StateKey: "main",
		// Draws the view under the system's window controls; the toolbar is
		// the merged title bar.
		TitleBarStyle:  mygo.TitleBarHiddenInset,
		TitleBarHeight: toolbarHeight,
		// The sidebar shows the desktop material through it on macOS.
		Vibrancy: vibrancy,
		// The menu hides behind Alt on Windows/Linux: the shell has its own
		// toolbar, as on macOS.
		AutoHideMenuBar: runtime.GOOS != "darwin",
		Content:         ui.View(func() { view(a) }),
	})
	a.Win = w

	bridge.SetMainWindow(w)
	bridge.SetThemeApplier(func(pref string) { widgets.ApplyTheme(a, pref) })
	bridge.SetMenuRebuilder(func() { buildMenu(a) })
	buildMenu(a)

	w.OnClose(func(e *mygo.CloseEvent) { onClose(a, e) })
	w.OnShow(func() { post(a, func() { restoreWorkspaceOnce(a) }) })
	// A window replaced by a language rebuild closes after the new one is
	// installed: only the current window ends the app.
	w.OnClosed(func() {
		if a.Win == w {
			bridge.ClearMainWindow()
			mygo.App.Quit()
		}
	})
	return w
}

// fetch reads one consistent snapshot off the UI thread.
func fetch(a *core.App, ctx context.Context) ([]storage.ConnectionProfile, []storage.Group, []string, error) {
	conns, err := a.Deps.Connections.ListConnections(ctx)
	if err != nil {
		return nil, nil, nil, err
	}
	groups, err := a.Deps.Connections.ListGroups(ctx)
	if err != nil {
		return nil, nil, nil, err
	}
	return conns, groups, a.Deps.Connections.ConnectedIDs(ctx), nil
}

// post runs fn on the UI thread when the window is up.
func post(a *core.App, fn func()) {
	if c := a.Ctx; c != nil {
		c.Post(fn)
	}
}

func toast(a *core.App, message string) {
	if c := a.Ctx; c != nil {
		c.Toast(message)
	}
}

// toastError shows a failure long enough to read, in the theme's danger
// color.
func toastError(a *core.App, message string) {
	if c := a.Ctx; c != nil {
		c.AddToast(ui.Toast{Title: message, Type: "error", Timeout: 6 * time.Second})
	}
}

// toastSuccess confirms an action that has no visible result of its own,
// as connecting does.
func toastSuccess(a *core.App, message string) {
	if c := a.Ctx; c != nil {
		c.AddToast(ui.Toast{Title: message, Type: "success", Timeout: 3 * time.Second})
	}
}

// pending says that a not-yet-ported feature was used.
func pending(a *core.App) {
	toast(a, locales.MigrationPending())
}

// refresh reloads the connection list, e.g. after the connection editor saves.
func refresh(a *core.App) {
	if a.M.Loading.Peek() {
		return
	}
	a.M.Loading.Set(true)
	a.M.LoadErr.Set("")
	go func() {
		conns, groups, live, err := fetch(a, context.Background())
		post(a, func() {
			a.M.Loading.Set(false)
			if err != nil {
				a.M.LoadErr.Set(err.Error())
				return
			}
			a.M.LoadErr.Set("")
			a.M.Set(conns, groups, live)
			if conn, ok := a.M.Selected(); ok {
				if a.M.Live.Has(conn.ID) {
					ensureTree(a, conn.ID)
				} else {
					clearTree(a)
				}
			} else {
				a.M.Sel.Set("")
				a.M.Server.Set(nil)
				a.M.ConnErr.Set("")
				clearTree(a)
				a.ActiveTabID.Set("")
			}
			if l := a.PendingLaunch; l != nil {
				a.PendingLaunch = nil
				applyLaunch(a, *l)
			}
		})
	}()
}

// selectConn makes a connection the active one without connecting it.
func selectConn(a *core.App, id string) {
	if a.AgentOpen.Peek() && a.Agent != nil && a.Agent.ConnID() != id {
		closeAgent(a)
	}
	a.M.Sel.Set(id)
	a.M.ConnErr.Set("")
	a.M.Server.Set(nil)
	if a.M.Live.PeekHas(id) {
		loadServerInfo(a, id)
		ensureTree(a, id)
	} else {
		clearTree(a)
	}
	restoreActiveTab(a, id)
}

// connectSelected opens the selected connection.
func connectSelected(a *core.App) {
	conn, ok := a.M.Selected()
	if !ok || a.M.Connecting.Peek() || a.M.Live.PeekHas(conn.ID) {
		return
	}
	a.M.Connecting.Set(true)
	a.M.ConnErr.Set("")
	go func() {
		err := a.Deps.Connections.Connect(context.Background(), conn.ID)
		var info dbdriver.ServerInfo
		if err == nil {
			info, _ = a.Deps.Connections.GetServerInfo(context.Background(), conn.ID)
		}
		post(a, func() {
			a.M.Connecting.Set(false)
			if err != nil {
				a.M.ConnErr.Set(err.Error())
				toastError(a, locales.DetailFailed(err.Error()))
				return
			}
			a.M.Live.Add(conn.ID)
			ensureTree(a, conn.ID)
			if info.Version != "" || info.User != "" {
				a.M.Server.Set(&info)
			}
			toastSuccess(a, locales.DetailConnected())
		})
	}()
}

// disconnectSelected closes the selected connection's physical connection.
func disconnectSelected(a *core.App) {
	conn, ok := a.M.Selected()
	if !ok || a.M.Connecting.Peek() || !a.M.Live.PeekHas(conn.ID) {
		return
	}
	a.M.Connecting.Set(true)
	a.M.ConnErr.Set("")
	go func() {
		err := a.Deps.Connections.Disconnect(context.Background(), conn.ID)
		post(a, func() {
			a.M.Connecting.Set(false)
			if err != nil {
				a.M.ConnErr.Set(err.Error())
				toastError(a, locales.DetailFailed(err.Error()))
				return
			}
			a.M.Live.Delete(conn.ID)
			a.M.Server.Set(nil)
			clearTree(a)
			toastSuccess(a, locales.DetailDisconnected())
		})
	}()
}

// loadServerInfo reads the version and user of a live connection.
func loadServerInfo(a *core.App, id string) {
	go func() {
		info, err := a.Deps.Connections.GetServerInfo(context.Background(), id)
		if err != nil {
			return
		}
		post(a, func() {
			if a.M.Sel.Peek() != id {
				return
			}
			a.M.Server.Set(&info)
		})
	}()
}

// cycleTheme steps light → dark → system and persists the choice.
func cycleTheme(a *core.App) {
	if a.Deps.Settings == nil {
		return
	}
	next := map[string]string{
		bridge.ThemeLight:  bridge.ThemeDark,
		bridge.ThemeDark:   bridge.ThemeSystem,
		bridge.ThemeSystem: bridge.ThemeLight,
	}[a.ThemePref.Peek()]
	if err := a.Deps.Settings.SetTheme(context.Background(), next); err != nil {
		log.Printf("nativeapp: set theme: %v", err)
		toastError(a, err.Error())
	}
}

// toggleSidebar shows or hides the sidebar.
func toggleSidebar(a *core.App) {
	a.Collapsed.Set(!a.Collapsed.Peek())
}

// onClose asks before discarding unsaved SQL tabs. The tab count is zero
// until the query workspace lands, so this is a no-op today.
func onClose(a *core.App, e *mygo.CloseEvent) {
	// Snapshot the open query tabs before the close guard so quitting loses
	// nothing that was on screen.
	saveWorkspace(a)
	if bridge.DirtyTabs() == 0 || bridge.ConsumeCloseOverride() {
		return
	}
	e.PreventDefault()
	go func() {
		if !bridge.Question(locales.AppShellCloseGuardTitle(), locales.AppShellCloseGuardMessage(strconv.Itoa(bridge.DirtyTabs()))) {
			return
		}
		bridge.AllowNextClose()
		if w := a.Win; w != nil {
			w.Close()
		}
	}()
}

// loadDrivers snapshots the registry so the editor's rail and the object tree
// can read capabilities without calling into services on every frame.
func loadDrivers(a *core.App) {
	a.DriverList = a.Deps.Connections.ListDrivers(context.Background())
	a.Drivers = make(map[string]services.DriverInfo, len(a.DriverList))
	for _, d := range a.DriverList {
		a.Drivers[d.Name] = d
	}
}

// openConnectionEditor opens (or re-focuses) the connection editor window.
func openConnectionEditor(a *core.App, driver, id string) {
	if a.Editor != nil {
		if a.Editor.Matches(driver, id) {
			a.Editor.Focus()
			return
		}
		a.Editor.Close()
		a.Editor = nil
	}
	var profile *storage.ConnectionProfile
	if id != "" {
		p, err := a.Deps.Connections.GetConnection(context.Background(), id)
		if err != nil {
			toastError(a, err.Error())
			return
		}
		profile = &p
	}
	ed := newConnectionEditor(a, driver, profile)
	a.Editor = ed
	ed.open()
}

// editorClosed forgets a closed editor window.
func editorClosed(a *core.App, ed *connectionEditor) {
	if a.Editor == ed {
		a.Editor = nil
	}
}

// onConnectionSaved reflects a saved profile in the shell at once, then
// refreshes in the background for the canonical order.
func onConnectionSaved(a *core.App, saved storage.ConnectionProfile) {
	conns := append([]storage.ConnectionProfile(nil), a.M.Conns.Peek()...)
	replaced := false
	for i := range conns {
		if conns[i].ID == saved.ID {
			conns[i] = saved
			replaced = true
			break
		}
	}
	if !replaced {
		conns = append(conns, saved)
	}
	sort.SliceStable(conns, func(i, j int) bool { return conns[i].Name < conns[j].Name })
	a.M.Conns.Set(conns)
	selectConn(a, saved.ID)
	toast(a, locales.CommonSaved())
	refresh(a)
}

// HandleLaunch applies a processed `-con` / second-instance request: refresh
// the sidebar, choose the last connection, and open the requested consoles.
func HandleLaunch(a *core.App, out services.LaunchOutcome) {
	if a == nil || len(out.ConnectionIDs)+len(out.ConsoleIDs)+len(out.Files)+len(out.Errors) == 0 {
		return
	}
	if a.Ctx == nil {
		// The window is still being created; Start's first refresh applies it.
		a.PendingLaunch = &out
		return
	}
	post(a, func() {
		for _, e := range out.Errors {
			name := e.Name
			if name == "" {
				name = e.Slug
			}
			toastError(a, locales.LaunchFailed(name, e.Detail))
		}
		a.PendingLaunch = &out
		refresh(a)
	})
}

func applyLaunch(a *core.App, out services.LaunchOutcome) {
	if len(out.ConnectionIDs) > 0 {
		selectConn(a, out.ConnectionIDs[len(out.ConnectionIDs)-1])
	}
	for _, id := range out.ConsoleIDs {
		if _, ok := a.M.Lookup(id); ok {
			selectConn(a, id)
			newQueryForSelected(a)
		}
	}
	for _, path := range out.Files {
		openLaunchFile(a, path)
	}
	bridge.FocusMainWindow()
}

// watchUpdates mirrors the updater's available version into a signal for the
// status bar, and follows later checks.
func watchUpdates(a *core.App) {
	a.UpdateVersion.Set(updater.AvailableVersion())
	updater.OnChange(func() { a.UpdateVersion.Set(updater.AvailableVersion()) })
}

// checkUpdates opens the updater's window, as the status bar's version does.
func checkUpdates(a *core.App) {
	if a.UpdatesReady {
		updater.CheckForUpdates()
	}
}

// Deps are the services the main window talks to.
type Deps = core.Deps

// New makes the app state. Start is called once the framework is ready.
func New(deps Deps) *core.App {
	return &core.App{
		Deps:          deps,
		M:             core.NewModel(),
		Collapsed:     ui.NewSignal(false),
		SidebarWidth:  ui.NewSignal[float32](defaultSidebar),
		ThemePref:     ui.NewSignal(string(mygo.Theme.Source())),
		AgentOpen:     ui.NewSignal(false),
		AgentWidth:    ui.NewSignal[float32](380),
		BulkClose:     ui.NewSignal[*core.BulkCloseRequest](nil),
		UpdateVersion: ui.NewSignal(""),
		Tree:          newTreeState(),
		TreeSplit:     ui.NewSignal[float32](260),
		GroupEdit:     ui.NewSignal[*core.GroupEdit](nil),
		GroupDelete:   ui.NewSignal[*storage.Group](nil),
		ConnDelete:    ui.NewSignal[*storage.ConnectionProfile](nil),
		Tabs:          ui.NewSignalFunc[[]*wtab.WorkspaceTab](nil, func(a, b []*wtab.WorkspaceTab) bool { return slices.Equal(a, b) }),
		ActiveTabID:   ui.NewSignal(""),
		EditorSplit:   ui.NewSignal[float32](300),
		CloseTab:      ui.NewSignal[*wtab.WorkspaceTab](nil),
		SaveSQL:       ui.NewSignal[*wtab.WorkspaceTab](nil),
		SavedRename:   ui.NewSignal[*core.TreeNode](nil),
		SavedDelete:   ui.NewSignal[*core.TreeNode](nil),
		AddRow:        ui.NewSignal[*wtab.WorkspaceTab](nil),
		ExportReq:     ui.NewSignal[*core.ExportRequest](nil),
		ImportReq:     ui.NewSignal[*wtab.WorkspaceTab](nil),
		TableRename:   ui.NewSignal[*core.TableRenameRequest](nil),
		TableDrop:     ui.NewSignal[*core.TableDropRequest](nil),
		TableTrunc:    ui.NewSignal[*core.TableTruncateRequest](nil),
		DBEditor:      ui.NewSignal[*core.DBEditorRequest](nil),
		LaunchAuth:    ui.NewSignal[*core.LaunchAuthRequest](nil),
		ColEdit:       ui.NewSignal[*core.ColumnEditRequest](nil),
		IndexEdit:     ui.NewSignal[*core.IndexEditRequest](nil),
		FKEdit:        ui.NewSignal[*core.FKEditRequest](nil),
		AlterPreview:  ui.NewSignal[*core.AlterPreviewState](nil),
		DataTool:      ui.NewSignal[*core.DataToolRequest](nil),
		CellView:      ui.NewSignal[*core.CellViewReq](nil),
		CellEdit:      ui.NewSignal[*core.CellEditRequest](nil),
		LastTab:       map[string]string{},
	}
}
