package policy

import (
	"testing"

	"github.com/ZviBaratz/seat-usher/internal/reference"
	"github.com/ZviBaratz/seat-usher/internal/tuning"
)

// The places the pick answers differently from the zsh picker, each one pinned from both sides.
//
// Every row is an input nothing writes and no caller sets: the picker stamps a pick with the clock,
// which is a whole number, clauth writes no `nan`, and a knob is a whole number or unset.
// docs/parity.md lists them for a reader. A row here fails when either side moves, so the list
// cannot go stale without a test saying so.
func TestDocumentedDifferencesInThePick(t *testing.T) {
	dotfiles := reference.Dotfiles(t)
	twoRoomySeats := seatsOf(shapeRoomy, shapeRoomy)
	knob := func(name, value string) map[string]string { return map[string]string{name: value} }
	rows := []struct {
		scenario sideScenario
		// field is the published field the two answers differ in.
		field string
		// wantReference is the zsh picker's value of the field, and wantHere this code's.
		wantReference string
		wantHere      string
		// doesReferenceStop is set, in place of wantReference, when the shell stops with an error
		// and the picker returns no answer at all.
		doesReferenceStop bool
	}{
		{
			// The shell compares 1 < 1.5 in floating point, so a1 was picked later than b2. Here a
			// stamp that is not a whole number is "never picked", so a1 is the least recent.
			scenario: sideScenario{name: "a stamp that is a fraction", seats: twoRoomySeats, ledger: "a1\t1.5\nb2\t1\n"},
			field:    "profile", wantReference: "b2", wantHere: "a1",
		},
		{
			// The shell cannot evaluate `12 34`, the comparison fails, and b2 never displaces a1.
			// Here b2 was never picked, so it is the least recent.
			scenario: sideScenario{name: "a stamp the shell cannot evaluate", seats: twoRoomySeats, ledger: "a1\t5\nb2\t12 34\n"},
			field:    "profile", wantReference: "a1", wantHere: "b2",
		},
		{
			// jq reads `nan` as a number and answers with the name beside it. Go's decoder refuses
			// the file, so there is no last resort to name.
			scenario: sideScenario{name: "a status file holding a nan", seats: seatsOf(shapeLight), table: poolOf("zz"), tenant: "t1",
				files: map[string]string{sideStatusFile: `{"active_profile":"a1","since":nan}`}},
			field: "profile", wantReference: "a1", wantHere: "",
		},
		{
			// jq counts the session. Go's decoder stops at the file, so the seat has no holder.
			scenario: sideScenario{name: "a live-session file holding a nan", seats: twoRoomySeats,
				files: map[string]string{sideLiveSessionsPath + "s.json": `{"pid":{PID},"start_profile":"a1","since":nan}`}},
			field: "holders", wantReference: "1", wantHere: "0",
		},
		{
			// The tie-break fails on the band it cannot evaluate and chooses nobody, so the pick falls
			// through to "no usable account". Here the band is its default.
			scenario: sideScenario{name: "a tie band the shell cannot evaluate", seats: twoRoomySeats,
				knobs: knob(tuning.RoundRobinBandVariable, "2x")},
			field: "profile", wantReference: "", wantHere: "a1",
		},
		{
			// The score fails on the weight and prints nothing. Here the weight is its default.
			scenario: sideScenario{name: "a score weight the shell cannot evaluate", seats: twoRoomySeats,
				knobs: knob(tuning.HolderWeightVariable, "2x")},
			field: "score", wantReference: "", wantHere: "10000",
		},
		{
			// The comparison with the threshold fails, so no seat is ever behind its 5h wall. Here the
			// threshold is its default, and a seat at 99% is behind it.
			scenario: sideScenario{name: "a 5h threshold the shell cannot evaluate", seats: seatsOf(shapeWalledBare),
				knobs: knob(tuning.FiveHourExhaustedVariable, "2x")},
			field: "class", wantReference: "eligible", wantHere: "least-bad",
		},
		{
			// The shell reads a word as a variable's name, and `UID` is one it has set: the threshold
			// is the user's id, which is 1000 or more for a person's account, so no seat is ever behind
			// its 5h wall. Here a word is 0 whatever it names, and a seat at 99% is behind it.
			scenario: sideScenario{name: "a 5h threshold that names a variable the shell has set", seats: seatsOf(shapeWalledBare),
				knobs: knob(tuning.FiveHourExhaustedVariable, "UID")},
			field: "class", wantReference: "eligible", wantHere: "least-bad",
		},
		{
			// The shell truncates a number of twenty digits to a huge one and says so on standard
			// error, so no seat is ever behind its 5h wall. Here a number that long is not usable, the
			// threshold is its default, and a seat at 99% is behind it.
			scenario: sideScenario{name: "a 5h threshold with more digits than the shell holds", seats: seatsOf(shapeWalledBare),
				knobs: knob(tuning.FiveHourExhaustedVariable, "10000000000000000000")},
			field: "class", wantReference: "eligible", wantHere: "least-bad",
		},
		{
			// The shell's lock is handed the knob, cannot evaluate it, and the error ends the whole
			// command: no pick comes back. Here the wait is its default.
			scenario: sideScenario{name: "a lock wait the shell cannot evaluate", seats: twoRoomySeats,
				knobs: knob(tuning.LockWaitVariable, "2x")},
			field: "profile", doesReferenceStop: true, wantHere: "a1",
		},
	}
	for _, row := range rows {
		t.Run(row.scenario.name, func(t *testing.T) {
			fixture := install(t, row.scenario)
			answer := fixture.home.RunFunctions(t, dotfiles, fixture.snippet())
			printed, err := printedPicks(answer.Lines())
			if err != nil {
				t.Fatal(err)
			}
			firstPick := sidePicks[0]
			switch reference, wasPrinted := printed[firstPick.label()]; {
			case row.doesReferenceStop && len(printed) > 0:
				t.Errorf("the reference picker answered %d picks, and the documented answer is that the shell stops", len(printed))
			case row.doesReferenceStop:
			case !wasPrinted:
				t.Errorf("the reference picker printed no pick, and the documented %s is %q", row.field, row.wantReference)
			case reference[row.field] != row.wantReference:
				t.Errorf("the reference picker gives %s as %q, and the documented answer is %q", row.field, reference[row.field], row.wantReference)
			}
			fixture.restoreLedger(t)
			here := fieldsOf(fixture.pickAt(firstPick, true, answer.NotAfter, answer.NotAfter))
			if here[row.field] != row.wantHere {
				t.Errorf("this code gives %s as %q, and the documented answer is %q", row.field, here[row.field], row.wantHere)
			}
		})
	}
}

// The two differences that depend on the machine the picker runs on are pinned from this side only.
func TestSeatsAreOrderedBytewise(t *testing.T) {
	scene := newScene(t)
	for _, profile := range []string{"a1", "a-10", "A1", "b", "B"} {
		scene.seat(t, profile, roomy)
	}
	outcome := scene.pick(interactive)
	// Every seat scores the same and none was ever picked, so the first by name wins.
	wantSummary(t, "among seats nothing else separates, the first in byte order is picked", outcome, "0:A1:picked:eligible")
	looked := make([]string, len(outcome.Members))
	for index, member := range outcome.Members {
		looked[index] = member.Profile
	}
	wantLines(t, "seats are looked at in byte order", looked, []string{"A1", "B", "a-10", "a1", "b"})
}
