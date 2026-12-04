package admitting

import (
	"fmt"

	"github.com/ZviBaratz/seat-usher/internal/clauthstore"
	"github.com/ZviBaratz/seat-usher/internal/judge"
	"github.com/ZviBaratz/seat-usher/internal/reading"
	"github.com/ZviBaratz/seat-usher/internal/tuning"
)

// GoverningWindow is the weekly window a decision rests on: the worst of the windows that govern the
// lane and are spent or unreadable.
type GoverningWindow struct {
	// Label is the window's name as clauth wrote it, such as "7d fable". It is empty for the
	// aggregate week.
	Label string
	// IsAggregate is true for the seat's aggregate week, which governs every lane.
	IsAggregate bool
	// Utilization is unreadable when the window's own figure is not a number.
	Utilization reading.Integer
	// ResetsAtEpoch is the window's reset, when it names one that can be read.
	ResetsAtEpoch reading.Integer
	// State is the gate's reading of the window. It differs from the judge's on one point: the gate
	// believes a lapse only when the reading carries clauth's own fetch stamp.
	State judge.ModelWindowState
}

// aggregateName is what a sentence calls the aggregate week.
const aggregateName = "aggregate weekly"

// name is what a sentence calls the window.
func (w GoverningWindow) name() string {
	if w.IsAggregate {
		return aggregateName
	}
	return w.Label
}

// weeklyWindow is one weekly window that governs the lane, as the gate lists it.
type weeklyWindow struct {
	label       string
	isAggregate bool
	judge.Window
}

// weeklyCandidate is the gate's verdict on one governing window that is spent or unreadable.
type weeklyCandidate struct {
	window  GoverningWindow
	verdict Verdict
	// why completes a refusal's sentence. It is empty for an admission.
	why string
	// billsCredits is true when the lane is admitted past this window on spend headroom.
	billsCredits bool
}

// Ranks of a candidate, worst last. A refusal on a live window is the one that says why the lane is
// blocked, so it outranks a refusal that only says "cannot tell".
const (
	rankAllowed = iota + 1
	rankRefused
	rankRefusedOnLiveWindow
)

// rank orders candidates by how bad they are for the lane.
func (c weeklyCandidate) rank() int {
	switch {
	case c.verdict == Refuse && c.window.State == judge.ModelWindowLive:
		return rankRefusedOnLiveWindow
	case c.verdict == Refuse:
		return rankRefused
	default:
		return rankAllowed
	}
}

// comparedUtilization is the utilization two candidates of one rank are compared on. An unreadable
// one counts as zero: it is never compared raw, and never reported as a number.
func (c weeklyCandidate) comparedUtilization() int64 {
	if !c.window.Utilization.IsCount() {
		return 0
	}
	return c.window.Utilization.Value
}

// isWorseThan reports whether c should replace held as the window the decision rests on. Equal
// candidates keep the one held, so the first listed wins a tie.
//
// Highest utilization alone would let a lapsed window at 100, which allows, mask a live one at 100
// with no headroom, which refuses; and an undated one listed first would report a walled seat as
// unmeasured.
func (c weeklyCandidate) isWorseThan(held weeklyCandidate) bool {
	if c.rank() != held.rank() {
		return c.rank() > held.rank()
	}
	return c.comparedUtilization() > held.comparedUtilization()
}

