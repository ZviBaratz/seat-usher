package policy

import (
	"fmt"
	"math"
	"time"

	"github.com/ZviBaratz/seat-usher/internal/ledger"
)

// pickFromTiers picks from the best tier that has a seat: eligible, then weekly-spent, then unknown.
// It reports whether it picked.
//
// Weekly-spent is above unknown because a measurement outranks the absence of one: a spent week is a
// measured, still usable seat, and an unreadable one is not known to be anything.
func (p *picker) pickFromTiers() bool {
	tier, class := p.eligible, ClassEligible
	switch {
	case len(p.eligible) > 0:
	case len(p.weeklySpent) > 0:
		tier, class = p.weeklySpent, ClassWeeklySpent
	case len(p.unknowns) > 0:
		tier, class = p.unknowns, ClassUnknown
	default:
		return false
	}
	p.outcome.Class = class

	// One lock around read, decide and write. A deterministic sort cannot close the race of two
	// shells in one second: both would read the same "least recent" and both would choose it.
	held := p.lockLedger()
	chosen := choose(tier, p.ledger.Read(), p.knobs.RoundRobinBand)
	if chosen == "" {
		// Only a negative band leaves a tier with no seat inside it. The pick then goes on to the
		// exhausted seats and the last resort, still carrying this tier's class, as the picker does.
		held.Release()
		return false
	}
	p.record(chosen)
	held.Release()

	p.finishWith(chosen)
	return true
}

// maxLockWaitSeconds is the longest wait a duration can hold, about 292 years.
const maxLockWaitSeconds = math.MaxInt64 / int64(time.Second)

// lockWait is the lock-wait knob's seconds as a duration. A wait longer than a duration can hold
// is held at the longest one, and every negative wait is the same wait with no end. Multiplied
// out as it stands, either would wrap into a wait of some other length.
func lockWait(seconds int64) time.Duration {
	switch {
	case seconds < 0:
		return -time.Second
	case seconds > maxLockWaitSeconds:
		return time.Duration(maxLockWaitSeconds) * time.Second
	default:
		return time.Duration(seconds) * time.Second
	}
}

// lockLedger takes the ledger lock, or warns and goes on without it. The result may be nil, and
// releasing nil is safe.
func (p *picker) lockLedger() *ledger.Held {
	held, err := p.ledger.Lock(lockWait(p.knobs.LockWaitSeconds))
	if err != nil {
		p.warn(fmt.Sprintf("could not take the pick ledger lock within %ss — proceeding unlocked, so two launches in the same second may choose the same account", p.knobs.LockWaitText))
		return nil
	}
	return held
}

// record writes the pick to the ledger, unless this is a dry run. A ledger that cannot be written
// costs the next tie its memory and nothing else, so the failure does not stop the pick.
func (p *picker) record(profile string) {
	if p.request.IsDryRun {
		return
	}
	_ = p.ledger.Record(profile, p.environment.Now)
}

// finishWith ends the pick on a seat.
func (p *picker) finishWith(profile string) {
	p.outcome.ExitCode = ExitPicked
	p.outcome.Profile = profile
	p.outcome.State = StatePicked
	p.noteSpill(profile)
	p.publish(profile)
}

// noteSpill says so when the seat picked is one the pool spilled onto.
func (p *picker) noteSpill(profile string) {
	if !p.outcome.IsSpilled || !containsName(p.members.Spill, profile) {
		return
	}
	earliest := ""
	if when := p.resetText(p.outcome.SpillReset); when != "" {
		earliest = "; its earliest reset is " + when
	}
	poolLabel := p.poolLabel()
	p.warn(fmt.Sprintf("spilled to '%s': every member of %s is exhausted%s", profile, poolLabel, earliest))
}

// poolLabel names the pool in a message. The branch is spelled out because the short form once
// printed a pinned tenant's name twice.
func (p *picker) poolLabel() string {
	if tenant := p.request.Tenant.Tenant; tenant != "" {
		return fmt.Sprintf("pool '%s'", tenant)
	}
	return "the account pool"
}
