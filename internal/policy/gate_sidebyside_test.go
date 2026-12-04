package policy

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/ZviBaratz/seat-usher/internal/admitting"
	"github.com/ZviBaratz/seat-usher/internal/instant"
	"github.com/ZviBaratz/seat-usher/internal/reading"
	"github.com/ZviBaratz/seat-usher/internal/reference"
	"github.com/ZviBaratz/seat-usher/internal/tenants"
	"github.com/ZviBaratz/seat-usher/internal/tuning"
)

// gatedScenario is one pool a gated, ranked pick is made from.
type gatedScenario struct {
	name string
	// seats are the registered seats, each with its usage cache and the age of its file.
	seats []gatedSeat
	// pool is the seats tenant t1 may use. Empty means no pool table: every registered seat.
	pool []string
	// activeProfile is the seat clauth's status file names, for the last resort.
	activeProfile string
	variables     map[string]string
}

// gatedSeat is one registered seat of a gated scenario.
type gatedSeat struct {
	profile         string
	cache           func(now int64) string
	cacheAgeSeconds int64
}

// gatedTenant is the tenant a scenario with a pool is picked for.
const gatedTenant = "t1"

// gatedScenarios are the ranked picks the gate is compared on: one for each way a picked seat
// reaches the gate, and one for each way it does not.
func gatedScenarios() []gatedScenario {
	plain := func(fiveHourPercent string) func(int64) string {
		return func(int64) string { return gateSeatCache(fiveHourPercent) }
	}
	fableSpent := func(spend string) func(int64) string {
		return func(now int64) string {
			return teamSeat(now, "", reference.FableWindows(now, "100.0", reference.HealthyWeekResetSeconds), spend)
		}
	}
	maxSeat := func(week, fableWeek string) func(int64) string {
		return func(now int64) string { return reference.MaxSeat{Week: week, FableWeek: fableWeek}.Cache(now) }
	}
	return []gatedScenario{
		{name: "one roomy seat is picked and admitted", seats: []gatedSeat{{"a1", plain("30"), 0}}},
		{name: "one seat the lane would carry past the cap", seats: []gatedSeat{{"a1", plain("40"), 0}}},
		{name: "a reading fresh to the ranker and stale to the gate", seats: []gatedSeat{{"r1", plain("30"), 1000}}},
		{name: "the ranker's choice is refused though another seat would pass",
			seats: []gatedSeat{{"a1", plain("40"), 0}, {"b2", plain("60"), 0}}},
		{name: "a seat walled for the model never reaches the gate", seats: []gatedSeat{{"a1", fableSpent(reference.SpendAtLimit), 0}}},
		{name: "a seat that bills is picked, demoted and admitted", seats: []gatedSeat{{"a1", fableSpent(reference.SpendWithRoom), 0}}},
		{name: "a seat whose spend cannot be read is demoted by the ranker and refused by the gate",
			seats: []gatedSeat{{"a1", fableSpent(reference.NoSpendBlock), 0}}},
		{name: "a seat with no 5h limit is picked and admitted", seats: []gatedSeat{{"a1", maxSeat("65.0", ""), 0}}},
		{name: "a seat with no 5h limit, past its model's window, never reaches the gate",
			seats: []gatedSeat{{"a1", maxSeat("65.0", "100.0"), 0}}},
		{name: "an unmeasured seat is picked from the unknown tier and refused",
			seats: []gatedSeat{{"a1", nil, 0}}},
		{name: "a 5h wall: the least-bad seat is picked and refused",
			seats: []gatedSeat{{"a1", plain("99"), 0}}},
		{name: "the last resort is refused as unmeasured, however healthy its cache",
			seats: []gatedSeat{{"a1", plain("10"), 0}}, pool: []string{"zz"}, activeProfile: "a1"},
		{name: "a pool of one, pinned by its tenant", seats: []gatedSeat{{"a1", plain("30"), 0}, {"b2", plain("5"), 0}}, pool: []string{"a1"}},
		{name: "a setting at fault refuses the picked seat by name",
			seats: []gatedSeat{{"a1", plain("10"), 0}}, variables: map[string]string{tuning.RateDefaultVariable: "abc"}},
		{name: "a spent line at fault is the ranker's fallback and the gate's refusal",
			seats: []gatedSeat{{"a1", plain("10"), 0}}, variables: map[string]string{tuning.WeekSpentVariable: "oops"}},
		{name: "one age limit, set for both", seats: []gatedSeat{{"r1", plain("30"), 1000}},
			variables: map[string]string{tuning.CacheMaxAgeVariable: "20000"}},
		{name: "the door for a spent pool picks a walled seat, and the gate refuses it as a wall",
			seats: []gatedSeat{{"a1", func(now int64) string {
				return weekWallSeat(reference.FreshFiveHour, liveSpentWeek(now), maxSeatSpendOff)
			}, 0}},
			variables: map[string]string{tuning.SpentOKVariable: "1"}},
	}
}

