package nativeapp

import (
	"context"
	"log"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/updater"
	"github.com/egoist/mygo/ui"

	"catdb/bridge"
	"catdb/internal/dbdriver"
	"catdb/internal/services"
	"catdb/internal/storage"
)

// Deps are the services the main window talks to.
type Deps struct {
	Connections   connectionsService
	Metadata      metadataService
	Query         queryService
	Edit          editService
	Transfer      transferService
	Sync          syncService
	Agent         agentService
	AgentSettings agentSettingsService
	Traces        traceService
	LaunchAuth    launchAuthService
	SavedQueries  savedQueryService
	Settings      settingsService
}

// App owns the main window: its state, its view and its native menu.
type App struct {
	deps Deps
	m    *model

	win *mygo.Window
	ctx *ui.Context

	collapsed    *ui.Signal[bool]
	sidebarWidth *ui.Signal[float32]
	themePref    *ui.Signal[string]

	// drivers is the registry snapshot, by name; driverList keeps its order.
	drivers    map[string]services.DriverInfo
	driverList []services.DriverInfo

	// The connection editor window, when open; the settings window too.
	editor        *connectionEditor
	settings      *settingsWindow
	agent         *agentPanel
	agentOpen     *ui.Signal[bool]
	agentWidth    *ui.Signal[float32]
	updateVersion *ui.Signal[string]
	updatesReady  bool
	// The object tree's state for the selected connection.
	tree      *treeState
	treeSplit *ui.Signal[float32]

	// In-window dialogs: group create/rename, group delete, connection delete.
	groupEdit   *ui.Signal[*groupEdit]
	groupDelete *ui.Signal[*storage.Group]
	connDelete  *ui.Signal[*storage.ConnectionProfile]

	// Query tabs, the active one, and the dialogs guarding unsaved SQL.
	tabs        *ui.Signal[[]*workspaceTab]
	activeTabID *ui.Signal[string]
	editorSplit *ui.Signal[float32]
	closeTab    *ui.Signal[*workspaceTab]
	saveSQL     *ui.Signal[*workspaceTab]
	// saveThenClose closes this tab once the save dialog stores it.
	saveThenClose *workspaceTab
	bulkClose     *ui.Signal[*bulkCloseRequest]
	savedRename   *ui.Signal[*treeNode]
	savedDelete   *ui.Signal[*treeNode]
	addRow        *ui.Signal[*workspaceTab]
	exportReq     *ui.Signal[*exportRequest]
	importReq     *ui.Signal[*workspaceTab]
	tableRename   *ui.Signal[*tableRenameRequest]
	tableDrop     *ui.Signal[*tableDropRequest]
	tableTrunc    *ui.Signal[*tableTruncateRequest]
	dbEditor      *ui.Signal[*dbEditorRequest]
	launchAuth    *ui.Signal[*launchAuthRequest]
	launchAuthID  string
	colEdit       *ui.Signal[*columnEditRequest]
	indexEdit     *ui.Signal[*indexEditRequest]
	fkEdit        *ui.Signal[*fkEditRequest]
	alterPreview  *ui.Signal[*alterPreviewState]
	dataTool      *ui.Signal[*dataToolRequest]
	cellView      *ui.Signal[*cellViewReq]
	cellEdit      *ui.Signal[*cellEditRequest]
	tabSeq        int
	lastTab       map[string]string

	pendingLaunch     *services.LaunchOutcome
	workspaceRestored bool
	rebuilding        bool
}

// groupEdit is the group named in the group dialog: ID empty for a new one.
type groupEdit struct {
	ID   string
	Name string
}

const (
	windowWidth  = 1200
	windowHeight = 760
	minWidth     = 600
	minHeight    = 500

	toolbarHeight  = 55
	tabStripHeight = 36
	statusHeight   = 24
	defaultSidebar = 210
)

