package policy

import (
	"fmt"
	"testing"

	"github.com/ZviBaratz/seat-usher/internal/reading"
	"github.com/ZviBaratz/seat-usher/internal/reference"
	"github.com/ZviBaratz/seat-usher/internal/tuning"
)

// Two instants the block-reset rows use, and how the fixture zone prints them.
const (
	lateInstant      = "2099-01-01T00:00:30.000000+00:00"
	earlyInstant     = "2098-06-15T12:34:30.000000+00:00"
	lateInstantText  = "Thu 01 Jan 03:00 XXX"
	earlyInstantText = "Sun 15 Jun 15:34 XXX"
)

// farOffSeconds is longer than any 5h window and shorter than the model windows the rows set.
const farOffSeconds = 200000

// walledSeat is a Team seat at its spend limit with a 5h window and a week as given. A reset that
// is empty is left out of the cache.
func walledSeat(fiveHourUtilization, fiveHourResetsAt, weekUtilization, weekResetsAt string) string {
	window := func(utilization, resetsAt string) string {
		if resetsAt == "" {
			return fmt.Sprintf(`{"utilization":%s}`, utilization)
		}
		return fmt.Sprintf(`{"utilization":%s,"resets_at":%q}`, utilization, resetsAt)
	}
	return fmt.Sprintf(`{"five_hour":%s,"seven_day":%s,"spend":%s}`,
		window(fiveHourUtilization, fiveHourResetsAt), window(weekUtilization, weekResetsAt), reference.SpendAtLimit)
}

// blockResetIn is the wait blockResetOf gives one fixture seat.
func blockResetIn(scene *scene, profile, model string) reading.Integer {
	member := scene.memberOf(profile, model)
	return blockResetOf(member.Facts, member.ModelWindow, scene.ranker())
}

// The table's block-reset rows: which window has to roll before a seat stops being blocked.
func TestBlockResetQuotesTheWallThatHasToRoll(t *testing.T) {
	rows := []struct {
		name  string
		cache string
		// want names the window whose reset is quoted: `5h`, `weekly`, or `unknown`.
		want string
	}{
		{"behind the spend wall it is the week that has to roll", walledSeat("0.0", lateInstant, "100.0", earlyInstant), "weekly"},
		{"both walls up and the week later: the week", walledSeat("99.0", earlyInstant, "100.0", lateInstant), "weekly"},
		{"both walls up and the 5h later: the 5h", walledSeat("99.0", lateInstant, "100.0", earlyInstant), "5h"},
		{"an unparseable weekly reset behind the spend wall is unknown, not the 5h one", walledSeat("0.0", lateInstant, "100.0", "garbage"), "unknown"},
		{"an absent weekly reset behind the spend wall is unknown too", walledSeat("0.0", lateInstant, "100.0", ""), "unknown"},
		{"both walls up with the 5h instant unreadable: the combined wait is unknown", walledSeat("99.0", "garbage", "100.0", earlyInstant), "unknown"},
		{"a seat blocked by the 5h window alone still quotes the 5h reset", walledSeat("99.0", earlyInstant, "40.0", lateInstant), "5h"},
	}
	for _, row := range rows {
		scene := newScene(t).seat(t, "e1", row.cache)
		member := scene.memberOf("e1", "")
		wait := blockResetOf(member.Facts, member.ModelWindow, scene.ranker())
		got := "unknown"
		switch {
		case !wait.IsMeasured():
		case wait == member.Facts.Week.ResetsInSeconds:
			got = "weekly"
		case wait == member.Facts.FiveHour.ResetsInSeconds:
			got = "5h"
		default:
			got = "neither: " + wait.Text()
		}
		if got != row.want {
			t.Errorf("%s: the block reset is %s, want %s", row.name, got, row.want)
		}
	}
}

// The table's row "...and the block reset reads the same validated value". The block reset is the
// knob's second reader. The seat is at 17% of its week with its spend past the limit: read as the
// shell reads a bare word, `oops` is 0, the week is then "spent", the seat is behind a week wall and
// its wait is the week's. Validated, the knob is 100 and the wait is the 5h window's.
func TestBlockResetReadsTheValidatedWeekSpentKnob(t *testing.T) {
	const spendPastItsLimit = `{"enabled":true,"used":275.23,"limit":275.0}`
	scene := newScene(t)
	usageCache := fmt.Sprintf(`{%s,"seven_day":%s,"spend":%s}`,
		reference.FreshFiveHour, reference.Window(scene.now, "17.0", inOneDay), spendPastItsLimit)
	scene.seat(t, "a1", usageCache)

	unusable := scene.with(tuning.WeekSpentVariable, "oops")
	member := unusable.memberOf("a1", "")
	if wait := blockResetOf(member.Facts, member.ModelWindow, unusable.ranker()); wait != member.Facts.FiveHour.ResetsInSeconds {
		t.Errorf("with an unusable knob the block reset is %s, want the 5h reset %s",
			wait.Text(), member.Facts.FiveHour.ResetsInSeconds.Text())
	}

	// A usable value must still be honoured, or the row above passes for the wrong reason.
	armed := scene.with(tuning.WeekSpentVariable, "10")
	member = armed.memberOf("a1", "")
	if wait := blockResetOf(member.Facts, member.ModelWindow, armed.ranker()); wait != member.Facts.Week.ResetsInSeconds {
		t.Errorf("with the knob at 10 the block reset is %s, want the week's reset %s",
			wait.Text(), member.Facts.Week.ResetsInSeconds.Text())
	}
}

