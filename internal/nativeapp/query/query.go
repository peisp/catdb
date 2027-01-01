package query

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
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
	QueryDone
	queryError
	queryCanceled
)

const (
	queryMaxRows = 50000
	// queryDrainBatch is the legacy drain batch: the whole result set is read
	// after the first batch so the footer can page it like the Wails app did.
	queryDrainBatch = 2000
)

// VisibleTabs is the tab bar's list: the selected connection's tabs. It reads
// signals, so a For over it follows changes.
func VisibleTabs(a *core.App) []*wtab.WorkspaceTab {
	conn, ok := a.M.Selected()
	if !ok {
		return nil
	}
	return core.TabsForConn(a, conn.ID)
}

// RestoreActiveTab picks the connection's last active tab, else its first.
func RestoreActiveTab(a *core.App, connID string) {
	tabs := core.TabsForConn(a, connID)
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

// NewQueryForSelected opens an empty query tab for the selected connection.
func NewQueryForSelected(a *core.App) {
	conn, ok := a.M.Selected()
	if !ok {
		return
	}
	db, schema := core.TreeScope(a)
	NewQueryTab(a, conn.ID, "", "", db, schema, "", "")
}

// OpenLaunchFile opens a -f script in a query tab, against the current
// connection when one is selected.
func OpenLaunchFile(a *core.App, path string) {
	data, err := os.ReadFile(path)
	if err != nil {
		core.ToastError(a, locales.LaunchFileFailed(filepath.Base(path), err.Error()))
		return
	}
	connID := ""
	if conn, ok := a.M.Selected(); ok {
		connID = conn.ID
	}
	db, schema := core.TreeScope(a)
	NewQueryTab(a, connID, string(data), filepath.Base(path), db, schema, "", "")
}

// --- running queries ---------------------------------------------------------

func RunActiveQuery(a *core.App, selectionOnly bool) {
	RunQuery(a, core.ActiveTab(a), selectionOnly)
}

func RunQuery(a *core.App, t *wtab.WorkspaceTab, selectionOnly bool) {
	if t == nil || t.Kind != wtab.TabQuery || a.Deps.Query == nil {
		return
	}
	if t.Status.Peek() == int(queryRunning) {
		return
	}
	dismissCompletion(t)
	sql := t.Buffer.String()
	if selectionOnly {
		if sel := t.State.SelectedText(); strings.TrimSpace(sel) != "" {
			sql = sel
		}
	}
	if strings.TrimSpace(sql) == "" {
		stopQuery(a, t)
		t.Status.Set(int(queryError))
		t.Message.Set(locales.WorkspaceSqlEmpty())
		return
	}
	if needsConnect(a, t.ConnID) {
		promptConnectRun(a, t, false, selectionOnly)
		return
	}
	stopQuery(a, t)
	gen := t.RunSeq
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
	// Page size and its label persist across runs, as the legacy result grid
	// kept the user's choice; a new tab is born at 500.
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
		core.Post(a, func() {
			if t.RunSeq != gen {
				cancel()
				return
			}
			if canceled {
				t.Cancel = nil
				t.Status.Set(int(queryCanceled))
				t.Message.Set(locales.WorkspaceCanceled())
				cancel()
				return
			}
			if err != nil {
				t.Cancel = nil
				t.Status.Set(int(queryError))
				t.Message.Set(queryErrorText(err.Error()))
				cancel()
				return
			}
			ApplyRunResult(a, t, res)
			t.Status.Set(int(QueryDone))
			if res.IsResultSet && res.Handle != "" && !res.Done && !res.Truncated {
				// The first batch is on screen; load the rest of the result
				// in the background like the legacy editor did. The user can
				// still page through the rows already loaded.
				t.Fetching.Set(true)
				t.More.Set(true)
				go drainResultRows(a, t, gen, ctx, cancel, res.Handle)
				if t.TxnID == "" {
					startResultCount(a, t, gen, ctx)
				}
				return
			}
			t.Cancel = nil
			cancel()
		})
	}()
}

