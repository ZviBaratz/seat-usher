package admitting

import (
	"fmt"
	"testing"

	"github.com/ZviBaratz/seat-usher/internal/reference"
	"github.com/ZviBaratz/seat-usher/internal/tuning"
)

// A reading three hours old, and the settings the rows about age use.
const (
	threeHoursInSeconds   = 10800
	fiveMinutesInSeconds  = 300
	sonnetModel           = "claude-sonnet-5"
	mediumEffort          = "medium"
	sonnetMediumRateKey   = "claude-sonnet-5:medium"
	sonnetMediumRateEntry = "CLAUDE_PICK_RATES[claude-sonnet-5:medium]"
)

// plainSeat is a `gate_profile` fixture whose cache does not depend on the moment.
func plainSeat(fiveHourPercent, resetsAt string) func(int64) string {
	return fixedCache(plainSeatCache(fiveHourPercent, resetsAt))
}

// The picker's table, "gate rows": the projection. A lane is refused when the seat's 5h utilization
// now, plus the lane's rate times its length, passes the cap.
func TestGateProjectsTheFiveHourWindow(t *testing.T) {
	runGateRows(t, []gateRow{
		{
			name:       "gate: 40% + 115×0.5h = 97 refuses; state names the projection; projected is 97",
			cache:      plainSeat("40", farFutureInstant),
			want:       "refuse|gate-projected|97|unmeasured|-",
			wantReason: "a1 projects to 97% of its 5h window (40% now + 115 pts/h × 30 min) > 95%",
		},
		{
			name:  "gate: 30% projects to 87 and allows; verdict allow",
			cache: plainSeat("30", farFutureInstant),
			want:  "allow||87|nothing|-",
		},
		{
			name:      "gate: an unlisted model/effort uses the default rate 115 (50+57=107 refuses)",
			cache:     plainSeat("50", farFutureInstant),
			model:     sonnetModel,
			effort:    mediumEffort,
			variables: map[string]string{"CLAUDE_PICK_RATES_OVERRIDE": "claude-sonnet-5:medium=20"},
			want:      "refuse|gate-projected|107|unmeasured|-",
		},
		{
			name:       "gate: unmeasured window refuses; state names unmeasured",
			cache:      fixedCache(reference.NoUsageCache),
			model:      "x",
			effort:     "y",
			want:       "refuse|gate-unmeasured|-|unmeasured|-",
			wantReason: "a1 has no measured 5h window; refusing rather than guessing",
		},
		{
			name:         "gate: a rate listed in claude-tenants.zsh is used (50+20×0.5h=60 allows); the JSON reports that rate",
			cache:        plainSeat("50", farFutureInstant),
			model:        sonnetModel,
			effort:       mediumEffort,
			rates:        map[string]string{sonnetMediumRateKey: "20"},
			want:         "allow||60|nothing|-",
			wantSettings: &Settings{RateText: "20", MaxPercentText: "95", CacheMaxAgeText: "600"},
		},
		{
			// Not in the picker's table: its rows all ask for thirty minutes.
			name:       "the lane's length is part of the projection: 30% + 115 × 2h = 260",
			cache:      plainSeat("30", farFutureInstant),
			minutes:    "120",
			want:       "refuse|gate-projected|260|unmeasured|-",
			wantReason: "a1 projects to 260% of its 5h window (30% now + 115 pts/h × 120 min) > 95%",
		},
		{
			// Not in the picker's table. The division is whole-number division, after the product.
			name:    "the projection rounds down: 115 × 7 / 60 is 13",
			cache:   plainSeat("30", farFutureInstant),
			minutes: "7",
			want:    "allow||43|nothing|-",
		},
		{
			// Not in the picker's table. The cap is refused past, not at.
			name:      "a projection exactly at the cap is allowed",
			cache:     plainSeat("30", farFutureInstant),
			variables: map[string]string{tuning.GateMaxVariable: "87"},
			want:      "allow||87|nothing|-",
		},
		{
			name:      "...and one point past it is refused",
			cache:     plainSeat("30", farFutureInstant),
			variables: map[string]string{tuning.GateMaxVariable: "86"},
			want:      "refuse|gate-projected|87|unmeasured|-",
		},
	})
}

