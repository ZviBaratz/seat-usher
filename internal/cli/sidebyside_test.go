package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ZviBaratz/seat-usher/internal/reference"
	"github.com/ZviBaratz/seat-usher/internal/tenants"
)

// Seats of the comparison's fixture.
const (
	sideFreshSeat = "a1"
	sideBusySeat  = "b2"
	sideMaxSeat   = "m1"
	// sideCacheAgeSeconds is how long before the fixture's moment every usage cache was written.
	sideCacheAgeSeconds = 30
	// sideBusyFiveHour and sideMaxWeek are the utilizations that tell the seats apart.
	sideBusyFiveHour  = "55.0"
	sideSpentFiveHour = "100.0"
	sideMaxWeek       = "30.0"
)

// What the comparison's lanes are asked with.
const (
	sideModel  = "claude-sonnet-5"
	sideEffort = "medium"
)

// Where the fixture keeps what a run needs besides its seats.
const (
	// sideBuilderPath is where the reference picker looks for the account-directory builder when no
	// checkout is named: under the fixture HOME, so the real builder is never run.
	sideBuilderPath = ".dotfiles/scripts/claude-account-dirs.sh"
	// sideRoutedRepository is a repository whose owner a route names, outside every path route,
	// and sideStrangerRepository one whose owner no route names, under a path route.
	sideRoutedRepository   = "repos/widgets"
	sideStrangerRepository = "work/stranger"
	// sideWorkPath is a directory under the fixture HOME that a path route names.
	sideWorkPath = "work"
	// sideHomeToken stands for the fixture HOME in a case's arguments and in the compared streams.
	sideHomeToken = "{{HOME}}"
	// sideZoneFile is a zone the machine keeps as a file: one with a half-hour offset and no
	// daylight saving, so that its times of day cannot be mistaken for UTC's or the fixture zone's.
	sideZoneFile = "/usr/share/zoneinfo/Asia/Kolkata"
	// sideClockAttempts is how many times a run is repeated until one fits inside one second. The
	// reference picker reads the real clock, and the two sides agree byte for byte only when both
	// read the same second.
	sideClockAttempts = 6
)

// Account-directory builders, as scripts. The first is the one the reference picker's own table
// uses.
const (
	sideBuilderThatBuilds = "#!/bin/sh\nprintf '%s' \"/fixture/account-dirs/$1\"\n"
	sideBuilderThatFails  = "#!/bin/sh\nprintf '%s' \"/fixture/account-dirs/$1\"\nexit 1\n"
	sideBuilderThatIsMute = "#!/bin/sh\nexit 0\n"
)

// sideTable is a pool table of two tenants, one reached by a path route and one by default, as
// the zsh the reference picker reads and as the document seat-usher reads.
const (
	sideTableZsh = `typeset -gA CLAUDE_TENANT_POOL
CLAUDE_TENANT_POOL=( t1 "a1 b2" t2 "m1" )
CLAUDE_TENANT_PATH_ROUTES=( "~/work=t2" )
CLAUDE_TENANT_DEFAULT=t1
`
	sideTableDocument = `{"pools":{"t1":"a1 b2","t2":"m1"},"path_routes":["~/work=t2"],"default":"t1"}`
)

// sideOwnerTable is the same table with a route by a repository's owner before the path route.
const (
	sideOwnerTableZsh = `typeset -gA CLAUDE_TENANT_POOL
CLAUDE_TENANT_POOL=( t1 "a1 b2" t2 "m1" )
CLAUDE_TENANT_ROUTES=( "ac*=t2" )
CLAUDE_TENANT_PATH_ROUTES=( "~/work=t2" )
CLAUDE_TENANT_DEFAULT=t1
`
	sideOwnerTableDocument = `{"pools":{"t1":"a1 b2","t2":"m1"},"routes":["ac*=t2"],"path_routes":["~/work=t2"],"default":"t1"}`
)

