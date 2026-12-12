package nativeapp

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"catdb/internal/dbdriver"
	"catdb/internal/nativeapp/core"
	wtab "catdb/internal/nativeapp/tab"
	"catdb/internal/nativeapp/widgets"
	"catdb/internal/services"
	"catdb/internal/sqlformat"
	"catdb/internal/storage"
	"catdb/locales"
)

type queryStatus int

const (
	queryIdle queryStatus = iota
	queryRunning
	queryDone
	queryError
	queryCanceled
)

const queryMaxRows = 50000

func newQueryTab(a *core.App, connID, sql, title, db, schema, savedID, savedName string) *wtab.WorkspaceTab {
	a.TabSeq++
	buf := editor.NewBuffer(sql)
	buf.SetLanguage(editor.LanguageFor("query.sql"))
	buf.MarkSaved()
	st := &editor.State{
		Buffer:      buf,
		Placeholder: locales.WorkspaceSqlPlaceholder(),
		// The editor's defaults make Cmd+Enter a newline; yield both run
		// shortcuts to the window.
		Bindings: []editor.Binding{
			{Mods: ui.Cmd, Key: ui.KeyEnter, Command: editor.NoCommand},
			{Mods: ui.Cmd | ui.Shift, Key: ui.KeyEnter, Command: editor.NoCommand},
		},
	}
	if title == "" {
		title = locales.WorkspaceQueryN(strconv.Itoa(len(tabsForConn(a, connID)) + 1))
	}
	tab := &wtab.WorkspaceTab{
		Kind:           wtab.TabQuery,
		Id:             "tab-" + strconv.Itoa(a.TabSeq),
		ConnID:         connID,
		Title:          ui.NewSignal(title),
		Db:             db,
		Schema:         schema,
		Buffer:         buf,
		State:          st,
		SavedID:        savedID,
		SavedName:      savedName,
		Status:         ui.NewSignal(int(queryIdle)),
		Message:        ui.NewSignal(""),
		Elapsed:        ui.NewSignal(int64(0)),
		LastSQL:        ui.NewSignal(""),
		StmtCount:      ui.NewSignal(0),
		InsertID:       ui.NewSignal(int64(0)),
		Columns:        ui.NewSignalFunc[[]dbdriver.ColumnMeta](nil, func(a, b []dbdriver.ColumnMeta) bool { return reflect.DeepEqual(a, b) }),
		Rows:           ui.NewSignalFunc[[]wtab.QueryRow](nil, func(x, y []wtab.QueryRow) bool { return len(x) == len(y) }),
		Total:          ui.NewSignal(0),
		Page:           ui.NewSignal(1),
		PageText:       ui.NewSignal("1"),
		PageSize:       ui.NewSignal(500),
		SizeName:       ui.NewSignal("500"),
		ExactTotal:     ui.NewSignal(int64(-1)),
		Counting:       ui.NewSignal(false),
		Truncated:      ui.NewSignal(false),
		More:           ui.NewSignal(false),
		Affected:       ui.NewSignal(int64(0)),
		IsResult:       ui.NewSignal(true),
		Fetching:       ui.NewSignal(false),
		Shape:          ui.NewSignal(0),
		Picked:         ui.NewSet[int](),
		Cells:          ui.NewSignal(ui.ColumnRange{}),
		Aligns:         ui.NewSignalFunc[map[string]s.Alignment](nil, widgets.EqualAligns),
		Layout:         ui.NewSignalFunc(ui.TableLayout{}, ui.TableLayout.Equal),
		ColPick:        ui.NewSignal(""),
		DirtyRev:       ui.NewSignal(0),
		EditKey:        ui.NewSignal(""),
		EditDraft:      ui.NewSignal(""),
		PendingRev:     ui.NewSignal(0),
		ResultApplying: ui.NewSignal(false),
		TxOn:           ui.NewSignal(false),
		TxBusy:         ui.NewSignal(false),
	}
	tab.NsPick = ui.NewSignal(tab.Db)
	if tab.Db == "" {
		tab.NsPick.Set(locales.WorkspaceDefaultDb())
	}
	tab.NsOptions = ui.NewSignalFunc[[]string](nil, func(a, b []string) bool { return reflect.DeepEqual(a, b) })
	tab.NsSchemas = ui.NewSignalFunc[[]string](nil, func(a, b []string) bool { return reflect.DeepEqual(a, b) })
	tab.NsSchemaPick = ui.NewSignal(locales.WorkspaceDefaultSchema())
	installCompletion(a, tab)
	loadNamespaceOptions(a, tab)
	loadNamespaceSchemas(a, tab)
	tabs := append(append([]*wtab.WorkspaceTab(nil), a.Tabs.Peek()...), tab)
	a.Tabs.Set(tabs)
	activateTab(a, tab.Id)
	return tab
}

func tabByID(a *core.App, id string) *wtab.WorkspaceTab {
	for _, t := range a.Tabs.Peek() {
		if t.Id == id {
			return t
		}
	}
	return nil
}

func tabsForConn(a *core.App, connID string) []*wtab.WorkspaceTab {
	var out []*wtab.WorkspaceTab
	for _, t := range a.Tabs.Get() {
		if t.ConnID == connID {
			out = append(out, t)
		}
	}
	return out
}