// The picker's table, "a STALE reading is unmeasured". The gate trusted whatever number the cache
// held, however old; a seat at 30% three hours ago can be at 100% now.
func TestGateRefusesAStaleReading(t *testing.T) {
	runGateRows(t, []gateRow{
		{
			name:         "gate: a 3h-old usage cache refuses as gate-unmeasured, naming the age and the threshold",
			cache:        plainSeat("30", farFutureInstant),
			ageSeconds:   threeHoursInSeconds,
			want:         "refuse|gate-unmeasured|-|unmeasured|-",
			wantReason:   "a1's 5h reading (30%) is 10800s old, past CLAUDE_PICK_CACHE_MAX_AGE=600s; a stale reading is an unmeasured one",
			wantSettings: &Settings{RateText: "115", MaxPercentText: "95", CacheMaxAgeText: "600"},
		},
		{
			name:  "gate: the same seat with a fresh cache allows",
			cache: plainSeat("30", farFutureInstant),
			want:  "allow||87|nothing|-",
		},
		{
			name:         "gate: CLAUDE_PICK_CACHE_MAX_AGE=20000 admits the 3h-old reading; the JSON reports the threshold used",
			cache:        plainSeat("30", farFutureInstant),
			ageSeconds:   threeHoursInSeconds,
			variables:    map[string]string{tuning.CacheMaxAgeVariable: "20000"},
			want:         "allow||87|nothing|-",
			wantSettings: &Settings{RateText: "115", MaxPercentText: "95", CacheMaxAgeText: "20000"},
		},
		{
			name:       "gate: CLAUDE_PICK_CACHE_MAX_AGE=100 refuses a 300s-old reading as gate-unmeasured",
			cache:      plainSeat("30", farFutureInstant),
			ageSeconds: fiveMinutesInSeconds,
			variables:  map[string]string{tuning.CacheMaxAgeVariable: "100"},
			want:       "refuse|gate-unmeasured|-|unmeasured|-",
			reasonHas:  []string{"300s old", "CLAUDE_PICK_CACHE_MAX_AGE=100s"},
		},
		{
			name:       "gate: ...which the default 600 admits",
			cache:      plainSeat("30", farFutureInstant),
			ageSeconds: fiveMinutesInSeconds,
			want:       "allow||87|nothing|-",
		},
		{
			// Not in the picker's table. The limit is refused past, not at.
			name:       "a reading exactly as old as the limit is believed",
			cache:      plainSeat("30", farFutureInstant),
			ageSeconds: 600,
			want:       "allow||87|nothing|-",
		},
		{
			name:       "...and one second older is not",
			cache:      plainSeat("30", farFutureInstant),
			ageSeconds: 601,
			want:       "refuse|gate-unmeasured|-|unmeasured|-",
		},
		{
			// The age is measured against clauth's own fetch stamp, not the file's time.
			name: "gate: a fresh mtime over a 700 s-old fetch refuses as gate-unmeasured",
			cache: func(now int64) string {
				return fmt.Sprintf(`{"five_hour":{"utilization":10,"resets_at":%q},"seven_day":{"utilization":10,"resets_at":"2099-01-06T00:00:00Z"},"fetched_at":%d,"plan":{"tier":"Team"}}`,
					farFutureInstant, reference.MillisAgo(now, 700))
			},
			want:      "refuse|gate-unmeasured|-|unmeasured|-",
			reasonHas: []string{"is 700s old, past CLAUDE_PICK_CACHE_MAX_AGE=600s"},
		},
		{
			// Measured on the zsh picker, 2026-12-04: a cache modified an hour ahead of the clock,
			// with no fetch stamp, has an age of -3600, which is not a plain number.
			name:       "a reading from the future has an age that cannot be read",
			cache:      plainSeat("30", farFutureInstant),
			ageSeconds: -3600,
			want:       "refuse|gate-unmeasured|-|unmeasured|-",
			wantReason: "a1 has a 5h reading whose age cannot be read; refusing rather than assuming it is current",
		},
	})
}

