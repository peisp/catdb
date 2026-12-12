package nativeapp

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"catdb/internal/dbdriver"
	tbl "catdb/internal/nativeapp/table"
	"catdb/internal/services"
	"catdb/locales"
)

func TestTableCopyAsSQL(t *testing.T) {
	_, tt, table := tableCopyApp(t)
	table.Picked.Replace(0, 1)
	table.Block.Set(ui.ColumnRange{Anchor: "c0", Cursor: "c1"})
	tt.Frame()

	if got, want := table.InsertSQL(false),
		"INSERT INTO `db`.`t` (`id`, `name`) VALUES\n(1, 'Ada'),\n(2, 'Bob');"; got != want {
		t.Fatalf("INSERT:\n got: %q\nwant: %q", got, want)
	}
	if got, want := table.UpdateSQL(false),
		"UPDATE `db`.`t` SET `name` = 'Ada' WHERE `id` = 1;\n"+
			"UPDATE `db`.`t` SET `name` = 'Bob' WHERE `id` = 2;"; got != want {
		t.Fatalf("UPDATE:\n got: %q\nwant: %q", got, want)
	}

	// Whole rows use every column shown; the pending text wins over the row.
	table.Picked.Replace(0)
	table.Block.Set(ui.ColumnRange{All: true})
	cell := table.CellFor(0, 2, "Ada", dbdriver.ColumnMeta{Name: "name", LogicalType: dbdriver.TypeString})
	cell.Text.Set("Ada O'Brien")
	tt.Frame()
	want := "INSERT INTO `db`.`t` (`id`, `name`, `note`) VALUES\n(1, 'Ada O''Brien', 'x');"
	if got := table.InsertSQL(true); got != want {
		t.Fatalf("whole-row INSERT:\n got: %q\nwant: %q", got, want)
	}
	want = "UPDATE `db`.`t` SET `name` = 'Ada O''Brien', `note` = 'x' WHERE `id` = 1;"
	if got := table.UpdateSQL(true); got != want {
		t.Fatalf("whole-row UPDATE:\n got: %q\nwant: %q", got, want)
	}
}

func TestTableCopyAsSQLUsesTheUniqueKeyWithoutAPrimaryKey(t *testing.T) {
	browse := services.BrowseResult{
		Columns: []dbdriver.ColumnMeta{
			{Name: "id", NativeType: "INT", LogicalType: dbdriver.TypeInt},
			{Name: "email", NativeType: "VARCHAR", LogicalType: dbdriver.TypeString},
			{Name: "name", NativeType: "VARCHAR", LogicalType: dbdriver.TypeString},
		},
		Rows: [][]any{
			{int64(1), "ada@example.com", "Ada"},
			{int64(2), "bob@example.com", "Bob"},
			{int64(3), nil, "No Mail"},
		},
	}
	a, meta, _ := tableApp(t, browse)
	meta.rowKeys = []string{"email"}
	selectConn(a, "1")
	tt := tester(a)
	tab := tbl.NewTableTab(a, "1", "db", "", "t", false)
	waitTable(t, tt, tab.Table)
	waitTableDialect(t, tt, tab.Table)
	waitTableRowKeys(t, tt, tab.Table)

	tab.Table.Picked.Replace(0, 1, 2)
	tab.Table.Block.Set(ui.ColumnRange{All: true})
	tt.Frame()
	want := "UPDATE `db`.`t` SET `id` = 1, `name` = 'Ada' WHERE `email` = 'ada@example.com';\n" +
		"UPDATE `db`.`t` SET `id` = 2, `name` = 'Bob' WHERE `email` = 'bob@example.com';"
	if got := tab.Table.UpdateSQL(true); got != want {
		t.Fatalf("UPDATE by the unique key:\n got: %q\nwant: %q", got, want)
	}
	if !tab.Table.CanCopyUpdate(true) {
		t.Fatal("the unique key cannot be used for UPDATE")
	}

	if err := tt.RightClick("#"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !slices.Contains(tt.Menu(), locales.TableCopyUpdate()) {
		t.Fatalf("menu %q lacks UPDATE", tt.Menu())
	}
}

func TestTableCopyAsSQLKeepsLiterals(t *testing.T) {
	browse := services.BrowseResult{
		Columns: []dbdriver.ColumnMeta{
			{Name: "id", NativeType: "INT", LogicalType: dbdriver.TypeInt},
			{Name: "text", NativeType: "TEXT", LogicalType: dbdriver.TypeString},
			{Name: "nothing", NativeType: "TEXT", LogicalType: dbdriver.TypeString},
			{Name: "flag", NativeType: "BOOLEAN", LogicalType: dbdriver.TypeBool},
			{Name: "at", NativeType: "DATETIME", LogicalType: dbdriver.TypeTimestamp},
			{Name: "raw", NativeType: "BLOB", LogicalType: dbdriver.TypeBytes},
		},
		Rows: [][]any{{
			int64(1), "a'b", nil, true,
			time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC), []byte{0xde, 0xad},
		}},
		PrimaryKey:   []string{"id"},
		HasUniqueKey: true,
	}
	a, _, _ := tableApp(t, browse)
	selectConn(a, "1")
	tt := tester(a)
	tab := tbl.NewTableTab(a, "1", "db", "", "t", false)
	waitTable(t, tt, tab.Table)
	waitTableDialect(t, tt, tab.Table)
	tt.Frame()

	tab.Table.Picked.Replace(0)
	tab.Table.Block.Set(ui.ColumnRange{All: true})
	tt.Frame()
	want := "INSERT INTO `db`.`t` (`id`, `text`, `nothing`, `flag`, `at`, `raw`) VALUES\n" +
		"(1, 'a''b', NULL, TRUE, '2026-01-02 03:04:05', X'dead');"
	if got := tab.Table.InsertSQL(true); got != want {
		t.Fatalf("INSERT:\n got: %q\nwant: %q", got, want)
	}
}

