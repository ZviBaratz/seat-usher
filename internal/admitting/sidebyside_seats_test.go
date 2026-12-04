package admitting

import (
	"fmt"

	"github.com/ZviBaratz/seat-usher/internal/reference"
	"github.com/ZviBaratz/seat-usher/internal/tuning"
)

// Ages and resets the comparison's seats use, in seconds. None sits near a threshold: the two
// implementations read the clock seconds apart, and a seat at the edge would be on both sides of it.
const (
	sideTwelveMinutes = 720
	sideTwoHours      = 7200
	sideHourAhead     = reference.HealthyFiveHourResetSeconds
	sideWeekAhead     = reference.HealthyWeekResetSeconds
	sideHourAgo       = -3600
)

// sideSeatList collects seat shapes.
type sideSeatList struct{ seats []sideSeat }

// add appends a seat whose cache file is as new as the fixture.
func (l *sideSeatList) add(what string, cache func(now int64) string) {
	l.seats = append(l.seats, sideSeat{what: what, cache: cache})
}

// addAged appends a seat whose cache file was written ageSeconds before the fixture's moment.
func (l *sideSeatList) addAged(what string, cache func(now int64) string, ageSeconds int64) {
	l.seats = append(l.seats, sideSeat{what: what, cache: cache, cacheAgeSeconds: ageSeconds})
}

