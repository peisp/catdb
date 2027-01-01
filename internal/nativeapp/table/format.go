package table

import (
	"fmt"
	"strings"

	"catdb/internal/dbdriver"
)

func IndexColumns(ix dbdriver.IndexInfo) string {
	parts := make([]string, 0, len(ix.Columns))
	for _, c := range ix.Columns {
		if c.Order != "" {
			parts = append(parts, c.Name+" "+c.Order)
		} else {
			parts = append(parts, c.Name)
		}
	}
	return strings.Join(parts, ", ")
}

func FKReference(fk dbdriver.ForeignKeyInfo) string {
	table := fk.ReferencedTable
	if fk.ReferencedSchema != "" {
		table = fk.ReferencedSchema + "." + table
	}
	return fmt.Sprintf("%s(%s)", table, strings.Join(fk.ReferencedColumns, ", "))
}
