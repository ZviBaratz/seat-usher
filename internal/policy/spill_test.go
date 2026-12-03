package policy

import (
	"testing"

	"github.com/ZviBaratz/seat-usher/internal/reference"
	"github.com/ZviBaratz/seat-usher/internal/tenants"
)

// Caches the spill rows use.
const (
	// spentFiveHour is a seat behind its 5h wall until 2099-02-01, with a healthy week.
	spentFiveHour = `{"five_hour":{"utilization":99.0,"resets_at":"2099-02-01T00:00:00.000000+00:00"},"seven_day":{"utilization":40.0}}`
	// spentFiveHourLater is the same wall, ending a month later.
	spentFiveHourLater = `{"five_hour":{"utilization":99.0,"resets_at":"2099-03-01T00:00:00.000000+00:00"},"seven_day":{"utilization":40.0}}`
	// roomy is an untouched seat.
	roomy = `{"five_hour":{"utilization":0.0},"seven_day":{"utilization":0.0}}`
)

// The reset of spentFiveHour, as the fixture zone prints it.
const spentFiveHourResetText = "Sun 01 Feb 03:00 XXX"

// spillTable is a pool that may spill onto one named seat.
func spillTable(poolSeats ...string) tenants.Table {
	return tenants.Table{
		Pools: map[string][]string{"t1": poolSeats},
		Spill: map[string][]string{"t1": {"s1"}},
	}
}

// The table's spill rows. Spill is a tenant's own choice to borrow named seats once every seat of
// its pool is behind a wall, and only then.
func TestPickSpillsOnlyFromAPoolThatIsAllWalled(t *testing.T) {
	scene := newScene(t).seat(t, "a1", fiveHourAndWeek("60.0", "60.0")).seat(t, "s1", roomy)
	scene.table = spillTable("a1")
	wantSummary(t, "with its pool not spent, a spill seat is never chosen, however much room it has",
		scene.pickFor("t1", "", interactive), "0:a1:*:*")

	scene = newScene(t).seat(t, "a1", spentFiveHour).seat(t, "s1", roomy)
	scene.table = spillTable("a1")
	spilled := scene.pickFor("t1", "", interactive)
	wantSummary(t, "with every pool member exhausted, an interactive launch spills", spilled, "0:s1:*:eligible")
	wantSummary(t, "and so does a headless one, instead of refusing", scene.pickFor("t1", "", headless), "0:s1:*:*")
	wantLines(t, "the launch line says it spilled, and when the pool's own first wall clears", spilled.Warnings, []string{
		"spilled to 's1': every member of pool 't1' is exhausted; its earliest reset is " + spentFiveHourResetText,
	})
	if !spilled.IsSpilled || spilled.IsOverflow {
		t.Errorf("the pick reports spilled = %t and overflow = %t, want a spill and no overflow", spilled.IsSpilled, spilled.IsOverflow)
	}

	scene = newScene(t).seat(t, "a1", spentFiveHour).seat(t, "s1", spentFiveHourLater)
	scene.table = spillTable("a1")
	wantSummary(t, "with the spill seat exhausted too, a headless launch refuses as before",
		scene.pickFor("t1", "", headless), "2:*:exhausted:*")
	onPoolMember := scene.pickFor("t1", "", interactive)
	wantSummary(t, "and an interactive one proceeds on the least-bad pool member", onPoolMember, "0:a1:picked:least-bad")
	if got := countContaining(onPoolMember.Warnings, "spilled"); got != 0 {
		t.Errorf("a pick that stayed in its pool says it spilled: %q", onPoolMember.Warnings)
	}
}

