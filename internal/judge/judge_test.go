package judge

import (
	"fmt"
	"testing"
	"time"

	"github.com/ZviBaratz/seat-usher/internal/clauthstore"
	"github.com/ZviBaratz/seat-usher/internal/reading"
	"github.com/ZviBaratz/seat-usher/internal/reference"
)

const seat = "a1"

// assessFixture registers one seat with the given cache and states its facts at nowEpoch.
func assessFixture(t *testing.T, usageCache, model string, nowEpoch int64) Facts {
	t.Helper()
	home := reference.NewHome(t)
	home.AddProfile(t, seat, usageCache)
	return assessSeat(home, model, nowEpoch)
}

// assessSeat states the facts about the fixture's one seat at nowEpoch.
func assessSeat(home *reference.Home, model string, nowEpoch int64) Facts {
	store := clauthstore.Store{Root: home.ClauthRoot()}
	usage := store.ReadUsage(seat)
	return Assess(seat, model, store.Login(seat, store.ReadQuarantine()), usage, nowEpoch)
}

// A reset is published twice: as a duration from the clock handed in, and as the instant itself.
func TestAssessPlacesEachResetAgainstTheClock(t *testing.T) {
	now := time.Now().Unix()
	const fiveHourResetsIn, weekResetsIn = 3600, 518400
	cache := fmt.Sprintf(`{"five_hour":%s,"seven_day":%s}`,
		reference.Window(now, "5.0", fiveHourResetsIn), reference.Window(now, "40.0", weekResetsIn))
	facts := assessFixture(t, cache, "", now)

	wantSigned(t, "5h reset in", facts.FiveHour.ResetsInSeconds, fiveHourResetsIn)
	wantSigned(t, "5h reset at", facts.FiveHour.ResetsAtEpoch, now+fiveHourResetsIn)
	wantSigned(t, "week reset in", facts.Week.ResetsInSeconds, weekResetsIn)
	wantSigned(t, "week reset at", facts.Week.ResetsAtEpoch, now+weekResetsIn)

	t.Run("a later clock shortens the wait and leaves the instant alone", func(t *testing.T) {
		const elapsed = 600
		later := Assess(seat, "", clauthstore.LoginUsable, usageOf(t, cache), now+elapsed)
		wantSigned(t, "5h reset in", later.FiveHour.ResetsInSeconds, fiveHourResetsIn-elapsed)
		wantSigned(t, "5h reset at", later.FiveHour.ResetsAtEpoch, now+fiveHourResetsIn)
	})
}

// usageOf reads a cache through a fixture, for a test that states the facts at more than one moment.
func usageOf(t *testing.T, usageCache string) clauthstore.Usage {
	t.Helper()
	home := reference.NewHome(t)
	home.AddProfile(t, seat, usageCache)
	return clauthstore.Store{Root: home.ClauthRoot()}.ReadUsage(seat)
}

// A reset that cannot be read, or is not there, is never a number.
func TestAssessNeverTurnsAMissingResetIntoANumber(t *testing.T) {
	now := time.Now().Unix()
	rows := []struct {
		name        string
		fiveHour    string
		wantQuality reading.Quality
	}{
		{"an absent reset is absent", `{"utilization":0.0}`, reading.Absent},
		{"an unparseable reset is unreadable", `{"utilization":5.0,"resets_at":"not a timestamp"}`, reading.Unreadable},
		{"a numeric reset is unreadable", `{"utilization":5.0,"resets_at":1796300000}`, reading.Unreadable},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			facts := assessFixture(t, `{"five_hour":`+row.fiveHour+`}`, "", now)
			if facts.FiveHour.ResetsInSeconds.Quality != row.wantQuality {
				t.Errorf("reset-in quality = %v, want %v", facts.FiveHour.ResetsInSeconds.Quality, row.wantQuality)
			}
			if facts.FiveHour.ResetsAtEpoch.Quality != row.wantQuality {
				t.Errorf("reset-at quality = %v, want %v", facts.FiveHour.ResetsAtEpoch.Quality, row.wantQuality)
			}
			if !facts.FiveHour.Utilization.IsMeasured() {
				t.Error("the utilization beside the reset was lost with it")
			}
		})
	}
}

