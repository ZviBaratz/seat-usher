package clauthstore

import (
	"testing"

	"github.com/ZviBaratz/seat-usher/internal/reading"
	"github.com/ZviBaratz/seat-usher/internal/reference"
)

// readFixtureUsage registers one seat with the given cache in a fresh fixture and reads it back.
func readFixtureUsage(t *testing.T, usageCache string) Usage {
	t.Helper()
	home := reference.NewHome(t)
	home.AddProfile(t, "a1", usageCache)
	return Store{Root: home.ClauthRoot()}.ReadUsage("a1")
}

// The picker's "metrics: absent is its own state, never zero" rows that need no clock.
func TestReadUsageKeepsAbsentApartFromZero(t *testing.T) {
	t.Run("u5 floors to an integer, uW is seven_day alone, the tier is carried", func(t *testing.T) {
		// A per-model window (here 55) must not raise the week: folding it in with max() once made
		// two seats spent on opposite axes read identically.
		usage := readFixtureUsage(t, `{"plan":{"tier":"Team"},"five_hour":{"utilization":10.0,"resets_at":"2099-01-01T00:00:00.000000+00:00"},"seven_day":{"utilization":40.0},"weekly_scoped":[{"label":"7d x","utilization":55.0}]}`)
		wantInteger(t, "five-hour utilization", usage.FiveHourUtilization, 10)
		wantInteger(t, "week utilization", usage.WeekUtilization, 40)
		wantText(t, "plan tier", usage.PlanTier, "Team")
	})
	t.Run("an object tier is normalised to its key", func(t *testing.T) {
		usage := readFixtureUsage(t, `{"plan":{"tier":{"Max":20}},"five_hour":{"utilization":0.0}}`)
		wantText(t, "plan tier", usage.PlanTier, "Max")
	})
	t.Run("an absent resets_at is absent, and the figures beside it are still read", func(t *testing.T) {
		usage := readFixtureUsage(t, `{"five_hour":{"utilization":0.0},"seven_day":{"utilization":2.0}}`)
		if usage.FiveHourResetsAt.Quality != reading.Absent {
			t.Errorf("five-hour reset quality = %v, want absent", usage.FiveHourResetsAt.Quality)
		}
		wantInteger(t, "five-hour utilization", usage.FiveHourUtilization, 0)
		wantInteger(t, "week utilization", usage.WeekUtilization, 2)
	})
	t.Run("an unparseable resets_at does not poison u5", func(t *testing.T) {
		usage := readFixtureUsage(t, `{"five_hour":{"utilization":5.0,"resets_at":"not a timestamp"}}`)
		wantInteger(t, "five-hour utilization", usage.FiveHourUtilization, 5)
	})
	t.Run("no usage cache is unknown throughout", func(t *testing.T) {
		usage := readFixtureUsage(t, reference.NoUsageCache)
		if usage.Readable {
			t.Fatal("a seat with no cache file came back readable")
		}
		if usage.FiveHourUtilization.IsMeasured() || usage.WeekUtilization.IsMeasured() {
			t.Error("a seat with no cache file has a measured figure")
		}
	})
	t.Run("a missing five_hour block leaves u5 unknown, not 0", func(t *testing.T) {
		usage := readFixtureUsage(t, `{"seven_day":{"utilization":7.0}}`)
		if usage.FiveHourUtilization.IsMeasured() {
			t.Errorf("five-hour utilization = %d, want it absent", usage.FiveHourUtilization.Value)
		}
		wantInteger(t, "week utilization", usage.WeekUtilization, 7)
	})
}

// Spend headroom is the signal that separates free, billed and blocked usage.
func TestReadUsageNamesTheSpendState(t *testing.T) {
	rows := []struct {
		name      string
		spend     string
		wantState SpendState
		wantText  string
	}{
		{"spend under its limit is headroom, with the amounts", `{"enabled":true,"used":190.77,"limit":250.0}`, SpendHeadroom, "$190.77 of $250"},
		{"spend at its limit is none", `{"enabled":true,"used":275.23,"limit":275.0}`, SpendNone, "$275.23 of $275"},
		{"spend disabled (a Max seat) is disabled, never none", `{"enabled":false,"used":0.0}`, SpendDisabled, ""},
		{"a spend block with no limit is unknown", `{"enabled":true,"used":10.0}`, SpendUnknown, ""},
		// The real shape of a Max seat: a `used` past its own `limit` with enabled false, which is
		// why "no credits" is not what enabled false means.
		{"enabled false is disabled even past its own limit", `{"enabled":false,"used":60.0,"limit":50.0}`, SpendDisabled, "$60 of $50"},
		{"an absent enabled is still unknown", `{"used":1.0,"limit":2.0}`, SpendUnknown, "$1 of $2"},
		{"a non-numeric used is unknown, not disabled", `{"enabled":true,"used":"x","limit":2.0}`, SpendUnknown, ""},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			usage := readFixtureUsage(t, `{"five_hour":{"utilization":5.0},"spend":`+row.spend+`}`)
			if usage.Spend != row.wantState {
				t.Errorf("spend state = %v, want %v", usage.Spend, row.wantState)
			}
			if usage.SpendText != row.wantText {
				t.Errorf("spend text = %q, want %q", usage.SpendText, row.wantText)
			}
		})
	}
	t.Run("no spend block is unknown, never none", func(t *testing.T) {
		usage := readFixtureUsage(t, `{"five_hour":{"utilization":5.0}}`)
		if usage.Spend != SpendUnknown || usage.SpendText != "" {
			t.Errorf("spend = %v %q, want unknown and no text", usage.Spend, usage.SpendText)
		}
	})
}