// The picker's table, "a tuning value that does not parse REFUSES". Every fixture is chosen so that
// falling back to the default would allow: 10% at the default rate projects to 67, and 30% under
// the default cap is 87. A row at 90% would refuse under a fallback too, and pin nothing.
func TestGateRefusesASettingThatIsNotANumber(t *testing.T) {
	const ending = "; refusing rather than guessing a threshold"
	runGateRows(t, []gateRow{
		{
			name:         "gate: CLAUDE_PICK_RATE_DEFAULT=abc refuses as gate-misconfigured, naming the variable and the value; no rate is reported as measured",
			cache:        plainSeat("10", farFutureInstant),
			variables:    map[string]string{tuning.RateDefaultVariable: "abc"},
			want:         "refuse|gate-misconfigured|-|unmeasured|-",
			wantReason:   "CLAUDE_PICK_RATE_DEFAULT must be a positive integer (points of the 5h window per lane-hour), got 'abc'" + ending,
			wantSettings: &Settings{RateText: "", MaxPercentText: "95", CacheMaxAgeText: "600"},
		},
		{
			name:       "gate: a NEGATIVE default rate refuses as gate-misconfigured, naming -100",
			cache:      plainSeat("10", farFutureInstant),
			variables:  map[string]string{tuning.RateDefaultVariable: "-100"},
			want:       "refuse|gate-misconfigured|-|unmeasured|-",
			wantReason: "CLAUDE_PICK_RATE_DEFAULT must be a positive integer (points of the 5h window per lane-hour), got '-100'" + ending,
		},
		{
			name:      "gate: a ZERO default rate refuses (must be > 0) as gate-misconfigured",
			cache:     plainSeat("10", farFutureInstant),
			variables: map[string]string{tuning.RateDefaultVariable: "0"},
			want:      "refuse|gate-misconfigured|-|unmeasured|-",
			reasonHas: []string{"CLAUDE_PICK_RATE_DEFAULT", "got '0'"},
		},
		{
			name:         "gate: CLAUDE_PICK_GATE_MAX=1x refuses as gate-misconfigured, naming the variable and the value; max is null, not a guess",
			cache:        plainSeat("30", farFutureInstant),
			variables:    map[string]string{tuning.GateMaxVariable: "1x"},
			want:         "refuse|gate-misconfigured|-|unmeasured|-",
			wantReason:   "CLAUDE_PICK_GATE_MAX must be a positive integer (points of the 5h window), got '1x'" + ending,
			wantSettings: &Settings{RateText: "115", MaxPercentText: "", CacheMaxAgeText: "600"},
		},
		{
			name:      "gate: CLAUDE_PICK_GATE_MAX=0 refuses (must be > 0) as gate-misconfigured",
			cache:     plainSeat("30", farFutureInstant),
			variables: map[string]string{tuning.GateMaxVariable: "0"},
			want:      "refuse|gate-misconfigured|-|unmeasured|-",
			reasonHas: []string{"CLAUDE_PICK_GATE_MAX", "got '0'"},
		},
		{
			name:         "gate: a VALID CLAUDE_PICK_GATE_MAX is honoured, and reported",
			cache:        plainSeat("30", farFutureInstant),
			variables:    map[string]string{tuning.GateMaxVariable: "150"},
			want:         "allow||87|nothing|-",
			wantSettings: &Settings{RateText: "115", MaxPercentText: "150", CacheMaxAgeText: "600"},
		},
		{
			name:         "gate: CLAUDE_PICK_CACHE_MAX_AGE=abc refuses as gate-misconfigured, naming the variable and the value",
			cache:        plainSeat("30", farFutureInstant),
			variables:    map[string]string{tuning.CacheMaxAgeVariable: "abc"},
			want:         "refuse|gate-misconfigured|-|unmeasured|-",
			wantReason:   "CLAUDE_PICK_CACHE_MAX_AGE must be a non-negative integer (seconds), got 'abc'" + ending,
			wantSettings: &Settings{RateText: "115", MaxPercentText: "95", CacheMaxAgeText: ""},
		},
		{
			// Not the picker's answer: the shell truncates such a number and computes with what is
			// left. Here it is not a number. docs/parity.md lists the difference, and
			// TestDocumentedDifferencesInTheGate pins it from both sides.
			name:         "a cap with more digits than a number holds is refused by name",
			cache:        plainSeat("10", farFutureInstant),
			variables:    map[string]string{tuning.GateMaxVariable: twentyDigits},
			want:         "refuse|gate-misconfigured|-|unmeasured|-",
			wantReason:   "CLAUDE_PICK_GATE_MAX must be a positive integer (points of the 5h window), got '" + twentyDigits + "'" + ending,
			wantSettings: &Settings{RateText: "115", MaxPercentText: "", CacheMaxAgeText: "600"},
		},
		{
			name:      "...and so are a rate, an age limit and a spent line written that long",
			cache:     plainSeat("10", farFutureInstant),
			variables: map[string]string{tuning.RateDefaultVariable: thirtyDigits},
			want:      "refuse|gate-misconfigured|-|unmeasured|-",
			reasonHas: []string{"CLAUDE_PICK_RATE_DEFAULT", thirtyDigits},
		},
		{
			name:       "gate: CLAUDE_PICK_RATES[claude-sonnet-5:medium]=fast refuses as gate-misconfigured, naming the entry and the value",
			cache:      plainSeat("10", farFutureInstant),
			model:      sonnetModel,
			effort:     mediumEffort,
			rates:      map[string]string{sonnetMediumRateKey: "fast"},
			want:       "refuse|gate-misconfigured|-|unmeasured|-",
			wantReason: sonnetMediumRateEntry + " must be a positive integer (points of the 5h window per lane-hour), got 'fast'" + ending,
		},
	})
}

