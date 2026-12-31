package sqlformat

import "testing"

func TestFormatClausesAndSpacing(t *testing.T) {
	in := "select id,name from users where id=1 and name='a b' order by id desc"
	want := "SELECT id, name\nFROM users\nWHERE id = 1 AND name = 'a b'\nORDER BY id DESC"
	if got := Format(in); got != want {
		t.Fatalf("Format:\n got: %q\nwant: %q", got, want)
	}
}

func TestFormatInsertKeepsParens(t *testing.T) {
	in := "insert into t(a,b) values(1,2);"
	want := "INSERT INTO t(a, b)\nVALUES (1, 2);"
	if got := Format(in); got != want {
		t.Fatalf("Format:\n got: %q\nwant: %q", got, want)
	}
}

func TestFormatLeavesLiteralsAndComments(t *testing.T) {
	in := "select 'from  where', `weird name`, \"a\" /* x  y */ -- tail\nfrom t"
	want := "SELECT 'from  where', `weird name`, \"a\" /* x  y */ -- tail\nFROM t"
	if got := Format(in); got != want {
		t.Fatalf("Format:\n got: %q\nwant: %q", got, want)
	}
}

func TestFormatFunctionsAndCasts(t *testing.T) {
	in := "select count(*), max(x), y::int from t where a in (1,2)"
	want := "SELECT count(*), max(x), y::INT\nFROM t\nWHERE a IN (1, 2)"
	if got := Format(in); got != want {
		t.Fatalf("Format:\n got: %q\nwant: %q", got, want)
	}
}

func TestFormatAtSigns(t *testing.T) {
	for _, tc := range []struct {
		name, in, want string
	}{
		{
			"variables and assignment",
			"set @order:=1; select @order,@@session.sql_mode,@@version where id=@order",
			"SET @order := 1;\nSELECT @order, @@session.sql_mode, @@version\nWHERE id = @order",
		},
		{
			"quoted and unicode variable names",
			"select @'select',@`a b`,@\"a\"\"b\",@'a\\'b',@变量,@name.with$dollar",
			"SELECT @'select', @`a b`, @\"a\"\"b\", @'a\\'b', @变量, @name.with$dollar",
		},
		{
			"operators",
			"select data@>'{}',data<@'{}',data@?'$.x',doc @@ to_tsquery('x'),@-@shape",
			"SELECT data @> '{}', data <@ '{}', data @? '$.x', doc @@ to_tsquery('x'), @-@ shape",
		},
		{
			"database link and account",
			"select u.email from users@remote u where u.email='a@example.com'; create user 'app'@'localhost'",
			"SELECT u.email\nFROM users@remote u\nWHERE u.email = 'a@example.com';\nCREATE user 'app'@'localhost'",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := Format(tc.in)
			if got != tc.want {
				t.Fatalf("Format:\n got: %q\nwant: %q", got, tc.want)
			}
			if again := Format(got); again != got {
				t.Fatalf("second format changed %q to %q", got, again)
			}
		})
	}
}

func TestFormatKeepsQualifiedKeywordsAsIdentifiers(t *testing.T) {
	in := "select c.explain, c.order, c.group, c.where, c.select, c.join, c.left, c.values, c.set from t"
	want := "SELECT c.explain, c.order, c.group, c.where, c.select, c.join, c.left, c.values, c.set\nFROM t"
	if got := Format(in); got != want {
		t.Fatalf("Format:\n got: %q\nwant: %q", got, want)
	}
}

func TestFormatKeepsJoinPhrasesTogether(t *testing.T) {
	in := "select * from a left outer join b on a.id=b.id natural join c right join d on c.id=d.id cross join e join f on e.id=f.id"
	want := "SELECT *\nFROM a\nLEFT OUTER JOIN b\nON a.id = b.id\nNATURAL JOIN c\nRIGHT JOIN d\nON c.id = d.id\nCROSS JOIN e\nJOIN f\nON e.id = f.id"
	if got := Format(in); got != want {
		t.Fatalf("Format:\n got: %q\nwant: %q", got, want)
	}
}

func TestFormatKeepsStatementPhrasesTogether(t *testing.T) {
	for in, want := range map[string]string{
		"delete from t where id=1":                               "DELETE FROM t\nWHERE id = 1",
		"create or replace view v as select 1":                   "CREATE OR REPLACE VIEW v AS\nSELECT 1",
		"insert into t(a) values(1) on duplicate key update a=2": "INSERT INTO t(a)\nVALUES (1)\nON DUPLICATE KEY UPDATE a = 2",
		"select * from t where id=1 for update":                  "SELECT *\nFROM t\nWHERE id = 1 FOR UPDATE",
	} {
		if got := Format(in); got != want {
			t.Fatalf("Format(%q):\n got: %q\nwant: %q", in, got, want)
		}
	}
}

func TestFormatQualifiedKeywordInsideCast(t *testing.T) {
	in := "select distinct a.id, a.`groupType`, a.explain, a.order, a.`order`, a.state from orders a left join (select * from items where kind='x') b on a.id=b.order_id and b.`code`=a.`code` where a.`parent`=7 and a.`user_id`=42 order by CAST(a.order as unsigned),CAST(b.`order` as unsigned)"
	want := "SELECT DISTINCT a.id, a.`groupType`, a.explain, a.order, a.`order`, a.state\n" +
		"FROM orders a\n" +
		"LEFT JOIN (\n" +
		"  SELECT *\n" +
		"  FROM items\n" +
		"  WHERE kind = 'x') b\n" +
		"ON a.id = b.order_id AND b.`code` = a.`code`\n" +
		"WHERE a.`parent` = 7 AND a.`user_id` = 42\n" +
		"ORDER BY CAST(a.order AS UNSIGNED), CAST(b.`order` AS UNSIGNED)"
	if got := Format(in); got != want {
		t.Fatalf("Format:\n got: %q\nwant: %q", got, want)
	}
}

func TestFormatEmpty(t *testing.T) {
	if got := Format("  \n\t "); got != "" {
		t.Fatalf("Format(blank) = %q", got)
	}
}

func TestFormatPreservesTokens(t *testing.T) {
	in := "update t set a=-1,b=b+2 where id in (select id from u)"
	got := Format(in)
	for _, want := range []string{"UPDATE t", "SET a = -1, b = b + 2", "WHERE id IN (", "SELECT id", "FROM u)"} {
		if !contains(got, want) {
			t.Fatalf("missing %q in %q", want, got)
		}
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