// visibleTabs is the tab bar's list: the selected connection's tabs. It reads
// signals, so a For over it follows changes.
func visibleTabs(a *core.App) []*wtab.WorkspaceTab {
	conn, ok := a.M.Selected()
	if !ok {
		return nil
	}
	return tabsForConn(a, conn.ID)
}

// activeTab returns the tab showing in the workspace, if any.
func activeTab(a *core.App) *wtab.WorkspaceTab {
	id := a.ActiveTabID.Get()
	if id == "" {
		return nil
	}
	t := tabByID(a, id)
	if t == nil {
		return nil
	}
	conn, ok := a.M.Selected()
	if !ok || t.ConnID != conn.ID {
		return nil
	}
	return t
}

// activateTab makes a tab the visible one.
func activateTab(a *core.App, id string) {
	t := tabByID(a, id)
	if t == nil {
		return
	}
	a.ActiveTabID.Set(id)
	a.LastTab[t.ConnID] = id
	if conn, ok := a.M.Selected(); !ok || conn.ID != t.ConnID {
		selectConn(a, t.ConnID)
	}
}

// restoreActiveTab picks the connection's last active tab, else its first.
func restoreActiveTab(a *core.App, connID string) {
	tabs := tabsForConn(a, connID)
	if len(tabs) == 0 {
		a.ActiveTabID.Set("")
		return
	}
	id := a.LastTab[connID]
	for _, t := range tabs {
		if t.Id == id {
			a.ActiveTabID.Set(id)
			return
		}
	}
	a.ActiveTabID.Set(tabs[0].Id)
	a.LastTab[connID] = tabs[0].Id
}

// newQueryForSelected opens an empty query tab for the selected connection.
func newQueryForSelected(a *core.App) {
	conn, ok := a.M.Selected()
	if !ok {
		return
	}
	db, schema := treeScope(a)
	newQueryTab(a, conn.ID, "", "", db, schema, "", "")
}

// openLaunchFile opens a -f script in a query tab, against the current
// connection when one is selected.
func openLaunchFile(a *core.App, path string) {
	data, err := os.ReadFile(path)
	if err != nil {
		toastError(a, locales.LaunchFileFailed(filepath.Base(path), err.Error()))
		return
	}
	connID := ""
	if conn, ok := a.M.Selected(); ok {
		connID = conn.ID
	}
	db, schema := treeScope(a)
	newQueryTab(a, connID, string(data), filepath.Base(path), db, schema, "", "")
}

// treeScope returns the database/schema of the selected tree node, so a new
// tab runs and saves under the object the user was looking at.
func treeScope(a *core.App) (string, string) {
	t := a.Tree
	if t == nil || t.ConnID == "" {
		return "", ""
	}
	key := t.Sel.Peek()
	if key == "" {
		return "", ""
	}
	if n := t.Find(key); n != nil {
		return n.Db, n.Schema
	}
	return "", ""
}

// --- running queries ---------------------------------------------------------

func runActiveQuery(a *core.App, selectionOnly bool) {
	runQuery(a, activeTab(a), selectionOnly)
}

func runQuery(a *core.App, t *wtab.WorkspaceTab, selectionOnly bool) {
	if t == nil || a.Deps.Query == nil {
		return
	}
	if t.Status.Peek() == int(queryRunning) {
		return
	}
	sql := t.Buffer.String()
	if selectionOnly {
		if sel := t.State.SelectedText(); strings.TrimSpace(sel) != "" {
			sql = sel
		}
	}
	if strings.TrimSpace(sql) == "" {
		t.Status.Set(int(queryError))
		t.Message.Set(locales.WorkspaceSqlEmpty())
		return
	}
	stopQuery(a, t)
	t.LastSQL.Set(sql)

	t.Status.Set(int(queryRunning))
	t.Message.Set(locales.WorkspaceRunning())
	t.Elapsed.Set(0)
	t.Affected.Set(0)
	t.IsResult.Set(true)
	t.EditTable = nil
	t.EditDialect = nil
	t.EditPK = nil
	t.EditCells = nil
	t.EditKey.Set("")
	t.PendingRev.Update(func(v int) int { return v + 1 })
	t.Columns.Set(nil)
	t.Rows.Set(nil)
	t.Total.Set(0)
	t.Page.Set(1)
	t.PageText.Set("1")
	t.PageSize.Set(500)
	t.SizeName.Set("500")
	t.ExactTotal.Set(-1)
	t.Counting.Set(false)
	t.Truncated.Set(false)
	t.More.Set(false)
	t.Fetching.Set(false)
	t.Picked.Clear()
	t.Cells.Set(ui.ColumnRange{})
	t.Aligns.Set(nil)
	t.Layout.Set(ui.TableLayout{})
	t.ColPick.Set("")
	t.Shape.Update(func(v int) int { return v + 1 })

	ctx, cancel := context.WithCancel(context.Background())
	t.Cancel = cancel
	connID := t.ConnID
	opts := services.QueryOptions{
		BatchSize:       500,
		MaxRows:         queryMaxRows,
		DefaultDatabase: t.Db,
		DefaultSchema:   t.Schema,
		TxnID:           t.TxnID,
	}
	go func() {
		res, err := a.Deps.Query.RunQuery(ctx, connID, sql, opts)
		canceled := ctx.Err() != nil
		post(a, func() {
			t.Cancel = nil
			if canceled {
				t.Status.Set(int(queryCanceled))
				t.Message.Set(locales.WorkspaceCanceled())
				return
			}
			if err != nil {
				t.Status.Set(int(queryError))
				t.Message.Set(queryErrorText(err.Error()))
				return
			}
			applyRunResult(a, t, res)
			t.Status.Set(int(queryDone))
		})
	}()
}

