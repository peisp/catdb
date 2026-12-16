package structureview

import (
	"context"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"catdb/internal/dbdriver"
	"catdb/internal/nativeapp/core"
	wtab "catdb/internal/nativeapp/tab"
	"catdb/locales"
)

// fkSchemaChoices lists the names a foreign key may reference. A driver with
// a schema level lists the current database's schemas; one whose schema level
// collapsed into the database position lists its databases.
func fkSchemaChoices(a *core.App, t *wtab.TableState) *ui.Async[[]string] {
	meta := a.Deps.Metadata
	connID, db := t.ConnID, t.Db
	schemas := core.DriverCaps(a, t.ConnID).Schemas
	return ui.NewAsync(nil, func(ctx context.Context, _ struct{}) ([]string, error) {
		if meta == nil {
			return nil, nil
		}
		if schemas {
			return meta.ListSchemas(ctx, connID, db)
		}
		return meta.ListDatabases(ctx, connID)
	})
}

// fkTableChoices lists the tables a foreign key may reference, following the
// referenced schema it names.
func fkTableChoices(a *core.App, t *wtab.TableState, f *wtab.FKDraftFields) *ui.Async[[]string] {
	meta := a.Deps.Metadata
	connID, tableDB, tableSchema := t.ConnID, t.Db, t.Schema
	schemas := core.DriverCaps(a, t.ConnID).Schemas
	return ui.NewAsync(func() string { return f.ReferencedSchema.Get() },
		func(ctx context.Context, refSchema string) ([]string, error) {
			if meta == nil {
				return nil, nil
			}
			db, schema := fkNamespace(schemas, tableDB, tableSchema, refSchema)
			tables, err := meta.ListTables(ctx, connID, db, schema)
			if err != nil {
				return nil, err
			}
			names := make([]string, len(tables))
			for i, table := range tables {
				names[i] = table.Name
			}
			return names, nil
		})
}

// fkColumnChoices lists the columns of the table a foreign key references.
func fkColumnChoices(a *core.App, t *wtab.TableState, f *wtab.FKDraftFields) *ui.Async[[]string] {
	meta := a.Deps.Metadata
	connID, tableDB, tableSchema := t.ConnID, t.Db, t.Schema
	schemas := core.DriverCaps(a, t.ConnID).Schemas
	return ui.NewAsync(
		func() string { return f.ReferencedSchema.Get() + "\x00" + f.ReferencedTable.Get() },
		func(ctx context.Context, key string) ([]string, error) {
			refSchema, refTable, _ := strings.Cut(key, "\x00")
			if meta == nil || strings.TrimSpace(refTable) == "" {
				return nil, nil
			}
			db, schema := fkNamespace(schemas, tableDB, tableSchema, refSchema)
			columns, err := meta.ListColumns(ctx, connID, db, schema, refTable)
			if err != nil {
				return nil, err
			}
			names := make([]string, 0, len(columns))
			for _, column := range columns {
				names = append(names, column.Name)
			}
			return names, nil
		})
}

// fkNamespace is the database and schema to query for a referenced namespace.
// Drivers without a schema level keep the namespace in the database position,
// so a referenced schema is their database.
func fkNamespace(schemas bool, tableDB, tableSchema, refSchema string) (db, schema string) {
	refSchema = strings.TrimSpace(refSchema)
	if schemas {
		db = tableDB
		schema = refSchema
		if schema == "" {
			schema = tableSchema
		}
		return db, schema
	}
	db = refSchema
	if db == "" {
		db = tableDB
	}
	if db == "" {
		db = tableSchema
	}
	return db, ""
}

// tableOptionFields asks the server for its table option choices, as the
// MySQL driver reports them for the database editor. A driver that does not
// implement the extension has none, leaving the dialect's fallback choices.
func tableOptionFields(a *core.App, t *wtab.TableState) *ui.Async[[]dbdriver.DatabaseOptionField] {
	meta := a.Deps.Metadata
	connID := t.ConnID
	return ui.NewAsync(nil, func(ctx context.Context, _ struct{}) ([]dbdriver.DatabaseOptionField, error) {
		if meta == nil {
			return nil, nil
		}
		fields, err := meta.ListDatabaseOptionFields(ctx, connID)
		if err != nil {
			return nil, nil
		}
		return fields, nil
	})
}

