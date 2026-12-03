package policy

import (
	"sort"
	"strconv"

	"github.com/ZviBaratz/seat-usher/internal/ledger"
)

// choose picks one seat from a tier.
//
// The best score sets a band. Every seat whose score is within the band of the best is tied, and
// among those the least recently picked wins; a seat the ledger does not name was never picked. Two
// seats picked at the same moment go to the one whose name sorts first.
//
// The seats are walked in the order of `name<TAB>score` text, bytewise, which is the picker's own
// sort key. tier must not be empty. The result is empty only when the band is negative, which puts
// even the best seat outside it.
func choose(tier []*Member, stamps map[string]string, band int64) string {
	bestScore := tier[0].Score
	for _, seat := range tier[1:] {
		bestScore = max(bestScore, seat.Score)
	}

	ordered := make([]*Member, len(tier))
	copy(ordered, tier)
	sort.SliceStable(ordered, func(i, j int) bool { return sortKeyOf(ordered[i]) < sortKeyOf(ordered[j]) })

	chosen := ""
	var chosenStamp int64
	for _, seat := range ordered {
		if bestScore-seat.Score > band {
			continue
		}
		stamp := ledger.StampOf(stamps, seat.Profile)
		if chosen == "" || stamp < chosenStamp {
			chosen, chosenStamp = seat.Profile, stamp
		}
	}
	return chosen
}

// sortKeyOf is the text a tier is ordered by.
func sortKeyOf(seat *Member) string {
	return seat.Profile + "\t" + strconv.FormatInt(seat.Score, 10)
}