// explainQuery runs the driver's EXPLAIN for the selected text (or the whole
// buffer) and shows the plan in the result grid.
func explainQuery(a *core.App, t *wtab.WorkspaceTab) {
	if t == nil || a.Deps.Query == nil || t.Status.Peek() == int(queryRunning) {
		return
	}
	sql := t.Buffer.String()
	if sel := t.State.SelectedText(); strings.TrimSpace(sel) != "" {
		sql = sel
	}
	if strings.TrimSpace(sql) == "" {
		t.Status.Set(int(queryError))
		t.Message.Set(locales.WorkspaceSqlEmpty())
		return
	}
	stopQuery(a, t)
	t.LastSQL.Set(sql)
	t.Status.Set(int(queryRunning))
	t.Message.Set(locales.WorkspaceExplaining())
	t.Elapsed.Set(0)
	t.Affected.Set(0)
	t.IsResult.Set(true)
	t.EditTable = nil
	t.EditDialect = nil
	t.EditPK = nil
	t.EditCells = nil
	t.EditKey.Set("")
	t.PendingRev.Update(func(v int) int { return v + 1 })
	t.Columns.Set(nil)
	t.Rows.Set(nil)
	t.Total.Set(0)
	t.Page.Set(1)
	t.PageText.Set("1")
	t.PageSize.Set(500)
	t.SizeName.Set("500")
	t.ExactTotal.Set(-1)
	t.Counting.Set(false)
	t.Truncated.Set(false)
	t.More.Set(false)
	t.Fetching.Set(false)
	t.Picked.Clear()
	t.Cells.Set(ui.ColumnRange{})
	t.Aligns.Set(nil)
	t.Layout.Set(ui.TableLayout{})
	t.ColPick.Set("")
	t.Shape.Update(func(v int) int { return v + 1 })

	ctx, cancel := context.WithCancel(context.Background())
	t.Cancel = cancel
	connID := t.ConnID
	opts := services.QueryOptions{
		BatchSize:       500,
		MaxRows:         queryMaxRows,
		DefaultDatabase: t.Db,
		DefaultSchema:   t.Schema,
		TxnID:           t.TxnID,
	}
	go func() {
		res, err := a.Deps.Query.Explain(ctx, connID, sql, opts)
		canceled := ctx.Err() != nil
		post(a, func() {
			t.Cancel = nil
			if canceled {
				t.Status.Set(int(queryCanceled))
				t.Message.Set(locales.WorkspaceCanceled())
				return
			}
			if err != nil {
				t.Status.Set(int(queryError))
				t.Message.Set(queryErrorText(err.Error()))
				return
			}
			applyRunResult(a, t, res)
			t.Status.Set(int(queryDone))
		})
	}()
}

// formatQuery rewrites the tab's SQL with the local pretty-printer. The
// formatter never rejects a statement; strings and comments are preserved.
func formatQuery(a *core.App, t *wtab.WorkspaceTab) {
	if t == nil || t.Buffer == nil {
		return
	}
	sql := t.Buffer.String()
	if strings.TrimSpace(sql) == "" {
		toast(a, locales.WorkspaceSqlEmpty())
		return
	}
	out := sqlformat.Format(sql)
	if out == "" || out == sql {
		return
	}
	t.Buffer.Edit(editor.Edit{Start: 0, End: len(sql), Text: out})
}

// beginTransaction switches a query tab to a manual transaction: later
// statements run on the same physical connection until Commit/Rollback.
func beginTransaction(a *core.App, t *wtab.WorkspaceTab) {
	if t == nil || a.Deps.Query == nil || t.TxBusy.Peek() || t.TxnID != "" ||
		t.Status.Peek() == int(queryRunning) {
		return
	}
	t.TxBusy.Set(true)
	connID, db := t.ConnID, t.Db
	go func() {
		id, err := a.Deps.Query.BeginTransaction(context.Background(), connID, db)
		post(a, func() {
			t.TxBusy.Set(false)
			if err != nil {
				toastError(a, locales.WorkspaceTxFailed(err.Error()))
				return
			}
			t.TxnID = id
			t.TxOn.Set(true)
			toast(a, locales.WorkspaceTxStarted())
		})
	}()
}

func commitTransaction(a *core.App, t *wtab.WorkspaceTab) {
	if t == nil || a.Deps.Query == nil || t.TxBusy.Peek() || t.TxnID == "" ||
		t.Status.Peek() == int(queryRunning) {
		return
	}
	t.TxBusy.Set(true)
	id := t.TxnID
	go func() {
		err := a.Deps.Query.CommitTransaction(context.Background(), id)
		post(a, func() {
			t.TxBusy.Set(false)
			if err != nil {
				toastError(a, locales.WorkspaceTxFailed(err.Error()))
				return
			}
			t.TxnID = ""
			t.TxOn.Set(false)
			toast(a, locales.WorkspaceCommitted())
		})
	}()
}