// sideCase is one run of the command that the two sides are compared on.
type sideCase struct {
	what      string
	arguments []string
	variables map[string]string
	rates     map[string]string
	// builder is the account-directory builder's script, or empty for a fixture with none.
	builder string
	// tableZsh and tableDocument are one pool table, written for each side.
	tableZsh, tableDocument string
	// hasNoSeats leaves the fixture without a seat, and hasOnlyASpentSeat gives it one seat whose
	// 5h window is used up.
	hasNoSeats, hasOnlyASpentSeat bool
	// resolve, when set, gives the `resolution` seat-usher's pool table carries for its fixture:
	// the case is then run as a caller that resolves the tenant itself, and git must not be asked.
	resolve func(home *reference.Home) string
	// prepare, when set, changes the fixture after its seats are written, with every usage cache
	// it writes dated from the given moment.
	prepare func(t *testing.T, home *reference.Home, now int64)
	// neededFile, when set, is a file of the machine the case reads. The case is skipped on a
	// machine without it.
	neededFile string
}

// usageFaultCases are command lines the parser refuses or answers without a pick.
func usageFaultCases() []sideCase {
	lines := [][]string{
		{"--dir"}, {"--dir", ""}, {"--dir="},
		{"--tenant"}, {"--tenant="},
		{"--profile"}, {"--profile", ""}, {"--profile="},
		{"--model"}, {"--model="}, {"--effort"}, {"--effort="},
		{"--est-minutes"}, {"--est-minutes", "abc"}, {"--est-minutes=-5"}, {"--est-minutes", "00"},
		{"--est-minutes=1.5"}, {"--est-minutes", "+5"}, {"--est-minutes", " 5"}, {"--est-minutes="},
		{"--gate"}, {"--gate", "--effort", "high"}, {"--gate", "--model", "m"},
		{"--gate", "--model", "m", "--effort", "e", "--est-minutes", "x"},
		{"--", "x"}, {"x"}, {"x=y"}, {"--strict=1"}, {"-x"}, {"--json=1"}, {"--Dir", "x"},
		{"--json", "--nope", "--help"}, {"--dry-run", "--help", "--nope"}, {"-h"}, {"--help"},
		{"--dir=a=b", "--nope"}, {"--dry-run", "--dry-run", "--"},
	}
	cases := make([]sideCase, len(lines))
	for index, line := range lines {
		cases[index] = sideCase{what: "the command line " + strings.Join(line, " "), arguments: line, hasNoSeats: true}
	}
	return cases
}

// gatedLane is a gated, pinned preview of a lane of the given length.
func gatedLane(minutes string) []string {
	return []string{"--profile", sideFreshSeat, "--dry-run", "--json", "--gate",
		"--model", sideModel, "--effort", sideEffort, "--est-minutes", minutes}
}

