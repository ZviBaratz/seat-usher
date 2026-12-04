package policy

import (
	"fmt"
	"strconv"

	"github.com/ZviBaratz/seat-usher/internal/reference"
	"github.com/ZviBaratz/seat-usher/internal/tenants"
	"github.com/ZviBaratz/seat-usher/internal/tuning"
)

// sideSeat is one seat of a side-by-side scenario.
type sideSeat struct {
	profile string
	// cache builds the seat's usage cache for the moment the fixture is made. Nil is no cache.
	cache func(now int64) string
	// cacheAgeSeconds, when positive, sets the cache file's modification time that far back.
	cacheAgeSeconds int64
	isQuarantined   bool
	isDisabled      bool
	// liveHolders and deadHolders are pidfiles of processes that can and cannot be signalled.
	liveHolders, deadHolders int
	// hasLiveSession adds one of clauth's own live-session files naming this seat.
	hasLiveSession bool
}

// sideMachine is a machine's load, for a scenario that fixtures one.
type sideMachine struct {
	loadAverage, onlineCPUs, swapTotalKB, swapFreeKB string
}

// sideScenario is one fixture both implementations pick from.
type sideScenario struct {
	name  string
	seats []sideSeat
	table tenants.Table
	// tenant is the tenant every pick names. Empty picks with no tenant.
	tenant string
	// resolverState and resolverWhy are what a resolver that named no tenant left behind.
	resolverState, resolverWhy string
	// activeProfile is the profile clauth's status file names. Empty writes no status file.
	activeProfile string
	// ledger is the pick ledger's content before the first pick.
	ledger string
	// machine, when set, is the load both implementations read.
	machine *sideMachine
	// hasNoProfileList removes clauth's profile list, so that quarantines cannot be asked about.
	hasNoProfileList bool
	// files are written last, by path under the fixture HOME, for the shapes no other field
	// builds. ownPIDPlaceholder in a file's content becomes the id of a process that is alive.
	files map[string]string
	// unreadableFiles are files, among those above, that are then made impossible to open.
	unreadableFiles []string
	knobs           map[string]string
}

// ownPIDPlaceholder stands for the test's own process id in a scenario's files.
const ownPIDPlaceholder = "{PID}"

// Clauth's files a scenario may write by hand.
const (
	sideStatusFile       = ".clauth/status.json"
	sideLiveSessionsPath = ".clauth/live_sessions/"
)

// sidePick is one pick put to both implementations.
type sidePick struct {
	isStrict, isForced bool
	model              string
}

// label names a pick in the reference picker's output.
func (p sidePick) label() string {
	return fmt.Sprintf("strict=%s force=%s model=%s", flag(p.isStrict), flag(p.isForced), p.model)
}

// sidePicks are the picks every scenario is put through.
var sidePicks = []sidePick{
	{},
	{isStrict: true},
	{model: "fable"},
	{isStrict: true, model: "fable"},
	{model: "opus"},
	{isStrict: true, isForced: true},
}

// constantCache is a usage cache that does not depend on the moment.
func constantCache(usageCache string) func(int64) string {
	return func(int64) string { return usageCache }
}

