package clauthstore

import (
	"math"
	"os"
	"strconv"

	"github.com/ZviBaratz/seat-usher/internal/reading"
)

// SpendState is what a seat's pay-as-you-go block says about billing past a spent window.
type SpendState int

const (
	// SpendUnknown means the cache says nothing usable about spend. It never counts as a wall.
	SpendUnknown SpendState = iota
	// SpendHeadroom means spend is enabled and below its limit: a spent window bills and keeps working.
	SpendHeadroom
	// SpendNone means spend is enabled and at or past its limit.
	SpendNone
	// SpendDisabled means the seat has no spend limit configured, which is a Max seat's normal state.
	SpendDisabled
)

// String is the picker's own word for the state, as its JSON and its messages spell it.
func (s SpendState) String() string {
	switch s {
	case SpendHeadroom:
		return "headroom"
	case SpendNone:
		return "none"
	case SpendDisabled:
		return "disabled"
	default:
		return "unknown"
	}
}

// ModelWindow is one per-model weekly window from the cache, as written.
type ModelWindow struct {
	// Label names the model, as clauth builds it: "7d fable", "7d sonnet 5".
	Label reading.Text
	// Utilization is the window's percentage used, rounded down.
	Utilization reading.Integer
	// ResetsAt is the instant the window resets, as text.
	ResetsAt reading.Text
}

// Usage is what one profile's usage cache holds. No clock has been applied: how old the reading is,
// how long a window has left and whether it has lapsed are the judge's work.
type Usage struct {
	// Readable is false when there is no reading to use: no cache file, or one the picker's reader
	// fails on as a whole. Every figure below is then absent, and the reading has no age.
	Readable bool

	// FiveHourUtilization and FiveHourResetsAt describe the 5h window. Both are absent on a plan
	// with no 5h limit, whatever the cache holds there.
	FiveHourUtilization reading.Integer
	FiveHourResetsAt    reading.Text

	// WeekUtilization and WeekResetsAt describe the aggregate weekly window alone. A per-model
	// window never raises them.
	WeekUtilization reading.Integer
	WeekResetsAt    reading.Text

	// PlanTier is informational and never a ranking input.
	PlanTier reading.Text

	// Spend is the state of the pay-as-you-go block, and SpendText is "$used of $limit" for messages.
	Spend     SpendState
	SpendText string

	// FetchedAtMillis is when clauth took the reading, in epoch milliseconds. clauth writes it on a
	// live fetch and never on a rewrite that measured nothing, so it is the honest clock.
	FetchedAtMillis reading.Integer

	// ModelWindows are the per-model weekly windows, in the cache's order.
	ModelWindows []ModelWindow

	// NoFiveHourLimit is true when the plan itself has no 5h limit. That is a state, not a missing
	// reading: such a seat is measured by its weekly windows alone.
	NoFiveHourLimit bool

	// ModifiedAt is the cache file's modification time in epoch seconds, the age's fallback clock.
	ModifiedAt reading.Integer
}

// ReadUsage reads one profile's usage cache.
//
// It never fails: a cache that is missing or cannot be read comes back with Readable false, which is
// the answer the picker gives for it.
func (s Store) ReadUsage(profile string) Usage {
	path := s.UsageCachePath(profile)
	raw, err := os.ReadFile(path)
	if err != nil {
		return Usage{}
	}
	usage, err := decodeUsage(raw)
	if err != nil {
		return Usage{}
	}
	if info, err := os.Stat(path); err == nil {
		usage.ModifiedAt = reading.MeasuredInteger(info.ModTime().Unix())
	}
	return usage
}

