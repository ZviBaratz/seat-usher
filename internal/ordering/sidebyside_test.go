package ordering

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ZviBaratz/seat-usher/internal/clauthstore"
	"github.com/ZviBaratz/seat-usher/internal/judge"
	"github.com/ZviBaratz/seat-usher/internal/reading"
	"github.com/ZviBaratz/seat-usher/internal/reference"
	"github.com/ZviBaratz/seat-usher/internal/tuning"
)

// The side-by-side run: the same synthetic seats go through today's zsh picker and through this
// code, and every answer must match. It catches a table row that was ported wrongly, and the shapes
// no row covers.
//
// The picker reads the real clock and the code here is handed one, so each comparison accepts the
// answer for any second between the start and the end of the picker's run. Each printed field is
// matched on its own, because one record's fields are computed from several clock reads and a
// second can turn over between two of them.

// Record kinds, one per question put to both implementations.
const (
	metricsRecord = "metrics"
	windowRecord  = "window"
	classRecord   = "class"
)

// recordSeparator separates the fields of one printed record. No fixture holds the character.
const recordSeparator = "\x1f"

// seatsPerReferenceRun bounds one zsh run, so that it ends well inside the run limit and its clock
// bracket stays a second or two wide.
const seatsPerReferenceRun = 16

// The models every corpus seat is judged for, and the shorter list for the generated seats.
var (
	sideBySideModels = []string{"", "fable", "opus", "claude-fable-5-2[1m]", "sonnet", "Opus[1m]", "fablex", "claude-fable-5"}
	generatedModels  = []string{"", "fable", "opus", "claude-fable-5-2[1m]"}
	knobModels       = []string{"", "fable"}
)

// sideBySideSeat is one synthetic seat of the corpus.
type sideBySideSeat struct {
	profile    string
	usageCache string
	// cacheAgeSeconds, when positive, sets the cache file's modification time that far back.
	cacheAgeSeconds int64
	hasNoCredential bool
	// config is the seat's own clauth config, when it has one.
	config string
}

// seatList collects corpus seats and names them in order.
type seatList struct {
	prefix string
	seats  []sideBySideSeat
}

// add appends one seat built from a usage cache.
func (l *seatList) add(usageCache string) *sideBySideSeat {
	l.seats = append(l.seats, sideBySideSeat{
		profile:    fmt.Sprintf("%s%03d", l.prefix, len(l.seats)),
		usageCache: usageCache,
	})
	return &l.seats[len(l.seats)-1]
}

// utf8ByteOrderMark opens a file some editors write. jq skips it, so the picker does.
const utf8ByteOrderMark = "\xef\xbb\xbf"

// quarantinedProfile is the one corpus seat clauth's quarantine list names.
const quarantinedProfile = "quarantined"

