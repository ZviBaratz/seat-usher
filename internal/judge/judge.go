// Package judge states what is known about one seat at one moment.
//
// It is a pure function of the seat's readings, the session's model and the clock. It decides
// nothing: whether a spent window refuses a session or only demotes the seat is a posture's call
// (packages ordering and admitting), and both postures read the same facts from here.
package judge

import (
	"strings"

	"github.com/ZviBaratz/seat-usher/internal/clauthstore"
	"github.com/ZviBaratz/seat-usher/internal/instant"
	"github.com/ZviBaratz/seat-usher/internal/reading"
)

// Window is one usage window as it stands at one moment.
type Window struct {
	// Utilization is the percentage used. It is Stale for a window that has lapsed: the figure
	// describes a window that has ended, so it can neither demote nor bill.
	Utilization reading.Integer
	// ResetsInSeconds is how long until the window resets. It is negative for a window that has
	// already rolled, and absent when the cache names no instant or one that cannot be read.
	ResetsInSeconds reading.Integer
	// ResetsAtEpoch is the same instant as an absolute epoch second. A renderer uses this one:
	// adding the clock to ResetsInSeconds reads the clock twice and drifts by a second.
	ResetsAtEpoch reading.Integer
}

// ModelWindowState says what can be said about a per-model weekly window.
type ModelWindowState int

const (
	// ModelWindowLive means the window has a readable utilization and a reset that is still ahead.
	ModelWindowLive ModelWindowState = iota
	// ModelWindowLapsed means the window's reset is in the past.
	ModelWindowLapsed
	// ModelWindowUndated means the utilization is readable and the reset is not.
	ModelWindowUndated
	// ModelWindowUnreadable means the utilization itself cannot be read.
	ModelWindowUnreadable
)

// String is the picker's own word for the state, as its JSON spells it.
func (s ModelWindowState) String() string {
	switch s {
	case ModelWindowLapsed:
		return "lapsed"
	case ModelWindowUndated:
		return "undated"
	case ModelWindowUnreadable:
		return "unreadable"
	default:
		return "live"
	}
}

// ModelWindow is one per-model weekly window that governs the session's model.
type ModelWindow struct {
	// Label is the window's name as clauth wrote it, such as "7d fable".
	Label string
	Window
	State ModelWindowState
}

// Facts is everything known about one seat, for one session model, at one moment.
type Facts struct {
	// Profile is the seat's clauth profile name, and Model the session's model, empty for none.
	Profile string
	Model   string

	Login clauthstore.LoginState

	// HasReading is false when the seat has no usage cache that can be read.
	HasReading bool
	// AgeSeconds is how long ago the reading was taken.
	AgeSeconds reading.Integer
	// FetchedAtMillis is clauth's own stamp for the reading, when it wrote one.
	FetchedAtMillis reading.Integer

	// NoFiveHourLimit is true when the plan has no 5h limit. FiveHour is then empty.
	NoFiveHourLimit bool
	FiveHour        Window
	// Week is the aggregate weekly window.
	Week Window

	Spend     clauthstore.SpendState
	SpendText string
	PlanTier  reading.Text

	// ModelWindows are the per-model weekly windows that govern Model, in the cache's order. It is
	// empty when Model is empty.
	ModelWindows []ModelWindow
}

// HasGoverningAggregateWeek reports whether the aggregate week says something about this session:
// it was read, or it has lapsed. A lapse clears, here as everywhere.
func (f Facts) HasGoverningAggregateWeek() bool {
	if f.Week.Utilization.IsMeasured() {
		return true
	}
	return f.Week.ResetsInSeconds.IsMeasured() && f.Week.ResetsInSeconds.Value < 0
}

// Clock offsets and units used to age a reading.
const (
	millisPerSecond = 1000
	// futureStampToleranceSeconds is how far ahead of the clock a fetch stamp may be and still be
	// read as "now". One machine has one clock, so a small lead is jitter. A larger one is
	// corruption, and the file's own modification time is used instead.
	futureStampToleranceSeconds = 60
)

// Assess states the facts about one seat.
//
// usage, login and model describe the seat and the session. nowEpoch is the moment the facts are
// stated for; every duration in the result is measured from it.
func Assess(profile, model string, login clauthstore.LoginState, usage clauthstore.Usage, nowEpoch int64) Facts {
	facts := Facts{
		Profile:         profile,
		Model:           model,
		Login:           login,
		HasReading:      usage.Readable,
		FetchedAtMillis: usage.FetchedAtMillis,
		NoFiveHourLimit: usage.NoFiveHourLimit,
		Spend:           usage.Spend,
		SpendText:       usage.SpendText,
		PlanTier:        usage.PlanTier,
	}
	if !usage.Readable {
		return facts
	}
	facts.AgeSeconds = ageSeconds(usage, nowEpoch)
	facts.FiveHour = windowAt(usage.FiveHourUtilization, usage.FiveHourResetsAt, nowEpoch)
	facts.Week = windowAt(usage.WeekUtilization, usage.WeekResetsAt, nowEpoch)
	// A lapsed week is an unmeasured one. An absent reset is not a lapse: clauth omits it only on a
	// window that has not started, and un-demoting a seat on missing data would be optimism.
	weekHasRolled := facts.Week.ResetsInSeconds.IsMeasured() && facts.Week.ResetsInSeconds.Value < 0
	if facts.Week.Utilization.IsMeasured() && weekHasRolled {
		facts.Week.Utilization.Quality = reading.Stale
	}
	if model != "" {
		for _, source := range usage.ModelWindows {
			if !LabelGoverns(source.Label.Value, model) {
				continue
			}
			facts.ModelWindows = append(facts.ModelWindows, modelWindowAt(source, nowEpoch))
		}
	}
	return facts
}

