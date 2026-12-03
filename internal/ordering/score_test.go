package ordering

import (
	"strconv"
	"testing"

	"github.com/ZviBaratz/seat-usher/internal/judge"
	"github.com/ZviBaratz/seat-usher/internal/reading"
	"github.com/ZviBaratz/seat-usher/internal/tuning"
)

// Words the picker's table uses for a figure that is not a number.
const (
	unknownFigure   = "unknown"
	noFiveHourLimit = "none"
)

// Resets the table's scoring rows use, in seconds.
const (
	freshFiveHourReset = "18000"
	oneHour            = "3600"
	twelveHours        = "43200"
	halfAWeek          = "302400"
	sixDays            = "518400"
)

// defaultWeights is the score's weights with nothing set.
var defaultWeights = tuning.ScoreFrom(func(string) (string, bool) { return "", false })

// figureOf reads one of the table's figures: a whole number, or a word for "not a number".
func figureOf(t *testing.T, text string) reading.Integer {
	t.Helper()
	if text == unknownFigure || text == noFiveHourLimit {
		return reading.Integer{}
	}
	value, err := strconv.ParseInt(text, 10, 64)
	if err != nil {
		t.Fatalf("the figure %q is neither a number nor a word the table uses: %v", text, err)
	}
	return reading.Integer{Quality: reading.Measured, Value: value, Unsigned: value >= 0}
}

// seat is one scoring row's seat, in the table's own argument order.
type seat struct {
	fiveHourUtilization string
	fiveHourResetsIn    string
	weekUtilization     string
	holders             int64
	// weekResetsIn defaults to unknown, as the table's helper defaults it.
	weekResetsIn string
}

// scoreOf scores a seat with the default weights.
func scoreOf(t *testing.T, row seat) int64 {
	t.Helper()
	weekResetsIn := row.weekResetsIn
	if weekResetsIn == "" {
		weekResetsIn = unknownFigure
	}
	facts := judge.Facts{
		NoFiveHourLimit: row.fiveHourUtilization == noFiveHourLimit,
		FiveHour: judge.Window{
			Utilization:     figureOf(t, row.fiveHourUtilization),
			ResetsInSeconds: figureOf(t, row.fiveHourResetsIn),
		},
		Week: judge.Window{
			Utilization:     figureOf(t, row.weekUtilization),
			ResetsInSeconds: figureOf(t, weekResetsIn),
		},
	}
	return Score(facts, row.holders, defaultWeights)
}

// The table's "scoring" rows that name a score outright.
func TestScoreIsExactForEachTerm(t *testing.T) {
	rows := []struct {
		name string
		seat seat
		want int64
	}{
		{"base is 5h headroom x100", seat{"0", freshFiveHourReset, "0", 0, ""}, 10000},
		{"base falls with utilization", seat{"40", freshFiveHourReset, "0", 0, ""}, 6000},
		{"a spent week scores 0, a number and not a refusal", seat{"0", freshFiveHourReset, "100", 0, ""}, 0},
		// The table scores this one from a cache with no reset in it: demoted by the score, not by a class.
		{"a spent week with no 5h reset known scores 0 too", seat{"0", unknownFigure, "100", 0, ""}, 0},
		{"an unknown week is not treated as spent", seat{"0", freshFiveHourReset, unknownFigure, 0, ""}, 10000},
		{"holders subtract", seat{"0", freshFiveHourReset, "0", 1, ""}, 9700},
		{"no weekly reset known: exactly the old arithmetic", seat{"0", freshFiveHourReset, "95", 0, unknownFigure}, 3300},
		{"a reset 1 h out lifts the near-spent penalty", seat{"0", freshFiveHourReset, "95", 0, oneHour}, 11000},
		{"an empty week earns no consume-first bonus", seat{"0", freshFiveHourReset, "100", 0, oneHour}, 10000},
		{"A: 40% of the week left, resetting in 6 d", seat{"0", freshFiveHourReset, "60", 0, sixDays}, 11200},
		{"B: 20% of the week left, resetting in 12 h", seat{"0", freshFiveHourReset, "80", 0, twelveHours}, 13720},
		{"P: 5h fresh, week 90% used, resetting in 3.5 d", seat{"0", freshFiveHourReset, "90", 0, halfAWeek}, 9130},
		{"Q: 5h 85% used, week 10% used, the same reset", seat{"85", freshFiveHourReset, "10", 0, halfAWeek}, 10500},
		// The reset is an hour away to show the bonus is withheld by the state itself, not by an
		// unknown reset.
		{"no 5h limit is full 5h headroom with no use-it-or-lose-it bonus", seat{noFiveHourLimit, oneHour, "40", 0, ""}, 10000},
		{"...and scores as an untouched 5h window with no reset known", seat{"0", unknownFigure, "40", 0, ""}, 10000},
	}
	for _, row := range rows {
		if got := scoreOf(t, row.seat); got != row.want {
			t.Errorf("%s: score = %d, want %d", row.name, got, row.want)
		}
	}
}