// tableSeats are the seats the picker's own test table builds for the rows this step ports.
func tableSeats(now int64) []sideBySideSeat {
	const dayInSeconds, hourInSeconds, weekAhead = 86400, 3600, reference.HealthyWeekResetSeconds
	list := &seatList{prefix: "t"}
	stampNow := reference.MillisAgo(now, 0)
	spentLiveWeek := `"seven_day":` + reference.Window(now, "100.0", dayInSeconds)
	maxPlan := `"plan":{"tier":{"Max":20}}`
	offSpend := `"spend":{"enabled":false,"used":0.0}`

	// metrics rows
	list.add(`{"plan":{"tier":"Team"},"five_hour":{"utilization":10.0,"resets_at":"2099-01-01T00:00:00.000000+00:00"},"seven_day":{"utilization":40.0},"weekly_scoped":[{"label":"7d x","utilization":55.0}]}`)
	list.add(`{"plan":{"tier":{"Max":20}},"five_hour":{"utilization":0.0}}`)
	list.add(`{"five_hour":{"utilization":0.0},"seven_day":{"utilization":2.0}}`)
	list.add(`{"five_hour":{"utilization":5.0,"resets_at":"not a timestamp"}}`)
	list.add(reference.NoUsageCache)
	list.add(`{"seven_day":{"utilization":7.0}}`)
	list.add(fmt.Sprintf(`{"five_hour":{"utilization":5.0},"seven_day":%s,"weekly_scoped":%s}`,
		reference.Window(now, "40.0", 518400), reference.FableWindows(now, "100.0", hourInSeconds)))
	list.add(`{"five_hour":{"utilization":5.0},"seven_day":{"utilization":100.0,"resets_at":"2000-01-01T00:00:00Z"}}`)
	list.add(`{"five_hour":{"utilization":5.0},"seven_day":{"utilization":100.0}}`)
	for _, spend := range []string{
		reference.SpendWithRoom, reference.SpendAtLimit, reference.SpendOff,
		`{"enabled":false,"used":0.0}`, `{"enabled":true,"used":10.0}`, `{"used":1.0,"limit":2.0}`,
		`{"enabled":true,"used":"x","limit":2.0}`,
	} {
		list.add(`{"five_hour":{"utilization":5.0},"spend":` + spend + `}`)
	}
	list.add(`{"five_hour":{"utilization":5.0}}`)
	list.add(`{"five_hour":{"utilization":5.0},"fetched_at":1789759993962,"weekly_scoped":[{"label":"7d sonnet 5","utilization":38.0,"resets_at":"2026-09-21T08:59:59.512214+00:00"}]}`)
	list.add(`{"five_hour":{"utilization":5.0},"weekly_scoped":[{"label":"7d sonnet 5","utilization":63.7}]}`)
	list.add(`{"five_hour":{"utilization":5.0},"weekly_scoped":[7,{"label":7,"utilization":"n"},{"label":"7d fable","utilization":100.0,"resets_at":"X"}]}`)

	// class rows
	list.add(`{"five_hour":{"utilization":97.0}}`)
	list.add(`{"five_hour":{"utilization":96.0}}`)
	list.add(`{"five_hour":{"utilization":0.0},"seven_day":{"utilization":100.0}}`)
	for _, spend := range []string{`{"enabled":true,"used":10.0,"limit":250.0}`, reference.SpendAtLimit, `{"enabled":false,"used":0.0}`} {
		list.add(fmt.Sprintf(`{%s,%s,"spend":%s}`, reference.FreshFiveHour, spentLiveWeek, spend))
	}
	list.add(fmt.Sprintf(`{%s,%s}`, reference.FreshFiveHour, spentLiveWeek))
	list.add(fmt.Sprintf(`{%s,"seven_day":%s,"spend":%s}`,
		reference.FreshFiveHour, reference.Window(now, "17.0", dayInSeconds), reference.SpendAtLimit))
	list.add(fmt.Sprintf(`{%s,"seven_day":{"utilization":100.0,"resets_at":"2000-01-01T00:00:00Z"},"spend":%s}`,
		reference.FreshFiveHour, reference.SpendAtLimit))
	list.add(fmt.Sprintf(`{%s,"seven_day":%s,"weekly_scoped":%s,"spend":%s}`, reference.FreshFiveHour,
		reference.Window(now, "86.0", weekAhead), reference.FableWindows(now, "100.0", weekAhead), reference.SpendWithRoom))
	list.add(fmt.Sprintf(`{%s,"seven_day":%s,"weekly_scoped":%s,"spend":%s}`, reference.FreshFiveHour,
		reference.Window(now, "100.0", 194400), reference.FableWindows(now, "63.0", 194400), reference.SpendAtLimit))
	list.add(`{"five_hour":{"utilization":0.0}}`).cacheAgeSeconds = 1800
	list.add(reference.NoUsageCache).hasNoCredential = true
	list.add(`{"five_hour":{"utilization":0.0}}`).config = "disabled = true\n"
	list.add(`{"five_hour":{"utilization":0.0}}`).config = "# disabled = true\n  label = \"x\"\n"
	list.add(`{"five_hour":{"utilization":0.0}}`).config = "\tdisabled=true\r\n"

	// cache-age rows
	list.add(fmt.Sprintf(`{"five_hour":{"utilization":5.0},"fetched_at":%d}`, reference.MillisAgo(now, 7200)))
	list.add(`{"five_hour":{"utilization":5.0}}`).cacheAgeSeconds = 100
	list.add(fmt.Sprintf(`{"five_hour":{"utilization":5.0},"fetched_at":%d}`, reference.MillisAgo(now, -3600))).cacheAgeSeconds = 2000

	// model-window rows
	for _, seat := range []reference.TeamSeat{
		{WeeklyScoped: reference.FableWindows(now, "100.0", weekAhead), Spend: reference.SpendAtLimit},
		{WeeklyScoped: reference.FableWindows(now, "100.0", weekAhead), Spend: reference.SpendWithRoom},
		{WeeklyScoped: reference.UndatedFableWindows("100.0"), Spend: reference.SpendAtLimit},
		{WeeklyScoped: reference.FableWindows(now, `"x"`, hourInSeconds), Spend: reference.SpendAtLimit},
		{WeeklyScoped: reference.FableWindows(now, "100.0", -60), Spend: reference.SpendAtLimit},
		{WeeklyScoped: reference.FableWindows(now, "23.0", hourInSeconds), Spend: reference.SpendAtLimit},
		{WeeklyScoped: reference.FableWindows(now, "100.0", weekAhead), Spend: reference.SpendOff},
		{WeeklyScoped: reference.FableWindows(now, "100.0", weekAhead), Spend: reference.SpendAtLimit,
			SevenDay: reference.Window(now, "100.0", weekAhead)},
		{WeeklyScoped: fmt.Sprintf(`[{"label":"7d fable","utilization":10.0,"resets_at":%q},{"label":"7d fable 5","utilization":100.0,"resets_at":%q}]`,
			reference.ISOAfter(now, hourInSeconds), reference.ISOAfter(now, hourInSeconds)), Spend: reference.SpendAtLimit},
		{WeeklyScoped: fmt.Sprintf(`[{"label":"7d fable","utilization":100.0},{"label":"7d fable 5","utilization":100.0,"resets_at":%q}]`,
			reference.ISOAfter(now, hourInSeconds)), Spend: reference.SpendAtLimit},
		{WeeklyScoped: fmt.Sprintf(`[{"label":"7d fable","utilization":100.0,"resets_at":%q},{"label":"7d fable 5","utilization":100.0}]`,
			reference.ISOAfter(now, hourInSeconds)), Spend: reference.SpendWithRoom},
		{FiveHourUtilization: "30.0", Spend: reference.SpendWithRoom},
		{FiveHourUtilization: "40.0", WeeklyScoped: reference.FableWindows(now, "100.0", 172800), Spend: reference.SpendAtLimit},
	} {
		list.add(seat.Cache(now))
	}

	// rows for a plan with no 5h limit
	for _, seat := range []reference.MaxSeat{
		{Week: "100.0"}, {Week: "65.0"}, {Week: "65.0", FetchedSecondsAgo: 7200},
		{Week: "65.0", OmitFetchedAt: true}, {Week: "65.0", FableWeek: "100.0"},
		{Week: "100.0", FableWeek: "92.0"}, {Week: "65.0", FetchedSecondsAgo: 900},
	} {
		list.add(seat.Cache(now))
	}
	list.add(fmt.Sprintf(`{%s,"fetched_at":%d,%s}`, maxPlan, stampNow, offSpend))
	list.add(fmt.Sprintf(`{"no_five_hour_limit":true,"five_hour":%s,"fetched_at":%d,"seven_day":%s,%s}`,
		reference.Window(now, "99.0", hourInSeconds), stampNow, reference.Window(now, "40.0", weekAhead), offSpend))
	list.add(reference.ScopedOnlySeatCache(now, "65.0"))
	list.add(reference.ScopedOnlySeatCache(now, "100.0"))
	list.add(fmt.Sprintf(`{%s,"fetched_at":%d,"seven_day":%s,%s}`, maxPlan, stampNow, reference.Window(now, "100.0", -600), offSpend))
	list.add(fmt.Sprintf(`{%s,"fetched_at":%d,"seven_day":{"utilization":null,"resets_at":%q},%s}`,
		maxPlan, stampNow, reference.ISOAfter(now, weekAhead), offSpend))
	for _, flag := range []string{`false`, `"true"`, `null`, `1`, `true`} {
		list.add(fmt.Sprintf(`{"no_five_hour_limit":%s,"fetched_at":%d,"seven_day":%s,%s}`,
			flag, stampNow, reference.Window(now, "40.0", weekAhead), offSpend))
	}
	// A week of negative zero. It is here, among the seats the settings are run over, for the
	// setting that puts the weekly threshold at 0: the reason then prints the figure as it was read.
	list.add(`{"five_hour":{"utilization":5.0},"seven_day":{"utilization":-0.0}}`)
	seats := list.seats
	seats = append(seats, sideBySideSeat{profile: quarantinedProfile, usageCache: `{"five_hour":{"utilization":0.0}}`})
	return seats
}

