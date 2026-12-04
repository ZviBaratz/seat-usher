package admitting

import (
	"fmt"
	"testing"

	"github.com/ZviBaratz/seat-usher/internal/reference"
)

// How old a reading the row about staleness uses: fifteen minutes.
const fifteenMinutesInSeconds = 900

// maxSeat is the picker's `max_seat` fixture: a plan with no 5h limit, in the shape measured on real
// Max seats.
func maxSeat(seat reference.MaxSeat) func(int64) string {
	return func(now int64) string { return seat.Cache(now) }
}

// maxSeatWithOnlyAWeek is a Max seat that holds an aggregate week and no per-model window.
// utilization is JSON text.
func maxSeatWithOnlyAWeek(utilization string, resetsInSeconds int64) func(int64) string {
	return func(now int64) string {
		return fmt.Sprintf(`{"plan":{"tier":{"Max":20}},"fetched_at":%d,"seven_day":%s,"spend":{"enabled":false,"used":0.0}}`,
			reference.MillisAgo(now, 0), reference.Window(now, utilization, resetsInSeconds))
	}
}

// The picker's table, "a plan with no 5h limit", its rows about the gate. Such a seat has no 5h
// window to project, so the reading's age and its weekly windows decide. Until that was so every one
// of them was refused as unmeasured, and a caller asked again without the gate to get past it.
func TestGateDecidesASeatWithNoFiveHourLimitOnItsWeek(t *testing.T) {
	runGateRows(t, []gateRow{
		{
			name:  "gate: a fresh seat with no 5h limit, under its weekly lines, is admitted, with nothing projected and no 5h figure invented",
			cache: maxSeat(reference.MaxSeat{Week: "65.0"}),
			want:  "allow||-|nothing|-",
		},
		{
			name:      "gate: ...but a spent week on it is the measured weekly wall",
			cache:     maxSeat(reference.MaxSeat{Week: "100.0"}),
			want:      "refuse|gate-spend-wall|-|unmeasured|aggregate/100/live",
			reasonHas: []string{"a1's aggregate weekly window is 100% used", "a spent week is MEASURED to block it outright (2026-09-27)"},
		},
		{
			name:       "gate: ...and a 15-minute-old reading is refused as stale, naming no 5h figure",
			cache:      maxSeat(reference.MaxSeat{Week: "65.0", FetchedSecondsAgo: fifteenMinutesInSeconds}),
			want:       "refuse|gate-unmeasured|-|unmeasured|-",
			wantReason: "a1's usage reading (no 5h limit) is 900s old, past CLAUDE_PICK_CACHE_MAX_AGE=600s; a stale reading is an unmeasured one",
		},
		{
			// Measured 2026-12-02 on a Max seat past its Fable window: "You've hit your Fable limit".
			name:      "model wall: the gate reports it as the measured wall, citing the measurement",
			cache:     maxSeat(reference.MaxSeat{Week: "65.0", FableWeek: "100.0"}),
			want:      "refuse|gate-spend-wall|-|unmeasured|7d fable/100/live",
			reasonHas: []string{"no spend limit configured", "a spent per-model window is MEASURED to refuse its model (2026-12-02)"},
		},
		{
			// A seat whose only weekly window is another model's has measured nothing for this lane.
			name:       "scoped only: the gate refuses another model's lane as unmeasured, saying no weekly window governs it",
			cache:      func(now int64) string { return reference.ScopedOnlySeatCache(now, "65.0") },
			model:      opusModel,
			want:       "refuse|gate-unmeasured|-|unmeasured|-",
			wantReason: "a1 has no 5h limit and no weekly window governing the lane (the aggregate week is absent or unreadable, and no window governs claude-opus-5); refusing rather than guessing",
		},
		{
			name:  "scoped only: ...and admits the lane its window governs",
			cache: func(now int64) string { return reference.ScopedOnlySeatCache(now, "65.0") },
			want:  "allow||-|nothing|-",
		},
		{
			// The week rolled over after the reading, which is room, as a lapsed per-model window is.
			name:  "lapsed week: ...and the gate admits it too",
			cache: maxSeatWithOnlyAWeek("100.0", -600),
			model: opusModel,
			want:  "allow||-|unmeasured|-",
		},
		{
			// Only a past reset is a lapse. An unreadable week whose reset is ahead measured nothing.
			name:      "unreadable week: ...and the gate refuses it as unmeasured",
			cache:     maxSeatWithOnlyAWeek("null", reference.HealthyWeekResetSeconds),
			model:     opusModel,
			want:      "refuse|gate-unmeasured|-|unmeasured|-",
			reasonHas: []string{"has no 5h limit and no weekly window governing the lane"},
		},
		{
			// Not in the picker's table: the age test names the reading, not a 5h figure, when the
			// age itself cannot be read.
			name:       "a reading from the future on a seat with no 5h limit has an age that cannot be read",
			cache:      maxSeat(reference.MaxSeat{Week: "65.0", FetchedSecondsAgo: -86400}),
			ageSeconds: -86400,
			want:       "refuse|gate-unmeasured|-|unmeasured|-",
			wantReason: "a1 has a usage reading whose age cannot be read; refusing rather than assuming it is current",
		},
	})
}