// writtenSideSeats are the fixtures of the picker's own gate rows, and the odd shapes measured on it
// since. Each is named for what it is about.
func writtenSideSeats() []sideSeat {
	list := &sideSeatList{}
	list.seats = append(list.seats, sideSeat{what: "registered, never measured"})

	// The `gate_profile` fixtures: a Team seat with no fetch stamp, so its reading is as old as its file.
	for _, plain := range []struct {
		fiveHourPercent, resetsAt string
		ageSeconds                int64
	}{
		{"40", farFutureInstant, 0}, {"30", farFutureInstant, 0}, {"50", farFutureInstant, 0}, {"10", farFutureInstant, 0},
		{"30", farFutureInstant, threeHoursInSeconds}, {"30", farFutureInstant, fiveMinutesInSeconds},
		{"30", farFutureInstant, sideTwelveMinutes},
		{"30", farPastInstant, 0}, {"30", noResetKey, 0}, {"30", "not a timestamp", 0},
		{"0", noResetKey, 0}, {"0", "not a timestamp", 0}, {"1", noResetKey, 0},
		{"0", noResetKey, threeHoursInSeconds}, {"0", farPastInstant, 0}, {"30", farPastInstant, threeHoursInSeconds},
		{"-5", farFutureInstant, 0}, {"1e20", farFutureInstant, 0}, {"39.5", farFutureInstant, 0}, {"38.4", farFutureInstant, 0},
		{`"40"`, farFutureInstant, 0}, {"null", farFutureInstant, 0}, {"100", farFutureInstant, 0}, {"250", farFutureInstant, 0},
		{"30", farFutureInstant, sideHourAgo},
		{"30", "0001-01-01T00:00:00Z", 0}, {"30", "9999-12-31T23:59:59Z", 0}, {"30", "12345-01-01T00:00:00Z", 0},
		{"30", "2099-01-01T03:00:00+03:00", 0},
	} {
		what := fmt.Sprintf("plain seat at %s%%, 5h reset %s, file %ds old", plain.fiveHourPercent, plain.resetsAt, plain.ageSeconds)
		list.addAged(what, fixedCache(plainSeatCache(plain.fiveHourPercent, plain.resetsAt)), plain.ageSeconds)
	}
	list.add("a fresh file over a fetch twelve minutes old", func(now int64) string {
		return fmt.Sprintf(`{"five_hour":{"utilization":10,"resets_at":%q},"seven_day":{"utilization":10,"resets_at":"2099-01-06T00:00:00Z"},"fetched_at":%d,"plan":{"tier":"Team"}}`,
			farFutureInstant, reference.MillisAgo(now, sideTwelveMinutes))
	})
	list.add("a fetch stamped a day ahead of the clock", func(now int64) string {
		return fmt.Sprintf(`{"five_hour":{"utilization":10,"resets_at":%q},"seven_day":{"utilization":100,"resets_at":%q},"fetched_at":%d,"spend":%s}`,
			farFutureInstant, reference.ISOAfter(now, sideHourAgo), reference.MillisAgo(now, -86400), reference.SpendAtLimit)
	})
	list.seats = append(list.seats, sideSeat{what: "a disabled seat, pinned anyway", cache: fixedCache(plainSeatCache("30", farFutureInstant)), isDisabled: true})
	// The picker's own table has no row for this one: a pin only warns about a quarantined seat,
	// and the gate then admits it on its windows.
	list.seats = append(list.seats, sideSeat{what: "a quarantined seat, pinned anyway", cache: fixedCache(plainSeatCache("5", farFutureInstant)), isQuarantined: true})

	// The `mk_gate_prof` fixtures: a healthy 5h window, and one thing different in each.
	spend := map[string]string{
		"at its limit": reference.SpendAtLimit, "with room": reference.SpendWithRoom, "off": reference.SpendOff,
		"absent": reference.NoSpendBlock, "off with no amounts": `{"enabled":false}`, "on with no limit": `{"enabled":true,"used":5.0}`,
	}
	for _, spendName := range []string{"at its limit", "with room", "off", "absent", "off with no amounts", "on with no limit"} {
		spendBlock := spend[spendName]
		team := func(what string, build func(now int64) reference.TeamSeat) {
			list.add(what+", spend "+spendName, func(now int64) string {
				seat := build(now)
				seat.Spend = spendBlock
				return seat.Cache(now)
			})
		}
		team("nothing spent", func(int64) reference.TeamSeat { return reference.TeamSeat{} })
		team("fable spent", func(now int64) reference.TeamSeat { return reference.TeamSeat{WeeklyScoped: spentFable(now)} })
		team("fable lapsed", func(now int64) reference.TeamSeat { return reference.TeamSeat{WeeklyScoped: lapsedFable(now)} })
		team("fable lapsed, no fetch stamp", func(now int64) reference.TeamSeat {
			return reference.TeamSeat{WeeklyScoped: lapsedFable(now), OmitFetchedAt: true}
		})
		team("fable spent and undated", func(int64) reference.TeamSeat {
			return reference.TeamSeat{WeeklyScoped: reference.UndatedFableWindows(spentPercent)}
		})
		team("week spent", func(now int64) reference.TeamSeat { return reference.TeamSeat{SevenDay: spentWeek(now)} })
		team("week and fable spent", func(now int64) reference.TeamSeat {
			return reference.TeamSeat{WeeklyScoped: spentFable(now), SevenDay: spentWeek(now)}
		})
		team("week spent and undated", func(int64) reference.TeamSeat { return reference.TeamSeat{SevenDay: `{"utilization":100.0}`} })
		team("week lapsed", func(now int64) reference.TeamSeat {
			return reference.TeamSeat{SevenDay: reference.Window(now, spentPercent, sideHourAgo)}
		})
	}
	withRoom, atLimit := reference.SpendWithRoom, reference.SpendAtLimit
	teamShapes := []struct {
		what  string
		build func(now int64) reference.TeamSeat
	}{
		{"no week at all", func(int64) reference.TeamSeat { return reference.TeamSeat{Spend: withRoom, SevenDay: "null"} }},
		{"only an opus window read", func(now int64) reference.TeamSeat {
			return reference.TeamSeat{WeeklyScoped: windowList(labelledWindow(now, "7d opus", "50.0", sideWeekAhead)), Spend: withRoom, SevenDay: "null"}
		}},
		{"only a fable window read, below the line", func(now int64) reference.TeamSeat {
			return reference.TeamSeat{WeeklyScoped: reference.FableWindows(now, "50.0", sideWeekAhead), Spend: withRoom, SevenDay: "null"}
		}},
		{"a malformed reset listed first", func(now int64) reference.TeamSeat {
			return reference.TeamSeat{WeeklyScoped: windowList(`{"label":"7d opus","utilization":100.0,"resets_at":{"x":1}}`,
				labelledWindow(now, fableLabel, spentPercent, sideWeekAhead)), Spend: atLimit}
		}},
		{"a malformed label listed first", func(now int64) reference.TeamSeat {
			return reference.TeamSeat{WeeklyScoped: windowList(
				fmt.Sprintf(`{"label":["7d fable"],"utilization":100.0,"resets_at":%q}`, reference.ISOAfter(now, sideWeekAhead)),
				labelledWindow(now, fableLabel, spentPercent, sideWeekAhead)), Spend: atLimit}
		}},
		{"fable unreadable", func(now int64) reference.TeamSeat {
			return reference.TeamSeat{WeeklyScoped: reference.FableWindows(now, `"x"`, sideWeekAhead), Spend: withRoom}
		}},
		{"opus unreadable", func(now int64) reference.TeamSeat {
			return reference.TeamSeat{WeeklyScoped: windowList(labelledWindow(now, "7d opus", `"x"`, sideWeekAhead)), Spend: withRoom}
		}},
		{"fable below zero", func(now int64) reference.TeamSeat {
			return reference.TeamSeat{WeeklyScoped: reference.FableWindows(now, "-5", sideWeekAhead), Spend: withRoom}
		}},
		{"fable past what a number holds", func(now int64) reference.TeamSeat {
			return reference.TeamSeat{WeeklyScoped: reference.FableWindows(now, "1e20", sideWeekAhead), Spend: atLimit}
		}},
		{"week below zero", func(now int64) reference.TeamSeat {
			return reference.TeamSeat{Spend: atLimit, SevenDay: reference.Window(now, "-5", sideWeekAhead)}
		}},
		{"fable at 99", func(now int64) reference.TeamSeat {
			return reference.TeamSeat{WeeklyScoped: reference.FableWindows(now, "99.0", sideWeekAhead), Spend: atLimit}
		}},
		{"fable at 60", func(now int64) reference.TeamSeat {
			return reference.TeamSeat{WeeklyScoped: reference.FableWindows(now, "60.0", sideWeekAhead), Spend: atLimit}
		}},
		{"fable at 99.5", func(now int64) reference.TeamSeat {
			return reference.TeamSeat{WeeklyScoped: reference.FableWindows(now, "99.5", sideWeekAhead), Spend: atLimit}
		}},
		{"5h at 90 and fable spent", func(now int64) reference.TeamSeat {
			return reference.TeamSeat{FiveHourUtilization: "90.0", WeeklyScoped: spentFable(now), Spend: atLimit}
		}},
		{"an opus window and a sonnet window spent", func(now int64) reference.TeamSeat {
			return reference.TeamSeat{WeeklyScoped: windowList(labelledWindow(now, "7d opus", spentPercent, sideWeekAhead),
				labelledWindow(now, "7d sonnet 5", spentPercent, sideWeekAhead)), Spend: atLimit}
		}},
		{"a lapsed window listed before a live wall", func(now int64) reference.TeamSeat {
			return reference.TeamSeat{WeeklyScoped: windowList(labelledWindow(now, fableLabel, spentPercent, sideHourAgo),
				labelledWindow(now, "7d 5", spentPercent, sideWeekAhead)), Spend: atLimit}
		}},
		{"an undated window listed before a live wall", func(now int64) reference.TeamSeat {
			return reference.TeamSeat{WeeklyScoped: windowList(undatedWindow(fableLabel, spentPercent),
				labelledWindow(now, "7d 5", spentPercent, sideWeekAhead)), Spend: atLimit}
		}},
		{"two live walls", func(now int64) reference.TeamSeat {
			return reference.TeamSeat{WeeklyScoped: windowList(labelledWindow(now, "7d 5", spentPercent, sideWeekAhead),
				labelledWindow(now, fableLabel, spentPercent, sideWeekAhead)), Spend: atLimit}
		}},
		{"two windows that bill", func(now int64) reference.TeamSeat {
			return reference.TeamSeat{WeeklyScoped: windowList(labelledWindow(now, fableLabel, "100.0", sideWeekAhead),
				labelledWindow(now, "7d 5", "120.0", sideWeekAhead)), Spend: withRoom}
		}},
		{"an unreadable window before an undated one", func(now int64) reference.TeamSeat {
			return reference.TeamSeat{WeeklyScoped: windowList(labelledWindow(now, fableLabel, `"x"`, sideWeekAhead),
				undatedWindow("7d 5", spentPercent)), Spend: atLimit}
		}},
		{"a lapsed window more used than one that bills", func(now int64) reference.TeamSeat {
			return reference.TeamSeat{WeeklyScoped: windowList(labelledWindow(now, fableLabel, "150.0", sideHourAgo),
				labelledWindow(now, "7d 5", spentPercent, sideWeekAhead)), Spend: withRoom}
		}},
		{"a window reset in year 1", func(int64) reference.TeamSeat {
			return reference.TeamSeat{WeeklyScoped: `[{"label":"7d fable","utilization":100.0,"resets_at":"0001-01-01T00:00:00Z"}]`, Spend: atLimit}
		}},
		{"a window reset in a five-digit year", func(int64) reference.TeamSeat {
			return reference.TeamSeat{WeeklyScoped: `[{"label":"7d fable","utilization":100.0,"resets_at":"12345-01-01T00:00:00Z"}]`, Spend: atLimit}
		}},
		{"a label holding a tab", func(now int64) reference.TeamSeat {
			return reference.TeamSeat{WeeklyScoped: windowList(labelledWindow(now, "7d\tfable", spentPercent, sideWeekAhead)), Spend: atLimit}
		}},
		{"a label holding a quote and a backslash", func(now int64) reference.TeamSeat {
			return reference.TeamSeat{WeeklyScoped: windowList(labelledWindow(now, `7d "fable" \ opus`, spentPercent, sideWeekAhead)), Spend: atLimit}
		}},
		{"a label in capitals", func(now int64) reference.TeamSeat {
			return reference.TeamSeat{WeeklyScoped: windowList(labelledWindow(now, "7D FABLE", spentPercent, sideWeekAhead)), Spend: atLimit}
		}},
		{"a reading two hours old, by its fetch stamp", func(int64) reference.TeamSeat {
			return reference.TeamSeat{Spend: withRoom, FetchedSecondsAgo: sideTwoHours}
		}},
	}
	for _, shape := range teamShapes {
		list.add(shape.what, teamSeat(shape.build))
	}
	list.add("a 5h window and spend, with no week key", func(now int64) string {
		return fmt.Sprintf(`{"five_hour":%s,"fetched_at":%d,"spend":%s}`,
			reference.Window(now, "5.0", sideHourAhead), reference.MillisAgo(now, 0), reference.SpendAtLimit)
	})

	// Plans with no 5h limit.
	list.add("max seat, week at 65", maxSeat(reference.MaxSeat{Week: "65.0"}))
	list.add("max seat, week spent", maxSeat(reference.MaxSeat{Week: "100.0"}))
	list.add("max seat, reading fifteen minutes old", maxSeat(reference.MaxSeat{Week: "65.0", FetchedSecondsAgo: fifteenMinutesInSeconds}))
	list.add("max seat, fable spent", maxSeat(reference.MaxSeat{Week: "65.0", FableWeek: "100.0"}))
	list.add("max seat, no fetch stamp", maxSeat(reference.MaxSeat{Week: "65.0", OmitFetchedAt: true}))
	list.add("max seat with only a fable window", func(now int64) string { return reference.ScopedOnlySeatCache(now, "65.0") })
	list.add("max seat with only a fable window, spent", func(now int64) string { return reference.ScopedOnlySeatCache(now, "100.0") })
	list.add("max seat, week lapsed", maxSeatWithOnlyAWeek("100.0", -600))
	list.add("max seat, week unreadable", maxSeatWithOnlyAWeek("null", sideWeekAhead))
	list.add("max seat, week at 40 and nothing else", maxSeatWithOnlyAWeek("40.0", sideWeekAhead))
	list.add("clauth's own flag beside a carried 5h block", func(now int64) string {
		return fmt.Sprintf(`{"no_five_hour_limit":true,"five_hour":%s,"fetched_at":%d,"seven_day":%s,"spend":{"enabled":false,"used":0.0}}`,
			reference.Window(now, "99.0", sideHourAhead), reference.MillisAgo(now, 0), reference.Window(now, "40.0", sideWeekAhead))
	})
	list.add("the flag written as false", func(now int64) string {
		return fmt.Sprintf(`{"no_five_hour_limit":false,"fetched_at":%d,"seven_day":%s,"spend":{"enabled":false,"used":0.0}}`,
			reference.MillisAgo(now, 0), reference.Window(now, "40.0", sideWeekAhead))
	})
	list.add("a cache that is not JSON", fixedCache(`{"five_hour":`))
	list.add("a cache that is an array", fixedCache(`[1,2]`))
	return list.seats
}

