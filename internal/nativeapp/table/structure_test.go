package table

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"catdb/internal/dbdriver"
	wtab "catdb/internal/nativeapp/tab"
)

func TestEmptyColumnDraftUsesDescriptorDefaults(t *testing.T) {
	col := emptyColumnDraft(dbdriver.UIDialect{DefaultColumnType: "varchar", DefaultColumnParams: "255"})
	if col.Name != "" || col.NativeType != "VARCHAR(255)" || !col.Nullable ||
		col.IsPrimaryKey || col.IsAutoIncrement || col.Default != nil {
		t.Fatalf("default column = %+v", col)
	}

	fallback := emptyColumnDraft(dbdriver.UIDialect{TypeGroups: []dbdriver.UITypeGroup{
		{Key: "string", Types: []string{"TEXT", "VARCHAR"}},
	}})
	if fallback.NativeType != "TEXT" {
		t.Fatalf("fallback type = %q", fallback.NativeType)
	}
	if got := emptyColumnDraft(dbdriver.UIDialect{}).NativeType; got != "VARCHAR" {
		t.Fatalf("empty descriptor type = %q", got)
	}
}

func TestColumnTypeFormatDefaultsToNoParams(t *testing.T) {
	dialect := dbdriver.UIDialect{TypeFormats: map[string]dbdriver.UITypeFormat{
		"VARCHAR": {Kind: "length", ParamsRequired: true},
		"INT":     {Kind: ""},
	}}
	if got := ColumnTypeFormat(dialect, "varchar"); got.Kind != "length" || !got.ParamsRequired {
		t.Fatalf("varchar format = %+v", got)
	}
	if got := ColumnTypeFormat(dialect, "int"); got.Kind != "none" {
		t.Fatalf("empty kind = %q, want none", got.Kind)
	}
	if got := ColumnTypeFormat(dialect, "TEXT"); got.Kind != "none" {
		t.Fatalf("missing type = %q, want none", got.Kind)
	}
}

func TestColumnTypeAliasesAndModifiers(t *testing.T) {
	dialect := dbdriver.UIDialect{
		TypeAliases: map[string]string{
			"CHARACTER VARYING":           "VARCHAR",
			"TIMESTAMP WITH TIME ZONE":    "TIMESTAMPTZ",
			"TIMESTAMP WITHOUT TIME ZONE": "TIMESTAMP",
		},
		TypeFormats: map[string]dbdriver.UITypeFormat{
			"VARCHAR":     {Kind: "length"},
			"TIMESTAMPTZ": {Kind: "fractionalSeconds"},
		},
	}
	for _, tt := range []struct{ native, base, params string }{
		{"character varying(64)", "VARCHAR", "64"},
		{"VARCHAR(64)", "VARCHAR", "64"},
		{"timestamp(6) with time zone", "TIMESTAMPTZ", "6"},
		{"timestamp without time zone", "TIMESTAMP", ""},
		{"character varying(64)[]", "VARCHAR[]", "64"},
		{"timestamp(6) with time zone[]", "TIMESTAMPTZ[]", "6"},
		{"text", "text", ""},
	} {
		base, params, unsigned := SplitColumnTypeFor(dialect, tt.native)
		if base != tt.base || params != tt.params || unsigned {
			t.Errorf("SplitColumnTypeFor(%q) = %q, %q, %v; want %q, %q, false",
				tt.native, base, params, unsigned, tt.base, tt.params)
		}
	}

	base, params, _ := SplitColumnType("timestamp(6) without time zone")
	if base != "timestamp without time zone" || params != "6" {
		t.Fatalf("generic split = %q, %q", base, params)
	}
	if got := ComposeColumnType(base, params, false); got != "timestamp(6) without time zone" {
		t.Fatalf("generic compose = %q", got)
	}
	if got := ComposeColumnType("VARCHAR[]", "64", false); got != "VARCHAR(64)[]" {
		t.Fatalf("array compose = %q", got)
	}
	if got := ComposeColumnType("TIMESTAMPTZ", "6", false); got != "TIMESTAMPTZ(6)" {
		t.Fatalf("alias compose = %q", got)
	}
	if got := ColumnTypeFormat(dialect, "VARCHAR[]"); got.Kind != "length" {
		t.Fatalf("array format = %+v", got)
	}
}

func TestOptionMapHonorsDialectTableOptions(t *testing.T) {
	tst := &wtab.TableState{
		OptEngine:  ui.NewSignal("InnoDB"),
		OptCharset: ui.NewSignal("utf8mb4"),
		OptCollate: ui.NewSignal("utf8mb4_bin"),
	}
	all := optionMap(tst, dbdriver.UIDialect{
		TableOptions: []string{"engine", "charset", "collation"},
	})
	if len(all) != 3 || all["engine"] != "InnoDB" || all["charset"] != "utf8mb4" || all["collation"] != "utf8mb4_bin" {
		t.Fatalf("all options = %+v", all)
	}
	if got := optionMap(tst, dbdriver.UIDialect{}); len(got) != 0 {
		t.Fatalf("unsupported options still reached the draft: %+v", got)
	}
}