// ExplainQuery runs the driver's EXPLAIN for the selected text (or the whole
// buffer) and shows the plan in the result grid.
func ExplainQuery(a *core.App, t *wtab.WorkspaceTab) {
	if t == nil || t.Kind != wtab.TabQuery || a.Deps.Query == nil || t.Status.Peek() == int(queryRunning) {
		return
	}
	dismissCompletion(t)
	sql := t.Buffer.String()
	if sel := t.State.SelectedText(); strings.TrimSpace(sel) != "" {
		sql = sel
	}
	if strings.TrimSpace(sql) == "" {
		stopQuery(a, t)
		t.Status.Set(int(queryError))
		t.Message.Set(locales.WorkspaceSqlEmpty())
		return
	}
	if needsConnect(a, t.ConnID) {
		promptConnectRun(a, t, true, false)
		return
	}
	stopQuery(a, t)
	gen := t.RunSeq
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
	// Page size persists across runs; only the page returns to the first.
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
		core.Post(a, func() {
			if t.RunSeq != gen {
				cancel()
				return
			}
			t.Cancel = nil
			if canceled {
				t.Status.Set(int(queryCanceled))
				t.Message.Set(locales.WorkspaceCanceled())
				cancel()
				return
			}
			if err != nil {
				t.Status.Set(int(queryError))
				t.Message.Set(queryErrorText(err.Error()))
				cancel()
				return
			}
			ApplyRunResult(a, t, res)
			t.Status.Set(int(QueryDone))
			cancel()
		})
	}()
}

// FormatQuery rewrites the tab's SQL with the local pretty-printer. The
// formatter never rejects a statement; strings and comments are preserved.
func FormatQuery(a *core.App, t *wtab.WorkspaceTab) {
	if t == nil || t.Buffer == nil {
		return
	}
	sql := t.Buffer.String()
	if strings.TrimSpace(sql) == "" {
		core.Toast(a, locales.WorkspaceSqlEmpty())
		return
	}
	out := sqlformat.Format(sql)
	if out == "" || out == sql {
		return
	}
	t.Buffer.Edit(editor.Edit{Start: 0, End: len(sql), Text: out})
}

// BeginTransaction switches a query tab to a manual transaction: later
// statements run on the same physical connection until Commit/Rollback.
func BeginTransaction(a *core.App, t *wtab.WorkspaceTab) {
	if t == nil || a.Deps.Query == nil || t.TxBusy.Peek() || t.TxnID != "" ||
		t.Status.Peek() == int(queryRunning) {
		return
	}
	t.TxBusy.Set(true)
	connID, db := t.ConnID, t.Db
	go func() {
		id, err := a.Deps.Query.BeginTransaction(context.Background(), connID, db)
		core.Post(a, func() {
			t.TxBusy.Set(false)
			if err != nil {
				core.ToastError(a, locales.WorkspaceTxFailed(err.Error()))
				return
			}
			t.TxnID = id
			t.TxOn.Set(true)
			core.Toast(a, locales.WorkspaceTxStarted())
		})
	}()
}

