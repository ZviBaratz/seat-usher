package cli

import (
	"encoding/json"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ZviBaratz/seat-usher/internal/reference"
)

// Where the reference picker keeps what the additions are compared with.
const (
	// sideOwnerParserPath is the owner parser the reference resolver shares with another tool,
	// relative to the dotfiles root.
	sideOwnerParserPath = "zsh/functions/github.sh"
	// sideFieldSeparator parts the fields of one printed answer.
	sideFieldSeparator = "\x1f"
	// sideUnregistered is what the reference side prints for a name clauth keeps no directory for.
	sideUnregistered = "unregistered"
	sideRegistered   = "registered"
)

// referenceVerdictSnippet asks the reference picker's functions what a verdict answers: the class
// its resume path reads, the directory test that path makes first, and the wall a pick names for
// an exhausted seat.
func referenceVerdictSnippet(profile, model string) string {
	quotedProfile, quotedModel := reference.Quote(profile), reference.Quote(model)
	return strings.Join([]string{
		`print -r -- "$(_claude_pick_class ` + quotedProfile + ` ` + quotedModel + `)"`,
		`if [[ -d "$HOME/.clauth/profiles/"` + quotedProfile + ` ]]; then print -r -- ` + sideRegistered + `; else print -r -- ` + sideUnregistered + `; fi`,
		`_claude_profile_metrics ` + quotedProfile + ` >/dev/null 2>&1`,
		`_claude_pick_model_window ` + quotedModel,
		`print -r -- "$(_claude_pick_wall_kind)"`,
	}, "\n")
}

// TestVerdictsAgreeWithTheReferencePickersClass asks the reference picker's own one-seat verdict
// and `--verdict` about the same seats, each on one fixture and in one second.
func TestVerdictsAgreeWithTheReferencePickersClass(t *testing.T) {
	dotfiles := reference.Dotfiles(t)
	for index := range verdictRows(sceneMoment) {
		what := verdictRows(sceneMoment)[index].what
		t.Run(what, func(t *testing.T) {
			for attempt := 0; attempt < sideClockAttempts; attempt++ {
				now := time.Now().Unix()
				row := verdictRows(now)[index]
				scene := newScene(t)
				scene.moment = now
				row.build(t, scene)
				printed := scene.home.RunFunctions(t, dotfiles, referenceVerdictSnippet("a1", row.model))
				if printed.NotBefore != printed.NotAfter {
					continue
				}
				scene.moment = printed.NotBefore
				lines := printed.Lines()
				if len(lines) != 3 {
					t.Fatalf("the reference picker printed %d lines, want its class, its directory test and its wall: %q", len(lines), printed.Stdout)
				}
				arguments := []string{"--verdict", "a1"}
				if row.model != "" {
					arguments = append(arguments, "--model", row.model)
				}
				object := decoded(t, scene.run(arguments...))
				if object["verdict"] != lines[0] {
					t.Errorf("verdict: seat-usher %q, the reference picker %q", object["verdict"], lines[0])
				}
				if wantRegistered := lines[1] == sideRegistered; object["registered"] != wantRegistered {
					t.Errorf("registered: seat-usher %v, the reference picker's directory test %q", object["registered"], lines[1])
				}
				// The picker names a wall for an exhausted seat alone.
				if object["class"] == "exhausted" && object["wall"] != lines[2] {
					t.Errorf("wall: seat-usher %v, the reference picker %q", object["wall"], lines[2])
				}
				return
			}
			t.Fatalf("no run of the reference picker fitted inside one second in %d tries", sideClockAttempts)
		})
	}
}

// referenceResolution asks the reference resolver which tenant a directory of a fixture belongs
// to under a pool table, and returns its answer as the document's `resolution`.
func referenceResolution(t *testing.T, dotfiles string, home *reference.Home, tableZsh, directory string) string {
	t.Helper()
	snippet := strings.Join([]string{
		"source " + reference.Quote(filepath.Join(dotfiles, sideOwnerParserPath)),
		tableZsh,
		"_claude_tenant_for " + reference.Quote(directory),
		`print -r -- "${_CLAUDE_TENANT}` + sideFieldSeparator + `${_CLAUDE_TENANT_STATE}` + sideFieldSeparator + `${_CLAUDE_TENANT_WHY}"`,
	}, "\n")
	fields := strings.SplitN(home.RunFunctions(t, dotfiles, snippet).Stdout, sideFieldSeparator, 3)
	if len(fields) != 3 {
		t.Fatalf("the reference resolver printed something that is not an answer: %q", fields)
	}
	resolution, err := json.Marshal(map[string]string{"tenant": fields[0], "state": fields[1], "why": fields[2]})
	if err != nil {
		t.Fatalf("encoding the resolution: %v", err)
	}
	return string(resolution)
}

