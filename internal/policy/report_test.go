package policy

import (
	"testing"

	"github.com/ZviBaratz/seat-usher/internal/reference"
	"github.com/ZviBaratz/seat-usher/internal/tenants"
)

// resetIn2099Text is how the fixture zone prints the reset of a window that ends as 2099 begins.
const resetIn2099Text = "Thu 01 Jan 03:00 XXX"

// exhaustedPair is two seats behind their 5h walls: a1 until February 2099, b2 until January.
func exhaustedPair(t *testing.T) *scene {
	t.Helper()
	scene := newScene(t)
	scene.seat(t, "a1", spentFiveHour)
	scene.seat(t, "b2", `{"five_hour":{"utilization":98.0,"resets_at":"2099-01-01T00:00:00.000000+00:00"},"seven_day":{"utilization":40.0}}`)
	return scene
}

// The table's report rows for a pool behind 5h walls. The same facts are read two ways: one
// refuses and one proceeds.
func TestReportForAPoolBehindFiveHourWalls(t *testing.T) {
	scene := exhaustedPair(t)
	wantLines(t, "the headless report names the earliest reset, lists every member and offers a retry time",
		scene.pick(headless).Report, []string{
			"claude-pick: refused — the account pool exhausted (earliest reset " + resetIn2099Text + ", on b2)",
			"        a1  5h 99% · 7d 40% (resets " + spentFiveHourResetText + ")",
			"        b2  5h 98% · 7d 40% (resets " + resetIn2099Text + ")",
			"        --profile <p> to override, or retry after " + resetIn2099Text + ".",
		})
	wantLines(t, "the interactive report says it is proceeding, names only that member and points at the overrides",
		scene.pick(interactive).Report, []string{
			"claude-pick: the account pool has NO usable account — proceeding on the least-bad one:",
			"        b2  5h 98% · 7d 40% (resets " + resetIn2099Text + ")",
			"        Headless callers refuse here. Override: claude-as <profile> · CLAUDE_ACCOUNT_TENANT=<t> claude",
		})
}

// A report names no time when none is known, and no time that has passed.
func TestReportInventsNoResetTime(t *testing.T) {
	scene := newScene(t).seat(t, "a1", fiveHourAt("99.0")).seat(t, "b2", fiveHourAt("98.0"))
	wantLines(t, "with no reset known the report says so instead of naming a time", scene.pick(headless).Report, []string{
		"claude-pick: refused — the account pool exhausted (no reset time is known for any member)",
		"        a1  5h 99% · 7d unknown (reset time unknown)",
		"        b2  5h 98% · 7d unknown (reset time unknown)",
		"        --profile <p> to override.",
	})

	// A window that has already rolled leaves a figure that belongs to the window before it.
	scene = newScene(t).seat(t, "a1", `{"five_hour":{"utilization":99.0,"resets_at":"2000-01-01T00:00:00.000000+00:00"}}`)
	wantLines(t, "a rolled window is reported as a stale reading, not as a past reset", scene.pick(headless).Report, []string{
		"claude-pick: refused — the account pool exhausted on stale readings (its soonest blocking window has already rolled)",
		"        a1  5h 99% · 7d unknown (blocking window already rolled — this reading is stale)",
		"        --profile <p> to override.",
	})
}

// Behind the spend wall the report quotes the week's reset, in the member line and in the header
// alike, so that the refusal cannot contradict itself.
func TestReportQuotesTheWallThatHasToRoll(t *testing.T) {
	scene := newScene(t).seat(t, "e1", walledSeat("0.0", lateInstant, "100.0", earlyInstant))
	wantLines(t, "behind the spend wall the report quotes the weekly reset, not the 5h one", scene.pick(headless).Report, []string{
		"claude-pick: refused — the account pool exhausted (earliest reset " + earlyInstantText + ", on e1)",
		"        e1  5h 0% · 7d 100% (resets " + earlyInstantText + ")",
		"        --profile <p> to override, or retry after " + earlyInstantText + ".",
	})

	scene = newScene(t).seat(t, "e1", walledSeat("99.0", earlyInstant, "100.0", lateInstant))
	wantLines(t, "with both walls up the report quotes the later one", scene.pick(headless).Report, []string{
		"claude-pick: refused — the account pool exhausted (earliest reset " + lateInstantText + ", on e1)",
		"        e1  5h 99% · 7d 100% (resets " + lateInstantText + ")",
		"        --profile <p> to override, or retry after " + lateInstantText + ".",
	})

	scene = newScene(t).seat(t, "e1", walledSeat("0.0", lateInstant, "100.0", "garbage"))
	wantLines(t, "an unreadable weekly reset reaches the report as no time at all, and no 5h instant does", scene.pick(headless).Report, []string{
		"claude-pick: refused — the account pool exhausted (no reset time is known for any member)",
		"        e1  5h 0% · 7d 100% (reset time unknown)",
		"        --profile <p> to override.",
	})
}

// A pool that is spent for the week is refused even interactively, with its own report.
func TestReportForAPoolSpentForTheWeek(t *testing.T) {
	scene := newScene(t).seat(t, "e1", walledSeat("0.0", lateInstant, "100.0", earlyInstant))
	outcome := scene.pick(interactive)
	wantSummary(t, "a pool behind weekly walls is refused even interactively", outcome, "2::exhausted:")
	if want := "every member of the account pool is spent for the week — a seat in this state refuses every model"; outcome.Reason != want {
		t.Errorf("the refusal's reason is %q, want %q", outcome.Reason, want)
	}
	wantLines(t, "its report says why proceeding would not work, and names the doors", outcome.Report, []string{
		"claude-pick: refused — every account in the account pool is spent for the week (earliest reset " + earlyInstantText + ", on e1)",
		"        e1  5h 0% · 7d 100% (resets " + earlyInstantText + ")",
		"        A seat in this state refuses EVERY model (measured 2026-09-27), so a session would start and fail on its first prompt.",
		"        Doors: claude-as <profile> · CLAUDE_ACCOUNT_TENANT=<t> claude · CLAUDE_PICK_SPENT_OK=1 claude (start it anyway)",
	})
}

// The report names the pool by its tenant, and the caller by the name it was given.
func TestReportNamesThePoolAndTheCaller(t *testing.T) {
	scene := exhaustedPair(t)
	scene.table.Pools = map[string][]string{"t1": {"a1", "b2"}}
	environment := scene.environment()
	environment.Program = ""
	outcome := Pick(Request{Tenant: tenants.Resolution{Tenant: "t1"}, IsStrict: true}, environment)
	if want := "claude: refused — pool 't1' exhausted (earliest reset " + resetIn2099Text + ", on b2)"; len(outcome.Report) == 0 || outcome.Report[0] != want {
		t.Errorf("the report opens with %q, want %q", outcome.Report, want)
	}
	if want := "every member of pool 't1' is exhausted — a spent 5h window, or a spent week with no spend headroom"; outcome.Reason != want {
		t.Errorf("the refusal's reason is %q, want %q", outcome.Reason, want)
	}
}

// A walled seat with no 5h limit says so in its line of the report.
func TestReportSaysASeatHasNoFiveHourLimit(t *testing.T) {
	scene := newScene(t)
	scene.seat(t, "a1", reference.MaxSeat{Week: "100.0"}.Cache(scene.now))
	report := scene.pick(headless).Report
	if got := countContaining(report, "        a1  no 5h limit · 7d 100% "); got != 1 {
		t.Errorf("the report has %d lines saying a1 has no 5h limit, want 1:\n%q", got, report)
	}
}