// TestGatedPicksAgreeWithTheReferencePicker makes each ranked, gated pick through the zsh picker's
// command and through Pick and ApplyGate, and fails on any field that differs.
//
// The picker reads the real clock, and Pick is given its moment, so each printed field is compared
// on its own against the answers for every moment the picker's run spanned.
func TestGatedPicksAgreeWithTheReferencePicker(t *testing.T) {
	dotfiles := reference.Dotfiles(t)
	comparedFields := 0
	for _, scenario := range gatedScenarios() {
		comparedFields += compareGatedScenario(t, dotfiles, scenario)
	}
	if comparedFields == 0 {
		t.Fatal("no field was compared: the run asserted nothing")
	}
	t.Logf("%d fields compared over %d gated picks", comparedFields, len(gatedScenarios()))
}

// compareGatedScenario runs one scenario through both implementations and returns how many fields
// it compared.
func compareGatedScenario(t *testing.T, dotfiles string, scenario gatedScenario) int {
	t.Helper()
	scene := newScene(t)
	for _, seat := range scenario.seats {
		usageCache := reference.NoUsageCache
		if seat.cache != nil {
			usageCache = seat.cache(scene.now)
		}
		scene.home.AddProfile(t, seat.profile, usageCache)
		if seat.cache != nil {
			scene.home.SetCacheAge(t, seat.profile, scene.now, seat.cacheAgeSeconds)
		}
	}
	if scenario.activeProfile != "" {
		scene.home.WriteFile(t, statusFile, fmt.Sprintf(`{"active_profile":%q}`+"\n", scenario.activeProfile))
	}
	for name, value := range scenario.variables {
		scene.variables[name] = value
	}
	// Both sides read the machine's load from the same directory, which holds none.
	scene.variables[tuning.ProcRootVariable] = scene.home.MachineWithNoReadings()

	arguments := []string{"--dir", scene.home.Dir, "--dry-run", "--json", "--gate",
		"--model", gatedModel, "--effort", gatedEffort, "--est-minutes", gatedMinutes}
	run := reference.Command{Arguments: arguments, Variables: scenario.variables}
	tenant := ""
	if len(scenario.pool) > 0 {
		tenant = gatedTenant
		scene.table = tenants.Table{Pools: map[string][]string{gatedTenant: scenario.pool}}
		run.Arguments = append(run.Arguments, "--tenant", gatedTenant)
		run.TenantsFile = fmt.Sprintf("typeset -gA CLAUDE_TENANT_POOL\nCLAUDE_TENANT_POOL=( %s %s )\n",
			gatedTenant, reference.Quote(strings.Join(scenario.pool, " ")))
	}
	answer := scene.home.RunCommand(t, dotfiles, run)
	printed, err := printedGatedFields(answer.Stdout)
	if err != nil {
		t.Errorf("%s: the reference picker's answer cannot be read: %v\nstdout: %s\nstderr: %s", scenario.name, err, answer.Stdout, answer.Stderr)
		return 0
	}

	accepted := map[string]map[string]bool{}
	knobs := tuning.GateFrom(scene.lookup, nil, gatedModel, gatedEffort)
	for moment := answer.NotBefore; moment <= answer.NotAfter; moment++ {
		scene.now = moment
		request := Request{Tenant: tenants.Resolution{Tenant: tenant}, Model: gatedModel, IsDryRun: true}
		outcome := Pick(request, scene.environment())
		gateFacts := outcome.Picked.GateFacts()
		decision, wasAsked := outcome.ApplyGate(tuning.WholeFrom(gatedMinutes), knobs)
		for field, value := range gatedFieldsOf(outcome, gateFacts.AgeSeconds, gateFacts.FiveHour.ResetsAtEpoch, decision, wasAsked) {
			if accepted[field] == nil {
				accepted[field] = map[string]bool{}
			}
			accepted[field][value] = true
		}
	}

	compared := 0
	fields := make([]string, 0, len(accepted))
	for field := range accepted {
		fields = append(fields, field)
	}
	sort.Strings(fields)
	for _, field := range fields {
		compared++
		if !accepted[field][printed[field]] {
			values := make([]string, 0, len(accepted[field]))
			for value := range accepted[field] {
				values = append(values, value)
			}
			sort.Strings(values)
			t.Errorf("%s: %s\n the reference picker: %s\n          this code: %s", scenario.name, field, printed[field], strings.Join(values, " or "))
		}
	}
	return compared
}

