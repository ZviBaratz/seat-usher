package cli

import (
	"strings"
	"testing"
	"time"

	"github.com/ZviBaratz/seat-usher/internal/reference"
)

// commandDifference is one input on which the command answers differently from the reference
// picker's on purpose: a row of docs/parity.md, with what each side says.
type commandDifference struct {
	what string
	run  sideCase
	// wantHere and wantReference are each side's exit code.
	wantHere, wantReference int
	// hereSays and referenceSays are text each side's standard error holds, and hereOmits text
	// that only the reference picker's holds.
	hereSays, referenceSays, hereOmits string
}

// commandDifferences are the rows of docs/parity.md that are about the command line.
func commandDifferences() []commandDifference {
	nineteenDigits, twentyDigits := "9999999999999999999", "99999999999999999999"
	return []commandDifference{
		{
			what: "a lane length of 19 digits", run: sideCase{arguments: gatedLane(nineteenDigits)},
			wantHere: ExitUsage, hereSays: "--est-minutes needs a positive integer (got '" + nineteenDigits + "')",
			wantReference: 2, referenceSays: "number truncated after 18 digits", hereOmits: "number truncated",
		},
		{
			what: "a lane length of 20 digits", run: sideCase{arguments: gatedLane(twentyDigits)},
			wantHere: ExitUsage, hereSays: "--est-minutes needs a positive integer (got '" + twentyDigits + "')",
			wantReference: ExitUsage, referenceSays: "number truncated after 19 digits", hereOmits: "number truncated",
		},
		{
			what: "a zone with a daylight-saving rule of its own",
			run: sideCase{
				arguments: []string{"--dry-run"}, hasOnlyASpentSeat: true,
				variables: map[string]string{"TZ": "XXX-3YYY,M3.5.0,M10.5.0"},
			},
			wantHere: 0, hereSays: " UTC", wantReference: 0, referenceSays: " XXX", hereOmits: " XXX",
		},
	}
}

// TestDocumentedDifferencesInTheCommand pins each row of docs/parity.md that is about the command
// line from both sides, so that a row cannot go stale without a test failing.
func TestDocumentedDifferencesInTheCommand(t *testing.T) {
	dotfiles := reference.Dotfiles(t)
	for _, row := range commandDifferences() {
		now := time.Now().Unix()
		referenceHome, ownHome := sideHome(t, row.run, now), sideHome(t, row.run, now)
		reference := referenceHome.RunCommand(t, dotfiles, reference.Command{
			Arguments: filledArguments(row.run.arguments, referenceHome),
			Variables: row.run.variables,
		})
		here := runOwnCommand(t, row.run, ownHome, reference.NotBefore)

		if reference.ExitCode != row.wantReference || !strings.Contains(reference.Stderr, row.referenceSays) {
			t.Errorf("%s: the reference picker exits %d and says:\n%s\nthe row says it exits %d and says %q",
				row.what, reference.ExitCode, reference.Stderr, row.wantReference, row.referenceSays)
		}
		if here.exitCode != row.wantHere || !strings.Contains(here.stderr, row.hereSays) || strings.Contains(here.stderr, row.hereOmits) {
			t.Errorf("%s: seat-usher exits %d and says:\n%s\nthe row says it exits %d, says %q and does not say %q",
				row.what, here.exitCode, here.stderr, row.wantHere, row.hereSays, row.hereOmits)
		}
	}
}

// TestDocumentedDifferencesInTheCommandFromThisSide pins the same rows where the reference picker
// is not at hand.
func TestDocumentedDifferencesInTheCommandFromThisSide(t *testing.T) {
	for _, row := range commandDifferences() {
		home := sideHome(t, row.run, sceneMoment)
		here := runOwnCommand(t, row.run, home, sceneMoment)
		if here.exitCode != row.wantHere || !strings.Contains(here.stderr, row.hereSays) || strings.Contains(here.stderr, row.hereOmits) {
			t.Errorf("%s: seat-usher exits %d and says:\n%s\nthe row says it exits %d, says %q and does not say %q",
				row.what, here.exitCode, here.stderr, row.wantHere, row.hereSays, row.hereOmits)
		}
	}
}
