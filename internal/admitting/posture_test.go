package admitting

import (
	"strings"
	"testing"

	"github.com/ZviBaratz/seat-usher/internal/judge"
	"github.com/ZviBaratz/seat-usher/internal/ordering"
	"github.com/ZviBaratz/seat-usher/internal/reference"
	"github.com/ZviBaratz/seat-usher/internal/tuning"
)

// postureRow is one seat that the ranker and the gate both judge, with what each says about it.
//
// The two read the same facts. The ranker orders seats for any session, so it is tolerant: it does
// not refuse a seat for what it could not read. The gate decides whether a lane may run unwatched,
// so it is strict: it refuses what it cannot measure.
type postureRow struct {
	name string
	// cache builds the seat's usage cache, and ageSeconds is how long ago its file was written.
	cache      func(now int64) string
	ageSeconds int64
	// isQuarantined puts the seat on clauth's quarantine list.
	isQuarantined bool
	// model is the session's model, for both. Empty is the usual Fable lane.
	model     string
	variables map[string]string

	// wantRanker is the ranker's class for the seat, with its reason, and wantModelWindow its
	// verdict on the model's own window, where the row is about that.
	wantRanker      string
	wantModelWindow string
	// wantRankerWeek is the aggregate week's figure as the ranker counts it, where the row is about
	// that. The pick demotes a seat whose class is eligible and whose week counts as spent, and
	// leaves alone one whose week reads as unknown.
	wantRankerWeek string
	// wantIgnoredWeekSpent is the spent-line setting the ranker set aside, which the pick's warning
	// names, where the row is about that.
	wantIgnoredWeekSpent string

	// wantGate is the gate's verdict and the state it refuses under. gateReasonHas are the words
	// its refusal must hold: its cause. Many rows refuse under one state, each for a different
	// cause, so a refusal that drifted from one cause to another would otherwise pass.
	wantGate      string
	gateReasonHas []string
	// wantGateWindow is the weekly window the gate's answer rests on, as "name/utilization/state",
	// and wantGateBilling is what the lane would bill, where the row is about either.
	wantGateWindow  string
	wantGateBilling string

	// evidence is where the picker's record decides the row, and on what. "record" is the picker's
	// decision record, docs/CLAUDE_ACCOUNT_PICKER.md in the dotfiles, by section; "table" is a
	// comment in its acceptance table, scripts/test-claude-pick.sh; "script" is a comment in
	// scripts/claude-pick or in the picker's functions. Words inside quotation marks are the
	// source's own, less its markup.
	evidence string
}

// rowDoesNotAsk is the value of an optional expectation that a row leaves out.
const rowDoesNotAsk = ""

// refusalPrefix opens the gate's side of a row that expects a refusal.
const refusalPrefix = "refuse|"

// Seats the rows share with the picker's own table.
const (
	// underTheLinePercent is a week well under the spent line. The picker's row about a spent-line
	// setting that is not a number uses it: read as 0, the setting would put this week past the line.
	underTheLinePercent = "17.0"
	// undatedSpentWeek is an aggregate week at 100% that names no reset.
	undatedSpentWeek = `{"utilization":100.0}`
	// twoMinutesInSeconds is the age of a reading both postures believe at their defaults.
	twoMinutesInSeconds = 120
	// anUnusableSetting is a word where a setting wants a number.
	anUnusableSetting = "oops"
)

// lapsedWeek is an aggregate week at 100% whose reset was an hour ago.
func lapsedWeek(now int64) string {
	return reference.Window(now, spentPercent, lapsedResetSeconds)
}

// runPostureRows runs each row through both postures.
func runPostureRows(t *testing.T, rows []postureRow) {
	t.Helper()
	const profile = "a1"
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			if strings.TrimSpace(row.evidence) == "" {
				t.Fatalf("the row cites no evidence; every row of this table rests on something written down")
			}
			isRefusalExpected := strings.HasPrefix(row.wantGate, refusalPrefix)
			if isRefusalExpected != (len(row.gateReasonHas) > 0) {
				t.Fatalf("a row whose gate refuses names the cause of the refusal, and a row whose gate admits names none")
			}
			scene := newGateScene(t)
			scene.agedSeat(t, profile, row.cache(scene.now), row.ageSeconds)
			if row.isQuarantined {
				scene.home.Quarantine(t, profile)
			}
			scene.variables = row.variables
			model := orUsual(row.model, laneModel)
			checkRankerPosture(t, row, scene.facts(profile, model), tuning.RankerFrom(scene.lookup))
			checkGatePosture(t, row, scene.decide(profile, model))
		})
	}
}