func CommitTransaction(a *core.App, t *wtab.WorkspaceTab) {
	if t == nil || a.Deps.Query == nil || t.TxBusy.Peek() || t.TxnID == "" ||
		t.Status.Peek() == int(queryRunning) {
		return
	}
	t.TxBusy.Set(true)
	id := t.TxnID
	go func() {
		err := a.Deps.Query.CommitTransaction(context.Background(), id)
		core.Post(a, func() {
			t.TxBusy.Set(false)
			if err != nil {
				core.ToastError(a, locales.WorkspaceTxFailed(err.Error()))
				return
			}
			t.TxnID = ""
			t.TxOn.Set(false)
			core.Toast(a, locales.WorkspaceCommitted())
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
		core.Post(a, func() {
			t.TxBusy.Set(false)
			if err != nil {
				core.ToastError(a, locales.WorkspaceTxFailed(err.Error()))
				return
			}
			t.TxnID = ""
			t.TxOn.Set(false)
			core.Toast(a, locales.WorkspaceRolledBack())
		})
	}()
}

func ApplyRunResult(a *core.App, t *wtab.WorkspaceTab, res services.QueryRunResult) {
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

// drainResultRows reads the rest of a result set in the background, showing
// rows as they arrive. The legacy SQL editor loaded the whole result up front
// and paged it in the footer; this is the same flow, one bounded batch at a
// time. A user cancel turns the result into the canceled state, while a new
// run or a closed tab invalidates the old drain through RunSeq.
func drainResultRows(a *core.App, t *wtab.WorkspaceTab, gen int, ctx context.Context, cancel context.CancelFunc, handle string) {
	stop := func(canceled bool, msg string) {
		// The service closes the handle itself on a clean end; closing again
		// is idempotent, and after a cancel it releases the server-side stream.
		_ = a.Deps.Query.Close(context.Background(), handle)
		cancel()
		core.Post(a, func() {
			if t.RunSeq != gen {
				return
			}
			t.Fetching.Set(false)
			t.More.Set(false)
			t.Handle = ""
			t.Cancel = nil
			if canceled {
				t.Status.Set(int(queryCanceled))
				t.Message.Set(locales.WorkspaceCanceled())
			} else if msg != "" {
				t.Status.Set(int(queryError))
				t.Message.Set(queryErrorText(msg))
			}
		})
	}
	for {
		if ctx.Err() != nil {
			stop(true, "")
			return
		}
		batch, err := a.Deps.Query.FetchMore(ctx, handle, queryDrainBatch)
		if err != nil {
			if ctx.Err() != nil {
				stop(true, "")
			} else {
				stop(false, err.Error())
			}
			return
		}
		rows, total, truncated := batch.Rows, batch.RowsTotal, batch.Truncated
		done := batch.Done || batch.Truncated
		core.Post(a, func() {
			if t.RunSeq != gen {
				return
			}
			if len(rows) > 0 {
				start := len(t.Rows.Peek())
				t.Rows.Set(append(t.Rows.Peek(), rowsFrom(start, rows)...))
			}
			t.Total.Set(total)
			t.Truncated.Set(truncated)
			if done {
				t.Handle = ""
				t.More.Set(false)
				t.Fetching.Set(false)
				t.Cancel = nil
			}
		})
		if done {
			cancel()
			return
		}
	}
}

// startResultCount asks the server for the exact size of the statement while
// the rows drain, so the status can show "loaded / total" like the legacy
// editor did. It never runs inside a manual transaction: the count uses a
// pooled connection and would not see uncommitted rows.
func startResultCount(a *core.App, t *wtab.WorkspaceTab, gen int, ctx context.Context) {
	if t == nil || a.Deps.Query == nil || t.LastSQL.Peek() == "" || t.TxnID != "" {
		return
	}
	sql := t.LastSQL.Peek()
	connID, db, schema := t.ConnID, t.Db, t.Schema
	query := a.Deps.Query
	go func() {
		n, err := query.CountQuery(ctx, connID, sql, services.QueryOptions{
			DefaultDatabase: db, DefaultSchema: schema,
		})
		if err != nil {
			return
		}
		core.Post(a, func() {
			if t.RunSeq != gen {
				return
			}
			if t.More.Peek() || t.Fetching.Peek() {
				t.ExactTotal.Set(n)
			}
		})
	}()
}

var (
	// MySQL's go-sql-driver reports "Error 1046 (3D000): No database
	// selected"; pgx reports "ERROR: … (SQLSTATE 42P01)".
	mysqlErrorPattern = regexp.MustCompile(`(?s)^Error (\d+) \(([0-9A-Z]{5})\): (.*)$`)
	pgErrorPattern    = regexp.MustCompile(`(?s)^(?:ERROR|FATAL|PANIC): (.*) \(SQLSTATE ([0-9A-Z]{5})\)$`)
)

// queryErrorParts splits a driver error into the message the result pane
// shows and the driver's code shown beside its title. An error in another
// format stays whole and has no code.
func queryErrorParts(msg string) (text, code string) {
	if m := mysqlErrorPattern.FindStringSubmatch(msg); m != nil {
		return m[3], m[1] + " · " + m[2]
	}
	if m := pgErrorPattern.FindStringSubmatch(msg); m != nil {
		return m[1], m[2]
	}
	return msg, ""
}

func queryErrorCode(msg string) string {
	_, code := queryErrorParts(msg)
	return code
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

func CancelActiveQuery(a *core.App) {
	cancelQueryWork(a, core.ActiveTab(a))
}

// cancelQueryWork stops a tab's running query and any in-flight fetch.
func cancelQueryWork(a *core.App, t *wtab.WorkspaceTab) {
	if t == nil {
		return
	}
	if t.Cancel != nil {
		t.Cancel()
	}
}

// stopQuery cancels a running query and releases a streamed handle.
func stopQuery(a *core.App, t *wtab.WorkspaceTab) {
	if t == nil {
		return
	}
	// Invalidate any in-flight result fetch before the next run takes over.
	t.RunSeq++
	if t.Cancel != nil {
		t.Cancel()
		t.Cancel = nil
	}
	if t.Handle != "" && a.Deps.Query != nil {
		handle := t.Handle
		t.Handle = ""
		go func() { _ = a.Deps.Query.Close(context.Background(), handle) }()
	}
}

// --- tabs --------------------------------------------------------------------

// CloseOtherTabs closes every visible tab except keep, refusing when any of
// them has unsaved work (closing several tabs cannot show several dialogs).
func CloseOtherTabs(a *core.App, keep *wtab.WorkspaceTab) {
	closeTabsMatching(a, func(t *wtab.WorkspaceTab) bool { return t.Id != keep.Id })
}

// CloseTabsLeft closes the visible tabs before t.
func CloseTabsLeft(a *core.App, t *wtab.WorkspaceTab) {
	left := true
	closeTabsMatching(a, func(other *wtab.WorkspaceTab) bool {
		if other.Id == t.Id {
			left = false
			return false
		}
		return left
	})
}

// CloseTabsRight closes the visible tabs after t.
func CloseTabsRight(a *core.App, t *wtab.WorkspaceTab) {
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
	for _, tab := range VisibleTabs(a) {
		if !tab.Pinned && which(tab) {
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
		CloseTabNow(a, tab)
	}
}

// ConfirmBulkClose closes the tabs the sheet names, discarding their edits.
func ConfirmBulkClose(a *core.App, r *core.BulkCloseRequest) {
	if r == nil {
		return
	}
	a.BulkClose.Set(nil)
	for _, tab := range r.Tabs {
		if tab.Pinned {
			continue
		}
		CloseTabNow(a, tab)
	}
}

// CloseAllTabs closes every visible tab.
func CloseAllTabs(a *core.App) {
	closeTabsMatching(a, func(*wtab.WorkspaceTab) bool { return true })
}

func RequestCloseTab(a *core.App, t *wtab.WorkspaceTab) {
	if t == nil || t.Pinned {
		return
	}
	if t.Dirty() {
		a.CloseTab.Set(t)
		return
	}
	CloseTabNow(a, t)
}

func CloseTabNow(a *core.App, t *wtab.WorkspaceTab) {
	if t == nil || t.Pinned {
		return
	}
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

// UnsavedTabCount is how many open tabs have edits the workspace snapshot
// does not preserve, for the window close guard: table tabs' pending changes.
// Query tabs are restored with their dirty state, so closing the window does
// not lose them, and each tab's close still asks before discarding its SQL.
func UnsavedTabCount(a *core.App) int {
	n := 0
	for _, t := range a.Tabs.Get() {
		if t.Kind == wtab.TabQuery {
			continue
		}
		if t.Dirty() {
			n++
		}
	}
	return n
}

// --- saved SQL ---------------------------------------------------------------

func SaveActiveQuery(a *core.App) {
	t := core.ActiveTab(a)
	if t == nil || t.Kind != wtab.TabQuery {
		return
	}
	if t.SavedID != "" {
		SaveQueryAs(a, t, t.SavedName)
		return
	}
	a.SaveSQL.Set(t)
}

func SaveQueryAs(a *core.App, t *wtab.WorkspaceTab, name string) bool {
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
		core.ToastError(a, locales.WorkspaceSaveFailed(err.Error()))
		return false
	}
	t.SavedID = saved.ID
	t.SavedName = saved.Name
	t.Title.Set(saved.Name)
	t.Buffer.MarkSaved()
	t.SavedSQL = t.Buffer.String()
	t.DirtyRev.Update(func(v int) int { return v + 1 })
	a.Tabs.Set(append([]*wtab.WorkspaceTab(nil), a.Tabs.Peek()...))
	a.SaveSQL.Set(nil)
	core.Toast(a, locales.CommonSaved())
	reloadQueriesTree(a, t.ConnID, t.Db, t.Schema)
	if a.SaveThenClose == t {
		a.SaveThenClose = nil
		CloseTabNow(a, t)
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
	node := t.Find("grp:q:" + core.NodeScope(db, schema))
	if node != nil && node.Loaded {
		a.Actions.ReloadNode(node)
	}
}

// --- opening objects from the tree ------------------------------------------

// OpenPreviewQuery opens a query tab with a paginated SELECT for a table.
func OpenPreviewQuery(a *core.App, n *core.TreeNode) {
	if n == nil || a.Tree == nil || a.Deps.Query == nil {
		return
	}
	connID, db, schema, table := a.Tree.ConnID, n.Db, n.Schema, n.Table
	go func() {
		sql, err := a.Deps.Query.PreviewTableSQL(context.Background(), connID, db, schema, table, 200)
		core.Post(a, func() {
			if err != nil {
				core.ToastError(a, err.Error())
				return
			}
			t := NewQueryTab(a, connID, sql, table, db, schema, "", "")
			RunQuery(a, t, false)
		})
	}()
}

// OpenSavedQuery opens a saved query in a tab, keeping its identity for save.
func OpenSavedQuery(a *core.App, n *core.TreeNode) {
	if n == nil || a.Tree == nil {
		return
	}
	// A saved query opens once: its tab keeps the identity so a second open
	// focuses it instead of editing the same SQL in two places.
	for _, tab := range core.TabsForConn(a, a.Tree.ConnID) {
		if tab.Kind == wtab.TabQuery && tab.SavedID != "" && tab.SavedID == n.QueryID {
			core.ActivateTab(a, tab.Id)
			return
		}
	}
	NewQueryTab(a, a.Tree.ConnID, n.Sql, n.Label, n.Db, n.Schema, n.QueryID, n.Label)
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
		core.ToastError(a, locales.CommonSaveFailed(err.Error()))
		return
	}
	for _, tab := range core.TabsForConn(a, a.Tree.ConnID) {
		if tab.Kind == wtab.TabQuery && tab.SavedID == saved.ID {
			tab.SavedName = saved.Name
			tab.Title.Set(saved.Name)
		}
	}
	a.Tabs.Set(append([]*wtab.WorkspaceTab(nil), a.Tabs.Peek()...))
	a.SavedRename.Set(nil)
	core.Toast(a, locales.CommonSaved())
	reloadQueriesTree(a, a.Tree.ConnID, n.Db, n.Schema)
}

// deleteSavedQuery removes the tree's saved query; its open tabs keep their
// SQL but lose the link, so saving one later creates a new entry.
func deleteSavedQuery(a *core.App, n *core.TreeNode) {
	if n == nil || a.Deps.SavedQueries == nil {
		return
	}
	if err := a.Deps.SavedQueries.Delete(context.Background(), n.QueryID); err != nil {
		core.ToastError(a, locales.CommonDeleteFailed(err.Error()))
		return
	}
	for _, tab := range core.TabsForConn(a, a.Tree.ConnID) {
		if tab.Kind == wtab.TabQuery && tab.SavedID == n.QueryID {
			tab.SavedID = ""
			tab.SavedName = ""
		}
	}
	a.Tabs.Set(append([]*wtab.WorkspaceTab(nil), a.Tabs.Peek()...))
	a.SavedDelete.Set(nil)
	core.Toast(a, locales.CommonDeleted())
	reloadQueriesTree(a, a.Tree.ConnID, n.Db, n.Schema)
}

// NamespaceOptions lists the connection's databases for a query tab's
// namespace picker.
func NamespaceOptions(a *core.App, t *wtab.WorkspaceTab) []string {
	var out []string
	seen := map[string]bool{}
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

// pickDefaultNamespace gives a query tab without a database the one its
// connection profile opens when the picker offers it, otherwise the
// picker's first database. The picker has no "default database" entry to
// stand for a tab that names none.
func pickDefaultNamespace(a *core.App, t *wtab.WorkspaceTab) bool {
	if t == nil || t.Db != "" {
		return false
	}
	opts := NamespaceOptions(a, t)
	if len(opts) == 0 {
		return false
	}
	db := opts[0]
	if a.M != nil {
		if conn, ok := a.M.Lookup(t.ConnID); ok && conn.Database != "" && slices.Contains(opts, conn.Database) {
			db = conn.Database
		}
	}
	t.Db = db
	t.NsPick.Set(db)
	return true
}

// loadNamespaceOptions reads the connection's databases once, so the picker
// does not depend on the object tree having loaded.
func loadNamespaceOptions(a *core.App, t *wtab.WorkspaceTab) {
	if a.Deps.Metadata == nil || t == nil || t.ConnID == "" || !a.M.Live.PeekHas(t.ConnID) {
		return
	}
	meta, connID := a.Deps.Metadata, t.ConnID
	go func() {
		dbs, err := meta.ListDatabases(context.Background(), connID)
		if err != nil {
			return
		}
		core.Post(a, func() {
			t.NsOptions.Set(dbs)
			if pickDefaultNamespace(a, t) {
				loadNamespaceSchemas(a, t)
				loadCompletionTables(a, t)
			}
		})
	}()
}

// loadNamespaceSchemas reads the schemas of the tab's database for drivers
// with a schema level; other drivers leave the second picker hidden.
func loadNamespaceSchemas(a *core.App, t *wtab.WorkspaceTab) {
	if a.Deps.Metadata == nil || t == nil || t.ConnID == "" || !a.M.Live.PeekHas(t.ConnID) {
		return
	}
	if t.Db == "" || !core.DriverCaps(a, t.ConnID).Schemas {
		t.NsSchemas.Set(nil)
		t.NsSchemaPick.Set(locales.WorkspaceDefaultSchema())
		return
	}
	meta, connID, db := a.Deps.Metadata, t.ConnID, t.Db
	go func() {
		schemas, err := meta.ListSchemas(context.Background(), connID, db)
		if err != nil {
			return
		}
		core.Post(a, func() {
			if t.Db == db {
				t.NsSchemas.Set(schemas)
			}
		})
	}()
}

// LoadTabMetadata reads the namespace lists and completion tables for every
// query tab of a connection that just became live. Restored tabs wait for
// the connection instead of opening it in the background.
func LoadTabMetadata(a *core.App, connID string) {
	if a == nil || a.Deps.Metadata == nil {
		return
	}
	for _, t := range core.TabsForConn(a, connID) {
		if t.Kind != wtab.TabQuery {
			continue
		}
		loadNamespaceOptions(a, t)
		loadNamespaceSchemas(a, t)
		loadCompletionTables(a, t)
	}
}

// SchemaOptions is the schema picker's list, "default" first.
func SchemaOptions(a *core.App, t *wtab.WorkspaceTab) []string {
	out := []string{locales.WorkspaceDefaultSchema()}
	return append(out, t.NsSchemas.Get()...)
}

// PickNamespace applies the database the user picked and loads its schemas
// and completion tables.
func PickNamespace(a *core.App, t *wtab.WorkspaceTab) {
	label := t.NsPick.Peek()
	if label == "" {
		return
	}
	t.Db, t.Schema = label, ""
	t.NsSchemas.Set(nil)
	t.NsSchemaPick.Set(locales.WorkspaceDefaultSchema())
	loadNamespaceSchemas(a, t)
	loadCompletionTables(a, t)
}

// PickNamespaceSchema applies the chosen schema of the tab's database.
func PickNamespaceSchema(a *core.App, t *wtab.WorkspaceTab) {
	label := t.NsSchemaPick.Peek()
	if label == locales.WorkspaceDefaultSchema() {
		t.Schema = ""
	} else {
		t.Schema = label
	}
	loadCompletionTables(a, t)
}

// SavedQueryDialogs renames and deletes saved queries opened from the tree.
func SavedQueryDialogs(a *core.App) {
	ui.DialogFor(a.SavedRename, func(n *core.TreeNode, panel ui.Element) {
		panel.Style(s.Width(400))
		name := ui.NewSignal(n.Label)
		close := func() { a.SavedRename.Set(nil) }
		save := func() { renameSavedQuery(a, n, name.Peek()) }
		ui.Column().Style(widgets.Gap(12)).Children(func() {
			ui.Text(locales.SavedQueryRenameTitle()).Style(widgets.DialogTitle)
			input := ui.TextInput(name).Placeholder(locales.SavedQueryName()).OnSubmit(save).
				Label(locales.SavedQueryName())
			input.Focus()
			ui.Row().Style(widgets.DialogActions).Children(func() {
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
			ui.Text(locales.SavedQueryDeleteTitle()).Style(widgets.DialogTitle)
			ui.Text(locales.SavedQueryDeleteConfirm(n.Label)).Style(widgets.WelcomeHint)
			ui.Row().Style(widgets.DialogActions).Children(func() {
				ui.Button(locales.CommonCancel()).OnClick(close)
				ui.Button(locales.CommonDelete()).Style(widgets.DangerAction).OnClick(func() {
					deleteSavedQuery(a, n)
				})
			})
		})
	})
}

// NewQueryAt opens an empty query tab anchored to a database/schema, for the
// object tree's New Query actions.
func NewQueryAt(a *core.App, connID, db, schema string) {
	if connID == "" {
		return
	}
	NewQueryTab(a, connID, "", "", db, schema, "", "")
}

// --- result paging -----------------------------------------------------------

// GoResultPage shows page n, clamped to the pages the loaded rows fill. The
// result set drains in the background, so paging itself never reads the
// server.
func GoResultPage(a *core.App, t *wtab.WorkspaceTab, n int) {
	if t == nil || n < 1 || t.PageSize.Peek() == wtab.TableAllRows {
		return
	}
	size := t.PageSize.Peek()
	if size <= 0 {
		return
	}
	last := (len(t.Rows.Peek()) + size - 1) / size
	if last < 1 {
		last = 1
	}
	if n > last {
		n = last
	}
	t.Page.Set(n)
	t.PageText.Set(strconv.Itoa(n))
	t.Picked.Clear()
	t.Cells.Set(ui.ColumnRange{})
	t.ColPick.Set("")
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
}

// CountResultRows asks the server for the exact size of the last SELECT, so
// the pager can show a total and the last page.
func CountResultRows(a *core.App, t *wtab.WorkspaceTab) {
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
		core.Post(a, func() {
			t.Counting.Set(false)
			if err != nil {
				core.ToastError(a, locales.WorkspaceCountFailed(err.Error()))
				return
			}
			t.ExactTotal.Set(n)
			if size := t.PageSize.Peek(); size > 0 && int64(t.Page.Peek()*size) > n {
				last := int((n + int64(size) - 1) / int64(size))
				if last < 1 {
					last = 1
				}
				GoResultPage(a, t, last)
			}
		})
	}()
}

func NewQueryTab(a *core.App, connID, sql, title, db, schema, savedID, savedName string) *wtab.WorkspaceTab {
	return newQueryTab(a, connID, sql, sql, title, db, schema, savedID, savedName)
}

// RestoreQueryTab rebuilds a query tab from the workspace snapshot. savedSQL
// is the text the tab was last saved with: when sql differs, the tab comes
// back dirty and closing it still asks to save or discard.
func RestoreQueryTab(a *core.App, connID, sql, savedSQL, title, db, schema, savedID, savedName string) *wtab.WorkspaceTab {
	return newQueryTab(a, connID, sql, savedSQL, title, db, schema, savedID, savedName)
}

func newQueryTab(a *core.App, connID, sql, savedSQL, title, db, schema, savedID, savedName string) *wtab.WorkspaceTab {
	a.TabSeq++
	buf := editor.NewBuffer(savedSQL)
	buf.SetLanguage(editor.LanguageFor("query.sql"))
	buf.MarkSaved()
	if sql != savedSQL {
		// Restore the draft text against the saved baseline, outside undo:
		// the tab is dirty, but Undo must not walk back into a text the
		// user never typed in this session.
		buf.EditRemote(editor.Edit{Start: 0, End: len(savedSQL), Text: sql})
	}
	st := &editor.State{
		Buffer:      buf,
		Placeholder: locales.WorkspaceSqlPlaceholder(),
		// The SQL editor scrolls only when the statement is taller than the
		// pane. MyGo otherwise scrolls past the last line, which puts a
		// scrollbar on a three-line statement in a tall editor.
		NoScrollPastEnd: true,
		// The editor's defaults make Cmd+Enter a newline; yield both run
		// shortcuts to the window.
		Bindings: []editor.Binding{
			{Mods: ui.Cmd, Key: ui.KeyEnter, Command: editor.NoCommand},
			{Mods: ui.Cmd | ui.Shift, Key: ui.KeyEnter, Command: editor.NoCommand},
		},
	}
	widgets.RefreshEditorCommands(st)
	if title == "" {
		n := 0
		for _, t := range core.TabsForConn(a, connID) {
			if t.Kind == wtab.TabQuery {
				n++
			}
		}
		title = locales.WorkspaceQueryN(strconv.Itoa(n + 1))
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
		SavedSQL:       savedSQL,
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
	tab.NsOptions = ui.NewSignalFunc[[]string](nil, func(a, b []string) bool { return reflect.DeepEqual(a, b) })
	tab.NsSchemas = ui.NewSignalFunc[[]string](nil, func(a, b []string) bool { return reflect.DeepEqual(a, b) })
	tab.NsSchemaPick = ui.NewSignal(locales.WorkspaceDefaultSchema())
	if tab.Schema != "" {
		tab.NsSchemaPick.Set(tab.Schema)
	}
	pickDefaultNamespace(a, tab)
	installCompletion(a, tab)
	loadNamespaceOptions(a, tab)
	loadNamespaceSchemas(a, tab)
	tabs := append(append([]*wtab.WorkspaceTab(nil), a.Tabs.Peek()...), tab)
	a.Tabs.Set(tabs)
	core.ActivateTab(a, tab.Id)
	return tab
}
