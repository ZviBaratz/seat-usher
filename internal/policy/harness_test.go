package policy

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ZviBaratz/seat-usher/internal/clauthstore"
	"github.com/ZviBaratz/seat-usher/internal/judge"
	"github.com/ZviBaratz/seat-usher/internal/locktest"
	"github.com/ZviBaratz/seat-usher/internal/ordering"
	"github.com/ZviBaratz/seat-usher/internal/reference"
	"github.com/ZviBaratz/seat-usher/internal/tenants"
	"github.com/ZviBaratz/seat-usher/internal/tuning"
)

// The fixture zone, UTC+3 under a name no tzdata holds, as the picker's own table uses.
const (
	fixtureZoneName          = "XXX"
	fixtureZoneOffsetSeconds = 3 * 60 * 60
)

// fixtureZone is the zone every reset is printed in.
var fixtureZone = time.FixedZone(fixtureZoneName, fixtureZoneOffsetSeconds)

// reportProgram is the caller's name in the reports under test, as the table's own rows set it.
const reportProgram = "claude-pick"

// anyField in a wanted summary matches whatever the pick answered there.
const anyField = "*"

// Callers, as a row names them.
const (
	interactive = false
	headless    = true
)

// Modes of the files and directories a test writes by hand.
const (
	fixtureFileMode      = 0o644
	fixtureDirectoryMode = 0o755
)

// TestMain lets this test binary stand in for a second process that holds the ledger lock.
func TestMain(m *testing.M) {
	locktest.HoldIfAsked()
	os.Exit(m.Run())
}

// scene is one fixture and everything a pick reads besides it.
type scene struct {
	home      *reference.Home
	now       int64
	table     tenants.Table
	variables map[string]string
	// isAlive stands in for signalling a holder's process. Nil signals for real.
	isAlive func(pidText string) bool
}

// profileListWithNoQuarantine is clauth's profile list as it stands when nothing is quarantined:
// clauth leaves the auth_broken key out entirely.
const profileListWithNoQuarantine = "profiles = [\n]\n"

// nowEpoch is the present moment in epoch seconds.
func nowEpoch() int64 { return time.Now().Unix() }

// unreadMachine is a directory under the fixture HOME that holds no machine readings.
const unreadMachine = "machine-with-no-readings"

// newScene makes an empty fixture at the present moment. It holds a profile list, as every real
// machine does: without one the pick warns that it could not ask about quarantines. The machine's
// load is read from a directory that holds none, so that a busy test machine adds no warning.
func newScene(t *testing.T) *scene {
	t.Helper()
	home := reference.NewHome(t)
	home.WriteProfileList(t, profileListWithNoQuarantine)
	variables := map[string]string{tuning.ProcRootVariable: filepath.Join(home.Dir, unreadMachine)}
	return &scene{home: home, now: nowEpoch(), variables: variables}
}

// seat registers one seat with a usage cache. Pass reference.NoUsageCache for an unmeasured one.
func (s *scene) seat(t *testing.T, profile, usageCache string) *scene {
	t.Helper()
	s.home.AddProfile(t, profile, usageCache)
	return s
}

// lookup reads the scene's environment knobs.
func (s *scene) lookup(name string) (string, bool) {
	value, isSet := s.variables[name]
	return value, isSet
}

// with returns the scene with one more environment knob set.
func (s *scene) with(name, value string) *scene {
	copied := *s
	copied.variables = map[string]string{name: value}
	for existingName, existingValue := range s.variables {
		if existingName != name {
			copied.variables[existingName] = existingValue
		}
	}
	return &copied
}

// environment is what a pick in this scene reads.
func (s *scene) environment() Environment {
	return Environment{
		Store:       clauthstore.Store{Root: s.home.ClauthRoot()},
		AccountRoot: s.home.AccountRoot(),
		ProcRoot:    tuning.ProcRoot(s.lookup),
		Table:       s.table,
		Lookup:      s.lookup,
		Now:         s.now,
		Zone:        fixtureZone,
		IsAlive:     s.isAlive,
		Program:     reportProgram,
	}
}

// pick runs one pick with no tenant and no model, as the table's plainest rows do.
func (s *scene) pick(isStrict bool) Outcome {
	return Pick(Request{IsStrict: isStrict}, s.environment())
}

