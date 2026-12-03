package ordering

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/ZviBaratz/seat-usher/internal/clauthstore"
	"github.com/ZviBaratz/seat-usher/internal/judge"
	"github.com/ZviBaratz/seat-usher/internal/reading"
	"github.com/ZviBaratz/seat-usher/internal/reference"
	"github.com/ZviBaratz/seat-usher/internal/tuning"
)

// unknownText is the picker's word for a figure it does not have.
const unknownText = reading.UnknownText

// knobsFrom reads the ranker's knobs from a fixed set of variables.
func knobsFrom(variables map[string]string) tuning.Ranker {
	return tuning.RankerFrom(func(name string) (string, bool) {
		value, isSet := variables[name]
		return value, isSet
	})
}

// defaultKnobs is the ranker with nothing set.
var defaultKnobs = knobsFrom(nil)

// factsOf states the facts about one fixture seat, for one model, at nowEpoch.
func factsOf(home *reference.Home, profile, model string, nowEpoch int64) judge.Facts {
	store := clauthstore.Store{Root: home.ClauthRoot()}
	login := store.Login(profile, store.ReadQuarantine())
	return judge.Assess(profile, model, login, store.ReadUsage(profile), nowEpoch)
}

// classOf is the class verdict on one fixture seat, printed as the picker prints it.
func classOf(home *reference.Home, profile, model string, knobs tuning.Ranker, nowEpoch int64) string {
	return Classify(factsOf(home, profile, model, nowEpoch), knobs).String()
}

// homeWith makes a fixture with one seat per cache given, keyed by profile name.
func homeWith(t *testing.T, caches map[string]string) *reference.Home {
	t.Helper()
	home := reference.NewHome(t)
	for profile, usageCache := range caches {
		home.AddProfile(t, profile, usageCache)
	}
	return home
}

// wantClass fails the test when a seat's class verdict is not the one expected.
func wantClass(t *testing.T, what, got, want string) {
	t.Helper()
	if got != want {
		t.Errorf("%s: class = %q, want %q", what, got, want)
	}
}

// The table's "classes" rows: what is eligible, exhausted, unknown, excluded.
func TestClassifyNamesTheFourClasses(t *testing.T) {
	now := time.Now().Unix()
	home := homeWith(t, map[string]string{
		"at-ceiling":    `{"five_hour":{"utilization":97.0}}`,
		"below-ceiling": `{"five_hour":{"utilization":96.0}}`,
		"week-spent":    `{"five_hour":{"utilization":0.0},"seven_day":{"utilization":100.0}}`,
		"no-cache":      reference.NoUsageCache,
	})
	wantClass(t, "u5 at the 5h ceiling is exhausted",
		classOf(home, "at-ceiling", "", defaultKnobs, now), "exhausted:5h window 97% used")
	wantClass(t, "one point below it is eligible",
		classOf(home, "below-ceiling", "", defaultKnobs, now), "eligible")
	// The departure from the first design, measured 2026-09-10: two Team seats read a spent week
	// with live sessions on them. A hard class here would have refused across the whole work tree.
	wantClass(t, "a fully spent week is still eligible: it demotes, it does not refuse",
		classOf(home, "week-spent", "", defaultKnobs, now), "eligible")
	armed := knobsFrom(map[string]string{tuning.WeekExhaustedVariable: "100"})
	wantClass(t, "...unless the inert knob is armed",
		classOf(home, "week-spent", "", armed, now), "exhausted:weekly window 100% used")
	wantClass(t, "no usage cache is unknown, not exhausted",
		classOf(home, "no-cache", "", defaultKnobs, now), "unknown:no usage reading")
}