// checkRankerPosture compares what the ranker says about a row's seat with what the row expects.
func checkRankerPosture(t *testing.T, row postureRow, facts judge.Facts, ranker tuning.Ranker) {
	t.Helper()
	if got := ordering.Classify(facts, ranker).String(); got != row.wantRanker {
		t.Errorf("the ranker says %q, want %q", got, row.wantRanker)
	}
	if row.wantModelWindow != rowDoesNotAsk {
		if got := ordering.JudgeModelWindow(facts, ranker).Kind.String(); got != row.wantModelWindow {
			t.Errorf("the ranker's verdict on the model's window is %q, want %q", got, row.wantModelWindow)
		}
	}
	if row.wantRankerWeek != rowDoesNotAsk {
		if got := facts.Week.Utilization.Text(); got != row.wantRankerWeek {
			t.Errorf("the ranker counts the week as %q, want %q", got, row.wantRankerWeek)
		}
	}
	if row.wantIgnoredWeekSpent != rowDoesNotAsk {
		if ranker.IgnoredWeekSpent != row.wantIgnoredWeekSpent || ranker.WeekSpentPercent != tuning.DefaultWeekSpentPercent {
			t.Errorf("the ranker's spent line is %d with %q set aside, want the default %d with %q set aside",
				ranker.WeekSpentPercent, ranker.IgnoredWeekSpent, tuning.DefaultWeekSpentPercent, row.wantIgnoredWeekSpent)
		}
	}
}

// checkGatePosture compares what the gate says about a row's seat with what the row expects.
func checkGatePosture(t *testing.T, row postureRow, decision Decision) {
	t.Helper()
	if got := decision.Verdict.String() + "|" + decision.State; got != row.wantGate {
		t.Errorf("the gate says %q, want %q (reason: %s)", got, row.wantGate, decision.Reason)
	}
	for _, words := range row.gateReasonHas {
		if !strings.Contains(decision.Reason, words) {
			t.Errorf("the gate's reason does not say %q: %s", words, decision.Reason)
		}
	}
	if row.wantGateWindow != rowDoesNotAsk {
		if got := windowSummary(decision.Window); got != row.wantGateWindow {
			t.Errorf("the gate's answer rests on the window %q, want %q", got, row.wantGateWindow)
		}
	}
	if row.wantGateBilling != rowDoesNotAsk {
		if got := billingWord(decision.Billing); got != row.wantGateBilling {
			t.Errorf("the gate says the lane bills %q, want %q", got, row.wantGateBilling)
		}
	}
}

