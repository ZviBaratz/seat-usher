package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"strings"
	"testing"

	"github.com/ZviBaratz/seat-usher/internal/cli"
	"github.com/ZviBaratz/seat-usher/internal/reference"
)

// builtProgram is the name the test builds the program under.
const builtProgram = "seat-usher"

// journalBelowHome is where a run keeps its journal by default, under its HOME.
const journalBelowHome = ".local/state/seat-usher/journal.jsonl"

// versionLinePattern is what `--version` prints: this program's name, then one word for the build.
// A build from a checkout is stamped with a pseudo-version or with the toolchain's own word for
// no version, so the test asks only that there is one word.
var versionLinePattern = regexp.MustCompile(`^seat-usher \S+\n$`)

// buildProgram compiles the command into a temporary directory and returns its path.
func buildProgram(t *testing.T) string {
	t.Helper()
	program := filepath.Join(t.TempDir(), builtProgram)
	if printed, err := exec.Command("go", "build", "-o", program, ".").CombinedOutput(); err != nil {
		t.Fatalf("building the program: %v\n%s", err, printed)
	}
	return program
}

// runProgram runs the built program in a fixture HOME and returns its streams and exit code.
func runProgram(t *testing.T, program string, home *reference.Home, arguments ...string) (stdout, stderr string, exitCode int) {
	t.Helper()
	command := exec.Command(program, arguments...)
	command.Dir = home.Dir
	command.Env = []string{
		"HOME=" + home.Dir,
		"TZ=UTC",
		"CLAUDE_ACCOUNT_DIRS_ROOT=" + home.AccountRoot(),
		"CLAUDE_PICK_PROC_ROOT=" + home.MachineWithNoReadings(),
	}
	var out, fault bytes.Buffer
	command.Stdout, command.Stderr = &out, &fault
	err := command.Run()
	var exitError *exec.ExitError
	switch {
	case errors.As(err, &exitError):
		exitCode = exitError.ExitCode()
	case err != nil:
		t.Fatalf("starting the program: %v", err)
	}
	return out.String(), fault.String(), exitCode
}

// TestTheBuiltProgramAnswersOnItsOwnStreamsAndExitCode runs the compiled program, so that what
// joins the command to a real process (its arguments, environment, streams, clock, working
// directory and exit code) is run at least once.
func TestTheBuiltProgramAnswersOnItsOwnStreamsAndExitCode(t *testing.T) {
	program := buildProgram(t)
	home := reference.NewHome(t)

	stdout, stderr, exitCode := runProgram(t, program, home, "--help")
	if want := cli.ContractUsage(builtProgram) + cli.AdditionsUsage(); exitCode != 0 || stdout != want || stderr != "" {
		t.Errorf("--help: exit %d, standard error %q and:\n%s", exitCode, stderr, stdout)
	}
	stdout, stderr, exitCode = runProgram(t, program, home, "--version")
	if exitCode != 0 || !versionLinePattern.MatchString(stdout) || stderr != "" {
		t.Errorf("--version: exit %d, standard error %q and %q; want this program's name and its build", exitCode, stderr, stdout)
	}
	stdout, stderr, exitCode = runProgram(t, program, home, "--nope")
	if exitCode != cli.ExitUsage || stdout != "" || !strings.HasPrefix(stderr, builtProgram+": unknown option: --nope\nUsage: "+builtProgram+" ") {
		t.Errorf("--nope: exit %d, standard output %q and:\n%s", exitCode, stdout, stderr)
	}
	stdout, stderr, exitCode = runProgram(t, program, home, "--dry-run", "--strict")
	if exitCode == 0 || stdout != "" || !strings.HasPrefix(stderr, builtProgram+": ") {
		t.Errorf("a pick with no seat: exit %d, standard output %q and:\n%s", exitCode, stdout, stderr)
	}

	home.AddProfile(t, "a1", reference.NoUsageCache)
	stdout, stderr, exitCode = runProgram(t, program, home, "--dry-run", "--json", "--explain")
	var answer map[string]any
	if err := json.Unmarshal([]byte(stdout), &answer); err != nil {
		t.Fatalf("the answer is not JSON: %v\n%s", err, stdout)
	}
	if exitCode != 0 || answer["profile"] != "a1" || !strings.Contains(stderr, builtProgram+": dir ~\n") {
		t.Errorf("a preview: exit %d, seat %v and:\n%s", exitCode, answer["profile"], stderr)
	}

	journal, err := os.ReadFile(filepath.Join(home.Dir, journalBelowHome))
	if err != nil {
		t.Fatalf("reading the journal: %v", err)
	}
	lines := strings.Split(strings.TrimSuffix(string(journal), "\n"), "\n")
	var entry map[string]any
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &entry); err != nil {
		t.Fatalf("the journal's last line is not JSON: %v", err)
	}
	if elapsed, isNumber := entry["elapsed_ms"].(float64); !isNumber || elapsed < 0 || entry["program"] != builtProgram {
		t.Errorf("the journal's last line: program %v, elapsed_ms %v", entry["program"], entry["elapsed_ms"])
	}
}

func TestTheStartDirectoryIsTheShellsRecordWhenItCanNoLongerBeRead(t *testing.T) {
	const recordedDirectory, readDirectory = "/srv/removed", "/srv/work"
	lookup := func(name string) (string, bool) {
		if name == workingDirectoryVariable {
			return recordedDirectory, true
		}
		return "", false
	}
	readable := func() (string, error) { return readDirectory, nil }
	removed := func() (string, error) { return "", os.ErrNotExist }
	noRecord := func(string) (string, bool) { return "", false }

	if got := startDirectory(readable, lookup); got != readDirectory {
		t.Errorf("a directory that can be read: got %q, want %q", got, readDirectory)
	}
	if got := startDirectory(removed, lookup); got != recordedDirectory {
		t.Errorf("a directory that was removed: got %q, want the shell's record %q", got, recordedDirectory)
	}
	if got := startDirectory(removed, noRecord); got != "" {
		t.Errorf("a directory that was removed, with no record of it: got %q, want none", got)
	}
}

func TestTheBuildsVersionIsWhatTheToolchainRecorded(t *testing.T) {
	const releaseTag = "v0.1.0"
	recorded := func(version string) func() (*debug.BuildInfo, bool) {
		return func() (*debug.BuildInfo, bool) {
			return &debug.BuildInfo{Main: debug.Module{Version: version}}, true
		}
	}
	notRecorded := func() (*debug.BuildInfo, bool) { return nil, false }

	if got := buildVersion(recorded(releaseTag)); got != releaseTag {
		t.Errorf("a build installed at a release: got %q, want its tag %q", got, releaseTag)
	}
	if got := buildVersion(recorded("")); got != "" {
		t.Errorf("a build whose module has no version: got %q, want none", got)
	}
	if got := buildVersion(notRecorded); got != "" {
		t.Errorf("a build with no build information: got %q, want none", got)
	}
}
