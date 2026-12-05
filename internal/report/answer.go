package report

import (
	"fmt"
	"strconv"

	"github.com/ZviBaratz/seat-usher/internal/admitting"
	"github.com/ZviBaratz/seat-usher/internal/instant"
	"github.com/ZviBaratz/seat-usher/internal/machine"
	"github.com/ZviBaratz/seat-usher/internal/policy"
	"github.com/ZviBaratz/seat-usher/internal/reading"
)

// Answer is everything one run has to say about its pick.
type Answer struct {
	// Outcome is the pick, after the gate when one was asked.
	Outcome policy.Outcome
	// Model is the session's model as the caller named it, or empty.
	Model string
	// ConfigDir is the account directory that was built for the picked seat, or empty when none
	// was: on a refusal, on a dry run, and when the builder gave no directory.
	ConfigDir string
	// Gate is the gate's part of the answer, or nil when the caller asked for no gate.
	Gate *GateAnswer
	// SaysFiveHourLimit adds a key to the object's usage that the contract's object does not
	// have: whether the picked seat's plan has no 5h limit.
	SaysFiveHourLimit bool
}

// GateAnswer is what the gate was asked and what it decided.
type GateAnswer struct {
	// Effort is the lane's effort as the caller named it.
	Effort string
	// EstimatedMinutes is how long the lane is expected to run, as the caller wrote it.
	EstimatedMinutes string
	// Decision is the gate's answer. It is meaningful when WasAsked is true.
	Decision admitting.Decision
	// WasAsked is false when the pick ended on no seat, so the gate had nothing to admit.
	WasAsked bool
}

// loadHundredths is how many hundredths the one-minute load is counted in.
const loadHundredths = 100

// JSON prints the answer as the one object a machine reads.
//
// Every key is always present. A figure that was not measured is null and never 0, and a refusal
// names no seat.
func JSON(answer Answer) string {
	return renderJSON(answerObject(answer))
}

// answerObject builds the answer's object, key by key in the order the contract lists them.
func answerObject(answer Answer) object {
	outcome := answer.Outcome
	picked := outcome.Picked
	usage := usageOf(picked)
	fiveHourReset := instantOrNull(rowFigure(picked, func(seat *policy.Member) reading.Integer {
		return seat.Facts.FiveHour.ResetsAtEpoch
	}))

	return object{
		{"tenant", textOrNull(outcome.Tenant.Tenant)},
		{"tenant_state", textOrNull(outcome.Tenant.State)},
		{"profile", textOrNull(outcome.Profile)},
		{"tier", tierOf(picked)},
		{"config_dir", textOrNull(answer.ConfigDir)},
		{"score", scoreOf(picked.Row)},
		{"class", textOrNull(outcome.Class)},
		{"state", outcome.State},
		{"reason", textOrNull(outcome.Reason)},
		{"exit_code", number(strconv.Itoa(outcome.ExitCode))},
		{"overflow", outcome.IsOverflow},
		{"spilled", outcome.IsSpilled},
		{"model", textOrNull(answer.Model)},
		{"usage", usageObjectOf(answer, usage)},
		{"resets_at", object{
			{"five_hour", fiveHourReset},
			{"weekly", instantOrNull(picked.Facts.Week.ResetsAtEpoch)},
		}},
		{"machine", machineOf(outcome.Machine)},
		{"gate", gateOf(answer, usage, fiveHourReset)},
		{"warnings", stringsOf(outcome.Warnings)},
		{"notes", stringsOf(outcome.Skipped)},
		{"skipped", skippedOf(outcome)},
	}
}

// noFiveHourLimitKey is the one key of the answer that the contract's object does not have. It is
// printed only for a caller that asked for it.
const noFiveHourLimitKey = "no_five_hour_limit"

