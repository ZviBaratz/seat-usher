package policy

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/ZviBaratz/seat-usher/internal/clauthstore"
	"github.com/ZviBaratz/seat-usher/internal/ledger"
	"github.com/ZviBaratz/seat-usher/internal/reference"
	"github.com/ZviBaratz/seat-usher/internal/tenants"
	"github.com/ZviBaratz/seat-usher/internal/tuning"
)

// Paths inside a scenario's fixture HOME, relative to it.
const (
	machineDirectory  = "machine"
	liveSessionsPath  = ".clauth/live_sessions"
	holdersPathFormat = ".local/state/claude-account-dirs/%s/holders/%s"
	profileListPath   = ".clauth/profiles.toml"
	recordedPickLabel = "recorded"
)

// deadHolderBase is the first of the process ids a dead holder is given. They are above the kernel's
// default ceiling, so nothing has them.
const deadHolderBase = 9999990

// TestPicksAgreeWithTheReferencePicker puts every scenario through the zsh picker and through Pick,
// and fails on any output that differs.
//
// The zsh picker reads the real clock, several times in one pick, and Pick is given its moment. So
// each printed field is compared on its own against the values Pick gives for every moment the zsh
// run spanned: a field depends on one reading of the clock, and a whole pick can depend on several.
func TestPicksAgreeWithTheReferencePicker(t *testing.T) {
	dotfiles := reference.Dotfiles(t)
	scenarios := append(writtenScenarios(), generatedSideScenarios()...)
	comparedFields := 0
	for _, scenario := range scenarios {
		comparedFields += compareScenario(t, dotfiles, scenario)
	}
	if comparedFields == 0 {
		t.Fatal("no field was compared: the run asserted nothing")
	}
	t.Logf("%d fields compared over %d scenarios and %d picks each", comparedFields, len(scenarios), len(sidePicks))
}

// installed is a scenario's fixture, ready for both implementations.
type installed struct {
	scenario sideScenario
	home     *reference.Home
	knobs    map[string]string
}

// install builds a scenario's fixture HOME.
func install(t *testing.T, scenario sideScenario) installed {
	t.Helper()
	home := reference.NewHome(t)
	now := nowEpoch()
	ownPID := strconv.Itoa(os.Getpid())
	knobs := map[string]string{}
	for name, value := range scenario.knobs {
		knobs[name] = value
	}

	var quarantined []string
	for _, seat := range scenario.seats {
		usageCache := reference.NoUsageCache
		if seat.cache != nil {
			usageCache = seat.cache(now)
		}
		home.AddProfile(t, seat.profile, usageCache)
		if seat.cacheAgeSeconds > 0 {
			home.SetCacheAge(t, seat.profile, now, seat.cacheAgeSeconds)
		}
		if seat.isDisabled {
			home.WriteProfileConfig(t, seat.profile, "disabled = true\n")
		}
		if seat.isQuarantined {
			quarantined = append(quarantined, seat.profile)
		}
		for holder := 0; holder < seat.liveHolders; holder++ {
			// A leading zero names the same process under another file name.
			home.WriteFile(t, fmt.Sprintf(holdersPathFormat, seat.profile, strings.Repeat("0", holder)+ownPID), "")
		}
		for holder := 0; holder < seat.deadHolders; holder++ {
			home.WriteFile(t, fmt.Sprintf(holdersPathFormat, seat.profile, strconv.Itoa(deadHolderBase+holder)), "")
		}
		if seat.hasLiveSession {
			home.WriteFile(t, filepath.Join(liveSessionsPath, seat.profile+".json"),
				fmt.Sprintf(`{"pid":%s,"start_profile":%q}`+"\n", ownPID, seat.profile))
		}
	}
	if !scenario.hasNoProfileList {
		home.WriteFile(t, profileListPath, profileListQuarantining(quarantined))
	}
	if scenario.activeProfile != "" {
		home.WriteFile(t, statusFile, fmt.Sprintf(`{"active_profile":%q}`+"\n", scenario.activeProfile))
	}
	if scenario.machine != nil {
		machine := scenario.machine
		home.WriteFile(t, filepath.Join(machineDirectory, "proc/loadavg"), machine.loadAverage+" 1.00 1.00 1/1 1\n")
		home.WriteFile(t, filepath.Join(machineDirectory, "sys/devices/system/cpu/online"), machine.onlineCPUs+"\n")
		home.WriteFile(t, filepath.Join(machineDirectory, "proc/meminfo"),
			fmt.Sprintf("MemTotal:       1 kB\nSwapTotal: %s kB\nSwapFree:  %s kB\n", machine.swapTotalKB, machine.swapFreeKB))
	}
	// Always a fixture, and an empty one when the scenario has no machine: the real machine's load
	// changes between the two implementations' readings.
	knobs[tuning.ProcRootVariable] = filepath.Join(home.Dir, machineDirectory)
	for relativePath, content := range scenario.files {
		home.WriteFile(t, relativePath, strings.ReplaceAll(content, ownPIDPlaceholder, ownPID))
	}
	for _, relativePath := range scenario.unreadableFiles {
		if err := os.Chmod(filepath.Join(home.Dir, relativePath), 0); err != nil {
			t.Fatalf("making %s unreadable: %v", relativePath, err)
		}
	}
	fixture := installed{scenario: scenario, home: home, knobs: knobs}
	fixture.restoreLedger(t)
	return fixture
}

