package policy

import (
	"strings"
	"testing"

	"github.com/ZviBaratz/seat-usher/internal/reference"
	"github.com/ZviBaratz/seat-usher/internal/tuning"
)

// Resets of the model windows the rows set, in seconds from now.
const (
	modelWindowResetsSoon  = 3600
	modelWindowResetsLater = 172800
)

// fableWindow is a weekly_scoped array holding one `7d fable` window.
func fableWindow(now int64, utilization string, resetsInSeconds int64) string {
	return reference.FableWindows(now, utilization, resetsInSeconds)
}

// The table's ranking rows for a session model: a seat walled for the model is passed over, and a
// model no window governs changes nothing.
func TestPickRanksForTheSessionModel(t *testing.T) {
	scene := newScene(t)
	scene.seat(t, "a1", teamSeat(scene.now, "0.0", fableWindow(scene.now, "100.0", reference.HealthyWeekResetSeconds), reference.SpendAtLimit))
	scene.seat(t, "b2", teamSeat(scene.now, "40.0", fableWindow(scene.now, "23.0", reference.HealthyWeekResetSeconds), reference.SpendAtLimit))

	wantSummary(t, "without a model the top seat is picked", scene.pickFor("", "", interactive), "0:a1:*:*")
	passedOver := scene.pickFor("", "fable", interactive)
	wantSummary(t, "with fable, the seat walled for it is passed over", passedOver, "0:b2:*:eligible")
	if got, want := passedOver.Picked.ModelWindow.Label+"/"+passedOver.Picked.ModelWindow.Utilization.Text(), "7d fable/23"; got != want {
		t.Errorf("the picked seat's model window is published as %q, want %q", got, want)
	}
	wantSummary(t, "a model no window governs changes nothing", scene.pickFor("", "haiku", interactive), "0:a1:*:*")
	wantSummary(t, "a headless caller passes it over too", scene.pickFor("", "fable", headless), "0:b2:*:*")
	wantSummary(t, "a bad CLAUDE_PICK_WEEK_SPENT warns, never refuses",
		scene.with(tuning.WeekSpentVariable, "oops").pickFor("", "fable", interactive), "0:b2:*:*")
}

// Every seat walled for the model: a refusal that names the model, the window and the earliest
// reset, because the remedy differs from a seat-wide wall. Another model may still run.
func TestPickRefusesAPoolWalledForTheModel(t *testing.T) {
	scene := newScene(t)
	scene.seat(t, "a1", teamSeat(scene.now, "0.0", fableWindow(scene.now, "100.0", modelWindowResetsSoon), reference.SpendAtLimit))
	scene.seat(t, "b2", teamSeat(scene.now, "40.0", fableWindow(scene.now, "100.0", modelWindowResetsLater), reference.SpendAtLimit))
	soonText := scene.environment().resetTextForTest(modelWindowResetsSoon)
	laterText := scene.environment().resetTextForTest(modelWindowResetsLater)
	wantReason := "every member of the account pool is walled for fable — its 7d fable window is spent with no spend headroom (earliest reset " + soonText + ", on a1)"

	refused := scene.pickFor("", "fable", interactive)
	wantSummary(t, "all walled: exit 2, exhausted, no profile", refused, "2::exhausted:")
	if refused.Reason != wantReason {
		t.Errorf("the refusal's reason is %q, want %q", refused.Reason, wantReason)
	}
	wantLines(t, "the report names the model, every member's window, and that another model may still run", refused.Report, []string{
		"claude-pick: refused — every account in the account pool is walled for fable (earliest reset " + soonText + ", on a1)",
		"        a1  5h 0% · 7d 40% · 7d fable 100% (resets " + soonText + ")",
		"        b2  5h 40% · 7d 40% · 7d fable 100% (resets " + laterText + ")",
		"        A seat in this state refuses fable; another model may still run on it.",
		"        Doors: another --model · claude-as <profile> · CLAUDE_PICK_SPENT_OK=1 (start it anyway)",
	})

	strict := scene.pickFor("", "fable", headless)
	if strict.Reason != wantReason {
		t.Errorf("a headless caller's reason is %q, want the same %q", strict.Reason, wantReason)
	}
	if last := strict.Report[len(strict.Report)-1]; last != "        --profile <p> to override, or retry after "+soonText+"." {
		t.Errorf("a headless caller's report closes with %q, want the headless override", last)
	}
	if got := countContaining(strict.Report, "A seat in this state refuses fable; another model may still run on it."); got != 1 {
		t.Errorf("a headless caller's report explains the model wall %d times, want once:\n%s", got, strings.Join(strict.Report, "\n"))
	}

	wantSummary(t, "CLAUDE_PICK_SPENT_OK=1 proceeds on the least-bad seat",
		scene.with(tuning.SpentOKVariable, "1").pickFor("", "fable", interactive), "0:a1:*:least-bad")
	wantSummary(t, "without a model, picked exactly as before", scene.pickFor("", "", interactive), "0:a1:*:*")
}

