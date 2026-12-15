package tab

import (
	"strings"

	"github.com/egoist/mygo/ui/editor"

	"catdb/internal/dbdriver"
)

// CompletionTable is one table or view the SQL editor can complete.
type CompletionTable struct {
	Name    string
	View    bool
	Comment string
}

// CompletionScope is the completion metadata of one database/schema scope.
// TablesLoaded says the table list was read (an error leaves it empty, so a
// broken lookup is not retried on every keystroke); Columns holds each
// table's columns by lower-case table name, an entry appearing once they
// were read.
type CompletionScope struct {
	Tables       []CompletionTable
	TablesLoaded bool
	Columns      map[string][]dbdriver.ColumnMeta
	ColumnLoads  map[string]bool
}

// CompletionCatalog is a query tab's metadata cache for completion and
// hints. It lives on the main thread: metadata is loaded in the background
// and stored from a ui.Post callback. Column lookups are lazy, done when a
// statement references the table or a qualifier asks for it.
type CompletionCatalog struct {
	Scopes map[string]*CompletionScope
	Loads  map[string]bool
	// Pending is the latest completion request, so a metadata load that
	// started earlier can refresh the list for the caret's current text.
	Pending *editor.CompletionRequest
}

func NewCompletionCatalog() *CompletionCatalog {
	return &CompletionCatalog{
		Scopes: map[string]*CompletionScope{},
		Loads:  map[string]bool{},
	}
}

// ScopeKey names one database/schema scope of the catalog.
func ScopeKey(db, schema string) string {
	if schema == "" {
		return db
	}
	return db + "/" + schema
}

// Scope returns the scope of db/schema, making it when absent.
func (c *CompletionCatalog) Scope(db, schema string) *CompletionScope {
	key := ScopeKey(db, schema)
	scope := c.Scopes[key]
	if scope == nil {
		scope = &CompletionScope{
			Columns:     map[string][]dbdriver.ColumnMeta{},
			ColumnLoads: map[string]bool{},
		}
		c.Scopes[key] = scope
	}
	return scope
}

// LookupScope returns the scope of db/schema without making it.
func (c *CompletionCatalog) LookupScope(db, schema string) *CompletionScope {
	if c == nil {
		return nil
	}
	return c.Scopes[ScopeKey(db, schema)]
}

// LookupTable finds a table of a scope by name, case-insensitively.
func (s *CompletionScope) LookupTable(name string) (CompletionTable, bool) {
	if s == nil {
		return CompletionTable{}, false
	}
	for _, t := range s.Tables {
		if strings.EqualFold(t.Name, name) {
			return t, true
		}
	}
	return CompletionTable{}, false
}

// ColumnsOf returns a scope table's columns and whether they were read.
func (s *CompletionScope) ColumnsOf(table string) ([]dbdriver.ColumnMeta, bool) {
	if s == nil {
		return nil, false
	}
	cols, ok := s.Columns[strings.ToLower(table)]
	return cols, ok
}