// What the zsh picker does with a setting written oddly, measured 2026-12-04 and not in its table.
func TestGateReadsOddlyWrittenSettingsAsThePickerDoes(t *testing.T) {
	runGateRows(t, []gateRow{
		{
			name:         "padding zeros are ignored in the arithmetic and kept in the report: a cap of 095 is 95",
			cache:        plainSeat("40", farFutureInstant),
			variables:    map[string]string{tuning.GateMaxVariable: "095"},
			want:         "refuse|gate-projected|97|unmeasured|-",
			wantReason:   "a1 projects to 97% of its 5h window (40% now + 115 pts/h × 30 min) > 095%",
			wantSettings: &Settings{RateText: "115", MaxPercentText: "095", CacheMaxAgeText: "600"},
		},
		{
			name:      "a cap of 00 is zero, and refused",
			cache:     plainSeat("30", farFutureInstant),
			variables: map[string]string{tuning.GateMaxVariable: "00"},
			want:      "refuse|gate-misconfigured|-|unmeasured|-",
			reasonHas: []string{"CLAUDE_PICK_GATE_MAX", "got '00'"},
		},
		{
			name:       "a padded rate and a padded lane length are their numbers, quoted as written",
			cache:      plainSeat("40", farFutureInstant),
			minutes:    "030",
			variables:  map[string]string{tuning.RateDefaultVariable: "0115"},
			want:       "refuse|gate-projected|97|unmeasured|-",
			wantReason: "a1 projects to 97% of its 5h window (40% now + 0115 pts/h × 030 min) > 95%",
		},
		{
			name:      "a blank before the digits is not a number",
			cache:     plainSeat("30", farFutureInstant),
			variables: map[string]string{tuning.GateMaxVariable: " 95"},
			want:      "refuse|gate-misconfigured|-|unmeasured|-",
			reasonHas: []string{"got ' 95'"},
		},
		{
			name:      "a plus sign is not a digit",
			cache:     plainSeat("30", farFutureInstant),
			variables: map[string]string{tuning.GateMaxVariable: "+95"},
			want:      "refuse|gate-misconfigured|-|unmeasured|-",
			reasonHas: []string{"got '+95'"},
		},
		{
			name:  "an empty setting is its default",
			cache: plainSeat("30", farFutureInstant),
			variables: map[string]string{
				tuning.GateMaxVariable:     "",
				tuning.RateDefaultVariable: "",
				tuning.CacheMaxAgeVariable: "",
			},
			want:         "allow||87|nothing|-",
			wantSettings: &Settings{RateText: "115", MaxPercentText: "95", CacheMaxAgeText: "600"},
		},
		{
			name:  "two settings at fault: the first in the picker's order is the one named, and the only one blanked",
			cache: plainSeat("10", farFutureInstant),
			variables: map[string]string{
				tuning.GateMaxVariable:     "1x",
				tuning.RateDefaultVariable: "-100",
			},
			want:         "refuse|gate-misconfigured|-|unmeasured|-",
			reasonHas:    []string{"CLAUDE_PICK_GATE_MAX", "got '1x'"},
			wantSettings: &Settings{RateText: "-100", MaxPercentText: "", CacheMaxAgeText: "600"},
		},
		{
			name:       "an empty entry in the rate table is at fault, and is named by its key",
			cache:      plainSeat("10", farFutureInstant),
			model:      "empty",
			rates:      map[string]string{"empty:high": ""},
			want:       "refuse|gate-misconfigured|-|unmeasured|-",
			wantReason: "CLAUDE_PICK_RATES[empty:high] must be a positive integer (points of the 5h window per lane-hour), got ''; refusing rather than guessing a threshold",
		},
		{
			name:  "a setting at fault is reported before the seat is measured at all",
			cache: fixedCache(reference.NoUsageCache),
			variables: map[string]string{
				tuning.RateDefaultVariable: "abc",
			},
			want: "refuse|gate-misconfigured|-|unmeasured|-",
		},
	})
}