// generatedSideSeats sample the cross product of what the gate reads, so that combinations no row
// was written for are still compared. The sample is fixed: the same seats every run.
func generatedSideSeats() []sideSeat {
	const sampleSize, sampleSeed = 60, 20261204
	list := &sideSeatList{}
	generator := sideGenerator{state: sampleSeed}
	for range sampleSize {
		// The choices are drawn now and rendered when the fixture's moment is known.
		fiveHour, week, spend := generator.next(), generator.next(), generator.next()
		windows, stamp, flag := generator.next(), generator.next(), generator.next()
		list.add("sampled", func(now int64) string {
			fiveHours := []string{"", `"five_hour":{"utilization":0.0},`, `"five_hour":{"utilization":33.0},`,
				`"five_hour":` + reference.Window(now, "20.0", sideHourAhead) + `,`,
				`"five_hour":` + reference.Window(now, "45.0", sideHourAhead) + `,`,
				`"five_hour":` + reference.Window(now, "12.0", sideHourAgo) + `,`}
			weeks := []string{"", `"seven_day":` + reference.Window(now, "40.0", sideWeekAhead) + `,`,
				`"seven_day":` + reference.Window(now, "100.0", sideWeekAhead) + `,`,
				`"seven_day":` + reference.Window(now, "100.0", sideHourAgo) + `,`,
				`"seven_day":{"utilization":100.0},`, `"seven_day":` + reference.Window(now, "130.0", sideWeekAhead) + `,`,
				`"seven_day":{"utilization":null,"resets_at":"` + reference.ISOAfter(now, sideWeekAhead) + `"},`}
			spends := []string{"", `"spend":` + reference.SpendWithRoom + `,`, `"spend":` + reference.SpendAtLimit + `,`,
				`"spend":` + reference.SpendOff + `,`}
			windowLists := []string{"", `"weekly_scoped":` + reference.FableWindows(now, "100.0", sideWeekAhead) + `,`,
				`"weekly_scoped":` + reference.UndatedFableWindows("100.0") + `,`,
				`"weekly_scoped":` + reference.FableWindows(now, "23.0", sideWeekAhead) + `,`,
				`"weekly_scoped":` + reference.FableWindows(now, `"x"`, sideWeekAhead) + `,`,
				`"weekly_scoped":` + reference.FableWindows(now, "100.0", sideHourAgo) + `,`,
				`"weekly_scoped":` + windowList(labelledWindow(now, "7d opus", "100.0", sideWeekAhead)) + `,`,
				`"weekly_scoped":` + windowList(labelledWindow(now, "7d opus", "100.0", sideHourAgo), labelledWindow(now, fableLabel, "110.0", sideWeekAhead)) + `,`}
			stamps := []string{"", fmt.Sprintf(`"fetched_at":%d,`, reference.MillisAgo(now, 0)),
				fmt.Sprintf(`"fetched_at":%d,`, reference.MillisAgo(now, 0)),
				fmt.Sprintf(`"fetched_at":%d,`, reference.MillisAgo(now, sideTwoHours))}
			flags := []string{"", "", "", `"no_five_hour_limit":true,`}
			members := choose(fiveHours, fiveHour) + choose(weeks, week) + choose(spends, spend) +
				choose(windowLists, windows) + choose(stamps, stamp) + choose(flags, flag)
			return `{` + members + `"plan":{"tier":"Team"}}`
		})
	}
	return list.seats
}

