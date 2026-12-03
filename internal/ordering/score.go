package ordering

import (
	"github.com/ZviBaratz/seat-usher/internal/judge"
	"github.com/ZviBaratz/seat-usher/internal/tuning"
)

// Windows the score measures a reset against, in seconds.
const (
	fiveHourWindowSeconds = 18000
	weekWindowSeconds     = 604800
)

// Units of the score. It is kept in centipoints so that it stays integer arithmetic throughout.
const (
	fullPercent      = 100
	centipointsPerPt = 100
)

// unknownFiveHourUtilization is what an unmeasured 5h window scores as: no headroom at all.
const unknownFiveHourUtilization = 100

// Score is one seat's score in centipoints. Higher is better, and it may be negative.
//
// Integer arithmetic only, truncating toward zero at every division, because seats are compared on
// exact values and the picker this is ported from computes in the shell's integers.
//
//	base     5h headroom: how much of this window is left.
//	bonus    use-it-or-lose-it. It scales with both headroom and closeness to the reset, so a
//	         nearly spent window resetting soon earns little and a fresh one earns nothing extra.
//	bonus_w  consume-first, the same idea for the week.
//	weekf    the weekly factor. Below WeekLowPercent of weekly headroom the whole score is scaled
//	         down, less so as the week's own reset nears.
//	crowd    each session already on the seat costs points, more on a fuller seat. It is
//	         subtracted unscaled, which is why a spent week is a tier and not left to this score.
//
// A plan with no 5h limit scores as full 5h headroom with no use-it-or-lose-it bonus: there is no
// window to lose, so the weekly terms and the holders order such seats.
func Score(facts judge.Facts, holders int64, weights tuning.Score) int64 {
	fiveHourUtilization := int64(unknownFiveHourUtilization)
	switch {
	case facts.NoFiveHourLimit:
		fiveHourUtilization = 0
	case facts.FiveHour.Utilization.IsMeasured():
		fiveHourUtilization = facts.FiveHour.Utilization.Value
	}
	fiveHourHeadroom := max(fullPercent-fiveHourUtilization, 0)

	// An unmeasured week neither scales the score down nor earns the consume-first bonus.
	weekFactor, weekHeadroom := int64(fullPercent), int64(0)
	if facts.Week.Utilization.IsMeasured() {
		weekHeadroom = max(fullPercent-facts.Week.Utilization.Value, 0)
		if weekHeadroom < weights.WeekLowPercent {
			weekFactor = weekHeadroom * fullPercent / weights.WeekLowPercent
		}
	}

	fiveHourExpiry := int64(0)
	fiveHourResetsIn := facts.FiveHour.ResetsInSeconds
	if !facts.NoFiveHourLimit && fiveHourResetsIn.IsMeasured() &&
		fiveHourResetsIn.Value > 0 && fiveHourResetsIn.Value < fiveHourWindowSeconds {
		fiveHourExpiry = fullPercent - fiveHourResetsIn.Value*fullPercent/fiveHourWindowSeconds
	}
	weekExpiry := int64(0)
	weekResetsIn := facts.Week.ResetsInSeconds
	if weekResetsIn.IsMeasured() && weekResetsIn.Value > 0 && weekResetsIn.Value < weekWindowSeconds {
		weekExpiry = fullPercent - weekResetsIn.Value*fullPercent/weekWindowSeconds
	}
	effectiveWeekFactor := weekFactor + (fullPercent-weekFactor)*weekExpiry/fullPercent

	base := fiveHourHeadroom * centipointsPerPt
	bonus := fiveHourHeadroom * fiveHourExpiry * weights.ExpireWeight / fullPercent
	weekBonus := weekHeadroom * weekExpiry * weights.WeekExpireWeight / fullPercent
	crowd := holders * (weights.HolderWeight*centipointsPerPt + fiveHourUtilization*weights.CrowdWeight)
	return (base+bonus+weekBonus)*effectiveWeekFactor/fullPercent - crowd
}