func rollbackTransaction(a *core.App, t *wtab.WorkspaceTab) {
	if t == nil || a.Deps.Query == nil || t.TxBusy.Peek() || t.TxnID == "" ||
		t.Status.Peek() == int(queryRunning) {
		return
	}
	t.TxBusy.Set(true)
	id := t.TxnID
	go func() {
		err := a.Deps.Query.RollbackTransaction(context.Background(), id)
		post(a, func() {
			t.TxBusy.Set(false)
			if err != nil {
				toastError(a, locales.WorkspaceTxFailed(err.Error()))
				return
			}
			t.TxnID = ""
			t.TxOn.Set(false)
			toast(a, locales.WorkspaceRolledBack())
		})
	}()
}

func applyRunResult(a *core.App, t *wtab.WorkspaceTab, res services.QueryRunResult) {
	t.Elapsed.Set(res.ElapsedMs)
	t.StmtCount.Set(res.StatementCount)
	if !res.IsResultSet {
		var affected, insertID int64
		if res.ExecResult != nil {
			affected = res.ExecResult.RowsAffected
			insertID = res.ExecResult.LastInsertID
		}
		t.IsResult.Set(false)
		t.Affected.Set(affected)
		t.InsertID.Set(insertID)
		t.EditTable = nil
		t.EditPK = nil
		t.EditCells = nil
		t.EditKey.Set("")
		t.PendingRev.Update(func(v int) int { return v + 1 })
		t.Columns.Set(nil)
		t.Rows.Set(nil)
		t.Total.Set(0)
		t.More.Set(false)
		t.Truncated.Set(false)
		t.Handle = ""
		t.Shape.Update(func(v int) int { return v + 1 })
		return
	}
	t.IsResult.Set(true)
	t.InsertID.Set(0)
	t.EditTable = res.EditTable
	t.EditDialect = nil
	t.EditPK = nil
	t.EditCells = nil
	t.EditKey.Set("")
	t.Columns.Set(res.Columns)
	t.Rows.Set(rowsFrom(0, res.Rows))
	t.Total.Set(res.RowsTotal)
	t.Truncated.Set(res.Truncated)
	t.Handle = res.Handle
	t.More.Set(!res.Done && res.Handle != "")
	t.Shape.Update(func(v int) int { return v + 1 })
	if res.EditTable != nil {
		loadResultEditKey(a, t)
		loadResultDialect(a, t)
	}
}

func fetchMore(a *core.App, t *wtab.WorkspaceTab) {
	if t == nil || a.Deps.Query == nil || t.Handle == "" || t.Fetching.Peek() {
		return
	}
	handle := t.Handle
	ctx, cancel := context.WithCancel(context.Background())
	t.FetchCancel = cancel
	t.Fetching.Set(true)
	go func() {
		batch, err := a.Deps.Query.FetchMore(ctx, handle, 500)
		canceled := ctx.Err() != nil
		post(a, func() {
			t.FetchCancel = nil
			t.Fetching.Set(false)
			if canceled {
				return
			}
			if err != nil {
				t.Status.Set(int(queryError))
				t.Message.Set(queryErrorText(err.Error()))
				return
			}
			start := len(t.Rows.Peek())
			t.Rows.Set(append(t.Rows.Peek(), rowsFrom(start, batch.Rows)...))
			t.Total.Set(batch.RowsTotal)
			t.Truncated.Set(batch.Truncated)
			if batch.Done {
				t.Handle = ""
				t.More.Set(false)
			} else {
				t.More.Set(true)
			}
		})
	}()
}

// queryErrorText translates the service's canceled/timeout prefixes into
// user-facing copy, keeping SQL errors as the driver reported them.
func queryErrorText(msg string) string {
	if rest, ok := strings.CutPrefix(msg, "timeout: "); ok {
		return locales.WorkspaceTimedOut(rest)
	}
	if _, ok := strings.CutPrefix(msg, "canceled: "); ok {
		return locales.WorkspaceCanceled()
	}
	return msg
}

func rowsFrom(start int, data [][]any) []wtab.QueryRow {
	out := make([]wtab.QueryRow, len(data))
	for i, cells := range data {
		out[i] = wtab.QueryRow{Index: start + i, Cells: cells}
	}
	return out
}

func cancelActiveQuery(a *core.App) {
	cancelQueryWork(a, activeTab(a))
}

// cancelQueryWork stops a tab's running query and any in-flight fetch.
func cancelQueryWork(a *core.App, t *wtab.WorkspaceTab) {
	if t == nil {
		return
	}
	if t.Cancel != nil {
		t.Cancel()
	}
	if t.FetchCancel != nil {
		t.FetchCancel()
	}
}

// stopQuery cancels a running query and releases a streamed handle.
func stopQuery(a *core.App, t *wtab.WorkspaceTab) {
	if t == nil {
		return
	}
	if t.Cancel != nil {
		t.Cancel()
		t.Cancel = nil
	}
	if t.FetchCancel != nil {
		t.FetchCancel()
		t.FetchCancel = nil
	}
	if t.Handle != "" && a.Deps.Query != nil {
		handle := t.Handle
		t.Handle = ""
		go func() { _ = a.Deps.Query.Close(context.Background(), handle) }()
	}
}

// --- tabs --------------------------------------------------------------------