// The places where the gate and the ranker decide differently, on purpose. Each row is one seat,
// what each posture says about it, and the evidence for each half of the difference.
//
// This table is the list. A new difference between the two belongs here with its evidence, and a
// row here fails when either posture moves.
func TestWhereTheGateAndTheRankerDifferOnPurpose(t *testing.T) {
	runPostureRows(t, []postureRow{
		{
			name:          "how old a reading is believed: a thousand seconds is fresh to the ranker and stale to the gate",
			cache:         plainSeat("30", farFutureInstant),
			ageSeconds:    1000,
			wantRanker:    "eligible",
			wantGate:      "refuse|gate-unmeasured",
			gateReasonHas: []string{"is 1000s old, past CLAUDE_PICK_CACHE_MAX_AGE=600s"},
			evidence: `One variable, CLAUDE_PICK_CACHE_MAX_AGE, read with two defaults: 3600 s and 600 s.
				record, "The smart account picker": 3600 stays "so that a daemon outage degrades the ranking
				rather than blanking it: at 900 s every profile would read unknown for most of such an outage".
				table, "a STALE reading is unmeasured": the gate allowed a lane on a three-hour-old file, and
				"two profiles went 7% -> 100% in forty minutes"; its ranked-path row pins a 1000 s reading as
				eligible to the ranker and refused by the gate.`,
		},
		{
			name:          "no reading at all: ranked last and still there to be picked, and refused by the gate",
			cache:         fixedCache(reference.NoUsageCache),
			wantRanker:    "unknown:no usage reading",
			wantGate:      "refuse|gate-unmeasured",
			gateReasonHas: []string{"has no measured 5h window"},
			evidence: `record, "The smart account picker": "unknown ranks after every measured candidate but is
				still chosen when nothing else remains".
				table, "gate rows": an unmeasured window refuses too, because unknown "must never read as
				room".`,
		},
		{
			name:          "a 5h window that has rolled: kept by the ranker, refused by the gate",
			cache:         plainSeat("30", farPastInstant),
			wantRanker:    "eligible",
			wantGate:      "refuse|gate-unmeasured",
			gateReasonHas: []string{"is for a window that reset at", "a rolled window is an unmeasured one"},
			evidence: `record, "The smart account picker", "A negative r5 earns no bonus": the cached figure
				"belongs to the previous window and is an upper bound on the true one — pessimistic, therefore
				safe — so the reading is kept and only the bonus is dropped".
				table, "a window that has ROLLED is unmeasured": a touched file made a stale reading pass, and
				"this is a safety gate": the number describes a window that no longer exists.`,
		},
		{
			name:          "a 5h figure above zero with no reset: fine to the ranker, refused by the gate",
			cache:         plainSeat("30", noResetKey),
			wantRanker:    "eligible",
			wantGate:      "refuse|gate-unmeasured",
			gateReasonHas: []string{"with no readable reset instant"},
			evidence: `script, the ranker: its class never reads the 5h reset, and its score gives an unknown
				one no bonus, which "is also the conservative reading". The record's sentence that an absent
				reset is the common case is about a window at exactly zero, the row among the agreements.
				script, the gate: "The age test dates the READING, never the WINDOW it describes, so a reading
				with no reset is a reading of unknown currency: unmeasured, never optimistic." Exactly zero is
				exempt, and the two agree there.`,
		},
		{
			name:          "the projection: a seat under the ranker's 5h wall that the lane would carry past the cap",
			cache:         plainSeat("40", farFutureInstant),
			wantRanker:    "eligible",
			wantGate:      "refuse|gate-projected",
			gateReasonHas: []string{"projects to 97% of its 5h window"},
			evidence: `The ranker asks where the seat is now, against a wall at 97%. The gate asks where it will be
				when the lane ends: now plus the lane's rate times its length, against a cap of 95%.
				record, "Ranking by the session's model": a projected refusal "needs a lane length the ranker
				does not have; that is the gate's job".
				table, "gate rows": the default rate, 115 points an hour, is "the worst rate measured
				2026-09-16"; a lane started at 40% ends at 97%.`,
		},
		{
			name: "a spent-line setting that is not a number: the ranker falls back and says so, the gate refuses",
			cache: teamSeat(func(now int64) reference.TeamSeat {
				return reference.TeamSeat{
					SevenDay: reference.Window(now, underTheLinePercent, spentWeekResetSeconds),
					Spend:    reference.SpendAtLimit,
				}
			}),
			variables:            map[string]string{tuning.WeekSpentVariable: anUnusableSetting},
			wantRanker:           "eligible",
			wantIgnoredWeekSpent: anUnusableSetting,
			wantGate:             "refuse|gate-misconfigured",
			gateReasonHas:        []string{"CLAUDE_PICK_WEEK_SPENT must be a non-negative integer", "got 'oops'"},
			evidence: `The seat is the picker's own for this row: a week at 17% with no spend headroom, which a
				spent line read as 0 puts behind the wall.
				script, the ranker's reading of CLAUDE_PICK_WEEK_SPENT: the word once read as 0, and one typo
				"became a machine-wide refusal"; "AN UNUSABLE VALUE FALLS BACK TO THE DEFAULT rather than
				refusing", because "missing or broken data must not escalate to a refusal".
				record, "The gate and the model's own window": the same value "refuses as gate-misconfigured,
				naming the variable and the value — beyond the spec, on the gate's existing rule that a bad
				tuning value is never a silent default".
				table, "a tuning value that does not parse REFUSES": a rate read as 0 allowed a lane at 90%.`,
		},
		{
			name: "a spent model window that lapsed, on a reading with no fetch stamp: clear to the ranker, undated to the gate",
			cache: teamSeat(func(now int64) reference.TeamSeat {
				return reference.TeamSeat{WeeklyScoped: lapsedFable(now), Spend: reference.SpendAtLimit, OmitFetchedAt: true}
			}),
			wantRanker:      "eligible",
			wantModelWindow: "clear",
			wantGate:        "refuse|gate-unmeasured",
			gateReasonHas:   []string{"7d fable window is 100% used", "its reset cannot be dated"},
			wantGateWindow:  "7d fable/100/undated",
			evidence: `record, "Ranking by the session's model": "A lapsed window needs no fetched_at here, unlike in
				the gate: that is the ranker's own rule for the aggregate week."
				record, "The gate and the model's own window", "A lapse needs a real clock": with only the
				file's time the window is undated and refuses, because a rewrite that touched the plan alone
				keeps a cache fresh "while the window lapsed and refilled".`,
		},
		{
			name: "a live spent model window on a seat whose spend cannot be read: kept as billing by the ranker, refused by the gate",
			cache: teamSeat(func(now int64) reference.TeamSeat {
				return reference.TeamSeat{WeeklyScoped: spentFable(now), Spend: reference.NoSpendBlock}
			}),
			wantRanker:      "eligible",
			wantModelWindow: "billing",
			wantGate:        "refuse|gate-unmeasured",
			gateReasonHas:   []string{"7d fable window is 100% used", "the seat's spend headroom cannot be read"},
			evidence: `record, "Ranking by the session's model": billing is "live and spent, spend headroom or
				unknown", and the seat is "demoted to weekly-spent, with a warning naming the window"; "the
				ranker never turns missing data into a refusal".
				record, "The gate and the model's own window": spend unknown on a live spent window is
				"refuse gate-unmeasured"; "The gate is never optimistic".`,
		},
		{
			name: "a live spent week on a seat whose spend cannot be read: still counted and ranked by the ranker, refused by the gate",
			cache: teamSeat(func(now int64) reference.TeamSeat {
				return reference.TeamSeat{SevenDay: spentWeek(now), Spend: reference.NoSpendBlock}
			}),
			model:          opusModel,
			wantRanker:     "eligible",
			wantRankerWeek: "100",
			wantGate:       "refuse|gate-unmeasured",
			gateReasonHas:  []string{"aggregate weekly window is 100% used", "the seat's spend headroom cannot be read"},
			evidence: `record, "The smart account picker": the weekly-spent tier "holds only the seats that can
				still serve, i.e. spend headroom (it bills) and spend unknown (it may)"; it "demotes and never
				refuses".
				record, "The gate and the model's own window": the same table row, "refuse gate-unmeasured".`,
		},
		{
			name: "a model window whose utilization cannot be read: ranked last by the ranker, refused by the gate",
			cache: teamSeat(func(now int64) reference.TeamSeat {
				return reference.TeamSeat{WeeklyScoped: reference.FableWindows(now, `"x"`, healthyWindowResetSeconds), Spend: reference.SpendWithRoom}
			}),
			wantRanker:      "unknown:7d fable window's utilization cannot be read",
			wantModelWindow: "unmeasured",
			wantGate:        "refuse|gate-unmeasured",
			gateReasonHas:   []string{"7d fable window governs the lane and its utilization cannot be read"},
			evidence: `record, "Ranking by the session's model": unmeasured is "unknown — ranked after every measured
				seat, never refused".
				record, "The gate and the model's own window", "Unreadable data refuses": "A governing window
				whose utilization is not a number refuses as gate-unmeasured".`,
		},
		{
			name: "a spent model window with no reset: ranked last by the ranker, refused by the gate",
			cache: teamSeat(func(int64) reference.TeamSeat {
				return reference.TeamSeat{WeeklyScoped: reference.UndatedFableWindows(spentPercent), Spend: reference.SpendAtLimit}
			}),
			wantRanker:      "unknown:7d fable window 100% used with no readable reset",
			wantModelWindow: "unmeasured",
			wantGate:        "refuse|gate-unmeasured",
			gateReasonHas:   []string{"7d fable window is 100% used", "its reset cannot be dated"},
			wantGateWindow:  "7d fable/100/undated",
			evidence: `record, "Ranking by the session's model": "a spent window with no readable reset" is
				unmeasured, "ranked after every measured seat, never refused".
				record, "The gate and the model's own window", "Unreadable data refuses": so does a spent
				window "with no resets_at at all", in the state undated.`,
		},
		{
			name: "a spent week that names no reset, with nothing to bill past it: a wall to the ranker, undated to the gate",
			cache: teamSeat(func(int64) reference.TeamSeat {
				return reference.TeamSeat{Spend: reference.SpendAtLimit, SevenDay: undatedSpentWeek}
			}),
			model:          opusModel,
			wantRanker:     "exhausted:weekly window 100% used and no spend headroom",
			wantRankerWeek: "100",
			wantGate:       "refuse|gate-unmeasured",
			gateReasonHas:  []string{"aggregate weekly window is 100% used", "its reset cannot be dated"},
			wantGateWindow: "aggregate/100/undated",
			evidence: `script, the ranker's reading of the week: "An ABSENT reset is not a lapse — clauth omits
				resets_at only on an unstarted window, and un-demoting a seat on missing data would be
				optimism", so the figure still counts.
				script, the reset a refusal quotes: "Whether the wall APPLIES and whether its reset can be
				DATED are two questions"; the wall is "Decided WITHOUT reference to whether its reset can be
				dated", and this seat is named as "Reachable at the default configuration".
				record, "The gate and the model's own window", "Unreadable data refuses": a spent window with
				no reset at all is undated, "for the aggregate too, which the metrics layer keeps at its
				number when the reset is absent, since an absent reset is not a lapse".`,
		},
		{
			name: "a spent week that names no reset, on a seat that can still bill: still counted by the ranker, undated to the gate",
			cache: teamSeat(func(int64) reference.TeamSeat {
				return reference.TeamSeat{Spend: reference.SpendWithRoom, SevenDay: undatedSpentWeek}
			}),
			model:          opusModel,
			wantRanker:     "eligible",
			wantRankerWeek: "100",
			wantGate:       "refuse|gate-unmeasured",
			gateReasonHas:  []string{"aggregate weekly window is 100% used", "its reset cannot be dated"},
			wantGateWindow: "aggregate/100/undated",
			evidence: `table, "metrics: absent is its own state", the row "an ABSENT weekly reset is not a lapse":
				"ABSENT is not lapsed: clauth omits resets_at on an unstarted window, and un-demoting on
				missing data is optimism". The week counts as spent, so the pick demotes the seat.
				record, "The gate and the model's own window", "Unreadable data refuses": the sentence of the
				row above. The gate's test for an undated window reads no spend, so headroom does not help.`,
		},
		{
			name: "a seat behind its week's wall and its model's wall: the ranker names the week, the gate the lane's own window",
			cache: teamSeat(func(now int64) reference.TeamSeat {
				return reference.TeamSeat{WeeklyScoped: spentFable(now), SevenDay: spentWeek(now), Spend: reference.SpendAtLimit}
			}),
			wantRanker:      "exhausted:weekly window 100% used and no spend headroom",
			wantModelWindow: "wall",
			wantGate:        "refuse|gate-spend-wall",
			gateReasonHas:   []string{"a1's 7d fable window is 100% used", "the seat has no spend headroom left"},
			wantGateWindow:  "7d fable/100/live",
			evidence: `record, "Ranking by the session's model": "A seat behind both the aggregate wall and the
				model's wall reports the week, the longer and seat-wide of the two."
				record, "The gate and the model's own window", "Which window governs a lane": "The aggregate
				is evaluated after the model windows, so on a tie the lane's own window is the one reported."`,
		},
		{
			name: "a quarantined seat: never ranked, and admitted by the gate on its windows when a caller pins it",
			cache: teamSeat(func(int64) reference.TeamSeat {
				return reference.TeamSeat{Spend: reference.SpendWithRoom}
			}),
			isQuarantined: true,
			wantRanker:    "excluded:auth broken — clauth login a1",
			wantGate:      "allow|",
			evidence: `record, "The smart account picker", "A pin overrides the ranking": when the named account is
				"exhausted or excluded (clauth's own quarantine) that is one stderr line and a warnings[]
				entry, never an exit code".
				script, the gate: "A pinned seat (--profile) still goes through the gate — it is the one thing
				a pin does not override, because the gate is about the window, not the choice." The rule is
				stated; the picker's table has no row for a quarantined seat that is pinned and gated.`,
		},
	})
}