// pickCases are runs that make a pick: the ones the recorded answers do not reach.
func pickCases() []sideCase {
	table := func(what string, arguments ...string) sideCase {
		return sideCase{what: what, arguments: arguments, tableZsh: sideTableZsh, tableDocument: sideTableDocument}
	}
	return []sideCase{
		{what: "a preview, by name", arguments: []string{"--dry-run"}},
		{what: "a preview, as JSON", arguments: []string{"--dry-run", "--json"}},
		{what: "a preview, explained", arguments: []string{"--dry-run", "--explain"}},
		{what: "a preview, explained and as JSON, for a model", arguments: []string{"--dry-run", "--explain", "--json", "--model", sideModel}},
		{what: "a pick whose builder builds", arguments: []string{"--json"}, builder: sideBuilderThatBuilds},
		{what: "a pick whose builder fails", arguments: []string{"--json"}, builder: sideBuilderThatFails},
		{what: "a pick whose builder prints nothing", arguments: []string{"--json"}, builder: sideBuilderThatIsMute},
		{what: "a pick with no builder", arguments: []string{"--json"}},
		{what: "a pick with no builder, by name", arguments: nil},
		{what: "a pick with no builder, explained", arguments: []string{"--explain"}},
		{what: "a strict pick whose builder builds", arguments: []string{"--strict", "--json"}, builder: sideBuilderThatBuilds},
		{
			what:      "a pick the gate refuses, with a builder at hand",
			arguments: []string{"--json", "--gate", "--model", sideModel, "--effort", sideEffort, "--est-minutes", "600"},
			builder:   sideBuilderThatBuilds,
		},
		{
			what:      "a pinned pick the gate admits, with a builder at hand",
			arguments: []string{"--profile", sideFreshSeat, "--json", "--gate", "--model", sideModel, "--effort", sideEffort, "--est-minutes", "5"},
			builder:   sideBuilderThatBuilds,
		},
		{what: "a lane of one minute", arguments: gatedLane("1")},
		{what: "a lane of 45 minutes", arguments: gatedLane("45")},
		{what: "a lane of ten hours", arguments: gatedLane("600")},
		{what: "a lane whose length is padded with zeros", arguments: gatedLane("007")},
		{what: "a lane of a day, written with =", arguments: append(gatedLane("30"), "--est-minutes=1440")},
		{what: "the longest lane that is read whole, whose projection wraps", arguments: gatedLane("999999999999999999")},
		{what: "a lane whose projection wraps to below zero", arguments: gatedLane("100000000000000000")},
		{what: "a pool that is used up", arguments: []string{"--dry-run"}, hasOnlyASpentSeat: true},
		{what: "a pool that is used up, for a strict caller", arguments: []string{"--dry-run", "--strict", "--json"}, hasOnlyASpentSeat: true},
		{what: "a lane at a rate from the table", arguments: gatedLane("90"), rates: map[string]string{sideModel + ":" + sideEffort: "40"}},
		{what: "a gated pick that is not pinned", arguments: []string{"--dry-run", "--json", "--gate", "--model", sideModel, "--effort", sideEffort, "--est-minutes", "120"}},
		{what: "a gated pick, explained", arguments: []string{"--dry-run", "--explain", "--gate", "--model", sideModel, "--effort", sideEffort, "--est-minutes", "240"}},
		{what: "no seat at all", arguments: []string{"--dry-run", "--json"}, hasNoSeats: true},
		{what: "no seat at all, by name", arguments: []string{"--dry-run"}, hasNoSeats: true},
		{what: "a pinned seat that does not exist", arguments: []string{"--profile", "nobody", "--json"}},
		{
			what: "a pinned seat whose credential is a link to nothing", arguments: []string{"--profile", sideFreshSeat, "--dry-run", "--json"},
			prepare: func(t *testing.T, home *reference.Home, _ int64) {
				home.ReplaceCredentialWithDanglingLink(t, sideFreshSeat)
			},
		},
		{
			what: "a seat whose plan tier is the word for no tier", arguments: []string{"--profile", sideFreshSeat, "--dry-run", "--json"},
			prepare: func(t *testing.T, home *reference.Home, now int64) {
				cache := reference.TeamSeat{PlanTier: `"unknown"`, FetchedSecondsAgo: sideCacheAgeSeconds}.Cache(now)
				home.AddProfile(t, sideFreshSeat, cache)
				home.SetCacheAge(t, sideFreshSeat, now, sideCacheAgeSeconds)
			},
		},
		{
			what: "a zone given as a file's path", arguments: []string{"--dry-run"}, hasOnlyASpentSeat: true,
			variables: map[string]string{"TZ": ":" + sideZoneFile}, neededFile: sideZoneFile,
		},
		{
			what: "a zone given as a file's path, with no colon before it", arguments: []string{"--dry-run"}, hasOnlyASpentSeat: true,
			variables: map[string]string{"TZ": sideZoneFile}, neededFile: sideZoneFile,
		},
		table("a directory under a path route", "--dry-run", "--json", "--dir", sideHomeToken+"/"+sideWorkPath),
		table("a directory below a path route", "--dry-run", "--explain", "--dir", sideHomeToken+"/"+sideWorkPath+"/deeper"),
		table("a directory no route names", "--dry-run", "--json", "--dir", sideHomeToken),
		table("a directory that does not exist", "--dry-run", "--json", "--dir", sideHomeToken+"/nowhere"),
		table("a tenant named outright", "--dry-run", "--json", "--tenant", "t2"),
		table("a tenant the table does not hold", "--dry-run", "--json", "--tenant", "t9"),
		{
			what: "a repository whose owner a route names", arguments: []string{"--dry-run", "--explain", "--json", "--dir", sideHomeToken + "/" + sideRoutedRepository},
			tableZsh: sideOwnerTableZsh, tableDocument: sideOwnerTableDocument,
		},
		{
			what: "a repository no route names, under a path route", arguments: []string{"--dry-run", "--json", "--dir", sideHomeToken + "/" + sideStrangerRepository},
			tableZsh: sideOwnerTableZsh, tableDocument: sideOwnerTableDocument,
		},
		{
			what: "a table whose default has no pool", arguments: []string{"--dry-run", "--json"},
			tableZsh:      "typeset -gA CLAUDE_TENANT_POOL\nCLAUDE_TENANT_POOL=( t1 \"a1\" )\nCLAUDE_TENANT_DEFAULT=t7\n",
			tableDocument: `{"pools":{"t1":"a1"},"default":"t7"}`,
		},
		{
			what: "a table whose path route is not absolute", arguments: []string{"--dry-run", "--explain"},
			tableZsh:      "typeset -gA CLAUDE_TENANT_POOL\nCLAUDE_TENANT_POOL=( t1 \"a1\" )\nCLAUDE_TENANT_PATH_ROUTES=( \"work=t1\" )\n",
			tableDocument: `{"pools":{"t1":"a1"},"path_routes":["work=t1"]}`,
		},
		{
			what: "a table whose path route names a user's home", arguments: []string{"--dry-run"},
			tableZsh:      "typeset -gA CLAUDE_TENANT_POOL\nCLAUDE_TENANT_POOL=( t1 \"a1\" )\nCLAUDE_TENANT_PATH_ROUTES=( \"~someone/work=t1\" )\n",
			tableDocument: `{"pools":{"t1":"a1"},"path_routes":["~someone/work=t1"]}`,
		},
		{
			what: "a table with pools, no route and no default", arguments: []string{"--dry-run", "--json"},
			tableZsh:      "typeset -gA CLAUDE_TENANT_POOL\nCLAUDE_TENANT_POOL=( t1 \"a1\" )\n",
			tableDocument: `{"pools":{"t1":"a1"}}`,
		},
		{
			what: "a table whose pool names a seat that is not a name", arguments: []string{"--dry-run", "--json"},
			tableZsh:      "typeset -gA CLAUDE_TENANT_POOL\nCLAUDE_TENANT_POOL=( t1 \"a1 b/2\" )\nCLAUDE_TENANT_DEFAULT=t1\n",
			tableDocument: `{"pools":{"t1":"a1 b/2"},"default":"t1"}`,
		},
	}
}