// usageObjectOf is the answer's usage object: the contract's five keys and, for a caller that
// asked, whether the picked seat's plan has no 5h limit.
//
// The 5h figure is null both for a plan with no 5h limit and for a seat that was not measured.
// The added key tells the two apart, and sits below the figure it explains.
func usageObjectOf(answer Answer, usage usageFigures) object {
	picked := answer.Outcome.Picked
	usageObject := object{{"five_hour", usage.fiveHour}}
	if answer.SaysFiveHourLimit {
		usageObject = append(usageObject, member{noFiveHourLimitKey, picked.HasNoFiveHourLimit()})
	}
	return append(usageObject,
		member{"weekly", usage.weekly},
		member{"cache_age_s", usage.cacheAge},
		member{"spend", usage.spend},
		member{"model_window", modelWindowOf(picked)},
	)
}

// usageFigures are the picked seat's usage figures as the answer reports them. The gate's object
// repeats two of them.
type usageFigures struct {
	fiveHour, weekly, cacheAge, spend any
}

// usageOf reads the picked seat's usage figures.
//
// The 5h figure, the week's and the reading's age are the ranking row's, so that the answer is about
// the reading the pick was made on. A last-resort seat that no pass looked at has no row, and a
// refusal has no seat, so all three are null there. The spend is read for publishing, and a refusal
// reports it as the word `unknown`.
func usageOf(picked policy.Published) usageFigures {
	return usageFigures{
		fiveHour: wholeNumber(rowFigure(picked, func(seat *policy.Member) reading.Integer {
			return seat.Facts.FiveHour.Utilization
		}).Text()),
		weekly: wholeNumber(rowFigure(picked, func(seat *policy.Member) reading.Integer {
			return seat.Facts.Week.Utilization
		}).Text()),
		cacheAge: wholeNumber(rowFigure(picked, func(seat *policy.Member) reading.Integer {
			return seat.Facts.AgeSeconds
		}).Text()),
		spend: textOrNull(picked.Facts.Spend.String()),
	}
}

// rowFigure reads one figure of the picked seat's ranking row, or an unmeasured one when the seat
// has no row.
func rowFigure(picked policy.Published, figure func(seat *policy.Member) reading.Integer) reading.Integer {
	if picked.Row == nil {
		return reading.Integer{}
	}
	return figure(picked.Row)
}

// tierOf is the picked seat's plan tier, the one string the answer takes out of a usage cache.
//
// The picker keeps the word `unknown` for a tier it does not have and prints that as null, so a
// cache whose tier is that very word has no tier either.
func tierOf(picked policy.Published) any {
	tier := picked.Facts.PlanTier
	if !tier.IsMeasured() || tier.Value == reading.UnknownText {
		return nil
	}
	return textOrNull(tier.Value)
}

// scoreOf is a seat's score, or null for a seat that was not scored.
func scoreOf(seat *policy.Member) any {
	if seat == nil || !seat.HasScore {
		return nil
	}
	return number(strconv.FormatInt(seat.Score, 10))
}

// instantOrNull is an instant in RFC 3339, in UTC, or null when none was read.
//
// The answer carries UTC and the lines for a person carry local time: one instant, two renderings,
// and the one a machine reads is the unambiguous one.
func instantOrNull(epochSeconds reading.Integer) any {
	if wholeNumber(epochSeconds.Text()) == nil {
		return nil
	}
	return instant.UTCText(epochSeconds.Value)
}

// modelWindowOf is the picked seat's worst weekly window for the session's model, or null when no
// model was named or no window governs it. It is the ranking's report, and not the window the gate
// decided on.
func modelWindowOf(picked policy.Published) any {
	window := picked.ModelWindow
	if !window.HasWindow() || window.Label == "" {
		return nil
	}
	return object{
		{"label", window.Label},
		{"utilization", wholeNumber(window.Utilization.Text())},
		{"resets_at", instantOrNull(window.ResetsAtEpoch)},
		{"state", window.State.String()},
	}
}

// machineOf is the machine's load as the pick read it.
func machineOf(load machine.Load) any {
	return object{
		{"load1", oneMinuteLoadOrNull(load)},
		{"ncpu", wholeNumber(load.CPUThreads.Text())},
		{"swap_used_pct", wholeNumber(load.SwapUsedPercent.Text())},
	}
}

