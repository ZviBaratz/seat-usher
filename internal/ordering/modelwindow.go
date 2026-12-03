package ordering

import (
	"fmt"

	"github.com/ZviBaratz/seat-usher/internal/judge"
	"github.com/ZviBaratz/seat-usher/internal/reading"
	"github.com/ZviBaratz/seat-usher/internal/tuning"
)

// ModelWindowKind is the ranker's verdict on the session model's own weekly windows.
type ModelWindowKind int

const (
	// ModelWindowNotAsked means no model was given. Every caller that names none gets this, and it
	// changes nothing.
	ModelWindowNotAsked ModelWindowKind = iota
	// ModelWindowNone means no window governs the model.
	ModelWindowNone
	// ModelWindowClear means the worst governing window is below the spent line, or has lapsed.
	ModelWindowClear
	// ModelWindowBilling means it is live and spent, and the seat can bill past it: spend has
	// headroom, or is unknown. Unknown is missing data, and missing data is not a wall.
	ModelWindowBilling
	// ModelWindowUnmeasured means its utilization cannot be read, or it is spent with no readable
	// reset.
	ModelWindowUnmeasured
	// ModelWindowWall means it is live and spent with nothing to bill past it. Measured 2026-12-02
	// on a Max seat: one prompt on the walled model came back 429.
	ModelWindowWall
)

// String is the picker's own word for the verdict. It is empty when no model was given.
func (k ModelWindowKind) String() string {
	switch k {
	case ModelWindowNone:
		return "none"
	case ModelWindowClear:
		return "clear"
	case ModelWindowBilling:
		return "billing"
	case ModelWindowUnmeasured:
		return "unmeasured"
	case ModelWindowWall:
		return "wall"
	default:
		return ""
	}
}

// severity orders the verdicts so that the worst governing window is the one reported.
func (k ModelWindowKind) severity() int {
	switch k {
	case ModelWindowWall:
		return 4
	case ModelWindowUnmeasured:
		return 3
	case ModelWindowBilling:
		return 2
	case ModelWindowClear:
		return 1
	default:
		return 0
	}
}

// ModelWindowVerdict is the ranker's verdict on a session model, with the window it rests on.
type ModelWindowVerdict struct {
	Kind ModelWindowKind
	// The fields below describe the worst governing window. They are empty for ModelWindowNotAsked
	// and ModelWindowNone.
	Label           string
	State           judge.ModelWindowState
	Utilization     reading.Integer
	ResetsInSeconds reading.Integer
	ResetsAtEpoch   reading.Integer
	// Why is a phrase for an unmeasured window.
	Why string
}

// HasWindow reports whether the verdict rests on a window.
func (v ModelWindowVerdict) HasWindow() bool {
	return v.Kind != ModelWindowNotAsked && v.Kind != ModelWindowNone
}

// JudgeModelWindow reduces the session model's weekly windows to one verdict.
//
// The worst governing window is reported: wall, then unmeasured, then billing, then clear, and the
// higher utilization within one of those.
//
// A lapsed window is clear here without a fetch stamp, unlike in the gate, which wants a real clock
// before it believes a lapse. That is the ranker's own rule for the aggregate week too, and a stale
// cache never reaches this function: the class has already made it unknown.
func JudgeModelWindow(facts judge.Facts, knobs tuning.Ranker) ModelWindowVerdict {
	if facts.Model == "" {
		return ModelWindowVerdict{Kind: ModelWindowNotAsked}
	}
	verdict := ModelWindowVerdict{Kind: ModelWindowNone}
	heldSeverity := 0
	var heldUtilization int64
	for _, window := range facts.ModelWindows {
		candidate := judgeOneModelWindow(window, facts, knobs)
		var comparedUtilization int64
		if window.Utilization.IsCount() {
			comparedUtilization = window.Utilization.Value
		}
		severity := candidate.Kind.severity()
		isWorse := severity > heldSeverity || (severity == heldSeverity && comparedUtilization > heldUtilization)
		if !isWorse {
			continue
		}
		heldSeverity, heldUtilization = severity, comparedUtilization
		verdict = candidate
	}
	return verdict
}

// judgeOneModelWindow is the verdict on a single governing window.
func judgeOneModelWindow(window judge.ModelWindow, facts judge.Facts, knobs tuning.Ranker) ModelWindowVerdict {
	verdict := ModelWindowVerdict{
		Label:           window.Label,
		State:           window.State,
		Utilization:     window.Utilization,
		ResetsInSeconds: window.ResetsInSeconds,
		ResetsAtEpoch:   window.ResetsAtEpoch,
	}
	if window.State == judge.ModelWindowUnreadable {
		verdict.Kind = ModelWindowUnmeasured
		verdict.Utilization = reading.Integer{Quality: reading.Unreadable}
		verdict.Why = window.Label + " window's utilization cannot be read"
		return verdict
	}
	utilization := window.Utilization.Value
	switch {
	case utilization < knobs.WeekSpentPercent || window.State == judge.ModelWindowLapsed:
		verdict.Kind = ModelWindowClear
	case window.State == judge.ModelWindowUndated:
		verdict.Kind = ModelWindowUnmeasured
		verdict.Why = fmt.Sprintf("%s window %d%% used with no readable reset", window.Label, utilization)
	case canBillPastNothing(facts.Spend):
		verdict.Kind = ModelWindowWall
	default:
		verdict.Kind = ModelWindowBilling
	}
	return verdict
}