// tableOptionValues resolves one table option's choices: the server's when
// its field describes them, otherwise the dialect's fallback. A dependent
// option uses the choices for the current parent value.
func tableOptionValues(dialect dbdriver.UIDialect, fields []dbdriver.DatabaseOptionField, key, parent string) []string {
	for _, field := range fields {
		if field.Key != key {
			continue
		}
		if field.DependsOn != "" {
			if options := field.OptionsBy[parent]; len(options) > 0 {
				return options
			}
			break
		}
		if len(field.Options) > 0 {
			return field.Options
		}
		break
	}
	return dialect.TableOptionChoices[key]
}

// tableOptionField finds one of the server's table option descriptors.
func tableOptionField(fields []dbdriver.DatabaseOptionField, key string) *dbdriver.DatabaseOptionField {
	for i := range fields {
		if fields[i].Key == key {
			return &fields[i]
		}
	}
	return nil
}

// insertChoice adds v to a list of choices once, preserving its order.
func insertChoice(out []string, seen map[string]bool, v string) []string {
	if seen[v] {
		return out
	}
	seen[v] = true
	return append(out, v)
}

// choiceList builds a single-choice list from values, keeping the current
// value selectable when the metadata no longer lists it. includeEmpty adds
// the "server default" entry first.
func choiceList(values []string, current string, includeEmpty bool) []string {
	seen := make(map[string]bool, len(values)+2)
	out := make([]string, 0, len(values)+2)
	if includeEmpty {
		out = append(out, "")
		seen[""] = true
	}
	for _, v := range values {
		if v = strings.TrimSpace(v); v != "" {
			out = insertChoice(out, seen, v)
		}
	}
	if current = strings.TrimSpace(current); current != "" {
		out = insertChoice(out, seen, current)
	}
	return out
}

// columnChoiceList builds a multi-choice column list. Selected columns come
// first, in their current order, so selecting another column appends to them
// rather than reordering the key columns still in place.
func columnChoiceList(values, selected []string) []string {
	seen := make(map[string]bool, len(values)+len(selected))
	out := make([]string, 0, len(values)+len(selected))
	for _, v := range selected {
		if v = strings.TrimSpace(v); v != "" {
			out = insertChoice(out, seen, v)
		}
	}
	for _, v := range values {
		if v = strings.TrimSpace(v); v != "" {
			out = insertChoice(out, seen, v)
		}
	}
	return out
}

// splitColumnNames reads the column list a foreign key's field holds.
func splitColumnNames(raw string) []string {
	parts := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == ' ' || r == '\n' || r == '\t'
	})
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// localTableColumnNames are the current draft's column names, for the
// foreign key's local columns picker.
func localTableColumnNames(t *wtab.TableState) []string {
	cols := t.DraftCols.Peek()
	out := make([]string, 0, len(cols))
	for _, col := range cols {
		if col.Edit == nil {
			continue
		}
		if name := strings.TrimSpace(col.Edit.Name.Peek()); name != "" {
			out = append(out, name)
		}
	}
	return out
}

// fkRefSchemaCell picks the foreign key's referenced schema.
func fkRefSchemaCell(a *core.App, t *wtab.TableState, schemas *ui.Async[[]string]) func(wtab.DraftFK) {
	return func(d wtab.DraftFK) {
		f := d.Edit
		if f == nil {
			return
		}
		watchFKField(a, t, d.Id, f.ReferencedSchema)
		ui.SelectNamed(f.ReferencedSchema, func() []string {
			return choiceList(schemas.Peek(), f.ReferencedSchema.Peek(), true)
		}, func(v string) string {
			if v == "" {
				return locales.StructureNoSchema()
			}
			return v
		}).Label(cellLabel(f.Name, locales.StructureReferencedSchema())).
			Disabled(func() bool { return t.Altering.Get() }).
			Style(draftCellSelect)
	}
}