// directoryOfCase is the directory a case is routed for: the one after `--dir`, or the fixture
// HOME, where both commands are started.
func directoryOfCase(run sideCase, home *reference.Home) string {
	arguments := filledArguments(run.arguments, home)
	for index, argument := range arguments {
		if argument == "--dir" && index+1 < len(arguments) {
			return arguments[index+1]
		}
	}
	return home.Dir
}

// TestACallersResolutionGivesTheReferencePickersAnswer runs every routed pick the way a wrapper in
// the picker's own shell would: the reference resolver names the tenant, the pool table carries
// that answer, and seat-usher picks on it without asking git. The answer must be the reference
// picker's, byte for byte.
func TestACallersResolutionGivesTheReferencePickersAnswer(t *testing.T) {
	dotfiles := reference.Dotfiles(t)
	comparedCases := 0
	for _, run := range pickCases() {
		if run.tableDocument == "" {
			continue
		}
		comparedCases++
		t.Run(run.what, func(t *testing.T) {
			resolved := run
			resolved.resolve = func(home *reference.Home) string {
				return referenceResolution(t, dotfiles, home, run.tableZsh, directoryOfCase(run, home))
			}
			compareCommands(t, dotfiles, resolved)
		})
	}
	if comparedCases == 0 {
		t.Fatalf("no case has a pool table: the comparison would assert nothing")
	}
}

// referenceFiveHourLimitSnippet makes the reference picker's pick, as a preview, and prints what a
// caller of its function reads afterwards: the return code, the seat, and the flag the picker
// publishes for a plan with no 5h limit.
func referenceFiveHourLimitSnippet(isStrict bool) string {
	strict := "0"
	if isStrict {
		strict = "1"
	}
	return strings.Join([]string{
		"typeset -g _claude_pick_dry_run=1",
		"_claude_pick_for_dir '' '' " + strict + " >/dev/null 2>&1",
		`print -r -- "$?` + sideFieldSeparator + `$REPLY` + sideFieldSeparator + `$_claude_pick_no_5h_limit"`,
	}, "\n")
}

// TestTheFiveHourLimitKeyIsTheFlagTheReferencePickerPublishes compares the one key this program's
// answer adds on request with the variable the picker's function sets for its callers. The
// picker's own JSON does not carry it, so no comparison of the two commands can.
func TestTheFiveHourLimitKeyIsTheFlagTheReferencePickerPublishes(t *testing.T) {
	dotfiles := reference.Dotfiles(t)
	comparedRows := 0
	for _, row := range fiveHourLimitRows() {
		if row.isPinned {
			// A pin is the command's, and the picker's function publishes nothing for one.
			continue
		}
		comparedRows++
		t.Run(row.what, func(t *testing.T) {
			for attempt := 0; attempt < sideClockAttempts; attempt++ {
				scene := newScene(t)
				scene.moment = time.Now().Unix()
				row.build(t, scene)
				printed := scene.home.RunFunctions(t, dotfiles, referenceFiveHourLimitSnippet(row.isStrict))
				if printed.NotBefore != printed.NotAfter {
					continue
				}
				scene.moment = printed.NotBefore
				fields := strings.Split(printed.Stdout, sideFieldSeparator)
				if len(fields) != 3 {
					t.Fatalf("the reference picker printed %q, want its return code, its seat and its flag", printed.Stdout)
				}
				answer := scene.run(append([]string{"--dry-run", "--json", "--json-5h-limit"}, row.arguments()...)...)
				object := decoded(t, answer)
				seat, _ := object["profile"].(string)
				if strconv.Itoa(answer.exitCode) != fields[0] || seat != fields[1] {
					t.Errorf("the pick: seat-usher exit %d and seat %q, the reference picker %s and %q", answer.exitCode, seat, fields[0], fields[1])
				}
				if hasNoLimit := object["usage"].(map[string]any)[fiveHourLimitKey]; hasNoLimit != (fields[2] == "1") {
					t.Errorf("usage.%s: seat-usher %v, the reference picker's flag %q", fiveHourLimitKey, hasNoLimit, fields[2])
				}
				return
			}
			t.Fatalf("no run of the reference picker fitted inside one second in %d tries", sideClockAttempts)
		})
	}
	if comparedRows == 0 {
		t.Fatalf("no row is compared: the comparison would assert nothing")
	}
}
