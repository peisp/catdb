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
	"catdb/internal/nativeapp/agent"
	"catdb/internal/nativeapp/core"
	"catdb/internal/nativeapp/query"
	wtab "catdb/internal/nativeapp/tab"
	dbtables "catdb/internal/nativeapp/tables"
	objtree "catdb/internal/nativeapp/tree"
	"catdb/internal/nativeapp/widgets"
	"catdb/internal/services"
	"catdb/internal/storage"
	"catdb/locales"
)

const (
	// macTrafficLightSize is the height of a macOS traffic-light button in
	// DIPs, and macTrafficLightInset is where TitleBarHiddenInset starts the
	// close button.
	macTrafficLightSize  = 14
	macTrafficLightInset = 19
)

// trafficLightPosition centers the macOS traffic lights on the toolbar. The
// hidden inset title bar then takes the toolbar's height, so the controls and
// the toolbar's buttons share a center line.
func trafficLightPosition(mac bool) *mygo.Point {
	if !mac {
		return nil
	}
	return &mygo.Point{X: macTrafficLightInset, Y: (core.ToolbarHeight - macTrafficLightSize) / 2}
}

// Start loads the saved connections and opens the window. It runs on the
// framework's main thread.
func Start(a *core.App) {
	// The appearance before the first window: MyGo paints it, and every
	// window after follows it.
	widgets.ApplyTheme(a, string(mygo.Theme.Source()))
	loadDrivers(a)
	subscribeConnectionEvents(a)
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
	windows := runtime.GOOS == "windows"
	// The translucent sidebar material is macOS-only: Windows draws the
	// sidebar's own surface instead.
	vibrancy := mygo.VibrancyNone
	if runtime.GOOS == "darwin" {
		vibrancy = mygo.VibrancySidebar
	}

	w := mygo.NewWindow(mygo.WindowOptions{
		Title:     "catdb",
		Width:     core.WindowWidth,
		Height:    core.WindowHeight,
		MinWidth:  core.MinWidth,
		MinHeight: core.MinHeight,
		// Puts the window back where the user left it.
		StateKey: "main",
		// Draws the view under the system's window controls; the toolbar is
		// the merged title bar.
		TitleBarStyle:        mygo.TitleBarHiddenInset,
		TitleBarHeight:       core.ToolbarHeight,
		TrafficLightPosition: trafficLightPosition(runtime.GOOS == "darwin"),
		// The sidebar shows the desktop material through it on macOS.
		Vibrancy: vibrancy,
		// Windows fits the saved window to its display before showing it.
		Hidden: windows,
		// The menu hides behind Alt on Windows/Linux: the shell has its own
		// toolbar, as on macOS.
		AutoHideMenuBar: runtime.GOOS != "darwin",
		Content:         ui.View(func() { view(a) }),
	})
	a.Win = w
	if windows {
		// A saved Windows window keeps its pixel size even when a smaller or
		// scaled display no longer fits it; fit it once the first frame is
		// ready, then show it there.
		w.OnReadyToShow(func() {
			fitWindowToWorkArea(w)
			w.Show()
		})
	}

	bridge.SetMainWindow(w)
	bridge.SetThemeApplier(func(pref string) { widgets.ApplyTheme(a, pref) })
	bridge.SetMenuRebuilder(func() { buildMenu(a) })
	buildMenu(a)

	w.OnClose(func(e *mygo.CloseEvent) { onClose(a, e) })
	w.OnShow(func() { core.Post(a, func() { restoreWorkspaceOnce(a) }) })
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

// toastSuccess confirms an action that has no visible result of its own,
// as connecting does.
func toastSuccess(a *core.App, message string) {
	if c := a.Ctx; c != nil {
		c.AddToast(ui.Toast{Title: message, Type: "success", Timeout: 3 * time.Second})
	}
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
		core.Post(a, func() {
			a.M.Loading.Set(false)
			if err != nil {
				a.M.LoadErr.Set(err.Error())
				return
			}
			a.M.LoadErr.Set("")
			a.M.Set(conns, groups, live)
			if conn, ok := a.M.Selected(); ok {
				if a.M.Live.Has(conn.ID) {
					objtree.EnsureTree(a, conn.ID)
				} else {
					objtree.ClearTree(a)
				}
			} else {
				a.M.Sel.Set("")
				a.M.Server.Set(nil)
				a.M.ConnErr.Set("")
				objtree.ClearTree(a)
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
		agent.CloseAgent(a)
	}
	a.M.Sel.Set(id)
	a.M.ConnErr.Set("")
	a.M.Server.Set(nil)
	if a.M.Live.PeekHas(id) {
		loadServerInfo(a, id)
		objtree.EnsureTree(a, id)
	} else {
		objtree.ClearTree(a)
	}
	query.RestoreActiveTab(a, id)
	dbtables.EnsureOverviewTab(a, id)
}

// subscribeConnectionEvents keeps the sidebar's live markers and the object
// tree in step with the session manager. Query tabs, metadata, the agent and
// the data tools open connections lazily, so the sidebar's own Connect action
// is not the only way a connection becomes live.
func subscribeConnectionEvents(a *core.App) {
	if a.Deps.Connections == nil {
		return
	}
	bridge.Subscribe("connection:live-changed", func(any) { syncLiveConnections(a) })
}

// syncLiveConnections reconciles the sidebar with the manager's live set and
// brings the selected connection's server info and tree up to date.
func syncLiveConnections(a *core.App) {
	if a.Deps.Connections == nil {
		return
	}
	before := map[string]bool{}
	for _, id := range a.M.Live.PeekKeys() {
		before[id] = true
	}
	live := a.Deps.Connections.ConnectedIDs(context.Background())
	a.M.Live.Replace(live...)
	for _, id := range live {
		if !before[id] {
			query.LoadTabMetadata(a, id)
		}
	}
	conn, ok := a.M.Selected()
	if !ok {
		return
	}
	if a.M.Live.PeekHas(conn.ID) {
		a.M.ConnErr.Set("")
		objtree.EnsureTree(a, conn.ID)
		if a.M.Server.Peek() == nil && !(a.M.Connecting.Peek() && a.M.ConnectingID.Peek() == conn.ID) {
			loadServerInfo(a, conn.ID)
		}
		return
	}
	a.M.Server.Set(nil)
	objtree.ClearTree(a)
}

// connectSelected opens the selected connection.
func connectSelected(a *core.App) {
	conn, ok := a.M.Selected()
	if !ok || a.M.Live.PeekHas(conn.ID) {
		return
	}
	connectThen(a, conn.ID, nil)
}

// connectThen opens connID and calls done when the attempt finishes. A
// request arriving while another connection is opening waits its turn, and
// one for the connection already opening joins its waiters.
func connectThen(a *core.App, connID string, done func(bool)) {
	if a.M.Live.PeekHas(connID) {
		if done != nil {
			done(true)
		}
		return
	}
	if done != nil {
		if a.ConnectWaiters == nil {
			a.ConnectWaiters = map[string][]func(bool){}
		}
		a.ConnectWaiters[connID] = append(a.ConnectWaiters[connID], done)
	}
	if a.M.Connecting.Peek() {
		if a.M.ConnectingID.Peek() != connID && !slices.Contains(a.ConnectQueue, connID) {
			a.ConnectQueue = append(a.ConnectQueue, connID)
		}
		return
	}
	startConnect(a, connID)
}

func startConnect(a *core.App, connID string) {
	if a.Deps.Connections == nil {
		finishConnectWaiters(a, connID, false)
		nextConnect(a)
		return
	}
	if a.M.Live.PeekHas(connID) {
		finishConnectWaiters(a, connID, true)
		nextConnect(a)
		return
	}
	if _, ok := a.M.Lookup(connID); !ok {
		finishConnectWaiters(a, connID, false)
		nextConnect(a)
		return
	}
	a.M.Connecting.Set(true)
	a.M.ConnectingID.Set(connID)
	a.M.ConnErr.Set("")
	go func() {
		err := a.Deps.Connections.Connect(context.Background(), connID)
		var info dbdriver.ServerInfo
		if err == nil {
			info, _ = a.Deps.Connections.GetServerInfo(context.Background(), connID)
		}
		core.Post(a, func() {
			a.M.Connecting.Set(false)
			a.M.ConnectingID.Set("")
			if err != nil {
				if a.M.Sel.Peek() == connID {
					a.M.ConnErr.Set(err.Error())
				}
				core.ToastError(a, locales.DetailFailed(err.Error()))
				finishConnectWaiters(a, connID, false)
				nextConnect(a)
				return
			}
			wasLive := a.M.Live.PeekHas(connID)
			a.M.Live.Add(connID)
			if !wasLive {
				query.LoadTabMetadata(a, connID)
			}
			if a.M.Sel.Peek() == connID {
				objtree.EnsureTree(a, connID)
				if info.Version != "" || info.User != "" {
					a.M.Server.Set(&info)
				}
			}
			toastSuccess(a, locales.DetailConnected())
			finishConnectWaiters(a, connID, true)
			nextConnect(a)
		})
	}()
}

func finishConnectWaiters(a *core.App, connID string, ok bool) {
	waiters := a.ConnectWaiters[connID]
	delete(a.ConnectWaiters, connID)
	for _, fn := range waiters {
		if fn != nil {
			fn(ok)
		}
	}
}

func nextConnect(a *core.App) {
	if a.M.Connecting.Peek() {
		return
	}
	for len(a.ConnectQueue) > 0 {
		id := a.ConnectQueue[0]
		a.ConnectQueue = a.ConnectQueue[1:]
		if a.M.Live.PeekHas(id) {
			finishConnectWaiters(a, id, true)
			continue
		}
		if _, ok := a.M.Lookup(id); !ok {
			finishConnectWaiters(a, id, false)
			continue
		}
		startConnect(a, id)
		return
	}
}

// disconnectSelected closes the selected connection's physical connection.
func disconnectSelected(a *core.App) {
	conn, ok := a.M.Selected()
	if !ok || a.M.Connecting.Peek() || !a.M.Live.PeekHas(conn.ID) {
		return
	}
	a.M.Connecting.Set(true)
	a.M.ConnectingID.Set(conn.ID)
	a.M.ConnErr.Set("")
	go func() {
		err := a.Deps.Connections.Disconnect(context.Background(), conn.ID)
		core.Post(a, func() {
			a.M.Connecting.Set(false)
			a.M.ConnectingID.Set("")
			if err != nil {
				a.M.ConnErr.Set(err.Error())
				core.ToastError(a, locales.DetailFailed(err.Error()))
				return
			}
			a.M.Live.Delete(conn.ID)
			a.M.Server.Set(nil)
			objtree.ClearTree(a)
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
		core.Post(a, func() {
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
		core.ToastError(a, err.Error())
	}
}

// toggleSidebar shows or hides the sidebar.
func toggleSidebar(a *core.App) {
	a.Collapsed.Set(!a.Collapsed.Peek())
}

// onClose snapshots open query tabs, including unsaved SQL and its dirty
// state, so the next launch restores them; it asks before closing only when
// edits the workspace does not keep (table tabs) would be lost.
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
	core.Toast(a, locales.CommonSaved())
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
	core.Post(a, func() {
		for _, e := range out.Errors {
			name := e.Name
			if name == "" {
				name = e.Slug
			}
			core.ToastError(a, locales.LaunchFailed(name, e.Detail))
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
			query.NewQueryForSelected(a)
		}
	}
	for _, path := range out.Files {
		query.OpenLaunchFile(a, path)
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
	app := &core.App{
		Deps:           deps,
		M:              core.NewModel(),
		Collapsed:      ui.NewSignal(false),
		SidebarWidth:   ui.NewSignal[float32](core.DefaultSidebar),
		ThemePref:      ui.NewSignal(string(mygo.Theme.Source())),
		AgentOpen:      ui.NewSignal(false),
		AgentWidth:     ui.NewSignal[float32](380),
		BulkClose:      ui.NewSignal[*core.BulkCloseRequest](nil),
		UpdateVersion:  ui.NewSignal(""),
		Tree:           objtree.NewTreeState(),
		TreeSplit:      ui.NewSignal[float32](260),
		GroupEdit:      ui.NewSignal[*core.GroupEdit](nil),
		GroupDelete:    ui.NewSignal[*storage.Group](nil),
		ConnDelete:     ui.NewSignal[*storage.ConnectionProfile](nil),
		Tabs:           ui.NewSignalFunc[[]*wtab.WorkspaceTab](nil, func(a, b []*wtab.WorkspaceTab) bool { return slices.Equal(a, b) }),
		ActiveTabID:    ui.NewSignal(""),
		EditorSplit:    ui.NewSignal[float32](300),
		CloseTab:       ui.NewSignal[*wtab.WorkspaceTab](nil),
		SaveSQL:        ui.NewSignal[*wtab.WorkspaceTab](nil),
		ConnectRun:     ui.NewSignal[*core.ConnectRunRequest](nil),
		SavedRename:    ui.NewSignal[*core.TreeNode](nil),
		SavedDelete:    ui.NewSignal[*core.TreeNode](nil),
		ExportReq:      ui.NewSignal[*core.ExportRequest](nil),
		ImportReq:      ui.NewSignal[*wtab.WorkspaceTab](nil),
		TableRename:    ui.NewSignal[*core.TableRenameRequest](nil),
		TableDrop:      ui.NewSignal[*core.TableDropRequest](nil),
		TableTrunc:     ui.NewSignal[*core.TableTruncateRequest](nil),
		DBEditor:       ui.NewSignal[*core.DBEditorRequest](nil),
		LaunchAuth:     ui.NewSignal[*core.LaunchAuthRequest](nil),
		AlterPreview:   ui.NewSignal[*core.AlterPreviewState](nil),
		DataTool:       ui.NewSignal[*core.DataToolRequest](nil),
		CellView:       ui.NewSignal[*core.CellViewReq](nil),
		CellEdit:       ui.NewSignal[*core.CellEditRequest](nil),
		LastTab:        map[string]string{},
		ConnectWaiters: map[string][]func(bool){},
	}
	app.Actions = shellActions{a: app}
	return app
}
