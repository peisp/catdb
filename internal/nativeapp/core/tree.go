package core

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"catdb/internal/dbdriver"
)

type TreeKind uint8

// TreeNode is one row of the object tree. Children are filled lazily as the
// user expands the node.
type TreeNode struct {
	Key     string
	Kind    TreeKind
	Label   string
	Db      string
	Schema  string
	Table   string
	QueryID string
	Sql     string
	Column  dbdriver.ColumnMeta
	Count   *ui.Signal[int] // category rows show the loaded child count
	Kids    []*TreeNode
	Loaded  bool
}

// TreeState is the object tree under the connection list for the selected
// live connection.
type TreeState struct {
	ConnID string
	Driver string

	Open          *ui.Set[string]
	Sel           *ui.Signal[string]
	Roots         *ui.Signal[[]*TreeNode]
	Version       *ui.Signal[int]
	Loading       *ui.Signal[bool]
	LoadedRoots   *ui.Signal[bool]
	Err           *ui.Signal[string]
	Filter        *ui.Signal[string]
	FilterOpen    *ui.Signal[bool]
	OnlyDBs       *ui.Signal[[]string] // nil follows all databases, [] hides all
	DBFilterSaved <-chan struct{}      // latest queued write, shared across connection switches
	DBFilterOpen  *ui.Signal[bool]

	// Generation invalidates earlier loads even when a refresh reuses the same connection.
	Generation  uint64
	LoadingKeys map[string]bool
}

func (t *TreeState) Reset(connID, driver string) {
	t.Generation++
	t.ConnID = connID
	t.Driver = driver
	t.Open.Clear()
	t.Sel.Set("")
	t.Roots.Set(nil)
	t.Version.Update(func(v int) int { return v + 1 })
	t.Loading.Set(false)
	t.LoadedRoots.Set(false)
	t.Err.Set("")
	t.Filter.Set("")
	t.FilterOpen.Set(false)
	t.OnlyDBs.Set(nil)
	t.DBFilterOpen.Set(false)
	t.LoadingKeys = map[string]bool{}
}

// DatabaseRoots applies the database selection before object name search.
func (t *TreeState) DatabaseRoots() []*TreeNode {
	roots, only := t.Roots.Get(), t.OnlyDBs.Get()
	if only == nil {
		return roots
	}
	selected := make(map[string]bool, len(only))
	for _, db := range only {
		selected[db] = true
	}
	kept := make([]*TreeNode, 0, len(only))
	for _, n := range roots {
		if n.Kind != TreeDatabase || selected[n.Db] {
			kept = append(kept, n)
		}
	}
	return kept
}

// VisibleRoots filters the loaded tree by label, keeping ancestors of a match
// (and the children of a matched row). Unloaded branches stay hidden until
// they are expanded once.
func (t *TreeState) VisibleRoots() []*TreeNode {
	q := strings.ToLower(strings.TrimSpace(t.Filter.Get()))
	roots := t.DatabaseRoots()
	if q == "" {
		return roots
	}
	return filterTreeNodes(roots, q, t)
}

// Children is the tree's child function. A node not loaded yet reports an
// empty non-nil slice so the row keeps its arrow and can trigger the load.
func (t *TreeState) Children(n *TreeNode) []*TreeNode {
	t.Version.Get()
	if t.LoadingKeys[n.Key] {
		return []*TreeNode{{Key: "loading:" + n.Key, Kind: TreeLoading}}
	}
	if !n.Loaded && n.Loadable() {
		return emptyKids
	}
	return n.Kids
}

func (n *TreeNode) Loadable() bool {
	switch n.Kind {
	case TreeDatabase, TreeTables, TreeViews, TreeQueries, TreeTable, TreeView:
		return true
	}
	return false
}

// groupNodeKind says whether a node is a category header.
func (n *TreeNode) GroupKind() bool {
	switch n.Kind {
	case TreeTables, TreeViews, TreeQueries:
		return true
	}
	return false
}

// Find returns the node with key, walking the loaded roots.
func (t *TreeState) Find(key string) *TreeNode {
	var walk func(nodes []*TreeNode) *TreeNode
	walk = func(nodes []*TreeNode) *TreeNode {
		for _, n := range nodes {
			if n.Key == key {
				return n
			}
			if found := walk(n.Kids); found != nil {
				return found
			}
		}
		return nil
	}
	return walk(t.Roots.Peek())
}

const (
	TreeDatabase TreeKind = iota
	TreeSchema
	TreeTables
	TreeViews
	TreeQueries
	TreeTable
	TreeView
	TreeQuery
	TreeColumn
	TreeEmpty
	// TreeLoading is a branch's children being read: a spinner where they
	// will show, so a slow server does not leave the tree looking stuck.
	TreeLoading
)

// emptyKids is a non-nil empty slice: the tree shows a disclosure arrow for a
// node whose children are not loaded yet, and calls the loader when it opens.
var emptyKids = []*TreeNode{}

func filterTreeNodes(nodes []*TreeNode, q string, t *TreeState) []*TreeNode {
	out := make([]*TreeNode, 0, len(nodes))
	for _, n := range nodes {
		if n.Kind == TreeEmpty {
			continue
		}
		kids := t.Children(n)
		kept := filterTreeNodes(kids, q, t)
		match := strings.Contains(strings.ToLower(n.Label), q)
		if !match && len(kept) == 0 {
			continue
		}
		cp := *n
		if match {
			cp.Kids = kids
			cp.Loaded = n.Loaded
		} else {
			cp.Kids = kept
			cp.Loaded = true
		}
		out = append(out, &cp)
	}
	return out
}
