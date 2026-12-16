package blhealth

import (
	"errors"
	"strings"
	"testing"
)

func TestReportStatusAndProblems(t *testing.T) {
	r := Report{Checks: []Check{
		{Name: "invsysDB"},
		{Name: "usersDB", Err: errors.New(`pq: password authentication failed for user "x"`), Hint: "h", Field: "f"},
	}}
	if r.Ready() {
		t.Fatal("must not be ready")
	}
	if s := r.Status(); s["invsysDB"] != "ok" || s["usersDB"] != "fail" {
		t.Fatalf("bad status: %v", s)
	}
	if p := r.Problems(); len(p) != 1 || !strings.HasPrefix(p[0], "usersDB:") {
		t.Fatalf("bad problems: %v", p)
	}
}

func TestCleanErrorHidesPassword(t *testing.T) {
	got := cleanError(errors.New("dial host=x password=SECRET dbname=y"))
	if strings.Contains(got, "SECRET") {
		t.Fatalf("password leaked: %s", got)
	}
}

func TestHints(t *testing.T) {
	cases := map[string]string{
		`pq: password authentication failed for user "invsys_app"`: "invsyspass",
		`pq: database "invsys" does not exist`:                     "sql/00",
		`dial tcp 127.0.0.1:5432: connect: connection refused`:     "PostgreSQL not reachable",
		`missing invsys connection config (invsyshost, ...)`:       "connection.json",
		`missing tables [public.tbl_inv_company]`:                  "sql/ scripts",
	}
	for msg, want := range cases {
		if got := hintFor(errors.New(msg), "invsys"); !strings.Contains(got, want) {
			t.Errorf("%q: hint %q should contain %q", msg, got, want)
		}
	}
}
