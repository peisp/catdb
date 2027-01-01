package tab

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"catdb/internal/core/schemadiff"
	"catdb/internal/dbdriver"
	"catdb/internal/services"
)

// The query workspace: one editor, one result set and one service handle per
// tab, kept across tab switches.
type tabKind uint8

type QueryRow struct {
	Index int
	Cells []any
}

type WorkspaceTab struct {
	Kind   tabKind
	Id     string
	ConnID string
	// Pinned marks the connection's table overview: it stays the first tab of
	// the workspace and is never closed or moved.
	Pinned bool
	Title  *ui.Signal[string]
	Db     string
	Schema string
	NsPick *ui.Signal[string]
	// nsOptions is the connection's database list, loaded from metadata so a
	// tab opened before the tree is ready still offers them; nsSchemas and
	// nsSchemaPick are the selected database's schemas.
	NsOptions    *ui.Signal[[]string]
	NsSchemas    *ui.Signal[[]string]
	NsSchemaPick *ui.Signal[string]

	Buffer *editor.Buffer
	State  *editor.State

	SavedID   string
	SavedName string
	// SavedSQL is the text the editor was last saved with. A restored tab
	// whose buffer differs from it is dirty again, as it was before closing.
	SavedSQL string

	Status    *ui.Signal[int]
	Message   *ui.Signal[string]
	Elapsed   *ui.Signal[int64]
	LastSQL   *ui.Signal[string]
	StmtCount *ui.Signal[int]
	InsertID  *ui.Signal[int64]
	Columns   *ui.Signal[[]dbdriver.ColumnMeta]
	Rows      *ui.Signal[[]QueryRow]
	Total     *ui.Signal[int]
	// page, pageSize and sizeName page the loaded rows; exactTotal is -1
	// until Count rows asks the server.
	Page       *ui.Signal[int]
	PageText   *ui.Signal[string]
	PageSize   *ui.Signal[int]
	SizeName   *ui.Signal[string]
	ExactTotal *ui.Signal[int64]
	Counting   *ui.Signal[bool]
	Truncated  *ui.Signal[bool]
	More       *ui.Signal[bool]
	Affected   *ui.Signal[int64]
	IsResult   *ui.Signal[bool]
	Fetching   *ui.Signal[bool]
	Shape      *ui.Signal[int]
	// picked and cells are what the result grid has chosen: rows, and the
	// columns of the block (ui.CellSelect).
	Picked *ui.Set[int]
	Cells  *ui.Signal[ui.ColumnRange]
	// aligns keeps the columns the user placed themselves, for this result
	// only.
	Aligns *ui.Signal[map[string]s.Alignment]
	// layout keeps the column order of this result while it shows; the grid
	// rebuilds it as a column move ends, and its headers with it. colPick
	// names the column whose header was clicked.
	Layout  *ui.Signal[ui.TableLayout]
	ColPick *ui.Signal[string]
	// resultTable is the result grid made last, for its chosen columns.
	ResultTable *ui.TableElement[QueryRow, int]
	DirtyRev    *ui.Signal[int]

	EditTable      *services.TableRef
	EditDialect    dbdriver.Dialect
	EditPK         []string
	EditCells      map[string]*ResultCell
	EditKey        *ui.Signal[string]
	EditDraft      *ui.Signal[string]
	PendingRev     *ui.Signal[int]
	ResultApplying *ui.Signal[bool]
	Handle         string
	Cancel         context.CancelFunc
	// RunSeq identifies the query run that owns the result. A fetch that
	// finishes after another run starts (or the tab closes) must not touch
	// the tab's newer state.
	RunSeq int

	Completion *CompletionCatalog
	TxnID      string
	TxOn       *ui.Signal[bool]
	TxBusy     *ui.Signal[bool]

	// Table tabs keep their browsing and structure state here; a database's
	// overview tab keeps its table list.
	Table  *TableState
	Tables *TablesState
}

// Dirty reports whether the tab's SQL differs from what was last saved. It
// reads the editor version so bindings and effects follow edits.
func (t *WorkspaceTab) Dirty() bool {
	if t.Kind == TabTable {
		return t.Table != nil && t.Table.PendingCount() > 0
	}
	if t.Buffer == nil || t.State == nil {
		return false
	}
	t.State.Version()
	t.DirtyRev.Get()
	return t.Buffer.Modified()
}

// PageRows is the rows the result grid shows on the current page.
func (t *WorkspaceTab) PageRows() []QueryRow {
	rows := t.Rows.Get()
	size := t.PageSize.Get()
	if size <= 0 {
		return rows
	}
	start := (t.Page.Get() - 1) * size
	if start >= len(rows) {
		if len(rows) == 0 {
			return nil
		}
		start = ((len(rows) - 1) / size) * size
	}
	end := start + size
	if end > len(rows) {
		end = len(rows)
	}
	return rows[start:end]
}

// HasNextResultPage reports whether another page is already loaded. The
// legacy result grid paged the rows it had, and the query drains the whole
// result set right after the first batch, so the loaded rows decide.
func (t *WorkspaceTab) HasNextResultPage() bool {
	size := t.PageSize.Get()
	if size <= 0 {
		return false
	}
	return t.Page.Get()*size < len(t.Rows.Get())
}

// ResultCell is one cell of the query result being edited: the text typed and
// whether it differs from the value loaded.
type ResultCell struct {
	Row, Col int
	Text     *ui.Signal[string]
	Orig     any
	OrigText string
	Null     *ui.Signal[bool]
	// EmptyString marks an empty string typed over a loaded NULL, which a
	// result cell keeps apart from NULL as the table grid does.
	EmptyString *ui.Signal[bool]
	Meta        dbdriver.ColumnMeta
}

func (c *ResultCell) Dirty() bool {
	return c.Null.Get() && c.Orig != nil ||
		!c.Null.Get() && (c.Text.Get() != c.OrigText || c.EmptyString.Get())
}

// IsNull reports whether the cell now stands for SQL NULL: a pending NULL,
// or the NULL it was loaded with and no text typed over it.
func (c *ResultCell) IsNull() bool {
	if c.Null.Get() {
		return true
	}
	return c.Orig == nil && !c.Dirty()
}

// Value is the cell's current value, including an unsaved edit.
func (c *ResultCell) Value() any {
	if c.Null.Get() {
		return nil
	}
	if c.EmptyString.Get() {
		return ""
	}
	if !c.Dirty() {
		return c.Orig
	}
	return CoerceEditValue(c.Text.Get(), c.Meta)
}

// DisplayText is what the grid shows for the cell, including a pending edit.
func (c *ResultCell) DisplayText() string {
	if c.IsNull() {
		return "NULL"
	}
	if c.Dirty() {
		return GridPreview(c.Text.Get())
	}
	return GridText(c.Orig)
}