// profileListQuarantining is clauth's profile list with the given seats quarantined.
func profileListQuarantining(profiles []string) string {
	if len(profiles) == 0 {
		return profileListWithNoQuarantine
	}
	list := "auth_broken = [\n"
	for _, profile := range profiles {
		list += fmt.Sprintf("  %q,\n", profile)
	}
	return list + "]\n"
}

// ledgerPath is the fixture's pick ledger.
func (f installed) ledgerPath() string { return filepath.Join(f.home.AccountRoot(), ".pick-ledger") }

// restoreLedger puts the pick ledger back as the scenario starts with it.
func (f installed) restoreLedger(t *testing.T) {
	t.Helper()
	if f.scenario.ledger == "" {
		if err := os.Remove(f.ledgerPath()); err != nil && !os.IsNotExist(err) {
			t.Fatalf("removing the ledger: %v", err)
		}
		return
	}
	if err := os.MkdirAll(f.home.AccountRoot(), fixtureDirectoryMode); err != nil {
		t.Fatalf("creating the account root: %v", err)
	}
	if err := os.WriteFile(f.ledgerPath(), []byte(f.scenario.ledger), fixtureFileMode); err != nil {
		t.Fatalf("writing the ledger: %v", err)
	}
}

// lookup reads the fixture's environment knobs.
func (f installed) lookup(name string) (string, bool) {
	value, isSet := f.knobs[name]
	return value, isSet
}

// pickAt is this code's pick in the fixture, measured at one moment and rendered at another.
func (f installed) pickAt(pick sidePick, isDryRun bool, now, renderNow int64) Outcome {
	scenario := f.scenario
	request := Request{
		Tenant:   tenants.Resolution{Tenant: scenario.tenant, State: scenario.resolverState, Why: scenario.resolverWhy},
		IsStrict: pick.isStrict,
		IsForced: pick.isForced,
		IsDryRun: isDryRun,
		Model:    pick.model,
	}
	return Pick(request, Environment{
		Store:       clauthstore.Store{Root: f.home.ClauthRoot()},
		AccountRoot: f.home.AccountRoot(),
		ProcRoot:    tuning.ProcRoot(f.lookup),
		Table:       scenario.table,
		Lookup:      f.lookup,
		Now:         now,
		RenderNow:   renderNow,
		Zone:        fixtureZone,
		Program:     reportProgram,
	})
}

// quotedList is a list of words as one quoted zsh word, the way the picker's table holds a pool.
func quotedList(words []string) string { return reference.Quote(strings.Join(words, " ")) }

