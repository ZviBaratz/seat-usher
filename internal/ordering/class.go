// Package ordering is the ranker's posture: it decides which class a seat is in and how seats rank.
//
// It is tolerant on purpose. It believes an older reading than the gate does, and it never turns
// missing data into a refusal: a seat it cannot measure ranks after every measured one and is still
// there to be picked. The only seats it refuses are behind a wall that was measured.
package ordering

import (
	"fmt"

	"github.com/ZviBaratz/seat-usher/internal/clauthstore"
	"github.com/ZviBaratz/seat-usher/internal/judge"
	"github.com/ZviBaratz/seat-usher/internal/reading"
	"github.com/ZviBaratz/seat-usher/internal/tuning"
)

// Class is the ranker's verdict on one seat.
type Class int

const (
	// ClassEligible seats are scored and picked from first.
	ClassEligible Class = iota
	// ClassUnknown seats have no reading, one too old to believe, or (on a plan with no 5h limit)
	// no weekly window that governs the session. They rank after every measured seat.
	ClassUnknown
	// ClassExhausted seats are behind a real, self-clearing wall: a spent 5h window, a spent week
	// with no spend headroom, or the session model's own spent window with no spend headroom.
	ClassExhausted
	// ClassExcluded seats are never chosen: no credential, disabled, or quarantined by clauth.
	ClassExcluded
)

// String is the picker's own word for the class.
func (c Class) String() string {
	switch c {
	case ClassUnknown:
		return "unknown"
	case ClassExhausted:
		return "exhausted"
	case ClassExcluded:
		return "excluded"
	default:
		return "eligible"
	}
}

// Verdict is a seat's class and the reason for it.
type Verdict struct {
	Class Class
	// Why is empty for an eligible seat.
	Why string
}

// String prints the verdict as the picker prints it: `eligible`, or `<class>:<why>`.
func (v Verdict) String() string {
	if v.Class == ClassEligible {
		return v.Class.String()
	}
	return v.Class.String() + ":" + v.Why
}

// Classify decides which class a seat is in, and why.
//
// The tests run in the picker's order, and the order is part of the behaviour: a seat behind both
// the weekly wall and its model's wall reports the week, because the longer, seat-wide wall is the
// one that settles whether anything can run.
func Classify(facts judge.Facts, knobs tuning.Ranker) Verdict {
	switch facts.Login {
	case clauthstore.LoginNoCredential:
		return Verdict{ClassExcluded, "no credential"}
	case clauthstore.LoginDisabled:
		return Verdict{ClassExcluded, "disabled"}
	case clauthstore.LoginAuthBroken:
		return Verdict{ClassExcluded, "auth broken — clauth login " + facts.Profile}
	}

	// A plan with no 5h limit is not a missing reading: it has no 5h window to test, so it goes on
	// to the age check and the weekly walls like any other seat.
	if !facts.FiveHour.Utilization.IsMeasured() && !facts.NoFiveHourLimit {
		return Verdict{ClassUnknown, "no usage reading"}
	}
	// Stale is unknown.
	if facts.AgeSeconds.IsMeasured() && facts.AgeSeconds.Value > knobs.CacheMaxAgeSeconds {
		return Verdict{ClassUnknown, fmt.Sprintf("usage reading is %ds old", facts.AgeSeconds.Value)}
	}
	if facts.FiveHour.Utilization.IsCount() && facts.FiveHour.Utilization.Value >= knobs.FiveHourExhaustedPercent {
		return Verdict{ClassExhausted, fmt.Sprintf("5h window %d%% used", facts.FiveHour.Utilization.Value)}
	}
	week := facts.Week.Utilization
	// The figure is printed as it was read, as the picker prints it: a week of `-0.0` is `-0`.
	weekText := week.Text()
	if week.IsMeasured() && week.Value >= knobs.WeekExhaustedPercent {
		return Verdict{ClassExhausted, fmt.Sprintf("weekly window %s%% used", weekText)}
	}
	// The spend wall. A spent week is not a wall while spend headroom lasts: the seat bills and
	// keeps working. Once headroom is gone it blocks, and a seat with no spend limit configured (a
	// Max seat) has nothing to bill past the window with.
	if IsBehindWeekWall(facts, knobs) {
		noSpend := noSpendPhrase(facts.Spend)
		return Verdict{ClassExhausted, fmt.Sprintf("weekly window %s%% used and %s", weekText, noSpend)}
	}

	// The session model's own window, when the caller names a model. Only a wall excludes;
	// an unmeasured window ranks the seat last and never refuses it; a billing one stays eligible
	// here and is demoted by the policy, beside the aggregate.
	modelVerdict := JudgeModelWindow(facts, knobs)
	switch modelVerdict.Kind {
	case ModelWindowWall:
		modelUtilizationText := utilizationText(modelVerdict.Utilization)
		noSpend := noSpendPhrase(facts.Spend)
		return Verdict{ClassExhausted, fmt.Sprintf("%s window %s%% used and %s",
			modelVerdict.Label, modelUtilizationText, noSpend)}
	case ModelWindowUnmeasured:
		return Verdict{ClassUnknown, modelVerdict.Why}
	}

	// A plan with no 5h limit is measured by its weekly windows alone, so it needs one that governs
	// this session: the aggregate week, read or lapsed, or a window of the model named. With
	// neither it has measured nothing for this session, and ranking it as the seat with the most
	// room would be picking on no data.
	noModelWindowGoverns := modelVerdict.Kind == ModelWindowNotAsked || modelVerdict.Kind == ModelWindowNone
	if facts.NoFiveHourLimit && !facts.HasGoverningAggregateWeek() && noModelWindowGoverns {
		missingWindow := "no readable aggregate weekly window"
		if facts.Model != "" {
			missingWindow = "no weekly window governs " + facts.Model
		}
		return Verdict{ClassUnknown, "no 5h limit and " + missingWindow}
	}
	return Verdict{Class: ClassEligible}
}

// IsBehindWeekWall reports whether the aggregate week is spent with nothing to bill past it.
//
// Three readers need this and must not drift: the class refuses on it, the report quotes the week's
// reset because of it, and the policy records which wall each exhausted seat is behind. Spend
// `unknown` never counts: missing data is not a wall. A lapsed week never reaches the comparison.
func IsBehindWeekWall(facts judge.Facts, knobs tuning.Ranker) bool {
	week := facts.Week.Utilization
	if !week.IsMeasured() || !canBillPastNothing(facts.Spend) {
		return false
	}
	return week.Value >= knobs.WeekSpentPercent
}

// canBillPastNothing reports whether a seat has no way to pay for usage past a spent window: its
// spend is at its limit, or it has no spend limit configured at all.
func canBillPastNothing(spend clauthstore.SpendState) bool {
	return spend == clauthstore.SpendNone || spend == clauthstore.SpendDisabled
}

// noSpendPhrase says why a spent window cannot be billed past, in the picker's words.
func noSpendPhrase(spend clauthstore.SpendState) string {
	if spend == clauthstore.SpendDisabled {
		return "no spend limit configured"
	}
	return "no spend headroom"
}

// utilizationText prints a utilization for a message.
func utilizationText(utilization reading.Integer) string { return utilization.Text() }