// shapeSeats are caches whose shape no table row covers: wrong types, odd numbers, text that needs
// escaping. What the picker's reader loses, tolerates or misreads here is today's behaviour too.
func shapeSeats(now int64) []sideBySideSeat {
	list := &seatList{prefix: "s"}
	stampNow := reference.MillisAgo(now, 0)
	liveWeek := reference.Window(now, "40.0", reference.HealthyWeekResetSeconds)
	withFiveHour := func(member string) string { return `{"five_hour":{"utilization":5.0},` + member + `}` }

	for _, wholeCache := range []string{
		`{"five_hour":`, `[]`, `null`, `"text"`, `5`, `true`, `{}`, ` `, `{"five_hour":{"utilization":1.0}} trailing`,
		utf8ByteOrderMark + `{"five_hour":{"utilization":3.0}}`,
		`{"five_hour":{"utilization":1.0},"five_hour":{"utilization":2.0}}`,
	} {
		list.add(wholeCache)
	}
	for _, fiveHour := range []string{
		`7`, `"x"`, `false`, `true`, `null`, `[]`, `{}`,
		`{"utilization":"abc"}`, `{"utilization":false}`, `{"utilization":true}`, `{"utilization":null}`,
		`{"utilization":[1]}`, `{"utilization":-2.5}`, `{"utilization":-0.5}`, `{"utilization":-0.0}`, `{"utilization":99.99}`,
		`{"utilization":96.99999}`, `{"utilization":1e2}`, `{"utilization":250}`, `{"utilization":0}`,
		`{"utilization":1.0,"resets_at":[1]}`, `{"utilization":1.0,"resets_at":{"a":1}}`,
		`{"utilization":1.0,"resets_at":1796300000}`, `{"utilization":1.0,"resets_at":true}`,
		`{"utilization":1.0,"resets_at":false}`, `{"utilization":1.0,"resets_at":""}`,
		`{"utilization":1.0,"resets_at":"2099-01-01T00:00:00+02:00"}`,
		`{"utilization":1.0,"resets_at":"2099-01-01T00:00:00-0530"}`,
		`{"utilization":1.0,"resets_at":"2099-01-01T00:00:00"}`,
		`{"utilization":1.0,"resets_at":"2099-01-01 00:00:00Z"}`,
		`{"utilization":1.0,"resets_at":"2099-01-01T00:00:00.123z"}`,
		`{"utilization":1.0,"resets_at":"a\tb"}`,
	} {
		list.add(`{"five_hour":` + fiveHour + `,"seven_day":` + liveWeek + `}`)
	}
	for _, sevenDay := range []string{
		`"x"`, `7`, `false`, `true`, `null`, `[]`, `{}`,
		`{"utilization":"abc"}`, `{"utilization":true}`, `{"utilization":false}`, `{"utilization":-3.2}`,
		`{"utilization":100.9}`, `{"utilization":101}`, `{"utilization":40,"resets_at":7}`,
		`{"utilization":40,"resets_at":[]}`, `{"utilization":100,"resets_at":"garbage"}`,
	} {
		list.add(withFiveHour(`"seven_day":` + sevenDay + `,"spend":` + reference.SpendAtLimit))
	}
	for _, plan := range []string{
		`3`, `"Team"`, `null`, `[]`, `{}`, `{"tier":null}`, `{"tier":false}`, `{"tier":true}`, `{"tier":5}`,
		`{"tier":5.5}`, `{"tier":""}`, `{"tier":{}}`, `{"tier":{"b":1,"a":2}}`, `{"tier":[1,"x"]}`,
		`{"tier":"a\tb"}`, `{"tier":"back\\slash"}`, `{"tier":"Team Premium"}`,
	} {
		list.add(withFiveHour(`"plan":` + plan))
	}
	for _, spend := range []string{
		`7`, `"x"`, `[]`, `{}`, `{"enabled":"yes","used":1,"limit":2}`, `{"enabled":true,"used":5,"limit":5}`,
		`{"enabled":true,"used":0,"limit":0}`, `{"enabled":true,"used":1.005,"limit":2.675}`,
		`{"enabled":true,"used":1234567.891,"limit":1e7}`, `{"enabled":null,"used":1,"limit":2}`,
		`{"enabled":false}`, `{"enabled":false,"used":"x"}`, `{"enabled":true,"used":-1,"limit":0.004}`,
		`{"enabled":true,"used":0.1,"limit":0.30000000000000004}`,
	} {
		list.add(fmt.Sprintf(`{"five_hour":{"utilization":5.0},"seven_day":%s,"spend":%s}`,
			reference.Window(now, "100.0", reference.HealthyWeekResetSeconds), spend))
	}
	for _, fetchedAt := range []string{
		`"1796300000000"`, `null`, `true`, `-5`, `0`, `1796300000000.7`, `1.7963e12`, `[]`,
		strconv.FormatInt(reference.MillisAgo(now, 59), 10) + `.5`,
		strconv.FormatInt(reference.MillisAgo(now, -60), 10),
		strconv.FormatInt(reference.MillisAgo(now, -61)+999, 10),
		strconv.FormatInt(reference.MillisAgo(now, -120), 10),
	} {
		list.add(withFiveHour(`"fetched_at":` + fetchedAt))
		list.add(fmt.Sprintf(`{"fetched_at":%s,"seven_day":%s}`, fetchedAt, liveWeek))
	}
	for _, weeklyScoped := range []string{
		`7`, `"x"`, `{}`, `null`, `false`, `[]`, `[7,"x",null,[]]`, `{"label":"7d fable","utilization":100}`,
		`[{}]`, `[{"label":"7d fable"}]`, `[{"label":"7d fable","utilization":null}]`,
		`[{"label":"7d fable","utilization":-1}]`, `[{"label":"7d fable","utilization":99.9}]`,
		`[{"label":"7d fable","utilization":100,"resets_at":7}]`,
		`[{"label":"7d fable","utilization":100,"resets_at":"garbage"}]`,
		`[{"label":"7d Fable","utilization":100}]`, `[{"label":"7d  fable","utilization":100}]`,
		`[{"label":"7d fable\tx","utilization":100}]`, `[{"label":"7d fable\nx","utilization":100}]`,
		`[{"label":"7d claude","utilization":100}]`, `[{"label":"fable","utilization":100}]`,
		`[{"label":"7d opus","utilization":100},{"label":"7d fable","utilization":3}]`,
		`[{"label":"7d fable","utilization":100},{"label":"7d fable","utilization":100,"resets_at":"2000-01-01T00:00:00Z"}]`,
		`[{"label":"7d fable","utilization":50},{"label":"7d fable","utilization":60},{"label":"7d fable","utilization":55}]`,
		`[{"label":["7d fable"],"utilization":100}]`,
	} {
		list.add(fmt.Sprintf(`{"five_hour":{"utilization":5.0},"fetched_at":%d,"weekly_scoped":%s,"spend":%s}`,
			stampNow, weeklyScoped, reference.SpendAtLimit))
		list.add(fmt.Sprintf(`{"fetched_at":%d,"weekly_scoped":%s,"spend":%s}`, stampNow, weeklyScoped, reference.SpendOff))
	}
	return list.seats
}

