package services

import (
	"strings"

	"catdb/internal/dbdriver"
)

// BrowseOptions narrows the page BrowseTable reads: the page, the raw SQL
// snippets for WHERE and ORDER BY, and the columns the headers order by.
type BrowseOptions struct {
	Limit   int
	Offset  int
	Where   string
	OrderBy string
	Sorts   []BrowseSort
}

// BrowseSort is one column the data browser orders by; sorts apply in the
// order they come.
type BrowseSort struct {
	Column string
	Desc   bool
}

// browseOrder renders the headers' sort into an ORDER BY clause: the columns
// in their order, each quoted with its direction. The advanced ORDER BY
// orders the rows when the headers sort nothing.
func browseOrder(dia dbdriver.Dialect, sorts []BrowseSort, advanced string) string {
	if len(sorts) > 0 {
		parts := make([]string, 0, len(sorts))
		for _, so := range sorts {
			if so.Column == "" {
				continue
			}
			dir := " ASC"
			if so.Desc {
				dir = " DESC"
			}
			parts = append(parts, dia.QuoteIdentifier(so.Column)+dir)
		}
		if len(parts) > 0 {
			return strings.Join(parts, ", ")
		}
	}
	return strings.TrimSpace(advanced)
}
