package admitting

import (
	"fmt"
	"strings"
	"testing"

	"github.com/ZviBaratz/seat-usher/internal/instant"
	"github.com/ZviBaratz/seat-usher/internal/reference"
	"github.com/ZviBaratz/seat-usher/internal/tuning"
)

// Models the rows ask about, and the reset of the aggregate week the picker's table uses for a
// spent one: two and a quarter days ahead.
const (
	opusModel                 = "claude-opus-5"
	fableShortModel           = "claude-fable-5"
	spentWeekResetSeconds     = 194400
	lapsedResetSeconds        = -3600
	fableLabel                = "7d fable"
	spentPercent              = "100.0"
	healthyWindowResetSeconds = reference.HealthyWeekResetSeconds
)

// spentFable is a `7d fable` window at 100% with its reset still ahead.
func spentFable(now int64) string {
	return reference.FableWindows(now, spentPercent, healthyWindowResetSeconds)
}

// lapsedFable is a `7d fable` window at 100% whose reset was an hour ago.
func lapsedFable(now int64) string {
	return reference.FableWindows(now, spentPercent, lapsedResetSeconds)
}

// spentWeek is an aggregate week at 100% with its reset still ahead.
func spentWeek(now int64) string {
	return reference.Window(now, spentPercent, spentWeekResetSeconds)
}

// teamSeat is the picker's `mk_gate_prof` fixture: a healthy 5h window at 5%, which projects to 62,
// so that no row here can fail on a 5h test. build fills in what the row is about.
func teamSeat(build func(now int64) reference.TeamSeat) func(int64) string {
	return func(now int64) string { return build(now).Cache(now) }
}