// generatedSeats sample the cross product of the inputs the class reads, so that combinations no
// row was written for are still compared. The sample is fixed: the same seats every run.
func generatedSeats(now int64) []sideBySideSeat {
	const sampleSize, sampleSeed = 150, 20261203
	weekAhead := int64(reference.HealthyWeekResetSeconds)
	fiveHours := []string{"", `"five_hour":{"utilization":0.0},`, `"five_hour":{"utilization":96.0},`,
		`"five_hour":` + reference.Window(now, "97.0", 600) + `,`, `"five_hour":` + reference.Window(now, "100.0", -30) + `,`}
	weeks := []string{"", `"seven_day":` + reference.Window(now, "40.0", weekAhead) + `,`,
		`"seven_day":` + reference.Window(now, "99.0", weekAhead) + `,`,
		`"seven_day":` + reference.Window(now, "100.0", weekAhead) + `,`,
		`"seven_day":` + reference.Window(now, "100.0", -3600) + `,`,
		`"seven_day":{"utilization":100.0},`, `"seven_day":` + reference.Window(now, "101.0", weekAhead) + `,`,
		`"seven_day":{"utilization":null,"resets_at":"` + reference.ISOAfter(now, weekAhead) + `"},`}
	spends := []string{"", `"spend":` + reference.SpendWithRoom + `,`, `"spend":` + reference.SpendAtLimit + `,`,
		`"spend":` + reference.SpendOff + `,`}
	windows := []string{"", `"weekly_scoped":` + reference.FableWindows(now, "100.0", weekAhead) + `,`,
		`"weekly_scoped":` + reference.UndatedFableWindows("100.0") + `,`,
		`"weekly_scoped":` + reference.FableWindows(now, "23.0", weekAhead) + `,`,
		`"weekly_scoped":` + reference.FableWindows(now, `"x"`, weekAhead) + `,`,
		`"weekly_scoped":` + reference.FableWindows(now, "100.0", -60) + `,`,
		`"weekly_scoped":[{"label":"7d opus","utilization":100.0,"resets_at":"` + reference.ISOAfter(now, weekAhead) + `"}],`}
	stamps := []string{"", fmt.Sprintf(`"fetched_at":%d,`, reference.MillisAgo(now, 0)),
		fmt.Sprintf(`"fetched_at":%d,`, reference.MillisAgo(now, 7200))}
	flags := []string{"", "", "", `"no_five_hour_limit":true,`}

	list := &seatList{prefix: "g"}
	generator := sampleGenerator{state: sampleSeed}
	for range sampleSize {
		members := generator.pick(fiveHours) + generator.pick(weeks) + generator.pick(spends) +
			generator.pick(windows) + generator.pick(stamps) + generator.pick(flags)
		list.add(`{` + members + `"plan":{"tier":"Team"}}`)
	}
	return list.seats
}

