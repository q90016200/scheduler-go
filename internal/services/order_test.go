package services

import "testing"

func TestOrderBy(t *testing.T) {
	allowed := map[string]bool{"name": true}
	for _, c := range []struct{ field, order, want string }{
		{"", "", "t.created_at DESC, t.id DESC"},
		{"id; DROP TABLE t", "asc", "t.created_at DESC, t.id DESC"},
		{"name", "", "t.name ASC, t.id ASC"},
		{"name", "desc", "t.name DESC, t.id DESC"},
		{"name", "x", "t.name ASC, t.id ASC"},
	} {
		if got := orderBy("t", allowed, c.field, c.order, "created_at", "DESC"); got != c.want {
			t.Errorf("orderBy(%q, %q) = %q, want %q", c.field, c.order, got, c.want)
		}
	}
	if got, want := orderBy("l", nil, "", "", "attempt_number", "ASC"), "l.attempt_number ASC, l.id ASC"; got != want {
		t.Errorf("got %q want %q", got, want)
	}
}
