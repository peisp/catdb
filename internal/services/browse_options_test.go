package services

import "testing"

func TestBrowseOrder(t *testing.T) {
	got := browseOrder(fakeDialect{}, []BrowseSort{{Column: "a"}, {Column: "b", Desc: true}}, "")
	if want := `"a" ASC, "b" DESC`; got != want {
		t.Fatalf("order = %q, want %q", got, want)
	}
	if got := browseOrder(fakeDialect{}, nil, " name DESC "); got != "name DESC" {
		t.Fatalf("advanced order = %q", got)
	}
	if got := browseOrder(fakeDialect{}, nil, ""); got != "" {
		t.Fatalf("empty order = %q", got)
	}
}