// fetched_at and the per-model windows ride along for the judge and the gate.
func TestReadUsageCarriesTheFetchStampAndTheModelWindows(t *testing.T) {
	t.Run("fetched_at is carried as an integer", func(t *testing.T) {
		usage := readFixtureUsage(t, `{"five_hour":{"utilization":5.0},"fetched_at":1789759993962,"weekly_scoped":[{"label":"7d sonnet 5","utilization":38.0,"resets_at":"2026-09-21T08:59:59.512214+00:00"}]}`)
		wantInteger(t, "fetched_at", usage.FetchedAtMillis, 1789759993962)
		if len(usage.ModelWindows) != 1 {
			t.Fatalf("model windows = %d, want 1", len(usage.ModelWindows))
		}
		// A spaced label and a colon-bearing reset must survive the trip.
		window := usage.ModelWindows[0]
		wantText(t, "window label", window.Label, "7d sonnet 5")
		wantText(t, "window reset", window.ResetsAt, "2026-09-21T08:59:59.512214+00:00")
		wantInteger(t, "window utilization", window.Utilization, 38)
	})
	t.Run("a fractional window utilization floors", func(t *testing.T) {
		usage := readFixtureUsage(t, `{"five_hour":{"utilization":5.0},"weekly_scoped":[{"label":"7d sonnet 5","utilization":63.7}]}`)
		wantInteger(t, "window utilization", usage.ModelWindows[0].Utilization, 63)
	})
	t.Run("no per-model windows is none at all", func(t *testing.T) {
		usage := readFixtureUsage(t, `{"five_hour":{"utilization":5.0}}`)
		if len(usage.ModelWindows) != 0 {
			t.Errorf("model windows = %d, want none", len(usage.ModelWindows))
		}
	})
	t.Run("a malformed member costs that member and not the one after it", func(t *testing.T) {
		// A malformed element listed before a spent `7d fable` once removed the gate's wall.
		usage := readFixtureUsage(t, `{"five_hour":{"utilization":5.0},"weekly_scoped":[7,{"label":7,"utilization":"n"},{"label":"7d fable","utilization":100.0,"resets_at":"X"}]}`)
		if len(usage.ModelWindows) != 2 {
			t.Fatalf("model windows = %d, want 2: the number is dropped, both objects kept", len(usage.ModelWindows))
		}
		if usage.ModelWindows[0].Label.IsMeasured() || usage.ModelWindows[0].Utilization.IsMeasured() {
			t.Error("a window with a numeric label and a text utilization read as measured")
		}
		wantText(t, "second window label", usage.ModelWindows[1].Label, "7d fable")
		wantInteger(t, "second window utilization", usage.ModelWindows[1].Utilization, 100)
	})
}

