// Package reading holds the figures a reader hands on, each with how far it can be trusted.
//
// No reader returns a bare number. A missing figure and a measured zero are different answers, and
// the whole picker exists to keep them apart: a missing reset read as 0 puts a fresh window at maximum
// urgency, and a missing utilization read as 0 makes an unmeasured seat look like the emptiest one.
package reading

import "strconv"

// Quality says how far a figure can be trusted.
type Quality int

const (
	// Absent means the source holds no such figure.
	Absent Quality = iota
	// Measured means the source holds the figure and it was read.
	Measured
	// Unreadable means the source holds something where the figure belongs that is not the figure.
	Unreadable
	// Stale means the figure was measured and describes something that has since ended: a window
	// that has lapsed, or a reading too old to believe. Its value is kept for messages.
	Stale
)

// Integer is a whole-number figure with its quality.
type Integer struct {
	Quality Quality
	// Value is meaningful when Quality is Measured or Stale.
	Value int64
	// Unsigned is true when the source wrote the figure as plain digits: no sign, no exponent. The
	// zsh picker tests a figure this way before comparing it, so a negative figure is measured and
	// still fails those tests.
	Unsigned bool
}

// MeasuredInteger is a figure that was read and is not negative.
func MeasuredInteger(value int64) Integer {
	return Integer{Quality: Measured, Value: value, Unsigned: value >= 0}
}

// IsMeasured reports whether the figure was read and still describes something current.
func (i Integer) IsMeasured() bool { return i.Quality == Measured }

// IsCount reports whether the figure was read and written as plain digits.
func (i Integer) IsCount() bool { return i.Quality == Measured && i.Unsigned }

// UnknownText is the picker's word for a figure it does not have.
const UnknownText = "unknown"

// Text prints the figure as the picker holds it: its digits, or the word `unknown` for a figure
// that was not read or no longer describes anything current. A negative zero keeps its sign, as the
// reader that wrote it printed one.
func (i Integer) Text() string {
	if !i.IsMeasured() {
		return UnknownText
	}
	if i.Value == 0 && !i.Unsigned {
		return "-0"
	}
	return strconv.FormatInt(i.Value, 10)
}

// Text is a string figure with its quality.
type Text struct {
	Quality Quality
	// Value is meaningful when Quality is Measured.
	Value string
}

// MeasuredText is a string that was read.
func MeasuredText(value string) Text { return Text{Quality: Measured, Value: value} }

// IsMeasured reports whether the string was read.
func (t Text) IsMeasured() bool { return t.Quality == Measured }