// ageSeconds is how long ago a reading was taken.
//
// clauth stamps a live fetch and never a rewrite that measured nothing, so its stamp is the honest
// clock and the file's modification time is not. Without a stamp, or with one too far in the future
// to believe, the modification time is all there is.
func ageSeconds(usage clauthstore.Usage, nowEpoch int64) reading.Integer {
	if usage.FetchedAtMillis.IsCount() {
		fetchedEpoch := usage.FetchedAtMillis.Value / millisPerSecond
		if fetchedEpoch <= nowEpoch+futureStampToleranceSeconds {
			if fetchedEpoch > nowEpoch {
				fetchedEpoch = nowEpoch
			}
			return reading.MeasuredInteger(nowEpoch - fetchedEpoch)
		}
	}
	if !usage.ModifiedAt.IsMeasured() {
		return reading.Integer{}
	}
	return reading.MeasuredInteger(nowEpoch - usage.ModifiedAt.Value)
}

// windowAt places a window's reset against the clock.
func windowAt(utilization reading.Integer, resetsAt reading.Text, nowEpoch int64) Window {
	window := Window{Utilization: utilization}
	window.ResetsInSeconds, window.ResetsAtEpoch = untilInstant(resetsAt, nowEpoch)
	return window
}

// untilInstant returns the seconds from now until an instant, and the instant itself. Both are
// unreadable for text that names no instant, and absent when there is no text. Neither is ever a
// number in those cases.
func untilInstant(resetsAt reading.Text, nowEpoch int64) (resetsIn, resetsAtEpoch reading.Integer) {
	if !resetsAt.IsMeasured() {
		missing := reading.Integer{Quality: resetsAt.Quality}
		return missing, missing
	}
	epoch, ok := instant.Parse(resetsAt.Value)
	if !ok {
		unreadable := reading.Integer{Quality: reading.Unreadable}
		return unreadable, unreadable
	}
	return signedInteger(epoch - nowEpoch), signedInteger(epoch)
}

// signedInteger is a measured figure that may be negative.
func signedInteger(value int64) reading.Integer {
	return reading.Integer{Quality: reading.Measured, Value: value, Unsigned: value >= 0}
}

// modelWindowAt places one per-model window against the clock and names its state.
func modelWindowAt(source clauthstore.ModelWindow, nowEpoch int64) ModelWindow {
	window := ModelWindow{Label: source.Label.Value}
	window.Window = windowAt(source.Utilization, source.ResetsAt, nowEpoch)
	switch {
	case !window.Utilization.IsCount():
		// Every window here governs the model, so a utilization that is not a number is an
		// unmeasured window, never an absent one.
		window.State = ModelWindowUnreadable
	case !window.ResetsInSeconds.IsMeasured():
		window.State = ModelWindowUndated
	case window.ResetsInSeconds.Value < 0:
		window.State = ModelWindowLapsed
	default:
		window.State = ModelWindowLive
	}
	return window
}

// modelLabelPrefix opens every per-model window label clauth builds.
const modelLabelPrefix = "7d "

// surfaceWord is the first word of every model id, so a label that names it governs nothing.
const surfaceWord = "claude"

// LabelGoverns reports whether a per-model window's label governs a model.
//
// clauth builds a label as "7d " and the lowercased model name, so the word after "7d " is the model
// and the rest is decoration ("7d sonnet 5"). The model loses a trailing "[...]", is lowercased and
// is split on "-"; the label governs when its first word equals one of those pieces. An alias
// (`fable`) and a full id (`claude-opus-5[1m]`) therefore both work.
//
// Whole pieces, never substrings: a substring test makes `fablex` match "7d fable". A first word of
// "claude" is ignored: every model id begins with it, so it would govern every model and turn one
// spent surface window into a wall for the whole seat.
func LabelGoverns(label, model string) bool {
	afterPrefix, hasPrefix := strings.CutPrefix(label, modelLabelPrefix)
	if !hasPrefix {
		return false
	}
	firstWord, _, _ := strings.Cut(afterPrefix, " ")
	if firstWord == "" || firstWord == surfaceWord {
		return false
	}
	baseModel, _, _ := strings.Cut(strings.ToLower(model), "[")
	for _, piece := range strings.Split(baseModel, "-") {
		if piece == firstWord {
			return true
		}
	}
	return false
}
