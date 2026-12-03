package policy

import (
	"fmt"
	"strings"

	"github.com/ZviBaratz/seat-usher/internal/reading"
)

// fallBackToActiveProfile is the last resort when nothing in the pool is usable: the seat clauth
// itself has active.
//
// It falls back to a seat and never to the shared credential file. The exclusions that empty a pool
// (quarantine, disabled) come with load, so this path is rare in calm weather and concentrated in
// bad weather, the opposite of a safe degradation.
func (p *picker) fallBackToActiveProfile() {
	outcome := p.outcome
	store := p.environment.Store
	active, hasActive := store.ActiveProfile()
	declinedWhy := ""
	if hasActive && store.HasCredentialFile(active) {
		switch {
		case store.IsDisabled(active):
			declinedWhy = "disabled"
		case p.quarantine.Holds(active):
			declinedWhy = "auth broken — clauth login " + active
		default:
			outcome.ExitCode = ExitPicked
			outcome.Profile = active
			outcome.Class = ClassFallback
			outcome.State = StateFallback
			outcome.Skipped = append(outcome.Skipped, fmt.Sprintf("fell back to the active account '%s'", active))
			outcome.Picked.Load = reading.MeasuredInteger(loadOfFallback)
			p.publish(active)
			outcome.Reason = fmt.Sprintf("no pool member was usable — fell back to the active account '%s'", active)
			return
		}
	}
	// When the last resort declines, say so and name the seat. A silent decline reads as "clauth's
	// active account did not exist", which is how a quarantined seat being skipped looked from
	// outside. The warning is the sentence every caller prints; the skipped entry is the terse one.
	if declinedWhy != "" {
		p.warn(fmt.Sprintf("the last resort declined clauth's active account '%s': %s — this session gets no account of its own rather than one that cannot serve it", active, declinedWhy))
		outcome.Skipped = append(outcome.Skipped, fmt.Sprintf("%s (%s)", active, declinedWhy))
	}
	reason := "no usable account"
	if len(outcome.Skipped) > 0 {
		reason += ": " + strings.Join(outcome.Skipped, ", ")
	}
	p.refuse(ExitNoSeat, StateUnusable, reason)
}

// containsName reports whether names holds name.
func containsName(names []string, name string) bool {
	for _, candidate := range names {
		if candidate == name {
			return true
		}
	}
	return false
}
