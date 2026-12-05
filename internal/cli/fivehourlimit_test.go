package cli

import (
	"strings"
	"testing"

	"github.com/ZviBaratz/seat-usher/internal/reference"
)

// What the tests of the answer's on-request key are written with.
const (
	// fiveHourLimitKey is the key the answer's usage gains when the caller asks for it.
	fiveHourLimitKey = "no_five_hour_limit"
	// usageFiveHourLinePrefix starts the line of the usage's 5h figure in the printed answer. The
	// reset of the same name is printed further down, so the first such line is the usage's.
	usageFiveHourLinePrefix = `    "five_hour": `
	// fiveHourLimitFault is the fault of asking for the key and not for the object it is a key of.
	fiveHourLimitFault = "--json-5h-limit adds a key to the JSON object, so it needs --json"
)

// fiveHourLimitRow is one pick, and what the answer says of the seat's plan when it is asked to.
type fiveHourLimitRow struct {
	what string
	// build puts the seat a1 into the scene.
	build func(t *testing.T, scene *scene)
	// isPinned names the seat with --profile, and isStrict asks as a headless caller does.
	isPinned, isStrict bool
	wantExit           int
	// wantsNoLimit is whether the answer says the picked seat's plan has no 5h limit.
	wantsNoLimit bool
}

// arguments are the options that shape the row's pick.
func (r fiveHourLimitRow) arguments() []string {
	var arguments []string
	if r.isPinned {
		arguments = append(arguments, "--profile", "a1")
	}
	if r.isStrict {
		arguments = append(arguments, "--strict")
	}
	return arguments
}

// fiveHourLimitRows are the picks the on-request key is asked about.
func fiveHourLimitRows() []fiveHourLimitRow {
	maxSeat := seatWith(reference.MaxSeat{Week: "30.0", FetchedSecondsAgo: sceneCacheAgeSeconds}.Cache)
	teamSeat := func(utilization string) func(t *testing.T, scene *scene) {
		return func(t *testing.T, scene *scene) { scene.addSeat(t, "a1", utilization) }
	}
	neverMeasured := func(t *testing.T, scene *scene) { scene.home.AddProfile(t, "a1", reference.NoUsageCache) }
	return []fiveHourLimitRow{
		{what: "a seat on a plan with no 5h limit", build: maxSeat, wantsNoLimit: true},
		{what: "the same seat, pinned", build: maxSeat, isPinned: true, wantsNoLimit: true},
		{what: "a seat with a 5h window", build: teamSeat("5.0")},
		// Its 5h figure is null as the Max seat's is: the key is what tells the two apart.
		{what: "a seat that was never measured", build: neverMeasured},
		{what: "a pool that is used up, which names no seat", build: teamSeat("99.0"), isStrict: true, wantExit: 2},
	}
}

func TestTheAnswerSaysWhetherThePlanHasNoFiveHourLimitWhenAsked(t *testing.T) {
	for _, row := range fiveHourLimitRows() {
		scene := newScene(t)
		row.build(t, scene)
		answer := scene.run(append([]string{"--dry-run", "--json", "--json-5h-limit"}, row.arguments()...)...)
		if answer.exitCode != row.wantExit {
			t.Errorf("%s: got exit %d and %q, want exit %d", row.what, answer.exitCode, answer.stderr, row.wantExit)
			continue
		}
		usage := decoded(t, answer)["usage"].(map[string]any)
		if got, isPrinted := usage[fiveHourLimitKey]; !isPrinted || got != row.wantsNoLimit {
			t.Errorf("%s: usage.%s is %v (printed: %t), want %t", row.what, fiveHourLimitKey, got, isPrinted, row.wantsNoLimit)
		}
		if row.wantsNoLimit && usage["five_hour"] != nil {
			t.Errorf("%s: usage.five_hour is %v on a plan with no 5h limit, want null", row.what, usage["five_hour"])
		}
	}
}

