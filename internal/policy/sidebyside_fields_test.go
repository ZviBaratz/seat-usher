package policy

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/ZviBaratz/seat-usher/internal/judge"
	"github.com/ZviBaratz/seat-usher/internal/reading"
)

// fieldSeparator separates a printed field's name from its value. No fixture holds the character.
const fieldSeparator = "\x1f"

// Names of the fields that open a record and count an array's entries.
const (
	pickField   = "pick"
	countSuffix = ".count"
)

// rowSeparator separates the columns of a ranking row and of an exhausted seat's row, as the picker
// writes them.
const rowSeparator = "\t"

// The picker's scalar outputs, by the name the snippet prints each under. Every one is the variable
// `_claude_pick_<name>`.
var pickerScalars = []string{
	"state", "class", "reason", "score", "u5", "uw", "r5", "rw", "age", "r5_at", "rw_at", "tier", "holders",
	"load", "overflow", "spilled", "spill_reset", "tenant", "leastbad", "leastbad_reset", "spend", "fetched",
	"spend_txt", "mw_label", "mw_util", "mw_reset_at", "mw_state", "no_5h_limit",
}

// The picker's array outputs, by the name the snippet prints each under.
const (
	skippedArray   = "skipped"
	warningsArray  = "warnings"
	explainArray   = "explain"
	exhaustedArray = "exhausted"
	reportArray    = "report"
)

// emitFunction is the zsh that prints one pick's outputs, one `name<separator>value` line each. The
// report is read from the file the pick's standard error was sent to.
var emitFunction = strings.Join([]string{
	`sep=$'\x1f'`,
	`emit_array() {  # $1 = printed name, $2... = entries`,
	`  local name="$1" entry index=0; shift`,
	`  for entry in "$@"; do print -r -- "${name}.${index}${sep}${entry}"; index=$(( index + 1 )); done`,
	`  print -r -- "${name}` + countSuffix + `${sep}${index}"`,
	`}`,
	`emit() {  # $1 = the pick's label, $2 = its return code`,
	`  local name line`,
	`  local -a report_lines`,
	`  print -r -- "` + pickField + `${sep}$1"`,
	`  print -r -- "rc${sep}$2"`,
	`  print -r -- "profile${sep}$REPLY"`,
	`  for name in ` + strings.Join(pickerScalars, " ") + `; do`,
	`    print -r -- "${name}${sep}${(P)${:-_claude_pick_${name}}}"`,
	`  done`,
	`  print -r -- "machine_load${sep}$_CML_LOAD1"`,
	`  print -r -- "machine_cpus${sep}$_CML_NCPU"`,
	`  print -r -- "machine_swap${sep}$_CML_SWAPPCT"`,
	`  emit_array ` + skippedArray + ` "${_claude_pick_skipped[@]}"`,
	`  emit_array ` + warningsArray + ` "${_claude_pick_warnings[@]}"`,
	`  emit_array ` + explainArray + ` "${_claude_pick_explain[@]}"`,
	`  emit_array ` + exhaustedArray + ` "${_claude_pick_exhausted[@]}"`,
	`  while IFS= read -r line; do report_lines+=( "$line" ); done < "$HOME/.report"`,
	`  emit_array ` + reportArray + ` "${report_lines[@]}"`,
	`}`,
}, "\n")

// flag prints a yes-or-no as the picker holds one.
func flag(isSet bool) string {
	if isSet {
		return "1"
	}
	return "0"
}

// rankedScore prints a seat's score as its ranking row holds it: empty for a seat that was not scored.
func rankedScore(member *Member) string {
	if member == nil || !member.HasScore {
		return ""
	}
	return strconv.FormatInt(member.Score, 10)
}

// fieldsOf prints an outcome as the picker's output variables hold it, by printed name.
//
// What a pick publishes about the seat it ended on comes from two places, as in the picker. The 5h
// figures, the week's utilization, the age, the holders, the score and the no-5h-limit flag are the
// ranking row's, so that the report is about the decision; a last-resort seat no pass looked at has
// none. The tier, the week's reset, the spend and the model window are read again for publishing.
func fieldsOf(outcome Outcome) map[string]string {
	unknown := reading.UnknownText
	fields := map[string]string{
		"rc":             strconv.Itoa(outcome.ExitCode),
		"profile":        outcome.Profile,
		"state":          outcome.State,
		"class":          outcome.Class,
		"reason":         outcome.Reason,
		"machine_load":   outcome.Machine.OneMinuteHundredths.Text(),
		"machine_cpus":   outcome.Machine.CPUThreads.Text(),
		"machine_swap":   outcome.Machine.SwapUsedPercent.Text(),
		"score":          "",
		"u5":             unknown,
		"uw":             unknown,
		"r5":             unknown,
		"rw":             unknown,
		"age":            unknown,
		"r5_at":          unknown,
		"rw_at":          unknown,
		"tier":           unknown,
		"holders":        "0",
		"load":           "",
		"overflow":       flag(outcome.IsOverflow),
		"spilled":        flag(outcome.IsSpilled),
		"spill_reset":    outcome.SpillReset.Text(),
		"tenant":         outcome.Tenant.Tenant,
		"leastbad":       outcome.LeastBad,
		"leastbad_reset": outcome.LeastBadReset.Text(),
		"spend":          unknown,
		"fetched":        unknown,
		"spend_txt":      "",
		"mw_label":       "",
		"mw_util":        unknown,
		"mw_reset_at":    unknown,
		"mw_state":       "",
		"no_5h_limit":    "0",
	}
	if outcome.ExitCode == ExitPicked {
		publishedFieldsInto(fields, outcome.Picked)
	}

	addArray(fields, skippedArray, outcome.Skipped)
	addArray(fields, warningsArray, outcome.Warnings)
	addArray(fields, reportArray, outcome.Report)

	explainRows := make([][]string, len(outcome.Members))
	for index, member := range outcome.Members {
		explainRows[index] = []string{
			member.Profile, member.Class, member.Why,
			member.Facts.FiveHour.Utilization.Text(), member.Facts.Week.Utilization.Text(), member.Facts.AgeSeconds.Text(),
			strconv.FormatInt(member.Holders, 10), rankedScore(member),
			member.Facts.FiveHour.ResetsInSeconds.Text(), member.Facts.FiveHour.ResetsAtEpoch.Text(),
			flag(member.Facts.NoFiveHourLimit),
		}
	}
	addRows(fields, explainArray, explainRows)

	exhaustedRows := make([][]string, len(outcome.Exhausted))
	for index, seat := range outcome.Exhausted {
		exhaustedRows[index] = []string{
			seat.Profile, seat.Facts.FiveHour.Utilization.Text(), seat.Facts.Week.Utilization.Text(),
			seat.Facts.FiveHour.ResetsInSeconds.Text(), seat.BlockReset.Text(), string(seat.Kind), seat.WindowText,
			flag(seat.Facts.NoFiveHourLimit),
		}
	}
	addRows(fields, exhaustedArray, exhaustedRows)
	return fields
}