// Seat shapes the scenarios are built from. Each is a function of the moment the fixture is made.
var (
	shapeUnmeasured func(int64) string
	shapeLight      = constantCache(fiveHourAt("10.0"))
	shapeRoomy      = constantCache(roomy)
	shapeHalfUsed   = constantCache(fiveHourAndWeek("60.0", "60.0"))
	shapeNearSpent  = constantCache(fiveHourAndWeek("96.0", "100.0"))
	shapeWeekSpent  = constantCache(fiveHourAndWeek("0.0", "100.0"))
	shapeWalledFar  = constantCache(spentFiveHour)
	shapeWalledBare = constantCache(fiveHourAt("99.0"))
	shapeWalledSoon = func(now int64) string {
		return fmt.Sprintf(`{"five_hour":%s,"seven_day":{"utilization":40.0}}`, reference.Window(now, "99.0", 900))
	}
	shapeWalledRolled = func(now int64) string {
		return fmt.Sprintf(`{"five_hour":%s}`, reference.Window(now, "99.0", -30))
	}
	shapeFableWalled = func(now int64) string {
		return teamSeat(now, "0.0", reference.FableWindows(now, "100.0", reference.HealthyWeekResetSeconds), reference.SpendAtLimit)
	}
	shapeFableWalledSoon = func(now int64) string {
		return teamSeat(now, "40.0", reference.FableWindows(now, "100.0", modelWindowResetsSoon), reference.SpendAtLimit)
	}
	shapeFableBilling = func(now int64) string {
		return teamSeat(now, "0.0", reference.FableWindows(now, "100.0", reference.HealthyWeekResetSeconds), reference.SpendWithRoom)
	}
	shapeFableLight = func(now int64) string {
		return teamSeat(now, "40.0", reference.FableWindows(now, "23.0", reference.HealthyWeekResetSeconds), reference.SpendAtLimit)
	}
	shapeFableUndated = func(now int64) string {
		return teamSeat(now, "5.0", reference.UndatedFableWindows("100.0"), reference.SpendAtLimit)
	}
	shapeWeekWalled = func(now int64) string {
		return reference.TeamSeat{Spend: reference.SpendAtLimit, SevenDay: reference.Window(now, "100.0", inOneDay)}.Cache(now)
	}
	shapeWeekWalledUndated = func(now int64) string {
		return reference.TeamSeat{Spend: reference.SpendAtLimit, SevenDay: `{"utilization":100.0,"resets_at":"garbage"}`}.Cache(now)
	}
	shapeWeekBilling = func(now int64) string {
		return reference.TeamSeat{Spend: reference.SpendWithRoom, SevenDay: reference.Window(now, "100.0", inOneDay)}.Cache(now)
	}
	// A week wall and a model wall on one seat, the model's window ending the later of the two.
	shapeWeekAndFableWalled = func(now int64) string {
		return reference.TeamSeat{
			Spend:        reference.SpendAtLimit,
			SevenDay:     reference.Window(now, "100.0", inOneDay),
			WeeklyScoped: reference.FableWindows(now, "100.0", reference.HealthyWeekResetSeconds),
		}.Cache(now)
	}
	shapeMaxBothWalled = func(now int64) string { return reference.MaxSeat{Week: "100.0", FableWeek: "100.0"}.Cache(now) }
	shapeTeamHealthy   = func(now int64) string { return teamSeat(now, "30.0", "", "") }
	shapeTeamStale     = func(now int64) string {
		return reference.TeamSeat{FetchedSecondsAgo: 7200}.Cache(now)
	}
	shapeMaxHealthy = func(now int64) string { return reference.MaxSeat{Week: "65.0"}.Cache(now) }
	shapeMaxWalled  = func(now int64) string { return reference.MaxSeat{Week: "100.0", FableWeek: "92.0"}.Cache(now) }
	shapeMaxFable   = func(now int64) string { return reference.MaxSeat{Week: "65.0", FableWeek: "100.0"}.Cache(now) }
	shapeWeekSoon   = func(now int64) string { return freshFiveHourAndWeek(now, "80.0", inTwelveHours) }
	shapeWeekFar    = func(now int64) string { return freshFiveHourAndWeek(now, "60.0", inSixDays) }
	shapeWeekNearly = func(now int64) string { return freshFiveHourAndWeek(now, "99.0", inFiveDays) }
)

// generatedShapes are the shapes a generated scenario draws its seats from.
var generatedShapes = []func(int64) string{
	shapeUnmeasured, shapeLight, shapeRoomy, shapeHalfUsed, shapeNearSpent, shapeWeekSpent, shapeWalledFar,
	shapeWalledBare, shapeWalledSoon, shapeWalledRolled, shapeFableWalled, shapeFableWalledSoon, shapeFableBilling,
	shapeFableLight, shapeFableUndated, shapeWeekWalled, shapeWeekWalledUndated, shapeWeekBilling, shapeTeamHealthy,
	shapeTeamStale, shapeMaxHealthy, shapeMaxWalled, shapeMaxFable, shapeWeekSoon, shapeWeekFar, shapeWeekNearly,
	shapeWeekAndFableWalled, shapeMaxBothWalled,
}

// seatsOf names a list of shapes a1, b2, c3 and so on, in order.
func seatsOf(shapes ...func(int64) string) []sideSeat {
	seats := make([]sideSeat, len(shapes))
	for index, shape := range shapes {
		seats[index] = sideSeat{profile: seatName(index), cache: shape}
	}
	return seats
}

// seatName is the name of the seat at an index: a1, b2, c3 and so on.
func seatName(index int) string {
	return string(rune('a'+index)) + strconv.Itoa(index+1)
}