func TestTableCopyAsSQLNeedsAKeyForUpdate(t *testing.T) {
	browse := services.BrowseResult{
		Columns: []dbdriver.ColumnMeta{
			{Name: "id", NativeType: "INT", LogicalType: dbdriver.TypeInt},
			{Name: "name", NativeType: "VARCHAR", LogicalType: dbdriver.TypeString},
		},
		Rows: [][]any{{int64(1), "Ada"}},
	}
	a, _, _ := tableApp(t, browse)
	selectConn(a, "1")
	tt := tester(a)
	tab := tbl.NewTableTab(a, "1", "db", "", "t", false)
	waitTable(t, tt, tab.Table)
	waitTableDialect(t, tt, tab.Table)

	tab.Table.Picked.Replace(0)
	tab.Table.Block.Set(ui.ColumnRange{All: true})
	tt.Frame()
	if tab.Table.CanCopyUpdate(true) || tab.Table.UpdateSQL(true) != "" {
		t.Fatalf("UPDATE rendered without a key: %q", tab.Table.UpdateSQL(true))
	}
	if err := tt.RightClick("#"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	menu := tt.Menu()
	if !slices.Contains(menu, locales.TableCopyInsert()) {
		t.Fatalf("menu %q lacks INSERT", menu)
	}
	if slices.Contains(menu, locales.TableCopyUpdate()) {
		t.Fatalf("menu %q offers UPDATE without a key", menu)
	}
}

func TestTableCopyAsSQLMenu(t *testing.T) {
	_, tt, table := tableCopyApp(t)
	table.Picked.Replace(0, 1)
	table.Block.Set(ui.ColumnRange{Anchor: "c0", Cursor: "c1"})
	tt.Frame()

	if err := tt.RightClick("Ada"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	menu := tt.Menu()
	for _, want := range []string{locales.TableCopyInsert(), locales.TableCopyUpdate()} {
		if !slices.Contains(menu, want) {
			t.Fatalf("menu %q lacks %q", menu, want)
		}
	}
	if err := tt.ChooseMenuItem(locales.TableCopyUpdate()); err != nil {
		t.Fatal(err)
	}
}

func TestTableCopyAsSQLHidesUpdateForAKeyOnly(t *testing.T) {
	_, tt, table := tableCopyApp(t)
	table.Picked.Replace(0, 1)
	table.Block.Set(ui.ColumnRange{Anchor: "c0", Cursor: "c0"})
	tt.Frame()
	if table.CanCopyUpdate(false) {
		t.Fatal("the primary key alone can be updated")
	}
	if got := table.UpdateSQL(false); got != "" {
		t.Fatalf("UPDATE of the key alone = %q", got)
	}
	if !table.CanCopyInsert(false) {
		t.Fatal("the key alone cannot be inserted")
	}
}
