// Package policy picks a seat: pool, then spill, then overflow; tiers and score; the round-robin
// ledger under its lock; the least-bad seat, the refusals and the last resort.
//
// The order of everything here is the zsh picker's, and the order is behaviour: which warning is
// last decides what a machine refusal quotes, and which seat is listed first decides a tie.
package policy

import (
	"errors"
	"fmt"
	"time"

	"github.com/ZviBaratz/seat-usher/internal/clauthstore"
	"github.com/ZviBaratz/seat-usher/internal/holders"
	"github.com/ZviBaratz/seat-usher/internal/judge"
	"github.com/ZviBaratz/seat-usher/internal/ledger"
	"github.com/ZviBaratz/seat-usher/internal/machine"
	"github.com/ZviBaratz/seat-usher/internal/ordering"
	"github.com/ZviBaratz/seat-usher/internal/reading"
	"github.com/ZviBaratz/seat-usher/internal/tenants"
	"github.com/ZviBaratz/seat-usher/internal/tuning"
)

// Exit codes of a pick. They are the command's exit codes.
const (
	ExitPicked       = 0
	ExitNoSeat       = 2
	ExitBackpressure = 3
	ExitBadTable     = 4
	ExitNoProfiles   = 5
)

// States a pick ends in.
const (
	StatePicked       = "picked"
	StateExhausted    = "exhausted"
	StateBackpressure = "backpressure"
	StateBadTable     = "bad-table"
	StateNoProfiles   = "no-profiles"
	StateFallback     = "fallback"
	StateUnusable     = "unusable"
)

// Classes a seat is ranked in, and a picked seat is reported under. The first four are the ranker's
// own; the others are tiers and outcomes of the pick.
const (
	ClassEligible    = "eligible"
	ClassUnknown     = "unknown"
	ClassExhausted   = "exhausted"
	ClassExcluded    = "excluded"
	ClassWeeklySpent = "weekly-spent"
	ClassLeastBad    = "least-bad"
	ClassFallback    = "fallback"
)

// Loads published for a seat whose 5h figure is not a number. Both sort after every measured seat.
const (
	loadOfUnknown  = 101
	loadOfFallback = 1001
)

// Request is what the caller asks for.
type Request struct {
	// Tenant is how the tenant was resolved, by the caller or by a route.
	Tenant tenants.Resolution
	// IsStrict is a headless caller: it is refused where an interactive one proceeds.
	IsStrict bool
	// IsForced proceeds past a machine ceiling.
	IsForced bool
	// IsDryRun decides without recording the pick in the ledger.
	IsDryRun bool
	// Model is the session's model, an alias or a full id. Empty is "no model named".
	Model string
}

// Environment is everything a pick reads.
type Environment struct {
	Store clauthstore.Store
	// AccountRoot holds each seat's account directory, the holders and the ledger.
	AccountRoot string
	// ProcRoot is the directory under which `proc` and `sys` are read: empty on a real machine.
	ProcRoot string
	Table    tenants.Table
	// Lookup reads the environment knobs.
	Lookup tuning.Lookup
	// Now is the moment every figure is measured from, in epoch seconds.
	Now int64
	// RenderNow is the moment a wait is turned back into a time of day. Zero means Now, which is
	// what a caller wants. The zsh picker reads the clock a second time there, and a comparison with
	// it has to be able to do the same.
	RenderNow int64
	// Zone is the zone times of day are printed in. Nil means the machine's own.
	Zone *time.Location
	// IsAlive reports whether a process can be signalled. Nil means holders.ProcessIsAlive.
	IsAlive func(pidText string) bool
	// Program is the caller's name in the exhausted-pool report. Empty means `claude`.
	Program string
}

// Member is one seat as a pick saw it.
type Member struct {
	Profile string
	// Class is the seat's tier: eligible, weekly-spent, unknown, exhausted or excluded.
	Class string
	// Why is the reason for any class but eligible.
	Why         string
	Facts       judge.Facts
	ModelWindow ordering.ModelWindowVerdict
	Holders     int64
	// Score is meaningful when HasScore is true: for an eligible or weekly-spent seat.
	Score    int64
	HasScore bool
}

// Walled is an exhausted seat with the wall it is behind.
type Walled struct {
	*Member
	// BlockReset is the number of seconds until this wall ends, when that can be dated.
	BlockReset reading.Integer
	Kind       WallKind
	// WindowText is "<label> <utilization>%" for a model wall, and empty otherwise.
	WindowText string
}

