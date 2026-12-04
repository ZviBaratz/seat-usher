package cli

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ZviBaratz/seat-usher/internal/reference"
)

// decoded reads a run's JSON answer.
func decoded(t *testing.T, answer ownAnswer) map[string]any {
	t.Helper()
	var object map[string]any
	if err := json.Unmarshal([]byte(answer.stdout), &object); err != nil {
		t.Fatalf("the answer is not JSON: %v\n%s", err, answer.stdout)
	}
	return object
}

// warningsOf reads a JSON answer's warnings.
func warningsOf(object map[string]any) []string {
	var warnings []string
	for _, warning := range object["warnings"].([]any) {
		warnings = append(warnings, warning.(string))
	}
	return warnings
}

func TestAPickBuildsTheAccountDirectoryWithTheCallersBuilder(t *testing.T) {
	noDirectory := "could not build an account dir for 'a1' — config_dir is null on a successful pick"
	rows := []struct {
		what          string
		builder       string
		arguments     []string
		wantDirectory any
		wantWarning   string
	}{
		{"a builder that builds", sideBuilderThatBuilds, []string{"--json"}, "/fixture/account-dirs/a1", ""},
		{"a builder that fails after printing", sideBuilderThatFails, []string{"--json"}, nil, noDirectory},
		{"a builder that prints nothing", sideBuilderThatIsMute, []string{"--json"}, nil, noDirectory},
		{"no builder", "", []string{"--json"}, nil, noDirectory},
		{"a preview", sideBuilderThatBuilds, []string{"--json", "--dry-run"}, nil, ""},
	}
	for _, row := range rows {
		scene := newScene(t)
		scene.addSeat(t, "a1", "5.0")
		arguments := row.arguments
		if row.builder != "" {
			arguments = append(arguments, "--account-dir-builder", scene.addBuilder(t, row.builder))
		}
		answer := scene.run(arguments...)
		object := decoded(t, answer)
		if answer.exitCode != 0 || object["profile"] != "a1" {
			t.Errorf("%s: got exit %d and seat %v; a directory that cannot be built is not a refusal", row.what, answer.exitCode, object["profile"])
		}
		if object["config_dir"] != row.wantDirectory {
			t.Errorf("%s: config_dir is %v, want %v", row.what, object["config_dir"], row.wantDirectory)
		}
		warnings := strings.Join(warningsOf(object), "\n")
		if row.wantWarning == "" && strings.Contains(warnings, "could not build") {
			t.Errorf("%s: warned about a directory: %s", row.what, warnings)
		}
		if row.wantWarning != "" && !strings.Contains(warnings, row.wantWarning) {
			t.Errorf("%s: warnings are %q, want one that says %q", row.what, warnings, row.wantWarning)
		}
	}
}

func TestABuilderThatDoesNotExistIsNoDirectory(t *testing.T) {
	scene := newScene(t)
	scene.addSeat(t, "a1", "5.0")
	object := decoded(t, scene.run("--json", "--account-dir-builder", filepath.Join(scene.home.Dir, "no-such-builder")))
	if object["config_dir"] != nil || object["profile"] != "a1" {
		t.Errorf("got seat %v and config_dir %v; want the seat, and no directory", object["profile"], object["config_dir"])
	}
}

func TestARefusedSeatGetsNoAccountDirectory(t *testing.T) {
	scene := newScene(t)
	scene.addSeat(t, "a1", "99.0")
	marker := filepath.Join(scene.home.Dir, "builder-was-run")
	builder := scene.addBuilder(t, "#!/bin/sh\n: > '"+marker+"'\nprintf '%s' /built\n")
	answer := scene.run("--profile", "a1", "--json", "--gate", "--model", sideModel, "--effort", sideEffort, "--account-dir-builder", builder)
	object := decoded(t, answer)
	if answer.exitCode != 2 || object["config_dir"] != nil {
		t.Fatalf("got exit %d and config_dir %v; want the gate's refusal and no directory", answer.exitCode, object["config_dir"])
	}
	if lines := linesOf(t, marker); lines != nil {
		t.Errorf("the builder was run for a seat the gate refused")
	}
}