// publishedFieldsInto fills in what a pick publishes about the seat it ended on.
func publishedFieldsInto(fields map[string]string, published Published) {
	if row := published.Row; row != nil {
		fields["u5"] = row.Facts.FiveHour.Utilization.Text()
		fields["uw"] = row.Facts.Week.Utilization.Text()
		fields["r5"] = row.Facts.FiveHour.ResetsInSeconds.Text()
		fields["r5_at"] = row.Facts.FiveHour.ResetsAtEpoch.Text()
		fields["age"] = row.Facts.AgeSeconds.Text()
		fields["holders"] = strconv.FormatInt(row.Holders, 10)
		fields["score"] = rankedScore(row)
	}
	fields["no_5h_limit"] = flag(published.HasNoFiveHourLimit())
	facts := published.Facts
	fields["rw"] = facts.Week.ResetsInSeconds.Text()
	fields["rw_at"] = facts.Week.ResetsAtEpoch.Text()
	fields["spend"] = facts.Spend.String()
	fields["spend_txt"] = facts.SpendText
	fields["tier"], fields["fetched"] = tierAndFetchedOf(facts)
	fields["load"] = published.Load.Text()
	if window := published.ModelWindow; window.HasWindow() {
		fields["mw_label"] = window.Label
		fields["mw_util"] = window.Utilization.Text()
		fields["mw_reset_at"] = window.ResetsAtEpoch.Text()
		fields["mw_state"] = window.State.String()
	}
}

// tierAndFetchedOf prints a seat's plan tier and its reading's stamp as the picker holds them.
func tierAndFetchedOf(facts judge.Facts) (tier, fetched string) {
	tier, fetched = reading.UnknownText, reading.UnknownText
	if facts.PlanTier.IsMeasured() {
		tier = facts.PlanTier.Value
	}
	if facts.FetchedAtMillis.IsCount() {
		fetched = facts.FetchedAtMillis.Text()
	}
	return tier, fetched
}

// addArray adds an array's entries and its count under a printed name.
func addArray(fields map[string]string, name string, entries []string) {
	for index, entry := range entries {
		fields[fmt.Sprintf("%s.%d", name, index)] = entry
	}
	fields[name+countSuffix] = strconv.Itoa(len(entries))
}

// addRows adds an array of rows, one field per column, and the array's count.
func addRows(fields map[string]string, name string, rows [][]string) {
	for rowIndex, row := range rows {
		for columnIndex, column := range row {
			fields[fmt.Sprintf("%s.%d.%d", name, rowIndex, columnIndex)] = column
		}
	}
	fields[name+countSuffix] = strconv.Itoa(len(rows))
}

// isRowArray reports whether a printed array holds rows of columns.
func isRowArray(name string) bool { return name == explainArray || name == exhaustedArray }

// printedPicks reads what the reference picker printed into one field map per pick, by label. A
// row is split into its columns, so that each is compared on its own: two columns of one row can
// come from two readings of the clock.
func printedPicks(lines []string) (map[string]map[string]string, error) {
	picks := map[string]map[string]string{}
	var current map[string]string
	for _, line := range lines {
		name, value, hasSeparator := strings.Cut(line, fieldSeparator)
		if !hasSeparator {
			return nil, fmt.Errorf("the reference picker printed a line that is not a field: %q", line)
		}
		if name == pickField {
			current = map[string]string{}
			picks[value] = current
			continue
		}
		if current == nil {
			return nil, fmt.Errorf("the reference picker printed the field %q before any pick", name)
		}
		arrayName, _, isArrayEntry := strings.Cut(name, ".")
		if isArrayEntry && isRowArray(arrayName) && !strings.HasSuffix(name, countSuffix) {
			for columnIndex, column := range strings.Split(value, rowSeparator) {
				current[fmt.Sprintf("%s.%d", name, columnIndex)] = column
			}
			continue
		}
		current[name] = value
	}
	return picks, nil
}