// closeOtherTabs closes every visible tab except keep, refusing when any of
// them has unsaved work (closing several tabs cannot show several dialogs).
func closeOtherTabs(a *core.App, keep *wtab.WorkspaceTab) {
	closeTabsMatching(a, func(t *wtab.WorkspaceTab) bool { return t.Id != keep.Id })
}

// closeTabsLeft closes the visible tabs before t.
func closeTabsLeft(a *core.App, t *wtab.WorkspaceTab) {
	left := true
	closeTabsMatching(a, func(other *wtab.WorkspaceTab) bool {
		if other.Id == t.Id {
			left = false
			return false
		}
		return left
	})
}

// closeTabsRight closes the visible tabs after t.
func closeTabsRight(a *core.App, t *wtab.WorkspaceTab) {
	right := false
	closeTabsMatching(a, func(other *wtab.WorkspaceTab) bool {
		if other.Id == t.Id {
			right = true
			return false
		}
		return right
	})
}

// closeTabsMatching closes the visible tabs which reports true. When any of
// them has unsaved work, it asks once before discarding all of it.
func closeTabsMatching(a *core.App, which func(*wtab.WorkspaceTab) bool) {
	var victims []*wtab.WorkspaceTab
	dirty := 0
	for _, tab := range visibleTabs(a) {
		if which(tab) {
			victims = append(victims, tab)
			if tab.Dirty() {
				dirty++
			}
		}
	}
	if len(victims) == 0 {
		return
	}
	if dirty > 0 {
		a.BulkClose.Set(&core.BulkCloseRequest{Tabs: victims, Dirty: dirty})
		return
	}
	for _, tab := range victims {
		closeTabNow(a, tab)
	}
}

// confirmBulkClose closes the tabs the sheet names, discarding their edits.
func confirmBulkClose(a *core.App, r *core.BulkCloseRequest) {
	if r == nil {
		return
	}
	a.BulkClose.Set(nil)
	for _, tab := range r.Tabs {
		closeTabNow(a, tab)
	}
}

// closeAllTabs closes every visible tab.
func closeAllTabs(a *core.App) {
	closeTabsMatching(a, func(*wtab.WorkspaceTab) bool { return true })
}

func requestCloseTab(a *core.App, t *wtab.WorkspaceTab) {
	if t == nil {
		return
	}
	if t.Dirty() {
		a.CloseTab.Set(t)
		return
	}
	closeTabNow(a, t)
}

func closeTabNow(a *core.App, t *wtab.WorkspaceTab) {
	if a.SaveThenClose == t {
		a.SaveThenClose = nil
	}
	stopQuery(a, t)
	if t.TxnID != "" {
		if a.Deps.Query != nil {
			go a.Deps.Query.RollbackTransaction(context.Background(), t.TxnID)
		}
		t.TxnID = ""
		t.TxOn.Set(false)
	}
	tabs := a.Tabs.Peek()
	idx := -1
	out := make([]*wtab.WorkspaceTab, 0, len(tabs))
	for i, tab := range tabs {
		if tab == t {
			idx = i
			continue
		}
		out = append(out, tab)
	}
	if idx < 0 {
		return
	}
	a.Tabs.Set(out)
	if a.ActiveTabID.Peek() == t.Id {
		next := ""
		for i := idx - 1; i >= 0; i-- {
			if tabs[i].ConnID == t.ConnID {
				next = tabs[i].Id
				break
			}
		}
		if next == "" {
			for i := idx + 1; i < len(tabs); i++ {
				if tabs[i].ConnID == t.ConnID {
					next = tabs[i].Id
					break
				}
			}
		}
		a.ActiveTabID.Set(next)
	}
	if a.LastTab[t.ConnID] == t.Id {
		delete(a.LastTab, t.ConnID)
		if active := a.ActiveTabID.Peek(); active != "" {
			a.LastTab[t.ConnID] = active
		}
	}
}

// dirtyTabCount is how many open tabs have unsaved SQL, for the close guard.
func dirtyTabCount(a *core.App) int {
	n := 0
	for _, t := range a.Tabs.Get() {
		if t.Dirty() {
			n++
		}
	}
	return n
}

// --- saved SQL ---------------------------------------------------------------

func saveActiveQuery(a *core.App) {
	t := activeTab(a)
	if t == nil || t.Kind != wtab.TabQuery {
		return
	}
	if t.SavedID != "" {
		saveQueryAs(a, t, t.SavedName)
		return
	}
	a.SaveSQL.Set(t)
}

func saveQueryAs(a *core.App, t *wtab.WorkspaceTab, name string) bool {
	name = strings.TrimSpace(name)
	if t == nil || a.Deps.SavedQueries == nil || name == "" {
		return false
	}
	draft := storage.SavedQuery{
		ID:         t.SavedID,
		ConnID:     t.ConnID,
		DBName:     t.Db,
		SchemaName: t.Schema,
		Name:       name,
		SQLText:    t.Buffer.String(),
	}
	saved, err := a.Deps.SavedQueries.Save(context.Background(), draft)
	if err != nil {
		a.SaveThenClose = nil
		toastError(a, locales.WorkspaceSaveFailed(err.Error()))
		return false
	}
	t.SavedID = saved.ID
	t.SavedName = saved.Name
	t.Title.Set(saved.Name)
	t.Buffer.MarkSaved()
	t.DirtyRev.Update(func(v int) int { return v + 1 })
	a.Tabs.Set(append([]*wtab.WorkspaceTab(nil), a.Tabs.Peek()...))
	a.SaveSQL.Set(nil)
	toast(a, locales.CommonSaved())
	reloadQueriesTree(a, t.ConnID, t.Db, t.Schema)
	if a.SaveThenClose == t {
		a.SaveThenClose = nil
		closeTabNow(a, t)
	}
	return true
}

