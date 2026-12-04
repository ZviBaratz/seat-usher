package admitting

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/ZviBaratz/seat-usher/internal/clauthstore"
	"github.com/ZviBaratz/seat-usher/internal/instant"
	"github.com/ZviBaratz/seat-usher/internal/judge"
	"github.com/ZviBaratz/seat-usher/internal/reading"
	"github.com/ZviBaratz/seat-usher/internal/reference"
	"github.com/ZviBaratz/seat-usher/internal/tuning"
)

// What a pinned pick says when the gate admits it.
const (
	pinnedState  = "picked"
	pinnedReason = "pinned with --profile"
	// refusalExitCode is the exit code of every gate refusal.
	refusalExitCode = 2
	// jsonNull is how a field that holds nothing is written.
	jsonNull = reference.JSONNull
)

// sideLane is one lane the gate is asked about, with the settings in force.
type sideLane struct {
	model, effort, minutes string
	variables              map[string]string
	rates                  map[string]string
}

// describe names the lane in a failure.
func (l sideLane) describe() string {
	return fmt.Sprintf("--model %s --effort %s --est-minutes %s, variables %v, rates %v", l.model, l.effort, l.minutes, l.variables, l.rates)
}

// sideSeat is one seat shape of the comparison.
type sideSeat struct {
	what string
	// cache builds the usage cache, and nil leaves the seat unmeasured.
	cache func(now int64) string
	// cacheAgeSeconds is how long before the fixture's moment the cache file was written.
	cacheAgeSeconds int64
	isDisabled      bool
	// isQuarantined puts the seat on clauth's quarantine list. The fixture's list names one seat,
	// so one shape may ask for it.
	isQuarantined bool
	profile       string
}

// TestGateAgreesWithTheReferencePicker puts every seat shape through the zsh picker's command, pinned
// to the seat with `--profile` and gated, and through Decide, and fails on any field that differs.
//
// The zsh picker reads the real clock, more than once in a run, and Decide is given its moment. So
// each printed field is compared on its own against the values Decide gives for every moment the zsh
// run spanned.
func TestGateAgreesWithTheReferencePicker(t *testing.T) {
	dotfiles := reference.Dotfiles(t)
	home := reference.NewHome(t)
	now := nowEpoch()
	seats := installSideSeats(t, home, now)

	comparedFields := 0
	for _, seat := range seats {
		for _, model := range []string{laneModel, opusModel} {
			comparedFields += compareGate(t, dotfiles, home, seat, sideLane{model: model, effort: laneEffort, minutes: laneMinutes})
		}
	}
	for _, lane := range settingLanes() {
		for _, seat := range settingSeats(seats) {
			comparedFields += compareGate(t, dotfiles, home, seat, lane)
		}
	}
	if comparedFields == 0 {
		t.Fatal("no field was compared: the run asserted nothing")
	}
	t.Logf("%d fields compared over %d seat shapes and %d settings", comparedFields, len(seats), len(settingLanes()))
}

// installSideSeats registers every seat shape in one fixture HOME, written at one moment.
func installSideSeats(t *testing.T, home *reference.Home, now int64) []sideSeat {
	t.Helper()
	seats := append(writtenSideSeats(), generatedSideSeats()...)
	for index := range seats {
		seat := &seats[index]
		seat.profile = fmt.Sprintf("s%03d", index)
		usageCache := reference.NoUsageCache
		if seat.cache != nil {
			usageCache = seat.cache(now)
		}
		home.AddProfile(t, seat.profile, usageCache)
		if seat.cache != nil {
			// Always set, never left to the clock: a file written a second after `now` would be a
			// reading from the future to whichever side read the clock first.
			home.SetCacheAge(t, seat.profile, now, seat.cacheAgeSeconds)
		}
		if seat.isDisabled {
			home.WriteProfileConfig(t, seat.profile, "disabled = true\n")
		}
		if seat.isQuarantined {
			home.Quarantine(t, seat.profile)
		}
	}
	return seats
}