// choose is the choice a drawn number selects.
func choose(choices []string, drawn uint64) string {
	return choices[drawn%uint64(len(choices))]
}

// sideGenerator is a small fixed-sequence generator, so the sample does not move between runs or
// between Go releases.
type sideGenerator struct{ state uint64 }

// Constants of Knuth's 64-bit linear congruential generator.
const (
	generatorMultiplier = 6364136223846793005
	generatorIncrement  = 1442695040888963407
	generatorShift      = 33
)

// next returns the next drawn number.
func (g *sideGenerator) next() uint64 {
	g.state = g.state*generatorMultiplier + generatorIncrement
	return g.state >> generatorShift
}

// settingSeats are the few seats every setting is tried on: one that a lower cap refuses and one it
// does not, a seat with a spent window that bills, one behind a wall, and one with no 5h limit.
func settingSeats(seats []sideSeat) []sideSeat {
	wanted := map[string]bool{
		"plain seat at 10%, 5h reset " + farFutureInstant + ", file 0s old":   true,
		"plain seat at 30%, 5h reset " + farFutureInstant + ", file 0s old":   true,
		"plain seat at 30%, 5h reset " + farFutureInstant + ", file 300s old": true,
		"fable spent, spend with room":                                        true,
		"fable spent, spend at its limit":                                     true,
		"nothing spent, spend absent":                                         true,
		"max seat, week at 65":                                                true,
	}
	var chosen []sideSeat
	for _, seat := range seats {
		if wanted[seat.what] {
			chosen = append(chosen, seat)
		}
	}
	return chosen
}