// TestUsageFaultsAgreeWithTheReferencePicker puts command lines the parser refuses through both
// commands. seat-usher's usage text goes on to list what it adds, and nothing else may differ.
func TestUsageFaultsAgreeWithTheReferencePicker(t *testing.T) {
	dotfiles := reference.Dotfiles(t)
	for _, run := range usageFaultCases() {
		t.Run(run.what, func(t *testing.T) { compareCommands(t, dotfiles, run) })
	}
}

// TestPicksAgreeWithTheReferencePicker puts whole picks through both commands, each on its own
// copy of one fixture, and fails on any byte of either stream that differs.
//
// The recorded answers pin the cases the reference picker's own table has. These are the ones it
// has none of: a lane of another length than the default, a builder that fails or prints nothing,
// and a pool table that routes by path.
func TestPicksAgreeWithTheReferencePicker(t *testing.T) {
	dotfiles := reference.Dotfiles(t)
	for _, run := range pickCases() {
		t.Run(run.what, func(t *testing.T) { compareCommands(t, dotfiles, run) })
	}
}

// compareCommands runs one case through the reference picker and through seat-usher, and fails on
// any difference in the exit code or in either stream.
func compareCommands(t *testing.T, dotfiles string, run sideCase) {
	t.Helper()
	if run.neededFile != "" {
		if _, err := os.Stat(run.neededFile); err != nil {
			t.Skipf("this machine has no %s", run.neededFile)
		}
	}
	for attempt := 0; attempt < sideClockAttempts; attempt++ {
		now := time.Now().Unix()
		referenceHome, ownHome := sideHome(t, run, now), sideHome(t, run, now)
		want := referenceHome.RunCommand(t, dotfiles, reference.Command{
			Arguments:   filledArguments(run.arguments, referenceHome),
			Variables:   run.variables,
			Rates:       run.rates,
			TenantsFile: run.tableZsh,
		})
		if want.NotBefore != want.NotAfter {
			continue
		}
		got := runOwnCommand(t, run, ownHome, want.NotBefore)

		wantStdout, wantStderr := tokenized(want.Stdout, referenceHome), tokenized(want.Stderr, referenceHome)
		additions := strings.TrimSuffix(AdditionsUsage(), "\n")
		if want.ExitCode == ExitUsage {
			wantStderr += "\n" + additions
		}
		if strings.HasPrefix(want.Stdout, "Usage: ") {
			wantStdout += "\n" + additions
		}
		if got.exitCode != want.ExitCode {
			t.Errorf("exit code: seat-usher %d, the reference picker %d", got.exitCode, want.ExitCode)
		}
		if gotStdout := tokenized(got.stdout, ownHome); gotStdout != wantStdout {
			t.Errorf("standard output:\n--- seat-usher\n%s\n--- the reference picker\n%s", gotStdout, wantStdout)
		}
		if gotStderr := tokenized(got.stderr, ownHome); gotStderr != wantStderr {
			t.Errorf("standard error:\n--- seat-usher\n%s\n--- the reference picker\n%s", gotStderr, wantStderr)
		}
		// A real pick takes its turn in the ledger, and both sides ran in one second.
		if gotLedger, wantLedger := ledgerText(t, ownHome), ledgerText(t, referenceHome); gotLedger != wantLedger {
			t.Errorf("the ledger after the run:\n--- seat-usher\n%s\n--- the reference picker\n%s", gotLedger, wantLedger)
		}
		return
	}
	t.Fatalf("no run of the reference picker fitted inside one second in %d tries", sideClockAttempts)
}