// compareGate runs one lane on one seat through both implementations and returns how many fields it
// compared.
func compareGate(t *testing.T, dotfiles string, home *reference.Home, seat sideSeat, lane sideLane) int {
	t.Helper()
	answer := home.RunCommand(t, dotfiles, reference.Command{
		Arguments: []string{
			"--profile", seat.profile, "--dry-run", "--json", "--gate",
			"--model", lane.model, "--effort", lane.effort, "--est-minutes", lane.minutes,
		},
		Variables: lane.variables,
		Rates:     lane.rates,
	})
	where := fmt.Sprintf("seat %s (%s), %s", seat.profile, seat.what, lane.describe())
	printed, err := printedGateFields(answer.Stdout)
	if err != nil {
		t.Errorf("%s: the reference picker's answer cannot be read: %v\nstdout: %s\nstderr: %s", where, err, answer.Stdout, answer.Stderr)
		return 0
	}
	if exitCode := strconv.Itoa(answer.ExitCode); printed["exit_code"] != exitCode {
		t.Errorf("%s: the reference picker exited %s and reported exit_code %s", where, exitCode, printed["exit_code"])
	}

	accepted := map[string]map[string]bool{}
	lookup := func(name string) (string, bool) {
		value, isSet := lane.variables[name]
		return value, isSet
	}
	store := clauthstore.Store{Root: home.ClauthRoot()}
	login := store.Login(seat.profile, store.ReadQuarantine())
	usage := store.ReadUsage(seat.profile)
	knobs := tuning.GateFrom(lookup, lane.rates, lane.model, lane.effort)
	for moment := answer.NotBefore; moment <= answer.NotAfter; moment++ {
		facts := judge.Assess(seat.profile, lane.model, login, usage, moment)
		decision := Decide(facts, tuning.WholeFrom(lane.minutes), knobs)
		for field, value := range gateFieldsOf(seat.profile, lane, facts, decision) {
			if accepted[field] == nil {
				accepted[field] = map[string]bool{}
			}
			accepted[field][value] = true
		}
	}

	compared := 0
	for _, field := range sortedFieldNames(accepted) {
		compared++
		if !accepted[field][printed[field]] {
			t.Errorf("%s: %s\n the reference picker: %s\n          this code: %s", where, field, printed[field], strings.Join(sortedValues(accepted[field]), " or "))
		}
	}
	for field := range printed {
		if _, isCompared := accepted[field]; !isCompared {
			t.Errorf("%s: the reference picker printed %s, which this comparison does not know", where, field)
		}
	}
	return compared
}

// Names of the fields compared: four of the answer's own, and every key of its gate object.
var (
	answerFieldNames = []string{"state", "reason", "exit_code", "profile"}
	gateFieldNames   = []string{
		"model", "effort", "est_minutes", "rate", "projected", "max", "cache_age_s", "cache_max_age_s",
		"resets_at", "model_window", "bills_credits", "spend", "verdict",
	}
)

// gatePrefix marks a field of the gate object.
const gatePrefix = "gate."

// printedGateFields reads the fields this comparison is about out of the picker's JSON answer. Each
// value is kept as JSON text, so that a null, a number and a string can never read as one another.
func printedGateFields(stdout string) (map[string]string, error) {
	answer, err := reference.DecodeAnswer(stdout)
	if err != nil {
		return nil, err
	}
	fields := map[string]string{}
	for _, name := range answerFieldNames {
		value, isPresent := answer[name]
		if !isPresent {
			return nil, fmt.Errorf("the answer has no %q", name)
		}
		fields[name] = jsonText(value)
	}
	gate, isObject := answer["gate"].(map[string]any)
	if !isObject {
		return nil, fmt.Errorf("the answer's gate is %s, want an object", jsonText(answer["gate"]))
	}
	for name, value := range gate {
		fields[gatePrefix+name] = jsonText(value)
	}
	for _, name := range gateFieldNames {
		if _, isPresent := gate[name]; !isPresent {
			return nil, fmt.Errorf("the answer's gate has no %q", name)
		}
	}
	return fields, nil
}

