package policy

import (
	"fmt"
	"time"

	"github.com/ZviBaratz/seat-usher/internal/reading"
)

// reportMode is which exhausted-pool report is written.
type reportMode int

const (
	// reportStrict is a headless refusal.
	reportStrict reportMode = iota
	// reportInteractive is a pick that proceeds on the least-bad seat.
	reportInteractive
	// reportWeekWall is a refusal because every seat is spent for the week.
	reportWeekWall
	// reportModelWall is a refusal because every seat is walled for the session's model.
	reportModelWall
)

// Layout of a reset's time of day, and the indent of every line under a report's first.
const (
	resetLayout     = "Mon 02 Jan 15:04 MST"
	reportIndent    = "        "
	defaultProgram  = "claude"
	fiveHourNoLimit = "no 5h limit"
)

// resetText turns a wait into a time of day, or into nothing when the wait is not known.
//
// A message names no time when none is known. A reset is absent whenever a window has not started,
// which is the common case and not an edge, and a time printed unconditionally would be nonsense in
// exactly the place where a reader decides how long to wait.
func (p *picker) resetText(wait reading.Integer) string {
	if !wait.IsMeasured() {
		return ""
	}
	renderNow := p.environment.RenderNow
	if renderNow == 0 {
		renderNow = p.environment.Now
	}
	zone := p.environment.Zone
	if zone == nil {
		zone = time.Local
	}
	return time.Unix(renderNow+wait.Value, 0).In(zone).Format(resetLayout)
}

// windowText says when a seat's blocking window resets, for its line of the report.
func (p *picker) windowText(wait reading.Integer) string {
	if hasRolled(wait) {
		return "blocking window already rolled — this reading is stale"
	}
	if when := p.resetText(wait); when != "" {
		return "resets " + when
	}
	return "reset time unknown"
}

// reportExhausted writes the exhausted-pool report into the outcome.
//
// isModelWallStrict is set for a headless refusal of a model wall: it gets the model wall's header
// and its explanation, and then the headless refusal's own last line instead of the doors.
func (p *picker) reportExhausted(mode reportMode, isModelWallStrict bool) {
	outcome := p.outcome
	program := p.environment.Program
	if program == "" {
		program = defaultProgram
	}
	label := p.poolLabel()
	model := p.request.Model
	soon := p.resetText(outcome.LeastBadReset)
	// A reset already in the past is not quoted.
	if hasRolled(outcome.LeastBadReset) {
		soon = ""
	}
	earliest := ""
	if soon != "" {
		earliest = fmt.Sprintf(" (earliest reset %s, on %s)", soon, outcome.LeastBad)
	}
	line := func(text string) { outcome.Report = append(outcome.Report, text) }

	switch {
	case mode == reportModelWall:
		line(fmt.Sprintf("%s: refused — every account in %s is walled for %s%s", program, label, model, earliest))
	case mode == reportWeekWall:
		line(fmt.Sprintf("%s: refused — every account in %s is spent for the week%s", program, label, earliest))
	case mode == reportInteractive:
		line(fmt.Sprintf("%s: %s has NO usable account — proceeding on the least-bad one:", program, label))
	case soon != "":
		line(fmt.Sprintf("%s: refused — %s exhausted%s", program, label, earliest))
	case outcome.LeastBadReset.IsMeasured():
		line(fmt.Sprintf("%s: refused — %s exhausted on stale readings (its soonest blocking window has already rolled)", program, label))
	default:
		line(fmt.Sprintf("%s: refused — %s exhausted (no reset time is known for any member)", program, label))
	}

	hasWeekWall := false
	for _, seat := range outcome.Exhausted {
		if seat.Kind == WallWeek {
			hasWeekWall = true
		}
		// An interactive report names only the seat it proceeds on.
		if mode == reportInteractive && seat.Profile != outcome.LeastBad {
			continue
		}
		line(p.memberLine(seat))
	}

	if mode == reportModelWall {
		if hasWeekWall {
			line(fmt.Sprintf("%sA seat behind its %s window refuses %s only; a seat spent for the week refuses every model.", reportIndent, model, model))
		} else {
			line(fmt.Sprintf("%sA seat in this state refuses %s; another model may still run on it.", reportIndent, model))
		}
		if !isModelWallStrict {
			line(reportIndent + "Doors: another --model · claude-as <profile> · CLAUDE_PICK_SPENT_OK=1 (start it anyway)")
			return
		}
		mode = reportStrict
	}
	switch {
	case mode == reportWeekWall:
		line(reportIndent + "A seat in this state refuses EVERY model (measured 2026-09-27), so a session would start and fail on its first prompt.")
		line(reportIndent + "Doors: claude-as <profile> · CLAUDE_ACCOUNT_TENANT=<t> claude · CLAUDE_PICK_SPENT_OK=1 claude (start it anyway)")
	case mode == reportInteractive:
		line(reportIndent + "Headless callers refuse here. Override: claude-as <profile> · CLAUDE_ACCOUNT_TENANT=<t> claude")
	case soon != "":
		line(fmt.Sprintf("%s--profile <p> to override, or retry after %s.", reportIndent, soon))
	default:
		line(reportIndent + "--profile <p> to override.")
	}
}

// memberLine is one exhausted seat's line of the report: its 5h figure, its week, the model's
// window when that is the wall, and when the wall ends.
func (p *picker) memberLine(seat Walled) string {
	fiveHourUtilizationText := seat.Facts.FiveHour.Utilization.Text()
	fiveHour := fmt.Sprintf("5h %s%%", fiveHourUtilizationText)
	if seat.Facts.NoFiveHourLimit {
		fiveHour = fiveHourNoLimit
	}
	week := "7d unknown"
	if seat.Facts.Week.Utilization.IsMeasured() {
		weekUtilizationText := seat.Facts.Week.Utilization.Text()
		week = fmt.Sprintf("7d %s%%", weekUtilizationText)
	}
	window := ""
	if seat.WindowText != "" {
		window = " · " + seat.WindowText
	}
	blockResetText := p.windowText(seat.BlockReset)
	return fmt.Sprintf("%s%s  %s · %s%s (%s)", reportIndent, seat.Profile, fiveHour, week, window, blockResetText)
}
