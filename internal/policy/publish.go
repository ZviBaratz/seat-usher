package policy

import (
	"fmt"

	"github.com/ZviBaratz/seat-usher/internal/clauthstore"
	"github.com/ZviBaratz/seat-usher/internal/judge"
	"github.com/ZviBaratz/seat-usher/internal/ordering"
	"github.com/ZviBaratz/seat-usher/internal/reading"
)

// Published describes the seat a pick ended on, for the caller's output.
type Published struct {
	// Row is the seat as the pick's passes saw it. It is nil for a last-resort seat that no pass
	// looked at, whose 5h figure, age, holders and score are then not published.
	Row *Member
	// Facts and ModelWindow are the seat's own, read for publishing.
	Facts       judge.Facts
	ModelWindow ordering.ModelWindowVerdict
	// Load is the seat's 5h utilization as a sort key: 101 when it is not known, and 1001 for a
	// last-resort seat, so that both sort after every measured seat.
	Load reading.Integer
}

// HasNoFiveHourLimit reports whether the reading the pick was made on says that the seat's plan has
// no 5h limit.
//
// It is the ranking row's flag, like the 5h figure beside it, so that the two cannot disagree. It
// is false for a last-resort seat that no pass looked at and for a pick that ended on no seat:
// false is "not established", as it is for a seat that was never measured.
func (p Published) HasNoFiveHourLimit() bool {
	return p.Row != nil && p.Row.Facts.NoFiveHourLimit
}

// GateFacts are the facts the gate decides on for the seat a pick ended on.
//
// They come from two places, as everything published does. The 5h figures, the reading's age, the
// no-5h-limit flag and the week's utilization are the ranking row's, so that the gate judges the
// reading the pick was made on. The week's reset, the spend, the fetch stamp and the model's windows
// are read again for publishing. A last-resort seat that no pass looked at has no row, so it has no
// 5h figure and no age, and the gate refuses it as unmeasured.
func (p Published) GateFacts() judge.Facts {
	facts := p.Facts
	facts.FiveHour = judge.Window{}
	facts.AgeSeconds = reading.Integer{}
	facts.NoFiveHourLimit = false
	facts.Week.Utilization = reading.Integer{}
	if p.Row != nil {
		facts.FiveHour = p.Row.Facts.FiveHour
		facts.AgeSeconds = p.Row.Facts.AgeSeconds
		facts.NoFiveHourLimit = p.Row.Facts.NoFiveHourLimit
		facts.Week.Utilization = p.Row.Facts.Week.Utilization
	}
	return facts
}

// publish fills in the description of the seat picked, and warns when the pick will bill.
func (p *picker) publish(profile string) {
	outcome := p.outcome
	published := &outcome.Picked
	for _, member := range outcome.Members {
		if member.Profile == profile {
			published.Row = member
			break
		}
	}
	published.Facts = p.factsOf(profile)
	published.ModelWindow = ordering.JudgeModelWindow(published.Facts, p.ranker)

	if outcome.Class == ClassWeeklySpent {
		p.warn(p.billingWarning(profile, published))
	}

	if !published.Load.IsMeasured() {
		published.Load = reading.MeasuredInteger(loadOfUnknown)
		if published.Row != nil && published.Row.Facts.FiveHour.Utilization.IsMeasured() {
			published.Load = published.Row.Facts.FiveHour.Utilization
		}
	}
}

// billingWarning says that a pick from the weekly-spent tier bills usage credits, or may.
//
// It names the window that is spent. The model's own window is named only when the aggregate week is
// not itself spent: the seat-wide window is the one a reader acts on.
func (p *picker) billingWarning(profile string, published *Published) string {
	facts := published.Facts
	week := facts.Week.Utilization
	isWeekSpent := week.IsMeasured() && week.Value >= p.ranker.WeekSpentPercent
	window := "weekly"
	if published.ModelWindow.Kind == ordering.ModelWindowBilling && !isWeekSpent {
		window = published.ModelWindow.Label
	}
	if facts.Spend != clauthstore.SpendHeadroom {
		return fmt.Sprintf("%s: %s window spent — usage may bill credits (spend headroom unknown)", profile, window)
	}
	amounts := ""
	if facts.SpendText != "" {
		amounts = " (" + facts.SpendText + ")"
	}
	return fmt.Sprintf("%s: %s window spent — usage bills credits%s", profile, window, amounts)
}