// A pool behind a week wall and a model wall: the reason and the report name both.
func TestPickNamesBothWallsWhenAWeekAndAModelWallMeet(t *testing.T) {
	scene := newScene(t)
	scene.seat(t, "a1", reference.TeamSeat{
		Spend:    reference.SpendAtLimit,
		SevenDay: reference.Window(scene.now, "100.0", reference.HealthyWeekResetSeconds),
	}.Cache(scene.now))
	scene.seat(t, "b2", teamSeat(scene.now, "", fableWindow(scene.now, "100.0", modelWindowResetsSoon), reference.SpendAtLimit))

	refused := scene.pickFor("", "fable", interactive)
	if !strings.Contains(refused.Reason, "walled for fable — its 7d fable window or its whole week is spent") {
		t.Errorf("the reason %q does not name both walls", refused.Reason)
	}
	if got := countContaining(refused.Report, "a seat spent for the week refuses every model"); got != 1 {
		t.Errorf("the report says a seat spent for the week refuses every model %d times, want once:\n%s", got, strings.Join(refused.Report, "\n"))
	}
	if got := countContaining(refused.Report, "another model may still run on it"); got != 0 {
		t.Errorf("the report claims another model may still run, with a seat spent for the week in the pool")
	}
}

// Walls that are not all weekly: the 5h reasoning applies, so an interactive caller proceeds.
func TestPickProceedsWhenNotEveryWallIsWeekly(t *testing.T) {
	scene := newScene(t)
	scene.seat(t, "a1", teamSeat(scene.now, "99.0", fableWindow(scene.now, "10.0", reference.HealthyWeekResetSeconds), reference.SpendAtLimit))
	scene.seat(t, "b2", teamSeat(scene.now, "40.0", fableWindow(scene.now, "100.0", reference.HealthyWeekResetSeconds), reference.SpendAtLimit))
	wantSummary(t, "mixed walls: it proceeds on the least-bad seat", scene.pickFor("", "fable", interactive), "0:*:*:least-bad")
	strict := scene.pickFor("", "fable", headless)
	if !strings.Contains(strict.Reason, "a spent 5h window, or a spent week") {
		t.Errorf("a headless caller's reason for mixed walls is %q, want the existing one", strict.Reason)
	}
}

// A seat that can bill past its model window is demoted, not refused, and the pick says it bills.
func TestPickDemotesASeatThatBillsPastItsModelWindow(t *testing.T) {
	scene := newScene(t)
	scene.seat(t, "a1", teamSeat(scene.now, "0.0", fableWindow(scene.now, "100.0", reference.HealthyWeekResetSeconds), reference.SpendWithRoom))
	scene.seat(t, "b2", teamSeat(scene.now, "40.0", fableWindow(scene.now, "23.0", reference.HealthyWeekResetSeconds), reference.SpendAtLimit))
	wantSummary(t, "a seat that bills past its window is ranked below one that does not", scene.pickFor("", "fable", interactive), "*:b2:*:*")

	scene = newScene(t)
	scene.seat(t, "a1", teamSeat(scene.now, "0.0", fableWindow(scene.now, "100.0", reference.HealthyWeekResetSeconds), reference.SpendWithRoom))
	alone := scene.pickFor("", "fable", interactive)
	wantSummary(t, "alone, it is picked in the weekly-spent tier", alone, "0:a1:*:weekly-spent")
	wantLines(t, "with a warning naming the window and the spend", alone.Warnings,
		[]string{"a1: 7d fable window spent — usage bills credits ($190.77 of $250)"})
}

// The aggregate week's own billing notice, and the one for a seat whose spend is not measured.
func TestPickSaysWhenAWeeklySpentPickWillBill(t *testing.T) {
	scene := newScene(t)
	scene.seat(t, "a1", reference.TeamSeat{
		Spend:    reference.SpendWithRoom,
		SevenDay: reference.Window(scene.now, "100.0", reference.HealthyWeekResetSeconds),
	}.Cache(scene.now))
	wantLines(t, "a pick past a spent week with spend headroom says it bills", scene.pick(interactive).Warnings,
		[]string{"a1: weekly window spent — usage bills credits ($190.77 of $250)"})

	scene = newScene(t).seat(t, "a1", fiveHourAndWeek("5.0", "100.0"))
	wantLines(t, "and one whose spend is not measured says it may", scene.pick(interactive).Warnings,
		[]string{"a1: weekly window spent — usage may bill credits (spend headroom unknown)"})
}

// The table's rows for a seat with no 5h limit, as the pick ranks it.
func TestPickRanksASeatWithNoFiveHourLimit(t *testing.T) {
	scene := newScene(t)
	scene.seat(t, "a1", reference.MaxSeat{Week: "65.0"}.Cache(scene.now))
	outcome := scene.pick(interactive)
	wantSummary(t, "a Max seat at 65% of its week is picked as eligible", outcome, "0:a1:*:eligible")
	const scoreOnFullFiveHourHeadroomAndItsWeek = 14550
	if row := outcome.Picked.Row; row == nil || row.Score != scoreOnFullFiveHourHeadroomAndItsWeek {
		t.Errorf("the seat's published row is %+v, want a score of %d", row, scoreOnFullFiveHourHeadroomAndItsWeek)
	}
	if !outcome.Picked.Facts.NoFiveHourLimit || outcome.Picked.Load.Text() != "101" {
		t.Errorf("the seat is published with no-5h-limit = %t and load %s, want true and 101",
			outcome.Picked.Facts.NoFiveHourLimit, outcome.Picked.Load.Text())
	}
}