// The spend wall, measured 2026-09-18: a spent window with spend headroom bills, and with none it
// blocks. Only the second is a wall, and missing data is never one.
func TestClassifyRefusesASpentWeekOnlyBehindASpendWall(t *testing.T) {
	now := time.Now().Unix()
	const dayInSeconds = 86400
	spentLiveWeek := `"seven_day":` + reference.Window(now, "100.0", dayInSeconds)
	withSpend := func(spend string) string {
		return fmt.Sprintf(`{%s,%s,"spend":%s}`, reference.FreshFiveHour, spentLiveWeek, spend)
	}
	home := homeWith(t, map[string]string{
		"headroom": withSpend(`{"enabled":true,"used":10.0,"limit":250.0}`),
		"unknown":  fmt.Sprintf(`{%s,%s}`, reference.FreshFiveHour, spentLiveWeek),
		"at-limit": withSpend(reference.SpendAtLimit),
		"disabled": withSpend(`{"enabled":false,"used":0.0}`),
		"lapsed": fmt.Sprintf(`{%s,"seven_day":{"utilization":100.0,"resets_at":"2000-01-01T00:00:00Z"},"spend":%s}`,
			reference.FreshFiveHour, reference.SpendAtLimit),
	})
	wantClass(t, "spent week + spend headroom: eligible (it bills; the tier demotes)",
		classOf(home, "headroom", "", defaultKnobs, now), "eligible")
	wantClass(t, "spent week + spend unknown: eligible, missing data never refuses",
		classOf(home, "unknown", "", defaultKnobs, now), "eligible")
	wantClass(t, "spent week + spend at its limit: exhausted, naming the spend wall",
		classOf(home, "at-limit", "", defaultKnobs, now), "exhausted:weekly window 100% used and no spend headroom")
	// A Max seat refuses here too since 2026-09-27, measured: at 100% of its week it refused every
	// model. The two reasons stay apart because they are different facts.
	wantClass(t, "spent week + spend disabled (a Max seat): exhausted, naming the missing limit",
		classOf(home, "disabled", "", defaultKnobs, now), "exhausted:weekly window 100% used and no spend limit configured")
	wantClass(t, "a lapsed spent week behind a spend wall is not exhausted",
		classOf(home, "lapsed", "", defaultKnobs, now), "eligible")
}

// The pair that motivated the spend wall, as measured on 2026-09-18.
func TestClassifyTellsTheTwoSpentSeatsApart(t *testing.T) {
	now := time.Now().Unix()
	const fableSpentResetsIn, weekSpentResetsIn = 216000, 194400
	home := homeWith(t, map[string]string{
		"fable-spent": fmt.Sprintf(`{%s,"seven_day":%s,"weekly_scoped":%s,"spend":%s}`,
			reference.FreshFiveHour,
			reference.Window(now, "86.0", fableSpentResetsIn),
			reference.FableWindows(now, "100.0", fableSpentResetsIn),
			reference.SpendWithRoom),
		"week-spent": fmt.Sprintf(`{%s,"seven_day":%s,"weekly_scoped":%s,"spend":%s}`,
			reference.FreshFiveHour,
			reference.Window(now, "100.0", weekSpentResetsIn),
			reference.FableWindows(now, "63.0", weekSpentResetsIn),
			reference.SpendAtLimit),
	})
	wantClass(t, "the Fable-spent seat is eligible",
		classOf(home, "fable-spent", "", defaultKnobs, now), "eligible")
	wantClass(t, "the aggregate-spent seat at its spend limit is exhausted",
		classOf(home, "week-spent", "", defaultKnobs, now), "exhausted:weekly window 100% used and no spend headroom")
}

// CLAUDE_PICK_WEEK_SPENT is validated before any arithmetic. Without the guard a seat at 17% of its
// week came back exhausted behind the spend wall, so one typo refused every headless launch.
func TestClassifyValidatesTheWeekSpentKnob(t *testing.T) {
	now := time.Now().Unix()
	const dayInSeconds = 86400
	home := homeWith(t, map[string]string{
		"a1": fmt.Sprintf(`{%s,"seven_day":%s,"spend":%s}`,
			reference.FreshFiveHour, reference.Window(now, "17.0", dayInSeconds), reference.SpendAtLimit),
	})
	weekSpent := func(value string) tuning.Ranker {
		return knobsFrom(map[string]string{tuning.WeekSpentVariable: value})
	}
	wantClass(t, "an unusable value falls back to 100, not to 0",
		classOf(home, "a1", "", weekSpent("oops"), now), "eligible")
	wantClass(t, "...and a negative one, which would wall every measured week as well",
		classOf(home, "a1", "", weekSpent("-1"), now), "eligible")
	// A usable value must still be honoured, or the guard is just a deletion.
	wantClass(t, "a usable value still arms the wall where it says",
		classOf(home, "a1", "", weekSpent("10"), now), "exhausted:weekly window 17% used and no spend headroom")
}

