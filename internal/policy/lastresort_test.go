package policy

import (
	"fmt"
	"strings"
	"testing"

	"github.com/ZviBaratz/seat-usher/internal/tenants"
)

// statusFile is clauth's status file, relative to the fixture HOME.
const statusFile = ".clauth/status.json"

// lastResortScene is one registered seat, a status file naming the active profile, and a pool that
// names nothing that exists, so that every pick in it reaches the last resort.
func lastResortScene(t *testing.T, activeProfile string) *scene {
	t.Helper()
	scene := newScene(t).seat(t, "a1", fiveHourAt("10.0"))
	scene.home.WriteFile(t, statusFile, fmt.Sprintf(`{"active_profile":%q}`+"\n", activeProfile))
	scene.table = tenants.Table{Pools: map[string][]string{"t1": {"zz"}}}
	return scene
}

// The table's "last resort" rows: what it takes. It falls back to a seat, never to the shared
// credential file.
func TestLastResortTakesClauthsActiveSeat(t *testing.T) {
	scene := lastResortScene(t, "a1")
	taken := scene.pickFor("t1", "", interactive)
	wantSummary(t, "the last resort takes clauth's active account", taken, "0:a1:fallback:fallback")
	if want := "no pool member was usable — fell back to the active account 'a1'"; taken.Reason != want {
		t.Errorf("the reason is %q, want %q", taken.Reason, want)
	}
	wantLines(t, "a last resort that was taken says where it fell back to and puts no seat in the refusal list",
		taken.Skipped, []string{"fell back to the active account 'a1'"})
	if len(taken.Warnings) != 0 {
		t.Errorf("a last resort that was taken raised %q, want no warning", taken.Warnings)
	}
	if got := taken.Picked.Load.Text(); got != "1001" {
		t.Errorf("the last resort's load is %s, want 1001, which sorts after every measured seat", got)
	}
	if taken.Picked.Row != nil {
		t.Errorf("the last resort published a ranking row for a seat no pass looked at")
	}

	scene.table.Pools["t1"] = []string{"a1"}
	wantSummary(t, "a pool that lists the active seat ranks it like any other member",
		scene.pickFor("t1", "", interactive), "0:a1:picked:eligible")
}

// What the last resort declines, and that it says so and names the seat. A silent decline reads as
// "clauth's active account did not exist".
func TestLastResortDeclinesASeatThatCannotServe(t *testing.T) {
	scene := lastResortScene(t, "a1")
	scene.home.WriteProfileList(t, "auth_broken = [\n    \"a1\",\n]\nprofiles = [\n    \"a1\",\n]\n")
	declined := scene.pickFor("t1", "", interactive)
	wantSummary(t, "a quarantined active account is declined", declined, "2::unusable:")
	wantLines(t, "saying so exactly once, naming the seat, the reason and what happened instead", declined.Warnings, []string{
		"the last resort declined clauth's active account 'a1': auth broken — clauth login a1 — this session gets no account of its own rather than one that cannot serve it",
	})
	wantLines(t, "the decline reaches the refusal list, not only the warnings", declined.Skipped,
		[]string{"a1 (auth broken — clauth login a1)"})
	if want := "no usable account: a1 (auth broken — clauth login a1)"; declined.Reason != want {
		t.Errorf("the refusal's reason is %q, want %q, naming the seat", declined.Reason, want)
	}

	scene = lastResortScene(t, "a1")
	scene.home.WriteProfileConfig(t, "a1", "disabled = true\n")
	disabled := scene.pickFor("t1", "", interactive)
	wantSummary(t, "a disabled active account is declined", disabled, "2::unusable:")
	if got := countContaining(disabled.Warnings, "declined clauth's active account 'a1': disabled — this session"); got != 1 {
		t.Errorf("the decline of a disabled seat is in %d of the warnings %q, want 1", got, disabled.Warnings)
	}
}

// An active profile that is no seat is no last resort, and nothing is said about a decline, because
// nothing was read.
func TestLastResortNeedsARegisteredSeat(t *testing.T) {
	rows := []struct {
		name   string
		status string
	}{
		{"an active profile with no credential", `{"active_profile":"nosuch"}`},
		{"a status file that names no profile", `{"active_profile":""}`},
		{"an active profile that is not a string", `{"active_profile":7}`},
		{"a status file that is not JSON", `not json`},
	}
	for _, row := range rows {
		scene := lastResortScene(t, "a1")
		scene.home.WriteFile(t, statusFile, row.status+"\n")
		outcome := scene.pickFor("t1", "", interactive)
		wantSummary(t, row.name+" is no last resort", outcome, "2::unusable:")
		if outcome.Reason != "no usable account" || len(outcome.Warnings) != 0 {
			t.Errorf("%s: reason %q and warnings %q, want a bare refusal and no decline", row.name, outcome.Reason, outcome.Warnings)
		}
	}

	scene := newScene(t).seat(t, "a1", fiveHourAt("10.0"))
	scene.table = tenants.Table{Pools: map[string][]string{"t1": {"zz"}}}
	noStatus := scene.pickFor("t1", "", interactive)
	wantSummary(t, "no status file at all is no last resort", noStatus, "2::unusable:")
	if strings.Contains(strings.Join(noStatus.Warnings, "\n"), "last resort declined") {
		t.Errorf("a missing status file was reported as a decline: %q", noStatus.Warnings)
	}
}

// The refusal names every seat that was passed over, in the order they were looked at.
func TestUnusablePoolNamesWhatItSkipped(t *testing.T) {
	scene := newScene(t).seat(t, "a1", fiveHourAt("10.0")).seat(t, "b2", fiveHourAt("10.0"))
	scene.home.Quarantine(t, "a1")
	scene.home.WriteProfileConfig(t, "b2", "disabled = true\n")
	outcome := scene.pick(interactive)
	wantSummary(t, "a pool whose every seat is excluded is refused as unusable", outcome, "2::unusable:")
	if want := "no usable account: a1 (auth broken — clauth login a1), b2 (disabled)"; outcome.Reason != want {
		t.Errorf("the refusal's reason is %q, want %q", outcome.Reason, want)
	}
}