// New makes the app state. Start is called once the framework is ready.
func New(deps Deps) *App {
	return &App{
		deps:          deps,
		m:             newModel(),
		collapsed:     ui.NewSignal(false),
		sidebarWidth:  ui.NewSignal[float32](defaultSidebar),
		themePref:     ui.NewSignal(bridge.CurrentTheme()),
		agentOpen:     ui.NewSignal(false),
		agentWidth:    ui.NewSignal[float32](380),
		bulkClose:     ui.NewSignal[*bulkCloseRequest](nil),
		updateVersion: ui.NewSignal(""),
		tree:          newTreeState(),
		treeSplit:     ui.NewSignal[float32](260),
		groupEdit:     ui.NewSignal[*groupEdit](nil),
		groupDelete:   ui.NewSignal[*storage.Group](nil),
		connDelete:    ui.NewSignal[*storage.ConnectionProfile](nil),
		tabs:          ui.NewSignalFunc[[]*workspaceTab](nil, func(a, b []*workspaceTab) bool { return slices.Equal(a, b) }),
		activeTabID:   ui.NewSignal(""),
		editorSplit:   ui.NewSignal[float32](300),
		closeTab:      ui.NewSignal[*workspaceTab](nil),
		saveSQL:       ui.NewSignal[*workspaceTab](nil),
		savedRename:   ui.NewSignal[*treeNode](nil),
		savedDelete:   ui.NewSignal[*treeNode](nil),
		addRow:        ui.NewSignal[*workspaceTab](nil),
		exportReq:     ui.NewSignal[*exportRequest](nil),
		importReq:     ui.NewSignal[*workspaceTab](nil),
		tableRename:   ui.NewSignal[*tableRenameRequest](nil),
		tableDrop:     ui.NewSignal[*tableDropRequest](nil),
		tableTrunc:    ui.NewSignal[*tableTruncateRequest](nil),
		dbEditor:      ui.NewSignal[*dbEditorRequest](nil),
		launchAuth:    ui.NewSignal[*launchAuthRequest](nil),
		colEdit:       ui.NewSignal[*columnEditRequest](nil),
		indexEdit:     ui.NewSignal[*indexEditRequest](nil),
		fkEdit:        ui.NewSignal[*fkEditRequest](nil),
		alterPreview:  ui.NewSignal[*alterPreviewState](nil),
		dataTool:      ui.NewSignal[*dataToolRequest](nil),
		cellView:      ui.NewSignal[*cellViewReq](nil),
		cellEdit:      ui.NewSignal[*cellEditRequest](nil),
		lastTab:       map[string]string{},
	}
}

// Start loads the saved connections and opens the window. It runs on the
// framework's main thread.
func (a *App) Start() {
	// The appearance before the first window: MyGo paints it, and every
	// window after follows it.
	a.applyTheme(bridge.CurrentTheme())
	a.loadDrivers()
	a.updatesReady = true
	a.watchUpdates()

	conns, groups, live, err := a.fetch(context.Background())
	if err != nil {
		a.m.loadErr.Set(err.Error())
	} else {
		a.m.set(conns, groups, live)
	}

	a.openMainWindow()
	a.subscribeLaunchAuth()
	a.subscribeLocale()
}

// openMainWindow creates the shell window and installs its callbacks. It is
// called again when a language change rebuilds the window in place.
func (a *App) openMainWindow() *mygo.Window {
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
		Content:         ui.View(a.view),
	})
	a.win = w

	bridge.SetMainWindow(w)
	bridge.SetThemeApplier(a.applyTheme)
	bridge.SetMenuRebuilder(a.buildMenu)
	a.buildMenu()

	w.OnClose(a.onClose)
	w.OnShow(func() { a.post(a.restoreWorkspaceOnce) })
	// A window replaced by a language rebuild closes after the new one is
	// installed: only the current window ends the app.
	w.OnClosed(func() {
		if a.win == w {
			bridge.ClearMainWindow()
			mygo.App.Quit()
		}
	})
	return w
}

// subscribeLocale rebuilds the windows in the new language: native views are
// built once, so their copy cannot follow a locale signal in place.
func (a *App) subscribeLocale() {
	bridge.Subscribe("app:locale-changed", func(any) { a.rebuildForLocale() })
}

// rebuildForLocale recreates the main window, and the settings window when it
// is open, so every label is built in the new locale. Query tabs, signals and
// the agent panel live on the app, not the window, and survive.
func (a *App) rebuildForLocale() {
	if a.win == nil || a.rebuilding {
		return
	}
	a.rebuilding = true
	defer func() { a.rebuilding = false }()

	section := -1
	if a.settings != nil {
		section = a.settings.section.Peek()
		old := a.settings
		a.settings = nil
		old.win.Close()
	}

	old := a.win
	a.openMainWindow()
	if old != nil && old != a.win {
		old.Close()
	}
	if section >= 0 {
		a.openSettingsAt(section)
	}
}

// fetch reads one consistent snapshot off the UI thread.
func (a *App) fetch(ctx context.Context) ([]storage.ConnectionProfile, []storage.Group, []string, error) {
	conns, err := a.deps.Connections.ListConnections(ctx)
	if err != nil {
		return nil, nil, nil, err
	}
	groups, err := a.deps.Connections.ListGroups(ctx)
	if err != nil {
		return nil, nil, nil, err
	}
	return conns, groups, a.deps.Connections.ConnectedIDs(ctx), nil
}

// post runs fn on the UI thread when the window is up.
func (a *App) post(fn func()) {
	if c := a.ctx; c != nil {
		c.Post(fn)
	}
}