// The places where the two must agree. Most were apart once, or wrong together, and were brought
// together by a measurement, a review or a failure in use; one was never apart. To agree is to
// give the seat the same name (a wall, usable, unmeasured, room, clear), and not always to do the
// same with it: a seat both call unmeasured is still ranked, last, and still refused by the gate.
// A row here fails when either posture drifts from the other's name again.
func TestWhereTheGateAndTheRankerMustAgree(t *testing.T) {
	runPostureRows(t, []postureRow{
		{
			name: "a spent week on a seat with no spend limit is a wall to both",
			cache: teamSeat(func(now int64) reference.TeamSeat {
				return reference.TeamSeat{SevenDay: spentWeek(now), Spend: reference.SpendOff}
			}),
			model:         opusModel,
			wantRanker:    "exhausted:weekly window 100% used and no spend limit configured",
			wantGate:      "refuse|gate-spend-wall",
			gateReasonHas: []string{"aggregate weekly window is 100% used", "the seat has no spend limit configured"},
			evidence: `record, "The gate and the model's own window": "2026-09-27 settles it, and the asymmetry is
				retired. The gate's refusal was right; what was wrong was calling it unmeasured and letting the
				ranker disagree." Measured that day: a Max seat with its week at 100 and spend disabled refused
				every model.`,
		},
		{
			name: "a spent model window on a seat with no spend limit is a wall to both",
			cache: teamSeat(func(now int64) reference.TeamSeat {
				return reference.TeamSeat{WeeklyScoped: spentFable(now), Spend: reference.SpendOff}
			}),
			wantRanker:      "exhausted:7d fable window 100% used and no spend limit configured",
			wantModelWindow: "wall",
			wantGate:        "refuse|gate-spend-wall",
			gateReasonHas:   []string{"7d fable window is 100% used", "the seat has no spend limit configured"},
			evidence: `table, "a plan with no 5h limit": measured 2026-12-02 on a Max seat whose week was at 68 and
				whose Fable window was at 100, one prompt on that model came back "You've hit your Fable
				limit". "So disabled walls a live spent per-model window the way none does, in the ranker and
				in the gate alike." The measurement itself is in the record, "A plan with no 5h limit".`,
		},
		{
			name: "a spent model window on a seat with no headroom left is a wall to both",
			cache: teamSeat(func(now int64) reference.TeamSeat {
				return reference.TeamSeat{WeeklyScoped: spentFable(now), Spend: reference.SpendAtLimit}
			}),
			wantRanker:      "exhausted:7d fable window 100% used and no spend headroom",
			wantModelWindow: "wall",
			wantGate:        "refuse|gate-spend-wall",
			gateReasonHas:   []string{"7d fable window is 100% used", "the seat has no spend headroom left"},
			evidence: `record, "Ranking by the session's model": a session was handed such a seat in use, because
				the ranker read the aggregate week alone, "so the seat ranked first", and the gate then
				refused it; none "walls, which is the gate's headroom rule".`,
		},
		{
			name: "a spent window that only bills is usable to both",
			cache: teamSeat(func(now int64) reference.TeamSeat {
				return reference.TeamSeat{WeeklyScoped: spentFable(now), Spend: reference.SpendWithRoom}
			}),
			wantRanker:      "eligible",
			wantModelWindow: "billing",
			wantGate:        "allow|",
			wantGateBilling: "credits",
			evidence: `record, "The gate and the model's own window": headroom is "allow, bills_credits: true"; a
				spent window "is a wall only where the seat cannot bill past it". The ranker demotes the seat
				to weekly-spent and still picks it. The two were never apart on this seat.`,
		},
		{
			name:       "a seat with no 5h limit and a week under its line is measured to both",
			cache:      maxSeat(reference.MaxSeat{Week: "65.0"}),
			wantRanker: "eligible",
			wantGate:   "allow|",
			evidence: `table, "a plan with no 5h limit": such a seat "has no 5h window to project, so the reading's
				age and its weekly windows decide". Until then the gate refused every one as unmeasured, and
				a caller "asked again without --gate to get past it"; the record, "A plan with no 5h limit",
				says the ranker called the same seat unknown. Both were wrong together.`,
		},
		{
			name:          "a seat with no 5h limit and no weekly window that governs the session is unmeasured to both",
			cache:         func(now int64) string { return reference.ScopedOnlySeatCache(now, "65.0") },
			model:         opusModel,
			wantRanker:    "unknown:no 5h limit and no weekly window governs claude-opus-5",
			wantGate:      "refuse|gate-unmeasured",
			gateReasonHas: []string{"has no 5h limit and no weekly window governing the lane"},
			evidence: `table, "a plan with no 5h limit": "Ranking it as the seat with the most room, or admitting it
				at the gate, would be picking on no data." Found by an independent review, with both sides
				wrong together.`,
		},
		{
			name:       "a seat with no 5h limit whose week has rolled over has room to both",
			cache:      maxSeatWithOnlyAWeek("100.0", -600),
			model:      opusModel,
			wantRanker: "eligible",
			wantGate:   "allow|",
			evidence: `table, "a plan with no 5h limit", "A LAPSED AGGREGATE STILL GOVERNS": "When the two disagreed,
				a gated ranked call picked this seat and then refused it, with an admissible Team seat in the
				pool".`,
		},
		{
			name:          "a seat with no 5h limit whose week cannot be read, its reset still ahead, is unmeasured to both",
			cache:         maxSeatWithOnlyAWeek("null", healthyWindowResetSeconds),
			model:         opusModel,
			wantRanker:    "unknown:no 5h limit and no weekly window governs claude-opus-5",
			wantGate:      "refuse|gate-unmeasured",
			gateReasonHas: []string{"has no 5h limit and no weekly window governing the lane"},
			evidence: `table, "a plan with no 5h limit": "Only a PAST reset is a lapse. An unreadable aggregate whose
				reset is still ahead has measured nothing, in the ranker and at the gate alike." It is the
				sign of the lapse test that the row above rests on.`,
		},
		{
			name:       "a 5h reading of exactly zero with no reset is fine to both",
			cache:      plainSeat("0", noResetKey),
			wantRanker: "eligible",
			wantGate:   "allow|",
			evidence: `script, the gate, "EXCEPT AT EXACTLY ZERO": clauth omits the reset precisely where a window
				has not started, so the gate's refusal "fired on every FRESH seat and on no other kind", and
				became a hard block once a lane had exactly one seat. Zero "reads the same in any window".`,
		},
		{
			name: "a spent window of another model governs neither: the seat is usable to both",
			cache: teamSeat(func(now int64) reference.TeamSeat {
				return reference.TeamSeat{WeeklyScoped: spentFable(now), Spend: reference.SpendAtLimit}
			}),
			model:           opusModel,
			wantRanker:      "eligible",
			wantModelWindow: "none",
			wantGate:        "allow|",
			evidence: `table, "model window: the label rule and the decode, shared": the gate and the ranker "must
				agree on which per-model window governs a model". Its rows: an Opus lane on a Fable-spent seat
				is allowed, and the same seat's class is eligible for a model the window does not govern.`,
		},
		{
			name: "a week that has lapsed, on a seat with a 5h limit, is clear to both, fetch stamp or not",
			cache: teamSeat(func(now int64) reference.TeamSeat {
				return reference.TeamSeat{SevenDay: lapsedWeek(now), Spend: reference.SpendAtLimit, OmitFetchedAt: true}
			}),
			model:          opusModel,
			wantRanker:     "eligible",
			wantRankerWeek: "unknown",
			wantGate:       "allow|",
			evidence: `record, "Weekly windows and the spend wall": "a lapsed week is unmeasured rather than spent",
				and it "never reaches the arm" that walls a spent one.
				record, "The gate and the model's own window", "The unreadable aggregate is not a candidate":
				"When uW is unknown the aggregate arm does not run: lapsed already allows". The gate asks a
				model's window for a fetch stamp before it believes a lapse, and asks the week for none.`,
		},
		{
			name: "a spent model window that lapsed, on a reading with a fetch stamp, is clear to both whatever the spend",
			cache: teamSeat(func(now int64) reference.TeamSeat {
				return reference.TeamSeat{WeeklyScoped: lapsedFable(now), Spend: reference.SpendAtLimit}
			}),
			wantRanker:      "eligible",
			wantModelWindow: "clear",
			wantGate:        "allow|",
			wantGateWindow:  "7d fable/100/lapsed",
			evidence: `record, "Ranking by the session's model": clear is "below the threshold, or lapsed (reset in
				the past)".
				record, "The gate and the model's own window": "A lapsed window (dated by fetched_at) allows
				whatever the spend". It is the agreeing half of the row about a lapse with no fetch stamp.`,
		},
	})
}

