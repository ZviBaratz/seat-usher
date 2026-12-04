package admitting

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/ZviBaratz/seat-usher/internal/clauthstore"
	"github.com/ZviBaratz/seat-usher/internal/judge"
	"github.com/ZviBaratz/seat-usher/internal/reference"
	"github.com/ZviBaratz/seat-usher/internal/tuning"
)

// The lane every row asks about unless it says otherwise, as the picker's own table asks: a Fable
// lane at high effort for thirty minutes. At the default rate that is 57 points of the 5h window.
const (
	laneModel   = "claude-fable-5-1"
	laneEffort  = "high"
	laneMinutes = "30"
)

// Instants the picker's table uses for a 5h reset: one far ahead, one long past.
const (
	farFutureInstant = "2099-01-01T00:00:00Z"
	farPastInstant   = "2000-01-01T00:00:00Z"
	// noResetKey leaves the reset out of a fixture altogether, which is how clauth writes a window
	// that has not started.
	noResetKey = "-"
)

// gateScene is one fixture clauth directory, read at one fixed moment.
type gateScene struct {
	home      *reference.Home
	now       int64
	variables map[string]string
	rates     map[string]string
}

// nowEpoch is the present moment in epoch seconds.
func nowEpoch() int64 { return time.Now().Unix() }

// newGateScene makes an empty fixture at the present moment.
func newGateScene(t *testing.T) *gateScene {
	t.Helper()
	return &gateScene{home: reference.NewHome(t), now: nowEpoch()}
}

// seat registers a seat whose usage cache was written at the scene's own moment.
func (s *gateScene) seat(t *testing.T, profile, usageCache string) *gateScene {
	t.Helper()
	return s.agedSeat(t, profile, usageCache, 0)
}

// agedSeat registers a seat whose usage cache was written ageSeconds before the scene's moment.
//
// The file's time is always set, never left to the clock: a cache written one second after the
// scene's moment has a negative age, and the gate refuses a reading whose age is not a plain number.
func (s *gateScene) agedSeat(t *testing.T, profile, usageCache string, ageSeconds int64) *gateScene {
	t.Helper()
	s.home.AddProfile(t, profile, usageCache)
	if usageCache != reference.NoUsageCache {
		s.home.SetCacheAge(t, profile, s.now, ageSeconds)
	}
	return s
}

// with returns the scene with one more environment variable set.
func (s *gateScene) with(name, value string) *gateScene {
	copied := *s
	copied.variables = map[string]string{name: value}
	for existingName, existingValue := range s.variables {
		if existingName != name {
			copied.variables[existingName] = existingValue
		}
	}
	return &copied
}

// withRate returns the scene with one more entry in the pool table's rate table.
func (s *gateScene) withRate(key, rate string) *gateScene {
	copied := *s
	copied.rates = map[string]string{key: rate}
	for existingKey, existingRate := range s.rates {
		if existingKey != key {
			copied.rates[existingKey] = existingRate
		}
	}
	return &copied
}

// lookup reads the scene's environment variables.
func (s *gateScene) lookup(name string) (string, bool) {
	value, isSet := s.variables[name]
	return value, isSet
}

// facts states the facts about one seat for a model, at the scene's moment.
func (s *gateScene) facts(profile, model string) judge.Facts {
	store := clauthstore.Store{Root: s.home.ClauthRoot()}
	return judge.Assess(profile, model, store.Login(profile, store.ReadQuarantine()), store.ReadUsage(profile), s.now)
}

// decide is the gate's decision on one seat for the usual lane of one model.
func (s *gateScene) decide(profile, model string) Decision {
	return s.decideLane(profile, model, laneEffort, laneMinutes)
}

// decideLane is the gate's decision on one seat for a lane.
func (s *gateScene) decideLane(profile, model, effort, minutes string) Decision {
	return Decide(s.facts(profile, model), tuning.WholeFrom(minutes), tuning.GateFrom(s.lookup, s.rates, model, effort))
}

// Words a summary uses for what a lane bills and for a figure that is not there.
const (
	summaryNotThere = "-"
	aggregateWindow = "aggregate"
)

// billingWord is a summary's word for what a lane bills.
func billingWord(billing Billing) string {
	switch billing {
	case BillingNothing:
		return "nothing"
	case BillingCredits:
		return "credits"
	default:
		return "unmeasured"
	}
}

// windowSummary prints the window a decision rests on as "name/utilization/state", or "-".
func windowSummary(window *GoverningWindow) string {
	if window == nil {
		return summaryNotThere
	}
	name := window.Label
	if window.IsAggregate {
		name = aggregateWindow
	}
	return fmt.Sprintf("%s/%s/%s", name, window.Utilization.Text(), window.State)
}

