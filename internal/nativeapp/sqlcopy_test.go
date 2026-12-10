package nativeapp

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"catdb/bridge"
	"catdb/internal/dbdriver"
	"catdb/internal/services"
)

func TestTableCopyAsSQL(t *testing.T) {
	_, tt, table := tableCopyApp(t)
	table.picked.Replace(0, 1)
	table.block.Set(ui.ColumnRange{Anchor: "c0", Cursor: "c1"})
	tt.Frame()

	if got, want := table.insertSQL(false),
		"INSERT INTO `db`.`t` (`id`, `name`) VALUES\n(1, 'Ada'),\n(2, 'Bob');"; got != want {
		t.Fatalf("INSERT:\n got: %q\nwant: %q", got, want)
	}
	if got, want := table.updateSQL(false),
		"UPDATE `db`.`t` SET `name` = 'Ada' WHERE `id` = 1;\n"+
			"UPDATE `db`.`t` SET `name` = 'Bob' WHERE `id` = 2;"; got != want {
		t.Fatalf("UPDATE:\n got: %q\nwant: %q", got, want)
	}

	// Whole rows use every column shown; the pending text wins over the row.
	table.picked.Replace(0)
	table.block.Set(ui.ColumnRange{All: true})
	cell := table.cellFor(0, 2, "Ada", dbdriver.ColumnMeta{Name: "name", LogicalType: dbdriver.TypeString})
	cell.text.Set("Ada O'Brien")
	tt.Frame()
	want := "INSERT INTO `db`.`t` (`id`, `name`, `note`) VALUES\n(1, 'Ada O''Brien', 'x');"
	if got := table.insertSQL(true); got != want {
		t.Fatalf("whole-row INSERT:\n got: %q\nwant: %q", got, want)
	}
	want = "UPDATE `db`.`t` SET `name` = 'Ada O''Brien', `note` = 'x' WHERE `id` = 1;"
	if got := table.updateSQL(true); got != want {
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
	a.selectConn("1")
	tt := ui.NewTester(a.view, 1200, 760)
	tab := a.newTableTab("1", "db", "", "t", false)
	waitTable(t, tt, tab.table)
	waitTableDialect(t, tt, tab.table)
	waitTableRowKeys(t, tt, tab.table)

	tab.table.picked.Replace(0, 1, 2)
	tab.table.block.Set(ui.ColumnRange{All: true})
	tt.Frame()
	want := "UPDATE `db`.`t` SET `id` = 1, `name` = 'Ada' WHERE `email` = 'ada@example.com';\n" +
		"UPDATE `db`.`t` SET `id` = 2, `name` = 'Bob' WHERE `email` = 'bob@example.com';"
	if got := tab.table.updateSQL(true); got != want {
		t.Fatalf("UPDATE by the unique key:\n got: %q\nwant: %q", got, want)
	}
	if !tab.table.canCopyUpdate(true) {
		t.Fatal("the unique key cannot be used for UPDATE")
	}

	if err := tt.RightClick("#"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !slices.Contains(tt.Menu(), bridge.Tr("table.copyUpdate")) {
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
	a.selectConn("1")
	tt := ui.NewTester(a.view, 1200, 760)
	tab := a.newTableTab("1", "db", "", "t", false)
	waitTable(t, tt, tab.table)
	waitTableDialect(t, tt, tab.table)
	tt.Frame()

	tab.table.picked.Replace(0)
	tab.table.block.Set(ui.ColumnRange{All: true})
	tt.Frame()
	want := "INSERT INTO `db`.`t` (`id`, `text`, `nothing`, `flag`, `at`, `raw`) VALUES\n" +
		"(1, 'a''b', NULL, TRUE, '2026-01-02 03:04:05', X'dead');"
	if got := tab.table.insertSQL(true); got != want {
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
	a.selectConn("1")
	tt := ui.NewTester(a.view, 1200, 760)
	tab := a.newTableTab("1", "db", "", "t", false)
	waitTable(t, tt, tab.table)
	waitTableDialect(t, tt, tab.table)

	tab.table.picked.Replace(0)
	tab.table.block.Set(ui.ColumnRange{All: true})
	tt.Frame()
	if tab.table.canCopyUpdate(true) || tab.table.updateSQL(true) != "" {
		t.Fatalf("UPDATE rendered without a key: %q", tab.table.updateSQL(true))
	}
	if err := tt.RightClick("#"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	menu := tt.Menu()
	if !slices.Contains(menu, bridge.Tr("table.copyInsert")) {
		t.Fatalf("menu %q lacks INSERT", menu)
	}
	if slices.Contains(menu, bridge.Tr("table.copyUpdate")) {
		t.Fatalf("menu %q offers UPDATE without a key", menu)
	}
}

func TestTableCopyAsSQLMenu(t *testing.T) {
	_, tt, table := tableCopyApp(t)
	table.picked.Replace(0, 1)
	table.block.Set(ui.ColumnRange{Anchor: "c0", Cursor: "c1"})
	tt.Frame()

	if err := tt.RightClick("Ada"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	menu := tt.Menu()
	for _, want := range []string{bridge.Tr("table.copyInsert"), bridge.Tr("table.copyUpdate")} {
		if !slices.Contains(menu, want) {
			t.Fatalf("menu %q lacks %q", menu, want)
		}
	}
	if err := tt.ChooseMenuItem(bridge.Tr("table.copyUpdate")); err != nil {
		t.Fatal(err)
	}
}

func TestTableCopyAsSQLHidesUpdateForAKeyOnly(t *testing.T) {
	_, tt, table := tableCopyApp(t)
	table.picked.Replace(0, 1)
	table.block.Set(ui.ColumnRange{Anchor: "c0", Cursor: "c0"})
	tt.Frame()
	if table.canCopyUpdate(false) {
		t.Fatal("the primary key alone can be updated")
	}
	if got := table.updateSQL(false); got != "" {
		t.Fatalf("UPDATE of the key alone = %q", got)
	}
	if !table.canCopyInsert(false) {
		t.Fatal("the key alone cannot be inserted")
	}
}
