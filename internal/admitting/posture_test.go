package admitting

import (
	"strings"
	"testing"

	"github.com/ZviBaratz/seat-usher/internal/ordering"
	"github.com/ZviBaratz/seat-usher/internal/reference"
	"github.com/ZviBaratz/seat-usher/internal/tuning"
)

// postureRow is one seat that the ranker and the gate both judge, with what each says about it.
//
// The two read the same facts. The ranker orders seats for any session, so it is tolerant: it must
// never turn missing data into a refusal. The gate decides whether a lane may run unwatched, so it
// is strict: it refuses what it cannot measure.
type postureRow struct {
	name string
	// cache builds the seat's usage cache, and ageSeconds is how long ago its file was written.
	cache      func(now int64) string
	ageSeconds int64
	// model is the session's model, for both. Empty is the usual Fable lane.
	model     string
	variables map[string]string
	// wantRanker is the ranker's class for the seat, with its reason, and wantModelWindow its
	// verdict on the model's own window, where the row is about that.
	wantRanker      string
	wantModelWindow string
	// wantGate is the gate's verdict and the state it refuses under.
	wantGate string
	// evidence is where the picker's record decides the row, and on what. "record" is the picker's
	// decision record, docs/CLAUDE_ACCOUNT_PICKER.md in the dotfiles, by section; "table" is a
	// comment in its acceptance table, scripts/test-claude-pick.sh; "script" is a comment in
	// scripts/claude-pick or in the picker's functions.
	evidence string
}

// noModelWindowAsked is a row's wantModelWindow when the row is not about the model's window.
const noModelWindowAsked = ""

// runPostureRows runs each row through both postures.
func runPostureRows(t *testing.T, rows []postureRow) {
	t.Helper()
	const profile = "a1"
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			if strings.TrimSpace(row.evidence) == "" {
				t.Fatalf("the row cites no evidence; every row of this table rests on something written down")
			}
			scene := newGateScene(t)
			scene.agedSeat(t, profile, row.cache(scene.now), row.ageSeconds)
			scene.variables = row.variables
			model := orUsual(row.model, laneModel)
			facts := scene.facts(profile, model)
			ranker := tuning.RankerFrom(scene.lookup)

			if got := ordering.Classify(facts, ranker).String(); got != row.wantRanker {
				t.Errorf("the ranker says %q, want %q", got, row.wantRanker)
			}
			if row.wantModelWindow != noModelWindowAsked {
				if got := ordering.JudgeModelWindow(facts, ranker).Kind.String(); got != row.wantModelWindow {
					t.Errorf("the ranker's verdict on the model's window is %q, want %q", got, row.wantModelWindow)
				}
			}
			decision := scene.decide(profile, model)
			if got := decision.Verdict.String() + "|" + decision.State; got != row.wantGate {
				t.Errorf("the gate says %q, want %q (reason: %s)", got, row.wantGate, decision.Reason)
			}
		})
	}
}

