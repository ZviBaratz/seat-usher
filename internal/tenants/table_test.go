package tenants

import (
	"errors"
	"reflect"
	"slices"
	"testing"
)

// twoTenants is a table that keeps two tenants apart, with one of each kind of borrowing.
func twoTenants() Table {
	return Table{
		Pools:    map[string][]string{"work": {"work-0", "work-1"}, "home": {"home-0"}, "idle": {}},
		Spill:    map[string][]string{"work": {"home-0"}},
		Overflow: map[string][]string{"home": {"work-1"}},
	}
}

// refusalOf is the pool refusal a lookup ended in, or empty when it ended in members.
func refusalOf(t *testing.T, table Table, resolution Resolution) string {
	t.Helper()
	_, err := table.MembersFor(resolution)
	if err == nil {
		return ""
	}
	var poolError *PoolError
	if !errors.As(err, &poolError) {
		t.Fatalf("the error is %T, want a *PoolError: %v", err, err)
	}
	return poolError.Message
}

// A tenant gets its own pool, its own spill and its own overflow, and nothing of another tenant's.
func TestMembersForGivesATenantItsOwnPasses(t *testing.T) {
	work, err := twoTenants().MembersFor(Resolution{Tenant: "work"})
	if err != nil {
		t.Fatalf("a tenant with a pool was refused: %v", err)
	}
	want := Members{Pool: []string{"work-0", "work-1"}, Spill: []string{"home-0"}}
	if !reflect.DeepEqual(work, want) {
		t.Errorf("members = %+v, want %+v", work, want)
	}

	home, err := twoTenants().MembersFor(Resolution{Tenant: "home"})
	if err != nil {
		t.Fatalf("a tenant with a pool was refused: %v", err)
	}
	want = Members{Pool: []string{"home-0"}, Overflow: []string{"work-1"}}
	if !reflect.DeepEqual(home, want) {
		t.Errorf("members = %+v, want %+v", home, want)
	}
}

// Every way of having no pool is a refusal. "Every registered seat" is the one answer a table that
// keeps tenants apart must never give, and each of these once gave it.
func TestMembersForRefusesRatherThanWidenThePool(t *testing.T) {
	rows := []struct {
		name       string
		resolution Resolution
		want       string
	}{
		{"a tenant the table does not name", Resolution{Tenant: "nosuchtenant"},
			"tenant 'nosuchtenant' has no CLAUDE_TENANT_POOL entry — refusing to widen the pool to every account"},
		{"a tenant whose pool is empty", Resolution{Tenant: "idle"},
			"tenant 'idle' has an EMPTY CLAUDE_TENANT_POOL entry — refusing to widen the pool to every account"},
		{"no tenant, and the resolver said why", Resolution{State: "bad-table", Why: "line 3 is not an assignment"},
			"the tenant table is configured but resolved nothing (bad-table: line 3 is not an assignment) — refusing to widen the pool to every account"},
		{"no tenant, and the resolver gave a state alone", Resolution{State: "none"},
			"the tenant table is configured but resolved nothing (none) — refusing to widen the pool to every account"},
		{"no tenant, and no resolver ran", Resolution{},
			"the tenant table is configured but resolved nothing (no state) — refusing to widen the pool to every account"},
	}
	for _, row := range rows {
		if got := refusalOf(t, twoTenants(), row.resolution); got != row.want {
			t.Errorf("%s: refusal = %q, want %q", row.name, got, row.want)
		}
	}
}

// The table's rows "a tenant whose pool entry is empty is exit 4 too" and "...as is one of only
// spaces". An entry of blanks split into no names, and an empty list of names was once read as
// every seat on the machine.
func TestSplitEntrySplitsAsTheShellDoes(t *testing.T) {
	rows := []struct {
		name  string
		entry string
		want  []string
	}{
		{"names with a blank between them", "work-0 work-1", []string{"work-0", "work-1"}},
		{"blanks, tabs and line breaks all separate", " work-0\t\twork-1\nhome-0  ", []string{"work-0", "work-1", "home-0"}},
		{"an empty entry names no seat", "", nil},
		{"an entry of only spaces names no seat", "   ", nil},
		// The shell does not split on a carriage return, so it stays part of the name.
		{"a carriage return is part of a name", "work-0\r work-1", []string{"work-0\r", "work-1"}},
	}
	for _, row := range rows {
		got := SplitEntry(row.entry)
		if !slices.Equal(got, row.want) {
			t.Errorf("%s: SplitEntry(%q) = %q, want %q", row.name, row.entry, got, row.want)
		}
	}

	onlySpaces := Table{Pools: map[string][]string{"t": SplitEntry("   "), "other": SplitEntry("a1")}}
	want := "tenant 't' has an EMPTY CLAUDE_TENANT_POOL entry — refusing to widen the pool to every account"
	if got := refusalOf(t, onlySpaces, Resolution{Tenant: "t"}); got != want {
		t.Errorf("a pool entry of only spaces: refusal = %q, want %q", got, want)
	}
}

// A machine with no table has one flat pool, and an empty one means every registered seat.
func TestMembersForFallsBackToTheFlatPool(t *testing.T) {
	everySeat, err := Table{}.MembersFor(Resolution{})
	if err != nil {
		t.Fatalf("a machine with no table was refused: %v", err)
	}
	if len(everySeat.Pool) != 0 || len(everySeat.Spill) != 0 || len(everySeat.Overflow) != 0 {
		t.Errorf("members = %+v, want none named, which is every registered seat", everySeat)
	}

	flat := []string{"home-0", "home-1"}
	named, err := Table{FlatPool: flat}.MembersFor(Resolution{})
	if err != nil {
		t.Fatalf("a flat pool was refused: %v", err)
	}
	if !reflect.DeepEqual(named.Pool, flat) {
		t.Errorf("pool = %v, want the flat pool %v", named.Pool, flat)
	}

	// A table that resolved no tenant still has its flat pool to fall back on.
	withTable := twoTenants()
	withTable.FlatPool = flat
	if got := refusalOf(t, withTable, Resolution{State: "none"}); got != "" {
		t.Errorf("a table with a flat pool refused an unresolved tenant: %q", got)
	}
}