// sampleGenerator is a small fixed-sequence generator, so the sample does not move between runs or
// between Go releases.
type sampleGenerator struct{ state uint64 }

// Constants of Knuth's 64-bit linear congruential generator.
const (
	generatorMultiplier = 6364136223846793005
	generatorIncrement  = 1442695040888963407
	generatorShift      = 33
)

// pick returns the next sampled choice.
func (g *sampleGenerator) pick(choices []string) string {
	g.state = g.state*generatorMultiplier + generatorIncrement
	return choices[(g.state>>generatorShift)%uint64(len(choices))]
}

// knobSetting is one environment the ranker's knobs are read from, for both implementations.
type knobSetting map[string]string

// sideBySideKnobs are the settings the table seats are compared under. Each holds values this code
// reads as the shell does; the values it deliberately reads differently (a fraction, an expression)
// are listed in docs/parity.md and are not here.
var sideBySideKnobs = []knobSetting{
	{tuning.WeekSpentVariable: "20"},
	{tuning.WeekSpentVariable: "oops"},
	{tuning.WeekSpentVariable: "-1"},
	{tuning.WeekSpentVariable: "0"},
	{tuning.CacheMaxAgeVariable: "60"},
	{tuning.CacheMaxAgeVariable: "oops"},
	{tuning.FiveHourExhaustedVariable: "5"},
	{tuning.FiveHourExhaustedVariable: "oops"},
	{tuning.FiveHourExhaustedVariable: " 30 "},
	{tuning.FiveHourExhaustedVariable: " "},
	{tuning.WeekExhaustedVariable: "0"},
	{tuning.WeekExhaustedVariable: "100"},
	{tuning.WeekExhaustedVariable: "-5"},
	{tuning.WeekExhaustedVariable: "+40", tuning.WeekSpentVariable: "40", tuning.CacheMaxAgeVariable: "100000"},
}

