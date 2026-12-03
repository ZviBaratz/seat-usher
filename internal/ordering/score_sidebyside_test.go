package ordering

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/ZviBaratz/seat-usher/internal/judge"
	"github.com/ZviBaratz/seat-usher/internal/reference"
	"github.com/ZviBaratz/seat-usher/internal/tuning"
)

// The figures the score is compared over. Each list brackets the thresholds the arithmetic turns
// on: a spent and an overspent window, the two ends of each reset's range, and the week's low mark.
var (
	gridFiveHourUtilizations = []string{noFiveHourLimit, unknownFigure, "0", "20", "85", "97", "100", "150"}
	gridFiveHourResets       = []string{unknownFigure, "-61", "0", "1", "60", "9000", "17999", "18000", "99999"}
	gridWeekUtilizations     = []string{unknownFigure, "0", "10", "60", "85", "86", "96", "100", "130"}
	gridHolders              = []int64{0, 1, 11}
	gridWeekResets           = []string{unknownFigure, "-5", "0", "3600", "302400", "604799", "604800"}
)

// scoreKnobs are the weight settings the grid is scored under. Each holds values this code reads
// as the shell does; a fraction and an expression are read differently, as docs/parity.md lists.
var scoreKnobs = []map[string]string{
	nil,
	{tuning.ExpireWeightVariable: "0"},
	{tuning.HolderWeightVariable: "10", tuning.CrowdWeightVariable: "0"},
	{tuning.WeekLowVariable: "0"},
	{tuning.WeekLowVariable: "50"},
	{tuning.WeekLowVariable: "-5"},
	{tuning.WeekExpireWeightVariable: "0"},
	{tuning.ExpireWeightVariable: "oops", tuning.CrowdWeightVariable: " 7 "},
	{tuning.ExpireWeightVariable: "-50", tuning.WeekExpireWeightVariable: "+900"},
}

// scoreSnippet is the zsh that prints one line per grid point: the five arguments and the score.
// The score function prints its answer itself, so no line costs a process.
func scoreSnippet(knobs map[string]string) string {
	names := make([]string, 0, len(knobs))
	for name := range knobs {
		names = append(names, name)
	}
	slices.Sort(names)
	lines := make([]string, 0, len(names)+8)
	for _, name := range names {
		lines = append(lines, name+"="+reference.Quote(knobs[name]))
	}
	holders := make([]string, len(gridHolders))
	for index, count := range gridHolders {
		holders[index] = fmt.Sprint(count)
	}
	return strings.Join(append(lines,
		"for u5 in "+strings.Join(gridFiveHourUtilizations, " ")+"; do",
		"for r5 in "+strings.Join(gridFiveHourResets, " ")+"; do",
		"for uw in "+strings.Join(gridWeekUtilizations, " ")+"; do",
		"for h in "+strings.Join(holders, " ")+"; do",
		"for rw in "+strings.Join(gridWeekResets, " ")+"; do",
		`  print -rn -- "$u5 $r5 $uw $h $rw "`,
		`  _claude_pick_score $u5 $r5 $uw $h $rw`,
		"done; done; done; done; done",
	), "\n")
}

// TestScoresAgreeWithTheReferencePicker scores every point of the grid with the zsh picker's own
// function and with Score, under each weight setting, and fails on any score that differs.
func TestScoresAgreeWithTheReferencePicker(t *testing.T) {
	dotfiles := reference.Dotfiles(t)
	home := reference.NewHome(t)
	comparedScores := 0
	for _, knobs := range scoreKnobs {
		weights := tuning.ScoreFrom(func(name string) (string, bool) {
			value, isSet := knobs[name]
			return value, isSet
		})
		printed := map[string]string{}
		for _, line := range home.RunFunctions(t, dotfiles, scoreSnippet(knobs)).Lines() {
			lastSpace := strings.LastIndex(line, " ")
			if lastSpace < 0 {
				t.Fatalf("the reference picker printed a line that is not a score: %q", line)
			}
			printed[line[:lastSpace]] = line[lastSpace+1:]
		}
		for _, fiveHourUtilization := range gridFiveHourUtilizations {
			for _, fiveHourResetsIn := range gridFiveHourResets {
				for _, weekUtilization := range gridWeekUtilizations {
					for _, holders := range gridHolders {
						for _, weekResetsIn := range gridWeekResets {
							point := fmt.Sprintf("%s %s %s %d %s", fiveHourUtilization, fiveHourResetsIn, weekUtilization, holders, weekResetsIn)
							facts := judge.Facts{
								NoFiveHourLimit: fiveHourUtilization == noFiveHourLimit,
								FiveHour:        judge.Window{Utilization: figureOf(t, fiveHourUtilization), ResetsInSeconds: figureOf(t, fiveHourResetsIn)},
								Week:            judge.Window{Utilization: figureOf(t, weekUtilization), ResetsInSeconds: figureOf(t, weekResetsIn)},
							}
							comparedScores++
							if got, want := fmt.Sprint(Score(facts, holders, weights)), printed[point]; got != want {
								t.Errorf("under %v, the score of (%s) is %q in the reference picker and %s here", knobs, point, want, got)
							}
						}
					}
				}
			}
		}
	}
	t.Logf("%d scores compared", comparedScores)
}