// The table's "exhaustion" rows: name the soonest reset, and name no time when none is known.
func TestLeastBadNamesTheSoonestKnownReset(t *testing.T) {
	const (
		resetsIn2099 = `{"five_hour":{"utilization":99.0,"resets_at":"2099-01-01T00:00:00.000000+00:00"}}`
		resetsIn2098 = `{"five_hour":{"utilization":99.0,"resets_at":"2098-01-01T00:00:00.000000+00:00"}}`
	)
	leastBad := func(scene *scene, profiles ...string) (string, reading.Integer) {
		members := make([]*Member, len(profiles))
		for index, profile := range profiles {
			members[index] = scene.memberOf(profile, "")
		}
		return leastBadOf(members, scene.ranker())
	}

	scene := newScene(t).seat(t, "a1", resetsIn2099).seat(t, "b2", resetsIn2098)
	profile, wait := leastBad(scene, "a1", "b2")
	if profile != "b2" || !wait.IsMeasured() {
		t.Errorf("the soonest reset wins and is named: got %q with wait %s, want b2 with a known wait", profile, wait.Text())
	}

	// A seat that might free up in minutes is a better bet than one nobody can time.
	scene = newScene(t).seat(t, "a1", fiveHourAt("99.0")).seat(t, "b2", resetsIn2099)
	if profile, _ := leastBad(scene, "a1", "b2"); profile != "b2" {
		t.Errorf("a known reset is preferred over an unknown one: got %q, want b2", profile)
	}
	// Listing the known one first is what exercises an unknown overwriting it.
	if profile, _ := leastBad(scene, "b2", "a1"); profile != "b2" {
		t.Errorf("whatever the order they are considered in: got %q, want b2", profile)
	}

	scene = newScene(t).seat(t, "a1", fiveHourAt("99.0")).seat(t, "b2", fiveHourAt("98.0"))
	profile, wait = leastBad(scene, "a1", "b2")
	if profile != "a1" || wait.IsMeasured() {
		t.Errorf("with no known reset a seat is still named and no time invented: got %q with wait %s, want a1 and unknown", profile, wait.Text())
	}

	// Behind the spend wall it is the week that has to reset. Both 5h windows reset at the same far
	// instant, so a choice by the 5h reset alone ties and keeps the first name.
	const inTwoDays = 172800
	scene = newScene(t)
	for profile, weekResetsIn := range map[string]int64{"a1": inTwoDays, "b2": inOneDay} {
		scene.seat(t, profile, fmt.Sprintf(`{%s,"seven_day":%s,"spend":%s}`,
			reference.FreshFiveHour, reference.Window(scene.now, "100.0", weekResetsIn), reference.SpendAtLimit))
	}
	if profile, _ := leastBad(scene, "a1", "b2"); profile != "b2" {
		t.Errorf("behind the spend wall, the soonest weekly reset is least bad: got %q, want b2", profile)
	}
}

// The reset formatter returns nothing for an unknown wait, never a date built from nothing.
func TestResetTextInventsNoTime(t *testing.T) {
	scene := newScene(t)
	p := &picker{environment: scene.environment()}
	if got := p.resetText(reading.Integer{}); got != "" {
		t.Errorf("an unknown wait is printed as %q, want nothing", got)
	}
	const (
		earlyInstantEpoch = 4053674070 // 2098-06-15T12:34:30Z
		untilEarlyInstant = 600
	)
	p.environment.Now = earlyInstantEpoch - untilEarlyInstant
	if got := p.resetText(reading.MeasuredInteger(untilEarlyInstant)); got != earlyInstantText {
		t.Errorf("a wait that ends at %s is printed as %q, want %q", earlyInstant, got, earlyInstantText)
	}
}

// The table's model-window rows on the wall and its reset.
func TestWallKindAndBlockResetForAModelWall(t *testing.T) {
	scene := newScene(t)
	scene.seat(t, "a1", teamSeat(scene.now, "", reference.FableWindows(scene.now, "100.0", reference.HealthyWeekResetSeconds), reference.SpendAtLimit))
	scene.seat(t, "g7", reference.TeamSeat{
		WeeklyScoped: reference.FableWindows(scene.now, "100.0", reference.HealthyWeekResetSeconds),
		Spend:        reference.SpendAtLimit,
		SevenDay:     reference.Window(scene.now, "100.0", reference.HealthyWeekResetSeconds),
	}.Cache(scene.now))

	wallKind := func(profile, model string) WallKind {
		member := scene.memberOf(profile, model)
		return wallKindOf(member.Facts, member.ModelWindow, scene.ranker())
	}
	if got := wallKind("a1", "fable"); got != WallModel {
		t.Errorf("a model wall is %q, want %q", got, WallModel)
	}
	if got := wallKind("g7", "fable"); got != WallWeek {
		t.Errorf("behind both walls the kind is %q, want %q", got, WallWeek)
	}
	if wait := blockResetIn(scene, "a1", "fable"); !wait.IsMeasured() || wait.Value <= farOffSeconds {
		t.Errorf("a model wall waits %s, want its own window's reset, days away", wait.Text())
	}
	if _, wait := leastBadOf([]*Member{scene.memberOf("a1", "fable")}, scene.ranker()); !wait.IsMeasured() || wait.Value <= farOffSeconds {
		t.Errorf("the least-bad seat's reset is %s, want the model wall's own, days away", wait.Text())
	}
}
