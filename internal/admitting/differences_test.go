package admitting

import (
	"testing"

	"github.com/ZviBaratz/seat-usher/internal/reference"
	"github.com/ZviBaratz/seat-usher/internal/tuning"
)

// The one place the gate answers differently from the zsh picker, pinned from both sides.
//
// A setting written with more digits than a number holds is one nothing sets. The shell truncates
// it, says so on standard error, and computes with what is left: a cap of twenty digits is a huge
// cap and admits everything, and one of thirty digits overflows to below zero and refuses
// everything, as a projection past it. Here such a setting is not a number, so the gate refuses it
// by name, as it refuses every setting it cannot use. docs/parity.md lists the row for a reader. A
// row here fails when either side moves.
func TestDocumentedDifferencesInTheGate(t *testing.T) {
	dotfiles := reference.Dotfiles(t)
	rows := []struct {
		name      string
		variables map[string]string
		// wantReference is the zsh picker's state, and wantHere this code's.
		wantReference string
		wantHere      string
	}{
		{
			name:          "a cap of twenty digits",
			variables:     map[string]string{tuning.GateMaxVariable: twentyDigits},
			wantReference: pinnedState,
			wantHere:      StateMisconfigured,
		},
		{
			name:          "a cap of thirty digits",
			variables:     map[string]string{tuning.GateMaxVariable: thirtyDigits},
			wantReference: StateProjected,
			wantHere:      StateMisconfigured,
		},
		{
			name:          "a reading's age limit of twenty digits",
			variables:     map[string]string{tuning.CacheMaxAgeVariable: twentyDigits},
			wantReference: pinnedState,
			wantHere:      StateMisconfigured,
		},
	}
	const profile = "a1"
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			scene := newGateScene(t)
			scene.seat(t, profile, plainSeatCache("10", farFutureInstant))
			scene.variables = row.variables

			answer := scene.home.RunCommand(t, dotfiles, reference.Command{
				Arguments: []string{
					"--profile", profile, "--dry-run", "--json", "--gate",
					"--model", laneModel, "--effort", laneEffort, "--est-minutes", laneMinutes,
				},
				Variables: row.variables,
			})
			printed, err := printedGateFields(answer.Stdout)
			if err != nil {
				t.Fatalf("the reference picker's answer cannot be read: %v\nstdout: %s\nstderr: %s", err, answer.Stdout, answer.Stderr)
			}
			if want := jsonText(row.wantReference); printed["state"] != want {
				t.Errorf("the reference picker's state is %s, want %s: the picker has moved, and docs/parity.md with it", printed["state"], want)
			}
			if got := scene.decide(profile, laneModel).State; got != row.wantHere {
				t.Errorf("this code's state is %q, want %q", got, row.wantHere)
			}
		})
	}
}