func TestSeatVerdictsAgreeWithTheReferencePicker(t *testing.T) {
	dotfiles := reference.Dotfiles(t)
	home := reference.NewHome(t)
	now := time.Now().Unix()
	corpus := []struct {
		name   string
		seats  []sideBySideSeat
		models []string
	}{
		{"table seats", tableSeats(now), sideBySideModels},
		{"shape seats", shapeSeats(now), sideBySideModels},
		{"generated seats", generatedSeats(now), generatedModels},
	}
	for _, group := range corpus {
		installSeats(t, home, group.seats, now)
	}
	home.Quarantine(t, quarantinedProfile)

	for _, group := range corpus {
		t.Run(group.name, func(t *testing.T) {
			compareSeats(t, dotfiles, home, group.seats, group.models, nil)
		})
	}
	for _, knobs := range sideBySideKnobs {
		t.Run("table seats under "+knobAssignments(knobs), func(t *testing.T) {
			compareSeats(t, dotfiles, home, corpus[0].seats, knobModels, knobs)
		})
	}
}

// installSeats writes every corpus seat into the fixture.
func installSeats(t *testing.T, home *reference.Home, seats []sideBySideSeat, now int64) {
	t.Helper()
	for _, seat := range seats {
		if seat.hasNoCredential {
			home.AddProfileWithoutCredential(t, seat.profile, seat.usageCache)
		} else {
			home.AddProfile(t, seat.profile, seat.usageCache)
		}
		if seat.config != "" {
			home.WriteProfileConfig(t, seat.profile, seat.config)
		}
		if seat.cacheAgeSeconds > 0 {
			home.SetCacheAge(t, seat.profile, now, seat.cacheAgeSeconds)
		}
	}
}

