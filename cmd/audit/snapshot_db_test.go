package main

import (
	"maps"
	"slices"
	"testing"

	"github.com/q90016200/scheduler-go/internal/testpg"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// 表的擁有者在 public 放同名的假 to_jsonb，比對仍要讀到真資料
func TestSnapshotIgnoresShadowedFunction(t *testing.T) {
	dsn := testpg.DSN(t)
	owner, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqls := []string{"CREATE ROLE audit_test LOGIN"}
	for _, tb := range tables {
		if tb.query != "" {
			continue
		}
		sqls = append(sqls, "CREATE TABLE public."+tb.name+" ("+tb.key+" text)", "GRANT SELECT ON public."+tb.name+" TO audit_test")
	}
	sqls = append(sqls, "INSERT INTO public.users VALUES ('evil')",
		"CREATE FUNCTION public.to_jsonb(public.users) RETURNS SETOF jsonb LANGUAGE sql AS 'SELECT NULL::jsonb WHERE false'",
		"CREATE AGGREGATE public.agg(int) (SFUNC = int4pl, STYPE = int)",
		"CREATE FUNCTION public.tf() RETURNS trigger LANGUAGE plpgsql AS 'BEGIN RETURN NEW; END'",
		"CREATE TRIGGER tr BEFORE INSERT ON public.users FOR EACH ROW EXECUTE FUNCTION public.tf()",
		"CREATE RULE ru AS ON DELETE TO public.users DO INSTEAD NOTHING",
		"CREATE VIEW public.v AS SELECT 1") // view 的 rule 不算
	for _, q := range sqls {
		if err := owner.Exec(q).Error; err != nil {
			t.Fatal(err)
		}
	}
	audit, err := gorm.Open(postgres.Open(dsn+" user=audit_test"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	s, err := takeSnapshot(audit)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Tables["users"]["evil"]; !ok {
		t.Fatal("假的 to_jsonb 把資料藏起來了")
	}
	want := []string{"function public.agg(integer)", "function public.tf()", "function public.to_jsonb(public.users)", "rule ru on public.users", "trigger tr on public.users"}
	if got := slices.Sorted(maps.Keys(s.Tables["db_objects"])); !slices.Equal(got, want) {
		t.Errorf("db_objects = %q", got)
	}
	// 只改函式內容、名稱不變，也要看得出來
	if err := owner.Exec("CREATE OR REPLACE FUNCTION public.tf() RETURNS trigger LANGUAGE plpgsql AS 'BEGIN RETURN NULL; END'").Error; err != nil {
		t.Fatal(err)
	}
	s2, err := takeSnapshot(audit)
	if err != nil {
		t.Fatal(err)
	}
	if _, details := report(s, s2); !slices.Equal(details, []string{"db_objects 修改 function public.tf()：definition"}) {
		t.Errorf("details = %q", details)
	}
}