// tableAssignments is the pool table as the zsh assignments a tenants file makes.
func tableAssignments(table tenants.Table) []string {
	association := func(name string, entries map[string][]string) string {
		tenantNames := make([]string, 0, len(entries))
		for tenant := range entries {
			tenantNames = append(tenantNames, tenant)
		}
		slices.Sort(tenantNames)
		words := make([]string, 0, 2*len(entries))
		for _, tenant := range tenantNames {
			words = append(words, reference.Quote(tenant), quotedList(entries[tenant]))
		}
		return name + "=( " + strings.Join(words, " ") + " )"
	}
	flatPool := make([]string, len(table.FlatPool))
	for index, profile := range table.FlatPool {
		flatPool[index] = reference.Quote(profile)
	}
	buckets := make([]string, len(table.Buckets))
	for index, bucket := range table.Buckets {
		buckets[index] = quotedList(bucket)
	}
	return []string{
		association("CLAUDE_TENANT_POOL", table.Pools),
		association("CLAUDE_TENANT_OVERFLOW", table.Overflow),
		association("CLAUDE_TENANT_SPILL", table.Spill),
		"CLAUDE_ACCOUNT_POOL=( " + strings.Join(flatPool, " ") + " )",
		"CLAUDE_TENANT_BUCKETS=( " + strings.Join(buckets, " ") + " )",
	}
}

// knobAssignments is the fixture's knobs as zsh assignments, in a stable order.
//
// They are plain assignments, not a `VAR=x command` prefix: a prefix lasts for that one command, and
// the picker's functions read the knobs several calls down.
func (f installed) knobAssignments() []string {
	names := make([]string, 0, len(f.knobs))
	for name := range f.knobs {
		names = append(names, name)
	}
	slices.Sort(names)
	assignments := make([]string, len(names))
	for index, name := range names {
		assignments[index] = name + "=" + reference.Quote(f.knobs[name])
	}
	return assignments
}

// pickCall is the zsh that makes one pick and prints its outputs under a label.
func (f installed) pickCall(pick sidePick, label string) string {
	return fmt.Sprintf(`_claude_pick_for_dir '' %s %s %s %s >/dev/null 2>"$HOME/.report"; emit %s $?`,
		reference.Quote(f.scenario.tenant), flag(pick.isStrict), flag(pick.isForced), reference.Quote(pick.model),
		reference.Quote(label))
}

// snippet is the zsh that puts the fixture through every pick as a dry run, and then through the
// first of them for real, so that the ledger it writes can be compared as well.
func (f installed) snippet() string {
	lines := []string{
		emitFunction,
		"unset CLAUDE_CONFIG_DIR HERDR_PANE_ID CLAUDE_ACCOUNT_PROFILE CLAUDE_ACCOUNT_TENANT",
	}
	lines = append(lines, f.knobAssignments()...)
	lines = append(lines, tableAssignments(f.scenario.table)...)
	lines = append(lines,
		"_claude_pick_prog="+reference.Quote(reportProgram),
		"_CLAUDE_TENANT_STATE="+reference.Quote(f.scenario.resolverState),
		"_CLAUDE_TENANT_WHY="+reference.Quote(f.scenario.resolverWhy),
		"typeset -g _claude_pick_dry_run=1",
	)
	for _, pick := range sidePicks {
		lines = append(lines, f.pickCall(pick, pick.label()))
	}
	lines = append(lines, "typeset -g _claude_pick_dry_run=0", f.pickCall(sidePicks[0], recordedPickLabel))
	return strings.Join(lines, "\n")
}