// The differences that have evidence on one side only. Each is today's behaviour, so it is kept; it
// is set apart from the first table because nothing written down says the other half was a decision.
func TestWhereTheGateAndTheRankerDifferWithEvidenceOnOneSideOnly(t *testing.T) {
	runPostureRows(t, []postureRow{
		{
			name:          "a reading whose age cannot be read: not stale to the ranker, refused by the gate",
			cache:         plainSeat("30", farFutureInstant),
			ageSeconds:    -3600,
			wantRanker:    "eligible",
			wantGate:      "refuse|gate-unmeasured",
			gateReasonHas: []string{"whose age cannot be read"},
			evidence: `script, the gate: an age that is not a plain number refuses, "rather than assuming it is
				current".
				Nothing written down says the ranker's half is a choice. Its class calls a reading stale only
				when it knows the age, and the record names that as a hazard wherever it comes up: of an
				unknown age, "the ranker never calls it stale", and a missing one reads as fresh, "so a stale
				reading would have been believed". The gate's own comment says "The ranker calls this unknown
				too", which the ranker's class does not do.`,
		},
		{
			name:          "an age limit that is not a number: every dated reading is stale to the ranker, and the gate refuses",
			cache:         plainSeat("30", farFutureInstant),
			ageSeconds:    twoMinutesInSeconds,
			variables:     map[string]string{tuning.CacheMaxAgeVariable: anUnusableSetting},
			wantRanker:    "unknown:usage reading is 120s old",
			wantGate:      "refuse|gate-misconfigured",
			gateReasonHas: []string{"CLAUDE_PICK_CACHE_MAX_AGE must be a non-negative integer", "got 'oops'"},
			evidence: `script, the gate, "EVERY TUNING VALUE IS VALIDATED BEFORE IT IS USED, AND A BAD ONE REFUSES":
				"NEVER a silent 0 and NEVER a fallback to the default"; the table pins this variable set to a
				word.
				Nothing written down covers the ranker's half. It reads the word as 0, so any reading with an
				age above zero is stale. Its note on the knobs it leaves unvalidated names the two exhaustion
				thresholds and not this one.`,
		},
		{
			name: "the week's hard line, armed: the ranker refuses at it whatever the spend, and the gate never reads it",
			cache: teamSeat(func(now int64) reference.TeamSeat {
				return reference.TeamSeat{SevenDay: spentWeek(now), Spend: reference.SpendWithRoom}
			}),
			model:           opusModel,
			variables:       map[string]string{tuning.WeekExhaustedVariable: "100"},
			wantRanker:      "exhausted:weekly window 100% used",
			wantRankerWeek:  "100",
			wantGate:        "allow|",
			wantGateBilling: "credits",
			evidence: `record, "The smart account picker": CLAUDE_PICK_WEEK_EXHAUSTED "stays as an inert knob
				defaulting to 101"; script, the ranker: it is kept "for whoever wants the strict behaviour
				back".
				Nothing written down says the gate leaves the knob unread on purpose. It reads the spent line
				alone, so it admits this seat, which bills.`,
		},
	})
}
