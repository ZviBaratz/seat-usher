package policy

import (
	"fmt"
	"strings"
	"testing"

	"github.com/ZviBaratz/seat-usher/internal/reference"
	"github.com/ZviBaratz/seat-usher/internal/tenants"
	"github.com/ZviBaratz/seat-usher/internal/tuning"
)

// The fixtures of the table's section "THE WEEKLY WALL IS MEASURED, AND IT REFUSES" (2026-09-27): a
// Max seat with its week at 100 and spend disabled refused every model, so the wall is the aggregate
// and seat-wide. Three things rest on it: the wall's kind, the reset that is quoted, and whether an
// interactive launch starts.
const (
	weekWallResetSeconds = 259200
	fiveHourWallSeconds  = 3600
	dayAheadSeconds      = 86400
	// Spend blocks as that section writes them.
	maxSeatSpendOff    = `{"enabled":false,"used":60.0,"limit":50.0}`
	spendPastLimit     = `{"enabled":true,"used":275.23,"limit":275.0}`
	spendWithMuchRoom  = `{"enabled":true,"used":10.0,"limit":250.0}`
	weekWallPoolTenant = "t1"
)

// weekWallSeat is a seat of that section: a 5h block, a week, and a spend block when one is given.
func weekWallSeat(fiveHour, week, spend string) string {
	members := []string{fiveHour, `"seven_day":` + week}
	if spend != "" {
		members = append(members, `"spend":`+spend)
	}
	return "{" + strings.Join(members, ",") + "}"
}

// liveSpentWeek is a week at 100% that resets in three days.
func liveSpentWeek(now int64) string {
	return reference.Window(now, "100.0", weekWallResetSeconds)
}

// walledFiveHour is a 5h block at 99% that resets in an hour.
func walledFiveHour(now int64) string {
	return `"five_hour":` + reference.Window(now, "99.0", fiveHourWallSeconds)
}

// The table's "wall kind" rows: one predicate, three readers, so the kind is asserted on its own.
func TestWallKindTellsTheWeekFromTheFiveHourWindow(t *testing.T) {
	scene := newScene(t)
	scene.seat(t, "a1", weekWallSeat(reference.FreshFiveHour, liveSpentWeek(scene.now), maxSeatSpendOff))
	scene.seat(t, "b2", weekWallSeat(walledFiveHour(scene.now), reference.Window(scene.now, "10.0", dayAheadSeconds), ""))
	scene.seat(t, "c3", weekWallSeat(reference.FreshFiveHour, liveSpentWeek(scene.now), spendWithMuchRoom))

	rows := []struct {
		name    string
		profile string
		want    WallKind
	}{
		{"wall kind: a spent week on a Max seat is 'week'", "a1", WallWeek},
		{"wall kind: a spent 5h window alone is '5h'", "b2", WallFiveHour},
		{"wall kind: a billing seat is behind no wall at all", "c3", WallOther},
	}
	for _, row := range rows {
		member := scene.memberOf(row.profile, "")
		if got := wallKindOf(member.Facts, member.ModelWindow, scene.ranker()); got != row.want {
			t.Errorf("%s: the kind is %q, want %q", row.name, got, row.want)
		}
	}
}

// quotedReset is the "(resets …)" text of the first member line of a headless refusal's report.
func quotedReset(t *testing.T, usageCache func(now int64) string) string {
	t.Helper()
	scene := newScene(t)
	scene.seat(t, "a1", usageCache(scene.now))
	for _, line := range scene.pick(headless).Report {
		if start := strings.Index(line, "(resets "); start >= 0 {
			return line[start:]
		}
	}
	return ""
}

// The table's "THE RESET THAT IS QUOTED, differentially". Each fixture is behind both walls and
// differs only in its spend block. No time is written out: a seat with spend disabled must quote
// what a seat with no headroom quotes, and not what a billing seat quotes.
func TestASeatWithNoSpendLimitQuotesTheWeekAsASeatWithNoHeadroomDoes(t *testing.T) {
	behindBothWalls := func(spend string) func(int64) string {
		return func(now int64) string { return weekWallSeat(walledFiveHour(now), liveSpentWeek(now), spend) }
	}
	disabled := quotedReset(t, behindBothWalls(maxSeatSpendOff))
	none := quotedReset(t, behindBothWalls(spendPastLimit))
	room := quotedReset(t, behindBothWalls(spendWithMuchRoom))

	if disabled != none {
		t.Errorf("a Max seat behind both walls quotes %q, want the week, as a no-headroom seat does: %q", disabled, none)
	}
	if !strings.HasPrefix(disabled, "(resets ") {
		t.Errorf("no reset was quoted (%q), so the row above compared two blanks", disabled)
	}
	if room == disabled {
		t.Errorf("a billing seat behind only the 5h wall quotes %q, the same as the weekly wall; want the 5h reset", room)
	}
}

