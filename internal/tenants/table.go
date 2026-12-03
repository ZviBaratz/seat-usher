// Package tenants holds the pool table: which seats each tenant may use.
//
// A tenant is a body of work that must not share seats with another: one employer, one client,
// one's own projects. The table names each tenant's pool, the seats it may spill onto once its own
// are spent, and the seats it may borrow when its pool names nothing that exists.
package tenants

import (
	"fmt"
	"strings"
)

// Table is the pool table for one machine.
type Table struct {
	// Pools maps each tenant to the seats of its pool.
	Pools map[string][]string
	// Overflow maps a tenant to the seats it may borrow when its pool names no seat that exists.
	Overflow map[string][]string
	// Spill maps a tenant to the seats it has chosen to borrow once every seat of its pool is
	// behind a wall.
	Spill map[string][]string
	// FlatPool is the pool used when no tenant is named: the seats of a machine with no table.
	// Empty means every registered seat.
	FlatPool []string
	// Buckets are groups of seats that share one upstream limit.
	Buckets [][]string
}

// entrySeparators are the characters the shell splits a table entry on: a blank, a tab, a line
// break and a NUL. A carriage return is not one of them.
const entrySeparators = " \t\n\x00"

// SplitEntry splits one table entry, written as the pool table writes it, into the seats it names.
//
// The table holds each tenant's seats as one text of names with blanks between them, and the picker
// splits it as the shell splits words. An entry of nothing but blanks names no seat, which makes it
// an empty pool and a refusal, never "every seat".
func SplitEntry(entry string) []string {
	return strings.FieldsFunc(entry, func(character rune) bool {
		return strings.ContainsRune(entrySeparators, character)
	})
}

// Resolution says how a tenant was arrived at, for the messages that quote it.
type Resolution struct {
	// Tenant is the tenant that was resolved, or empty for none.
	Tenant string
	// State is the resolver's word for what happened: `matched`, `default`, `none`, `bad-table`
	// and so on. It is empty when no resolver ran.
	State string
	// Why is the resolver's sentence about it.
	Why string
}

// Members are the seats a pick may consider, pass by pass.
type Members struct {
	// Pool is the first pass. Empty means every registered seat.
	Pool []string
	// Spill is the pass taken when every pool seat that exists is behind a wall.
	Spill []string
	// Overflow is the pass taken when the pool named no seat that exists.
	Overflow []string
}

// PoolError says why a pick has no pool to look in. Every one of them is a refusal: widening the
// pool to every seat would start work on another tenant's seats.
type PoolError struct {
	// Message is the refusal, in the picker's words.
	Message string
}

// Error is the refusal's text.
func (e *PoolError) Error() string { return e.Message }

// refusalSuffix ends every pool refusal.
const refusalSuffix = " — refusing to widen the pool to every account"

// MembersFor lists the seats a pick for the resolved tenant may consider.
//
// A tenant with no pool entry, or an empty one, is refused. So is a table that is configured and
// resolved no tenant when there is no flat pool to fall back on: the table exists to keep tenants
// apart, and "every seat" is the one answer it must never give.
func (t Table) MembersFor(resolution Resolution) (Members, error) {
	tenant := resolution.Tenant
	if tenant != "" {
		pool, hasEntry := t.Pools[tenant]
		if !hasEntry {
			return Members{}, &PoolError{fmt.Sprintf("tenant '%s' has no CLAUDE_TENANT_POOL entry%s", tenant, refusalSuffix)}
		}
		if len(pool) == 0 {
			return Members{}, &PoolError{fmt.Sprintf("tenant '%s' has an EMPTY CLAUDE_TENANT_POOL entry%s", tenant, refusalSuffix)}
		}
		return Members{Pool: pool, Spill: t.Spill[tenant], Overflow: t.Overflow[tenant]}, nil
	}
	if len(t.Pools) > 0 && len(t.FlatPool) == 0 {
		state := resolution.State
		if state == "" {
			state = "no state"
		}
		why := ""
		if resolution.Why != "" {
			why = ": " + resolution.Why
		}
		return Members{}, &PoolError{fmt.Sprintf("the tenant table is configured but resolved nothing (%s%s)%s", state, why, refusalSuffix)}
	}
	return Members{Pool: t.FlatPool}, nil
}