// sideHome builds one copy of a case's fixture, with every usage cache written at the given moment.
func sideHome(t *testing.T, run sideCase, now int64) *reference.Home {
	t.Helper()
	home := reference.NewHome(t)
	if err := os.MkdirAll(filepath.Join(home.Dir, sideWorkPath, "deeper"), 0o755); err != nil {
		t.Fatalf("creating the routed directory: %v", err)
	}
	if run.builder != "" {
		home.WriteFile(t, sideBuilderPath, run.builder)
		if err := os.Chmod(filepath.Join(home.Dir, sideBuilderPath), 0o755); err != nil {
			t.Fatalf("making the builder runnable: %v", err)
		}
	}
	home.AddRepository(t, sideRoutedRepository, reference.RepositoryRemote{Name: "origin", URL: "git@github.com:Acme/widgets.git"})
	home.AddRepository(t, sideStrangerRepository, reference.RepositoryRemote{Name: "origin", URL: "https://github.com/someone/widgets"})
	addSideSeats(t, home, run, now)
	if run.prepare != nil {
		run.prepare(t, home, now)
	}
	return home
}

// addSideSeats gives a fixture the seats its case asks for: none, one that is spent, or the three
// the comparison tells apart.
func addSideSeats(t *testing.T, home *reference.Home, run sideCase, now int64) {
	t.Helper()
	if run.hasNoSeats {
		return
	}
	if run.hasOnlyASpentSeat {
		home.AddProfile(t, sideFreshSeat, reference.TeamSeat{FiveHourUtilization: sideSpentFiveHour, FetchedSecondsAgo: sideCacheAgeSeconds}.Cache(now))
		home.SetCacheAge(t, sideFreshSeat, now, sideCacheAgeSeconds)
		return
	}
	caches := map[string]string{
		sideFreshSeat: reference.TeamSeat{FetchedSecondsAgo: sideCacheAgeSeconds}.Cache(now),
		sideBusySeat:  reference.TeamSeat{FiveHourUtilization: sideBusyFiveHour, FetchedSecondsAgo: sideCacheAgeSeconds}.Cache(now),
		sideMaxSeat:   reference.MaxSeat{Week: sideMaxWeek, FetchedSecondsAgo: sideCacheAgeSeconds}.Cache(now),
	}
	for profile, cache := range caches {
		home.AddProfile(t, profile, cache)
		home.SetCacheAge(t, profile, now, sideCacheAgeSeconds)
	}
}