// The picker's table, "a window that has ROLLED is unmeasured", and "an undatable window at EXACTLY
// ZERO is not unmeasured". The age dates the reading; only the reset dates the window it describes.
func TestGateRefusesAFiveHourWindowItCannotDate(t *testing.T) {
	runGateRows(t, []gateRow{
		{
			name:      "gate: a FRESH file whose 5h reset is in the past refuses as gate-unmeasured, naming the reset instant and that it has rolled; a rolled window has no projection",
			cache:     plainSeat("30", farPastInstant),
			want:      "refuse|gate-unmeasured|-|unmeasured|-",
			reasonHas: []string{"a1's 5h reading (30%) is for a window that reset at 2000-01-01T00:00:00Z (", "s ago; the threshold is now); a rolled window is an unmeasured one"},
		},
		{
			name:  "gate: the same fixture with a FUTURE reset allows",
			cache: plainSeat("30", farFutureInstant),
			want:  "allow||87|nothing|-",
		},
		{
			name:       "gate: a MISSING resets_at refuses rather than allows, as gate-unmeasured",
			cache:      plainSeat("30", noResetKey),
			want:       "refuse|gate-unmeasured|-|unmeasured|-",
			wantReason: "a1 has a 5h reading (30%) with no readable reset instant (five_hour.resets_at absent or unparseable); refusing rather than assuming the window is current",
		},
		{
			name:      "gate: an UNPARSEABLE resets_at refuses rather than allows, as gate-unmeasured",
			cache:     plainSeat("30", "not a timestamp"),
			want:      "refuse|gate-unmeasured|-|unmeasured|-",
			reasonHas: []string{"with no readable reset instant"},
		},
		{
			name:  "gate: a 0% reading with NO resets_at allows",
			cache: plainSeat("0", noResetKey),
			want:  "allow||57|nothing|-",
		},
		{
			name:  "gate: a 0% reading with an UNPARSEABLE resets_at allows",
			cache: plainSeat("0", "not a timestamp"),
			want:  "allow||57|nothing|-",
		},
		{
			name:      "gate: 1% with no resets_at still refuses as gate-unmeasured",
			cache:     plainSeat("1", noResetKey),
			want:      "refuse|gate-unmeasured|-|unmeasured|-",
			reasonHas: []string{"a 5h reading (1%) with no readable reset instant"},
		},
		{
			name:       "gate: a STALE 0% reading still refuses, naming the age threshold, not the reset",
			cache:      plainSeat("0", noResetKey),
			ageSeconds: threeHoursInSeconds,
			want:       "refuse|gate-unmeasured|-|unmeasured|-",
			reasonHas:  []string{"CLAUDE_PICK_CACHE_MAX_AGE"},
		},
		{
			name:      "gate: a 0% reading for a ROLLED window still refuses, naming that it rolled",
			cache:     plainSeat("0", farPastInstant),
			want:      "refuse|gate-unmeasured|-|unmeasured|-",
			reasonHas: []string{"rolled"},
		},
		{
			name:       "gate: stale AND rolled is reported as stale",
			cache:      plainSeat("30", farPastInstant),
			ageSeconds: threeHoursInSeconds,
			want:       "refuse|gate-unmeasured|-|unmeasured|-",
			reasonHas:  []string{"CLAUDE_PICK_CACHE_MAX_AGE"},
		},
		{
			// Measured on the zsh picker, 2026-12-04: a utilization below zero is no measurement.
			name:       "a 5h figure below zero is no measured window",
			cache:      plainSeat("-5", farFutureInstant),
			want:       "refuse|gate-unmeasured|-|unmeasured|-",
			wantReason: "a1 has no measured 5h window; refusing rather than guessing",
		},
	})
}

// The rolled-window sentence in full, at a moment chosen so that the seconds are known.
func TestGateSaysHowLongAgoTheWindowRolled(t *testing.T) {
	scene := newGateScene(t)
	const rolledSecondsAgo = 90
	rolledAt := reference.ISOAfter(scene.now, -rolledSecondsAgo)
	scene.seat(t, "a1", plainSeatCache("30", rolledAt))

	decision := scene.decide("a1", laneModel)
	want := fmt.Sprintf("a1's 5h reading (30%%) is for a window that reset at %s (90s ago; the threshold is now); a rolled window is an unmeasured one",
		instantText(scene.facts("a1", laneModel).FiveHour.ResetsAtEpoch))
	if decision.Reason != want {
		t.Errorf("reason:\n got %s\nwant %s", decision.Reason, want)
	}
	if decision.Projected.IsMeasured() {
		t.Errorf("a rolled window was projected to %s%%, want no projection", decision.Projected.Text())
	}
}

// A reset at this very second has not rolled: the threshold is now, and only a reset before it is in
// the past.
func TestGateBelievesAWindowThatResetsThisSecond(t *testing.T) {
	scene := newGateScene(t)
	scene.seat(t, "a1", plainSeatCache("30", reference.ISOAfter(scene.now, 0)))
	if got := summaryOf(scene.decide("a1", laneModel)); got != "allow||87|nothing|-" {
		t.Errorf("a window resetting now: %s, want an admission", got)
	}
}
