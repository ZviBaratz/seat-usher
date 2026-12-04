package policy

import (
	"github.com/ZviBaratz/seat-usher/internal/admitting"
	"github.com/ZviBaratz/seat-usher/internal/tuning"
)

// ApplyGate asks the gate whether a headless lane may start on the seat a pick ended on, and turns
// the gate's refusal into the pick's own: no seat, the exit code of a refusal, and the gate's state
// and reason.
//
// It reports false, and asks nothing, when the pick ended on no seat. There is nothing to admit
// then, and the pick's own refusal stands.
//
// estimatedMinutes is how long the lane is expected to run, and knobs are the gate's settings for
// the lane's model and effort. The model itself is the one the pick was asked for.
func (o *Outcome) ApplyGate(estimatedMinutes tuning.Whole, knobs tuning.Gate) (admitting.Decision, bool) {
	if o.ExitCode != ExitPicked || o.Profile == "" {
		return admitting.Decision{}, false
	}
	decision := admitting.Decide(o.Picked.GateFacts(), estimatedMinutes, knobs)
	if decision.Verdict == admitting.Refuse {
		// The seat is cleared, so that no answer names a seat beside a refusal: a caller could act
		// on the name by mistake.
		o.ExitCode = ExitNoSeat
		o.Profile = ""
		o.State = decision.State
		o.Reason = decision.Reason
	}
	return decision, true
}