// decideOnWeeklyWindows finishes a decision that every 5h test has passed: it asks the same question
// of the weekly windows that govern the lane.
//
// A window at or past the spent line is a wall only when the seat cannot bill past it. A spent
// window bills while spend headroom lasts and blocks once it is gone, so no headroom is a wall, and
// so is a seat with no spend limit configured, which has nothing to bill with. Both were measured.
// A spend state that cannot be read refuses as unmeasured.
func decideOnWeeklyWindows(decision Decision, facts judge.Facts, weekSpentPercent tuning.Whole) Decision {
	if !weekSpentPercent.IsWhole {
		return decision.refused(StateMisconfigured, fmt.Sprintf(
			"%s must be a non-negative integer (percent of the weekly window), got '%s'%s",
			tuning.WeekSpentVariable, weekSpentPercent.Text, misconfiguredEnding))
	}

	windows := governingWindows(facts)
	if len(windows) > 0 {
		decision.Billing = BillingNothing
	}
	var worst *weeklyCandidate
	for _, window := range windows {
		candidate, isCandidate := judgeWeeklyWindow(window, facts, weekSpentPercent.Value)
		if !isCandidate {
			continue
		}
		if candidate.billsCredits {
			decision.Billing = BillingCredits
		}
		if worst == nil || candidate.isWorseThan(*worst) {
			worst = &candidate
		}
	}

	if worst != nil {
		decision.Window = &worst.window
	}
	if worst != nil && worst.verdict == Refuse {
		return decision.refused(stateOfWeeklyRefusal(*worst, facts.Spend),
			weeklyRefusalReason(*worst, facts.Profile, weekSpentPercent.Text))
	}
	// A plan with no 5h limit has only its weekly windows to go on. With none governing the lane
	// nothing measured it, and admitting it would read "unknown" as room. A lapsed aggregate does
	// govern: the week rolled over after the reading, which is room.
	if facts.NoFiveHourLimit && len(windows) == 0 && !hasLapsedAggregateWeek(facts) {
		return decision.refused(StateUnmeasured, fmt.Sprintf(
			"%s has no 5h limit and no weekly window governing the lane (the aggregate week is absent or unreadable, and no window governs %s); refusing rather than guessing",
			facts.Profile, facts.Model))
	}
	decision.Verdict = Allow
	return decision
}

// governingWindows lists the weekly windows that govern the lane: the model's own, in the cache's
// order, and then the aggregate week.
//
// The aggregate goes last, so that on a tie the lane's own window is the one reported. It is listed
// only when its figure was read. A lapsed week reaches here unread, like an absent one, so it is not
// a candidate: a lapse allows anyway, and refusing on the absent half would invent a refusal.
func governingWindows(facts judge.Facts) []weeklyWindow {
	windows := make([]weeklyWindow, 0, len(facts.ModelWindows)+1)
	for _, modelWindow := range facts.ModelWindows {
		windows = append(windows, weeklyWindow{label: modelWindow.Label, Window: modelWindow.Window})
	}
	if facts.Week.Utilization.IsCount() {
		windows = append(windows, weeklyWindow{isAggregate: true, Window: facts.Week})
	}
	return windows
}

// hasLapsedAggregateWeek reports whether the aggregate week's reset is in the past.
func hasLapsedAggregateWeek(facts judge.Facts) bool {
	resetsIn := facts.Week.ResetsInSeconds
	return resetsIn.IsMeasured() && resetsIn.Value < 0
}

// judgeWeeklyWindow is the gate's verdict on one governing window, and false when the window is no
// candidate at all: read, and below the spent line.
func judgeWeeklyWindow(window weeklyWindow, facts judge.Facts, weekSpentPercent int64) (weeklyCandidate, bool) {
	candidate := weeklyCandidate{window: GoverningWindow{
		Label:         window.label,
		IsAggregate:   window.isAggregate,
		Utilization:   window.Utilization,
		ResetsAtEpoch: window.ResetsAtEpoch,
	}}
	// Every window here governs the lane, so a utilization that is not a number is an unmeasured
	// window, never an absent one: skipping it would read "cannot tell" as "not spent".
	if !window.Utilization.IsCount() {
		candidate.window.Utilization = reading.Integer{Quality: reading.Unreadable}
		candidate.window.State = judge.ModelWindowUnreadable
		candidate.verdict = Refuse
		candidate.why = "its utilization cannot be read"
		return candidate, true
	}
	if window.Utilization.Value < weekSpentPercent {
		return candidate, false
	}

	candidate.window.State = weeklyWindowState(window, facts)
	switch candidate.window.State {
	case judge.ModelWindowLapsed:
		candidate.verdict = Allow
	case judge.ModelWindowUndated:
		candidate.verdict = Refuse
		candidate.why = "its reset cannot be dated (no readable reset, or a past one with no fetched_at to prove the reading postdates it)"
	default:
		candidate.verdict, candidate.why = verdictOnLiveSpentWindow(window.isAggregate, facts.Spend, facts.SpendText)
		candidate.billsCredits = candidate.verdict == Allow
	}
	return candidate, true
}