// Stale is unknown, and the threshold is 3600: there is no refresher to keep caches fresher.
func TestClassifyCallsAnOldReadingUnknown(t *testing.T) {
	now := time.Now().Unix()
	const halfHourInSeconds, twoHoursInSeconds = 1800, 7200
	home := homeWith(t, map[string]string{
		"a1": `{"five_hour":{"utilization":0.0}}`,
		"stamped": fmt.Sprintf(`{"five_hour":{"utilization":5.0},"fetched_at":%d}`,
			reference.MillisAgo(now, twoHoursInSeconds)),
	})
	home.SetCacheAge(t, "a1", now, halfHourInSeconds)
	maxAge := func(seconds string) tuning.Ranker {
		return knobsFrom(map[string]string{tuning.CacheMaxAgeVariable: seconds})
	}
	wantClass(t, "a cache older than the limit is unknown",
		classOf(home, "a1", "", maxAge("60"), now), "unknown:usage reading is 1800s old")
	wantClass(t, "...so that same cache is eligible by default",
		classOf(home, "a1", "", defaultKnobs, now), "eligible")
	wantClass(t, "...and would have been unknown at the first design's 900",
		classOf(home, "a1", "", maxAge("900"), now), "unknown:usage reading is 1800s old")
	wantClass(t, "a plan-only rewrite is stale: the age is the fetch stamp's, not the file's",
		classOf(home, "stamped", "", defaultKnobs, now), "unknown:usage reading is 7200s old")
}

// The login rows: a seat with no usable login is never chosen, and a quarantine list that cannot be
// trusted excludes nobody.
func TestClassifyExcludesASeatWithNoUsableLogin(t *testing.T) {
	now := time.Now().Unix()
	const measured = `{"five_hour":{"utilization":0.0}}`
	t.Run("a profile directory with no credential", func(t *testing.T) {
		home := reference.NewHome(t)
		home.AddProfileWithoutCredential(t, "ghost", reference.NoUsageCache)
		wantClass(t, "excluded, and says why", classOf(home, "ghost", "", defaultKnobs, now), "excluded:no credential")
	})
	t.Run("a disabled profile", func(t *testing.T) {
		home := homeWith(t, map[string]string{"a1": measured})
		home.WriteProfileConfig(t, "a1", "disabled = true\n")
		wantClass(t, "excluded", classOf(home, "a1", "", defaultKnobs, now), "excluded:disabled")
	})
	t.Run("a quarantined profile", func(t *testing.T) {
		home := homeWith(t, map[string]string{"a1": measured, "a2": measured})
		home.WriteProfileList(t, "profiles = [\n  \"a1\",\n  \"a2\",\n]\nauth_broken = [\n  \"a1\",\n]\n")
		wantClass(t, "a well-formed list excludes its member",
			classOf(home, "a1", "", defaultKnobs, now), "excluded:auth broken — clauth login a1")
		wantClass(t, "...and leaves the others alone", classOf(home, "a2", "", defaultKnobs, now), "eligible")
	})
	t.Run("a CRLF list still excludes its member", func(t *testing.T) {
		home := homeWith(t, map[string]string{"a1": measured})
		home.WriteProfileList(t, "profiles = [\r\n  \"a1\",\r\n]\r\nauth_broken = [\r\n  \"a1\",\r\n]\r\n")
		wantClass(t, "excluded", classOf(home, "a1", "", defaultKnobs, now), "excluded:auth broken — clauth login a1")
	})
	t.Run("a runaway span excludes nobody", func(t *testing.T) {
		// Measured 2026-09-17 before the fix: every profile came back excluded and every headless
		// caller started nothing at all.
		home := homeWith(t, map[string]string{"a1": measured, "a2": measured})
		home.WriteProfileList(t, "auth_broken = [\nprofiles = [\n  \"a1\",\n  \"a2\",\n]\n")
		wantClass(t, "the first", classOf(home, "a1", "", defaultKnobs, now), "eligible")
		wantClass(t, "the second", classOf(home, "a2", "", defaultKnobs, now), "eligible")
	})
}