// jsonText is a value as compact JSON text.
func jsonText(value any) string { return reference.JSONText(value) }

// gateFieldsOf is what this code answers for one lane on one seat, field by field, as JSON text.
// It is written out here, apart from the command's own output code, so that the comparison rests on
// the decision and not on a second copy of whatever prints it.
func gateFieldsOf(profile string, lane sideLane, facts judge.Facts, decision Decision) map[string]string {
	fields := map[string]string{
		"state":                        jsonText(pinnedState),
		"reason":                       jsonText(pinnedReason),
		"exit_code":                    "0",
		"profile":                      jsonText(profile),
		gatePrefix + "model":           jsonText(lane.model),
		gatePrefix + "effort":          jsonText(lane.effort),
		gatePrefix + "est_minutes":     numberText(lane.minutes),
		gatePrefix + "rate":            numberText(decision.Settings.RateText),
		gatePrefix + "projected":       integerText(decision.Projected),
		gatePrefix + "max":             numberText(decision.Settings.MaxPercentText),
		gatePrefix + "cache_age_s":     integerText(facts.AgeSeconds),
		gatePrefix + "cache_max_age_s": numberText(decision.Settings.CacheMaxAgeText),
		gatePrefix + "resets_at":       instantJSON(facts.FiveHour.ResetsAtEpoch),
		gatePrefix + "model_window":    jsonNull,
		gatePrefix + "bills_credits":   billingJSON(decision.Billing),
		gatePrefix + "spend":           jsonText(facts.Spend.String()),
		gatePrefix + "verdict":         jsonText(decision.Verdict.String()),
	}
	if decision.Verdict == Refuse {
		fields["state"] = jsonText(decision.State)
		fields["reason"] = jsonText(decision.Reason)
		fields["exit_code"] = strconv.Itoa(refusalExitCode)
		fields["profile"] = jsonNull
	}
	// The aggregate week is named in the reason and never reported as the model's window.
	if window := decision.Window; window != nil && !window.IsAggregate {
		fields[gatePrefix+"model_window"] = fmt.Sprintf(`{"label":%s,"resets_at":%s,"state":%s,"utilization":%s}`,
			jsonText(window.Label), instantJSON(window.ResetsAtEpoch), jsonText(window.State.String()), countText(window.Utilization))
	}
	return fields
}

// numberText is a setting as the picker's JSON reports it: its number, or null.
func numberText(text string) string { return reference.WholeNumberJSON(text) }

// integerText is a figure as JSON: its number, or null when it was not measured.
func integerText(figure reading.Integer) string {
	if !figure.IsMeasured() {
		return jsonNull
	}
	return figure.Text()
}

// countText is a utilization as JSON: its number, or null when it is not a plain count.
func countText(figure reading.Integer) string {
	if !figure.IsCount() {
		return jsonNull
	}
	return figure.Text()
}

// instantJSON is an instant as JSON: RFC 3339 in UTC, or null when there is none.
func instantJSON(epoch reading.Integer) string {
	if !epoch.IsMeasured() {
		return jsonNull
	}
	return jsonText(instant.UTCText(epoch.Value))
}

// billingJSON is what a lane bills as the picker's JSON says it: true, false, or null for unmeasured.
func billingJSON(billing Billing) string {
	switch billing {
	case BillingCredits:
		return "true"
	case BillingNothing:
		return "false"
	default:
		return jsonNull
	}
}

// sortedFieldNames is the fields of a comparison in order, so that failures read the same each run.
func sortedFieldNames(fields map[string]map[string]bool) []string {
	names := make([]string, 0, len(fields))
	for name := range fields {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// sortedValues is a set of accepted values in order.
func sortedValues(values map[string]bool) []string {
	sorted := make([]string, 0, len(values))
	for value := range values {
		sorted = append(sorted, value)
	}
	sort.Strings(sorted)
	return sorted
}