// compareScenario runs one scenario through both implementations and returns how many fields it
// compared.
func compareScenario(t *testing.T, dotfiles string, scenario sideScenario) int {
	t.Helper()
	fixture := install(t, scenario)
	answer := fixture.home.RunFunctions(t, dotfiles, fixture.snippet())
	printed, err := printedPicks(answer.Lines())
	if err != nil {
		t.Errorf("%s: %v", scenario.name, err)
		return 0
	}
	recordedByReference := ledger.Ledger{AccountRoot: fixture.home.AccountRoot()}.Read()
	fixture.restoreLedger(t)

	comparedFields := 0
	for _, pick := range sidePicks {
		what := fmt.Sprintf("%s, %s", scenario.name, pick.label())
		printedFields, wasPrinted := printed[pick.label()]
		if !wasPrinted {
			t.Errorf("%s: the reference picker printed no such pick", what)
			continue
		}
		accepted, runs := map[string]map[string]int{}, 0
		for now := answer.NotBefore; now <= answer.NotAfter; now++ {
			for renderNow := now; renderNow <= answer.NotAfter; renderNow++ {
				runs++
				for name, value := range fieldsOf(fixture.pickAt(pick, true, now, renderNow)) {
					if accepted[name] == nil {
						accepted[name] = map[string]int{}
					}
					accepted[name][value]++
				}
			}
		}
		comparedFields += compareFields(t, what, printedFields, accepted, runs)
	}

	compareRecordedPick(t, fixture, printed[recordedPickLabel], recordedByReference, answer)
	return comparedFields
}

// compareFields fails the test for each field of one pick that the two implementations give
// differently, and returns how many fields the reference picker printed.
func compareFields(t *testing.T, what string, printed map[string]string, accepted map[string]map[string]int, runs int) int {
	t.Helper()
	names := make([]string, 0, len(printed))
	for name := range printed {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		if accepted[name][printed[name]] == 0 {
			t.Errorf("%s: %s is %q in the reference picker and %q here", what, name, printed[name], acceptedValues(accepted[name]))
		}
	}
	for name, values := range accepted {
		timesGiven := 0
		for _, times := range values {
			timesGiven += times
		}
		if _, wasPrinted := printed[name]; !wasPrinted && timesGiven == runs {
			t.Errorf("%s: this code gives %s as %q and the reference picker prints no such field", what, name, acceptedValues(values))
		}
	}
	return len(printed)
}

// acceptedValues lists a field's accepted values in a stable order, for a failure message.
func acceptedValues(accepted map[string]int) []string {
	values := make([]string, 0, len(accepted))
	for value := range accepted {
		values = append(values, value)
	}
	slices.Sort(values)
	return values
}

// compareRecordedPick compares the pick that was made for real: the seat, and the ledger it left.
func compareRecordedPick(t *testing.T, fixture installed, printed map[string]string, recordedByReference map[string]string, answer reference.Answer) {
	t.Helper()
	what := fixture.scenario.name + ", recorded"
	if printed == nil {
		t.Errorf("%s: the reference picker printed no such pick", what)
		return
	}
	outcome := fixture.pickAt(sidePicks[0], false, answer.NotAfter, answer.NotAfter)
	recordedHere := ledger.Ledger{AccountRoot: fixture.home.AccountRoot()}.Read()
	if outcome.Profile != printed["profile"] {
		t.Errorf("%s: the reference picker chose %q and this code %q", what, printed["profile"], outcome.Profile)
		return
	}
	if len(recordedHere) != len(recordedByReference) {
		t.Errorf("%s: the reference picker left the ledger as %v and this code as %v", what, recordedByReference, recordedHere)
		return
	}
	for profile, stampHere := range recordedHere {
		stampByReference := recordedByReference[profile]
		if profile != outcome.Profile || outcome.ExitCode != ExitPicked {
			if stampHere != stampByReference {
				t.Errorf("%s: %s is stamped %q by the reference picker and %q here", what, profile, stampByReference, stampHere)
			}
			continue
		}
		// The seat just picked is stamped with the moment of the pick, which is the clock's in the
		// reference picker and the given one here.
		stamp := ledger.StampOf(recordedByReference, profile)
		if stamp < answer.NotBefore || stamp > answer.NotAfter || stampHere != strconv.FormatInt(answer.NotAfter, 10) {
			t.Errorf("%s: %s is stamped %q by the reference picker and %q here, want the moment of each pick (%d to %d)",
				what, profile, stampByReference, stampHere, answer.NotBefore, answer.NotAfter)
		}
	}
}