func TestAPinnedPickTakesNoTurnInTheLedger(t *testing.T) {
	scene := newScene(t)
	scene.addSeat(t, "a1", "5.0")
	if answer := scene.run("--profile", "a1", "--json"); answer.exitCode != 0 {
		t.Fatalf("a pinned pick ended with exit %d: %s", answer.exitCode, answer.stderr)
	}
	if ledger, hasLedger := ledgerIn(t, scene.home); hasLedger {
		t.Errorf("a pinned pick wrote the ledger: %q; a pin ranks nothing, so it takes no turn", ledger)
	}
}

func TestAPickTheGateRefusesHasTakenItsTurnInTheLedger(t *testing.T) {
	scene := newScene(t)
	scene.addSeat(t, "a1", "5.0")
	answer := scene.run("--json", "--gate", "--model", sideModel, "--effort", sideEffort, "--est-minutes", "600")
	if answer.exitCode != 2 {
		t.Fatalf("got exit %d; want the gate's refusal of a lane of ten hours", answer.exitCode)
	}
	ledger, hasLedger := ledgerIn(t, scene.home)
	if !hasLedger || !strings.Contains(ledger, "a1") {
		t.Errorf("the ledger is %q (written: %v); the pick was made before the gate was asked, and it took its turn", ledger, hasLedger)
	}
}

func TestTheLanesLengthReachesTheGate(t *testing.T) {
	projections := map[string]any{}
	for _, minutes := range []string{"30", "60", "240"} {
		scene := newScene(t)
		scene.addSeat(t, "a1", "5.0")
		object := decoded(t, scene.run("--profile", "a1", "--dry-run", "--json", "--gate",
			"--model", sideModel, "--effort", sideEffort, "--est-minutes", minutes))
		gate := object["gate"].(map[string]any)
		if gate["est_minutes"] != json.Number(minutes) && gate["est_minutes"] != mustFloat(t, minutes) {
			t.Errorf("--est-minutes %s: the gate reports %v", minutes, gate["est_minutes"])
		}
		projections[minutes] = gate["projected"]
	}
	if projections["30"] == projections["60"] || projections["60"] == projections["240"] {
		t.Errorf("the projected use does not move with the lane's length: %v", projections)
	}
}

// mustFloat reads a whole number as the float a decoded JSON number is.
func mustFloat(t *testing.T, text string) float64 {
	t.Helper()
	var value float64
	if err := json.Unmarshal([]byte(text), &value); err != nil {
		t.Fatalf("%q is not a number: %v", text, err)
	}
	return value
}

func TestThePoolTableIsReadFromAFileOrFromStandardInput(t *testing.T) {
	table := `{"pools":{"t1":"b2"},"default":"t1"}`
	for _, source := range []string{"a file", "standard input"} {
		scene := newScene(t)
		scene.addSeat(t, "a1", "5.0")
		scene.addSeat(t, "b2", "50.0")
		path := standardInput
		if source == "a file" {
			scene.home.WriteFile(t, "table.json", table)
			path = filepath.Join(scene.home.Dir, "table.json")
		} else {
			scene.stdin = table
		}
		object := decoded(t, scene.run("--dry-run", "--json", "--pool-table", path))
		if object["profile"] != "b2" || object["tenant"] != "t1" || object["tenant_state"] != "default" {
			t.Errorf("from %s: got seat %v of tenant %v (%v); want b2 of t1 (default)", source, object["profile"], object["tenant"], object["tenant_state"])
		}
	}
}

func TestAPoolTableThatCannotBeReadIsAnUnusableTable(t *testing.T) {
	rows := []struct{ what, path, stdin, wantReason string }{
		{"a file that does not exist", "/no/such/table.json", "", "the pool table could not be read: "},
		{"text that is not JSON", standardInput, "CLAUDE_TENANT_POOL=( t1 a1 )", "the pool table is not the JSON document seat-usher reads: "},
		{"nothing on standard input", standardInput, "", "the pool table is not the JSON document seat-usher reads: "},
	}
	for _, row := range rows {
		scene := newScene(t)
		scene.addSeat(t, "a1", "5.0")
		scene.stdin = row.stdin
		answer := scene.run("--json", "--pool-table", row.path)
		object := decoded(t, answer)
		reason, _ := object["reason"].(string)
		if answer.exitCode != 4 || object["state"] != "bad-table" || object["profile"] != nil || !strings.HasPrefix(reason, row.wantReason) {
			t.Errorf("%s: got exit %d, state %v, seat %v, reason %q; want exit 4, bad-table, no seat, and a reason that starts %q",
				row.what, answer.exitCode, object["state"], object["profile"], reason, row.wantReason)
		}
		plain := scene.run("--pool-table", row.path)
		if plain.exitCode != 4 || plain.stdout != "" || !strings.HasPrefix(plain.stderr, "seat-usher: refused (bad-table) — "+row.wantReason) {
			t.Errorf("%s, by name: got exit %d, output %q and %q", row.what, plain.exitCode, plain.stdout, plain.stderr)
		}
	}
}