// The picker's table, "gate: the weekly spend wall, aggregate and per-model". The gate refuses a
// lane that would be blocked, and allows one that would only bill.
func TestGateTellsAWallFromABill(t *testing.T) {
	runGateRows(t, []gateRow{
		{
			name: "gate/model: a spent model window with no headroom refuses, naming the window that is spent and quoting the spend that walled it; bills_credits is null on a refusal, never false",
			cache: teamSeat(func(now int64) reference.TeamSeat {
				return reference.TeamSeat{WeeklyScoped: spentFable(now), Spend: reference.SpendAtLimit}
			}),
			want:      "refuse|gate-spend-wall|62|unmeasured|7d fable/100/live",
			reasonHas: []string{"a1's 7d fable window is 100% used (resets ", "), at or past CLAUDE_PICK_WEEK_SPENT=100%, and the seat has no spend headroom left (", "275.23"},
		},
		{
			name: "gate/model: headroom left ALLOWS, says the lane will bill credits, still reporting the window it billed on",
			cache: teamSeat(func(now int64) reference.TeamSeat {
				return reference.TeamSeat{WeeklyScoped: spentFable(now), Spend: reference.SpendWithRoom}
			}),
			want: "allow||62|credits|7d fable/100/live",
		},
		{
			name: "gate/model: a Max seat (spend disabled) on a live spent window is a measured wall, the reason naming the Max-seat case and the spent window",
			cache: teamSeat(func(now int64) reference.TeamSeat {
				return reference.TeamSeat{WeeklyScoped: spentFable(now), Spend: reference.SpendOff}
			}),
			want: "refuse|gate-spend-wall|62|unmeasured|7d fable/100/live",
			reasonHas: []string{
				"a1's 7d fable window is 100% used (resets ",
				"and the seat has no spend limit configured (a Max seat, ",
				" with spend disabled) and a spent per-model window is MEASURED to refuse its model (2026-12-02)",
			},
		},
		{
			name: "gate/aggregate: a Max seat on a live spent aggregate is a MEASURED wall, naming the aggregate and the Max-seat case",
			cache: teamSeat(func(now int64) reference.TeamSeat {
				return reference.TeamSeat{Spend: reference.SpendOff, SevenDay: spentWeek(now)}
			}),
			model: opusModel,
			want:  "refuse|gate-spend-wall|62|unmeasured|aggregate/100/live",
			reasonHas: []string{
				"a1's aggregate weekly window is 100% used (resets ",
				"and the seat has no spend limit configured (a Max seat, ",
				" with spend disabled) and a spent week is MEASURED to block it outright (2026-09-27)",
			},
		},
		{
			name: "gate: a Max seat on a LAPSED model window still allows",
			cache: teamSeat(func(now int64) reference.TeamSeat {
				return reference.TeamSeat{WeeklyScoped: lapsedFable(now), Spend: reference.SpendOff}
			}),
			want: "allow||62|nothing|7d fable/100/lapsed",
		},
		{
			name: "gate: nothing spent allows, billing nothing",
			cache: teamSeat(func(int64) reference.TeamSeat {
				return reference.TeamSeat{Spend: reference.SpendWithRoom}
			}),
			want: "allow||62|nothing|-",
		},
		{
			name: "gate: no weekly figure read at all — allow, bills_credits null, never false",
			cache: teamSeat(func(int64) reference.TeamSeat {
				return reference.TeamSeat{Spend: reference.SpendWithRoom, SevenDay: "null"}
			}),
			want: "allow||62|unmeasured|-",
		},
		{
			name: "gate: only a non-governing window read — bills_credits null",
			cache: teamSeat(func(now int64) reference.TeamSeat {
				return reference.TeamSeat{
					WeeklyScoped: windowList(labelledWindow(now, "7d opus", "50.0", healthyWindowResetSeconds)),
					Spend:        reference.SpendWithRoom,
					SevenDay:     "null",
				}
			}),
			want: "allow||62|unmeasured|-",
		},
		{
			name: "gate: a governing window read below the threshold, no aggregate — bills_credits false",
			cache: teamSeat(func(now int64) reference.TeamSeat {
				return reference.TeamSeat{
					WeeklyScoped: reference.FableWindows(now, "50.0", healthyWindowResetSeconds),
					Spend:        reference.SpendWithRoom,
					SevenDay:     "null",
				}
			}),
			want: "allow||62|nothing|-",
		},
		{
			name: "gate/model: a spent window with NO spend block refuses, for the spend reason, not a 5h one",
			cache: teamSeat(func(now int64) reference.TeamSeat {
				return reference.TeamSeat{WeeklyScoped: spentFable(now), Spend: reference.NoSpendBlock}
			}),
			want:      "refuse|gate-unmeasured|62|unmeasured|7d fable/100/live",
			reasonHas: []string{"at or past CLAUDE_PICK_WEEK_SPENT=100%, and the seat's spend headroom cannot be read"},
		},
	})
}