// poolOf is a table whose tenant t1 has the pool given.
func poolOf(seats ...string) tenants.Table {
	return tenants.Table{Pools: map[string][]string{"t1": seats}}
}

// loadedMachine is load 24 on 8 threads with half the swap used.
var loadedMachine = &sideMachine{"24.00", "0-7", "8000000", "4000000"}

// writtenScenarios are the scenarios written by hand, one per path through the pick.
func writtenScenarios() []sideScenario {
	liveOnly := seatsOf(shapeRoomy, shapeRoomy)
	liveOnly[0].hasLiveSession = true
	walledForFable := seatsOf(shapeFableWalledSoon, shapeFableWalled)
	fallbackSeats := seatsOf(shapeLight)
	quarantinedActive := seatsOf(shapeLight)
	quarantinedActive[0].isQuarantined = true
	disabledActive := seatsOf(shapeLight)
	disabledActive[0].isDisabled = true
	crowded := seatsOf(shapeRoomy, shapeHalfUsed, shapeLight)
	crowded[0].liveHolders, crowded[0].deadHolders, crowded[0].hasLiveSession = 3, 2, true
	crowded[2].liveHolders = 1
	excludedPair := seatsOf(shapeLight, shapeRoomy)
	excludedPair[0].isQuarantined, excludedPair[1].isDisabled = true, true
	agedCache := seatsOf(shapeRoomy, shapeLight)
	agedCache[0].cacheAgeSeconds = 1800
	oddNames := []sideSeat{
		{profile: "B", cache: shapeRoomy}, {profile: "a.1", cache: shapeRoomy}, {profile: "a_1", cache: shapeRoomy},
		{profile: "a-10", cache: shapeRoomy}, {profile: "a-2", cache: shapeRoomy}, {profile: "A1", cache: shapeRoomy},
	}

	return []sideScenario{
		{name: "an eligible seat and an unmeasured one", seats: seatsOf(shapeLight, shapeUnmeasured)},
		{name: "only unmeasured seats", seats: seatsOf(shapeUnmeasured, shapeUnmeasured, shapeUnmeasured), ledger: "a1\t50\nb2\t40\n"},
		{name: "a tie the ledger breaks", seats: seatsOf(shapeRoomy, shapeRoomy, shapeRoomy),
			ledger: "a1\t1700000000\nb2\t1600000000\nc3\t1650000000\n"},
		{name: "a ledger with lines that are not stamps", seats: seatsOf(shapeRoomy, shapeRoomy, shapeRoomy),
			ledger: "\ta1\t\t90\t\nlonely\n\nb2\t80\nb2\t70\nc3\tword\nd4\t5"},
		{name: "no tie band at all", seats: seatsOf(shapeRoomy, shapeLight, shapeRoomy), ledger: "a1\t9\n",
			knobs: map[string]string{tuning.RoundRobinBandVariable: "0"}},
		{name: "a tie band that takes in every seat", seats: seatsOf(shapeRoomy, shapeHalfUsed, shapeLight), ledger: "a1\t9\nc3\t5\n",
			knobs: map[string]string{tuning.RoundRobinBandVariable: "100000"}},
		{name: "a negative tie band", seats: seatsOf(shapeRoomy, shapeWalledFar), activeProfile: "a1",
			knobs: map[string]string{tuning.RoundRobinBandVariable: "-1"}},
		{name: "a tie band that is a word", seats: seatsOf(shapeRoomy, shapeRoomy), ledger: "a1\t9\n",
			knobs: map[string]string{tuning.RoundRobinBandVariable: "oops"}},
		{name: "a pool that is entirely weekly-spent", seats: seatsOf(shapeWeekSpent, shapeNearSpent, shapeWeekBilling)},
		{name: "consume-first on the weekly axis", seats: seatsOf(shapeWeekFar, shapeWeekSoon, shapeWeekNearly)},
		{name: "a pool behind 5h walls", seats: seatsOf(shapeWalledFar, shapeWalledSoon, shapeWalledBare)},
		{name: "a pool behind 5h walls with no reset known", seats: seatsOf(shapeWalledBare, shapeWalledBare)},
		{name: "a pool whose only wall has rolled", seats: seatsOf(shapeWalledRolled)},
		{name: "a pool behind week walls", seats: seatsOf(shapeWeekWalled, shapeWeekWalledUndated, shapeMaxWalled)},
		{name: "a pool behind week walls, let in anyway", seats: seatsOf(shapeWeekWalled, shapeMaxWalled),
			knobs: map[string]string{tuning.SpentOKVariable: "1"}},
		{name: "a pool walled for the model", seats: walledForFable},
		{name: "a pool walled for the model, let in anyway", seats: walledForFable,
			knobs: map[string]string{tuning.SpentOKVariable: "1"}},
		{name: "a week wall beside a model wall", seats: seatsOf(shapeWeekWalled, shapeFableWalledSoon, shapeMaxFable)},
		{name: "a 5h wall beside a model wall", seats: seatsOf(shapeWalledSoon, shapeFableWalled)},
		{name: "a seat that bills past its model window", seats: seatsOf(shapeFableBilling, shapeFableLight)},
		{name: "only a seat that bills past its model window", seats: seatsOf(shapeFableBilling)},
		{name: "a model window with no readable reset", seats: seatsOf(shapeFableUndated, shapeTeamStale)},
		{name: "seats with no 5h limit", seats: seatsOf(shapeMaxHealthy, shapeMaxFable, shapeTeamHealthy)},

		{name: "a pool that spills", seats: seatsOf(shapeWalledFar, shapeRoomy, shapeWalledSoon),
			table: tenants.Table{Pools: map[string][]string{"t1": {"a1", "c3"}}, Spill: map[string][]string{"t1": {"b2"}}}, tenant: "t1"},
		{name: "a pool whose spill seat is walled too", seats: seatsOf(shapeWalledFar, shapeWalledSoon),
			table: tenants.Table{Pools: map[string][]string{"t1": {"a1"}}, Spill: map[string][]string{"t1": {"b2"}}}, tenant: "t1"},
		{name: "a pool that could spill and need not", seats: seatsOf(shapeWalledFar, shapeRoomy, shapeWeekSpent),
			table: tenants.Table{Pools: map[string][]string{"t1": {"a1", "c3"}}, Spill: map[string][]string{"t1": {"b2"}}}, tenant: "t1"},
		{name: "a walled Max pool that spills", seats: seatsOf(shapeMaxWalled, shapeMaxFable),
			table: tenants.Table{Pools: map[string][]string{"t1": {"a1"}}, Spill: map[string][]string{"t1": {"b2"}}}, tenant: "t1"},
		{name: "a spill seat that is also a pool member", seats: seatsOf(shapeWalledFar, shapeWalledSoon),
			table: tenants.Table{Pools: map[string][]string{"t1": {"a1", "b2"}}, Spill: map[string][]string{"t1": {"b2"}}}, tenant: "t1"},
		{name: "a pool that names nothing, with overflow", seats: seatsOf(shapeRoomy, shapeLight),
			table: tenants.Table{Pools: map[string][]string{"t1": {"zz"}}, Overflow: map[string][]string{"t1": {"b2"}}}, tenant: "t1"},
		{name: "an exhausted pool with overflow it must not use", seats: seatsOf(shapeWalledFar, shapeRoomy),
			table: tenants.Table{Pools: map[string][]string{"t1": {"a1"}}, Overflow: map[string][]string{"t1": {"b2"}}}, tenant: "t1"},
		{name: "a pool and an overflow that both name nothing", seats: seatsOf(shapeRoomy),
			table: tenants.Table{Pools: map[string][]string{"t1": {"zz"}}, Overflow: map[string][]string{"t1": {"yy"}}}, tenant: "t1"},
		{name: "a flat pool", seats: seatsOf(shapeRoomy, shapeLight, shapeHalfUsed), table: tenants.Table{FlatPool: []string{"b2", "c3"}}},
		{name: "a second tenant's pool is not consulted", seats: seatsOf(shapeRoomy, shapeLight),
			table: tenants.Table{Pools: map[string][]string{"t1": {"b2"}, "t2": {"a1"}}}, tenant: "t1"},

		{name: "the last resort", seats: fallbackSeats, table: poolOf("zz"), tenant: "t1", activeProfile: "a1"},
		{name: "the last resort on a Max seat", seats: seatsOf(shapeMaxHealthy), table: poolOf("zz"), tenant: "t1", activeProfile: "a1"},
		{name: "a last resort that is quarantined", seats: quarantinedActive, table: poolOf("zz"), tenant: "t1", activeProfile: "a1"},
		{name: "a last resort that is disabled", seats: disabledActive, table: poolOf("zz"), tenant: "t1", activeProfile: "a1"},
		{name: "a last resort that names no seat", seats: fallbackSeats, table: poolOf("zz"), tenant: "t1", activeProfile: "nosuch"},
		{name: "no last resort at all", seats: fallbackSeats, table: poolOf("zz"), tenant: "t1"},
		{name: "every seat excluded", seats: excludedPair, activeProfile: "b2"},
		{name: "seats behind a week wall and a model wall at once", seats: seatsOf(shapeWeekAndFableWalled, shapeMaxBothWalled)},
		{name: "two walls on one seat beside one wall each", seats: seatsOf(shapeWeekAndFableWalled, shapeFableWalled, shapeWeekWalled, shapeMaxBothWalled)},
		{name: "a status file whose second value names nothing", seats: fallbackSeats, table: poolOf("zz"), tenant: "t1",
			files: map[string]string{sideStatusFile: `{"active_profile":"a1"} {}`}},
		{name: "a status file whose first value names nothing", seats: fallbackSeats, table: poolOf("zz"), tenant: "t1",
			files: map[string]string{sideStatusFile: `null {"active_profile":"a1"}`}},
		{name: "a status file that names two seats", seats: fallbackSeats, table: poolOf("zz"), tenant: "t1",
			files: map[string]string{sideStatusFile: `{"active_profile":"a1"} {"active_profile":"b2"}`}},
		{name: "a status file whose second value is not an object", seats: fallbackSeats, table: poolOf("zz"), tenant: "t1",
			files: map[string]string{sideStatusFile: `{"active_profile":"a1"} [1]`}},
		{name: "a status file that stops being JSON", seats: fallbackSeats, table: poolOf("zz"), tenant: "t1",
			files: map[string]string{sideStatusFile: `{"active_profile":"a1"} {`}},
		{name: "a status file whose name is not text", seats: fallbackSeats, table: poolOf("zz"), tenant: "t1",
			files: map[string]string{sideStatusFile: `{"active_profile":7}`}},
		{name: "several sessions in one live-session file", seats: seatsOf(shapeRoomy, shapeRoomy, shapeRoomy),
			files: map[string]string{sideLiveSessionsPath + "s.json": `{"pid":{PID},"start_profile":"a1"}` + "\n" +
				`{"pid":{PID},"start_profile":"a1","current_member":"b2"}` + "\n" + `{"pid":{PID},"start_profile":"a1"}`}},
		{name: "a live-session file that is not JSON hides the files after it", seats: seatsOf(shapeRoomy, shapeRoomy, shapeRoomy),
			files: map[string]string{
				sideLiveSessionsPath + "a.json": `{"pid":{PID},"start_profile":"a1"}`,
				sideLiveSessionsPath + "b.json": `{"pid":{PID},"start_profile":"b2"} {"pid":`,
				sideLiveSessionsPath + "c.json": `{"pid":{PID},"start_profile":"c3"}`,
			}},
		{name: "a live-session value that runs across two files", seats: seatsOf(shapeRoomy, shapeRoomy, shapeRoomy),
			files: map[string]string{
				sideLiveSessionsPath + "a.json": `{"pid":{PID},`,
				sideLiveSessionsPath + "b.json": `"start_profile":"a1"}`,
				sideLiveSessionsPath + "c.json": `{"pid":{PID},"start_profile":"b2"}`,
			}},
		{name: "a byte order mark at the start of the first live-session file", seats: seatsOf(shapeRoomy, shapeRoomy, shapeRoomy),
			files: map[string]string{
				sideLiveSessionsPath + "a.json": "\ufeff" + `{"pid":{PID},"start_profile":"a1"}`,
				sideLiveSessionsPath + "b.json": `{"pid":{PID},"start_profile":"b2"}`,
			}},
		{name: "a byte order mark in a later live-session file hides it and the files after it", seats: seatsOf(shapeRoomy, shapeRoomy, shapeRoomy),
			files: map[string]string{
				sideLiveSessionsPath + "a.json": `{"pid":{PID},"start_profile":"a1"}`,
				sideLiveSessionsPath + "b.json": "\ufeff" + `{"pid":{PID},"start_profile":"b2"}`,
				sideLiveSessionsPath + "c.json": `{"pid":{PID},"start_profile":"c3"}`,
			}},
		{name: "a live-session file that cannot be opened lets one more value through", seats: seatsOf(shapeRoomy, shapeRoomy, shapeRoomy),
			files: map[string]string{
				sideLiveSessionsPath + "a.json": `{"pid":{PID},"start_profile":"a1"}`,
				sideLiveSessionsPath + "b.json": `{"pid":{PID},"start_profile":"b2"} {"pid":{PID},"start_profile":"b2"}`,
				sideLiveSessionsPath + "c.json": `{"pid":{PID},"start_profile":"c3"}`,
			},
			unreadableFiles: []string{sideLiveSessionsPath + "a.json"}},
		{name: "a 5h threshold that is blank", seats: seatsOf(shapeRoomy, shapeHalfUsed),
			knobs: map[string]string{tuning.FiveHourExhaustedVariable: " "}},
		{name: "live-session values of the wrong shape", seats: seatsOf(shapeRoomy, shapeRoomy, shapeRoomy),
			files: map[string]string{sideLiveSessionsPath + "s.json": `[1] "text" 7 null` +
				` {"pid":"{PID}","start_profile":"a1"}` +
				` {"pid":{PID},"start_profile":{"name":"b2"}}` +
				` {"pid":true,"start_profile":"b2"}` +
				` {"pid":{PID},"start_profile":false,"current_member":null}` +
				` {"pid":{PID},"start_profile":"c3","current_member":false}` +
				` {"start_profile":"c3"} {"pid":{PID}}`}},
		{name: "live-session files the picker's glob passes over", seats: seatsOf(shapeRoomy, shapeRoomy),
			files: map[string]string{
				sideLiveSessionsPath + ".hidden.json":         `{"pid":{PID},"start_profile":"a1"}`,
				sideLiveSessionsPath + "notes.txt":            `{"pid":{PID},"start_profile":"a1"}`,
				sideLiveSessionsPath + "directory.json/x.txt": `{"pid":{PID},"start_profile":"a1"}`,
				sideLiveSessionsPath + "counted.json":         `{"pid":{PID},"start_profile":"b2"}`,
			}},

		{name: "a tenant with no pool entry", seats: seatsOf(shapeLight), table: poolOf("a1"), tenant: "nosuchtenant"},
		{name: "a tenant with an empty pool entry", seats: seatsOf(shapeLight),
			table: tenants.Table{Pools: map[string][]string{"t1": {}, "t2": {"a1"}}}, tenant: "t1"},
		{name: "a table that resolved nothing", seats: seatsOf(shapeLight), table: poolOf("a1"),
			resolverState: "bad-table", resolverWhy: "line 3 is not an assignment"},
		{name: "a table that resolved nothing and said nothing", seats: seatsOf(shapeLight), table: poolOf("a1")},
		{name: "no profiles at all", machine: loadedMachine, knobs: map[string]string{tuning.LoadMaxVariable: "200"}},

		{name: "a loaded machine", seats: seatsOf(shapeLight, shapeRoomy), machine: loadedMachine},
		{name: "a loaded machine past its load ceiling", seats: seatsOf(shapeLight, shapeRoomy), machine: loadedMachine,
			knobs: map[string]string{tuning.LoadMaxVariable: "200"}},
		{name: "a machine past its swap ceiling", seats: seatsOf(shapeLight), machine: &sideMachine{"1.50", "0-3,6", "8000000", "1000000"},
			knobs: map[string]string{tuning.SwapMaxVariable: "70", tuning.SwapWarnVariable: "10", tuning.LoadWarnVariable: "20"}},
		{name: "a ceiling refusal that quotes the quarantine warning", seats: seatsOf(shapeLight), machine: loadedMachine,
			hasNoProfileList: true, knobs: map[string]string{tuning.LoadMaxVariable: "200"}},
		{name: "an exhausted pool on a machine past its ceiling", seats: seatsOf(shapeWalledFar), machine: loadedMachine,
			knobs: map[string]string{tuning.LoadMaxVariable: "200"}},

		{name: "holders move the choice", seats: crowded},
		{name: "a bucket shares its holders", seats: crowded, table: tenants.Table{Buckets: [][]string{{"a1", "b2"}}}},
		{name: "the holder weights", seats: crowded,
			knobs: map[string]string{tuning.HolderWeightVariable: "40", tuning.CrowdWeightVariable: "0"}},
		{name: "a live session only clauth knows of", seats: liveOnly},

		{name: "the week-spent knob armed low", seats: seatsOf(shapeHalfUsed, shapeRoomy, shapeWeekBilling),
			knobs: map[string]string{tuning.WeekSpentVariable: "20"}},
		{name: "the week-spent knob unusable", seats: seatsOf(shapeHalfUsed, shapeWeekSpent),
			knobs: map[string]string{tuning.WeekSpentVariable: "oops"}},
		{name: "the 5h wall moved down", seats: seatsOf(shapeHalfUsed, shapeLight, shapeWalledSoon),
			knobs: map[string]string{tuning.FiveHourExhaustedVariable: "50"}},
		{name: "the inert week knob armed", seats: seatsOf(shapeWeekSpent, shapeNearSpent),
			knobs: map[string]string{tuning.WeekExhaustedVariable: "100"}},
		{name: "a cache past its allowed age", seats: agedCache, knobs: map[string]string{tuning.CacheMaxAgeVariable: "60"}},
		{name: "the score's weights", seats: seatsOf(shapeWeekFar, shapeWeekSoon, shapeHalfUsed, shapeWalledSoon),
			knobs: map[string]string{tuning.ExpireWeightVariable: "0", tuning.WeekLowVariable: "50", tuning.WeekExpireWeightVariable: "10"}},
		{name: "names the shell's locale would order differently", seats: oddNames},
	}
}