// The places where the gate and the ranker decide differently, on purpose. Each row is one seat,
// what each posture says about it, and the evidence for the difference.
//
// This table is the list. A new difference between the two belongs here with its evidence, and a
// row here fails when either posture moves.
func TestWhereTheGateAndTheRankerDifferOnPurpose(t *testing.T) {
	runPostureRows(t, []postureRow{
		{
			name:       "how old a reading is believed: a thousand seconds is fresh to the ranker and stale to the gate",
			cache:      plainSeat("30", farFutureInstant),
			ageSeconds: 1000,
			wantRanker: "eligible",
			wantGate:   "refuse|gate-unmeasured",
			evidence: `One variable, CLAUDE_PICK_CACHE_MAX_AGE, read with two defaults: 3600 s and 600 s.
				record, "The smart account picker": 3600 stays "so that a daemon outage degrades the ranking
				rather than blanking it: at 900 s every profile would read unknown for most of such an outage".
				table, "a STALE reading is unmeasured": the gate allowed a lane on a three-hour-old file, and
				"two profiles went 7% -> 100% in forty minutes"; its ranked-path row pins a 1000 s reading as
				eligible to the ranker and refused by the gate.`,
		},
		{
			name:       "no reading at all: ranked last and still there to be picked, and refused by the gate",
			cache:      fixedCache(reference.NoUsageCache),
			wantRanker: "unknown:no usage reading",
			wantGate:   "refuse|gate-unmeasured",
			evidence: `record, "The smart account picker": "unknown ranks after every measured candidate but is
				still chosen when nothing else remains"; a human blocked by missing data is the worse outcome.
				table, "gate rows": "An unmeasured window refuses too: unknown must never read as room."`,
		},
		{
			name:       "a reading whose age cannot be read: not stale to the ranker, refused by the gate",
			cache:      plainSeat("30", farFutureInstant),
			ageSeconds: -3600,
			wantRanker: "eligible",
			wantGate:   "refuse|gate-unmeasured",
			evidence: `script, the ranker's class: a reading is stale only when its age is known and past the
				limit, so an age that cannot be read is not held against the seat.
				script, the gate: an age that is not a plain number refuses, "rather than assuming it is
				current"; the freshness test is the one thing the gate's other tests rest on.`,
		},
		{
			name:       "a 5h window that has rolled: kept by the ranker, refused by the gate",
			cache:      plainSeat("30", farPastInstant),
			wantRanker: "eligible",
			wantGate:   "refuse|gate-unmeasured",
			evidence: `record, "The smart account picker", "A negative r5 earns no bonus": the cached figure
				"belongs to the previous window and is an upper bound on the true one — pessimistic, therefore
				safe — so the reading is kept and only the bonus is dropped".
				table, "a window that has ROLLED is unmeasured": a touched file made a stale reading pass, and
				"this is a safety gate": the number describes a window that no longer exists.`,
		},
		{
			name:       "a 5h figure above zero with no reset: fine to the ranker, refused by the gate",
			cache:      plainSeat("30", noResetKey),
			wantRanker: "eligible",
			wantGate:   "refuse|gate-unmeasured",
			evidence: `record, "The smart account picker": the 5h reset "can be absent — measured on three of five
				profiles", so the ranker treats "no reset instant" as the common case.
				script, the gate: "The age test dates the READING, never the WINDOW it describes, so a reading
				with no reset is a reading of unknown currency: unmeasured, never optimistic." Exactly zero is
				exempt, and the two agree there: see the table of agreements.`,
		},
		{
			name:       "the projection: a seat under the ranker's 5h wall that the lane would carry past the cap",
			cache:      plainSeat("40", farFutureInstant),
			wantRanker: "eligible",
			wantGate:   "refuse|gate-projected",
			evidence: `The ranker asks where the seat is now, against a wall at 97%. The gate asks where it will be
				when the lane ends: now plus the lane's rate times its length, against a cap of 95%.
				table, "gate rows": the default rate, 115 points an hour, is "the worst rate measured
				2026-09-16", 19 points in ten minutes; a lane started at 40% ends at 97%.`,
		},
		{
			name:       "a spent-line setting that is not a number: the ranker falls back and says so, the gate refuses",
			cache:      teamSeat(func(int64) reference.TeamSeat { return reference.TeamSeat{Spend: reference.SpendWithRoom} }),
			variables:  map[string]string{tuning.WeekSpentVariable: "oops"},
			wantRanker: "eligible",
			wantGate:   "refuse|gate-misconfigured",
			evidence: `script, the ranker's reading of CLAUDE_PICK_WEEK_SPENT: the word once read as 0 and "one typo
				became a machine-wide refusal"; "an unusable value falls back to the default rather than
				refusing ... missing or broken data must not escalate to a refusal".
				record, "The gate and the model's own window": the same value "refuses as gate-misconfigured,
				naming the variable and the value ... on the gate's existing rule that a bad tuning value is
				never a silent default".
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
			evidence: `record, "Ranking by the session's model": "A lapsed window needs no fetched_at here, unlike in
				the gate: that is the ranker's own rule for the aggregate week."
				record, "The gate and the model's own window", "A lapse needs a real clock": with only the
				file's time a window is undated and refuses, "because a plan-only rewrite keeps a cache fresh
				while the window lapsed and refilled".`,
		},
		{
			name: "a live spent model window on a seat whose spend cannot be read: demoted by the ranker, refused by the gate",
			cache: teamSeat(func(now int64) reference.TeamSeat {
				return reference.TeamSeat{WeeklyScoped: spentFable(now), Spend: reference.NoSpendBlock}
			}),
			wantRanker:      "eligible",
			wantModelWindow: "billing",
			wantGate:        "refuse|gate-unmeasured",
			evidence: `record, "Ranking by the session's model": billing is "live and spent, spend headroom or
				unknown", and the seat is "demoted to weekly-spent, with a warning naming the window"; "the
				ranker never turns missing data into a refusal".
				record, "The gate and the model's own window": spend unknown on a live spent window is
				"refuse gate-unmeasured"; "The gate is never optimistic".`,
		},
		{
			name: "a live spent week on a seat whose spend cannot be read: demoted by the ranker, refused by the gate",
			cache: teamSeat(func(now int64) reference.TeamSeat {
				return reference.TeamSeat{SevenDay: spentWeek(now), Spend: reference.NoSpendBlock}
			}),
			model:      opusModel,
			wantRanker: "eligible",
			wantGate:   "refuse|gate-unmeasured",
			evidence: `record, "Weekly windows and the spend wall": the weekly-spent tier "holds only the seats that
				can still serve, i.e. spend headroom (it bills) and spend unknown (it may)"; it "demotes and
				never refuses".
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
			evidence: `record, "Ranking by the session's model": "a spent window with no readable reset" is
				unmeasured, "ranked after every measured seat, never refused".
				record, "The gate and the model's own window", "Unreadable data refuses": "so does a spent
				window with no resets_at at all (state undated)".`,
		},
	})
}