// The picker's table, "a malformed window must not hide a spent one", and the governing window whose
// utilization is not a number.
func TestGateReadsEveryGoverningWindow(t *testing.T) {
	runGateRows(t, []gateRow{
		{
			name: "gate/model: a malformed resets_at listed first does not hide a spent window; it is the spent window that is reported",
			cache: teamSeat(func(now int64) reference.TeamSeat {
				return reference.TeamSeat{
					WeeklyScoped: windowList(
						`{"label":"7d opus","utilization":100.0,"resets_at":{"x":1}}`,
						labelledWindow(now, fableLabel, spentPercent, healthyWindowResetSeconds)),
					Spend: reference.SpendAtLimit,
				}
			}),
			want: "refuse|gate-spend-wall|62|unmeasured|7d fable/100/live",
		},
		{
			name: "gate/model: a malformed label listed first does not hide a spent window",
			cache: teamSeat(func(now int64) reference.TeamSeat {
				return reference.TeamSeat{
					WeeklyScoped: windowList(
						fmt.Sprintf(`{"label":["7d fable"],"utilization":100.0,"resets_at":%q}`, reference.ISOAfter(now, healthyWindowResetSeconds)),
						labelledWindow(now, fableLabel, spentPercent, healthyWindowResetSeconds)),
					Spend: reference.SpendAtLimit,
				}
			}),
			want: "refuse|gate-spend-wall|62|unmeasured|7d fable/100/live",
		},
		{
			name: "gate/model: a governing window with no readable utilization refuses, reported as unreadable, with a null utilization, never a made-up one; the reason says the utilization cannot be read",
			cache: teamSeat(func(now int64) reference.TeamSeat {
				return reference.TeamSeat{
					WeeklyScoped: reference.FableWindows(now, `"x"`, healthyWindowResetSeconds),
					Spend:        reference.SpendWithRoom,
				}
			}),
			want: "refuse|gate-unmeasured|62|unmeasured|7d fable/unknown/unreadable",
			reasonHas: []string{
				"a1's 7d fable window governs the lane and its utilization cannot be read (resets ",
				"); refusing rather than assuming it is below CLAUDE_PICK_WEEK_SPENT=100%",
			},
		},
		{
			name: "gate/model: an unreadable window that does not govern the lane allows",
			cache: teamSeat(func(now int64) reference.TeamSeat {
				return reference.TeamSeat{
					WeeklyScoped: windowList(labelledWindow(now, "7d opus", `"x"`, healthyWindowResetSeconds)),
					Spend:        reference.SpendWithRoom,
				}
			}),
			want: "allow||62|nothing|-",
		},
		{
			// Measured on the zsh picker, 2026-12-04: a governing window below zero is unreadable.
			name: "a governing window below zero is unreadable, not unspent",
			cache: teamSeat(func(now int64) reference.TeamSeat {
				return reference.TeamSeat{
					WeeklyScoped: reference.FableWindows(now, "-5", healthyWindowResetSeconds),
					Spend:        reference.SpendWithRoom,
				}
			}),
			want: "refuse|gate-unmeasured|62|unmeasured|7d fable/unknown/unreadable",
		},
		{
			// Measured on the zsh picker, 2026-12-04: the aggregate below zero is not a candidate,
			// and with nothing else read the lane is admitted without a claim about billing.
			name: "an aggregate week below zero is not read, and refuses nothing",
			cache: teamSeat(func(now int64) reference.TeamSeat {
				return reference.TeamSeat{Spend: reference.SpendAtLimit, SevenDay: reference.Window(now, "-5", healthyWindowResetSeconds)}
			}),
			model: opusModel,
			want:  "allow||62|unmeasured|-",
		},
	})
}

// The picker's table: the aggregate wall, the pin, model scoping and attribution.
func TestGateAppliesTheWindowsThatGovernTheLane(t *testing.T) {
	rows := []gateRow{
		{
			name: "gate/aggregate: a pinned seat does not bypass the wall, naming the aggregate, not a label; model_window is null",
			cache: teamSeat(func(now int64) reference.TeamSeat {
				return reference.TeamSeat{Spend: reference.SpendAtLimit, SevenDay: spentWeek(now)}
			}),
			model:     opusModel,
			want:      "refuse|gate-spend-wall|62|unmeasured|aggregate/100/live",
			reasonHas: []string{"a1's aggregate weekly window is 100% used", "and the seat has no spend headroom left"},
		},
		{
			name: "gate: aggregate and model both spent — the model window is the one reported",
			cache: teamSeat(func(now int64) reference.TeamSeat {
				return reference.TeamSeat{WeeklyScoped: spentFable(now), Spend: reference.SpendAtLimit, SevenDay: spentWeek(now)}
			}),
			want: "refuse|gate-spend-wall|62|unmeasured|7d fable/100/live",
		},
		{
			name: "gate: an Opus lane on a Fable-spent seat is allowed",
			cache: teamSeat(func(now int64) reference.TeamSeat {
				return reference.TeamSeat{WeeklyScoped: spentFable(now), Spend: reference.SpendAtLimit}
			}),
			model: opusModel,
			want:  "allow||62|nothing|-",
		},
		{
			name: "attribution: '7d fable' governs 'Fable' (case-insensitive)",
			cache: teamSeat(func(now int64) reference.TeamSeat {
				return reference.TeamSeat{WeeklyScoped: spentFable(now), Spend: reference.SpendAtLimit}
			}),
			model: "Fable",
			want:  "refuse|gate-spend-wall|62|unmeasured|7d fable/100/live",
		},
	}
	// One fixture, one label, one lane, one expectation: each label sits at 100 with no headroom, so
	// "governs" is seen as a refusal and "does not govern" as an admission.
	attributions := []struct {
		label, model string
		governs      bool
	}{
		{"7d fable", "claude-fable-5-1", true},
		{"7d fable", "fable", true},
		{"7d fable", "fablex", false},
		{"7d sonnet 5", "claude-sonnet-5", true},
		{"7d opus", "opus[1m]", true},
		{"7d claude", "claude-fable-5-1", false},
		{"7d fable", "claude-opus-5", false},
	}
	for _, attribution := range attributions {
		row := gateRow{
			name: fmt.Sprintf("attribution: '%s' does NOT govern '%s'", attribution.label, attribution.model),
			cache: teamSeat(func(now int64) reference.TeamSeat {
				return reference.TeamSeat{
					WeeklyScoped: windowList(labelledWindow(now, attribution.label, spentPercent, healthyWindowResetSeconds)),
					Spend:        reference.SpendAtLimit,
				}
			}),
			model: attribution.model,
			want:  "allow||62|nothing|-",
		}
		if attribution.governs {
			row.name = fmt.Sprintf("attribution: '%s' governs '%s'", attribution.label, attribution.model)
			row.want = fmt.Sprintf("refuse|gate-spend-wall|62|unmeasured|%s/100/live", attribution.label)
		}
		rows = append(rows, row)
	}
	runGateRows(t, rows)
}

