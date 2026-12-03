package policy

import "testing"

// defaultBand is the tie band with nothing set, in centipoints.
const defaultBand = 800

// tierOf builds a tier from name and score pairs, in the order given.
func tierOf(seats ...scored) []*Member {
	tier := make([]*Member, len(seats))
	for index, seat := range seats {
		tier[index] = &Member{Profile: seat.profile, Score: seat.score, HasScore: true}
	}
	return tier
}

// scored is one seat of a tier under test.
type scored struct {
	profile string
	score   int64
}

// The table's "round-robin" and "tie by name" rows. Scores separate seats that differ meaningfully.
// Inside the band the difference is noise, and always taking the top would pile every session onto
// one seat.
func TestChooseBreaksATieByLeastRecentlyPickedThenName(t *testing.T) {
	justPickedA1 := map[string]string{"a1": "1800000000"}
	rows := []struct {
		name   string
		tier   []*Member
		stamps map[string]string
		want   string
	}{
		{"with an empty ledger the top score wins",
			tierOf(scored{"a1", 9000}, scored{"b2", 5000}), nil, "a1"},
		{"inside the band the least recently picked wins",
			tierOf(scored{"a1", 9000}, scored{"b2", 8500}), justPickedA1, "b2"},
		// With equal scores the order of walking says a1 and the ledger says b2.
		{"and that is the ledger deciding, not the order",
			tierOf(scored{"a1", 9000}, scored{"b2", 9000}), justPickedA1, "b2"},
		{"outside the band the score wins whatever the ledger says",
			tierOf(scored{"a1", 9000}, scored{"b2", 5000}), justPickedA1, "a1"},
		{"with no ledger entries a tie breaks by name, whatever order the seats came in",
			tierOf(scored{"b2", 9000}, scored{"a1", 9000}), nil, "a1"},
		// The tie breaks by name and not by the score's text: sorted as text, the lower score led.
		{"inside the band with no ledger, the tie breaks by name",
			tierOf(scored{"a1", 9000}, scored{"b2", 8500}), nil, "a1"},
		{"a negative score does not sort ahead of a better one",
			tierOf(scored{"z9", -500}, scored{"a1", -400}), nil, "a1"},
		{"a seat the ledger names beats nobody it ties with",
			tierOf(scored{"a1", 9000}, scored{"b2", 9000}), map[string]string{"a1": "10", "b2": "10"}, "a1"},
	}
	for _, row := range rows {
		if got := choose(row.tier, row.stamps, defaultBand); got != row.want {
			t.Errorf("%s: chose %q, want %q", row.name, got, row.want)
		}
	}
}

// A negative band puts even the best seat outside it, and the picker then chooses nobody.
func TestChooseNamesNobodyInsideANegativeBand(t *testing.T) {
	if got := choose(tierOf(scored{"a1", 9000}), nil, -1); got != "" {
		t.Errorf("a band of -1 chose %q, want nobody", got)
	}
}
