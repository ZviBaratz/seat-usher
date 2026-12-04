package admitting

import (
	"fmt"

	"github.com/ZviBaratz/seat-usher/internal/instant"
	"github.com/ZviBaratz/seat-usher/internal/judge"
	"github.com/ZviBaratz/seat-usher/internal/reading"
	"github.com/ZviBaratz/seat-usher/internal/tuning"
)

// fiveHourRefusal is the reason the seat's reading cannot be projected from, or nothing when it can.
// Every such refusal is "unmeasured": unknown must never read as room.
//
// The tests, in order:
//
//   - No 5h figure, on a plan that has a 5h limit. A plan with none is not unmeasured here; it has
//     no 5h window, and its weekly windows decide.
//   - A reading whose age cannot be read. A number of unknown age is not a fresh one.
//   - A reading older than the limit. The figure describes a window that has had time to fill since.
//   - A figure above zero with no readable reset. The age dates the reading, never the window it
//     describes, so the window's currency is unknown. Exactly zero is exempt: clauth omits the reset
//     precisely where a window has not started, and zero means the same in an unstarted, a current
//     and a rolled window. Without the exemption this fired on every fresh seat and on no other.
//   - A reset already in the past. The window the figure describes has ended, however fresh the
//     reading looks.
func fiveHourRefusal(facts judge.Facts, cacheMaxAgeSeconds tuning.Whole) string {
	profile := facts.Profile
	fiveHourPercent := facts.FiveHour.Utilization
	hasFiveHourLimit := !facts.NoFiveHourLimit
	if hasFiveHourLimit && !fiveHourPercent.IsCount() {
		return profile + " has no measured 5h window; refusing rather than guessing"
	}

	// What the age tests call the reading. A plan with no 5h limit has no 5h figure to quote.
	readingName, readingFigure := "usage reading", " (no 5h limit)"
	if hasFiveHourLimit {
		readingName, readingFigure = "5h reading", fmt.Sprintf(" (%s%%)", fiveHourPercent.Text())
	}
	age := facts.AgeSeconds
	if !age.IsCount() {
		return fmt.Sprintf("%s has a %s whose age cannot be read; refusing rather than assuming it is current",
			profile, readingName)
	}
	if age.Value > cacheMaxAgeSeconds.Value {
		return fmt.Sprintf("%s's %s%s is %ds old, past %s=%ss; a stale reading is an unmeasured one",
			profile, readingName, readingFigure, age.Value, tuning.CacheMaxAgeVariable, cacheMaxAgeSeconds.Text)
	}
	if !hasFiveHourLimit {
		return ""
	}

	resetsIn := facts.FiveHour.ResetsInSeconds
	if !resetsIn.IsMeasured() && fiveHourPercent.Value != 0 {
		return fmt.Sprintf("%s has a 5h reading (%s%%) with no readable reset instant (five_hour.resets_at absent or unparseable); refusing rather than assuming the window is current",
			profile, fiveHourPercent.Text())
	}
	if resetsIn.IsMeasured() && resetsIn.Value < 0 {
		fiveHourText := fiveHourPercent.Text()
		resetAt := instantText(facts.FiveHour.ResetsAtEpoch)
		secondsSinceReset := -resetsIn.Value
		return fmt.Sprintf("%s's 5h reading (%s%%) is for a window that reset at %s (%ds ago; the threshold is now); a rolled window is an unmeasured one",
			profile, fiveHourText, resetAt, secondsSinceReset)
	}
	return ""
}

// instantText prints an instant for a reason: RFC 3339 in UTC, or the word `unknown`. A reason lands
// in a log that is read from other machines, beside JSON that carries UTC.
func instantText(epoch reading.Integer) string {
	if !epoch.IsMeasured() {
		return reading.UnknownText
	}
	return instant.UTCText(epoch.Value)
}
