package core

import (
	"sync/atomic"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	wtab "catdb/internal/nativeapp/tab"
	"catdb/internal/services"
	"catdb/internal/storage"
)

// Deps are the services the main window talks to.
type Deps struct {
	Backups       *services.BackupService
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

// GroupEdit is the group named in the group dialog: ID empty for a new one.
type GroupEdit struct {
	ID   string
	Name string
}

// The connection editor, the settings window and the Agent panel belong to
// their feature code. The app holds just this much of them.
type (
	editorHandle interface {
		Matches(driver, id string) bool
		Focus()
		Close()
	}

	settingsHandle interface {
		// Focus brings the open window to the front; Reopen does so on a section.
		Focus()
		Reopen(section int)
	}

	agentHandle interface {
		ConnID() string
		Unsubscribe()
	}
)

// App owns the main window: its state, its view and its native menu.
type App struct {
	Deps Deps
	M    *Model

	Win *mygo.Window
	// Background loaders can post while the main view mounts or is replaced.
	Ctx atomic.Pointer[ui.Context]

	Collapsed    *ui.Signal[bool]
	SidebarWidth *ui.Signal[float32]
	ThemePref    *ui.Signal[string]

	// drivers is the registry snapshot, by name; driverList keeps its order.
	Drivers    map[string]services.DriverInfo
	DriverList []services.DriverInfo

	// The connection editor window, when open; the settings window too.
	Editor        editorHandle
	Settings      settingsHandle
	Agent         agentHandle
	AgentOpen     *ui.Signal[bool]
	AgentWidth    *ui.Signal[float32]
	UpdateVersion *ui.Signal[string]
	UpdatesReady  bool
	// The object tree's state for the selected connection.
	Tree      *TreeState
	TreeSplit *ui.Signal[float32]

	// In-window dialogs: group create/rename, group delete, connection delete.
	GroupEdit   *ui.Signal[*GroupEdit]
	GroupDelete *ui.Signal[*storage.Group]
	ConnDelete  *ui.Signal[*storage.ConnectionProfile]

	// Query tabs, the active one, and the dialogs guarding unsaved SQL.
	Tabs        *ui.Signal[[]*wtab.WorkspaceTab]
	ActiveTabID *ui.Signal[string]
	EditorSplit *ui.Signal[float32]
	CloseTab    *ui.Signal[*wtab.WorkspaceTab]
	SaveSQL     *ui.Signal[*wtab.WorkspaceTab]
	// saveThenClose closes this tab once the save dialog stores it.
	SaveThenClose *wtab.WorkspaceTab
	BulkClose     *ui.Signal[*BulkCloseRequest]
	// ConnectRun asks whether to open the tab's connection before running.
	ConnectRun   *ui.Signal[*ConnectRunRequest]
	SavedRename  *ui.Signal[*TreeNode]
	SavedDelete  *ui.Signal[*TreeNode]
	ExportReq    *ui.Signal[*ExportRequest]
	ImportReq    *ui.Signal[*wtab.WorkspaceTab]
	TableRename  *ui.Signal[*TableRenameRequest]
	TableDrop    *ui.Signal[*TableDropRequest]
	TableTrunc   *ui.Signal[*TableTruncateRequest]
	DBEditor     *ui.Signal[*DBEditorRequest]
	LaunchAuth   *ui.Signal[*LaunchAuthRequest]
	LaunchAuthID string
	AlterPreview *ui.Signal[*AlterPreviewState]
	Backup       *ui.Signal[*services.BackupRequest]
	DataTool     *ui.Signal[*DataToolRequest]
	CellView     *ui.Signal[*CellViewReq]
	CellEdit     *ui.Signal[*CellEditRequest]
	TabSeq       int
	LastTab      map[string]string

	PendingLaunch     *services.LaunchOutcome
	WorkspaceRestored bool

	// Actions lets a feature make the app do something that belongs to
	// another feature; the nativeapp package installs it in New.
	Actions Actions

	// Connection operations: callbacks waiting for a connection to open, and
	// connections queued behind the single in-flight connect. Main thread
	// only.
	ConnectWaiters map[string][]func(bool)
	ConnectQueue   []string
}

// Actions are the cross-feature actions: opening a query tab, showing the
// settings window. Their code lives above this package, which is why
// features reach it through the app instead of an import.
type Actions interface {
	NewQueryTab(connID, sql, title, db, schema, savedID, savedName string) *wtab.WorkspaceTab
	OpenSettingsAt(section int)
	// OnConnectionSaved reflects a saved profile in the shell (sidebar, tree).
	OnConnectionSaved(saved storage.ConnectionProfile)
	// ReloadTreeRoots loads the tree again, e.g. after a database was created.
	ReloadTreeRoots()
	// LoadTableData reloads a table tab, e.g. after an import.
	LoadTableData(t *wtab.TableState)
	SelectConn(id string)
	// ReloadNode loads a tree node's children again.
	ReloadNode(n *TreeNode)
	// RefreshTree loads the whole tree of the current connection again.
	RefreshTree()
	// ReloadTableTabs reloads the table-overview tabs of a database/schema.
	ReloadTableTabs(connID, db, schema string)
	ToggleSidebar()
	ConnectSelected()
	DisconnectSelected()
	// Refresh reloads the connection list and the tree.
	Refresh()
	// ConnectThen opens connID and calls done with whether it opened, after
	// updating the sidebar's live state. It is how a feature asks to connect
	// before continuing, such as running a query.
	ConnectThen(connID string, done func(ok bool))
}

const (
	WindowWidth  = 1200
	WindowHeight = 760
	MinWidth     = 600
	MinHeight    = 500

	TabStripHeight = 36
	// WorkspaceTabHeight matches the connection editor's tabs; its scroll bar
	// along the bottom edge stays clear of the tabs' two lines of text.
	WorkspaceTabHeight = TabStripHeight
	// ToolbarHeight is the merged title bar height. It is independent of the
	// more compact workspace tabs.
	ToolbarHeight  = 45
	StatusHeight   = 24
	DefaultSidebar = 210
	SidebarMin     = 180
	SidebarMax     = 480
	SidebarStep    = 10
	// SidebarCollapseWidth is where dragging the sidebar's edge farther left
	// closes it, past its minimum width.
	SidebarCollapseWidth = 50
)

// RepoURL is the project's home, opened from Help → Documentation.
const RepoURL = "https://github.com/peisp/catdb"
