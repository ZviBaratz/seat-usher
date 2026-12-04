package policy

import (
	"fmt"
	"testing"

	"github.com/ZviBaratz/seat-usher/internal/admitting"
	"github.com/ZviBaratz/seat-usher/internal/instant"
	"github.com/ZviBaratz/seat-usher/internal/reference"
	"github.com/ZviBaratz/seat-usher/internal/tuning"
)

// The lane the gated rows ask about, as the picker's table asks: a Fable lane at high effort for
// thirty minutes.
const (
	gatedModel   = "claude-fable-5-1"
	gatedEffort  = "high"
	gatedMinutes = "30"
)

// gateSeatCache is the table's `gate_profile` fixture: a Team seat at one 5h utilization that resets
// far in the future, its week healthy, and no fetch stamp, so its reading is as old as its file.
func gateSeatCache(fiveHourPercent string) string {
	return fmt.Sprintf(`{"five_hour":{"utilization":%s,"resets_at":"2099-01-01T00:00:00Z"},"seven_day":{"utilization":10,"resets_at":"2099-01-06T00:00:00Z"},"plan":{"tier":"Team"}}`, fiveHourPercent)
}

// gatedPick picks a seat for the gated lane, not strictly, and then asks the gate about it.
func (s *scene) gatedPick(tenant string) (Outcome, admitting.Decision, bool) {
	outcome := s.pickFor(tenant, gatedModel, interactive)
	decision, wasAsked := outcome.ApplyGate(tuning.WholeFrom(gatedMinutes), tuning.GateFrom(s.lookup, nil, gatedModel, gatedEffort))
	return outcome, decision, wasAsked
}

// The table's "THE RANKED PATH FAILS THE SAME WAY": a reading a thousand seconds old is eligible to
// the ranker, whose limit is an hour, and stale to the gate, whose limit is ten minutes.
func TestGateRefusesAPickedSeatWhoseReadingIsStaleToIt(t *testing.T) {
	scene := newScene(t).seat(t, "r1", gateSeatCache("30"))
	scene.home.SetCacheAge(t, "r1", scene.now, 1000)

	outcome, decision, wasAsked := scene.gatedPick("")
	if !wasAsked {
		t.Fatalf("the gate was not asked about a seat the pick ended on")
	}
	if len(outcome.Members) != 1 || outcome.Members[0].Class != ClassEligible {
		t.Errorf("the ranker's row for the seat is %+v, want one eligible seat: it admitted what the gate refused", outcome.Members)
	}
	wantSummary(t, "gate (ranked path): a 1000s-old reading is refused by the gate as gate-unmeasured",
		outcome, "2::gate-unmeasured:eligible")
	if want := "r1's 5h reading (30%) is 1000s old, past CLAUDE_PICK_CACHE_MAX_AGE=600s; a stale reading is an unmeasured one"; outcome.Reason != want {
		t.Errorf("the reason is %q, want %q", outcome.Reason, want)
	}
	if decision.Verdict != admitting.Refuse || decision.Reason != outcome.Reason {
		t.Errorf("the decision is %s (%s), want the refusal the outcome reports", decision.Verdict, decision.Reason)
	}
	if age := outcome.Picked.GateFacts().AgeSeconds; !age.IsCount() || age.Value != 1000 {
		t.Errorf("the gate decided on an age of %s, want the 1000 s the pick's own row read", age.Text())
	}
}

// The table's "the RANKED path stops this seat before the gate": a seat walled for the lane's model
// is out of the ranking, so with no other seat the ranker refuses, and the gate is never asked.
func TestGateIsNotAskedAboutAPoolTheRankerRefused(t *testing.T) {
	scene := newScene(t)
	scene.seat(t, "a1", teamSeat(scene.now, "", reference.FableWindows(scene.now, "100.0", reference.HealthyWeekResetSeconds), reference.SpendAtLimit))

	outcome, _, wasAsked := scene.gatedPick("")
	if wasAsked {
		t.Errorf("the gate was asked about a pick that ended on no seat")
	}
	wantSummary(t, "gate/model (ranked path): the ranker refuses a seat walled for the model",
		outcome, "2::exhausted:*")
	if len(outcome.Members) != 1 || outcome.Members[0].Profile != "a1" || outcome.Members[0].Class != ClassExhausted {
		t.Errorf("the ranker's rows are %+v, want a1 classed exhausted, never handed to the gate", outcome.Members)
	}
}