// The picker's table, "worst-of-matches": when several windows govern the lane the worst decides,
// and a live wall outranks a refusal that only says "cannot tell".
func TestGateRestsOnTheWorstGoverningWindow(t *testing.T) {
	runGateRows(t, []gateRow{
		{
			// Both labels govern the model: one on the word `fable`, one on the word `5`. The first
			// is lapsed, so it allows; best-of-matches, or highest utilization alone, would allow.
			name: "gate: when two labels govern, the WORST decides, and the worst one is the one reported",
			cache: teamSeat(func(now int64) reference.TeamSeat {
				return reference.TeamSeat{
					WeeklyScoped: windowList(
						labelledWindow(now, fableLabel, spentPercent, lapsedResetSeconds),
						labelledWindow(now, "7d 5", spentPercent, healthyWindowResetSeconds)),
					Spend: reference.SpendAtLimit,
				}
			}),
			model: fableShortModel,
			want:  "refuse|gate-spend-wall|62|unmeasured|7d 5/100/live",
		},
		{
			name: "gate: a live spend wall outranks an undated refusal, and the live window is the one reported",
			cache: teamSeat(func(now int64) reference.TeamSeat {
				return reference.TeamSeat{
					WeeklyScoped: windowList(
						undatedWindow(fableLabel, spentPercent),
						labelledWindow(now, "7d 5", spentPercent, healthyWindowResetSeconds)),
					Spend: reference.SpendAtLimit,
				}
			}),
			model: fableShortModel,
			want:  "refuse|gate-spend-wall|62|unmeasured|7d 5/100/live",
		},
		{
			name: "gate: a governing window at 99 (< 100) does not refuse",
			cache: teamSeat(func(now int64) reference.TeamSeat {
				return reference.TeamSeat{
					WeeklyScoped: reference.FableWindows(now, "99.0", healthyWindowResetSeconds),
					Spend:        reference.SpendAtLimit,
				}
			}),
			model: fableShortModel,
			want:  "allow||62|nothing|-",
		},
		{
			// Measured on the zsh picker, 2026-12-04, as are the three rows after it.
			name: "two live walls at one utilization: the first listed is the one reported",
			cache: teamSeat(func(now int64) reference.TeamSeat {
				return reference.TeamSeat{
					WeeklyScoped: windowList(
						labelledWindow(now, "7d 5", spentPercent, healthyWindowResetSeconds),
						labelledWindow(now, fableLabel, spentPercent, healthyWindowResetSeconds)),
					Spend: reference.SpendAtLimit,
				}
			}),
			model: fableShortModel,
			want:  "refuse|gate-spend-wall|62|unmeasured|7d 5/100/live",
		},
		{
			name: "two windows that bill: the more used is the one reported, and the lane bills",
			cache: teamSeat(func(now int64) reference.TeamSeat {
				return reference.TeamSeat{
					WeeklyScoped: windowList(
						labelledWindow(now, fableLabel, "100.0", healthyWindowResetSeconds),
						labelledWindow(now, "7d 5", "120.0", healthyWindowResetSeconds)),
					Spend: reference.SpendWithRoom,
				}
			}),
			model: fableShortModel,
			want:  "allow||62|credits|7d 5/120/live",
		},
		{
			name: "an unreadable window and an undated one: the undated one is the one reported, for its utilization",
			cache: teamSeat(func(now int64) reference.TeamSeat {
				return reference.TeamSeat{
					WeeklyScoped: windowList(
						labelledWindow(now, fableLabel, `"x"`, healthyWindowResetSeconds),
						undatedWindow("7d 5", spentPercent)),
					Spend: reference.SpendAtLimit,
				}
			}),
			model: fableShortModel,
			want:  "refuse|gate-unmeasured|62|unmeasured|7d 5/100/undated",
		},
		{
			name: "a window that bills beside one that walls nothing: a lapsed window never hides the bill",
			cache: teamSeat(func(now int64) reference.TeamSeat {
				return reference.TeamSeat{
					WeeklyScoped: windowList(
						labelledWindow(now, fableLabel, "150.0", lapsedResetSeconds),
						labelledWindow(now, "7d 5", spentPercent, healthyWindowResetSeconds)),
					Spend: reference.SpendWithRoom,
				}
			}),
			model: fableShortModel,
			want:  "allow||62|credits|7d fable/150/lapsed",
		},
	})
}