// CanEditResult reports whether the result can be edited in place: a single
// table with a primary key, every key column selected, and no manual
// transaction (the edit service runs on the pool).
func (t *WorkspaceTab) CanEditResult() bool {
	if t == nil || t.EditTable == nil || len(t.EditPK) == 0 || t.TxnID != "" {
		return false
	}
	cols := t.Columns.Peek()
	for _, key := range t.EditPK {
		found := false
		for _, c := range cols {
			if strings.EqualFold(c.Name, key) {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

// resultTableName renders the table the result edits target, following the
// driver's schema model: schema.table on Postgres, database.table elsewhere.
func (t *WorkspaceTab) resultTableName(dia dbdriver.Dialect) string {
	ref := t.EditTable
	if ref.SchemaLevel || ref.Schema != "" {
		return dbdriver.QualifyTable(dia, "", ref.Schema, ref.Table)
	}
	return dbdriver.QualifyTable(dia, ref.DB, "", ref.Table)
}

// ResultCellFor returns the cell state for row:col, creating it from v.
func (t *WorkspaceTab) ResultCellFor(row, col int, v any, meta dbdriver.ColumnMeta) *ResultCell {
	key := strconv.Itoa(row) + ":" + strconv.Itoa(col)
	if c, ok := t.EditCells[key]; ok {
		return c
	}
	if t.EditCells == nil {
		t.EditCells = map[string]*ResultCell{}
	}
	text := CellEditText(v)
	c := &ResultCell{
		Row: row, Col: col,
		Text:        ui.NewSignal(text),
		Orig:        v,
		OrigText:    text,
		Null:        ui.NewSignal(false),
		EmptyString: ui.NewSignal(false),
		Meta:        meta,
	}
	t.EditCells[key] = c
	return c
}

// ResultChanges lists the edited cells, in row then column order.
func (t *WorkspaceTab) ResultChanges() []CellChange {
	t.PendingRev.Get()
	var out []CellChange
	cols := t.Columns.Peek()
	for _, c := range t.EditCells {
		if c.Col < 0 || c.Col >= len(cols) || !c.Dirty() {
			continue
		}
		out = append(out, CellChange{Row: c.Row, col: c.Col, Column: cols[c.Col].Name, Value: c.Value()})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Row != out[j].Row {
			return out[i].Row < out[j].Row
		}
		return out[i].col < out[j].col
	})
	return out
}

// PendingResultCount is how many result cells changed.
func (t *WorkspaceTab) PendingResultCount() int {
	return len(t.ResultChanges())
}

// resultCopyRows returns the rows a copied statement takes: the rows chosen,
// or the row the menu opened on.
func (t *WorkspaceTab) resultCopyRows(row int) []int {
	rows := t.Picked.Keys()
	if len(rows) > 0 {
		sort.Ints(rows)
		return rows
	}
	if row >= 0 {
		return []int{row}
	}
	return nil
}

// resultCopyValue reads a result cell for a statement, with an unsaved edit.
func (t *WorkspaceTab) resultCopyValue(row, col int) any {
	if c, ok := t.EditCells[ResultCellKey(row, col)]; ok {
		return c.Value()
	}
	rows := t.Rows.Peek()
	if row >= 0 && row < len(rows) && col >= 0 && col < len(rows[row].Cells) {
		return rows[row].Cells[col]
	}
	return nil
}

// resultSQLRowsData renders the chosen rows' values for the result columns.
func (t *WorkspaceTab) resultSQLRowsData(row int) [][]any {
	rows := t.resultCopyRows(row)
	cols := t.Columns.Peek()
	out := make([][]any, 0, len(rows))
	for _, r := range rows {
		vals := make([]any, len(cols))
		for ci := range cols {
			vals[ci] = t.resultCopyValue(r, ci)
		}
		out = append(out, vals)
	}
	return out
}

// CanCopyResultInsert reports whether Copy as INSERT can render the result.
func (t *WorkspaceTab) CanCopyResultInsert(row int) bool {
	return t != nil && t.EditTable != nil && t.EditDialect != nil &&
		len(t.Columns.Peek()) > 0 && len(t.resultCopyRows(row)) > 0
}

// ResultInsertSQL renders the chosen rows as one multi-row INSERT.
func (t *WorkspaceTab) ResultInsertSQL(row int) string {
	dia := t.EditDialect
	cols := t.Columns.Peek()
	data := t.resultSQLRowsData(row)
	if dia == nil || t.EditTable == nil || len(cols) == 0 || len(data) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("INSERT INTO ")
	b.WriteString(t.resultTableName(dia))
	b.WriteString(" (")
	for i, c := range cols {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString(dia.QuoteIdentifier(c.Name))
	}
	b.WriteString(") VALUES\n")
	for i, vals := range data {
		if i > 0 {
			b.WriteString(",\n")
		}
		b.WriteString("(")
		for j, v := range vals {
			if j > 0 {
				b.WriteString(", ")
			}
			b.WriteString(sqlLiteralValue(dia, v))
		}
		b.WriteString(")")
	}
	b.WriteString(";")
	return b.String()
}

// CanCopyResultUpdate reports whether Copy as UPDATE can render the result:
// the primary key is known and a selected column is outside it.
func (t *WorkspaceTab) CanCopyResultUpdate(row int) bool {
	if t == nil || t.EditDialect == nil || t.EditTable == nil || len(t.EditPK) == 0 {
		return false
	}
	key := t.resultKeySet()
	cols := t.Columns.Peek()
	for _, c := range cols {
		if !key[strings.ToLower(c.Name)] {
			for _, r := range t.resultCopyRows(row) {
				if t.resultRowHasKey(r) {
					return true
				}
			}
			return false
		}
	}
	return false
}

// ResultUpdateSQL renders one UPDATE per row, excluding key columns from SET.
func (t *WorkspaceTab) ResultUpdateSQL(row int) string {
	dia := t.EditDialect
	cols := t.Columns.Peek()
	if dia == nil || t.EditTable == nil || len(t.EditPK) == 0 || len(cols) == 0 {
		return ""
	}
	key := t.resultKeySet()
	table := t.resultTableName(dia)
	var stmts []string
	for _, r := range t.resultCopyRows(row) {
		if !t.resultRowHasKey(r) {
			continue
		}
		var sets, wheres []string
		for ci, c := range cols {
			v := t.resultCopyValue(r, ci)
			if key[strings.ToLower(c.Name)] {
				wheres = append(wheres, dia.QuoteIdentifier(c.Name)+" = "+sqlLiteralValue(dia, v))
				continue
			}
			sets = append(sets, dia.QuoteIdentifier(c.Name)+" = "+sqlLiteralValue(dia, v))
		}
		if len(sets) == 0 {
			continue
		}
		stmts = append(stmts, "UPDATE "+table+" SET "+strings.Join(sets, ", ")+
			" WHERE "+strings.Join(wheres, " AND ")+";")
	}
	return strings.Join(stmts, "\n")
}

// resultRowHasKey reports whether a row holds every primary-key value.
func (t *WorkspaceTab) resultRowHasKey(row int) bool {
	cols := t.Columns.Peek()
	for _, name := range t.EditPK {
		ci := columnIndexByName(cols, name)
		if ci < 0 {
			return false
		}
		if t.resultCopyValue(row, ci) == nil {
			return false
		}
	}
	return true
}

// resultKeySet names the key columns, lowercased.
func (t *WorkspaceTab) resultKeySet() map[string]bool {
	set := map[string]bool{}
	for _, name := range t.EditPK {
		set[strings.ToLower(name)] = true
	}
	return set
}

// sqlCopyColumns returns the data columns Copy as INSERT / UPDATE takes: the
// columns chosen, or every column shown for whole rows.
func (t *TableState) sqlCopyColumns(all bool) []int {
	if all {
		cols, _ := t.VisibleColumns()
		return cols
	}
	return t.SelectedColumns()
}

// sqlCopyRows returns the rows those statements take: the rows chosen, or
// every row of the page for a column picked by its header.
func (t *TableState) sqlCopyRows() []int {
	br := t.Browse.Peek()
	if br == nil {
		return nil
	}
	if t.ColPick.Peek() != "" {
		rows := make([]int, len(br.Rows))
		for i := range rows {
			rows[i] = i
		}
		return rows
	}
	return t.PickedRows()
}

// keyColumns returns the columns Copy as UPDATE matches a row by: the
// primary key when the table has one, else the unique key the driver reported
// for the rows (one whose columns allow NULL too, skipped where a key value is
// NULL).
func (t *TableState) keyColumns() []string {
	br := t.Browse.Peek()
	if br == nil {
		return nil
	}
	if len(br.PrimaryKey) > 0 {
		return br.PrimaryKey
	}
	return t.RowKeys
}

// keySet names the key columns, lowercased to match the columns the grid
// lists.
func (t *TableState) keySet() map[string]bool {
	set := map[string]bool{}
	for _, name := range t.keyColumns() {
		set[strings.ToLower(name)] = true
	}
	return set
}

// CanCopyInsert reports whether Copy as INSERT has rows and columns to
// render.
func (t *TableState) CanCopyInsert(all bool) bool {
	return t.Dialect != nil && len(t.sqlCopyRows()) > 0 && len(t.sqlCopyColumns(all)) > 0
}

// CanCopyUpdate reports whether Copy as UPDATE can render a SET clause: the
// table has a key, and a chosen column outside it.
func (t *TableState) CanCopyUpdate(all bool) bool {
	br := t.Browse.Peek()
	keys := t.keyColumns()
	if br == nil || t.Dialect == nil || len(keys) == 0 || len(t.sqlCopyRows()) == 0 {
		return false
	}
	key := t.keySet()
	set := false
	for _, ci := range t.sqlCopyColumns(all) {
		if ci >= 0 && ci < len(br.Columns) && !key[strings.ToLower(br.Columns[ci].Name)] {
			set = true
			break
		}
	}
	if !set {
		return false
	}
	// A row whose key value is NULL identifies no row, so it renders no
	// statement.
	for _, r := range t.sqlCopyRows() {
		complete := true
		for _, name := range keys {
			ci := columnIndexByName(br.Columns, name)
			if ci < 0 || t.sqlValue(r, ci) == nil {
				complete = false
				break
			}
		}
		if complete {
			return true
		}
	}
	return false
}

// InsertSQL renders the rows as one multi-row INSERT with the chosen
// columns, as the clipboard shows it.
func (t *TableState) InsertSQL(all bool) string {
	br := t.Browse.Peek()
	dia := t.Dialect
	rows, cols := t.sqlCopyRows(), t.sqlCopyColumns(all)
	if br == nil || dia == nil || len(rows) == 0 || len(cols) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("INSERT INTO ")
	b.WriteString(dbdriver.QualifyTable(dia, t.Db, t.Schema, t.Table))
	b.WriteString(" (")
	for i, ci := range cols {
		if ci < 0 || ci >= len(br.Columns) {
			return ""
		}
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString(dia.QuoteIdentifier(br.Columns[ci].Name))
	}
	b.WriteString(") VALUES\n")
	for i, r := range rows {
		if i > 0 {
			b.WriteString(",\n")
		}
		b.WriteString("(")
		for j, ci := range cols {
			if j > 0 {
				b.WriteString(", ")
			}
			b.WriteString(t.sqlLiteral(dia, r, ci))
		}
		b.WriteString(")")
	}
	b.WriteString(";")
	return b.String()
}

// UpdateSQL renders one UPDATE per row, setting the chosen columns outside
// the row key and matching the row by every key column — the primary key when
// the table has one, else the unique key — however few of them the selection
// holds. A row whose key value is NULL identifies no row, so it is left out.
func (t *TableState) UpdateSQL(all bool) string {
	br := t.Browse.Peek()
	dia := t.Dialect
	keys := t.keyColumns()
	rows, cols := t.sqlCopyRows(), t.sqlCopyColumns(all)
	if br == nil || dia == nil || len(keys) == 0 || len(rows) == 0 || len(cols) == 0 {
		return ""
	}
	key := t.keySet()
	table := dbdriver.QualifyTable(dia, t.Db, t.Schema, t.Table)
	stmts := make([]string, 0, len(rows))
	for _, r := range rows {
		sets := make([]string, 0, len(cols))
		for _, ci := range cols {
			if ci < 0 || ci >= len(br.Columns) {
				continue
			}
			name := br.Columns[ci].Name
			if key[strings.ToLower(name)] {
				continue
			}
			sets = append(sets, dia.QuoteIdentifier(name)+" = "+t.sqlLiteral(dia, r, ci))
		}
		if len(sets) == 0 {
			continue
		}
		wheres := make([]string, 0, len(keys))
		skipped := false
		for _, name := range keys {
			ci := columnIndexByName(br.Columns, name)
			if ci < 0 || t.sqlValue(r, ci) == nil {
				skipped = true
				break
			}
			wheres = append(wheres, dia.QuoteIdentifier(name)+" = "+t.sqlLiteral(dia, r, ci))
		}
		if skipped || len(wheres) != len(keys) {
			continue
		}
		stmts = append(stmts, "UPDATE "+table+" SET "+strings.Join(sets, ", ")+
			" WHERE "+strings.Join(wheres, " AND ")+";")
	}
	return strings.Join(stmts, "\n")
}

// sqlValue reads a cell for a copied statement, with what the user typed into
// it when it was edited.
func (t *TableState) sqlValue(row, col int) any {
	br := t.Browse.Peek()
	var v any
	if br != nil && row >= 0 && row < len(br.Rows) && col >= 0 && col < len(br.Rows[row]) {
		v = br.Rows[row][col]
	}
	return t.cellValue(row, col+1, v)
}

// sqlLiteral renders a cell as a SQL literal of the table's driver.
func (t *TableState) sqlLiteral(dia dbdriver.Dialect, row, col int) string {
	return sqlLiteralOfValue(dia, t.sqlValue(row, col))
}

// SQLSuggestion is one completion: the word and what kind of word it is.
type SQLSuggestion struct {
	Word string
	Kind int
}

// SQLSuggestState is the completion of one input: whether its suggestions
// show, which they are, and the one Highlighted.
type SQLSuggestState struct {
	Open   *ui.Signal[bool]
	Items  *ui.Signal[[]SQLSuggestion]
	Active *ui.Signal[int]
	// justAccepted suppresses the refresh the accepted edit causes, so the
	// list does not spring back after a word is taken.
	JustAccepted bool
}

// TableState is one table tab: the data browser, its pending inline edits,
// pagination and filters, and the read-only structure view.
type TableState struct {
	Tab    *WorkspaceTab
	ConnID string
	Db     string
	Schema string
	Table  string
	IsView bool

	// dialect quotes the identifiers and literals of the statements the grid
	// copies (INSERT / UPDATE); nil until the driver's is loaded. rowKeys is
	// the key those statements match rows by when the table has no primary
	// key: a unique key, even one whose columns allow NULL.
	Dialect      dbdriver.Dialect
	RowKeys      []string
	RowKeysAsked bool

	Mode *ui.Signal[int] // 0 data, 1 structure

	Page     *ui.Signal[int]
	PageText *ui.Signal[string]
	PageSize *ui.Signal[int]
	SizeName *ui.Signal[string]
	Where    *ui.Signal[string]
	OrderBy  *ui.Signal[string]
	// FilterSplit is the WHERE area's share of the filter bar, from 0 to
	// 100; the divider between it and ORDER BY drags it left and right.
	FilterSplit *ui.Signal[float32]
	// filterErr is what the last filter apply failed on, shown under the
	// filter bar while the rows stay; history keeps the table's recent
	// WHERE / ORDER BY pairs, newest first.
	FilterErr *ui.Signal[string]
	History   *ui.Signal[[]TableFilterEntry]
	// The WHERE and ORDER BY inputs' completions.
	WhereSuggest *SQLSuggestState
	OrderSuggest *SQLSuggestState

	Browse   *ui.Signal[*services.BrowseResult]
	Loading  *ui.Signal[bool]
	Err      *ui.Signal[string]
	Total    *ui.Signal[int64] // -1 until counted
	Counting *ui.Signal[bool]
	Selected *ui.Signal[int]
	Picked   *ui.Set[int]
	// block is the block of the grid chosen (ui.CellSelect); tableEl is the
	// grid made last, for its chosen columns.
	Block   *ui.Signal[ui.ColumnRange]
	TableEl *ui.TableElement[BrowseRow, int]
	// ColumnCells holds, per data column, the cells the grid built last: the
	// drawer scrolls one into view when its column is chosen.
	ColumnCells map[int][]GridCellRef
	// sort orders the query (SELECT … ORDER BY), which a click on a column's
	// header asks for, in priority order; appliedSort is the order the query
	// shows.
	Sort        *ui.Signal[[]ui.SortOrder]
	AppliedSort []ui.SortOrder
	// appliedWhere is the WHERE the rows shown were loaded with; the count
	// uses it rather than the text typed but not applied.
	AppliedWhere string
	// layout keeps the columns as the user arranged them: their order and
	// widths; hidden names the columns the user hid, and aligns those the
	// user placed themselves. All are saved per table in the settings.
	// colPick names the column whose header was clicked, highlighted apart
	// from the cells CellSelect chooses.
	Layout      *ui.Signal[ui.TableLayout]
	Hidden      *ui.Signal[[]string]
	Aligns      *ui.Signal[map[string]s.Alignment]
	ColPick     *ui.Signal[string]
	ColumnsOpen *ui.Signal[bool]
	ColSearch   *ui.Signal[string]
	LayoutKey   string
	SavedLayout GridLayout

	GridRev    *ui.Signal[int]
	PendingRev *ui.Signal[int]
	EditKey    *ui.Signal[string]
	EditDraft  *ui.Signal[string]
	Cells      map[string]*TableCell
	CellsRev   *ui.Signal[int]

	Applying *ui.Signal[bool]
	// NewRow marks an insert row drafted at the end of the grid, edited
	// inline and saved with the table's changes.
	NewRow *ui.Signal[bool]
	Dml    *ui.Signal[string]

	Deleted map[int]bool

	// creating marks a "new table" tab: no data, only the structure draft.
	Creating bool
	Name     *ui.Signal[string]

	Structure     *ui.Signal[*services.TableSummary]
	Ddl           *ui.Signal[string]
	DDLOpen       *ui.Signal[bool]
	DDLErr        *ui.Signal[string]
	StructLoading *ui.Signal[bool]
	StructErr     *ui.Signal[string]
	StructLoaded  *ui.Signal[bool]

	// Structure editing: the direct-edit draft, its live SQL plan and the
	// applying state.
	EditingCols *ui.Signal[bool]
	// resumeDraft holds the other sections' drafts while a section is
	// applied and the structure reloads.
	ResumeDraft *StructureResume
	EditTab     *ui.Signal[int]
	DraftCols   *ui.Signal[[]DraftColumn]
	DraftIdx    *ui.Signal[[]DraftIndex]
	DraftFKs    *ui.Signal[[]DraftFK]
	// ColsLayout and FKsLayout keep the user's column widths while the
	// structure editor's sections are switched.
	ColsLayout *ui.Signal[ui.TableLayout]
	FKsLayout  *ui.Signal[ui.TableLayout]
	OptEngine  *ui.Signal[string]
	OptCharset *ui.Signal[string]
	OptCollate *ui.Signal[string]
	OptComment *ui.Signal[string]
	ColSeq     int
	IdxSeq     int
	FKSeq      int
	Planning   *ui.Signal[bool]
	Altering   *ui.Signal[bool]
	// StructurePlan is the live diff of the edit table; CreateSQL holds the
	// CREATE TABLE shown while a new table is being drafted.
	StructurePlan *ui.Signal[*services.AlterPlanResult]
	CreateSQL     *ui.Signal[string]
	PlanErr       *ui.Signal[string]
	// StructureSQLSplit is the editor's share of the structure page above the
	// live SQL panel.
	StructureSQLSplit *ui.Signal[float32]
	// IndexSel is the index row the master-detail editor shows; IndexSplit
	// is the list's share of the editor.
	IndexSel   *ui.Signal[int]
	IndexSplit *ui.Signal[float32]
	// PlanGen invalidates results of superseded preview builds; PlanCancel
	// stops the debounce timer when the editor unmounts.
	PlanGen    int
	PlanCancel func()
}

// TableCell is the EditableText state of one data cell. The original value is
// kept so the save pipeline can tell what changed without optimistic writes.
type TableCell struct {
	Row, Col int
	Text     *ui.Signal[string]
	Orig     any
	OrigText string
	Editable bool
	Null     *ui.Signal[bool]
	// EmptyString marks an empty string set over a loaded NULL: the target
	// text is "" either way, so the difference from NULL is kept here.
	EmptyString *ui.Signal[bool]
}

// GridCellRef is a cell of the data grid a scrolling column can be shown
// by: the row it belongs to, and the cell's element.
type GridCellRef struct {
	Row int
	El  ui.Element
}

// NewRowIndex is the grid row index of the inline insert row, or -1 when no
// row is being added.
func (t *TableState) NewRowIndex() int {
	if t == nil || t.NewRow == nil || !t.NewRow.Get() {
		return -1
	}
	br := t.Browse.Get()
	if br == nil {
		return -1
	}
	return len(br.Rows)
}

// IsNewRow reports whether row is the inline insert row being drafted.
func (t *TableState) IsNewRow(row int) bool {
	return t.NewRowIndex() == row
}

// HasNextPage guesses whether another page exists: from the total once
// counted, else from a full page of rows.
func (t *TableState) HasNextPage() bool {
	if t.PageSize.Peek() == TableAllRows {
		return false
	}
	if total := t.Total.Peek(); total >= 0 {
		return int64(t.Page.Peek()*t.PageSize.Peek()) < total
	}
	br := t.Browse.Peek()
	return br != nil && len(br.Rows) >= t.PageSize.Peek()
}

func (t *TableState) CellFor(row, col int, v any, meta dbdriver.ColumnMeta) *TableCell {
	key := strconv.Itoa(row) + ":" + strconv.Itoa(col)
	if c, ok := t.Cells[key]; ok {
		return c
	}
	br := t.Browse.Peek()
	text := CellEditText(v)
	orig := v
	editable := editableCell(br, meta)
	if t.IsNewRow(row) {
		// A drafted row has no loaded value: every field starts empty and
		// can be typed, left out of the INSERT when it stays empty.
		text, orig, editable = "", nil, true
	}
	c := &TableCell{
		Row: row, Col: col,
		// The whole value, so a multi-line one keeps its text for the value
		// dialog and for editing; the grid flattens it for its one line.
		Text:        ui.NewSignal(text),
		Orig:        orig,
		OrigText:    text,
		Editable:    editable,
		Null:        ui.NewSignal(false),
		EmptyString: ui.NewSignal(false),
	}
	t.Cells[key] = c
	return c
}

// editableCell reports whether a table's cells of meta can be written: the
// rows need a unique key to be located, and bytes are viewed, not typed.
func editableCell(br *services.BrowseResult, meta dbdriver.ColumnMeta) bool {
	return br != nil && br.HasUniqueKey && len(br.PrimaryKey) > 0 && meta.LogicalType != dbdriver.TypeBytes
}

// ResetCells puts the cells the grid holds back to the rows as loaded. A
// reload replaces the rows under the grid's elements, and the elements keep
// the cell they were built with, so the cells are reset in place rather than
// dropped; cells of rows or columns that are gone are dropped.
func (t *TableState) ResetCells() {
	br := t.Browse.Peek()
	if br == nil {
		t.Cells = map[string]*TableCell{}
		return
	}
	for key, c := range t.Cells {
		di := c.Col - 1
		if c.Row < 0 || c.Row >= len(br.Rows) || di < 0 || di >= len(br.Columns) {
			delete(t.Cells, key)
			continue
		}
		var v any
		if di < len(br.Rows[c.Row]) {
			v = br.Rows[c.Row][di]
		}
		c.Orig = v
		c.OrigText = CellEditText(v)
		c.Editable = editableCell(br, br.Columns[di])
		c.Null.Set(false)
		c.EmptyString.Set(false)
		if c.Text.Peek() != c.OrigText {
			c.Text.Set(c.OrigText)
		}
	}
}

// DropNewRow removes the inline insert row and its cells, if one is being
// drafted. Pending edits to loaded rows are left alone.
func (t *TableState) DropNewRow() {
	if t == nil || t.NewRow == nil || !t.NewRow.Peek() {
		return
	}
	row := -1
	if br := t.Browse.Peek(); br != nil {
		row = len(br.Rows)
	}
	if row >= 0 {
		for key, c := range t.Cells {
			if c.Row >= row {
				delete(t.Cells, key)
			}
		}
		if key := t.EditKey.Peek(); strings.HasPrefix(key, strconv.Itoa(row)+":") {
			t.EditKey.Set("")
		}
	}
	t.NewRow.Set(false)
	t.PendingRev.Update(func(v int) int { return v + 1 })
}

// Dirty reads the cell's signal, so a binding showing it follows edits.
func (c *TableCell) Dirty() bool {
	return c.Null.Get() && c.Orig != nil ||
		!c.Null.Get() && (c.Text.Get() != c.OrigText || c.EmptyString.Get())
}

// PendingChanges reads every editable cell and keeps those that differ from
// the loaded row. It reads signals, so bindings that count it follow edits.
func (t *TableState) PendingChanges() []CellChange {
	t.CellsRev.Get()
	t.PendingRev.Get()
	br := t.Browse.Peek()
	if br == nil || !br.HasUniqueKey || len(br.PrimaryKey) == 0 {
		return nil
	}
	var out []CellChange
	for _, c := range t.Cells {
		if !c.Editable || c.Col-1 >= len(br.Columns) || t.Deleted[c.Row] {
			continue
		}
		if c.Null.Peek() {
			if c.Orig != nil {
				out = append(out, CellChange{Row: c.Row, col: c.Col, Column: br.Columns[c.Col-1].Name, Value: nil})
			}
			continue
		}
		text := c.Text.Get()
		if text == c.OrigText && !c.EmptyString.Peek() {
			continue
		}
		meta := br.Columns[c.Col-1]
		out = append(out, CellChange{Row: c.Row, col: c.Col, Column: meta.Name, Value: CoerceEditValue(text, meta)})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Row != out[j].Row {
			return out[i].Row < out[j].Row
		}
		return out[i].col < out[j].col
	})
	return out
}

func (t *TableState) PendingCount() int { return len(t.PendingChanges()) + len(t.Deleted) }

// PendingLoadedCount counts pending changes and deletes on loaded rows, not
// the inline insert row being drafted.
func (t *TableState) PendingLoadedCount() int {
	n := len(t.Deleted)
	for _, ch := range t.PendingChanges() {
		if !t.IsNewRow(ch.Row) {
			n++
		}
	}
	return n
}

// NewRowHasValues reports whether the inline insert row has a typed field,
// including text still open in its cell editor.
func (t *TableState) NewRowHasValues() bool {
	newRow := t.NewRowIndex()
	if newRow < 0 {
		return false
	}
	if key := t.EditKey.Get(); strings.HasPrefix(key, strconv.Itoa(newRow)+":") && t.EditDraft.Get() != "" {
		return true
	}
	for _, ch := range t.PendingChanges() {
		if ch.Row == newRow {
			return true
		}
	}
	return false
}

// RowDirty reports whether a row has a pending edit or delete, for the
// accent dot beside its number.
func (t *TableState) RowDirty(row int) bool {
	if t.Deleted[row] {
		return true
	}
	for _, c := range t.Cells {
		if c.Row == row && c.Dirty() {
			return true
		}
	}
	return false
}

// canEdit reports whether the loaded table has a usable unique key. It reads
// the browse signal so buttons follow the load.
// isDeleted reads pendingRev so bindings follow the delete marks.
func (t *TableState) IsDeleted(row int) bool {
	t.PendingRev.Get()
	return t.Deleted[row]
}

func (t *TableState) CanEdit() bool {
	br := t.Browse.Get()
	return br != nil && br.HasUniqueKey && len(br.PrimaryKey) > 0
}

// PickedRows returns the chosen rows in display order.
func (t *TableState) PickedRows() []int {
	rows := t.Picked.Keys()
	sort.Ints(rows)
	return rows
}

// VisibleColumns returns the data indexes of the columns shown, in the order
// the grid shows them, and their names.
func (t *TableState) VisibleColumns() ([]int, []string) {
	br := t.Browse.Peek()
	if br == nil {
		return nil, nil
	}
	hidden := t.Hidden.Peek()
	seen := make(map[int]bool, len(br.Columns))
	cols := make([]int, 0, len(br.Columns))
	add := func(ci int) {
		if ci < 0 || ci >= len(br.Columns) || seen[ci] || slices.Contains(hidden, "c"+strconv.Itoa(ci)) {
			return
		}
		seen[ci] = true
		cols = append(cols, ci)
	}
	for _, id := range t.Layout.Peek().Order {
		add(GridColumnIndex(id))
	}
	for ci := range br.Columns {
		add(ci)
	}
	names := make([]string, len(cols))
	for i, ci := range cols {
		names[i] = br.Columns[ci].Name
	}
	return cols, names
}

// SelectedColumns returns the data indexes of the columns the grid has
// chosen, in the order shown: the column a header click picked, or the
// block's columns.
func (t *TableState) SelectedColumns() []int {
	br := t.Browse.Peek()
	if br == nil {
		return nil
	}
	if id := t.ColPick.Peek(); id != "" {
		if ci := GridColumnIndex(id); ci >= 0 && ci < len(br.Columns) {
			return []int{ci}
		}
		return nil
	}
	if t.TableEl == nil {
		return nil
	}
	ids := t.TableEl.SelectedColumns()
	cols := make([]int, 0, len(ids))
	for _, id := range ids {
		if ci := GridColumnIndex(id); ci >= 0 && ci < len(br.Columns) {
			cols = append(cols, ci)
		}
	}
	return cols
}

// cellValue reads a cell's value for the clipboard, with what the user typed
// into it when it was edited, without making a cell state for one never
// shown.
func (t *TableState) cellValue(row, col int, v any) any {
	if c, ok := t.Cells[strconv.Itoa(row)+":"+strconv.Itoa(col)]; ok {
		return CellValueOf(c, v)
	}
	return v
}

// tableColumnCells returns the names of cols and the values of rows under
// them, reading what the user typed into cells not saved yet.
func (t *TableState) tableColumnCells(rows, cols []int) ([]string, [][]any) {
	br := t.Browse.Peek()
	if br == nil || len(cols) == 0 {
		return nil, nil
	}
	names := make([]string, 0, len(cols))
	for _, ci := range cols {
		if ci < 0 || ci >= len(br.Columns) {
			return nil, nil
		}
		names = append(names, br.Columns[ci].Name)
	}
	out := make([][]any, 0, len(rows))
	for _, r := range rows {
		if r < 0 || r >= len(br.Rows) {
			continue
		}
		cells := make([]any, len(cols))
		for i, ci := range cols {
			var v any
			if ci < len(br.Rows[r]) {
				v = br.Rows[r][ci]
			}
			cells[i] = t.cellValue(r, ci+1, v)
		}
		out = append(out, cells)
	}
	return names, out
}

// RowSelectionRows returns the rows a row copy takes: the row given, or the
// rows chosen, or the one last opened.
func (t *TableState) RowSelectionRows(row int) []int {
	switch {
	case row >= 0:
		return []int{row}
	case t.Picked.Len() > 0:
		return t.PickedRows()
	case t.Selected.Peek() >= 0:
		return []int{t.Selected.Peek()}
	}
	return nil
}

// RowSelectionText renders the rows a row copy takes, every column shown.
func (t *TableState) RowSelectionText(row int, header bool) string {
	cols, _ := t.VisibleColumns()
	names, cells := t.tableColumnCells(t.RowSelectionRows(row), cols)
	return GridCopyText(names, cells, header)
}

// ColumnText renders every row of one column, reading what the user typed
// into cells not saved yet.
func (t *TableState) ColumnText(di int, header bool) string {
	br := t.Browse.Peek()
	if br == nil || di < 0 || di >= len(br.Columns) {
		return ""
	}
	rows := make([]int, len(br.Rows))
	for i := range rows {
		rows[i] = i
	}
	names, cells := t.tableColumnCells(rows, []int{di})
	return GridCopyText(names, cells, header)
}

// SelectionText is what Copy puts on the clipboard for the data grid: the
// chosen cells, a column picked by its header, or one cell whole.
func (t *TableState) SelectionText() string { return t.SelectionTextWithHeader(false) }

// SelectionTextWithHeader is selectionText with the columns' names first.
func (t *TableState) SelectionTextWithHeader(header bool) string {
	br := t.Browse.Peek()
	cols := t.SelectedColumns()
	if br == nil || len(cols) == 0 {
		return ""
	}
	rows := t.PickedRows()
	if t.ColPick.Peek() != "" {
		rows = make([]int, len(br.Rows))
		for i := range rows {
			rows[i] = i
		}
	}
	names, cells := t.tableColumnCells(rows, cols)
	return GridCopyText(names, cells, header)
}

// SortColumns maps the headers' sorts to the columns of the table, in
// priority order.
func (t *TableState) SortColumns(sorts []ui.SortOrder) []services.BrowseSort {
	br := t.Browse.Peek()
	out := make([]services.BrowseSort, 0, len(sorts))
	for _, so := range sorts {
		ci := GridColumnIndex(so.Column)
		if br == nil || ci < 0 || ci >= len(br.Columns) {
			continue
		}
		out = append(out, services.BrowseSort{Column: br.Columns[ci].Name, Desc: so.Descending})
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// SetTableSorts replaces the headers' sort without loading, for the callers
// that load next.
func (t *TableState) SetTableSorts(sorts []ui.SortOrder) {
	t.AppliedSort = slices.Clone(sorts)
	t.Sort.Set(slices.Clone(sorts))
}

// TableColumnName names a column of the loaded table by its grid ID.
func (t *TableState) TableColumnName(id string) string {
	br := t.Browse.Peek()
	ci := GridColumnIndex(id)
	if br == nil || ci < 0 || ci >= len(br.Columns) {
		return id
	}
	return br.Columns[ci].Name
}

// TableFilterEntry is one WHERE / ORDER BY pair the table ran, as the
// history keeps it.
type TableFilterEntry struct {
	Where string `json:"where,omitempty"`
	Order string `json:"order,omitempty"`
}

// GridLayout is the arrangement the settings keep for a table's data grid:
// the columns' order and widths, the columns the user hid, and the columns
// they aligned themselves.
type GridLayout struct {
	Order  []string           `json:"order,omitempty"`
	Widths map[string]float32 `json:"widths,omitempty"`
	Hidden []string           `json:"hidden,omitempty"`
	Align  map[string]string  `json:"align,omitempty"`
}

// TablesState is a database's table overview tab.
type TablesState struct {
	ConnID string
	Db     string
	Schema string
	// LoadSeq counts the overview's loads, so a reply for a scope the tab has
	// left is dropped.
	LoadSeq int
	Rows    *ui.Signal[[]dbdriver.TableInfo]
	Loading *ui.Signal[bool]
	Err     *ui.Signal[string]
	Filter  *ui.Signal[string]
	Chosen  *ui.Signal[string]
	// Scope is the scope's display name ("db", "schema" or "db/schema"),
	// shown at the head of the overview's toolbar.
	Scope  *ui.Signal[string]
	Picked *ui.Set[string]
	Cells  *ui.Signal[ui.ColumnRange]
	Sort   *ui.Signal[ui.SortOrder]

	DDLOpen    *ui.Signal[bool]
	Ddl        *ui.Signal[string]
	DDLLoading *ui.Signal[bool]
	DDLErr     *ui.Signal[string]
}

// FilteredTables is the client-side name filter.
func (t *TablesState) FilteredTables() []dbdriver.TableInfo {
	rows := t.Rows.Get()
	q := strings.ToLower(strings.TrimSpace(t.Filter.Get()))
	if q == "" {
		return rows
	}
	out := make([]dbdriver.TableInfo, 0, len(rows))
	for _, r := range rows {
		if strings.Contains(strings.ToLower(r.Name), q) {
			out = append(out, r)
		}
	}
	return out
}

// SortedTables is filteredTables ordered by the header clicked; numbers sort
// as numbers, everything else as text.
func (t *TablesState) SortedTables() []dbdriver.TableInfo {
	rows := append([]dbdriver.TableInfo(nil), t.FilteredTables()...)
	order := t.Sort.Get()
	if order.Column == "" {
		return rows
	}
	key := func(r dbdriver.TableInfo) string {
		switch order.Column {
		case "name":
			return r.Name
		case "engine":
			return r.Options["engine"]
		case "collation":
			return r.Options["collation"]
		case "comment":
			return r.Comment
		case "created":
			return r.CreateTime
		case "updated":
			return r.UpdateTime
		}
		return ""
	}
	compare := func(a, b dbdriver.TableInfo) int {
		switch order.Column {
		case "rows":
			return cmp.Compare(a.Rows, b.Rows)
		case "size":
			return cmp.Compare(a.DataLength, b.DataLength)
		default:
			return strings.Compare(strings.ToLower(key(a)), strings.ToLower(key(b)))
		}
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if order.Descending {
			return compare(rows[i], rows[j]) > 0
		}
		return compare(rows[i], rows[j]) < 0
	})
	return rows
}

// ClearHiddenChoice drops the selection when the filter hides it, so the
// toolbar never acts on a table the user cannot see.
func (t *TablesState) ClearHiddenChoice() {
	shown := make(map[string]bool)
	for _, r := range t.FilteredTables() {
		shown[r.Name] = true
	}
	for _, name := range t.Picked.PeekKeys() {
		if !shown[name] {
			t.Picked.Delete(name)
		}
	}
	if name := t.Chosen.Get(); name != "" && !shown[name] {
		t.Chosen.Set("")
	}
}

type BrowseRow struct {
	Index int
	Cells []any
}

// FilteredColumnOrder lists column data indexes in layout order, including
// hidden ones, narrowed by the panel's filter: a column matches by its
// name, its type or its comment.
func (t *TableState) FilteredColumnOrder() []int {
	br := t.Browse.Get()
	if br == nil {
		return nil
	}
	order := make([]int, 0, len(br.Columns))
	seen := make(map[int]bool, len(br.Columns))
	add := func(ci int) {
		if ci < 0 || ci >= len(br.Columns) || seen[ci] {
			return
		}
		seen[ci] = true
		order = append(order, ci)
	}
	for _, id := range t.Layout.Get().Order {
		add(GridColumnIndex(id))
	}
	for ci := range br.Columns {
		add(ci)
	}
	q := strings.ToLower(strings.TrimSpace(t.ColSearch.Get()))
	if q == "" {
		return order
	}
	comments := map[string]string{}
	if sum := t.Structure.Get(); sum != nil {
		for _, c := range sum.Columns {
			comments[c.Name] = c.Comment
		}
	}
	out := make([]int, 0, len(order))
	for _, ci := range order {
		c := br.Columns[ci]
		if strings.Contains(strings.ToLower(c.Name), q) ||
			strings.Contains(strings.ToLower(c.NativeType), q) ||
			strings.Contains(strings.ToLower(comments[c.Name]), q) {
			out = append(out, ci)
		}
	}
	return out
}

// FilteredColumnIDs is FilteredColumnOrder as the grid's column IDs, the
// order the drawer lists them in.
func (t *TableState) FilteredColumnIDs() []string {
	order := t.FilteredColumnOrder()
	ids := make([]string, len(order))
	for i, ci := range order {
		ids[i] = "c" + strconv.Itoa(ci)
	}
	return ids
}

// ResultRowsText renders the chosen rows (or row) of the result, every
// column, in the order the grid shows them.
func (t *WorkspaceTab) ResultRowsText(row int, header bool) string {
	cols := t.Columns.Peek()
	names := make([]string, len(cols))
	for i, c := range cols {
		names[i] = c.Name
	}
	var picked []QueryRow
	if row >= 0 {
		for _, r := range t.Rows.Peek() {
			if r.Index == row {
				picked = append(picked, r)
				break
			}
		}
	} else {
		for _, r := range t.Rows.Peek() {
			if t.Picked.PeekHas(r.Index) {
				picked = append(picked, r)
			}
		}
	}
	rows := make([][]any, 0, len(picked))
	for _, r := range picked {
		rows = append(rows, r.Cells)
	}
	return GridCopyText(names, rows, header)
}

// ResultColumnText renders every row of one column of the result, in the
// order the grid shows them.
func (t *WorkspaceTab) ResultColumnText(ci int, header bool) string {
	cols := t.Columns.Peek()
	if ci < 0 || ci >= len(cols) {
		return ""
	}
	all := t.Rows.Peek()
	rows := make([][]any, len(all))
	for i, r := range all {
		var v any
		if ci < len(r.Cells) {
			v = r.Cells[ci]
		}
		rows[i] = []any{v}
	}
	return GridCopyText([]string{cols[ci].Name}, rows, header)
}

// ResultSelectionText is what Copy puts on the clipboard for the result grid:
// the chosen cells, a column picked by its header, or one cell whole.
func (t *WorkspaceTab) ResultSelectionText() string {
	return t.ResultSelectionWithHeader(false)
}

// ResultSelectionWithHeader is resultSelectionText with the columns' names
// first.
func (t *WorkspaceTab) ResultSelectionWithHeader(header bool) string {
	if t == nil || t.ResultTable == nil {
		return ""
	}
	if id := t.ColPick.Peek(); id != "" {
		return t.ResultColumnText(GridColumnIndex(id), header)
	}
	cols := t.Columns.Peek()
	var indexes []int
	for _, id := range t.ResultTable.SelectedColumns() {
		if ci := GridColumnIndex(id); ci >= 0 && ci < len(cols) {
			indexes = append(indexes, ci)
		}
	}
	if len(indexes) == 0 {
		return ""
	}
	var picked []QueryRow
	for _, r := range t.Rows.Peek() {
		if t.Picked.PeekHas(r.Index) {
			picked = append(picked, r)
		}
	}
	names := make([]string, len(indexes))
	for i, ci := range indexes {
		names[i] = cols[ci].Name
	}
	rows := make([][]any, 0, len(picked))
	for _, r := range picked {
		cells := make([]any, len(indexes))
		for i, ci := range indexes {
			if ci < len(r.Cells) {
				cells[i] = r.Cells[ci]
			}
		}
		rows = append(rows, cells)
	}
	return GridCopyText(names, rows, header)
}

const (
	TabQuery tabKind = iota
	TabTable
	TabTables
	TabStructure
)

func ResultCellKey(row, col int) string {
	return strconv.Itoa(row) + ":" + strconv.Itoa(col)
}

// GridCopyText renders chosen cells for the clipboard: one cell whole,
// otherwise TSV, with the column names first when header is set. names says
// the columns, in the order shown, and each row holds their values in that
// order.
func GridCopyText(names []string, rows [][]any, header bool) string {
	if len(names) == 0 || len(rows) == 0 {
		return ""
	}
	if len(names) == 1 && len(rows) == 1 && !header {
		return CopyCell(rows[0][0])
	}
	var b strings.Builder
	if header {
		for i, name := range names {
			if i > 0 {
				b.WriteByte('\t')
			}
			b.WriteString(tsvCell(name))
		}
		b.WriteByte('\n')
	}
	for _, cells := range rows {
		for i := range names {
			if i > 0 {
				b.WriteByte('\t')
			}
			var v any
			if i < len(cells) {
				v = cells[i]
			}
			b.WriteString(tsvCell(v))
		}
		b.WriteByte('\n')
	}
	return strings.TrimSuffix(b.String(), "\n")
}

// GridColumnIndex reads the index of a column of the grids from its ID
// ("c3"), -1 for the row header or another kind of ID.
func GridColumnIndex(id string) int {
	if !strings.HasPrefix(id, "c") {
		return -1
	}
	n, err := strconv.Atoi(id[1:])
	if err != nil {
		return -1
	}
	return n
}

// TableAllRows is the page-size sentinel for "no LIMIT".
const TableAllRows = -1

type CellChange struct {
	Row, col int
	Column   string
	Value    any
}

// CoerceEditValue converts the inline editor's text to the column's Go type,
// keeping the raw string when it does not parse (the driver reports the error).
func CoerceEditValue(raw string, meta dbdriver.ColumnMeta) any {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" && !TextualType(meta.LogicalType) {
		return nil
	}
	switch meta.LogicalType {
	case dbdriver.TypeInt, dbdriver.TypeBigInt:
		if n, err := strconv.ParseInt(trimmed, 10, 64); err == nil {
			return n
		}
	case dbdriver.TypeFloat, dbdriver.TypeDecimal:
		if f, err := strconv.ParseFloat(trimmed, 64); err == nil {
			return f
		}
	case dbdriver.TypeBool:
		switch strings.ToLower(trimmed) {
		case "true", "1":
			return true
		case "false", "0":
			return false
		}
	}
	return raw
}

// tsvCell quotes values that would break a TSV grid; a string that reads
// "NULL" is quoted so it stays distinct from an actual NULL.
func tsvCell(v any) string {
	s := CopyCell(v)
	if strings.ContainsAny(s, "\t\n\r\"") {
		s = `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
	} else if v != nil && s == "NULL" {
		s = `"NULL"`
	}
	return s
}

// PasteCell is one field of clipboard text parsed by ParseTSV: Null is a
// bare NULL, otherwise Text is the field, whether quoted or not.
type PasteCell struct {
	Text string
	Null bool
}

// ParseTSV reads spreadsheet clipboard text. A quoted field keeps its tabs,
// newlines and doubled quotes; a bare NULL is the NULL value, while a quoted
// "NULL" or an empty field is text, so copied values come back as they were.
func ParseTSV(text string) [][]PasteCell {
	s := strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(text)
	var rows [][]PasteCell
	var row []PasteCell
	var field strings.Builder
	quoted, inQuotes := false, false
	endField := func() {
		value := field.String()
		if !quoted && value == "NULL" {
			row = append(row, PasteCell{Null: true})
		} else {
			row = append(row, PasteCell{Text: value})
		}
		field.Reset()
		quoted = false
	}
	for i := 0; i < len(s); i++ {
		ch := s[i]
		switch {
		case inQuotes && ch == '"':
			if i+1 < len(s) && s[i+1] == '"' {
				field.WriteByte('"')
				i++
			} else {
				inQuotes = false
			}
		case inQuotes:
			field.WriteByte(ch)
		case ch == '"' && field.Len() == 0:
			quoted, inQuotes = true, true
		case ch == '\t':
			endField()
		case ch == '\n':
			endField()
			rows = append(rows, row)
			row = nil
		default:
			field.WriteByte(ch)
		}
	}
	endField()
	rows = append(rows, row)
	if len(rows) > 1 && len(rows[len(rows)-1]) == 1 && rows[len(rows)-1][0] == (PasteCell{}) {
		rows = rows[:len(rows)-1]
	}
	return rows
}

// CopyCell renders a value for the clipboard without the grid's first-line
// truncation, so multi-line strings stay whole.
func CopyCell(v any) string {
	switch x := v.(type) {
	case nil:
		return "NULL"
	case string:
		return x
	case []byte:
		return fmt.Sprintf("bytes(%d)", len(x))
	case time.Time:
		return x.Format("2006-01-02 15:04:05")
	default:
		return fmt.Sprint(x)
	}
}

// CellEditText is the text a cell's editor starts from, and the text an
// untouched cell compares equal to. It is empty for NULL: the word "NULL" is
// what the grid shows for one, so typing it over a NULL must read as a new
// string rather than the same value again.
func CellEditText(v any) string {
	if v == nil {
		return ""
	}
	return CopyCell(v)
}

// sqlLiteralValue renders a Go value as a literal of dia.
func sqlLiteralValue(dia dbdriver.Dialect, v any) string {
	switch x := v.(type) {
	case nil:
		return "NULL"
	case string:
		return dia.QuoteString(x)
	case []byte:
		return dia.QuoteBytes(x)
	}
	return sqlLiteralOfValue(dia, v)
}

// CellValueOf shows the pending text when a cell was edited, so copying a
// dirty cell copies what the user typed; the values the grid only shows cut
// short stay whole for the clipboard and the viewer.
func CellValueOf(cell *TableCell, v any) any {
	if cell == nil {
		return v
	}
	if cell.Null.Get() {
		return nil
	}
	if cell.EmptyString.Get() {
		return ""
	}
	if cell.Editable && cell.Text.Get() != cell.OrigText {
		return cell.Text.Get()
	}
	return v
}

// sqlLiteralOfValue renders one Go value as a SQL literal of dia.
func sqlLiteralOfValue(dia dbdriver.Dialect, v any) string {
	switch x := v.(type) {
	case nil:
		return "NULL"
	case string:
		return dia.QuoteString(x)
	case []byte:
		return dia.QuoteBytes(x)
	case bool:
		if x {
			return "TRUE"
		}
		return "FALSE"
	case time.Time:
		return dia.QuoteString(x.Format("2006-01-02 15:04:05.999999"))
	case int:
		return strconv.Itoa(x)
	case int64:
		return strconv.FormatInt(x, 10)
	case uint64:
		return strconv.FormatUint(x, 10)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case float32:
		return strconv.FormatFloat(float64(x), 'f', -1, 32)
	}
	return dia.QuoteString(fmt.Sprint(v))
}

// columnIndexByName finds a column by its name, case-insensitively, -1 when
// the result has none of that name.
func columnIndexByName(cols []dbdriver.ColumnMeta, name string) int {
	for i, c := range cols {
		if strings.EqualFold(c.Name, name) {
			return i
		}
	}
	return -1
}

// DisplayCell formats one value for a query result cell: its first line, as
// the one-line result editor holds it. Grids show GridText, and copying uses
// CopyCell.
func DisplayCell(v any) string {
	switch x := v.(type) {
	case nil:
		return "NULL"
	case string:
		return FirstLine(x)
	case []byte:
		return fmt.Sprintf("bytes(%d)", len(x))
	case time.Time:
		return x.Format("2006-01-02 15:04:05")
	case bool:
		if x {
			return "true"
		}
		return "false"
	default:
		return FirstLine(fmt.Sprint(x))
	}
}

func FirstLine(sv string) string {
	if i := strings.IndexAny(sv, "\r\n"); i >= 0 {
		return sv[:i] + "…"
	}
	return sv
}

// SQLPreview folds a statement onto one line for the footers' clipped
// preview: line breaks and runs of whitespace become single spaces, while
// the tooltip and Copy keep the statement as written. The legacy footer's
// CSS collapsed whitespace the same way.
func SQLPreview(sv string) string {
	return strings.Join(strings.Fields(sv), " ")
}

// GridPreviewMax bounds how much of a value a grid cell's preview carries.
// It is far more than a column shows, so the cap only bounds the work a huge
// value costs; the cut ends in "…".
const GridPreviewMax = 500

// GridText renders v for a grid's single line: line breaks become "↵" so the
// value reads on past its first line, and tabs become spaces. Grids show
// this; copying and editing keep the whole value.
func GridText(v any) string {
	return GridPreview(CopyCell(v))
}

// GridPreview is GridText for a value already rendered as text.
func GridPreview(sv string) string {
	if len(sv) <= GridPreviewMax && !strings.ContainsAny(sv, "\r\n\t") {
		return sv
	}
	var b strings.Builder
	b.Grow(min(len(sv), GridPreviewMax))
	n := 0
	for _, r := range sv {
		if n >= GridPreviewMax {
			b.WriteString("…")
			break
		}
		switch r {
		case '\r':
			continue
		case '\n':
			b.WriteString("↵")
		case '\t':
			b.WriteByte(' ')
		default:
			b.WriteRune(r)
		}
		n++
	}
	return b.String()
}

// TextualType reports whether an empty string is a real value of the type,
// rather than a request for NULL.
func TextualType(t dbdriver.LogicalType) bool {
	switch t {
	case dbdriver.TypeString, dbdriver.TypeText, dbdriver.TypeJSON, dbdriver.TypeUUID,
		dbdriver.TypeEnum, dbdriver.TypeUnknown:
		return true
	}
	return false
}

// ColumnDraftFields holds the signals the structure editor's inline cells bind
// to. The draft keeps the typed definition in Col; these fields are its
// editable view, so a keystroke does not replace the table's rows.
type ColumnDraftFields struct {
	Name          *ui.Signal[string]
	Base          *ui.Signal[string]
	Params        *ui.Signal[string]
	Default       *ui.Signal[string]
	Comment       *ui.Signal[string]
	Unsigned      *ui.Signal[bool]
	NotNull       *ui.Signal[bool]
	PrimaryKey    *ui.Signal[bool]
	AutoIncrement *ui.Signal[bool]
}

// NewColumnDraftFields makes the editable fields of a column row.
func NewColumnDraftFields() *ColumnDraftFields {
	return &ColumnDraftFields{
		Name:          ui.NewSignal(""),
		Base:          ui.NewSignal(""),
		Params:        ui.NewSignal(""),
		Default:       ui.NewSignal(""),
		Comment:       ui.NewSignal(""),
		Unsigned:      ui.NewSignal(false),
		NotNull:       ui.NewSignal(false),
		PrimaryKey:    ui.NewSignal(false),
		AutoIncrement: ui.NewSignal(false),
	}
}

// IndexColumnDraft is one column of an index, with the direction it is
// stored in. The signals let the master-detail editor update a row without
// rebuilding the whole index list.
type IndexColumnDraft struct {
	Id    int
	Name  *ui.Signal[string]
	Order *ui.Signal[string]
}

func equalIndexColumnDrafts(a, b []IndexColumnDraft) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Id != b[i].Id || a[i].Name != b[i].Name || a[i].Order != b[i].Order {
			return false
		}
	}
	return true
}

// IndexDraftFields holds the signals of one inline index row.
type IndexDraftFields struct {
	Name    *ui.Signal[string]
	Type    *ui.Signal[string]
	Cols    *ui.Signal[[]IndexColumnDraft]
	Comment *ui.Signal[string]
	Unique  *ui.Signal[bool]
}

// NewIndexDraftFields makes the editable fields of an index row.
func NewIndexDraftFields() *IndexDraftFields {
	return &IndexDraftFields{
		Name:    ui.NewSignal(""),
		Type:    ui.NewSignal(""),
		Cols:    ui.NewSignalFunc[[]IndexColumnDraft](nil, equalIndexColumnDrafts),
		Comment: ui.NewSignal(""),
		Unique:  ui.NewSignal(false),
	}
}

// FKDraftFields holds the signals of one inline foreign-key row.
type FKDraftFields struct {
	Name              *ui.Signal[string]
	Columns           *ui.Signal[string]
	ReferencedSchema  *ui.Signal[string]
	ReferencedTable   *ui.Signal[string]
	ReferencedColumns *ui.Signal[string]
	OnUpdate          *ui.Signal[string]
	OnDelete          *ui.Signal[string]
}

// NewFKDraftFields makes the editable fields of a foreign-key row.
func NewFKDraftFields() *FKDraftFields {
	return &FKDraftFields{
		Name:              ui.NewSignal(""),
		Columns:           ui.NewSignal(""),
		ReferencedSchema:  ui.NewSignal(""),
		ReferencedTable:   ui.NewSignal(""),
		ReferencedColumns: ui.NewSignal(""),
		OnUpdate:          ui.NewSignal(""),
		OnDelete:          ui.NewSignal(""),
	}
}

// DraftColumn is one editable column of the structure draft; id keeps its
// identity while the user renames it. Edit carries the inline cells' signals.
type DraftColumn struct {
	Id   int
	Col  schemadiff.Column
	Edit *ColumnDraftFields
}

type DraftIndex struct {
	Id   int
	Idx  schemadiff.Index
	Edit *IndexDraftFields
}

type DraftFK struct {
	Id   int
	Fk   schemadiff.ForeignKey
	Edit *FKDraftFields
}

// StructureResume keeps the drafts a per-section ALTER must not lose when
// the structure reloads; applied names the section to take fresh instead.
type StructureResume struct {
	Applied string
	Cols    []DraftColumn
	Idx     []DraftIndex
	Fks     []DraftFK
	Engine  string
	Charset string
	Collate string
	Comment string
}