// The table's "The per-model windows still reach the gate on the RANKED path": a seat that only
// bills past its window is picked, demoted, and the gate can name the window only if the windows
// reached it.
func TestGateAdmitsAPickedSeatThatOnlyBills(t *testing.T) {
	scene := newScene(t)
	scene.seat(t, "a1", teamSeat(scene.now, "", reference.FableWindows(scene.now, "100.0", reference.HealthyWeekResetSeconds), reference.SpendWithRoom))

	outcome, decision, wasAsked := scene.gatedPick("")
	if !wasAsked {
		t.Fatalf("the gate was not asked about a seat the pick ended on")
	}
	wantSummary(t, "gate/model (ranked path): a seat that bills past its window is picked, demoted",
		outcome, "0:a1:picked:weekly-spent")
	if decision.Verdict != admitting.Allow || decision.Billing != admitting.BillingCredits {
		t.Errorf("the gate says %s and billing %d, want an admission that bills credits", decision.Verdict, decision.Billing)
	}
	if decision.Window == nil || decision.Window.Label != "7d fable" {
		t.Errorf("the gate rests on %+v, want the 7d fable window: the windows did not reach the gate", decision.Window)
	}
}

// The table's "gate (ranked path): the same seat is admitted": a seat on a plan with no 5h limit,
// picked by the ranker, is admitted on its weekly windows.
func TestGateAdmitsAPickedSeatWithNoFiveHourLimit(t *testing.T) {
	scene := newScene(t)
	scene.seat(t, "a1", reference.MaxSeat{Week: "65.0"}.Cache(scene.now))

	outcome, decision, wasAsked := scene.gatedPick("")
	if !wasAsked {
		t.Fatalf("the gate was not asked about a seat the pick ended on")
	}
	wantSummary(t, "gate (ranked path): a seat with no 5h limit is admitted", outcome, "0:a1:picked:eligible")
	if decision.Verdict != admitting.Allow || decision.Projected.IsMeasured() {
		t.Errorf("the gate says %s with a projection of %s, want an admission with nothing projected", decision.Verdict, decision.Projected.Text())
	}
}

// A last-resort seat was looked at by no pass, so the pick holds no reading of it for the gate to
// judge, and the gate refuses it as unmeasured, however healthy its cache is. That is the picker's
// behaviour: the gate reads the figures the pick published, and a last resort publishes none.
func TestGateRefusesALastResortSeatAsUnmeasured(t *testing.T) {
	scene := lastResortScene(t, "a1")

	outcome, decision, wasAsked := scene.gatedPick("t1")
	if !wasAsked {
		t.Fatalf("the gate was not asked about the last-resort seat")
	}
	wantSummary(t, "a gated last resort is refused", outcome, "2::gate-unmeasured:fallback")
	if want := "a1 has no measured 5h window; refusing rather than guessing"; outcome.Reason != want {
		t.Errorf("the reason is %q, want %q", outcome.Reason, want)
	}
	if decision.Verdict != admitting.Refuse {
		t.Errorf("the decision is %s, want a refusal", decision.Verdict)
	}
}

// A refusal clears the seat and takes the exit code of a refusal; an admission changes nothing.
func TestApplyGateTurnsARefusalIntoThePicksOwn(t *testing.T) {
	scene := newScene(t).seat(t, "a1", gateSeatCache("40")).seat(t, "b2", gateSeatCache("90"))
	for _, profile := range []string{"a1", "b2"} {
		scene.home.SetCacheAge(t, profile, scene.now, 0)
	}

	refused, _, _ := scene.gatedPick("")
	wantSummary(t, "40% projects to 97, past the cap", refused, "2::gate-projected:eligible")
	if refused.ExitCode != ExitNoSeat {
		t.Errorf("the exit code is %d, want %d", refused.ExitCode, ExitNoSeat)
	}

	scene.variables[tuning.GateMaxVariable] = "150"
	admitted, decision, _ := scene.gatedPick("")
	wantSummary(t, "under a cap of 150 the same seat is admitted", admitted, "0:a1:picked:eligible")
	if admitted.Reason == decision.Reason && decision.Reason != "" {
		t.Errorf("an admission overwrote the pick's reason with %q", decision.Reason)
	}
}