// compareSeats puts every seat through both implementations, a few seats per zsh run.
func compareSeats(t *testing.T, dotfiles string, home *reference.Home, seats []sideBySideSeat, models []string, knobs knobSetting) {
	t.Helper()
	ranker := knobsFrom(knobs)
	store := clauthstore.Store{Root: home.ClauthRoot()}
	quarantine := store.ReadQuarantine()
	comparedRecords := 0
	for chunk := range slices.Chunk(seats, seatsPerReferenceRun) {
		profiles := make([]string, len(chunk))
		for index, seat := range chunk {
			profiles[index] = seat.profile
		}
		answer := home.RunFunctions(t, dotfiles, referenceSnippet(profiles, models, knobs))
		printed := printedRecords(t, answer)
		for _, seat := range chunk {
			usage := store.ReadUsage(seat.profile)
			login := store.Login(seat.profile, quarantine)
			for _, model := range models {
				accepted := acceptedRecords(seat.profile, model, login, usage, ranker, answer)
				for key, acceptedFields := range accepted {
					comparedRecords++
					compareRecord(t, seat, key, printed[key], acceptedFields)
				}
			}
		}
	}
	if comparedRecords == 0 {
		t.Fatal("no record was compared: the run asserted nothing")
	}
	t.Logf("%d records compared", comparedRecords)
}

// knobAssignments is the knob setting as zsh assignments, one per line, in a stable order.
func knobAssignments(knobs knobSetting) string {
	names := make([]string, 0, len(knobs))
	for name := range knobs {
		names = append(names, name)
	}
	slices.Sort(names)
	assignments := make([]string, len(names))
	for index, name := range names {
		assignments[index] = name + "=" + reference.Quote(knobs[name])
	}
	return strings.Join(assignments, "\n")
}

// referenceSnippet is the zsh that prints one metrics record per seat and one window record and one
// class record per seat and model.
//
// The knobs are plain assignments, not a `VAR=x command` prefix: a prefix lasts for that one command,
// and the picker's functions read them several calls down.
func referenceSnippet(profiles, models []string, knobs knobSetting) string {
	quotedProfiles := make([]string, len(profiles))
	for index, profile := range profiles {
		quotedProfiles[index] = reference.Quote(profile)
	}
	quotedModels := make([]string, len(models))
	for index, model := range models {
		quotedModels[index] = reference.Quote(model)
	}
	metricsFields := []string{"$p", "$_CPM_U5", "$_CPM_R5", "$_CPM_R5_AT", "$_CPM_UW", "$_CPM_RW", "$_CPM_RW_AT",
		"$_CPM_AGE", "$_CPM_TIER", "$_CPM_SPEND", "$_CPM_SPEND_TXT", "$_CPM_FETCHED", "$_CPM_NO_5H_LIMIT"}
	windowFields := []string{"$p", "$m", "$_CPM_MW_VERDICT", "$_CPM_MW_STATE", "$_CPM_MW_LABEL", "$_CPM_MW_UTIL",
		"$_CPM_MW_RESET", "$_CPM_MW_RESET_AT", "$_CPM_MW_WHY"}
	const zshSeparator = "${sep}"
	return strings.Join([]string{
		`sep=$'\x1f'`,
		knobAssignments(knobs),
		"for p in " + strings.Join(quotedProfiles, " ") + "; do",
		`  _claude_profile_metrics "$p" >/dev/null 2>&1`,
		`  print -r -- "` + metricsRecord + zshSeparator + strings.Join(metricsFields, zshSeparator) + `"`,
		"  for m in " + strings.Join(quotedModels, " ") + "; do",
		`    _claude_pick_model_window "$m"`,
		`    print -r -- "` + windowRecord + zshSeparator + strings.Join(windowFields, zshSeparator) + `"`,
		`    print -r -- "` + classRecord + zshSeparator + `$p` + zshSeparator + `$m` + zshSeparator + `$(_claude_pick_class "$p" "$m")"`,
		"  done",
		"done",
	}, "\n")
}

// recordKey names one record: its kind, its seat and, for a record that has one, its model.
type recordKey struct {
	kind, profile, model string
}

// printedRecords indexes what the reference picker printed by record.
func printedRecords(t *testing.T, answer reference.Answer) map[recordKey][]string {
	t.Helper()
	// Field counts after the kind: the seat, then the model for the two kinds that have one.
	const metricsKeyFields, modelKeyFields = 1, 2
	records := map[recordKey][]string{}
	for _, line := range answer.Lines() {
		fields := strings.Split(line, recordSeparator)
		kind := fields[0]
		keyFields := modelKeyFields
		if kind == metricsRecord {
			keyFields = metricsKeyFields
		}
		if len(fields) < 1+keyFields {
			t.Fatalf("the reference picker printed a line that is not a record: %q", line)
		}
		key := recordKey{kind: kind, profile: fields[1]}
		if kind != metricsRecord {
			key.model = fields[2]
		}
		records[key] = fields[1+keyFields:]
	}
	return records
}