// summaryOf prints a decision as "verdict|state|projected|billing|window".
func summaryOf(decision Decision) string {
	projected := summaryNotThere
	if decision.Projected.IsMeasured() {
		projected = decision.Projected.Text()
	}
	return strings.Join([]string{
		decision.Verdict.String(), decision.State, projected, billingWord(decision.Billing), windowSummary(decision.Window),
	}, "|")
}

// plainSeatCache is the picker's own `gate_profile` fixture: a Team seat at one 5h utilization, its
// week healthy at 10%, and no fetch stamp, so that its reading is as old as its file.
// fiveHourPercent is JSON text. resetsAt is the 5h reset as written, or noResetKey for no key.
func plainSeatCache(fiveHourPercent, resetsAt string) string {
	fiveHour := fmt.Sprintf(`{"utilization":%s,"resets_at":%q}`, fiveHourPercent, resetsAt)
	if resetsAt == noResetKey {
		fiveHour = fmt.Sprintf(`{"utilization":%s}`, fiveHourPercent)
	}
	return fmt.Sprintf(`{"five_hour":%s,"seven_day":{"utilization":10,"resets_at":"2099-01-06T00:00:00Z"},"plan":{"tier":"Team"}}`, fiveHour)
}

// labelledWindow is one per-model window object with a reset resetsInSeconds from now. utilization
// is JSON text.
func labelledWindow(now int64, label, utilization string, resetsInSeconds int64) string {
	return fmt.Sprintf(`{"label":%q,"utilization":%s,"resets_at":%q}`, label, utilization, reference.ISOAfter(now, resetsInSeconds))
}

// undatedWindow is one per-model window object with no reset.
func undatedWindow(label, utilization string) string {
	return fmt.Sprintf(`{"label":%q,"utilization":%s}`, label, utilization)
}

// windowList is a weekly_scoped array of window objects.
func windowList(windows ...string) string {
	return "[" + strings.Join(windows, ",") + "]"
}

// gateRow is one row of the picker's table about the gate.
type gateRow struct {
	// name is the row's own name in the picker's table.
	name string
	// cache builds the seat's usage cache, and ageSeconds is how long ago its file was written.
	cache      func(now int64) string
	ageSeconds int64
	// model, effort and minutes describe the lane. Empty is the usual lane.
	model, effort, minutes string
	variables              map[string]string
	rates                  map[string]string
	// want is the decision's summary. wantReason is its whole reason, when the row pins the wording,
	// and reasonHas the words its reason must hold.
	want       string
	wantReason string
	reasonHas  []string
	// wantSettings is what the decision reports about its settings, when the row is about that.
	wantSettings *Settings
}

// fixedCache is a cache that does not depend on the moment.
func fixedCache(usageCache string) func(int64) string {
	return func(int64) string { return usageCache }
}

// orUsual is value, or usual when value is empty.
func orUsual(value, usual string) string {
	if value == "" {
		return usual
	}
	return value
}

// runGateRows checks each row against the gate.
func runGateRows(t *testing.T, rows []gateRow) {
	t.Helper()
	const profile = "a1"
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			scene := newGateScene(t)
			scene.agedSeat(t, profile, row.cache(scene.now), row.ageSeconds)
			scene.variables, scene.rates = row.variables, row.rates
			decision := scene.decideLane(profile, orUsual(row.model, laneModel), orUsual(row.effort, laneEffort), orUsual(row.minutes, laneMinutes))
			if got := summaryOf(decision); got != row.want {
				t.Errorf("decision = %s, want %s (reason: %s)", got, row.want, decision.Reason)
			}
			if row.wantReason != "" && decision.Reason != row.wantReason {
				t.Errorf("reason:\n got %s\nwant %s", decision.Reason, row.wantReason)
			}
			for _, words := range row.reasonHas {
				if !strings.Contains(decision.Reason, words) {
					t.Errorf("the reason does not say %q: %s", words, decision.Reason)
				}
			}
			if decision.Verdict == Allow && (decision.State != "" || decision.Reason != "") {
				t.Errorf("an admission carries state %q and reason %q, want neither", decision.State, decision.Reason)
			}
			if row.wantSettings != nil && decision.Settings != *row.wantSettings {
				t.Errorf("settings reported as %+v, want %+v", decision.Settings, *row.wantSettings)
			}
		})
	}
}

// Numbers written with more digits than a whole number holds here, or than the shell's arithmetic
// holds there.
const (
	// twentyDigits is 10^19. The shell truncates it to 10^18 and warns.
	twentyDigits = "10000000000000000000"
	// thirtyDigits is 10^29. The shell truncates it to a number that overflows to below zero.
	thirtyDigits = "100000000000000000000000000000"
)
