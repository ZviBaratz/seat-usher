// Package admitting is the gate's posture: it decides whether a headless lane may start on a seat.
//
// It is strict on purpose. A lane runs unwatched, so a seat the gate cannot measure is a seat it
// refuses: a reading older than ten minutes, a 5h window that has rolled or cannot be dated, a spent
// weekly window on a seat whose spend it cannot read, a setting that is not a number. The ranker
// (package ordering) reads the same facts and is tolerant, because it only orders seats and must
// never turn missing data into a refusal. The places where the two differ on purpose are a table in
// this package's tests.
package admitting

import (
	"fmt"

	"github.com/ZviBaratz/seat-usher/internal/judge"
	"github.com/ZviBaratz/seat-usher/internal/reading"
	"github.com/ZviBaratz/seat-usher/internal/tuning"
)

// Verdict is the gate's answer.
type Verdict int

const (
	// Refuse is the zero value, so that a decision nobody finished is never an admission.
	Refuse Verdict = iota
	// Allow admits the lane.
	Allow
)

// String is the picker's own word for the verdict, as its JSON spells it.
func (v Verdict) String() string {
	if v == Allow {
		return "allow"
	}
	return "refuse"
}

// States a refusal is reported under. A caller switches on them.
const (
	// StateProjected means the seat's 5h window would pass the cap before the lane ends.
	StateProjected = "gate-projected"
	// StateUnmeasured means something the decision needs could not be measured.
	StateUnmeasured = "gate-unmeasured"
	// StateSpendWall means a live weekly window that governs the lane is spent, and the seat has
	// nothing to bill past it with. It is a measured wall, and is kept apart from "could not measure".
	StateSpendWall = "gate-spend-wall"
	// StateMisconfigured means a setting is not the number it has to be.
	StateMisconfigured = "gate-misconfigured"
)

// Billing says what an admitted lane bills.
type Billing int

const (
	// BillingNotMeasured is the answer on every refusal, and on an admission where no weekly figure
	// that governs the lane was read. "Bills nothing" is a claim about a measured figure.
	BillingNotMeasured Billing = iota
	// BillingNothing means a weekly figure that governs the lane was read, and none is spent.
	BillingNothing
	// BillingCredits means the lane runs past a spent weekly window on spend headroom.
	BillingCredits
)

// Settings are the gate's settings as its report gives them: each as it was written, and empty for
// the one that failed its check, so that nothing reports a number that was never one.
type Settings struct {
	RateText        string
	MaxPercentText  string
	CacheMaxAgeText string
}

// Decision is the gate's answer and what it rests on.
type Decision struct {
	Verdict Verdict
	// State and Reason are empty for an admission.
	State  string
	Reason string

	Settings Settings
	// Projected is the seat's 5h utilization at the lane's end. It is absent when nothing was
	// projected: on a refusal before the projection, and on a plan with no 5h limit.
	Projected reading.Integer
	Billing   Billing
	// Window is the weekly window the answer rests on, or nil when none that governs the lane is
	// spent or unreadable.
	Window *GoverningWindow
}

// minutesPerHour converts a lane's length to the hours a rate is quoted in.
const minutesPerHour = 60

// misconfiguredEnding closes every refusal over a setting.
const misconfiguredEnding = "; refusing rather than guessing a threshold"

// Decide says whether a headless lane may start on a seat.
//
// facts are the facts about the seat, stated for the lane's model. estimatedMinutes is how long the
// lane is expected to run; the caller has already refused a length that is not a positive whole
// number. knobs are the gate's settings for the lane's model and effort.
//
// The tests run in the picker's order, and the order is part of the behaviour. A setting that cannot
// be used refuses before anything is measured. Every 5h test comes before the weekly windows, so
// that a 5h refusal keeps its own state on a seat whose week is spent as well.
func Decide(facts judge.Facts, estimatedMinutes tuning.Whole, knobs tuning.Gate) Decision {
	decision := Decision{
		Verdict: Refuse,
		Settings: Settings{
			RateText:        knobs.Rate.Text,
			MaxPercentText:  knobs.MaxPercent.Text,
			CacheMaxAgeText: knobs.CacheMaxAgeSeconds.Text,
		},
	}
	if fault := firstSettingFault(knobs, &decision.Settings); fault != "" {
		return decision.refused(StateMisconfigured, fault+misconfiguredEnding)
	}
	if reason := fiveHourRefusal(facts, knobs.CacheMaxAgeSeconds); reason != "" {
		return decision.refused(StateUnmeasured, reason)
	}
	// A plan with no 5h limit has no 5h window to project: its reading's age has passed above, and
	// its weekly windows decide below.
	if !facts.NoFiveHourLimit {
		fiveHourPercent := facts.FiveHour.Utilization
		projectedPercent := fiveHourPercent.Value + knobs.Rate.Value*estimatedMinutes.Value/minutesPerHour
		decision.Projected = reading.MeasuredInteger(projectedPercent)
		if projectedPercent > knobs.MaxPercent.Value {
			return decision.refused(StateProjected, fmt.Sprintf(
				"%s projects to %d%% of its 5h window (%s%% now + %s pts/h × %s min) > %s%%",
				facts.Profile, projectedPercent, fiveHourPercent.Text(), knobs.Rate.Text, estimatedMinutes.Text, knobs.MaxPercent.Text))
		}
	}
	return decideOnWeeklyWindows(decision, facts, knobs.WeekSpentPercent)
}

// refused is the decision as a refusal under one state. A refused lane bills nothing and was not
// asked to, so its billing is unmeasured, never "nothing".
func (d Decision) refused(state, reason string) Decision {
	d.Verdict = Refuse
	d.State = state
	d.Reason = reason
	d.Billing = BillingNotMeasured
	return d
}

// firstSettingFault checks the three settings the 5h tests use, in the picker's order, and returns
// what is wrong with the first that cannot be used. That one is blanked in settings; the others are
// reported as written, checked or not.
//
// Each is checked before any arithmetic and none falls back to its default. Falling back would hide
// an operator's typo behind the right answer, which is how the typo becomes permanent.
func firstSettingFault(knobs tuning.Gate, settings *Settings) string {
	switch {
	case !knobs.MaxPercent.IsWhole || knobs.MaxPercent.Value == 0:
		settings.MaxPercentText = ""
		return fmt.Sprintf("%s must be a positive integer (points of the 5h window), got '%s'",
			tuning.GateMaxVariable, knobs.MaxPercent.Text)
	case !knobs.CacheMaxAgeSeconds.IsWhole:
		settings.CacheMaxAgeText = ""
		return fmt.Sprintf("%s must be a non-negative integer (seconds), got '%s'",
			tuning.CacheMaxAgeVariable, knobs.CacheMaxAgeSeconds.Text)
	case !knobs.Rate.IsWhole || knobs.Rate.Value == 0:
		settings.RateText = ""
		return fmt.Sprintf("%s must be a positive integer (points of the 5h window per lane-hour), got '%s'",
			knobs.RateSource, knobs.Rate.Text)
	}
	return ""
}