// pickFor runs one pick for a tenant and a model. Either may be empty.
func (s *scene) pickFor(tenant, model string, isStrict bool) Outcome {
	return Pick(Request{Tenant: tenants.Resolution{Tenant: tenant}, Model: model, IsStrict: isStrict}, s.environment())
}

// memberOf is one fixture seat as a pick's pass would see it, for the rules that take a seat.
func (s *scene) memberOf(profile, model string) *Member {
	store := clauthstore.Store{Root: s.home.ClauthRoot()}
	facts := judge.Assess(profile, model, store.Login(profile, store.ReadQuarantine()), store.ReadUsage(profile), s.now)
	return &Member{Profile: profile, Facts: facts, ModelWindow: ordering.JudgeModelWindow(facts, s.ranker())}
}

// ranker is the ranker's knobs in this scene.
func (s *scene) ranker() tuning.Ranker { return tuning.RankerFrom(s.lookup) }

// ledgerPath is the scene's pick ledger.
func (s *scene) ledgerPath() string { return filepath.Join(s.home.AccountRoot(), ".pick-ledger") }

// summaryOf prints an outcome the way the table's rows read one: `exit:profile:state:class`.
func summaryOf(outcome Outcome) string {
	return fmt.Sprintf("%d:%s:%s:%s", outcome.ExitCode, outcome.Profile, outcome.State, outcome.Class)
}

// wantSummary fails the test unless the outcome's summary matches. A field written as `*` is not
// compared, the way a row that cuts fields out of the summary does not compare the rest.
func wantSummary(t *testing.T, what string, outcome Outcome, want string) {
	t.Helper()
	got := summaryOf(outcome)
	gotFields, wantFields := strings.Split(got, ":"), strings.Split(want, ":")
	if len(gotFields) != len(wantFields) {
		t.Fatalf("%s: the wanted summary %q does not have the %d fields of %q", what, want, len(gotFields), got)
	}
	for index, wantField := range wantFields {
		if wantField != anyField && wantField != gotFields[index] {
			t.Errorf("%s: the pick answered %q, want %q (reason: %s)", what, got, want, outcome.Reason)
			return
		}
	}
}

// countContaining is how many of the lines contain the text.
func countContaining(lines []string, text string) int {
	count := 0
	for _, line := range lines {
		if strings.Contains(line, text) {
			count++
		}
	}
	return count
}

// wantLines fails the test unless the lines are exactly the ones wanted.
func wantLines(t *testing.T, what string, got, want []string) {
	t.Helper()
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("%s:\n got:\n%s\nwant:\n%s", what, strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// fiveHourAt is a cache holding only a 5h window at a utilization, with no reset.
func fiveHourAt(utilization string) string {
	return fmt.Sprintf(`{"five_hour":{"utilization":%s}}`, utilization)
}

// fiveHourAndWeek is a cache holding a 5h window and a week, neither with a reset.
func fiveHourAndWeek(fiveHourUtilization, weekUtilization string) string {
	return fmt.Sprintf(`{"five_hour":{"utilization":%s},"seven_day":{"utilization":%s}}`, fiveHourUtilization, weekUtilization)
}

// freshFiveHourAndWeek is a cache whose 5h window is untouched and whose week is as given.
func freshFiveHourAndWeek(now int64, weekUtilization string, weekResetsInSeconds int64) string {
	return fmt.Sprintf(`{%s,"seven_day":%s}`, reference.FreshFiveHour, reference.Window(now, weekUtilization, weekResetsInSeconds))
}

// teamSeat is a Team seat with the table's healthy week, a 5h utilization, per-model windows and a
// spend block.
func teamSeat(now int64, fiveHourUtilization, weeklyScoped, spend string) string {
	return reference.TeamSeat{FiveHourUtilization: fiveHourUtilization, WeeklyScoped: weeklyScoped, Spend: spend}.Cache(now)
}

// resetTextForTest is the time of day a wait of `seconds` from this environment's moment ends at, in
// the fixture zone. It is written out here, apart from the code under test, so that a test compares
// against a second derivation and not against the formatter it is checking.
func (e Environment) resetTextForTest(seconds int64) string {
	instant := time.Unix(e.Now+seconds, 0).In(fixtureZone)
	return fmt.Sprintf("%s %02d %s %02d:%02d %s",
		instant.Weekday().String()[:3], instant.Day(), instant.Month().String()[:3],
		instant.Hour(), instant.Minute(), fixtureZoneName)
}