// acceptedRecords is, per record, the set of values each field may hold: one per second of the
// reference run's clock bracket.
func acceptedRecords(profile, model string, login clauthstore.LoginState, usage clauthstore.Usage, ranker tuning.Ranker, answer reference.Answer) map[recordKey][]map[string]bool {
	accepted := map[recordKey][]map[string]bool{}
	accept := func(key recordKey, fields []string) {
		if accepted[key] == nil {
			accepted[key] = make([]map[string]bool, len(fields))
			for index := range fields {
				accepted[key][index] = map[string]bool{}
			}
		}
		for index, field := range fields {
			accepted[key][index][field] = true
		}
	}
	for second := answer.NotBefore; second <= answer.NotAfter; second++ {
		facts := judge.Assess(profile, model, login, usage, second)
		if model == "" {
			// The metrics record has no model; it is rendered once, beside the empty one.
			accept(recordKey{kind: metricsRecord, profile: profile}, metricsFieldsOf(facts))
		}
		accept(recordKey{kind: windowRecord, profile: profile, model: model}, windowFieldsOf(JudgeModelWindow(facts, ranker)))
		accept(recordKey{kind: classRecord, profile: profile, model: model}, []string{Classify(facts, ranker).String()})
	}
	return accepted
}

// compareRecord fails the test for each field of one record the reference picker printed differently.
func compareRecord(t *testing.T, seat sideBySideSeat, key recordKey, printed []string, accepted []map[string]bool) {
	t.Helper()
	describe := func() string {
		return fmt.Sprintf("%s of %s for model %q (cache %s)", key.kind, key.profile, key.model, seat.usageCache)
	}
	if printed == nil {
		t.Errorf("%s: the reference picker printed no such record", describe())
		return
	}
	if len(printed) != len(accepted) {
		t.Errorf("%s: the reference picker printed %d fields %q, and this code has %d", describe(), len(printed), printed, len(accepted))
		return
	}
	for index, field := range printed {
		if accepted[index][field] {
			continue
		}
		t.Errorf("%s: field %d is %q in the reference picker and %q here", describe(), index, field, acceptedValues(accepted[index]))
	}
}

// acceptedValues lists a field's accepted values in a stable order, for a failure message.
func acceptedValues(accepted map[string]bool) []string {
	values := make([]string, 0, len(accepted))
	for value := range accepted {
		values = append(values, value)
	}
	slices.Sort(values)
	return values
}

// metricsFieldsOf prints a seat's facts as the picker's metrics variables hold them.
func metricsFieldsOf(facts judge.Facts) []string {
	noFiveHourLimit := "0"
	if facts.NoFiveHourLimit {
		noFiveHourLimit = "1"
	}
	fetched := unknownText
	if facts.FetchedAtMillis.IsCount() {
		fetched = figureText(facts.FetchedAtMillis)
	}
	tier := unknownText
	if facts.PlanTier.IsMeasured() {
		tier = facts.PlanTier.Value
	}
	return []string{
		figureText(facts.FiveHour.Utilization),
		figureText(facts.FiveHour.ResetsInSeconds),
		figureText(facts.FiveHour.ResetsAtEpoch),
		figureText(facts.Week.Utilization),
		figureText(facts.Week.ResetsInSeconds),
		figureText(facts.Week.ResetsAtEpoch),
		figureText(facts.AgeSeconds),
		tier,
		facts.Spend.String(),
		facts.SpendText,
		fetched,
		noFiveHourLimit,
	}
}

// windowFieldsOf prints a model-window verdict as the picker's seven output variables hold it.
func windowFieldsOf(verdict ModelWindowVerdict) []string {
	if !verdict.HasWindow() {
		return []string{verdict.Kind.String(), "", "", unknownText, unknownText, unknownText, ""}
	}
	return []string{
		verdict.Kind.String(),
		verdict.State.String(),
		verdict.Label,
		figureText(verdict.Utilization),
		figureText(verdict.ResetsInSeconds),
		figureText(verdict.ResetsAtEpoch),
		verdict.Why,
	}
}

// figureText prints a figure as the picker holds it.
func figureText(figure reading.Integer) string { return figure.Text() }