// The picker's lapsed-week rows: the figure describes a window that has ended, so it can neither
// demote nor bill.
func TestAssessTreatsALapsedWeekAsUnmeasured(t *testing.T) {
	now := time.Now().Unix()
	t.Run("a lapsed week is stale, and its figure is kept for messages", func(t *testing.T) {
		facts := assessFixture(t, `{"five_hour":{"utilization":5.0},"seven_day":{"utilization":100.0,"resets_at":"2000-01-01T00:00:00Z"}}`, "", now)
		if facts.Week.Utilization.Quality != reading.Stale || facts.Week.Utilization.Value != 100 {
			t.Errorf("week utilization = %+v, want a stale 100", facts.Week.Utilization)
		}
		if !facts.HasGoverningAggregateWeek() {
			t.Error("a lapsed week does not govern, and a lapse clears")
		}
	})
	t.Run("an absent weekly reset is not a lapse", func(t *testing.T) {
		// clauth omits resets_at only on a window that has not started.
		facts := assessFixture(t, `{"five_hour":{"utilization":5.0},"seven_day":{"utilization":100.0}}`, "", now)
		if !facts.Week.Utilization.IsMeasured() || facts.Week.Utilization.Value != 100 {
			t.Errorf("week utilization = %+v, want a measured 100", facts.Week.Utilization)
		}
	})
	t.Run("a spent per-model window does not reach the week", func(t *testing.T) {
		cache := fmt.Sprintf(`{"five_hour":{"utilization":5.0},"seven_day":%s,"weekly_scoped":%s}`,
			reference.Window(now, "40.0", 518400), reference.FableWindows(now, "100.0", 3600))
		facts := assessFixture(t, cache, "", now)
		if facts.Week.Utilization.Value != 40 {
			t.Errorf("week utilization = %d, want 40", facts.Week.Utilization.Value)
		}
		wantSigned(t, "week reset in", facts.Week.ResetsInSeconds, 518400)
	})
	t.Run("an unreadable week whose reset is ahead governs nothing", func(t *testing.T) {
		cache := fmt.Sprintf(`{"fetched_at":%d,"seven_day":{"utilization":null,"resets_at":%q}}`,
			reference.MillisAgo(now, 0), reference.ISOAfter(now, reference.HealthyWeekResetSeconds))
		if assessFixture(t, cache, "", now).HasGoverningAggregateWeek() {
			t.Error("a week that was never read governs the session")
		}
	})
}

// The picker's cache-age rows: clauth's own stamp first, the file's modification time as the
// fallback.
func TestAssessAgesAReadingByItsFetchStamp(t *testing.T) {
	now := time.Now().Unix()
	withStamp := func(secondsAgo int64) string {
		return fmt.Sprintf(`{"five_hour":{"utilization":5.0},"fetched_at":%d}`, reference.MillisAgo(now, secondsAgo))
	}
	t.Run("age comes from fetched_at, not the fresh modification time", func(t *testing.T) {
		// A plan-only rewrite advances the modification time while the reading stays old.
		wantSigned(t, "age", assessFixture(t, withStamp(7200), "", now).AgeSeconds, 7200)
	})
	t.Run("with no fetched_at the modification time decides", func(t *testing.T) {
		home := reference.NewHome(t)
		home.AddProfile(t, seat, `{"five_hour":{"utilization":5.0}}`)
		home.SetCacheAge(t, seat, now, 100)
		wantSigned(t, "age", assessSeat(home, "", now).AgeSeconds, 100)
	})
	t.Run("a stamp up to 60 s ahead clamps to 0", func(t *testing.T) {
		wantSigned(t, "age", assessFixture(t, withStamp(-30), "", now).AgeSeconds, 0)
		wantSigned(t, "age", assessFixture(t, withStamp(-60), "", now).AgeSeconds, 0)
	})
	t.Run("a stamp far in the future falls back to the modification time", func(t *testing.T) {
		// Far ahead is corruption. Calling the age unknown instead would read as fresh, because the
		// ranker never calls an unknown age stale.
		home := reference.NewHome(t)
		home.AddProfile(t, seat, withStamp(-3600))
		home.SetCacheAge(t, seat, now, 2000)
		wantSigned(t, "age", assessSeat(home, "", now).AgeSeconds, 2000)
	})
	t.Run("a seat with no reading has no age", func(t *testing.T) {
		facts := assessFixture(t, reference.NoUsageCache, "", now)
		if facts.HasReading || facts.AgeSeconds.IsMeasured() {
			t.Errorf("facts = %+v, want no reading and no age", facts)
		}
	})
}