// fkRefTableCell picks the foreign key's referenced table, loading the
// tables of whichever schema it names.
func fkRefTableCell(a *core.App, t *wtab.TableState) func(wtab.DraftFK) {
	return func(d wtab.DraftFK) {
		f := d.Edit
		if f == nil {
			return
		}
		tables := fkTableChoices(a, t, f)
		watchFKField(a, t, d.Id, f.ReferencedTable)
		ui.SelectNamed(f.ReferencedTable, func() []string {
			return choiceList(tables.Peek(), f.ReferencedTable.Peek(), false)
		}, func(v string) string {
			if v == "" {
				return locales.StructureSelectTable()
			}
			return v
		}).Label(cellLabel(f.Name, locales.StructureReferencedTable())).
			Disabled(func() bool { return t.Altering.Get() }).
			Style(draftCellSelect)
	}
}

// fkLocalColumnsCell picks the foreign key's local columns. The picked order
// is the order they are written into and paired with the referenced columns.
func fkLocalColumnsCell(a *core.App, t *wtab.TableState) func(wtab.DraftFK) {
	return func(d wtab.DraftFK) {
		f := d.Edit
		if f == nil {
			return
		}
		selected := ui.NewSignalFunc(splitColumnNames(f.Columns.Peek()), slices.Equal)
		ui.Watch(f.Columns.Get, func(_, _ string) {
			next := splitColumnNames(f.Columns.Peek())
			if !slices.Equal(selected.Peek(), next) {
				selected.Set(next)
			}
		})
		ui.WatchFunc(selected.Get, func(_, _ []string) {
			text := strings.Join(selected.Peek(), ", ")
			if f.Columns.Peek() != text {
				f.Columns.Set(text)
			}
		}, slices.Equal)
		watchFKField(a, t, d.Id, f.Columns)
		picker := ui.MultiSelect(selected, func() []string {
			return columnChoiceList(localTableColumnNames(t), selected.Peek())
		})
		picker.Element.Label(cellLabel(f.Name, locales.StructureFkColumnsShort()))
		picker.Placeholder(locales.StructureSelectColumns()).
			Tooltip(locales.StructureFkColumnsHint()).
			Disabled(func() bool { return t.Altering.Get() }).
			Style(draftCellSelect)
	}
}

// fkRefColumnsCell picks the foreign key's referenced columns. The picked
// order pairs them with the local columns.
func fkRefColumnsCell(a *core.App, t *wtab.TableState) func(wtab.DraftFK) {
	return func(d wtab.DraftFK) {
		f := d.Edit
		if f == nil {
			return
		}
		selected := ui.NewSignalFunc(splitColumnNames(f.ReferencedColumns.Peek()), slices.Equal)
		ui.Watch(f.ReferencedColumns.Get, func(_, _ string) {
			next := splitColumnNames(f.ReferencedColumns.Peek())
			if !slices.Equal(selected.Peek(), next) {
				selected.Set(next)
			}
		})
		ui.WatchFunc(selected.Get, func(_, _ []string) {
			text := strings.Join(selected.Peek(), ", ")
			if f.ReferencedColumns.Peek() != text {
				f.ReferencedColumns.Set(text)
			}
		}, slices.Equal)
		watchFKField(a, t, d.Id, f.ReferencedColumns)
		columns := fkColumnChoices(a, t, f)
		picker := ui.MultiSelect(selected, func() []string {
			return columnChoiceList(columns.Peek(), selected.Peek())
		})
		picker.Element.Label(cellLabel(f.Name, locales.StructureReferencedColumns()))
		picker.Placeholder(locales.StructureSelectColumns()).
			Tooltip(locales.StructureFkColumnsHint()).
			Disabled(func() bool { return t.Altering.Get() }).
			Style(draftCellSelect)
	}
}