// The table's "...with a null profile" and "...and no profile is named beside the refusal" rows. A
// refusal names no seat and exits as a refusal, under each of the gate's four states. The table
// reaches these with a pinned seat; the pin is the command's, so here each seat is picked by rank.
// The two walled seats are picked through CLAUDE_PICK_SPENT_OK, the door that starts a session on
// a spent pool, and the gate refuses them all the same.
func TestEveryGateRefusalNamesNoSeat(t *testing.T) {
	const (
		rolledSeat            = `{"five_hour":{"utilization":10,"resets_at":"2000-01-01T00:00:00Z"},"seven_day":{"utilization":10,"resets_at":"2099-01-06T00:00:00Z"},"plan":{"tier":"Team"}}`
		threeHoursInSeconds   = 10800
		spendWithNoHeadroom   = reference.SpendAtLimit
		spendWithNoLimitAtAll = reference.SpendOff
	)
	plain := func(fiveHourPercent string) func(int64) string {
		return func(int64) string { return gateSeatCache(fiveHourPercent) }
	}
	walled := func(spend string) func(int64) string {
		return func(now int64) string { return weekWallSeat(reference.FreshFiveHour, liveSpentWeek(now), spend) }
	}
	spentPoolDoor := map[string]string{tuning.SpentOKVariable: "1"}
	rows := []struct {
		name       string
		cache      func(now int64) string
		ageSeconds int64
		variables  map[string]string
		wantState  string
	}{
		{"a lane the seat cannot carry", plain("40"), 0, nil, admitting.StateProjected},
		{"a reading three hours old", plain("10"), threeHoursInSeconds, nil, admitting.StateUnmeasured},
		{"a 5h window that has already reset", func(int64) string { return rolledSeat }, 0, nil, admitting.StateUnmeasured},
		{"a rate that is not a number", plain("10"), 0, map[string]string{tuning.RateDefaultVariable: "abc"}, admitting.StateMisconfigured},
		{"a spent week with no spend headroom", walled(spendWithNoHeadroom), 0, spentPoolDoor, admitting.StateSpendWall},
		{"a spent week with spend disabled", walled(spendWithNoLimitAtAll), 0, spentPoolDoor, admitting.StateSpendWall},
	}
	for _, row := range rows {
		scene := newScene(t)
		scene.seat(t, "a1", row.cache(scene.now))
		scene.home.SetCacheAge(t, "a1", scene.now, row.ageSeconds)
		for name, value := range row.variables {
			scene.variables[name] = value
		}
		outcome, decision, wasAsked := scene.gatedPick("")
		if !wasAsked {
			t.Errorf("%s: the gate was not asked, so the pick ended on no seat: %+v", row.name, outcome.State)
			continue
		}
		if decision.Verdict != admitting.Refuse || outcome.State != row.wantState {
			t.Errorf("%s: the gate's answer is %s under %q, want a refusal under %q", row.name, decision.Verdict, outcome.State, row.wantState)
		}
		if outcome.Profile != "" || outcome.ExitCode != ExitNoSeat {
			t.Errorf("%s: the refusal names %q and exits %d, want no seat and %d", row.name, outcome.Profile, outcome.ExitCode, ExitNoSeat)
		}
	}
}

// The table's "...and reports the reset it allowed on". The command prints the picked seat's 5h
// reset beside an admission; it reads it from the figures the gate judged.
func TestAnAdmittedPickCarriesTheResetItWasAllowedOn(t *testing.T) {
	scene := newScene(t).seat(t, "a1", gateSeatCache("30"))
	scene.home.SetCacheAge(t, "a1", scene.now, 0)
	outcome, decision, _ := scene.gatedPick("")
	if decision.Verdict != admitting.Allow {
		t.Fatalf("a seat at 30%% is %s (%s), want admitted", decision.Verdict, decision.Reason)
	}
	resetsAt := outcome.Picked.GateFacts().FiveHour.ResetsAtEpoch
	if !resetsAt.IsMeasured() {
		t.Fatalf("the admitted seat's 5h reset is not measured")
	}
	if got, want := instant.UTCText(resetsAt.Value), "2099-01-01T00:00:00Z"; got != want {
		t.Errorf("the reset the lane was allowed on is %s, want %s", got, want)
	}
}
