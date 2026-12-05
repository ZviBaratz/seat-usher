package cli

import (
	"strings"

	"github.com/ZviBaratz/seat-usher/internal/policy"
	"github.com/ZviBaratz/seat-usher/internal/report"
)

// seatNameCharacters are the characters a seat's name may hold.
const seatNameCharacters = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789_.-"

// isSeatName reports whether text can be a seat's name: letters, digits, `-`, `_` and `.`, and
// neither of the two names that mean a directory itself and the one above it.
func isSeatName(text string) bool {
	if text == "" || text == "." || text == ".." {
		return false
	}
	for index := 0; index < len(text); index++ {
		if strings.IndexByte(seatNameCharacters, text[index]) < 0 {
			return false
		}
	}
	return true
}

// verdictFault says what is wrong with a command line that asks for a verdict, or nothing. It says
// nothing about a command line that asks for a pick.
//
// A verdict is about one seat as it stands, so nothing that shapes a pick may stand beside it: an
// option that would be ignored without a word is refused instead. What describes the caller and
// not the request (its name, its pool table, its builder) may stay, so that a wrapper which always
// passes them need not know which question it is carrying. The name is checked because it becomes
// part of a path, and a session's record is a file anyone running as the user can write.
func verdictFault(invocation Invocation) string {
	profile := invocation.VerdictProfile
	if profile == "" {
		return ""
	}
	if !isSeatName(profile) {
		return "--verdict needs a seat's name (letters, digits, - _ and .), got '" + profile + "'"
	}
	shapesAPick := invocation.Directory != "" || invocation.Tenant != "" || invocation.Profile != "" ||
		invocation.IsStrict || invocation.IsForced || invocation.WantsExplanation || invocation.IsDryRun ||
		invocation.HasGate || invocation.Effort != "" || invocation.HasEstimatedMinutes ||
		invocation.SkipsAccountDirectory || invocation.WantsFiveHourLimit
	if shapesAPick {
		return "--verdict asks about one seat as it stands: only --model may shape the question"
	}
	return ""
}

// runVerdict answers the one question `--verdict` asks: what the ranker says of one named seat,
// for the model named beside it.
//
// Nothing is picked: no pool table is read, no ledger or journal line is written and no directory
// is built. The answer is always the JSON object and the exit code is 0 whatever the verdict: a
// spent seat is an answer, not a failure.
func runVerdict(invocation Invocation, system System) int {
	verdict := policy.Judge(environmentOf(invocation, system), invocation.VerdictProfile, invocation.Model)
	say(system.Stdout, report.VerdictJSON(verdict)+"\n")
	return policy.ExitPicked
}
