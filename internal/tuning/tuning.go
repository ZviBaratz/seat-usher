// Package tuning reads the picker's environment knobs.
//
// Each knob keeps its `CLAUDE_PICK_*` name: callers set them today and must keep working. The two
// postures treat a bad value differently on purpose. The ranker never turns a typo into a refusal,
// so an unusable value there falls back or reads as the shell would read it. The gate refuses
// instead, because refusing one launch that cannot be sized is not refusing every launch on the
// machine. This file holds the ranker's reading.
package tuning

import (
	"strconv"
	"strings"
)

// Lookup reads one environment variable and says whether it is set.
type Lookup func(name string) (value string, isSet bool)

// Names of the knobs the ranker reads.
const (
	FiveHourExhaustedVariable = "CLAUDE_PICK_5H_EXHAUSTED"
	WeekExhaustedVariable     = "CLAUDE_PICK_WEEK_EXHAUSTED"
	WeekSpentVariable         = "CLAUDE_PICK_WEEK_SPENT"
	CacheMaxAgeVariable       = "CLAUDE_PICK_CACHE_MAX_AGE"
)

// The ranker's defaults.
const (
	// DefaultFiveHourExhaustedPercent is the 5h utilization at which a seat is spent for now.
	DefaultFiveHourExhaustedPercent = 97
	// DefaultWeekExhaustedPercent is deliberately out of reach. The weekly window demotes and does
	// not refuse; the knob stays for whoever wants the strict behaviour back.
	DefaultWeekExhaustedPercent = 101
	// DefaultWeekSpentPercent is the weekly utilization at which a window counts as spent.
	DefaultWeekSpentPercent = 100
	// DefaultRankerCacheMaxAgeSeconds is how old a reading the ranker still believes. Nothing
	// refreshes a cache more often than that, so a tighter limit would leave it ranking on nothing.
	DefaultRankerCacheMaxAgeSeconds = 3600
)

// Ranker holds the knobs the ordering posture reads.
type Ranker struct {
	FiveHourExhaustedPercent int64
	WeekExhaustedPercent     int64
	CacheMaxAgeSeconds       int64
	// WeekSpentPercent is validated before use and falls back to its default.
	WeekSpentPercent int64
	// IgnoredWeekSpent is the value of the week-spent knob that was set and could not be used, for
	// the warning that names it. It is empty when the knob was usable or unset.
	IgnoredWeekSpent string
}

// RankerFrom reads the ranker's knobs.
func RankerFrom(lookup Lookup) Ranker {
	ranker := Ranker{
		FiveHourExhaustedPercent: shellInteger(lookup, FiveHourExhaustedVariable, DefaultFiveHourExhaustedPercent),
		WeekExhaustedPercent:     shellInteger(lookup, WeekExhaustedVariable, DefaultWeekExhaustedPercent),
		CacheMaxAgeSeconds:       shellInteger(lookup, CacheMaxAgeVariable, DefaultRankerCacheMaxAgeSeconds),
		WeekSpentPercent:         DefaultWeekSpentPercent,
	}
	if text, isSet := lookup(WeekSpentVariable); isSet && text != "" {
		if value, ok := plainDigits(text); ok {
			ranker.WeekSpentPercent = value
		} else {
			// One typo here once became a machine-wide refusal: the shell read the word as 0, and
			// every measured week was then "at or past" it. So it falls back and says so.
			ranker.IgnoredWeekSpent = text
		}
	}
	return ranker
}

// maxKnobDigits bounds a knob's digits so that its value cannot overflow.
const maxKnobDigits = 18

// plainDigits reads text that is nothing but digits.
func plainDigits(text string) (int64, bool) {
	if text == "" || len(text) > maxKnobDigits {
		return 0, false
	}
	for i := 0; i < len(text); i++ {
		if text[i] < '0' || text[i] > '9' {
			return 0, false
		}
	}
	value, err := strconv.ParseInt(text, 10, 64)
	if err != nil {
		return 0, false
	}
	return value, true
}

// shellInteger reads a knob the picker uses unvalidated, as the shell's arithmetic reads it.
//
// The picker writes `${VAR:-default}` and then compares the result inside `(( ))`. So an unset or
// empty knob is the default, a whole number is itself, and a bare word is the name of an unset
// variable, which is 0. So is a value of blanks only. Both are a known trap, kept because it is
// today's behaviour: `CLAUDE_PICK_5H_EXHAUSTED=oops` makes every measured seat exhausted. A word
// that names a variable the picker's shell has set is 0 here too, and that variable's value
// there: docs/parity.md lists it. Anything else (a fraction, an expression) falls back to the
// default.
func shellInteger(lookup Lookup, name string, fallback int64) int64 {
	text, isSet := lookup(name)
	if !isSet || text == "" {
		return fallback
	}
	trimmed := strings.Trim(text, " \t\n")
	if trimmed == "" || isShellIdentifier(trimmed) {
		return 0
	}
	digits := trimmed
	negative := false
	switch {
	case strings.HasPrefix(digits, "-"):
		negative = true
		digits = digits[1:]
	case strings.HasPrefix(digits, "+"):
		digits = digits[1:]
	}
	value, ok := plainDigits(digits)
	if !ok {
		return fallback
	}
	if negative {
		return -value
	}
	return value
}

// isShellIdentifier reports whether text could be a shell variable's name.
func isShellIdentifier(text string) bool {
	if text == "" {
		return false
	}
	for i := 0; i < len(text); i++ {
		c := text[i]
		isLetter := c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
		isDigit := c >= '0' && c <= '9'
		if !isLetter && (i == 0 || !isDigit) {
			return false
		}
	}
	return true
}
