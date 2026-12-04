package reference

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

// Paths the picker's command is run with.
const (
	// pickerCommand is the picker's command, relative to the dotfiles root.
	pickerCommand = "scripts/claude-pick"
	// systemProgramPath is where the command finds everything it runs besides jq. It leaves out
	// every directory a login adds, so that no program of the real machine's own (clauth, herdr)
	// can be reached from a reference run.
	systemProgramPath = "/usr/bin:/bin"
	// unmeasuredMachinePath is a directory under the fixture HOME that holds no machine readings, so
	// that the real machine's load never decides a reference run.
	unmeasuredMachinePath = "machine-with-no-readings"
	// tenantsFilePath is where a run's pool table is written, relative to the fixture HOME.
	tenantsFilePath = "tenants.zsh"
)

// Names of the variables every command run sets.
const (
	homeVariable        = "HOME"
	pathVariable        = "PATH"
	zoneVariable        = "TZ"
	accountRootVariable = "CLAUDE_ACCOUNT_DIRS_ROOT"
	tenantsFileVariable = "CLAUDE_TENANTS_FILE"
	procRootVariable    = "CLAUDE_PICK_PROC_ROOT"
)

// Command describes one run of the picker's command.
type Command struct {
	// Arguments are the command's own, such as `--profile a1 --dry-run --json`.
	Arguments []string
	// Variables are environment variables set for the run besides the fixture's own: the tuning
	// values a row is about.
	Variables map[string]string
	// Rates is the pool table's rate table, keyed "<model>:<effort>". The picker takes rates from
	// the pool table alone, so a run that has any gets a pool table that holds nothing else.
	Rates map[string]string
	// TenantsFile is a whole pool table, as zsh. It may not be combined with Rates.
	TenantsFile string
}

// CommandAnswer is what one run of the picker's command printed and how it ended.
type CommandAnswer struct {
	// Stdout and Stderr are the two streams, each without its final newline.
	Stdout, Stderr string
	// ExitCode is the command's exit status.
	ExitCode int
	// NotBefore and NotAfter are epoch seconds read just before the run started and just after it
	// ended. The picker read its own clock somewhere between them.
	NotBefore, NotAfter int64
}

// RunCommand runs the picker's command, as a program, with HOME set to the fixture.
//
// The environment starts empty, as the picker's own test table starts its command-level rows: the
// fixture HOME, a PATH of system directories, the fixture zone, the fixture's account directories,
// no pool table unless the run brings one, and a machine with no readings.
func (h *Home) RunCommand(t *testing.T, dotfiles string, run Command) CommandAnswer {
	t.Helper()
	if run.TenantsFile != "" && len(run.Rates) > 0 {
		t.Fatalf("a reference run was given a pool table and a rate table; the rates belong in the pool table")
	}
	jqPath, err := exec.LookPath("jq")
	if err != nil {
		t.Fatalf("finding jq, which the picker reads every figure with: %v", err)
	}
	tenantsFile := absentTenantsFile
	tenantsFileContent := run.TenantsFile
	if len(run.Rates) > 0 {
		tenantsFileContent = rateTableSource(run.Rates)
	}
	if tenantsFileContent != "" {
		h.WriteFile(t, tenantsFilePath, tenantsFileContent)
		tenantsFile = filepath.Join(h.Dir, tenantsFilePath)
	}
	environment := []string{
		homeVariable + "=" + h.Dir,
		pathVariable + "=" + filepath.Dir(jqPath) + ":" + systemProgramPath,
		zoneVariable + "=" + FixtureTimeZone,
		accountRootVariable + "=" + h.AccountRoot(),
		tenantsFileVariable + "=" + tenantsFile,
		procRootVariable + "=" + filepath.Join(h.Dir, unmeasuredMachinePath),
	}
	// Go's exec keeps the last of two entries for one name, so a run's own variable wins.
	for _, name := range sortedKeys(run.Variables) {
		environment = append(environment, name+"="+run.Variables[name])
	}

	ctx, cancel := context.WithTimeout(context.Background(), zshRunLimit)
	defer cancel()
	arguments := append([]string{filepath.Join(dotfiles, pickerCommand)}, run.Arguments...)
	command := exec.CommandContext(ctx, "zsh", arguments...)
	command.Env = environment
	command.Dir = h.Dir
	command.WaitDelay = pipeCloseDelay
	var stdout, stderr bytes.Buffer
	command.Stdout = &stdout
	command.Stderr = &stderr

	notBefore := time.Now().Unix()
	err = command.Run()
	notAfter := time.Now().Unix()
	if ctx.Err() != nil {
		t.Fatalf("the reference picker gave no answer to %q within %s", strings.Join(run.Arguments, " "), zshRunLimit)
	}
	exitCode := 0
	var exitError *exec.ExitError
	switch {
	case errors.As(err, &exitError):
		exitCode = exitError.ExitCode()
	case err != nil:
		t.Fatalf("starting the reference picker: %v", err)
	}
	return CommandAnswer{
		Stdout:    strings.TrimSuffix(stdout.String(), "\n"),
		Stderr:    strings.TrimSuffix(stderr.String(), "\n"),
		ExitCode:  exitCode,
		NotBefore: notBefore,
		NotAfter:  notAfter,
	}
}

// rateTableSource is a pool table that holds a rate table and nothing else, as zsh.
func rateTableSource(rates map[string]string) string {
	lines := []string{"typeset -gA CLAUDE_PICK_RATES", "CLAUDE_PICK_RATES=("}
	for _, key := range sortedKeys(rates) {
		lines = append(lines, fmt.Sprintf("  %s %s", shellQuote(key), shellQuote(rates[key])))
	}
	lines = append(lines, ")")
	return strings.Join(lines, "\n") + "\n"
}

// sortedKeys is a map's keys in order, so that what a run is given does not depend on map order.
func sortedKeys(values map[string]string) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// MachineWithNoReadings is the directory a command run reads the machine's load from: one under the
// fixture HOME that holds none. The Go side of a comparison reads the same directory.
func (h *Home) MachineWithNoReadings() string {
	return filepath.Join(h.Dir, unmeasuredMachinePath)
}