// settingLanes are the lanes and settings every setting seat is asked about. Each value is one this
// code reads as the shell does. A number longer than the shell holds is not here: the two differ on
// it on purpose, and that is pinned by its own test.
func settingLanes() []sideLane {
	usual := func(variables map[string]string) sideLane {
		return sideLane{model: laneModel, effort: laneEffort, minutes: laneMinutes, variables: variables}
	}
	one := func(name, value string) sideLane { return usual(map[string]string{name: value}) }
	lanes := []sideLane{}
	for _, maxPercent := range []string{"150", "1x", "0", "095", "00", " 95", "+95", "", "67", "66", "-95", "9.5"} {
		lanes = append(lanes, one(tuning.GateMaxVariable, maxPercent))
	}
	for _, rate := range []string{"abc", "-100", "0", "0115", "20", "1000", "1e3"} {
		lanes = append(lanes, one(tuning.RateDefaultVariable, rate))
	}
	for _, maxAge := range []string{"abc", "20000", "100", "0600", "-1"} {
		lanes = append(lanes, one(tuning.CacheMaxAgeVariable, maxAge))
	}
	for _, spentLine := range []string{"oops", "50", "0", "0100", "-1", "", "101", "20"} {
		lanes = append(lanes, one(tuning.WeekSpentVariable, spentLine))
	}
	lanes = append(lanes,
		usual(map[string]string{tuning.GateMaxVariable: "1x", tuning.RateDefaultVariable: "-100"}),
		usual(map[string]string{tuning.CacheMaxAgeVariable: "abc", tuning.RateDefaultVariable: "0"}),
		usual(map[string]string{tuning.GateMaxVariable: "0", tuning.CacheMaxAgeVariable: "abc", tuning.WeekSpentVariable: "oops"}),
		usual(map[string]string{tuning.WeekSpentVariable: "oops", tuning.GateMaxVariable: "20"}),
		usual(map[string]string{"CLAUDE_PICK_RATES": "claude-fable-5-1:high=1", "CLAUDE_PICK_RATES_OVERRIDE": "claude-fable-5-1:high=1"}),
	)
	for _, minutes := range []string{"1", "7", "120", "030", "600", "100000"} {
		lanes = append(lanes, sideLane{model: laneModel, effort: laneEffort, minutes: minutes})
	}
	fableHigh := laneModel + ":" + laneEffort
	for _, rates := range []map[string]string{
		{fableHigh: "20"}, {fableHigh: "fast"}, {fableHigh: ""}, {fableHigh: "0"}, {fableHigh: "020"}, {fableHigh: "-5"},
		{"claude-fable-5-1:low": "1"}, {"CLAUDE-FABLE-5-1:high": "1"}, {"claude-fable-5-1": "1"},
	} {
		lanes = append(lanes, sideLane{model: laneModel, effort: laneEffort, minutes: laneMinutes, rates: rates})
	}
	lanes = append(lanes,
		sideLane{model: "opus[1m]", effort: "high", minutes: laneMinutes, rates: map[string]string{"opus[1m]:high": "30"}},
		sideLane{model: "a:b", effort: "c", minutes: laneMinutes, rates: map[string]string{"a:b:c": "50"}},
		sideLane{model: "a", effort: "b:c", minutes: laneMinutes, rates: map[string]string{"a:b:c": "50"}},
		sideLane{model: "Fable", effort: "x high", minutes: laneMinutes, rates: map[string]string{"Fable:x high": "40"}},
		sideLane{model: "fablex", effort: laneEffort, minutes: laneMinutes},
		sideLane{model: "claude-fable-5", effort: laneEffort, minutes: laneMinutes},
		sideLane{model: "claude-sonnet-5", effort: "medium", minutes: laneMinutes},
	)
	return lanes
}