// Sizes of the generated sample.
const (
	generatedScenarios  = 60
	generatedSeed       = 20261203
	mostGeneratedSeats  = 5
	oneInFour           = 4
	oneInSix            = 6
	fewestStampedSecond = 1_700_000_000
)

// sampler is a small fixed-sequence generator, so the sample does not move between runs or between
// Go releases.
type sampler struct{ state uint64 }

// Constants of Knuth's 64-bit linear congruential generator.
const (
	samplerMultiplier = 6364136223846793005
	samplerIncrement  = 1442695040888963407
	samplerShift      = 33
)

// below returns the next sampled number in [0, limit).
func (s *sampler) below(limit int) int {
	s.state = s.state*samplerMultiplier + samplerIncrement
	return int((s.state >> samplerShift) % uint64(limit))
}

// generatedSideScenarios are scenarios drawn from the seat shapes, the table shapes and the seat
// states in a fixed pseudo-random order.
func generatedSideScenarios() []sideScenario {
	draw := sampler{state: generatedSeed}
	scenarios := make([]sideScenario, generatedScenarios)
	for index := range scenarios {
		seatCount := 1 + draw.below(mostGeneratedSeats)
		seats := make([]sideSeat, seatCount)
		names := make([]string, seatCount)
		ledger := ""
		for seatIndex := range seats {
			seat := sideSeat{profile: seatName(seatIndex), cache: generatedShapes[draw.below(len(generatedShapes))]}
			seat.isQuarantined = draw.below(oneInSix*2) == 0
			seat.isDisabled = draw.below(oneInSix*2) == 0
			if draw.below(oneInFour) == 0 {
				seat.liveHolders, seat.deadHolders = draw.below(3), draw.below(2)
			}
			seat.hasLiveSession = draw.below(oneInSix) == 0
			if draw.below(2) == 0 {
				ledger += fmt.Sprintf("%s\t%d\n", seat.profile, fewestStampedSecond+draw.below(1000))
			}
			seats[seatIndex], names[seatIndex] = seat, seat.profile
		}
		scenario := sideScenario{name: fmt.Sprintf("generated %02d", index), seats: seats, ledger: ledger}

		switch draw.below(5) {
		case 0: // no table: every registered seat
		case 1:
			scenario.table.FlatPool = names[:1+draw.below(seatCount)]
		case 2:
			scenario.tenant = "t1"
			scenario.table = poolOf(names[:1+draw.below(seatCount)]...)
		case 3:
			poolSize := 1 + draw.below(seatCount)
			scenario.tenant = "t1"
			scenario.table = poolOf(names[:poolSize]...)
			scenario.table.Spill = map[string][]string{"t1": names[poolSize:]}
		case 4:
			scenario.tenant = "t1"
			scenario.table = poolOf("zz")
			scenario.table.Overflow = map[string][]string{"t1": names[:draw.below(seatCount+1)]}
		}
		if draw.below(2) == 0 {
			scenario.activeProfile = names[draw.below(seatCount)]
		}
		if draw.below(oneInSix) == 0 {
			scenario.knobs = map[string]string{tuning.SpentOKVariable: "1"}
		}
		scenarios[index] = scenario
	}
	return scenarios
}
