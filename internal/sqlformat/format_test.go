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
