package mysqldrv

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"catdb/internal/core/backup/archive"
	"catdb/internal/dbdriver"
)

// SHOW CREATE VIEW quotes relation names. Reject unresolved qualifiers
// instead of treating an external relation as an object in the destination.
func viewDependencies(o *archive.Object, db string) error {
	ts, e := tokens(o.DDL, false)
	if e != nil {
		return e
	}
	for i, t := range ts {
		if t.value != "FROM" && t.value != "JOIN" {
			continue
		}
		j := i + 1
		for j < len(ts) && ts[j].value == "(" {
			j++
		}
		if j >= len(ts) {
			return unsafeDDL
		}
		if ts[j].value == "SELECT" {
			continue
		}
		if j+1 < len(ts) && ts[j+1].value == "." {
			if ts[j].value != ident(db) {
				return unsafeDDL
			}
			j += 2
		}
		if j >= len(ts) || !strings.HasPrefix(ts[j].value, "`") {
			return unsafeDDL
		}
		v := ts[j].value
		o.Dependencies = append(o.Dependencies, strings.ReplaceAll(v[1:len(v)-1], "``", "`"))
	}
	return nil
}

func orderViews(defs []definition) ([]definition, error) {
	views := map[string]definition{}
	for _, d := range defs {
		if d.object.Kind == "view" {
			views[d.object.Name] = d
		}
	}
	var out []definition
	visited := map[string]bool{}
	active := map[string]bool{}
	var visit func(definition) error
	visit = func(d definition) error {
		name := d.object.Name
		if visited[name] {
			return nil
		}
		if active[name] {
			return unsafeDDL
		}
		active[name] = true
		for _, dep := range d.object.Dependencies {
			if parent, ok := views[dep]; ok {
				if e := visit(parent); e != nil {
					return e
				}
			}
		}
		visited[name] = true
		out = append(out, d)
		return nil
	}
	for _, d := range defs {
		if d.object.Kind != "view" {
			out = append(out, d)
			continue
		}
		if e := visit(d); e != nil {
			return nil, e
		}
	}
	return out, nil
}

// Resolve simple static references in stored programs. Ambiguous bodies remain
// ineligible for selective restore. Dynamic statements are rejected by guard.
func programDependencies(o *archive.Object, db string, objects []archive.Object) bool {
	ts, e := tokens(o.DDL, strings.Contains(o.Meta.Attributes["sql_mode"], "NO_BACKSLASH_ESCAPES"))
	if e != nil {
		return false
	}
	relations := map[string]string{}
	routines := map[string]bool{}
	for _, obj := range objects {
		k := strings.ToUpper(obj.Name)
		switch obj.Kind {
		case "view", "table":
			if _, exists := relations[k]; exists {
				return false
			}
			relations[k] = obj.Name
		case "function":
			routines[k] = true
		}
	}
	resolved := true
	for i, t := range ts {
		v := t.value
		if strings.HasPrefix(v, "`") {
			v = strings.ReplaceAll(v[1:len(v)-1], "``", "`")
		}
		if routines[strings.ToUpper(v)] && i+1 < len(ts) && ts[i+1].value == "(" && !(i > 0 && ts[i-1].value == "FUNCTION") {
			resolved = false
		}
		switch t.value {
		case "EXECUTE", "PREPARE", "CALL", "WITH", "UNION":
			resolved = false
		case "FROM", "JOIN", "UPDATE", "INTO":
			if i == 0 || i+1 >= len(ts) {
				return false
			}
			if t.value == "UPDATE" && (ts[i-1].value == "AFTER" || ts[i-1].value == "BEFORE") {
				continue
			}
			j := i + 1
			if j+1 < len(ts) && ts[j+1].value == "." {
				if ts[j].value != ident(db) {
					return false
				}
				j += 2
			}
			if j >= len(ts) {
				return false
			}
			v := ts[j].value
			if strings.HasPrefix(v, "`") {
				v = strings.ReplaceAll(v[1:len(v)-1], "``", "`")
			}
			name, ok := relations[strings.ToUpper(v)]
			if !ok {
				return false
			}
			o.Dependencies = append(o.Dependencies, name)
			if j+1 < len(ts) && ts[j+1].value == "," {
				resolved = false
			}
		}
	}
	return resolved
}

// removalOrder only detaches keys belonging to tables in the approved set.
// Unselected views, programs, triggers and foreign-key children must survive.
func (s *backupSession) removalOrder(ctx context.Context, p *dbdriver.RestorePlan, existing []archive.Object, all bool) error {
	remove := map[string]bool{}
	for _, name := range p.Remove {
		remove[name] = true
	}
	for _, o := range existing {
		if all {
			remove[o.Kind+" "+o.Name] = true
		}
	}
	if len(remove) == 0 {
		return nil
	}
	incoming, e := s.maps(ctx, `SELECT DISTINCT REFERENCED_TABLE_NAME FROM information_schema.KEY_COLUMN_USAGE WHERE REFERENCED_TABLE_SCHEMA=? AND TABLE_SCHEMA<>?`, s.db, s.db)
	if e != nil {
		return e
	}
	for _, fk := range incoming {
		if remove["table "+fk["referenced_table_name"]] {
			return errors.New("external foreign key references target")
		}
	}
	seen := map[[2]string]bool{}
	for _, o := range existing {
		if !remove[o.Kind+" "+o.Name] {
			if o.Unknown {
				return errors.New("unresolved reverse dependency")
			}
			for _, dep := range o.Dependencies {
				if remove["table "+dep] || remove["view "+dep] {
					return fmt.Errorf("unselected %s %s depends on %s", o.Kind, o.Name, dep)
				}
			}
			continue
		}
		for _, fk := range o.Meta.Constraints {
			pair := [2]string{o.Name, fk["constraint_name"]}
			if fk["referenced_table_name"] != "" && !seen[pair] {
				p.ForeignKeys = append(p.ForeignKeys, pair)
				seen[pair] = true
			}
		}
	}
	p.Remove = nil
	for _, kind := range []string{"event", "trigger", "view", "procedure", "function", "table"} {
		for _, o := range existing {
			if o.Kind == kind && remove[o.Kind+" "+o.Name] {
				p.Remove = append(p.Remove, o.Kind+" "+o.Name)
			}
		}
	}
	return nil
}