// modelWindowOf is the model-window verdict on one fixture seat as "verdict|state|label|util", the
// form the picker's table checks.
func modelWindowOf(home *reference.Home, profile, model string, knobs tuning.Ranker, nowEpoch int64) string {
	verdict := JudgeModelWindow(factsOf(home, profile, model, nowEpoch), knobs)
	state := ""
	if verdict.HasWindow() {
		state = verdict.State.String()
	}
	utilization := unknownText
	if verdict.HasWindow() {
		utilization = utilizationText(verdict.Utilization)
	}
	return strings.Join([]string{verdict.Kind.String(), state, verdict.Label, utilization}, "|")
}

// teamSeatWith is a healthy Team seat with the given per-model windows and spend block.
func teamSeatWith(nowEpoch int64, weeklyScoped, spend string) string {
	return reference.TeamSeat{WeeklyScoped: weeklyScoped, Spend: spend}.Cache(nowEpoch)
}

// The table's "one verdict per seat" rows for the session model's own weekly windows.
func TestJudgeModelWindowGivesOneVerdictPerSeat(t *testing.T) {
	now := time.Now().Unix()
	const weekAhead, hourAhead, minuteAgo = reference.HealthyWeekResetSeconds, 3600, -60
	home := homeWith(t, map[string]string{
		"a1": teamSeatWith(now, reference.FableWindows(now, "100.0", weekAhead), reference.SpendAtLimit),
		"b2": teamSeatWith(now, reference.FableWindows(now, "100.0", weekAhead), reference.SpendWithRoom),
		"c3": teamSeatWith(now, reference.UndatedFableWindows("100.0"), reference.SpendAtLimit),
		"d4": teamSeatWith(now, reference.FableWindows(now, `"x"`, hourAhead), reference.SpendAtLimit),
		"e5": teamSeatWith(now, reference.FableWindows(now, "100.0", minuteAgo), reference.SpendAtLimit),
		"f6": teamSeatWith(now, reference.FableWindows(now, "23.0", hourAhead), reference.SpendAtLimit),
		"g7": teamSeatWith(now, reference.FableWindows(now, "100.0", weekAhead), reference.SpendOff),
	})
	rows := []struct {
		name    string
		profile string
		model   string
		want    string
	}{
		{"a live spent window with spend none is a wall", "a1", "fable", "wall|live|7d fable|100"},
		{"...with spend headroom it bills", "b2", "fable", "billing|live|7d fable|100"},
		{"...on a Max seat it is a wall (measured 2026-12-02)", "g7", "fable", "wall|live|7d fable|100"},
		{"spent with no reset is unmeasured", "c3", "fable", "unmeasured|undated|7d fable|100"},
		{"an unreadable utilization is unmeasured", "d4", "fable", "unmeasured|unreadable|7d fable|unknown"},
		{"a lapsed spent window is clear", "e5", "fable", "clear|lapsed|7d fable|100"},
		{"below the threshold is clear", "f6", "fable", "clear|live|7d fable|23"},
		{"a model no window governs is none", "a1", "sonnet", "none|||unknown"},
		{"no model is the empty verdict", "a1", "", "|||unknown"},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			if got := modelWindowOf(home, row.profile, row.model, defaultKnobs, now); got != row.want {
				t.Errorf("model window = %q, want %q", got, row.want)
			}
		})
	}
	t.Run("CLAUDE_PICK_WEEK_SPENT lowers the threshold", func(t *testing.T) {
		lowered := knobsFrom(map[string]string{tuning.WeekSpentVariable: "20"})
		if got := modelWindowOf(home, "f6", "fable", lowered, now); got != "wall|live|7d fable|23" {
			t.Errorf("model window = %q, want a wall at 23", got)
		}
	})
	t.Run("the reset is published as a duration and an instant", func(t *testing.T) {
		verdict := JudgeModelWindow(factsOf(home, "a1", "fable", now), defaultKnobs)
		if verdict.ResetsInSeconds.Value != weekAhead || verdict.ResetsAtEpoch.Value != now+weekAhead {
			t.Errorf("reset = in %d at %d, want in %d at %d",
				verdict.ResetsInSeconds.Value, verdict.ResetsAtEpoch.Value, weekAhead, now+weekAhead)
		}
	})
}

