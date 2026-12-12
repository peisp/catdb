package nativeapp

import (
	"slices"
	"testing"

	"catdb/internal/dbdriver"
	"catdb/internal/nativeapp/query"
	tbl "catdb/internal/nativeapp/table"
	"catdb/internal/services"
)

func TestSQLSuggestions(t *testing.T) {
	tbl := tbl.NewTableState("1", "db", "", "t", false)
	tbl.Browse.Set(&services.BrowseResult{Columns: []dbdriver.ColumnMeta{
		{Name: "id"},
		{Name: "name"},
		{Name: "email"},
	}})

	cases := []struct {
		prefix string
		order  bool
		want   []string
	}{
		// A word shows with the phrases it belongs to, exact first.
		{"in", false, []string{"IN", "NOT IN"}},
		{"is", false, []string{"IS", "IS NOT", "IS NOT NULL", "IS NULL"}},
		{"not", false, []string{"NOT", "NOT IN", "NOT LIKE", "IS NOT", "IS NOT NULL"}},
		{"like", false, []string{"LIKE", "NOT LIKE"}},
		{"null", false, []string{"NULL", "IS NOT NULL", "IS NULL"}},
		{"i", false, []string{"id", "IN", "IS", "IS NOT", "IS NOT NULL", "IS NULL", "NOT IN"}},
		// Operators complete from their symbols.
		{">", false, []string{">", ">="}},
		{"!", false, []string{"!="}},
		// A complete word alone is no suggestion, so Enter runs the filter.
		{"=", false, nil},
		{"and", false, nil},
		// ORDER BY has its own words.
		{"a", true, []string{"ASC"}},
		{"d", true, []string{"DESC"}},
	}
	for _, c := range cases {
		var got []string
		for _, it := range query.SQLSuggestions(tbl, c.order, c.prefix) {
			got = append(got, it.Word)
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%q (order %v): got %q, want %q", c.prefix, c.order, got, c.want)
		}
	}
}