// The table's "WHETHER AN INTERACTIVE LAUNCH STARTS". Proceeding on the least-bad seat is reasoning
// about the 5h window, which clears in hours. The weekly wall does not, so a pool with every member
// behind it refuses an interactive launch too.
func TestEveryMemberBehindTheWeekRefusesAnInteractiveLaunch(t *testing.T) {
	scene := newScene(t)
	scene.seat(t, "a1", weekWallSeat(reference.FreshFiveHour, liveSpentWeek(scene.now), maxSeatSpendOff))
	scene.seat(t, "b2", weekWallSeat(reference.FreshFiveHour, liveSpentWeek(scene.now), spendPastLimit))

	outcome := scene.pick(interactive)
	wantSummary(t, "every member behind the WEEK refuses an interactive launch, reporting the exhausted state and naming no profile",
		outcome, "2::exhausted:*")
	report := outcome.Report
	if len(report) == 0 || !strings.Contains(report[0], "refused — every account in the account pool is spent for the week") {
		t.Errorf("the header does not say spent for the week: %q", report)
	}
	listed := 0
	for _, line := range report {
		if strings.HasPrefix(line, "        a1  5h ") || strings.HasPrefix(line, "        b2  5h ") {
			listed++
		}
	}
	if listed != 2 {
		t.Errorf("the report lists %d members, want every one of the 2, the way a refusal does:\n%s", listed, strings.Join(report, "\n"))
	}
	if len(report) == 0 || !strings.Contains(report[len(report)-1], "CLAUDE_PICK_SPENT_OK=1") {
		t.Errorf("the last line does not offer CLAUDE_PICK_SPENT_OK as a door: %q", report)
	}

	wantSummary(t, "CLAUDE_PICK_SPENT_OK=1 proceeds on the least-bad member anyway",
		scene.with(tuning.SpentOKVariable, "1").pick(interactive), "0:*:picked:*")
}

// The table's "a pool with one 5h-walled member still proceeds interactively": the least-bad
// behaviour is untouched wherever any member's wall clears by itself.
func TestAPoolWithOneFiveHourWallStillProceedsInteractively(t *testing.T) {
	scene := newScene(t)
	scene.seat(t, "a1", weekWallSeat(walledFiveHour(scene.now), liveSpentWeek(scene.now), spendWithMuchRoom))
	scene.seat(t, "b2", weekWallSeat(reference.FreshFiveHour, liveSpentWeek(scene.now), maxSeatSpendOff))
	wantSummary(t, "a pool with one 5h-walled member still proceeds interactively", scene.pick(interactive), "0:*:picked:*")
}

// The table's "THE POOL'S NAME APPEARS ONCE". A pinned tenant once read "every member of pool t1t1
// is exhausted", in the reason that reaches the JSON and a caller's refusal detail.
func TestTheRefusalNamesAPinnedPoolOnce(t *testing.T) {
	pickIn := func(scene *scene, tenant string, isStrict bool) string {
		if tenant != "" {
			scene.table = tenants.Table{Pools: map[string][]string{tenant: {"a1"}}}
		}
		return Pick(Request{Tenant: tenants.Resolution{Tenant: tenant}, IsStrict: isStrict}, scene.environment()).Reason
	}
	doubledName := weekWallPoolTenant + weekWallPoolTenant

	fiveHourWalled := func() *scene { return newScene(t).seat(t, "a1", fiveHourAt("99.0")) }
	strictReason := pickIn(fiveHourWalled(), weekWallPoolTenant, headless)
	if want := fmt.Sprintf("of pool '%s' is exhausted", weekWallPoolTenant); strings.Count(strictReason, want) != 1 {
		t.Errorf("the strict reason names a pinned pool %d times, want once: %q", strings.Count(strictReason, want), strictReason)
	}
	if strings.Contains(strictReason, doubledName) {
		t.Errorf("the strict reason doubles the tenant name: %q", strictReason)
	}
	if unpinned := pickIn(fiveHourWalled(), "", headless); strings.Count(unpinned, "of the account pool is exhausted") != 1 {
		t.Errorf("an unpinned pool is not called the account pool: %q", unpinned)
	}

	weekWalled := newScene(t)
	weekWalled.seat(t, "a1", weekWallSeat(reference.FreshFiveHour, liveSpentWeek(weekWalled.now), maxSeatSpendOff))
	weekReason := pickIn(weekWalled, weekWallPoolTenant, interactive)
	if want := fmt.Sprintf("of pool '%s' is spent for the week", weekWallPoolTenant); strings.Count(weekReason, want) != 1 {
		t.Errorf("the weekly-wall reason names a pinned pool %d times, want once: %q", strings.Count(weekReason, want), weekReason)
	}
	if strings.Contains(weekReason, doubledName) {
		t.Errorf("the weekly-wall reason doubles the tenant name: %q", weekReason)
	}
}
