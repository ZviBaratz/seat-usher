package ordering

import (
	"testing"
	"time"

	"github.com/ZviBaratz/seat-usher/internal/clauthstore"
	"github.com/ZviBaratz/seat-usher/internal/judge"
	"github.com/ZviBaratz/seat-usher/internal/reference"
	"github.com/ZviBaratz/seat-usher/internal/tuning"
)

// The places this code answers differently from the zsh picker, each one pinned from both sides.
//
// Every row is an input no clauth version writes and no caller sets, where reproducing the shell's
// answer would mean reproducing an accident: floating-point arithmetic the picker never meant to do,
// or a second JSON value read into the wrong columns. docs/parity.md lists them for a reader. A row
// here fails when either side moves, so the list cannot go stale without a test saying so.
func TestDocumentedDifferencesFromTheReferencePicker(t *testing.T) {
	dotfiles := reference.Dotfiles(t)
	rows := []struct {
		name       string
		usageCache string
		knobs      knobSetting
		// wantReference is the zsh picker's class verdict, and wantHere this code's.
		wantReference string
		wantHere      string
	}{
		{
			// jq prints 1e20 as `1e+20`. The picker keeps the text: it is not the word `unknown`, so
			// the seat is "measured", and it is not plain digits, so no test ever compares it.
			name:          "a 5h utilization too large to print in digits",
			usageCache:    `{"five_hour":{"utilization":1e20}}`,
			wantReference: "eligible",
			wantHere:      "unknown:no usage reading",
		},
		{
			// The weekly test has no plain-digits guard, so the shell compares the text as a float.
			name:          "a weekly utilization too large to print in digits",
			usageCache:    `{"five_hour":{"utilization":5.0},"seven_day":{"utilization":1e20}}`,
			wantReference: "exhausted:weekly window 1e+20% used",
			wantHere:      "eligible",
		},
		{
			// jq prints one line per value, and the picker splits both lines as one row.
			name:          "a cache that holds two JSON values",
			usageCache:    `{"five_hour":{"utilization":5.0}}` + "\n" + `{"five_hour":{"utilization":97.0}}`,
			wantReference: "eligible",
			wantHere:      "unknown:no usage reading",
		},
		{
			// jq accepts the literal and prints it as null; Go's decoder refuses the file.
			name:          "a cache that holds a NaN literal",
			usageCache:    `{"five_hour":{"utilization":5.0},"seven_day":{"utilization":nan}}`,
			wantReference: "eligible",
			wantHere:      "unknown:no usage reading",
		},
		{
			// The shell compares 5 >= 1.5 in floating point. Here a knob that is not a whole number
			// falls back to its default, the rule the picker itself adopted for the week-spent knob.
			name:          "a fraction in a knob the picker does not validate",
			usageCache:    `{"five_hour":{"utilization":5.0}}`,
			knobs:         knobSetting{tuning.FiveHourExhaustedVariable: "1.5"},
			wantReference: "exhausted:5h window 5% used",
			wantHere:      "eligible",
		},
		{
			// The shell evaluates the knob's text as an expression: 3 + 2 is 5.
			name:          "an expression in a knob the picker does not validate",
			usageCache:    `{"five_hour":{"utilization":5.0}}`,
			knobs:         knobSetting{tuning.FiveHourExhaustedVariable: "3+2"},
			wantReference: "exhausted:5h window 5% used",
			wantHere:      "eligible",
		},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			const profile, model = "a1", ""
			home := reference.NewHome(t)
			home.AddProfile(t, profile, row.usageCache)

			answer := home.RunFunctions(t, dotfiles, referenceSnippet([]string{profile}, []string{model}, row.knobs))
			printed := printedRecords(t, answer)[recordKey{kind: classRecord, profile: profile, model: model}]
			if len(printed) != 1 || printed[0] != row.wantReference {
				t.Errorf("the reference picker answered %q, and the documented answer is %q", printed, row.wantReference)
			}

			store := clauthstore.Store{Root: home.ClauthRoot()}
			facts := judge.Assess(profile, model, store.Login(profile, store.ReadQuarantine()),
				store.ReadUsage(profile), time.Now().Unix())
			if here := Classify(facts, knobsFrom(row.knobs)).String(); here != row.wantHere {
				t.Errorf("this code answered %q, and the documented answer is %q", here, row.wantHere)
			}
		})
	}
}