// reloadQueriesTree refreshes the saved-query group of the tab's scope, if the
// tree has it loaded.
func reloadQueriesTree(a *core.App, connID, db, schema string) {
	t := a.Tree
	if t == nil || t.ConnID != connID {
		return
	}
	node := t.Find("grp:q:" + nodeScope(db, schema))
	if node != nil && node.Loaded {
		reloadNode(a, node)
	}
}

// --- opening objects from the tree ------------------------------------------

// openPreviewQuery opens a query tab with a paginated SELECT for a table.
func openPreviewQuery(a *core.App, n *core.TreeNode) {
	if n == nil || a.Tree == nil || a.Deps.Query == nil {
		return
	}
	connID, db, schema, table := a.Tree.ConnID, n.Db, n.Schema, n.Table
	go func() {
		sql, err := a.Deps.Query.PreviewTableSQL(context.Background(), connID, db, schema, table, 200)
		post(a, func() {
			if err != nil {
				toastError(a, err.Error())
				return
			}
			t := newQueryTab(a, connID, sql, table, db, schema, "", "")
			runQuery(a, t, false)
		})
	}()
}

// openSavedQuery opens a saved query in a tab, keeping its identity for save.
func openSavedQuery(a *core.App, n *core.TreeNode) {
	if n == nil || a.Tree == nil {
		return
	}
	// A saved query opens once: its tab keeps the identity so a second open
	// focuses it instead of editing the same SQL in two places.
	for _, tab := range tabsForConn(a, a.Tree.ConnID) {
		if tab.Kind == wtab.TabQuery && tab.SavedID != "" && tab.SavedID == n.QueryID {
			activateTab(a, tab.Id)
			return
		}
	}
	newQueryTab(a, a.Tree.ConnID, n.Sql, n.Label, n.Db, n.Schema, n.QueryID, n.Label)
}

// renameSavedQuery stores a new name for the tree's saved query and keeps
// open tabs of it in step.
func renameSavedQuery(a *core.App, n *core.TreeNode, name string) {
	name = strings.TrimSpace(name)
	if n == nil || a.Deps.SavedQueries == nil || name == "" {
		return
	}
	saved, err := a.Deps.SavedQueries.Save(context.Background(), storage.SavedQuery{
		ID: n.QueryID, ConnID: a.Tree.ConnID, DBName: n.Db, SchemaName: n.Schema,
		Name: name, SQLText: n.Sql,
	})
	if err != nil {
		toastError(a, locales.CommonSaveFailed(err.Error()))
		return
	}
	for _, tab := range tabsForConn(a, a.Tree.ConnID) {
		if tab.Kind == wtab.TabQuery && tab.SavedID == saved.ID {
			tab.SavedName = saved.Name
			tab.Title.Set(saved.Name)
		}
	}
	a.Tabs.Set(append([]*wtab.WorkspaceTab(nil), a.Tabs.Peek()...))
	a.SavedRename.Set(nil)
	toast(a, locales.CommonSaved())
	reloadQueriesTree(a, a.Tree.ConnID, n.Db, n.Schema)
}

// deleteSavedQuery removes the tree's saved query; its open tabs keep their
// SQL but lose the link, so saving one later creates a new entry.
func deleteSavedQuery(a *core.App, n *core.TreeNode) {
	if n == nil || a.Deps.SavedQueries == nil {
		return
	}
	if err := a.Deps.SavedQueries.Delete(context.Background(), n.QueryID); err != nil {
		toastError(a, locales.CommonDeleteFailed(err.Error()))
		return
	}
	for _, tab := range tabsForConn(a, a.Tree.ConnID) {
		if tab.Kind == wtab.TabQuery && tab.SavedID == n.QueryID {
			tab.SavedID = ""
			tab.SavedName = ""
		}
	}
	a.Tabs.Set(append([]*wtab.WorkspaceTab(nil), a.Tabs.Peek()...))
	a.SavedDelete.Set(nil)
	toast(a, locales.CommonDeleted())
	reloadQueriesTree(a, a.Tree.ConnID, n.Db, n.Schema)
}

// namespaceOptions lists the connection's databases for a query tab's
// namespace picker; the first entry means the connection default.
func namespaceOptions(a *core.App, t *wtab.WorkspaceTab) []string {
	out := []string{locales.WorkspaceDefaultDb()}
	seen := map[string]bool{"": true}
	add := func(db string) {
		if db == "" || seen[db] {
			return
		}
		seen[db] = true
		out = append(out, db)
	}
	// The object tree's database filter narrows this picker too. The tab's
	// current database stays when the filter hides it, so an open query keeps
	// a valid selection.
	var only []string
	if a.Tree != nil && a.Tree.ConnID == t.ConnID {
		only = a.Tree.OnlyDBs.Get()
	}
	keep := func(db string) bool {
		return len(only) == 0 || db == t.Db || slices.Contains(only, db)
	}
	for _, db := range t.NsOptions.Get() {
		if keep(db) {
			add(db)
		}
	}
	if a.Tree != nil && a.Tree.ConnID == t.ConnID {
		for _, n := range a.Tree.Roots.Get() {
			if n.Kind == core.TreeDatabase && keep(n.Db) {
				add(n.Db)
			}
		}
	}
	add(t.Db)
	return out
}

