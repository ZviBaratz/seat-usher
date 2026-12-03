package policy

import (
	"github.com/ZviBaratz/seat-usher/internal/judge"
	"github.com/ZviBaratz/seat-usher/internal/ordering"
	"github.com/ZviBaratz/seat-usher/internal/reading"
	"github.com/ZviBaratz/seat-usher/internal/tuning"
)

// WallKind names which wall an exhausted seat is behind.
type WallKind string

const (
	// WallWeek is the aggregate week: spent with nothing to bill past it, or past the armed knob.
	WallWeek WallKind = "week"
	// WallModel is the session model's own weekly window.
	WallModel WallKind = "model"
	// WallFiveHour is the 5h window.
	WallFiveHour WallKind = "5h"
	// WallOther is anything else.
	WallOther WallKind = "other"
)

// wallKindOf names the wall an exhausted seat is behind.
//
// The week comes first: a seat behind both walls is still days from relief, and it is the longer
// wall that settles whether proceeding could possibly work. The model's wall comes after both week
// arms, so a seat behind the aggregate and the model's wall reports the seat-wide one.
func wallKindOf(facts judge.Facts, modelWindow ordering.ModelWindowVerdict, knobs tuning.Ranker) WallKind {
	week := facts.Week.Utilization
	fiveHour := facts.FiveHour.Utilization
	switch {
	case ordering.IsBehindWeekWall(facts, knobs):
		return WallWeek
	case week.IsMeasured() && week.Value >= knobs.WeekExhaustedPercent:
		return WallWeek
	case modelWindow.Kind == ordering.ModelWindowWall:
		return WallModel
	case fiveHour.IsCount() && fiveHour.Value >= knobs.FiveHourExhaustedPercent:
		return WallFiveHour
	default:
		return WallOther
	}
}

// blockResetOf is the number of seconds until a seat stops being blocked, or nothing when that
// cannot be dated.
//
// It is the 5h reset for a 5h wall, the weekly reset for the spend wall, because that is the window
// that has to roll, and the later of the two when both apply. Whether a wall applies and whether its
// reset can be dated are two questions: a seat walled by a week whose reset is absent or unreadable
// has no known wait, and must never quote its 5h window instead. When two walls apply, an
// unreadable half makes the whole undateable, because quoting the readable one would present a lower
// bound as the answer.
//
// A week exhausted only by the armed CLAUDE_PICK_WEEK_EXHAUSTED knob is deliberately not a weekly
// wall here. The knob is inert at its default, and whoever arms it gets one refusal that quotes a 5h
// reset. That is the picker's recorded choice, kept.
func blockResetOf(facts judge.Facts, modelWindow ordering.ModelWindowVerdict, knobs tuning.Ranker) reading.Integer {
	unknown := reading.Integer{}
	wait := facts.FiveHour.ResetsInSeconds
	fiveHour := facts.FiveHour.Utilization
	isBehindFiveHourWall := fiveHour.IsCount() && fiveHour.Value >= knobs.FiveHourExhaustedPercent

	hasWeeklyWall := false
	var weeklyWait reading.Integer
	if ordering.IsBehindWeekWall(facts, knobs) {
		hasWeeklyWall = true
		weeklyWait = facts.Week.ResetsInSeconds
	}
	if modelWindow.Kind == ordering.ModelWindowWall {
		modelWait := modelWindow.ResetsInSeconds
		switch {
		case !hasWeeklyWall:
			weeklyWait = modelWait
		case !weeklyWait.IsMeasured() || !modelWait.IsMeasured():
			weeklyWait = unknown
		case modelWait.Value > weeklyWait.Value:
			weeklyWait = modelWait
		}
		hasWeeklyWall = true
	}
	if !hasWeeklyWall {
		return wait
	}
	switch {
	case !weeklyWait.IsMeasured():
		return unknown
	case isBehindFiveHourWall && !wait.IsMeasured():
		return unknown
	case !isBehindFiveHourWall || weeklyWait.Value > wait.Value:
		return weeklyWait
	default:
		return wait
	}
}

// leastBadOf names the seat whose blocking window resets soonest, and that wait.
//
// A seat with no known wait is chosen only when nothing has been chosen yet, and any seat with a
// known wait replaces it. Among known waits the smallest wins, and the first of two equal ones.
func leastBadOf(seats []*Member, knobs tuning.Ranker) (profile string, wait reading.Integer) {
	for _, seat := range seats {
		seatWait := blockResetOf(seat.Facts, seat.ModelWindow, knobs)
		if !seatWait.IsMeasured() {
			if profile == "" {
				profile, wait = seat.Profile, reading.Integer{}
			}
			continue
		}
		if profile == "" || !wait.IsMeasured() || seatWait.Value < wait.Value {
			profile, wait = seat.Profile, seatWait
		}
	}
	return profile, wait
}