// noLedger stands for a fixture whose runs left no ledger.
const noLedger = "(no ledger)"

// ledgerIn reads the round-robin ledger the runs on a fixture left, and whether there is one.
func ledgerIn(t *testing.T, home *reference.Home) (string, bool) {
	t.Helper()
	content, err := os.ReadFile(filepath.Join(home.AccountRoot(), ledgerName))
	if os.IsNotExist(err) {
		return "", false
	}
	if err != nil {
		t.Fatalf("reading the ledger: %v", err)
	}
	return string(content), true
}

// ledgerText is a fixture's ledger for a comparison: its content, or a word for none.
func ledgerText(t *testing.T, home *reference.Home) string {
	t.Helper()
	if content, hasLedger := ledgerIn(t, home); hasLedger {
		return content
	}
	return noLedger
}

// filledArguments is a case's arguments with the fixture HOME in place of its token.
func filledArguments(arguments []string, home *reference.Home) []string {
	filled := make([]string, len(arguments))
	for index, argument := range arguments {
		filled[index] = strings.ReplaceAll(argument, sideHomeToken, home.Dir)
	}
	return filled
}

// tokenized is a stream with the fixture HOME replaced by its token, so that the two sides'
// streams can be compared although each ran on its own copy.
func tokenized(stream string, home *reference.Home) string {
	return strings.ReplaceAll(stream, home.Dir, sideHomeToken)
}

// ownAnswer is what seat-usher answered to one case.
type ownAnswer struct {
	exitCode       int
	stdout, stderr string
}

// runOwnCommand runs seat-usher on its copy of a case's fixture, as a caller that keeps the
// reference picker's contract would, with its clock at the second the reference picker ran in.
func runOwnCommand(t *testing.T, run sideCase, home *reference.Home, now int64) ownAnswer {
	t.Helper()
	environment := map[string]string{
		"HOME":                     home.Dir,
		"TZ":                       reference.FixtureTimeZone,
		"CLAUDE_ACCOUNT_DIRS_ROOT": home.AccountRoot(),
		"CLAUDE_PICK_PROC_ROOT":    home.MachineWithNoReadings(),
	}
	for name, value := range run.variables {
		environment[name] = value
	}
	arguments := []string{"--program", referenceProgram}
	document := run.tableDocument
	if len(run.rates) > 0 {
		encoded, err := json.Marshal(map[string]any{"rates": run.rates})
		if err != nil {
			t.Fatalf("encoding the rate table: %v", err)
		}
		document = string(encoded)
	}
	if document != "" {
		arguments = append(arguments, "--pool-table", standardInput)
	}
	var git tenants.GitRunner
	if run.resolve != nil {
		document = strings.TrimSuffix(document, "}") + `,"resolution":` + run.resolve(home) + "}"
		git = func(directory string, _ ...string) (string, int) {
			t.Errorf("git was asked about %s, although the caller had resolved the tenant", directory)
			return "", 1
		}
	}
	if run.builder != "" {
		arguments = append(arguments, "--account-dir-builder", filepath.Join(home.Dir, sideBuilderPath))
	}
	arguments = append(arguments, filledArguments(run.arguments, home)...)

	var stdout, stderr bytes.Buffer
	exitCode := Run(arguments, System{
		Stdin:  strings.NewReader(document),
		Stdout: &stdout,
		Stderr: &stderr,
		Lookup: func(name string) (string, bool) {
			value, isSet := environment[name]
			return value, isSet
		},
		// What the reference picker's own run hands the programs it starts.
		Environment:      []string{"HOME=" + home.Dir, "PATH=" + os.Getenv("PATH")},
		Now:              func() int64 { return now },
		WorkingDirectory: home.Dir,
		Program:          "seat-usher",
		Git:              git,
	})
	return ownAnswer{
		exitCode: exitCode,
		stdout:   strings.TrimSuffix(stdout.String(), "\n"),
		stderr:   strings.TrimSuffix(stderr.String(), "\n"),
	}
}