// loadNamespaceOptions reads the connection's databases once, so the picker
// does not depend on the object tree having loaded.
func loadNamespaceOptions(a *core.App, t *wtab.WorkspaceTab) {
	if a.Deps.Metadata == nil || t == nil || t.ConnID == "" {
		return
	}
	meta, connID := a.Deps.Metadata, t.ConnID
	go func() {
		dbs, err := meta.ListDatabases(context.Background(), connID)
		if err != nil {
			return
		}
		post(a, func() { t.NsOptions.Set(dbs) })
	}()
}

// loadNamespaceSchemas reads the schemas of the tab's database for drivers
// with a schema level; other drivers leave the second picker hidden.
func loadNamespaceSchemas(a *core.App, t *wtab.WorkspaceTab) {
	if a.Deps.Metadata == nil || t == nil || t.Db == "" ||
		!driverCaps(a, t.ConnID).Schemas {
		if t != nil {
			t.NsSchemas.Set(nil)
			t.NsSchemaPick.Set(locales.WorkspaceDefaultSchema())
		}
		return
	}
	meta, connID, db := a.Deps.Metadata, t.ConnID, t.Db
	go func() {
		schemas, err := meta.ListSchemas(context.Background(), connID, db)
		if err != nil {
			return
		}
		post(a, func() { t.NsSchemas.Set(schemas) })
	}()
}

// schemaOptions is the schema picker's list, "default" first.
func schemaOptions(a *core.App, t *wtab.WorkspaceTab) []string {
	out := []string{locales.WorkspaceDefaultSchema()}
	return append(out, t.NsSchemas.Peek()...)
}

// pickNamespace applies the namespace the user picked; an empty database
// means the connection default and clears the schema.
func pickNamespace(a *core.App, t *wtab.WorkspaceTab) {
	label := t.NsPick.Peek()
	if label == locales.WorkspaceDefaultDb() {
		t.Db, t.Schema = "", ""
		t.NsSchemaPick.Set(locales.WorkspaceDefaultSchema())
		t.NsSchemas.Set(nil)
	} else {
		t.Db, t.Schema = label, ""
		t.NsSchemaPick.Set(locales.WorkspaceDefaultSchema())
		loadNamespaceSchemas(a, t)
	}
	loadCompletionTables(a, t)
}

// pickNamespaceSchema applies the chosen schema of the tab's database.
func pickNamespaceSchema(a *core.App, t *wtab.WorkspaceTab) {
	label := t.NsSchemaPick.Peek()
	if label == locales.WorkspaceDefaultSchema() {
		t.Schema = ""
	} else {
		t.Schema = label
	}
	loadCompletionTables(a, t)
}

// savedQueryDialogs renames and deletes saved queries opened from the tree.
func savedQueryDialogs(a *core.App) {
	ui.DialogFor(a.SavedRename, func(n *core.TreeNode, panel ui.Element) {
		panel.Style(s.Width(400))
		name := ui.NewSignal(n.Label)
		close := func() { a.SavedRename.Set(nil) }
		save := func() { renameSavedQuery(a, n, name.Peek()) }
		ui.Column().Style(widgets.Gap(12)).Children(func() {
			ui.Text(locales.SavedQueryRenameTitle()).Style(widgets.Fs(15), s.FontWeight(s.Semibold))
			input := ui.TextInput(name).Placeholder(locales.SavedQueryName()).OnSubmit(save).
				Label(locales.SavedQueryName())
			input.Focus()
			ui.Row().Style(widgets.Gap(8), s.Justify(s.End)).Children(func() {
				ui.Button(locales.CommonCancel()).OnClick(close)
				ui.PrimaryButton(locales.CommonSave()).Disabled(func() bool {
					return strings.TrimSpace(name.Get()) == ""
				}).OnClick(save)
			})
		})
	})

	ui.DialogFor(a.SavedDelete, func(n *core.TreeNode, panel ui.Element) {
		panel.Style(s.Width(420))
		close := func() { a.SavedDelete.Set(nil) }
		ui.Column().Style(widgets.Gap(12)).Children(func() {
			ui.Text(locales.SavedQueryDeleteTitle()).Style(widgets.Fs(15), s.FontWeight(s.Semibold))
			ui.Text(locales.SavedQueryDeleteConfirm(n.Label)).Style(welcomeHint)
			ui.Row().Style(widgets.Gap(8), s.Justify(s.End)).Children(func() {
				ui.Button(locales.CommonCancel()).OnClick(close)
				ui.Button(locales.CommonDelete()).Style(s.TextColor(widgets.ColorDanger)).OnClick(func() {
					deleteSavedQuery(a, n)
				})
			})
		})
	})
}

// newQueryAt opens an empty query tab anchored to a database/schema, for the
// object tree's New Query actions.
func newQueryAt(a *core.App, connID, db, schema string) {
	if connID == "" {
		return
	}
	newQueryTab(a, connID, "", "", db, schema, "", "")
}

