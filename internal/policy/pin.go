package policy

import (
	"fmt"

	"github.com/ZviBaratz/seat-usher/internal/holders"
	"github.com/ZviBaratz/seat-usher/internal/judge"
	"github.com/ZviBaratz/seat-usher/internal/machine"
	"github.com/ZviBaratz/seat-usher/internal/ordering"
	"github.com/ZviBaratz/seat-usher/internal/tuning"
)

// What a pinned seat is reported under.
const (
	// ClassPinned is the class of a seat the caller named. It is no tier: nothing was ranked.
	ClassPinned = "pinned"
	// pinnedReason is the reason every pinned seat carries.
	pinnedReason = "pinned with --profile"
	// defaultCeilingReason is the reason of a machine refusal when no warning says which ceiling.
	defaultCeilingReason = "a machine ceiling was exceeded"
)

// NoCredentialError says that the seat a caller pinned has no credential file.
//
// Reporting a name nobody can authenticate as would hand the caller an account directory that
// Claude Code answers by writing a fresh login of its own.
type NoCredentialError struct {
	// Profile is the seat that was pinned.
	Profile string
}

// Error is the refusal, in the picker's words.
func (e *NoCredentialError) Error() string {
	return fmt.Sprintf("no clauth profile '%s' with a credential — 'clauth login %s'", e.Profile, e.Profile)
}

// Pin takes the seat the caller named, without ranking anything.
//
// A pin never refuses on the seat: overriding the ranking is what it is for. It still reports the
// seat's figures, and says when the seat is spent or excluded, because a caller that pinned a seat
// still wants to know it is about to start on a spent window. The machine is still measured, and a
// headless caller is still refused past a ceiling: a pin says which seat, not that the machine has
// room. The tenant is not resolved and the ledger is not written.
//
// It returns a NoCredentialError, and no outcome, when clauth holds no credential for the seat.
// The test is the pool's and not the last resort's stricter one: a link whose target is gone
// still counts, as it does for the picker's pin.
func Pin(request Request, environment Environment, profile string) (Outcome, error) {
	store := environment.Store
	if !store.HasCredential(profile) {
		return Outcome{}, &NoCredentialError{Profile: profile}
	}
	ranker := tuning.RankerFrom(environment.Lookup)
	facts := judge.Assess(profile, request.Model, store.Login(profile, store.ReadQuarantine()), store.ReadUsage(profile), environment.Now)
	counter := holders.Counter{
		AccountRoot:  environment.AccountRoot,
		LiveSessions: store.ReadLiveSessions(),
		Buckets:      environment.Table.Buckets,
		IsAlive:      environment.IsAlive,
	}
	seat := &Member{
		Profile:     profile,
		Class:       ClassPinned,
		Facts:       facts,
		ModelWindow: ordering.JudgeModelWindow(facts, ranker),
		Holders:     counter.Count(profile),
	}
	outcome := Outcome{
		ExitCode: ExitPicked,
		Profile:  profile,
		State:    StatePicked,
		Class:    ClassPinned,
		Reason:   pinnedReason,
		Members:  []*Member{seat},
		Picked:   Published{Row: seat, Facts: facts, ModelWindow: seat.ModelWindow},
	}

	verdict := ordering.Classify(facts, ranker)
	if verdict.Class == ordering.ClassExhausted || verdict.Class == ordering.ClassExcluded {
		// One line and never an exit code: "it started and died twenty minutes in" is the outcome
		// this line prevents.
		program := environment.Program
		if program == "" {
			program = defaultProgram
		}
		outcome.Report = append(outcome.Report,
			fmt.Sprintf("%s: '%s' is %s (%s) — pinned anyway, as asked", program, profile, verdict.Class, verdict.Why))
		outcome.Warnings = append(outcome.Warnings, fmt.Sprintf("'%s' is %s: %s", profile, verdict.Class, verdict.Why))
	}

	outcome.Machine = machine.ReadLoad(environment.ProcRoot)
	pressure := machine.Assess(outcome.Machine, tuning.PickFrom(environment.Lookup).Machine)
	outcome.Warnings = append(outcome.Warnings, pressure.Warnings...)
	if pressure.IsPastCeiling && request.IsStrict && !request.IsForced {
		// The seat is cleared, so that no answer names a seat beside a refusal.
		outcome.ExitCode = ExitBackpressure
		outcome.Profile = ""
		outcome.State = StateBackpressure
		outcome.Reason = defaultCeilingReason
		if len(outcome.Warnings) > 0 {
			outcome.Reason = outcome.Warnings[len(outcome.Warnings)-1]
		}
	}
	return outcome, nil
}
