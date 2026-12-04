package policy

import (
	"fmt"
	"strings"

	"github.com/ZviBaratz/seat-usher/internal/reading"
)

// settleExhaustedPool handles a pool in which every seat that could be ranked is behind a wall. It
// reports whether the pick ended here.
//
// A headless caller is refused. An interactive one proceeds on the least-bad seat and is told so
// loudly, because the alternative is a person blocked by a window that clears itself. That
// reasoning is about the 5h window. A pool behind weekly walls is refused even interactively:
// measured 2026-09-27, such a seat refuses every model, so proceeding hands back a session that dies
// on its first prompt, days from relief.
func (p *picker) settleExhaustedPool() bool {
	outcome := p.outcome
	isEveryWallWeekly, hasWeekWall, hasModelWall := true, false, false
	modelWallLabel := ""
	walled := make([]*Member, len(outcome.Exhausted))
	for index, seat := range outcome.Exhausted {
		walled[index] = seat.Member
		switch seat.Kind {
		case WallWeek:
			hasWeekWall = true
		case WallModel:
			hasModelWall = true
			if modelWallLabel == "" {
				modelWallLabel = labelOfWindowText(seat.WindowText)
			}
		default:
			isEveryWallWeekly = false
		}
	}
	outcome.LeastBad, outcome.LeastBadReset = leastBadOf(walled, p.ranker)

	// Every seat walled, and at least one by the model's own window. The reason names the model,
	// the window and the earliest reset, because the remedy differs: another model may still run.
	modelWallReason := ""
	if isEveryWallWeekly && hasModelWall {
		scope := fmt.Sprintf("its %s window", modelWallLabel)
		if hasWeekWall {
			scope += " or its whole week"
		}
		earliest := ""
		if when := p.resetText(outcome.LeastBadReset); when != "" && !hasRolled(outcome.LeastBadReset) {
			earliest = fmt.Sprintf(" (earliest reset %s, on %s)", when, outcome.LeastBad)
		}
		poolLabel := p.poolLabel()
		modelWallReason = fmt.Sprintf("every member of %s is walled for %s — %s is spent with no spend headroom%s",
			poolLabel, p.request.Model, scope, earliest)
	}

	if p.request.IsStrict {
		if modelWallReason != "" {
			p.refuse(ExitNoSeat, StateExhausted, modelWallReason)
			p.reportExhausted(reportModelWall, true)
		} else {
			poolLabel := p.poolLabel()
			p.refuse(ExitNoSeat, StateExhausted, fmt.Sprintf("every member of %s is exhausted — a spent 5h window, or a spent week with no spend headroom", poolLabel))
			p.reportExhausted(reportStrict, false)
		}
		return true
	}
	if isEveryWallWeekly && !p.knobs.IsSpentPoolAllowed {
		if modelWallReason != "" {
			p.refuse(ExitNoSeat, StateExhausted, modelWallReason)
			p.reportExhausted(reportModelWall, false)
		} else {
			poolLabel := p.poolLabel()
			p.refuse(ExitNoSeat, StateExhausted, fmt.Sprintf("every member of %s is spent for the week — a seat in this state refuses every model", poolLabel))
			p.reportExhausted(reportWeekWall, false)
		}
		return true
	}

	outcome.Class = ClassLeastBad
	outcome.Reason = "every pool member is exhausted — proceeding on the least-bad one"
	p.reportExhausted(reportInteractive, false)
	if outcome.LeastBad == "" {
		outcome.State = StatePicked
		return false
	}
	if !p.request.IsDryRun {
		held := p.lockLedger()
		p.record(outcome.LeastBad)
		held.Release()
	}
	p.finishWith(outcome.LeastBad)
	return true
}

// labelOfWindowText is a model wall's label: its window text without the utilization that ends it.
func labelOfWindowText(windowText string) string {
	lastSpace := strings.LastIndex(windowText, " ")
	if lastSpace < 0 {
		return windowText
	}
	return windowText[:lastSpace]
}

// hasRolled reports whether a wait is known and already over.
func hasRolled(wait reading.Integer) bool {
	return wait.IsMeasured() && wait.Value <= 0
}
