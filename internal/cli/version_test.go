package cli

import (
	"strings"
	"testing"
)

// builtVersion is the version a scene's program was built at, unless a test says otherwise.
const builtVersion = "v0.1.0"

func TestVersionPrintsThisProgramsNameAndTheVersionItWasBuiltAt(t *testing.T) {
	rows := []struct {
		what      string
		version   string
		arguments []string
		want      string
	}{
		{"alone", builtVersion, []string{"--version"}, "seat-usher v0.1.0\n"},
		{"under a caller's name, which is not this program's", builtVersion, []string{"--program", "caller", "--version"}, "seat-usher v0.1.0\n"},
		{"before a fault, which is then not read", builtVersion, []string{"--version", "--nope"}, "seat-usher v0.1.0\n"},
		{"before a pick, which is then not made", builtVersion, []string{"--version", "--json"}, "seat-usher v0.1.0\n"},
		{"from a build that recorded no version", "", []string{"--version"}, "seat-usher unknown\n"},
	}
	for _, row := range rows {
		scene := newScene(t)
		scene.addSeat(t, "a1", "5.0")
		scene.version = row.version
		answer := scene.run(row.arguments...)
		if answer.exitCode != 0 || answer.stdout != row.want || answer.stderr != "" {
			t.Errorf("%s: got exit %d, %q and %q; want exit 0 and %q", row.what, answer.exitCode, answer.stdout, answer.stderr, row.want)
		}
		if _, hasLedger := ledgerOf(t, scene); hasLedger {
			t.Errorf("%s: asking for the version wrote the ledger", row.what)
		}
		if lines := scene.journalLines(t); lines != nil {
			t.Errorf("%s: asking for the version wrote the journal: %v", row.what, lines)
		}
	}
}

func TestWhatIsWrittenBeforeVersionIsReadFirst(t *testing.T) {
	scene := newScene(t)
	scene.version = builtVersion

	fault := scene.run("--nope", "--version")
	if fault.exitCode != ExitUsage || fault.stdout != "" || !strings.HasPrefix(fault.stderr, "seat-usher: unknown option: --nope\n") {
		t.Errorf("a fault before --version: got exit %d, %q and %q; want the fault", fault.exitCode, fault.stdout, fault.stderr)
	}
	help := scene.run("--help", "--version")
	if want := ContractUsage("seat-usher") + AdditionsUsage(); help.exitCode != 0 || help.stdout != want {
		t.Errorf("--help before --version: got exit %d and:\n%s\nwant the usage text", help.exitCode, help.stdout)
	}
}

// TestEveryOptionTheParserTakesIsInTheUsageText keeps an option from being added to the parser
// and to no usage text: one the contract's text does not name must be in the additions' block.
func TestEveryOptionTheParserTakesIsInTheUsageText(t *testing.T) {
	options := []string{estimatedMinutesOption, versionOption}
	for _, option := range valueOptions {
		options = append(options, option.name)
	}
	for name := range switches {
		options = append(options, name)
	}
	contract, additions := ContractUsage("seat-usher"), AdditionsUsage()
	for _, option := range options {
		if !strings.Contains(contract, option+" ") && !strings.Contains(additions, "  "+option) {
			t.Errorf("%s is in neither the contract's usage text nor the additions' block", option)
		}
	}
}