// The picker's table, "a lapse needs a real clock", and a spent window with no reset at all.
func TestGateBelievesALapseOnlyOnAFetchStamp(t *testing.T) {
	const undatedWhy = "its reset cannot be dated (no readable reset, or a past one with no fetched_at to prove the reading postdates it)"
	runGateRows(t, []gateRow{
		{
			name: "gate: a lapsed model window WITH fetched_at is allowed, and is reported as lapsed",
			cache: teamSeat(func(now int64) reference.TeamSeat {
				return reference.TeamSeat{WeeklyScoped: lapsedFable(now), Spend: reference.SpendAtLimit}
			}),
			want: "allow||62|nothing|7d fable/100/lapsed",
		},
		{
			name: "gate: a lapsed model window WITHOUT fetched_at is undated, and says so in model_window.state",
			cache: teamSeat(func(now int64) reference.TeamSeat {
				return reference.TeamSeat{WeeklyScoped: lapsedFable(now), Spend: reference.SpendAtLimit, OmitFetchedAt: true}
			}),
			want:      "refuse|gate-unmeasured|62|unmeasured|7d fable/100/undated",
			reasonHas: []string{"a1's 7d fable window is 100% used (resets ", "), at or past CLAUDE_PICK_WEEK_SPENT=100%, and " + undatedWhy},
		},
		{
			name: "gate: a spent model window with NO resets_at refuses as unmeasured, reported as undated",
			cache: teamSeat(func(int64) reference.TeamSeat {
				return reference.TeamSeat{WeeklyScoped: reference.UndatedFableWindows(spentPercent), Spend: reference.SpendAtLimit}
			}),
			want:       "refuse|gate-unmeasured|62|unmeasured|7d fable/100/undated",
			wantReason: "a1's 7d fable window is 100% used (resets unknown), at or past CLAUDE_PICK_WEEK_SPENT=100%, and " + undatedWhy,
		},
		{
			name: "gate: a spent aggregate with NO resets_at refuses as unmeasured, for the reset, naming the aggregate",
			cache: teamSeat(func(int64) reference.TeamSeat {
				return reference.TeamSeat{Spend: reference.SpendAtLimit, SevenDay: `{"utilization":100.0}`}
			}),
			model:      opusModel,
			want:       "refuse|gate-unmeasured|62|unmeasured|aggregate/100/undated",
			wantReason: "a1's aggregate weekly window is 100% used (resets unknown), at or past CLAUDE_PICK_WEEK_SPENT=100%, and " + undatedWhy,
		},
		{
			name: "gate: a lapsed aggregate does not refuse",
			cache: teamSeat(func(now int64) reference.TeamSeat {
				return reference.TeamSeat{Spend: reference.SpendAtLimit, SevenDay: reference.Window(now, spentPercent, lapsedResetSeconds)}
			}),
			model: opusModel,
			want:  "allow||62|unmeasured|-",
		},
		{
			name: "gate: an unreadable aggregate does not refuse (the 5h arms still apply), and does not claim the lane is free",
			cache: func(now int64) string {
				return fmt.Sprintf(`{"five_hour":%s,"fetched_at":%d,"spend":%s}`,
					reference.Window(now, "5.0", reference.HealthyFiveHourResetSeconds), reference.MillisAgo(now, 0), reference.SpendAtLimit)
			},
			model: opusModel,
			want:  "allow||62|unmeasured|-",
		},
	})
}

