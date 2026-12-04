package report

import (
	"github.com/ZviBaratz/seat-usher/internal/policy"
	"github.com/ZviBaratz/seat-usher/internal/reading"
)

// VerdictJSON prints the verdict on one named seat as the object a machine reads.
//
// `verdict` is the text the reference picker's own one-seat verdict prints, `eligible` or
// `<class>:<why>`, so that a caller written against that text reads it unchanged. `class` and `why`
// are the same answer in parts, and `wall` names the limit an exhausted seat is behind, so that a
// new caller need not take a sentence apart. The usage figures are written as the pick's answer
// writes them.
func VerdictJSON(verdict policy.SeatVerdict) string {
	seat := verdict.Seat
	usage := usageOf(seat)
	fiveHourReset := instantOrNull(rowFigure(seat, func(member *policy.Member) reading.Integer {
		return member.Facts.FiveHour.ResetsAtEpoch
	}))
	return renderJSON(object{
		{"profile", verdict.Profile},
		{"model", textOrNull(verdict.Model)},
		{"registered", verdict.IsRegistered},
		{"verdict", verdict.Verdict.String()},
		{"class", verdict.Verdict.Class.String()},
		{"why", textOrNull(verdict.Verdict.Why)},
		{"wall", textOrNull(string(verdict.Wall))},
		{"tier", tierOf(seat)},
		{"usage", object{
			{"five_hour", usage.fiveHour},
			{"weekly", usage.weekly},
			{"cache_age_s", usage.cacheAge},
			{"spend", usage.spend},
			{"model_window", modelWindowOf(seat)},
		}},
		{"resets_at", object{
			{"five_hour", fiveHourReset},
			{"weekly", instantOrNull(seat.Facts.Week.ResetsAtEpoch)},
		}},
	})
}