// decodeUsage reads a usage cache's bytes the way the picker's jq program reads them.
//
// The order of the checks follows that program. Anything it fails on returns errWholeReadingLost,
// because a failed jq prints nothing and the picker is left with no reading for the profile.
func decodeUsage(raw []byte) (Usage, error) {
	root, err := decodeSingleJSONValue(raw)
	if err != nil {
		return Usage{}, err
	}
	// Every field below is read off the root with `.key`, which works on an object and on null and
	// fails on anything else.
	sevenDay, err := jqField(root, "seven_day")
	if err != nil {
		return Usage{}, err
	}
	fiveHour, _ := jqField(root, "five_hour")
	plan, _ := jqField(root, "plan")
	spend, _ := jqField(root, "spend")
	fetchedAt, _ := jqField(root, "fetched_at")
	noFiveHourFlag, _ := jqField(root, "no_five_hour_limit")
	weeklyScoped, _ := jqField(root, "weekly_scoped")

	usage := Usage{Readable: true}
	modelWindowSources := objectMembers(weeklyScoped)
	_, sevenDayIsObject := sevenDay.(jqObject)
	hasWeeklyWindow := sevenDayIsObject || len(modelWindowSources) > 0
	_, fetchedAtIsNumber := jqNumber(fetchedAt)
	usage.NoFiveHourLimit = planHasNoFiveHourWindow(noFiveHourFlag, fiveHour) && fetchedAtIsNumber && hasWeeklyWindow

	if !usage.NoFiveHourLimit {
		// On a plan with no 5h limit any five_hour block is disregarded, unread: it can only be one
		// carried over from before, and clauth itself drops it.
		usage.FiveHourUtilization, usage.FiveHourResetsAt, err = decodeFiveHour(fiveHour)
		if err != nil {
			return Usage{}, err
		}
	}
	usage.WeekUtilization, usage.WeekResetsAt, err = decodeWeek(sevenDay)
	if err != nil {
		return Usage{}, err
	}
	usage.PlanTier, err = decodePlanTier(plan)
	if err != nil {
		return Usage{}, err
	}
	usage.Spend, usage.SpendText = decodeSpend(spend)
	if fetchedAtIsNumber {
		fetchedAtNumber, _ := jqNumber(fetchedAt)
		usage.FetchedAtMillis = flooredInteger(fetchedAtNumber)
	}
	for _, source := range modelWindowSources {
		usage.ModelWindows = append(usage.ModelWindows, decodeModelWindow(source))
	}
	return usage, nil
}

// planHasNoFiveHourWindow is clauth's own verdict when the cache carries it, and the same condition
// read off the windows when it does not.
//
// clauth 0.18 writes `no_five_hour_limit: true` and never writes false, so a cache that carries any
// other value says the plan has a 5h limit. Without the key, or with an explicit null, the plan has
// no 5h limit when the cache has no five_hour block.
func planHasNoFiveHourWindow(flag, fiveHour any) bool {
	if flag == nil {
		return fiveHour == nil
	}
	return jqIsTrue(flag)
}

// objectMembers returns the members of a weekly_scoped value that are objects. A value that is not
// an array has none, and a member that is not an object is dropped rather than failing the reading.
func objectMembers(weeklyScoped any) []jqObject {
	members, isArray := jqOrNull(weeklyScoped).([]any)
	if !isArray {
		return nil
	}
	var objects []jqObject
	for _, member := range members {
		if object, isObject := member.(jqObject); isObject {
			objects = append(objects, object)
		}
	}
	return objects
}

// decodeFiveHour reads the 5h block. A utilization that is present and not a number fails the whole
// reading, as it fails the picker's jq.
func decodeFiveHour(fiveHour any) (reading.Integer, reading.Text, error) {
	utilizationSource, err := jqField(fiveHour, "utilization")
	if err != nil {
		return reading.Integer{}, reading.Text{}, err
	}
	resetsAtSource, _ := jqField(fiveHour, "resets_at")

	var utilization reading.Integer
	if utilizationSource = jqOrNull(utilizationSource); utilizationSource != nil {
		number, isNumber := jqNumber(utilizationSource)
		if !isNumber {
			return reading.Integer{}, reading.Text{}, errWholeReadingLost
		}
		utilization = flooredInteger(number)
	}
	resetsAt, err := decodeInstantText(resetsAtSource)
	if err != nil {
		return reading.Integer{}, reading.Text{}, err
	}
	return utilization, resetsAt, nil
}

// decodeWeek reads the aggregate weekly block. Unlike the 5h block, a utilization that is not a
// number is merely unread.
func decodeWeek(sevenDay any) (reading.Integer, reading.Text, error) {
	utilizationSource, err := jqField(sevenDay, "utilization")
	if err != nil {
		return reading.Integer{}, reading.Text{}, err
	}
	resetsAtSource, _ := jqField(sevenDay, "resets_at")

	utilization := reading.Integer{}
	if utilizationSource = jqOrNull(utilizationSource); utilizationSource != nil {
		utilization = reading.Integer{Quality: reading.Unreadable}
		if number, isNumber := jqNumber(utilizationSource); isNumber {
			utilization = flooredInteger(number)
		}
	}
	resetsAt, err := decodeInstantText(resetsAtSource)
	if err != nil {
		return reading.Integer{}, reading.Text{}, err
	}
	return utilization, resetsAt, nil
}

// decodeInstantText reads a resets_at value. Only a string can name an instant; a number or a
// boolean is something else in its place, and an array or an object fails the whole reading.
func decodeInstantText(source any) (reading.Text, error) {
	source = jqOrNull(source)
	if source == nil {
		return reading.Text{}, nil
	}
	if !jqIsScalar(source) {
		return reading.Text{}, errWholeReadingLost
	}
	text, isString := source.(string)
	if !isString {
		return reading.Text{Quality: reading.Unreadable}, nil
	}
	return reading.MeasuredText(jqTSVText(text)), nil
}