// Two governing windows: the worst decides, whatever order they are listed in, and the order holds
// between kinds as well as within one.
func TestJudgeModelWindowReportsTheWorstGoverningWindow(t *testing.T) {
	now := time.Now().Unix()
	const hourAhead = 3600
	inAnHour := reference.ISOAfter(now, hourAhead)
	home := homeWith(t, map[string]string{
		"worst": teamSeatWith(now, fmt.Sprintf(
			`[{"label":"7d fable","utilization":10.0,"resets_at":%q},{"label":"7d fable 5","utilization":100.0,"resets_at":%q}]`,
			inAnHour, inAnHour), reference.SpendAtLimit),
		"wall-beside-unmeasured": teamSeatWith(now, fmt.Sprintf(
			`[{"label":"7d fable","utilization":100.0},{"label":"7d fable 5","utilization":100.0,"resets_at":%q}]`,
			inAnHour), reference.SpendAtLimit),
		"unmeasured-beside-billing": teamSeatWith(now, fmt.Sprintf(
			`[{"label":"7d fable","utilization":100.0,"resets_at":%q},{"label":"7d fable 5","utilization":100.0}]`,
			inAnHour), reference.SpendWithRoom),
	})
	rows := []struct {
		name    string
		profile string
		want    string
	}{
		{"the worst governing window decides, wherever it is listed", "worst", "wall|live|7d fable 5|100"},
		// The seat is known to be blocked, so a wall beside an unmeasured window is still a wall.
		{"a wall outranks an unmeasured window beside it", "wall-beside-unmeasured", "wall|live|7d fable 5|100"},
		{"an unmeasured window outranks a billing one beside it", "unmeasured-beside-billing", "unmeasured|undated|7d fable 5|100"},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			if got := modelWindowOf(home, row.profile, "claude-fable-5", defaultKnobs, now); got != row.want {
				t.Errorf("model window = %q, want %q", got, row.want)
			}
		})
	}
}

// The table's class rows for a session that names its model.
func TestClassifyReadsTheSessionModelsOwnWindow(t *testing.T) {
	now := time.Now().Unix()
	const weekAhead = reference.HealthyWeekResetSeconds
	home := homeWith(t, map[string]string{
		"a1": teamSeatWith(now, reference.FableWindows(now, "100.0", weekAhead), reference.SpendAtLimit),
		"c3": teamSeatWith(now, reference.UndatedFableWindows("100.0"), reference.SpendAtLimit),
		// Behind the aggregate wall and the model wall at once.
		"g7": reference.TeamSeat{
			WeeklyScoped: reference.FableWindows(now, "100.0", weekAhead),
			Spend:        reference.SpendAtLimit,
			SevenDay:     reference.Window(now, "100.0", weekAhead),
		}.Cache(now),
	})
	wantClass(t, "a seat walled for the model is exhausted",
		classOf(home, "a1", "fable", defaultKnobs, now), "exhausted:7d fable window 100% used and no spend headroom")
	wantClass(t, "...and eligible without a model", classOf(home, "a1", "", defaultKnobs, now), "eligible")
	wantClass(t, "...and eligible for a model it does not govern",
		classOf(home, "a1", "sonnet", defaultKnobs, now), "eligible")
	wantClass(t, "a spent window with no readable reset is unknown",
		classOf(home, "c3", "fable", defaultKnobs, now), "unknown:7d fable window 100% used with no readable reset")
	wantClass(t, "behind both walls, the week is reported",
		classOf(home, "g7", "fable", defaultKnobs, now), "exhausted:weekly window 100% used and no spend headroom")
}