// The picker's table: a 5h refusal keeps its own state, and the spent line is a setting.
func TestGateOrdersItsTestsAndReadsTheSpentLine(t *testing.T) {
	runGateRows(t, []gateRow{
		{
			// 90% projects to 147, so the 5h test refuses; the Fable window is spent as well, with
			// no headroom, and without the ordering this would report the wall.
			name: "gate: a 5h refusal keeps its state when a window is also spent",
			cache: teamSeat(func(now int64) reference.TeamSeat {
				return reference.TeamSeat{FiveHourUtilization: "90.0", WeeklyScoped: spentFable(now), Spend: reference.SpendAtLimit}
			}),
			want: "refuse|gate-projected|147|unmeasured|-",
		},
		{
			name: "gate: CLAUDE_PICK_WEEK_SPENT=oops refuses rather than defaulting to 100, naming the variable and the value",
			cache: teamSeat(func(now int64) reference.TeamSeat {
				return reference.TeamSeat{WeeklyScoped: spentFable(now), Spend: reference.SpendWithRoom}
			}),
			variables:  map[string]string{tuning.WeekSpentVariable: "oops"},
			want:       "refuse|gate-misconfigured|62|unmeasured|-",
			wantReason: "CLAUDE_PICK_WEEK_SPENT must be a non-negative integer (percent of the weekly window), got 'oops'; refusing rather than guessing a threshold",
		},
		{
			// At 50 the healthy 40% aggregate is still not spent, while a model window at 60 is.
			name: "gate: CLAUDE_PICK_WEEK_SPENT=50 walls a model window at 60",
			cache: teamSeat(func(now int64) reference.TeamSeat {
				return reference.TeamSeat{
					WeeklyScoped: reference.FableWindows(now, "60.0", healthyWindowResetSeconds),
					Spend:        reference.SpendAtLimit,
				}
			}),
			variables: map[string]string{tuning.WeekSpentVariable: "50"},
			want:      "refuse|gate-spend-wall|62|unmeasured|7d fable/60/live",
			reasonHas: []string{"at or past CLAUDE_PICK_WEEK_SPENT=50%"},
		},
		{
			// Measured on the zsh picker, 2026-12-04, as are the two rows after it. A spent line that
			// cannot be read is reached only once every 5h test has passed.
			name: "a spent line that is not a number does not hide a 5h refusal",
			cache: teamSeat(func(int64) reference.TeamSeat {
				return reference.TeamSeat{FiveHourUtilization: "90.0"}
			}),
			variables: map[string]string{tuning.WeekSpentVariable: "oops"},
			want:      "refuse|gate-projected|147|unmeasured|-",
		},
		{
			name: "a spent line of 0 makes the healthy aggregate a spent window, and with no spend read it is unmeasured",
			cache: teamSeat(func(int64) reference.TeamSeat {
				return reference.TeamSeat{}
			}),
			variables: map[string]string{tuning.WeekSpentVariable: "0"},
			model:     opusModel,
			want:      "refuse|gate-unmeasured|62|unmeasured|aggregate/40/live",
			reasonHas: []string{"at or past CLAUDE_PICK_WEEK_SPENT=0%, and the seat's spend headroom cannot be read"},
		},
		{
			name: "a seat with spend disabled and no amounts is a wall with no amounts quoted",
			cache: teamSeat(func(now int64) reference.TeamSeat {
				return reference.TeamSeat{WeeklyScoped: spentFable(now), Spend: `{"enabled":false}`}
			}),
			want:      "refuse|gate-spend-wall|62|unmeasured|7d fable/100/live",
			reasonHas: []string{"and the seat has no spend limit configured (a Max seat) and a spent per-model window is MEASURED to refuse its model (2026-12-02)"},
		},
	})
}