// The label rule the gate and the ranker share, so that they cannot disagree about which per-model
// window governs a model.
func TestLabelGovernsWholeWordsOnly(t *testing.T) {
	rows := []struct {
		name  string
		label string
		model string
		want  bool
	}{
		{"an alias governs its window", "7d fable", "fable", true},
		{"a full id governs its window", "7d opus", "claude-opus-5[1m]", true},
		{"case and a [..] suffix are ignored", "7d opus", "Opus[1m]", true},
		{"a decorated label still governs", "7d sonnet 5", "sonnet", true},
		{"a substring never governs", "7d fable", "fablex", false},
		{"'7d claude' governs nothing", "7d claude", "claude-fable-5", false},
		{"a label without the prefix governs nothing", "fable", "fable", false},
		{"the label's own case is kept", "7d Fable", "fable", false},
		{"a second space leaves no first word", "7d  fable", "fable", false},
		{"the bare prefix governs nothing", "7d ", "fable", false},
		{"an empty model governs nothing", "7d fable", "", false},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			if got := LabelGoverns(row.label, row.model); got != row.want {
				t.Errorf("LabelGoverns(%q, %q) = %v, want %v", row.label, row.model, got, row.want)
			}
		})
	}
}

// Only the windows that govern the session's model reach the facts, each with its state.
func TestAssessKeepsTheModelWindowsThatGovern(t *testing.T) {
	now := time.Now().Unix()
	windows := fmt.Sprintf(`[{"label":"7d fable","utilization":100.0,"resets_at":%q},`+
		`{"label":"7d opus","utilization":10.0,"resets_at":%q},`+
		`{"label":"7d fable 5","utilization":"x","resets_at":%q},`+
		`{"label":"7d fable 6","utilization":77.0},`+
		`{"label":"7d fable 7","utilization":88.0,"resets_at":%q}]`,
		reference.ISOAfter(now, 3600), reference.ISOAfter(now, 3600), reference.ISOAfter(now, 3600),
		reference.ISOAfter(now, -60))
	cache := reference.TeamSeat{WeeklyScoped: windows}.Cache(now)

	t.Run("no model, no windows", func(t *testing.T) {
		if facts := assessFixture(t, cache, "", now); len(facts.ModelWindows) != 0 {
			t.Errorf("model windows = %d, want none when no model is named", len(facts.ModelWindows))
		}
	})
	t.Run("each governing window carries its state, in the cache's order", func(t *testing.T) {
		facts := assessFixture(t, cache, "claude-fable-5-2[1m]", now)
		wantStates := []struct {
			label string
			state ModelWindowState
		}{
			{"7d fable", ModelWindowLive},
			{"7d fable 5", ModelWindowUnreadable},
			{"7d fable 6", ModelWindowUndated},
			{"7d fable 7", ModelWindowLapsed},
		}
		if len(facts.ModelWindows) != len(wantStates) {
			t.Fatalf("model windows = %d, want %d", len(facts.ModelWindows), len(wantStates))
		}
		for index, want := range wantStates {
			got := facts.ModelWindows[index]
			if got.Label != want.label || got.State != want.state {
				t.Errorf("window %d = %q %v, want %q %v", index, got.Label, got.State, want.label, want.state)
			}
		}
	})
}

// wantSigned checks a figure that was read, whatever its sign.
func wantSigned(t *testing.T, what string, got reading.Integer, want int64) {
	t.Helper()
	if !got.IsMeasured() || got.Value != want {
		t.Errorf("%s = %+v, want a measured %d", what, got, want)
	}
}