// The table's "scoring" rows that compare two seats.
func TestScoreOrdersSeats(t *testing.T) {
	rows := []struct {
		name   string
		better seat
		worse  seat
	}{
		{"a near-reset window outscores a fresh one",
			seat{"20", "60", "0", 0, ""}, seat{"20", freshFiveHourReset, "0", 0, ""}},
		{"a nearly-spent window near its reset earns little",
			seat{"20", freshFiveHourReset, "0", 0, ""}, seat{"95", "60", "0", 0, ""}},
		{"7d 96% scores below 7d 60% at equal 5h",
			seat{"0", freshFiveHourReset, "60", 0, ""}, seat{"0", freshFiveHourReset, "96", 0, ""}},
		{"a fresh week outranks a spent one at equal 5h",
			seat{"0", unknownFigure, "2", 0, ""}, seat{"0", unknownFigure, "100", 0, ""}},
		// Recorded, not endorsed: since the weekly axis got its own bonus it can outweigh the 5h axis
		// outright, and by more than the tie band.
		{"cross-axis: weekly headroom outranks 5h headroom",
			seat{"85", freshFiveHourReset, "10", 0, halfAWeek}, seat{"0", freshFiveHourReset, "90", 0, halfAWeek}},
	}
	for _, row := range rows {
		better, worse := scoreOf(t, row.better), scoreOf(t, row.worse)
		if better <= worse {
			t.Errorf("%s: scores are %d and %d, want the first higher", row.name, better, worse)
		}
	}
}

// The table's two corrections to the use-it-or-lose-it bonus, and the row about crowding.
func TestScoreGivesNoBonusWithoutAComingReset(t *testing.T) {
	fresh := scoreOf(t, seat{"20", freshFiveHourReset, "0", 0, ""})
	if got := scoreOf(t, seat{"20", unknownFigure, "0", 0, ""}); got != fresh {
		t.Errorf("an unknown 5h reset scores %d, want exactly a fresh window's %d", got, fresh)
	}
	if got := scoreOf(t, seat{"20", "-61", "0", 0, ""}); got != fresh {
		t.Errorf("a window that already reset scores %d, want exactly a fresh window's %d", got, fresh)
	}

	costOnEmptySeat := scoreOf(t, seat{"0", freshFiveHourReset, "0", 0, ""}) - scoreOf(t, seat{"0", freshFiveHourReset, "0", 1, ""})
	costOnFullSeat := scoreOf(t, seat{"80", freshFiveHourReset, "0", 0, ""}) - scoreOf(t, seat{"80", freshFiveHourReset, "0", 1, ""})
	if costOnEmptySeat >= costOnFullSeat {
		t.Errorf("a holder costs %d on an empty seat and %d on a full one, want it dearer on the fuller", costOnEmptySeat, costOnFullSeat)
	}
}

// A plan with no 5h limit scores as full 5h headroom and earns no 5h bonus, whatever reset is read.
func TestScoreTreatsNoFiveHourLimitAsFullHeadroom(t *testing.T) {
	want := scoreOf(t, seat{"0", freshFiveHourReset, "40", 2, oneHour})
	if got := scoreOf(t, seat{noFiveHourLimit, "60", "40", 2, oneHour}); got != want {
		t.Errorf("a seat with no 5h limit scores %d, want %d: full headroom and no 5h bonus", got, want)
	}
}
