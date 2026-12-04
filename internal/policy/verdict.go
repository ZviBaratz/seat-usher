package policy

import (
	"github.com/ZviBaratz/seat-usher/internal/judge"
	"github.com/ZviBaratz/seat-usher/internal/ordering"
	"github.com/ZviBaratz/seat-usher/internal/tuning"
)

// SeatVerdict is the ranker's verdict on one seat the caller named, with the reading it rests on.
//
// It is what a caller asks before putting a session back on the seat it ran on. Nothing is picked:
// no pool is ranked, no ledger is written and the machine is not measured.
type SeatVerdict struct {
	// Profile is the seat, and Model the session's model as the caller named it, or empty.
	Profile, Model string
	// IsRegistered is false for a name clauth keeps no directory for.
	IsRegistered bool
	// Verdict is the seat's class and the reason for it, as the ranker gives them to a pick.
	Verdict ordering.Verdict
	// Wall names which limit an exhausted seat is behind, and is empty for any other seat. A full
	// 5h window clears within hours and a spent week does not, so a caller treats them apart.
	//
	// It is the pick's own naming, which puts the longer wall first. A seat behind its 5h window
	// and its week at once has a Verdict that names the 5h window, because the class tests it
	// first, and a Wall that names the week.
	Wall WallKind
	// Seat holds the figures the verdict rests on: the reading and the model's window.
	Seat Published
}

// Judge gives the ranker's verdict on one named seat for a model.
func Judge(environment Environment, profile, model string) SeatVerdict {
	store := environment.Store
	ranker := tuning.RankerFrom(environment.Lookup)
	facts := judge.Assess(profile, model, store.Login(profile, store.ReadQuarantine()), store.ReadUsage(profile), environment.Now)
	verdict := ordering.Classify(facts, ranker)
	seat := &Member{
		Profile:     profile,
		Class:       verdict.Class.String(),
		Why:         verdict.Why,
		Facts:       facts,
		ModelWindow: ordering.JudgeModelWindow(facts, ranker),
	}
	answer := SeatVerdict{
		Profile:      profile,
		Model:        model,
		IsRegistered: store.HasProfileDirectory(profile),
		Verdict:      verdict,
		Seat:         Published{Row: seat, Facts: facts, ModelWindow: seat.ModelWindow},
	}
	if verdict.Class == ordering.ClassExhausted {
		answer.Wall = wallKindOf(facts, seat.ModelWindow, ranker)
	}
	return answer
}