// A plan with no 5h limit is a state, not a missing reading. clauth's own definition: a reading with
// a real fetch time that carries a weekly window and no 5h block.
func TestReadUsageRecognisesAPlanWithNoFiveHourLimit(t *testing.T) {
	const maxSeat = `{"plan":{"tier":{"Max":20}},"fetched_at":1796300000000,"seven_day":{"utilization":65.0,"resets_at":"2099-01-01T00:00:00+00:00"},"weekly_scoped":[{"label":"7d fable","utilization":50.0,"resets_at":"2099-01-01T00:00:00+00:00"}],"spend":{"enabled":false,"used":0.0,"currency":"USD"}}`
	rows := []struct {
		name       string
		usageCache string
		want       bool
	}{
		{"a Max-shaped cache is the state", maxSeat, true},
		{"a seat with a 5h block is not", `{"five_hour":{"utilization":30.0},"fetched_at":1796300000000,"seven_day":{"utilization":40.0}}`, false},
		// A plan-only rewrite advances the mtime and writes no fetched_at, so without the clock a
		// cache that never held a reading would read fresh.
		{"with no fetched_at it is not", `{"plan":{"tier":{"Max":20}},"seven_day":{"utilization":65.0}}`, false},
		{"with no weekly window it is not", `{"plan":{"tier":{"Max":20}},"fetched_at":1796300000000,"spend":{"enabled":false,"used":0.0}}`, false},
		{"clauth's own flag is honoured over a carried 5h block", `{"no_five_hour_limit":true,"five_hour":{"utilization":99.0},"fetched_at":1796300000000,"seven_day":{"utilization":40.0}}`, true},
		{"a per-model window alone is a weekly window for the state", `{"fetched_at":1796300000000,"weekly_scoped":[{"label":"7d fable","utilization":65.0}]}`, true},
		// clauth never writes false, so a cache that says false says the plan has a 5h limit.
		{"the flag false is not the state", `{"no_five_hour_limit":false,"fetched_at":1796300000000,"seven_day":{"utilization":40.0}}`, false},
		{"the string \"true\" is not the boolean", `{"no_five_hour_limit":"true","fetched_at":1796300000000,"seven_day":{"utilization":40.0}}`, false},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			usage := readFixtureUsage(t, row.usageCache)
			if usage.NoFiveHourLimit != row.want {
				t.Errorf("NoFiveHourLimit = %v, want %v", usage.NoFiveHourLimit, row.want)
			}
		})
	}
	t.Run("a Max-shaped cache has no 5h figure and no 5h reset, never 0", func(t *testing.T) {
		usage := readFixtureUsage(t, maxSeat)
		if usage.FiveHourUtilization.IsMeasured() || usage.FiveHourResetsAt.IsMeasured() {
			t.Errorf("a plan with no 5h limit reads a 5h figure (%+v) or a 5h reset (%+v), want both unknown",
				usage.FiveHourUtilization, usage.FiveHourResetsAt)
		}
	})
	t.Run("its 5h figure and reset are disregarded, never read as 0", func(t *testing.T) {
		usage := readFixtureUsage(t, `{"no_five_hour_limit":true,"five_hour":{"utilization":99.0,"resets_at":"2099-01-01T00:00:00Z"},"fetched_at":1796300000000,"seven_day":{"utilization":40.0}}`)
		if usage.FiveHourUtilization.IsMeasured() || usage.FiveHourResetsAt.IsMeasured() {
			t.Error("a plan with no 5h limit kept a 5h figure carried over from before")
		}
	})
}

// What the picker's jq program fails on loses the whole reading, and what it tolerates costs one
// field. Both are behaviour callers have today.
func TestReadUsageLosesTheReadingWhereThePickerDoes(t *testing.T) {
	lost := []struct {
		name       string
		usageCache string
	}{
		{"not JSON", `{"five_hour":`},
		{"an array at the top", `[]`},
		{"a 5h block that is not an object", `{"five_hour":7}`},
		{"a 5h utilization that is text", `{"five_hour":{"utilization":"abc"}}`},
		{"a weekly block that is not an object", `{"five_hour":{"utilization":1.0},"seven_day":"x"}`},
		{"a plan that is not an object", `{"five_hour":{"utilization":1.0},"plan":3}`},
		{"a reset that is an array", `{"five_hour":{"utilization":1.0,"resets_at":[1]}}`},
		{"text after the value", `{"five_hour":{"utilization":1.0}} trailing`},
	}
	for _, row := range lost {
		t.Run(row.name, func(t *testing.T) {
			if usage := readFixtureUsage(t, row.usageCache); usage.Readable {
				t.Errorf("a cache with %s came back readable", row.name)
			}
		})
	}
	t.Run("a weekly utilization that is text costs only itself", func(t *testing.T) {
		usage := readFixtureUsage(t, `{"five_hour":{"utilization":4.0},"seven_day":{"utilization":"abc"}}`)
		if !usage.Readable {
			t.Fatal("the reading was lost")
		}
		wantInteger(t, "five-hour utilization", usage.FiveHourUtilization, 4)
		if usage.WeekUtilization.IsMeasured() {
			t.Error("a text weekly utilization read as measured")
		}
	})
	t.Run("a negative utilization is kept, and is not a plain count", func(t *testing.T) {
		usage := readFixtureUsage(t, `{"five_hour":{"utilization":-2.5}}`)
		if !usage.FiveHourUtilization.IsMeasured() || usage.FiveHourUtilization.Value != -3 {
			t.Errorf("five-hour utilization = %+v, want a measured -3", usage.FiveHourUtilization)
		}
		if usage.FiveHourUtilization.IsCount() {
			t.Error("a negative utilization passed the plain-digits test")
		}
	})
}

func wantInteger(t *testing.T, what string, got reading.Integer, want int64) {
	t.Helper()
	if !got.IsMeasured() || got.Value != want {
		t.Errorf("%s = %+v, want a measured %d", what, got, want)
	}
}

func wantText(t *testing.T, what string, got reading.Text, want string) {
	t.Helper()
	if !got.IsMeasured() || got.Value != want {
		t.Errorf("%s = %+v, want a measured %q", what, got, want)
	}
}
