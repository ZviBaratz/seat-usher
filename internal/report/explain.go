package report

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/ZviBaratz/seat-usher/internal/policy"
	"github.com/ZviBaratz/seat-usher/internal/reading"
)

// Words of the `--explain` block.
const (
	// explainRowFormat lays out the table's header and each seat's row.
	explainRowFormat = "  %-14s %-12s %5s %5s %7s %5s %9s  %s"
	// noTenant and everyProfile stand where a tenant and a pool would be named.
	noTenant     = "<none>"
	everyProfile = "<every registered profile>"
	// noFiveHourColumn is the 5h column of a seat whose plan has no 5h limit, and noFiveHourWhy
	// its reason when nothing else is one. `unknown` there would say a reading failed.
	noFiveHourColumn = "none"
	noFiveHourWhy    = "no 5h limit"
	// noScore is the score column of a seat that was not scored.
	noScore = "-"
	// homeShorthand stands for the caller's home directory at the start of a path.
	homeShorthand = "~"
)

// Explanation is what the `--explain` block needs besides the pick itself.
type Explanation struct {
	// Program is the name every line of the command starts with.
	Program string
	// Directory is the directory the pick was routed for, and Home the caller's home directory.
	Directory, Home string
	// Model is the session's model as the caller named it, or empty.
	Model string
}

// Explain is the block a person reads to see why a pick went the way it did: the route, a row per
// seat that was looked at, the machine, the warnings and the result. Each entry is one line.
func Explain(outcome policy.Outcome, explanation Explanation) []string {
	var lines []string
	line := func(text string) { lines = append(lines, text) }

	directory := explanation.Directory
	if explanation.Home != "" && strings.HasPrefix(directory, explanation.Home) {
		directory = homeShorthand + strings.TrimPrefix(directory, explanation.Home)
	}
	line(fmt.Sprintf("%s: dir %s", explanation.Program, directory))

	tenant := noTenant
	if outcome.Tenant.Tenant != "" {
		tenant = outcome.Tenant.Tenant
	}
	if outcome.Tenant.State != "" {
		tenant += " (" + outcome.Tenant.State + ")"
	}
	line("  tenant: " + tenant)

	pool := everyProfile
	if len(outcome.Pool.Pool) > 0 {
		pool = strings.Join(outcome.Pool.Pool, " ")
	}
	line("  pool:   " + pool)
	if explanation.Model != "" {
		line("  model:  " + explanation.Model)
	}
	if len(outcome.Pool.Overflow) > 0 {
		line("  overflow: " + strings.Join(outcome.Pool.Overflow, " "))
	}
	if len(outcome.Pool.Spill) > 0 {
		engagement := "not engaged"
		if outcome.IsSpilled {
			engagement = "engaged: every pool member is exhausted"
		}
		spillSeats := strings.Join(outcome.Pool.Spill, " ")
		line(fmt.Sprintf("  spill:    %s (%s)", spillSeats, engagement))
	}

	line(fmt.Sprintf(explainRowFormat, "PROFILE", "CLASS", "5H", "7D", "AGE", "HOLD", "SCORE", "WHY"))
	for _, seat := range outcome.Members {
		line(seatRow(seat))
	}
	for _, phrase := range outcome.Skipped {
		line("  skipped: " + phrase)
	}
	load := oneMinuteLoadOrUnknown(outcome)
	threads := outcome.Machine.CPUThreads.Text()
	swap := percentOrUnknown(outcome.Machine.SwapUsedPercent)
	line(fmt.Sprintf("  machine: load %s on %s threads, swap %s", load, threads, swap))
	for _, warning := range outcome.Warnings {
		line("  warning: " + warning)
	}
	if outcome.ExitCode == policy.ExitPicked {
		score := ""
		if seat := outcome.Picked.Row; seat != nil && seat.HasScore {
			score = ", score " + strconv.FormatInt(seat.Score, 10)
		}
		line(fmt.Sprintf("  picked:  %s (%s%s)", outcome.Profile, outcome.Class, score))
	} else {
		line(fmt.Sprintf("  refused: %s — %s", outcome.State, outcome.Reason))
	}
	return lines
}

// seatRow is one seat's row of the table.
func seatRow(seat *policy.Member) string {
	fiveHour := seat.Facts.FiveHour.Utilization.Text()
	why := seat.Why
	if seat.Facts.NoFiveHourLimit {
		fiveHour = noFiveHourColumn
		if why == "" {
			why = noFiveHourWhy
		}
	}
	score := noScore
	if seat.HasScore {
		score = strconv.FormatInt(seat.Score, 10)
	}
	return fmt.Sprintf(explainRowFormat, seat.Profile, seat.Class, fiveHour,
		seat.Facts.Week.Utilization.Text(), seat.Facts.AgeSeconds.Text(), strconv.FormatInt(seat.Holders, 10), score, why)
}

// oneMinuteLoadOrUnknown is the one-minute load for a person. An unmeasured one is the word
// `unknown` here and null in the JSON answer: neither is ever 0.
func oneMinuteLoadOrUnknown(outcome policy.Outcome) string {
	text, isMeasured := oneMinuteLoadText(outcome.Machine)
	if !isMeasured {
		return reading.UnknownText
	}
	return text
}

// percentOrUnknown is a percentage for a person: `unknown`, never `unknown%`. A percent sign on a
// word that is not a number reads as a measurement of nothing.
func percentOrUnknown(figure reading.Integer) string {
	if !figure.IsCount() {
		return reading.UnknownText
	}
	return figure.Text() + "%"
}

// RefusalLine is the one line that names a refusal on standard error, for a caller that asked for
// neither the JSON answer nor the `--explain` block. An exit code is not a reason.
func RefusalLine(program string, outcome policy.Outcome) string {
	state := outcome.State
	if state == "" {
		state = reading.UnknownText
	}
	reason := outcome.Reason
	if reason == "" {
		reason = "no reason was recorded"
	}
	return fmt.Sprintf("%s: refused (%s) — %s", program, state, reason)
}
