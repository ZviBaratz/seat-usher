package tuning

// Names of the settings only the gate reads.
const (
	GateMaxVariable     = "CLAUDE_PICK_GATE_MAX"
	RateDefaultVariable = "CLAUDE_PICK_RATE_DEFAULT"
	// RateTableName is the pool table's table of rates, as a refusal names one of its entries.
	RateTableName = "CLAUDE_PICK_RATES"
)

// The gate's defaults, as text, because the gate quotes a setting back as it was written.
const (
	// DefaultGateMaxPercentText is the projected 5h utilization past which a lane is refused.
	DefaultGateMaxPercentText = "95"
	// DefaultGateCacheMaxAgeSecondsText is how old a reading the gate still believes. It is ten
	// minutes against the ranker's hour, on purpose: the ranker only orders seats, and the gate
	// decides whether a lane may burn one unwatched. Two seats went from 7% to 100% in forty minutes.
	DefaultGateCacheMaxAgeSecondsText = "600"
	// DefaultRatePointsPerHourText is the rate of a lane with no entry in the rate table, in points
	// of the 5h window per lane-hour. It is the worst rate measured: 19 points in ten minutes.
	DefaultRatePointsPerHourText = "115"
	// DefaultWeekSpentPercentText is the weekly utilization at which a window counts as spent.
	DefaultWeekSpentPercentText = "100"
)

// rateKeySeparator joins a model and an effort into a rate table key.
const rateKeySeparator = ":"

// Whole is a setting that has to be a whole number, read the way the gate reads one.
//
// The gate never falls back to a default and never takes a word for a number: a rate read as 0
// projects no growth, a negative one subtracts, and both read as "allow". So the text is kept beside
// the value, and whoever uses the value asks IsWhole first.
type Whole struct {
	// Text is the setting as it was written, or its default, for the message that quotes it.
	Text string
	// IsWhole is true when Text is nothing but digits, and few enough of them to hold.
	IsWhole bool
	// Value is the number. It is meaningful when IsWhole is true.
	Value int64
}

// WholeFrom reads text as a whole number.
func WholeFrom(text string) Whole {
	value, isWhole := plainDigits(text)
	return Whole{Text: text, IsWhole: isWhole, Value: value}
}

// Gate holds the settings the admitting posture reads. None has been judged: which values the gate
// accepts, and what it says about one it does not, is the gate's own rule.
type Gate struct {
	// MaxPercent is the projected 5h utilization past which a lane is refused.
	MaxPercent Whole
	// CacheMaxAgeSeconds is how old a reading may be. The variable is the ranker's as well, and the
	// two read it with different defaults.
	CacheMaxAgeSeconds Whole
	// Rate is the lane's rate, in points of the 5h window per lane-hour, and RateSource names where
	// it came from, as a refusal names it: the default's variable, or the rate table's entry.
	Rate       Whole
	RateSource string
	// WeekSpentPercent is the weekly utilization at which a window counts as spent.
	WeekSpentPercent Whole
}

// GateFrom reads the gate's settings for a lane of one model and effort.
//
// rates is the pool table's rate table, keyed "<model>:<effort>". An entry that exists is used
// whatever it holds, an empty one included: an operator who listed the pair meant to set it, and a
// value that cannot be used must be refused and named, not passed over for the default. The
// environment is not a rate source.
func GateFrom(lookup Lookup, rates map[string]string, model, effort string) Gate {
	gate := Gate{
		MaxPercent:         WholeFrom(textOrDefault(lookup, GateMaxVariable, DefaultGateMaxPercentText)),
		CacheMaxAgeSeconds: WholeFrom(textOrDefault(lookup, CacheMaxAgeVariable, DefaultGateCacheMaxAgeSecondsText)),
		Rate:               WholeFrom(textOrDefault(lookup, RateDefaultVariable, DefaultRatePointsPerHourText)),
		RateSource:         RateDefaultVariable,
		WeekSpentPercent:   WholeFrom(textOrDefault(lookup, WeekSpentVariable, DefaultWeekSpentPercentText)),
	}
	rateKey := model + rateKeySeparator + effort
	if listedRate, isListed := rates[rateKey]; isListed {
		gate.Rate = WholeFrom(listedRate)
		gate.RateSource = RateTableName + "[" + rateKey + "]"
	}
	return gate
}

// textOrDefault is a variable's value, or fallback when it is unset or empty.
func textOrDefault(lookup Lookup, name, fallback string) string {
	if text, isSet := lookup(name); isSet && text != "" {
		return text
	}
	return fallback
}
