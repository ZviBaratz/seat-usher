package policy

import (
	"fmt"

	"github.com/ZviBaratz/seat-usher/internal/judge"
	"github.com/ZviBaratz/seat-usher/internal/ordering"
)

// lookAtEveryPass looks at the pool, then at the spill seats, then at the overflow seats.
//
// Spill is a tenant's own choice to borrow named seats once every seat of its pool is spent. It
// engages only when the pool pass yielded nothing usable at all, and at least one seat hit a wall,
// so a pool that is merely unreadable never spills.
//
// Overflow is consulted only when the passes before it named nothing that exists. Borrowing another
// tenant's seat bills work to the wrong place, so it is paid only when the alternative is no
// isolation at all. An exhausted pool is deliberately not that case: it is a real wall that clears
// itself, with a reset to quote.
func (p *picker) lookAtEveryPass(registered []string) {
	outcome := p.outcome
	poolSeatsSeen := p.lookAtPass(registered, p.members.Pool, true)

	isPoolAllWalled := poolSeatsSeen > 0 && len(outcome.Exhausted) == poolSeatsSeen
	if len(p.members.Spill) > 0 && isPoolAllWalled {
		walled := make([]*Member, len(outcome.Exhausted))
		for index, seat := range outcome.Exhausted {
			walled[index] = seat.Member
		}
		_, outcome.SpillReset = leastBadOf(walled, p.ranker)
		outcome.IsSpilled = true
		p.lookAtPass(registered, p.members.Spill, false)
	}

	if p.sawNoSeat() && len(p.members.Overflow) > 0 {
		outcome.IsOverflow = true
		p.lookAtPass(registered, p.members.Overflow, false)
	}
	// An overflow that named nothing either was not a borrowing.
	if p.sawNoSeat() {
		outcome.IsOverflow = false
	}
}

// sawNoSeat reports whether no pass so far found a seat that can be ranked or is behind a wall.
func (p *picker) sawNoSeat() bool {
	return len(p.eligible)+len(p.weeklySpent)+len(p.unknowns)+len(p.outcome.Exhausted) == 0
}

// lookAtPass looks at every registered seat one pass names, and returns how many it looked at. An
// empty list of names is every registered seat, which only the pool pass can have.
func (p *picker) lookAtPass(registered, passMembers []string, isPoolPass bool) int {
	seen := 0
	for _, profile := range registered {
		if len(passMembers) > 0 && !containsName(passMembers, profile) {
			continue
		}
		seen++
		p.lookAt(profile)
	}
	if !isPoolPass {
		return 0
	}
	return seen
}

// lookAt classes one seat and files it under its tier.
func (p *picker) lookAt(profile string) {
	facts := p.factsOf(profile)
	verdict := ordering.Classify(facts, p.ranker)
	member := &Member{
		Profile:     profile,
		Class:       verdict.Class.String(),
		Why:         verdict.Why,
		Facts:       facts,
		ModelWindow: ordering.JudgeModelWindow(facts, p.ranker),
		Holders:     p.counter.Count(profile),
	}

	// A spent weekly window is a tier, not a weight. The score multiplies by the weekly factor but
	// subtracts the crowding term unscaled, so a seat spent for the week and therefore idle scored
	// near zero and beat a seat with real headroom and many holders. Measured 2026-09-10: two seats
	// at 100% of their week scored -300 and were picked over one at 33% that scored -8334. This
	// demotes and never refuses: the tier is taken when nothing above it exists. What reaches here
	// is the seat that bills past its week, or may; a week with no spend headroom is a wall.
	week := facts.Week.Utilization
	if member.Class == ClassEligible && week.IsMeasured() && week.Value >= p.ranker.WeekSpentPercent {
		member.Class = ClassWeeklySpent
		weekText := week.Text()
		member.Why = fmt.Sprintf("7d window spent (%s%%)", weekText)
	}
	// The session model's own window is the second demotion.
	if member.Class == ClassEligible && member.ModelWindow.Kind == ordering.ModelWindowBilling {
		member.Class = ClassWeeklySpent
		modelUtilizationText := member.ModelWindow.Utilization.Text()
		member.Why = fmt.Sprintf("%s window spent (%s%%)", member.ModelWindow.Label, modelUtilizationText)
	}

	switch member.Class {
	case ClassEligible:
		p.score(member)
		p.eligible = append(p.eligible, member)
	case ClassWeeklySpent:
		// Still scored, so that the tier is ordered inside rather than by name.
		p.score(member)
		p.weeklySpent = append(p.weeklySpent, member)
	case ClassUnknown:
		// A tier, not a score: "unknown never outranks a measurement" is a rule about rank, and a
		// score would leave it at the mercy of the weights.
		p.unknowns = append(p.unknowns, member)
	case ClassExhausted:
		kind := wallKindOf(facts, member.ModelWindow, p.ranker)
		windowText := ""
		if kind == WallModel {
			modelUtilizationText := member.ModelWindow.Utilization.Text()
			windowText = fmt.Sprintf("%s %s%%", member.ModelWindow.Label, modelUtilizationText)
		}
		p.outcome.Exhausted = append(p.outcome.Exhausted, Walled{
			Member:     member,
			BlockReset: blockResetOf(facts, member.ModelWindow, p.ranker),
			Kind:       kind,
			WindowText: windowText,
		})
	default:
		p.outcome.Skipped = append(p.outcome.Skipped, fmt.Sprintf("%s (%s)", profile, member.Why))
	}
	p.outcome.Members = append(p.outcome.Members, member)
}

// factsOf states the facts about one seat for this pick's model and moment.
func (p *picker) factsOf(profile string) judge.Facts {
	store := p.environment.Store
	return judge.Assess(profile, p.request.Model, store.Login(profile, p.quarantine), store.ReadUsage(profile), p.environment.Now)
}

// score gives a seat its score.
func (p *picker) score(member *Member) {
	member.Score = ordering.Score(member.Facts, member.Holders, p.weights)
	member.HasScore = true
}
