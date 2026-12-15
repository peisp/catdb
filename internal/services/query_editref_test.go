package services

import "testing"

func TestExtractTableRef(t *testing.T) {
	cases := []struct {
		name               string
		sql                string
		db, schema         string
		schemaLevel        bool
		wantDB, wantSchema string
		wantTable          string
		want               bool
	}{
		{
			name: "mysql unqualified uses the tab database",
			sql:  "SELECT id, name FROM users WHERE id = 1", db: "shop",
			want: true, wantDB: "shop", wantTable: "users",
		},
		{
			name: "mysql qualified",
			sql:  "SELECT * FROM `other`.`users`", db: "shop",
			want: true, wantDB: "other", wantTable: "users",
		},
		{
			name: "mysql rejects three parts",
			sql:  "SELECT * FROM db.schema.users", db: "shop",
			want: false,
		},
		{
			name: "postgres unqualified keeps database and schema",
			sql:  "SELECT * FROM users", db: "shop", schema: "sales", schemaLevel: true,
			want: true, wantDB: "shop", wantSchema: "sales", wantTable: "users",
		},
		{
			name: "postgres schema qualified",
			sql:  "SELECT * FROM sales.users", db: "shop", schema: "public", schemaLevel: true,
			want: true, wantDB: "shop", wantSchema: "sales", wantTable: "users",
		},
		{
			name: "postgres database schema table",
			sql:  `SELECT * FROM "shop"."sales"."users"`, db: "other", schema: "public", schemaLevel: true,
			want: true, wantDB: "shop", wantSchema: "sales", wantTable: "users",
		},
		{
			name: "joined query is not editable",
			sql:  "SELECT * FROM users u JOIN orders o ON o.user_id = u.id", db: "shop",
			want: false,
		},
		{
			name: "joined query across lines is not editable",
			sql:  "SELECT * FROM users u\nJOIN orders o ON o.user_id = u.id", db: "shop",
			want: false,
		},
		{
			name: "no namespace selected",
			sql:  "SELECT * FROM users",
			want: false,
		},
	}
	for _, c := range cases {
		got := extractTableRef(c.sql, c.db, c.schema, c.schemaLevel)
		if !c.want {
			if got != nil {
				t.Errorf("%s: got %+v, want nil", c.name, got)
			}
			continue
		}
		if got == nil {
			t.Errorf("%s: got nil", c.name)
			continue
		}
		if got.DB != c.wantDB || got.Schema != c.wantSchema || got.Table != c.wantTable ||
			got.SchemaLevel != c.schemaLevel {
			t.Errorf("%s: got %+v", c.name, got)
		}
	}
}