// The places where the two were once apart and were brought together, on evidence. A row here fails
// when either posture drifts from the other again.
func TestWhereTheGateAndTheRankerMustAgree(t *testing.T) {
	runPostureRows(t, []postureRow{
		{
			name: "a spent week on a seat with no spend limit is a wall to both",
			cache: teamSeat(func(now int64) reference.TeamSeat {
				return reference.TeamSeat{SevenDay: spentWeek(now), Spend: reference.SpendOff}
			}),
			model:      opusModel,
			wantRanker: "exhausted:weekly window 100% used and no spend limit configured",
			wantGate:   "refuse|gate-spend-wall",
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
			evidence: `record, "A plan with no 5h limit": measured 2026-12-02 on a Max seat whose week was at 68 and
				whose Fable window was at 100: one prompt on that model came back "You've hit your Fable
				limit". "So disabled walls a live spent per-model window the way none does, in the ranker and
				in the gate alike."`,
		},
		{
			name: "a spent model window on a seat with no headroom left is a wall to both",
			cache: teamSeat(func(now int64) reference.TeamSeat {
				return reference.TeamSeat{WeeklyScoped: spentFable(now), Spend: reference.SpendAtLimit}
			}),
			wantRanker:      "exhausted:7d fable window 100% used and no spend headroom",
			wantModelWindow: "wall",
			wantGate:        "refuse|gate-spend-wall",
			evidence: `record, "Ranking by the session's model": until then the ranker was blind to the model, "so
				the seat ranked first" and the gate then refused it; none "walls, which is the gate's headroom
				rule".`,
		},
		{
			name: "a spent window that only bills is usable to both",
			cache: teamSeat(func(now int64) reference.TeamSeat {
				return reference.TeamSeat{WeeklyScoped: spentFable(now), Spend: reference.SpendWithRoom}
			}),
			wantRanker:      "eligible",
			wantModelWindow: "billing",
			wantGate:        "allow|",
			evidence: `record, "The gate and the model's own window": headroom is "allow, bills_credits: true"; a
				spent window "is a wall only where the seat cannot bill past it". The ranker demotes the seat
				to weekly-spent and still picks it.`,
		},
		{
			name:       "a seat with no 5h limit and a week under its line is measured to both",
			cache:      maxSeat(reference.MaxSeat{Week: "65.0"}),
			wantRanker: "eligible",
			wantGate:   "allow|",
			evidence: `record, "A plan with no 5h limit": such a seat "has no 5h window to project, so the reading's
				age and its weekly windows decide". Until then the ranker called it unknown and the gate
				refused every one as unmeasured, "and a caller asked again without --gate to get past it".`,
		},
		{
			name:       "a seat with no 5h limit and no weekly window that governs the session is unmeasured to both",
			cache:      func(now int64) string { return reference.ScopedOnlySeatCache(now, "65.0") },
			model:      opusModel,
			wantRanker: "unknown:no 5h limit and no weekly window governs claude-opus-5",
			wantGate:   "refuse|gate-unmeasured",
			evidence: `record, "A plan with no 5h limit": "Ranking it as the seat with the most room, or admitting it
				at the gate, would be picking on no data." Found by an independent review.`,
		},
		{
			name:       "a seat with no 5h limit whose week has rolled over has room to both",
			cache:      maxSeatWithOnlyAWeek("100.0", -600),
			model:      opusModel,
			wantRanker: "eligible",
			wantGate:   "allow|",
			evidence: `record, "A plan with no 5h limit", "A lapsed aggregate still governs": "When the two disagreed,
				a gated ranked call picked this seat and then refused it, with an admissible Team seat in the
				pool."`,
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
	})
}

// One more difference, with evidence on one side only. Both postures refuse the seat; they differ in
// what they call it. It is today's behaviour, so it is kept, and it is set apart from the table
// above because nothing written down says the ranker's half was a decision.
func TestGateAndRankerNameAnUndatedSpentWeekDifferently(t *testing.T) {
	runPostureRows(t, []postureRow{
		{
			name: "a spent week that names no reset, with no headroom: a wall to the ranker, undated to the gate",
			cache: teamSeat(func(int64) reference.TeamSeat {
				return reference.TeamSeat{Spend: reference.SpendAtLimit, SevenDay: `{"utilization":100.0}`}
			}),
			model:      opusModel,
			wantRanker: "exhausted:weekly window 100% used and no spend headroom",
			wantGate:   "refuse|gate-unmeasured",
			evidence: `record, "The gate and the model's own window", "Unreadable data refuses": a spent window
				with no reset at all is undated, "for the aggregate too, which the metrics layer keeps at its
				number when the reset is absent, since an absent reset is not a lapse". The record says nothing
				about the ranker here: its weekly wall has never read the week's reset.`,
		},
	})
}