// decodePlanTier reads the plan tier. It is an object on a Max plan (`{"Max":20}`) and a string on a
// Team plan, so an object is reduced to its key.
func decodePlanTier(plan any) (reading.Text, error) {
	tierSource, err := jqField(plan, "tier")
	if err != nil {
		return reading.Text{}, err
	}
	tierSource = jqOrNull(tierSource)
	if tierSource == nil {
		return reading.Text{}, nil
	}
	var tier string
	if object, isObject := tierSource.(jqObject); isObject {
		firstKey, hasKey := jqFirstKey(object)
		if !hasKey {
			return reading.Text{}, nil
		}
		tier = firstKey
	} else {
		tier = jqToString(tierSource)
	}
	tier = jqTSVText(tier)
	if tier == "" {
		return reading.Text{}, nil
	}
	return reading.MeasuredText(tier), nil
}

// centsPerUnit is the precision spend amounts are rounded to for a message.
const centsPerUnit = 100

// decodeSpend reads the pay-as-you-go block into its state and its message text.
//
// `enabled: false` is its own state and never "unknown": a Max seat with no spend limit is a measured
// fact. Enabled with unreadable amounts is unknown, and unknown never counts as a wall.
func decodeSpend(spend any) (SpendState, string) {
	object, isObject := spend.(jqObject)
	if !isObject {
		return SpendUnknown, ""
	}
	used, usedIsNumber := jqNumber(object["used"])
	limit, limitIsNumber := jqNumber(object["limit"])
	hasAmounts := usedIsNumber && limitIsNumber

	state := SpendUnknown
	switch {
	case jqIsFalse(object["enabled"]):
		state = SpendDisabled
	case jqIsTrue(object["enabled"]) && hasAmounts:
		if used < limit {
			state = SpendHeadroom
		} else {
			state = SpendNone
		}
	}
	text := ""
	if hasAmounts {
		text = "$" + roundedAmountText(used) + " of $" + roundedAmountText(limit)
	}
	return state, text
}

// roundedAmountText prints an amount rounded to cents, as jq prints `. * 100 | round / 100`.
func roundedAmountText(amount float64) string {
	return jqNumberText(math.Round(amount*centsPerUnit) / centsPerUnit)
}

// decodeModelWindow reads one per-model weekly window. Each field is read on its own, so one
// malformed field costs that field and not the window, and one malformed window never hides the next.
func decodeModelWindow(source jqObject) ModelWindow {
	window := ModelWindow{}
	if label, isString := source["label"].(string); isString {
		window.Label = reading.MeasuredText(jqTSVText(label))
	} else if source["label"] != nil {
		window.Label = reading.Text{Quality: reading.Unreadable}
	}
	if number, isNumber := jqNumber(source["utilization"]); isNumber {
		window.Utilization = flooredInteger(number)
	} else if source["utilization"] != nil {
		window.Utilization = reading.Integer{Quality: reading.Unreadable}
	}
	if resetsAt, isString := source["resets_at"].(string); isString {
		window.ResetsAt = reading.MeasuredText(jqTSVText(resetsAt))
	} else if source["resets_at"] != nil {
		window.ResetsAt = reading.Text{Quality: reading.Unreadable}
	}
	return window
}

// maxIntegerDigits is the longest run of digits read as a number. jq prints a whole number of up to
// seventeen digits in full, and a longer one cannot be told apart from its neighbours anyway.
const maxIntegerDigits = 17

// flooredInteger rounds a number down and reads back what jq would print for it.
//
// The picker holds the printed text, and tests it as text before it compares it: plain digits pass,
// a sign or an exponent does not. So a negative figure is kept with Unsigned false, and a figure jq
// prints in exponent form is unreadable.
func flooredInteger(number float64) reading.Integer {
	printed := jqNumberText(math.Floor(number))
	digits := printed
	negative := false
	if len(digits) > 0 && digits[0] == '-' {
		negative = true
		digits = digits[1:]
	}
	if digits == "" || len(digits) > maxIntegerDigits {
		return reading.Integer{Quality: reading.Unreadable}
	}
	value, err := strconv.ParseInt(digits, 10, 64)
	if err != nil {
		return reading.Integer{Quality: reading.Unreadable}
	}
	if negative {
		value = -value
	}
	return reading.Integer{Quality: reading.Measured, Value: value, Unsigned: !negative}
}
