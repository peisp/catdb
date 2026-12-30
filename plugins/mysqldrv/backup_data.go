package mysqldrv

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"catdb/internal/core/backup/archive"
	"catdb/internal/dbdriver"
)

// Data-only recovery keeps existing constraints. Require the entire connected
// FK component, including incoming references, before clearing any rows.
func (s *backupSession) dataChecks(ctx context.Context, defs []definition) ([]string, error) {
	selected := map[string]bool{}
	for _, d := range defs {
		selected[d.object.Name] = true
	}
	rows, e := s.maps(ctx, `SELECT TABLE_SCHEMA,TABLE_NAME,CONSTRAINT_NAME,COLUMN_NAME,REFERENCED_TABLE_SCHEMA,REFERENCED_TABLE_NAME,REFERENCED_COLUMN_NAME
 FROM information_schema.KEY_COLUMN_USAGE WHERE REFERENCED_TABLE_NAME IS NOT NULL
 AND (TABLE_SCHEMA=? OR REFERENCED_TABLE_SCHEMA=?) ORDER BY TABLE_SCHEMA,TABLE_NAME,CONSTRAINT_NAME,ORDINAL_POSITION`, s.db, s.db)
	if e != nil {
		return nil, e
	}
	type key struct{ child, parent, name string }
	type clauses struct{ present, join []string }
	constraints := map[key]*clauses{}
	var order []key
	for _, r := range rows {
		k := key{r["table_name"], r["referenced_table_name"], r["constraint_name"]}
		child := r["table_schema"] == s.db && selected[k.child]
		parent := r["referenced_table_schema"] == s.db && selected[k.parent]
		if !child && !parent {
			continue
		}
		if !child || !parent {
			return nil, fmt.Errorf("unselected reference %s → %s", k.child, k.parent)
		}
		c := constraints[k]
		if c == nil {
			c = &clauses{}
			constraints[k] = c
			order = append(order, k)
		}
		col := "c." + ident(r["column_name"])
		c.present = append(c.present, col+" IS NOT NULL")
		c.join = append(c.join, "p."+ident(r["referenced_column_name"])+"="+col)
	}
	var checks []string
	for _, k := range order {
		c := constraints[k]
		checks = append(checks, "SELECT EXISTS(SELECT 1 FROM "+ident(k.child)+" c WHERE "+strings.Join(c.present, " AND ")+" AND NOT EXISTS(SELECT 1 FROM "+ident(k.parent)+" p WHERE "+strings.Join(c.join, " AND ")+"))")
	}
	return checks, nil
}

// All selected tables have been checked for InnoDB and absence of triggers.
// Verify actual references before COMMIT, including circular and composite keys.
func (s *backupSession) restoreData(ctx context.Context, r *archive.Reader, defs []definition, plan dbdriver.RestorePlan, p dbdriver.BackupProgress) error {
	checks, e := s.dataChecks(ctx, defs)
	if e != nil {
		return e
	}
	if _, e = s.ExecContext(ctx, "SET SESSION sql_mode=?", r.Database["sqlMode"]); e != nil {
		return e
	}
	if _, e = s.ExecContext(ctx, dataMode); e != nil {
		return e
	}
	if len(checks) > 0 {
		if _, e = s.ExecContext(ctx, "SET SESSION foreign_key_checks=0"); e != nil {
			return e
		}
		defer func() {
			cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer cancel()
			_, _ = s.ExecContext(cleanup, "SET SESSION foreign_key_checks=1")
		}()
	}
	if _, e = s.ExecContext(ctx, "START TRANSACTION"); e != nil {
		return e
	}
	committed := false
	defer func() {
		if !committed {
			cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer cancel()
			_, _ = s.ExecContext(cleanup, "ROLLBACK")
		}
	}()
	for _, label := range plan.Remove {
		_, name, _ := strings.Cut(label, " ")
		if _, e = s.ExecContext(ctx, "DELETE FROM "+ident(name)); e != nil {
			return e
		}
	}
	var pending int64
	for _, d := range defs {
		e = writeRows(ctx, r, d.object, s, nil, func(_ string, _, n, b int64) error { pending += n; return p("loading "+d.object.Name, 0, 0, b) })
		if e != nil {
			return e
		}
	}
	for _, q := range checks {
		var broken bool
		if e = s.QueryRowContext(ctx, q).Scan(&broken); e != nil {
			return e
		}
		if broken {
			return errors.New("foreign key validation failed")
		}
	}
	if _, e = s.ExecContext(ctx, "COMMIT"); e != nil {
		return e
	}
	committed = true
	return p("completed data", int64(len(defs)), pending, 0)
}

const dataMode = "SET SESSION sql_mode=CONCAT_WS(',',NULLIF(TRIM(BOTH ',' FROM REPLACE(REPLACE(CONCAT(',',@@sql_mode,','),',NO_ZERO_DATE,',','),',NO_ZERO_IN_DATE,',',')),''),'NO_AUTO_VALUE_ON_ZERO','STRICT_ALL_TABLES')"