// A refusal on a weekly window quotes the window's reset in UTC, whatever zone it was written in and
// whatever zone the machine is in: a reason is read from other machines, beside JSON that is UTC.
func TestGateQuotesAWindowsResetInUTC(t *testing.T) {
	scene := newGateScene(t)
	seat := reference.TeamSeat{WeeklyScoped: spentFable(scene.now), Spend: reference.SpendAtLimit}
	scene.seat(t, "a1", seat.Cache(scene.now))

	decision := scene.decide("a1", laneModel)
	resetsAt := instant.UTCText(scene.now + healthyWindowResetSeconds)
	want := fmt.Sprintf("a1's 7d fable window is 100%% used (resets %s), at or past CLAUDE_PICK_WEEK_SPENT=100%%, and the seat has no spend headroom left (%s)",
		resetsAt, scene.facts("a1", laneModel).SpendText)
	if decision.Reason != want {
		t.Errorf("reason:\n got %s\nwant %s", decision.Reason, want)
	}
	if decision.Window == nil || !decision.Window.ResetsAtEpoch.IsMeasured() || decision.Window.ResetsAtEpoch.Value != scene.now+healthyWindowResetSeconds {
		t.Errorf("the window reported is %+v, want one resetting at %d", decision.Window, scene.now+healthyWindowResetSeconds)
	}
}

// The picker's canary fixture, "...and that run really was the wall". A string shaped like a
// credential sits inside the window object and inside the spend block, which is where a careless
// print of either would pick it up. The seat must still read as the wall, quoting the window and
// the spend, and what it quotes must not hold the planted string.
func TestMembersNothingReadsChangeNoAnswerAndAreNotQuoted(t *testing.T) {
	const canaryWindowResetSeconds = 216000
	canary := reference.FakeCredentialCanary()
	scene := newGateScene(t)
	scene.seat(t, "a1", reference.TeamSeat{
		WeeklyScoped: fmt.Sprintf(`[{"label":%q,"utilization":100.0,"resets_at":%q,"token":%q}]`,
			fableLabel, reference.ISOAfter(scene.now, canaryWindowResetSeconds), canary),
		Spend: fmt.Sprintf(`{"enabled":true,"used":275.23,"limit":275.0,"token":%q}`, canary),
	}.Cache(scene.now))

	decision := scene.decide("a1", laneModel)
	if got, want := summaryOf(decision), "refuse|gate-spend-wall|62|unmeasured|7d fable/100/live"; got != want {
		t.Errorf("the planted seat reads as %s, want the wall: %s", got, want)
	}
	for _, quoted := range []string{"a1's 7d fable window is 100% used", "275.23"} {
		if !strings.Contains(decision.Reason, quoted) {
			t.Errorf("the reason does not quote %q, so the fixture never reached the fields beside the canary: %q", quoted, decision.Reason)
		}
	}
	if strings.Contains(decision.Reason, canary) || strings.Contains(fmt.Sprintf("%+v", decision), canary) {
		t.Errorf("the planted string came out in the decision: %+v", decision)
	}
}