// tr translates key and fills {name} placeholders, for the few native
// messages that name a value.
func tr(key string, pairs ...string) string {
	msg := bridge.Tr(key)
	for i := 0; i+1 < len(pairs); i += 2 {
		msg = strings.ReplaceAll(msg, "{"+pairs[i]+"}", pairs[i+1])
	}
	return msg
}

func (a *App) toast(message string) {
	if c := a.ctx; c != nil {
		c.Toast(message)
	}
}

// toastError shows a failure long enough to read, in the theme's danger
// color.
func (a *App) toastError(message string) {
	if c := a.ctx; c != nil {
		c.AddToast(ui.Toast{Title: message, Type: "error", Timeout: 6 * time.Second})
	}
}

// toastSuccess confirms an action that has no visible result of its own,
// as connecting does.
func (a *App) toastSuccess(message string) {
	if c := a.ctx; c != nil {
		c.AddToast(ui.Toast{Title: message, Type: "success", Timeout: 3 * time.Second})
	}
}

// pending says that a not-yet-ported feature was used.
func (a *App) pending() {
	a.toast(bridge.Tr("migration.pending"))
}

// refresh reloads the connection list, e.g. after the connection editor saves.
func (a *App) refresh() {
	if a.m.loading.Peek() {
		return
	}
	a.m.loading.Set(true)
	a.m.loadErr.Set("")
	go func() {
		conns, groups, live, err := a.fetch(context.Background())
		a.post(func() {
			a.m.loading.Set(false)
			if err != nil {
				a.m.loadErr.Set(err.Error())
				return
			}
			a.m.loadErr.Set("")
			a.m.set(conns, groups, live)
			if conn, ok := a.m.selected(); ok {
				if a.m.live.Has(conn.ID) {
					a.ensureTree(conn.ID)
				} else {
					a.clearTree()
				}
			} else {
				a.m.sel.Set("")
				a.m.server.Set(nil)
				a.m.connErr.Set("")
				a.clearTree()
				a.activeTabID.Set("")
			}
			if l := a.pendingLaunch; l != nil {
				a.pendingLaunch = nil
				a.applyLaunch(*l)
			}
		})
	}()
}

// selectConn makes a connection the active one without connecting it.
func (a *App) selectConn(id string) {
	if a.agentOpen.Peek() && a.agent != nil && a.agent.connID != id {
		a.closeAgent()
	}
	a.m.sel.Set(id)
	a.m.connErr.Set("")
	a.m.server.Set(nil)
	if a.m.live.PeekHas(id) {
		a.loadServerInfo(id)
		a.ensureTree(id)
	} else {
		a.clearTree()
	}
	a.restoreActiveTab(id)
}

// connectSelected opens the selected connection.
func (a *App) connectSelected() {
	conn, ok := a.m.selected()
	if !ok || a.m.connecting.Peek() || a.m.live.PeekHas(conn.ID) {
		return
	}
	a.m.connecting.Set(true)
	a.m.connErr.Set("")
	go func() {
		err := a.deps.Connections.Connect(context.Background(), conn.ID)
		var info dbdriver.ServerInfo
		if err == nil {
			info, _ = a.deps.Connections.GetServerInfo(context.Background(), conn.ID)
		}
		a.post(func() {
			a.m.connecting.Set(false)
			if err != nil {
				a.m.connErr.Set(err.Error())
				a.toastError(tr("detail.failed", "error", err.Error()))
				return
			}
			a.m.live.Add(conn.ID)
			a.ensureTree(conn.ID)
			if info.Version != "" || info.User != "" {
				a.m.server.Set(&info)
			}
			a.toastSuccess(bridge.Tr("detail.connected"))
		})
	}()
}

// disconnectSelected closes the selected connection's physical connection.
func (a *App) disconnectSelected() {
	conn, ok := a.m.selected()
	if !ok || a.m.connecting.Peek() || !a.m.live.PeekHas(conn.ID) {
		return
	}
	a.m.connecting.Set(true)
	a.m.connErr.Set("")
	go func() {
		err := a.deps.Connections.Disconnect(context.Background(), conn.ID)
		a.post(func() {
			a.m.connecting.Set(false)
			if err != nil {
				a.m.connErr.Set(err.Error())
				a.toastError(tr("detail.failed", "error", err.Error()))
				return
			}
			a.m.live.Delete(conn.ID)
			a.m.server.Set(nil)
			a.clearTree()
			a.toastSuccess(bridge.Tr("detail.disconnected"))
		})
	}()
}

// loadServerInfo reads the version and user of a live connection.
func (a *App) loadServerInfo(id string) {
	go func() {
		info, err := a.deps.Connections.GetServerInfo(context.Background(), id)
		if err != nil {
			return
		}
		a.post(func() {
			if a.m.sel.Peek() != id {
				return
			}
			a.m.server.Set(&info)
		})
	}()
}