// oneMinuteLoadOrNull is the one-minute load as a decimal, or null when it was not measured.
func oneMinuteLoadOrNull(load machine.Load) any {
	text, isMeasured := oneMinuteLoadText(load)
	if !isMeasured {
		return nil
	}
	return number(text)
}

// oneMinuteLoadText is the one-minute load as a decimal with two places, built from the hundredths
// the reading holds. It reports false when the load was not read as plain digits.
func oneMinuteLoadText(load machine.Load) (text string, isMeasured bool) {
	hundredths := load.OneMinuteHundredths
	if !hundredths.IsCount() {
		return "", false
	}
	return fmt.Sprintf("%d.%02d", hundredths.Value/loadHundredths, hundredths.Value%loadHundredths), true
}

// gateOf is the gate's object, or null when the caller asked for no gate.
//
// When the gate was asked for and the pick ended on no seat, the gate decided nothing: its rate,
// its projection, its limits and its verdict are null, and the figures it would have judged are
// still the pick's.
func gateOf(answer Answer, usage usageFigures, fiveHourReset any) any {
	gate := answer.Gate
	if gate == nil {
		return nil
	}
	var rate, projected, maxPercent, cacheMaxAge, window, bills, verdict any
	if gate.WasAsked {
		decision := gate.Decision
		rate = wholeNumber(decision.Settings.RateText)
		projected = wholeNumber(decision.Projected.Text())
		maxPercent = wholeNumber(decision.Settings.MaxPercentText)
		cacheMaxAge = wholeNumber(decision.Settings.CacheMaxAgeText)
		window = gateWindowOf(decision.Window)
		bills = billsOf(decision.Billing)
		verdict = decision.Verdict.String()
	}
	return object{
		{"model", answer.Model},
		{"effort", gate.Effort},
		{"est_minutes", wholeNumber(gate.EstimatedMinutes)},
		{"rate", rate},
		{"projected", projected},
		{"max", maxPercent},
		{"cache_age_s", usage.cacheAge},
		{"cache_max_age_s", cacheMaxAge},
		{"resets_at", fiveHourReset},
		{"model_window", window},
		{"bills_credits", bills},
		{"spend", usage.spend},
		{"verdict", verdict},
	}
}

// gateWindowOf is the per-model window the gate decided on, or null when none governed the lane.
// The aggregate week is reported through the usage figures and not here.
func gateWindowOf(window *admitting.GoverningWindow) any {
	if window == nil || window.IsAggregate || window.Label == "" {
		return nil
	}
	return object{
		{"label", window.Label},
		{"utilization", wholeNumber(window.Utilization.Text())},
		{"resets_at", instantOrNull(window.ResetsAtEpoch)},
		{"state", window.State.String()},
	}
}

// billsOf says whether an admitted lane bills usage credits: true, false, or null when that was not
// measured. Null is not false: "the lane is free" is a claim about a figure that was read.
func billsOf(billing admitting.Billing) any {
	switch billing {
	case admitting.BillingCredits:
		return true
	case admitting.BillingNothing:
		return false
	default:
		return nil
	}
}

// stringsOf is a list of sentences as a JSON array.
func stringsOf(sentences []string) array {
	list := make(array, len(sentences))
	for index, sentence := range sentences {
		list[index] = sentence
	}
	return list
}

// skippedOf lists every seat the pick looked at and did not end on, with the columns a caller would
// otherwise have to parse back out of the `--explain` block.
func skippedOf(outcome policy.Outcome) array {
	list := array{}
	for _, seat := range outcome.Members {
		if seat.Profile == outcome.Profile {
			continue
		}
		list = append(list, object{
			{"profile", seat.Profile},
			{"class", seat.Class},
			{"why", textOrNull(seat.Why)},
			{"five_hour", wholeNumber(seat.Facts.FiveHour.Utilization.Text())},
			{"weekly", wholeNumber(seat.Facts.Week.Utilization.Text())},
			{"holders", number(strconv.FormatInt(seat.Holders, 10))},
			{"score", scoreOf(seat)},
		})
	}
	return list
}