// Fields of a gated answer that are compared whether or not the gate was asked, and the ones that
// are compared only when it was: what the picker's gate object holds for a pick that ended on no
// seat is the output's business, and is replayed with the command's.
var (
	gatedAnswerFields = []string{"state", "reason", "exit_code", "profile", "class"}
	gatedGateFields   = []string{"rate", "projected", "max", "cache_max_age_s", "bills_credits", "verdict"}
	gatedAskedFields  = []string{"cache_age_s", "resets_at", "model_window"}
)

// gatedPrefix marks a field of the gate object.
const gatedPrefix = "gate."

// printedGatedFields reads the compared fields out of the picker's JSON answer, each as JSON text.
func printedGatedFields(stdout string) (map[string]string, error) {
	answer, err := reference.DecodeAnswer(stdout)
	if err != nil {
		return nil, err
	}
	gate, isObject := answer["gate"].(map[string]any)
	if !isObject {
		return nil, fmt.Errorf("the answer's gate is %s, want an object", reference.JSONText(answer["gate"]))
	}
	fields := map[string]string{}
	for _, name := range gatedAnswerFields {
		fields[name] = reference.JSONText(answer[name])
	}
	for _, name := range append(append([]string{}, gatedGateFields...), gatedAskedFields...) {
		value, isPresent := gate[name]
		if !isPresent {
			return nil, fmt.Errorf("the answer's gate has no %q", name)
		}
		fields[gatedPrefix+name] = reference.JSONText(value)
	}
	return fields, nil
}

// gatedFieldsOf is what this code answers for one gated pick, field by field, as JSON text.
func gatedFieldsOf(outcome Outcome, ageSeconds, fiveHourResetsAt reading.Integer, decision admitting.Decision, wasAsked bool) map[string]string {
	fields := map[string]string{
		"state":     reference.JSONText(outcome.State),
		"reason":    textOrNull(outcome.Reason),
		"exit_code": strconv.Itoa(outcome.ExitCode),
		"profile":   textOrNull(outcome.Profile),
		"class":     textOrNull(outcome.Class),
	}
	if !wasAsked {
		for _, name := range gatedGateFields {
			fields[gatedPrefix+name] = reference.JSONNull
		}
		return fields
	}
	fields[gatedPrefix+"rate"] = reference.WholeNumberJSON(decision.Settings.RateText)
	fields[gatedPrefix+"projected"] = integerOrNull(decision.Projected)
	fields[gatedPrefix+"max"] = reference.WholeNumberJSON(decision.Settings.MaxPercentText)
	fields[gatedPrefix+"cache_max_age_s"] = reference.WholeNumberJSON(decision.Settings.CacheMaxAgeText)
	fields[gatedPrefix+"verdict"] = reference.JSONText(decision.Verdict.String())
	fields[gatedPrefix+"cache_age_s"] = integerOrNull(ageSeconds)
	fields[gatedPrefix+"resets_at"] = reference.JSONNull
	if fiveHourResetsAt.IsMeasured() {
		fields[gatedPrefix+"resets_at"] = reference.JSONText(instant.UTCText(fiveHourResetsAt.Value))
	}
	switch decision.Billing {
	case admitting.BillingCredits:
		fields[gatedPrefix+"bills_credits"] = "true"
	case admitting.BillingNothing:
		fields[gatedPrefix+"bills_credits"] = "false"
	default:
		fields[gatedPrefix+"bills_credits"] = reference.JSONNull
	}
	fields[gatedPrefix+"model_window"] = reference.JSONNull
	if window := decision.Window; window != nil && !window.IsAggregate {
		resetsAt := reference.JSONNull
		if window.ResetsAtEpoch.IsMeasured() {
			resetsAt = reference.JSONText(instant.UTCText(window.ResetsAtEpoch.Value))
		}
		utilization := reference.JSONNull
		if window.Utilization.IsCount() {
			utilization = window.Utilization.Text()
		}
		fields[gatedPrefix+"model_window"] = fmt.Sprintf(`{"label":%s,"resets_at":%s,"state":%s,"utilization":%s}`,
			reference.JSONText(window.Label), resetsAt, reference.JSONText(window.State.String()), utilization)
	}
	return fields
}

// textOrNull is a text as JSON, and null for an empty one: the picker reports nothing as null.
func textOrNull(text string) string {
	if text == "" {
		return reference.JSONNull
	}
	return reference.JSONText(text)
}

// integerOrNull is a figure as JSON: its number, or null when it was not measured.
func integerOrNull(figure reading.Integer) string {
	if !figure.IsMeasured() {
		return reference.JSONNull
	}
	return figure.Text()
}