// What is not a pool that is all walled.
func TestPickDoesNotSpillFromAPoolThatCanStillServe(t *testing.T) {
	billingSpentWeek := fiveHourAndWeek("5.0", "100.0")

	scene := newScene(t).seat(t, "a1", reference.NoUsageCache).seat(t, "s1", roomy)
	scene.table = spillTable("a1")
	wantSummary(t, "an unmeasured pool does not spill", scene.pickFor("t1", "", interactive), "*:a1:*:unknown")

	scene = newScene(t).seat(t, "a1", billingSpentWeek).seat(t, "s1", roomy)
	scene.table = spillTable("a1")
	wantSummary(t, "a pool that still bills a spent week does not spill", scene.pickFor("t1", "", interactive), "*:a1:*:weekly-spent")

	scene = newScene(t).seat(t, "a1", spentFiveHour).seat(t, "a2", billingSpentWeek).seat(t, "s1", roomy)
	scene.table = spillTable("a1", "a2")
	wantSummary(t, "nor one where one member is exhausted and another bills a spent week",
		scene.pickFor("t1", "", interactive), "*:a2:*:weekly-spent")

	scene = newScene(t).seat(t, "a1", spentFiveHour).seat(t, "a2", reference.NoUsageCache).seat(t, "s1", roomy)
	scene.table = spillTable("a1", "a2")
	wantSummary(t, "nor one where one member is exhausted and another is unmeasured",
		scene.pickFor("t1", "", interactive), "*:a2:*:unknown")

	scene = newScene(t).seat(t, "s1", roomy)
	scene.table = spillTable("zz")
	wantSummary(t, "a pool that names nothing that exists does not spill: that is overflow's case",
		scene.pickFor("t1", "", interactive), "2::unusable:")

	// A quarantined member is not spent, and must not be read as spent because another member is.
	scene = newScene(t).seat(t, "a1", spentFiveHour).seat(t, "a2", fiveHourAndWeek("5.0", "5.0")).seat(t, "s1", roomy)
	scene.home.Quarantine(t, "a2")
	scene.table = spillTable("a1", "a2")
	wantSummary(t, "a pool with one member exhausted and another quarantined does not spill",
		scene.pickFor("t1", "", headless), "2:*:exhausted:*")
	if proceeding := scene.pickFor("t1", "", interactive); countContaining(proceeding.Warnings, "spilled") != 0 {
		t.Errorf("a pool with a quarantined member claims every member is exhausted: %q", proceeding.Warnings)
	}
}

// Overflow keeps its meaning: it is for a pool that names nothing that exists, and an exhausted
// pool never borrows from it.
func TestPickOverflowsOnlyFromAPoolThatNamesNothing(t *testing.T) {
	scene := newScene(t).seat(t, "a1", spentFiveHour).seat(t, "s1", roomy)
	scene.table = tenants.Table{
		Pools:    map[string][]string{"t1": {"a1"}},
		Overflow: map[string][]string{"t1": {"s1"}},
	}
	wantSummary(t, "an exhausted pool never borrows from overflow", scene.pickFor("t1", "", headless), "2:*:exhausted:*")
	if proceeding := scene.pickFor("t1", "", interactive); countContaining(proceeding.Warnings, "spilled") != 0 || proceeding.IsOverflow {
		t.Errorf("a launch that did not borrow says it did: overflow = %t, warnings %q", proceeding.IsOverflow, proceeding.Warnings)
	}

	scene = newScene(t).seat(t, "s1", roomy)
	scene.table = tenants.Table{
		Pools:    map[string][]string{"t1": {"zz"}},
		Overflow: map[string][]string{"t1": {"s1"}},
	}
	borrowed := scene.pickFor("t1", "", interactive)
	wantSummary(t, "a pool that names nothing that exists borrows from overflow", borrowed, "0:s1:picked:eligible")
	if !borrowed.IsOverflow {
		t.Errorf("a pick from overflow does not say so")
	}

	scene.table.Overflow["t1"] = []string{"also-missing"}
	nothing := scene.pickFor("t1", "", interactive)
	wantSummary(t, "an overflow that names nothing either is no pick", nothing, "2::unusable:")
	if nothing.IsOverflow {
		t.Errorf("an overflow pass that found nothing left the pick marked as borrowed")
	}
}

// The table's spill rows for seats with no 5h limit.
func TestPickSpillsFromAWalledSeatWithNoFiveHourLimit(t *testing.T) {
	scene := newScene(t)
	scene.seat(t, "a1", reference.MaxSeat{Week: "100.0", FableWeek: "92.0"}.Cache(scene.now))
	scene.seat(t, "s1", reference.MaxSeat{Week: "65.0", FableWeek: "100.0"}.Cache(scene.now))
	scene.table = spillTable("a1")

	spilled := scene.pickFor("t1", "", interactive)
	wantSummary(t, "a one-member pool behind a walled Max seat spills", spilled, "0:s1:*:eligible")
	if got := countContaining(spilled.Warnings, "spilled to 's1': every member of"); got != 1 {
		t.Errorf("the spill is announced %d times in %q, want once", got, spilled.Warnings)
	}
	wantSummary(t, "for opus[1m] the spill seat is eligible", scene.pickFor("t1", "opus[1m]", interactive), "0:s1:*:eligible")
	wantSummary(t, "for fable the spill seat is walled too, so it refuses", scene.pickFor("t1", "fable", interactive), "2::exhausted:*")
}