// cycleTheme steps light → dark → system and persists the choice.
func (a *App) cycleTheme() {
	if a.deps.Settings == nil {
		return
	}
	next := map[string]string{
		bridge.ThemeLight:  bridge.ThemeDark,
		bridge.ThemeDark:   bridge.ThemeSystem,
		bridge.ThemeSystem: bridge.ThemeLight,
	}[bridge.CurrentTheme()]
	if err := a.deps.Settings.SetTheme(context.Background(), next); err != nil {
		log.Printf("nativeapp: set theme: %v", err)
		a.toastError(err.Error())
	}
}

// toggleSidebar shows or hides the sidebar.
func (a *App) toggleSidebar() {
	a.collapsed.Set(!a.collapsed.Peek())
}

// onClose asks before discarding unsaved SQL tabs. The tab count is zero
// until the query workspace lands, so this is a no-op today.
func (a *App) onClose(e *mygo.CloseEvent) {
	// Snapshot the open query tabs before the close guard so quitting loses
	// nothing that was on screen.
	a.saveWorkspace()
	if a.rebuilding || bridge.DirtyTabs() == 0 || bridge.ConsumeCloseOverride() {
		return
	}
	e.PreventDefault()
	go func() {
		if !bridge.Question(bridge.Tr("appShell.closeGuard.title"), tr("appShell.closeGuard.message", "n", strconv.Itoa(bridge.DirtyTabs()))) {
			return
		}
		bridge.AllowNextClose()
		if w := a.win; w != nil {
			w.Close()
		}
	}()
}

// loadDrivers snapshots the registry so the editor's rail and the object tree
// can read capabilities without calling into services on every frame.
func (a *App) loadDrivers() {
	a.driverList = a.deps.Connections.ListDrivers(context.Background())
	a.drivers = make(map[string]services.DriverInfo, len(a.driverList))
	for _, d := range a.driverList {
		a.drivers[d.Name] = d
	}
}

// openConnectionEditor opens (or re-focuses) the connection editor window.
func (a *App) openConnectionEditor(driver, id string) {
	if a.editor != nil {
		if a.editor.matches(driver, id) {
			a.editor.focus()
			return
		}
		a.editor.close()
		a.editor = nil
	}
	var profile *storage.ConnectionProfile
	if id != "" {
		p, err := a.deps.Connections.GetConnection(context.Background(), id)
		if err != nil {
			a.toastError(err.Error())
			return
		}
		profile = &p
	}
	ed := newConnectionEditor(a, driver, profile)
	a.editor = ed
	ed.open()
}

// editorClosed forgets a closed editor window.
func (a *App) editorClosed(ed *connectionEditor) {
	if a.editor == ed {
		a.editor = nil
	}
}

// onConnectionSaved reflects a saved profile in the shell at once, then
// refreshes in the background for the canonical order.
func (a *App) onConnectionSaved(saved storage.ConnectionProfile) {
	conns := append([]storage.ConnectionProfile(nil), a.m.conns.Peek()...)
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
	a.m.conns.Set(conns)
	a.selectConn(saved.ID)
	a.toast(bridge.Tr("common.saved"))
	a.refresh()
}

// HandleLaunch applies a processed `-con` / second-instance request: refresh
// the sidebar, choose the last connection, and open the requested consoles.
func (a *App) HandleLaunch(out services.LaunchOutcome) {
	if a == nil || len(out.ConnectionIDs)+len(out.ConsoleIDs)+len(out.Files)+len(out.Errors) == 0 {
		return
	}
	if a.ctx == nil {
		// The window is still being created; Start's first refresh applies it.
		a.pendingLaunch = &out
		return
	}
	a.post(func() {
		for _, e := range out.Errors {
			name := e.Name
			if name == "" {
				name = e.Slug
			}
			a.toastError(tr("launch.failed", "name", name, "error", e.Detail))
		}
		a.pendingLaunch = &out
		a.refresh()
	})
}

func (a *App) applyLaunch(out services.LaunchOutcome) {
	if len(out.ConnectionIDs) > 0 {
		a.selectConn(out.ConnectionIDs[len(out.ConnectionIDs)-1])
	}
	for _, id := range out.ConsoleIDs {
		if _, ok := a.m.lookup(id); ok {
			a.selectConn(id)
			a.newQueryForSelected()
		}
	}
	for _, path := range out.Files {
		a.openLaunchFile(path)
	}
	bridge.FocusMainWindow()
}

// watchUpdates mirrors the updater's available version into a signal for the
// status bar, and follows later checks.
func (a *App) watchUpdates() {
	a.updateVersion.Set(updater.AvailableVersion())
	updater.OnChange(func() { a.updateVersion.Set(updater.AvailableVersion()) })
}

// checkUpdates opens the updater's window, as the status bar's version does.
func (a *App) checkUpdates() {
	if a.updatesReady {
		updater.CheckForUpdates()
	}
}