// A plan with no 5h limit: the Max seats. Until this was a state, the classifier read such a cache
// as "no usage reading", so a Max seat spent for the week was never exhausted and its pool never
// spilled.
func TestClassifyMeasuresAPlanWithNoFiveHourLimitByItsWeek(t *testing.T) {
	now := time.Now().Unix()
	const twoHoursInSeconds = 7200
	stampNow := reference.MillisAgo(now, 0)
	weekAhead := reference.ISOAfter(now, reference.HealthyWeekResetSeconds)
	home := homeWith(t, map[string]string{
		"w1": reference.MaxSeat{Week: "100.0"}.Cache(now),
		"w2": reference.MaxSeat{Week: "65.0"}.Cache(now),
		"w3": reference.MaxSeat{Week: "65.0", FetchedSecondsAgo: twoHoursInSeconds}.Cache(now),
		"w4": reference.MaxSeat{Week: "65.0", OmitFetchedAt: true}.Cache(now),
		"w5": fmt.Sprintf(`{"plan":{"tier":{"Max":20}},"fetched_at":%d,"spend":{"enabled":false,"used":0.0}}`, stampNow),
		// clauth's own verdict. A 5h block beside it is one carried over from before; 99 would
		// otherwise be a 5h wall.
		"w6": fmt.Sprintf(`{"no_five_hour_limit":true,"five_hour":%s,"fetched_at":%d,"seven_day":%s,"spend":{"enabled":false,"used":0.0}}`,
			reference.Window(now, "99.0", reference.HealthyFiveHourResetSeconds), stampNow,
			reference.Window(now, "40.0", reference.HealthyWeekResetSeconds)),
		"f1": reference.MaxSeat{Week: "65.0", FableWeek: "100.0"}.Cache(now),
		"m1": reference.ScopedOnlySeatCache(now, "65.0"),
		"l1": fmt.Sprintf(`{"plan":{"tier":{"Max":20}},"fetched_at":%d,"seven_day":%s,"spend":{"enabled":false,"used":0.0}}`,
			stampNow, reference.Window(now, "100.0", -600)),
		"u1": fmt.Sprintf(`{"plan":{"tier":{"Max":20}},"fetched_at":%d,"seven_day":{"utilization":null,"resets_at":%q},"spend":{"enabled":false,"used":0.0}}`,
			stampNow, weekAhead),
		"f0": fmt.Sprintf(`{"no_five_hour_limit":false,"fetched_at":%d,"seven_day":%s,"spend":{"enabled":false,"used":0.0}}`,
			stampNow, reference.Window(now, "40.0", reference.HealthyWeekResetSeconds)),
	})
	rows := []struct {
		name    string
		profile string
		model   string
		want    string
	}{
		{"a spent week with spend disabled is exhausted, as the week wall says", "w1", "", "exhausted:weekly window 100% used and no spend limit configured"},
		{"a week at 65% is eligible", "w2", "", "eligible"},
		{"a two-hour-old reading is stale, like any other", "w3", "", "unknown:usage reading is 7200s old"},
		// A plan-only rewrite advances the modification time and writes no fetched_at, so without
		// the clock a cache that never held a reading would rank as the emptiest seat in the pool.
		{"with no fetched_at it is no reading at all", "w4", "", "unknown:no usage reading"},
		{"with no weekly window it is no reading at all", "w5", "", "unknown:no usage reading"},
		{"clauth's flag is honoured over a carried 5h block", "w6", "", "eligible"},
		// Measured 2026-12-02 on a Max seat: one prompt on the walled model came back 429.
		{"a Max seat past its fable window is exhausted for fable", "f1", "fable", "exhausted:7d fable window 100% used and no spend limit configured"},
		{"...and stays eligible for a model that window does not govern", "f1", "opus", "eligible"},
		{"a per-model window alone measures a session of that model", "m1", "fable", "eligible"},
		{"...but another model's session has nothing measured", "m1", "opus", "unknown:no 5h limit and no weekly window governs opus"},
		{"...nor has a session with no model named", "m1", "", "unknown:no 5h limit and no readable aggregate weekly window"},
		{"a Max seat whose week has rolled over is eligible", "l1", "", "eligible"},
		{"a Max seat whose week cannot be read is unmeasured", "u1", "", "unknown:no 5h limit and no readable aggregate weekly window"},
		{"no_five_hour_limit false is not the state, so a missing five_hour is no reading", "f0", "", "unknown:no usage reading"},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			wantClass(t, row.name, classOf(home, row.profile, row.model, defaultKnobs, now), row.want)
		})
	}
}