// Outcome is everything a pick decided and has to say.
type Outcome struct {
	ExitCode int
	// Profile is the seat picked, or empty for a refusal.
	Profile string
	State   string
	// Class is the tier the picked seat came from. A refusal leaves it empty, unless a tier had seats
	// and none could be chosen from it.
	Class  string
	Reason string

	Tenant tenants.Resolution
	// Pool is the seats the pick could consider, pass by pass, as the pool table names them. It is
	// empty for a pick that got no further than an unusable table.
	Pool tenants.Members
	// IsOverflow and IsSpilled say which pass beyond the pool was taken.
	IsOverflow bool
	IsSpilled  bool
	// SpillReset is the earliest reset among the spent pool that was spilled from.
	SpillReset reading.Integer
	// LeastBad is the exhausted seat whose wall ends soonest, and LeastBadReset that wait.
	LeastBad      string
	LeastBadReset reading.Integer

	// Skipped are terse phrases for the seats that were passed over, and Warnings are sentences a
	// caller prints on every launch.
	Skipped  []string
	Warnings []string
	// Members is every seat looked at, in the order looked at. A seat in two passes is listed twice.
	Members   []*Member
	Exhausted []Walled

	// Machine is the machine's load as this pick read it, whatever the pick then decided.
	Machine machine.Load

	// Picked describes the seat that was picked, for the caller's output.
	Picked Published
	// Report is what the pick itself says on standard error, line by line: the exhausted-pool
	// report, or the notice that a pinned seat is spent or excluded.
	Report []string
}

// picker carries one pick's state between its steps.
type picker struct {
	request     Request
	environment Environment
	ranker      tuning.Ranker
	weights     tuning.Score
	knobs       tuning.Pick
	quarantine  clauthstore.Quarantine
	counter     holders.Counter
	ledger      ledger.Ledger
	members     tenants.Members
	outcome     *Outcome

	// The tiers, in the order the seats were looked at.
	eligible    []*Member
	weeklySpent []*Member
	unknowns    []*Member
}

// Pick chooses a seat for one session.
func Pick(request Request, environment Environment) Outcome {
	outcome := Outcome{Tenant: request.Tenant, Picked: Published{Load: reading.Integer{}}}
	p := &picker{
		request:     request,
		environment: environment,
		ranker:      tuning.RankerFrom(environment.Lookup),
		weights:     tuning.ScoreFrom(environment.Lookup),
		knobs:       tuning.PickFrom(environment.Lookup),
		ledger:      ledger.Ledger{AccountRoot: environment.AccountRoot},
		outcome:     &outcome,
	}
	p.run()
	return outcome
}

// run is the pick, step by step.
func (p *picker) run() {
	outcome := p.outcome
	if p.ranker.IgnoredWeekSpent != "" {
		// Said here because this is the one reader whose findings reach the caller.
		p.warn(fmt.Sprintf("%s must be a non-negative integer (percent of the weekly window), got '%s' — using the default %d",
			tuning.WeekSpentVariable, p.ranker.IgnoredWeekSpent, tuning.DefaultWeekSpentPercent))
	}

	// Read once and published, so that a report quotes the numbers the decision was made on. A
	// second reading could differ, and would then describe some other moment.
	outcome.Machine = machine.ReadLoad(p.environment.ProcRoot)
	pressure := machine.Assess(outcome.Machine, p.knobs.Machine)
	outcome.Warnings = append(outcome.Warnings, pressure.Warnings...)

	members, err := p.environment.Table.MembersFor(p.request.Tenant)
	if err != nil {
		var poolError *tenants.PoolError
		reason := err.Error()
		if errors.As(err, &poolError) {
			reason = poolError.Message
		}
		outcome.Skipped = append(outcome.Skipped, reason)
		p.refuse(ExitBadTable, StateBadTable, reason)
		return
	}
	p.members = members
	outcome.Pool = members

	p.quarantine = p.environment.Store.ReadQuarantine()
	if !p.quarantine.Asked {
		// The two errors are not symmetric: missing a quarantine costs one session that says why,
		// and excluding everybody costs all work on the machine. So it excludes nobody, and says so.
		p.warn("clauth's auth_broken list in ~/.clauth/profiles.toml could not be read — no account is being excluded for quarantine, so a quarantined one may be picked; 'claude-doctor' reports the file's state")
	}

	registered := p.environment.Store.RegisteredProfiles()
	if len(registered) == 0 {
		p.refuse(ExitNoProfiles, StateNoProfiles, "no clauth profile has a credential — 'clauth login <name>'")
		return
	}

	p.counter = holders.Counter{
		AccountRoot:  p.environment.AccountRoot,
		LiveSessions: p.environment.Store.ReadLiveSessions(),
		Buckets:      p.environment.Table.Buckets,
		IsAlive:      p.environment.IsAlive,
	}
	p.lookAtEveryPass(registered)

	if pressure.IsPastCeiling && p.request.IsStrict && !p.request.IsForced {
		reason := "a machine ceiling was exceeded"
		if len(outcome.Warnings) > 0 {
			reason = outcome.Warnings[len(outcome.Warnings)-1]
		}
		p.refuse(ExitBackpressure, StateBackpressure, reason)
		return
	}
	if pressure.IsPastCeiling && p.request.IsForced {
		p.warn("--force: proceeding past a machine ceiling that would otherwise refuse")
	}

	if p.pickFromTiers() {
		return
	}
	if len(outcome.Exhausted) > 0 && p.settleExhaustedPool() {
		return
	}
	p.fallBackToActiveProfile()
}

// warn adds a sentence the caller prints.
func (p *picker) warn(warning string) {
	p.outcome.Warnings = append(p.outcome.Warnings, warning)
}

// refuse ends the pick with no seat.
func (p *picker) refuse(exitCode int, state, reason string) {
	p.outcome.ExitCode = exitCode
	p.outcome.Profile = ""
	p.outcome.State = state
	p.outcome.Reason = reason
}