// --- result paging -----------------------------------------------------------

// goResultPage shows page n, fetching the rows it needs when the first batch
// did not reach it.
func goResultPage(a *core.App, t *wtab.WorkspaceTab, n int) {
	if t == nil || n < 1 || t.PageSize.Peek() == wtab.TableAllRows {
		return
	}
	if exact := t.ExactTotal.Peek(); exact >= 0 && int64(t.PageSize.Peek()) > 0 {
		last := int((exact + int64(t.PageSize.Peek()) - 1) / int64(t.PageSize.Peek()))
		if last < 1 {
			last = 1
		}
		if n > last {
			n = last
		}
	}
	if t.Handle == "" {
		last := (len(t.Rows.Peek()) + t.PageSize.Peek() - 1) / t.PageSize.Peek()
		if last < 1 {
			last = 1
		}
		if n > last {
			n = last
		}
	}
	t.Page.Set(n)
	t.PageText.Set(strconv.Itoa(n))
	t.Picked.Clear()
	t.Cells.Set(ui.ColumnRange{})
	t.ColPick.Set("")
	need := n * t.PageSize.Peek()
	if len(t.Rows.Peek()) >= need || t.Handle == "" {
		return
	}
	ensureResultRows(a, t, need)
}

// resultSizeChanged applies the page-size choice and returns to page one.
func resultSizeChanged(a *core.App, t *wtab.WorkspaceTab) {
	if t == nil {
		return
	}
	size := 500
	if label := t.SizeName.Peek(); label == locales.ResultFooterAllRows() {
		size = wtab.TableAllRows
	} else if n, err := strconv.Atoi(label); err == nil && n > 0 {
		size = n
	}
	if size == t.PageSize.Peek() {
		return
	}
	t.PageSize.Set(size)
	t.Page.Set(1)
	t.PageText.Set("1")
	t.Picked.Clear()
	t.Cells.Set(ui.ColumnRange{})
	t.ColPick.Set("")
	if size > 0 && len(t.Rows.Peek()) < size && t.Handle != "" {
		ensureResultRows(a, t, size)
	}
}

// ensureResultRows fetches batches until the loaded rows reach need, while
// the cursor lasts. One request of the user's, one bounded fetch.
func ensureResultRows(a *core.App, t *wtab.WorkspaceTab, need int) {
	if t == nil || a.Deps.Query == nil || t.Handle == "" || t.Fetching.Peek() || len(t.Rows.Peek()) >= need {
		return
	}
	handle := t.Handle
	page, size := t.Page.Peek(), t.PageSize.Peek()
	loaded := len(t.Rows.Peek())
	total, truncated := t.Total.Peek(), t.Truncated.Peek()
	ctx, cancel := context.WithCancel(context.Background())
	t.FetchCancel = cancel
	t.Fetching.Set(true)
	query := a.Deps.Query
	go func() {
		var added [][]any
		done := false
		for loaded+len(added) < need {
			batch, err := query.FetchMore(ctx, handle, 1000)
			if err != nil {
				break
			}
			added = append(added, batch.Rows...)
			total, truncated = batch.RowsTotal, batch.Truncated
			if batch.Done {
				done = true
				break
			}
		}
		canceled := ctx.Err() != nil
		post(a, func() {
			t.FetchCancel = nil
			t.Fetching.Set(false)
			if canceled {
				return
			}
			if len(added) > 0 {
				start := len(t.Rows.Peek())
				t.Rows.Set(append(t.Rows.Peek(), rowsFrom(start, added)...))
			}
			t.Total.Set(total)
			t.Truncated.Set(truncated)
			if done {
				t.Handle = ""
				t.More.Set(false)
			}
			// A page past the last one (because the result ended sooner)
			// falls back to the last page holding rows.
			if size > 0 {
				maxPage := (len(t.Rows.Peek()) + size - 1) / size
				if maxPage < 1 {
					maxPage = 1
				}
				if page > maxPage {
					t.Page.Set(maxPage)
					t.PageText.Set(strconv.Itoa(maxPage))
				}
			}
		})
	}()
}

// countResultRows asks the server for the exact size of the last SELECT, so
// the pager can show a total and the last page.
func countResultRows(a *core.App, t *wtab.WorkspaceTab) {
	if t == nil || a.Deps.Query == nil || t.Counting.Peek() || t.LastSQL.Peek() == "" {
		return
	}
	sql := t.LastSQL.Peek()
	connID, db, schema := t.ConnID, t.Db, t.Schema
	t.Counting.Set(true)
	query := a.Deps.Query
	go func() {
		n, err := query.CountQuery(context.Background(), connID, sql, services.QueryOptions{
			DefaultDatabase: db, DefaultSchema: schema,
		})
		post(a, func() {
			t.Counting.Set(false)
			if err != nil {
				toastError(a, locales.WorkspaceCountFailed(err.Error()))
				return
			}
			t.ExactTotal.Set(n)
			if size := t.PageSize.Peek(); size > 0 && int64(t.Page.Peek()*size) > n {
				last := int((n + int64(size) - 1) / int64(size))
				if last < 1 {
					last = 1
				}
				goResultPage(a, t, last)
			}
		})
	}()
}