func TestHelpPrintsTheContractAndThenTheAdditions(t *testing.T) {
	answer := newScene(t).run("--program", "caller", "--help")
	if want := ContractUsage("caller") + AdditionsUsage(); answer.exitCode != 0 || answer.stdout != want || answer.stderr != "" {
		t.Errorf("got exit %d, standard error %q and:\n%s\nwant:\n%s", answer.exitCode, answer.stderr, answer.stdout, want)
	}
}

func TestAUsageFaultPrintsTheFaultAndTheUsageOnStandardError(t *testing.T) {
	answer := newScene(t).run("--nope")
	if want := "seat-usher: unknown option: --nope\n" + ContractUsage("seat-usher") + AdditionsUsage(); answer.exitCode != ExitUsage || answer.stdout != "" || answer.stderr != want {
		t.Errorf("got exit %d, standard output %q and:\n%s\nwant:\n%s", answer.exitCode, answer.stdout, answer.stderr, want)
	}
}

// The picker's pin tests that a credential is there, or is a link, and never opens it. A link whose
// target is gone is therefore still a seat to pin.
func TestAPinnedSeatWhoseCredentialIsALinkToNothingIsStillPinned(t *testing.T) {
	scene := newScene(t)
	scene.addSeat(t, "a1", "5.0")
	scene.home.ReplaceCredentialWithDanglingLink(t, "a1")
	answer := scene.run("--profile", "a1", "--dry-run", "--json")
	if answer.exitCode != 0 || decoded(t, answer)["profile"] != "a1" {
		t.Errorf("exit %d, standard error %q and:\n%s", answer.exitCode, answer.stderr, answer.stdout)
	}
}

// The picker keeps the word `unknown` for a plan tier it does not have, and prints that as null.
func TestAPlanTierWrittenAsTheWordForNoneIsNoTier(t *testing.T) {
	tiers := map[string]any{`"unknown"`: nil, `"Team"`: "Team", `{"Max":20}`: "Max", `{"unknown":1}`: nil}
	for tierText, want := range tiers {
		scene := newScene(t)
		cache := reference.TeamSeat{PlanTier: tierText, FetchedSecondsAgo: sceneCacheAgeSeconds}.Cache(scene.moment)
		scene.home.AddProfile(t, "a1", cache)
		scene.home.SetCacheAge(t, "a1", scene.moment, sceneCacheAgeSeconds)
		object := decoded(t, scene.run("--profile", "a1", "--dry-run", "--json"))
		if got, isPrinted := object["tier"]; !isPrinted || got != want {
			t.Errorf("a plan tier of %s: the answer's tier is %v (printed: %t), want %v", tierText, got, isPrinted, want)
		}
	}
}

// TestALaneWhoseProjectionWrapsIsAdmittedAsThePickerAdmitsIt pins a behaviour that is kept
// although it looks wrong (docs/parity.md): a lane's length of 18 digits is read whole, its
// product with the rate does not fit in 64 bits, and the wrapped projection is below every cap.
func TestALaneWhoseProjectionWrapsIsAdmittedAsThePickerAdmitsIt(t *testing.T) {
	const lengthWhoseProjectionWraps = "100000000000000000"
	scene := newScene(t)
	scene.addSeat(t, "a1", "5.0")
	answer := scene.run("--profile", "a1", "--dry-run", "--json", "--gate",
		"--model", sideModel, "--effort", sideEffort, "--est-minutes", lengthWhoseProjectionWraps)
	gate := decoded(t, answer)["gate"].(map[string]any)
	projected, isNumber := gate["projected"].(float64)
	if answer.exitCode != 0 || gate["verdict"] != "allow" || !isNumber || projected >= 0 {
		t.Errorf("exit %d, verdict %v, projected %v; want the lane admitted on a projection below zero",
			answer.exitCode, gate["verdict"], gate["projected"])
	}
}