// weeklyWindowState dates a spent window.
//
// A lapse needs a real clock. With only the file's modification time, a rewrite that touched the
// plan alone keeps a cache "fresh" while the window lapsed and refilled, so a past reset counts as a
// lapse only on a reading that carries clauth's own fetch stamp.
func weeklyWindowState(window weeklyWindow, facts judge.Facts) judge.ModelWindowState {
	switch {
	case !window.ResetsInSeconds.IsMeasured():
		return judge.ModelWindowUndated
	case window.ResetsInSeconds.Value >= 0:
		return judge.ModelWindowLive
	case facts.FetchedAtMillis.IsCount():
		return judge.ModelWindowLapsed
	default:
		return judge.ModelWindowUndated
	}
}

// verdictOnLiveSpentWindow is the verdict on a window that is spent and still running, which rests
// on the seat's spend, with the words that complete a refusal's sentence.
func verdictOnLiveSpentWindow(isAggregate bool, spend clauthstore.SpendState, spendText string) (Verdict, string) {
	switch spend {
	case clauthstore.SpendHeadroom:
		return Allow, ""
	case clauthstore.SpendDisabled:
		amounts := ""
		if spendText != "" {
			amounts = ", " + spendText + " with spend disabled"
		}
		measurement := "a spent per-model window is MEASURED to refuse its model (2026-12-02)"
		if isAggregate {
			measurement = "a spent week is MEASURED to block it outright (2026-09-27)"
		}
		return Refuse, fmt.Sprintf("the seat has no spend limit configured (a Max seat%s) and %s", amounts, measurement)
	case clauthstore.SpendNone:
		return Refuse, "the seat has no spend headroom left" + parenthesized(spendText)
	default:
		return Refuse, "the seat's spend headroom cannot be read" + parenthesized(spendText)
	}
}

// parenthesized is text in parentheses after a space, or nothing for no text.
func parenthesized(text string) string {
	if text == "" {
		return ""
	}
	return " (" + text + ")"
}

// stateOfWeeklyRefusal is the state a weekly refusal is reported under. Only a live spent window on
// a seat with nothing to bill past it is a measured wall; every other refusal could not measure.
func stateOfWeeklyRefusal(worst weeklyCandidate, spend clauthstore.SpendState) string {
	hasNothingToBillWith := spend == clauthstore.SpendNone || spend == clauthstore.SpendDisabled
	if worst.window.State == judge.ModelWindowLive && hasNothingToBillWith {
		return StateSpendWall
	}
	return StateUnmeasured
}

// weeklyRefusalReason is the sentence for a refusal on a weekly window.
func weeklyRefusalReason(worst weeklyCandidate, profile, weekSpentText string) string {
	window := worst.window
	windowName := window.name()
	resetsAt := instantText(window.ResetsAtEpoch)
	if window.State == judge.ModelWindowUnreadable {
		return fmt.Sprintf("%s's %s window governs the lane and %s (resets %s); refusing rather than assuming it is below %s=%s%%",
			profile, windowName, worst.why, resetsAt, tuning.WeekSpentVariable, weekSpentText)
	}
	usedPercent := window.Utilization.Text()
	return fmt.Sprintf("%s's %s window is %s%% used (resets %s), at or past %s=%s%%, and %s",
		profile, windowName, usedPercent, resetsAt, tuning.WeekSpentVariable, weekSpentText, worst.why)
}