// withLineAfterUsageFiveHour is a printed answer with one line added below its usage's 5h figure.
func withLineAfterUsageFiveHour(t *testing.T, printed, added string) string {
	t.Helper()
	lines := strings.Split(printed, "\n")
	for index, line := range lines {
		if strings.HasPrefix(line, usageFiveHourLinePrefix) {
			withLine := append([]string{}, lines[:index+1]...)
			withLine = append(withLine, added)
			return strings.Join(append(withLine, lines[index+1:]...), "\n")
		}
	}
	t.Fatalf("the answer has no line for its usage's 5h figure:\n%s", printed)
	return ""
}

// TestTheFiveHourLimitKeyIsOneLineMoreInTheContractsObject pins both halves of the addition:
// without the option the object is the contract's, which the recorded answers hold byte for byte,
// and with it the object is that one and exactly one line more.
func TestTheFiveHourLimitKeyIsOneLineMoreInTheContractsObject(t *testing.T) {
	for _, row := range fiveHourLimitRows() {
		scene := newScene(t)
		row.build(t, scene)
		arguments := append([]string{"--dry-run", "--json"}, row.arguments()...)
		plain := scene.run(arguments...)
		asked := scene.run(append(arguments, "--json-5h-limit")...)

		if strings.Contains(plain.stdout, fiveHourLimitKey) {
			t.Errorf("%s: the answer names %s although nobody asked:\n%s", row.what, fiveHourLimitKey, plain.stdout)
		}
		addedLine := `    "` + fiveHourLimitKey + `": false,`
		if row.wantsNoLimit {
			addedLine = `    "` + fiveHourLimitKey + `": true,`
		}
		want := withLineAfterUsageFiveHour(t, plain.stdout, addedLine)
		if asked.stdout != want || asked.stderr != plain.stderr || asked.exitCode != plain.exitCode {
			t.Errorf("%s: asked for the key, got exit %d, %q and:\n%s\nwant exit %d, %q and the plain answer with one line more:\n%s",
				row.what, asked.exitCode, asked.stderr, asked.stdout, plain.exitCode, plain.stderr, want)
		}
	}
}

func TestTheJournalKeepsTheAnswerAsItWasPrinted(t *testing.T) {
	rows := []struct {
		what      string
		arguments []string
		wantsKey  bool
	}{
		{"a pick that asked for the key", []string{"--dry-run", "--json", "--json-5h-limit"}, true},
		{"a pick that did not", []string{"--dry-run", "--json"}, false},
	}
	for _, row := range rows {
		scene := newScene(t)
		seatWith(reference.MaxSeat{Week: "30.0", FetchedSecondsAgo: sceneCacheAgeSeconds}.Cache)(t, scene)
		scene.run(row.arguments...)
		answer := journalEntryOf(t, scene.journalLines(t)[0])["answer"].(map[string]any)
		got, isKept := answer["usage"].(map[string]any)[fiveHourLimitKey]
		if isKept != row.wantsKey || (row.wantsKey && got != true) {
			t.Errorf("%s: the journal's answer has usage.%s as %v (kept: %t), want kept: %t", row.what, fiveHourLimitKey, got, isKept, row.wantsKey)
		}
	}
}

func TestTheFiveHourLimitKeyNeedsTheObjectItIsAKeyOf(t *testing.T) {
	for _, arguments := range [][]string{
		{"--json-5h-limit"},
		{"--dry-run", "--json-5h-limit"},
		{"--explain", "--json-5h-limit"},
	} {
		scene := newScene(t)
		scene.addSeat(t, "a1", "5.0")
		answer := scene.run(arguments...)
		wantStderr := "seat-usher: " + fiveHourLimitFault + "\n" + ContractUsage("seat-usher") + AdditionsUsage()
		if answer.exitCode != ExitUsage || answer.stdout != "" || answer.stderr != wantStderr {
			t.Errorf("%v: got exit %d, %q and a standard error that starts %q; want exit %d and the fault %q",
				arguments, answer.exitCode, answer.stdout, firstLine(answer.stderr), ExitUsage, fiveHourLimitFault)
		}
		if _, hasLedger := ledgerOf(t, scene); hasLedger {
			t.Errorf("%v: a command line at fault wrote the ledger", arguments)
		}
	}
}
