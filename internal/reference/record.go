package reference

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

// Record is one run of the reference picker's command, as its own test table made it: what the
// command was asked, the fixture it ran against, and what it answered.
//
// A record is recorded once, on a machine that holds the picker, and replayed against seat-usher
// everywhere. It names nothing of the machine it was recorded on: every path of that machine is a
// placeholder, and the fixture is the table's own, with made-up seats.
type Record struct {
	// Name is the record's own: its place in the table's run and the label of its fixture.
	Name string `json:"name"`
	// Rows are the rows of the test table that assert on this run.
	Rows []RecordedRow `json:"rows"`
	// Clock is the epoch second the picker ran in. A replay sets its clock to it, so that every age
	// and every wait in the answer comes out as it did.
	Clock int64 `json:"clock"`
	// Arguments are the command's own.
	Arguments []string `json:"arguments"`
	// Environment is what the command's environment held of its own: its HOME, its zone and every
	// `CLAUDE_*` variable but the one that names the pool table's file, which PoolTable stands for.
	Environment map[string]string `json:"environment"`
	// Files is the fixture HOME as it was when the command started.
	Files []RecordedFile `json:"files"`
	// Machine is the directory the machine's load was read from.
	Machine []RecordedFile `json:"machine"`
	// AliveProcesses are the process ids a fixture names that could be signalled when it was
	// recorded.
	AliveProcesses []string `json:"alive_processes"`
	// PoolTable is the pool table the picker saw, as the JSON document seat-usher reads, and
	// PoolTableSource the zsh it was read from, when the fixture had a table file.
	PoolTable       json.RawMessage `json:"pool_table"`
	PoolTableSource string          `json:"pool_table_source,omitempty"`
	// Builder is the fixture's account-directory builder, a script, or nil when it had none.
	Builder *string `json:"builder"`
	// UsesJQShim is true for a run whose jq was a stand-in that fails one decode. Such a run tests
	// a layer between two of the picker's shell functions.
	UsesJQShim bool `json:"uses_jq_shim,omitempty"`
	// ExitCode, Stdout and Stderr are the answer, the two streams whole.
	ExitCode int    `json:"exit_code"`
	Stdout   string `json:"stdout"`
	Stderr   string `json:"stderr"`
	// LedgerAfter is the round-robin ledger as the run left it, or nil when there was none.
	LedgerAfter *string `json:"ledger_after"`
}

// RecordedRow names one row of the picker's test table.
type RecordedRow struct {
	// Line is the row's line in the table, and Name what the table calls it.
	Line int    `json:"line"`
	Name string `json:"name"`
}

// RecordedFile is one entry of a recorded directory: a directory, a link or a file.
type RecordedFile struct {
	// Path is relative to the directory that was recorded.
	Path        string `json:"path"`
	IsDirectory bool   `json:"directory,omitempty"`
	// LinkTarget is where a symbolic link points.
	LinkTarget string `json:"link_target,omitempty"`
	Content    string `json:"content,omitempty"`
	// ModifiedEpoch is a file's modification time. An age is measured from it.
	ModifiedEpoch int64 `json:"modified,omitempty"`
	IsExecutable  bool  `json:"executable,omitempty"`
}

// Placeholders a record holds where the recording machine had a path or the table a canary.
const (
	// HomePlaceholder is the fixture HOME, MachinePlaceholder the directory the machine's load is
	// read from, and WorkPlaceholder the directory the command ran in.
	HomePlaceholder    = "{{HOME}}"
	MachinePlaceholder = "{{MACHINE}}"
	WorkPlaceholder    = "{{WORK}}"
	// CanaryPlaceholder and CanaryValuePlaceholder stand for the two strings shaped like a
	// credential that the table plants in every file the picker reads.
	CanaryPlaceholder      = "{{CANARY}}"
	CanaryValuePlaceholder = "{{CANARY_VALUE}}"
)

// Paths of a record's directories under the replay's own.
const (
	replayHomePath    = "home"
	replayMachinePath = "machine"
	replayWorkPath    = "work"
	replayBuilderPath = "builder/claude-account-dirs.sh"
)

// executableFileMode is the permissions of a recorded file that could be run.
const executableFileMode = 0o755

// recordSuffix ends the name of every record file.
const recordSuffix = ".json"

// LoadRecords reads every record in a directory, in the order of their names.
func LoadRecords(t *testing.T, directory string) []Record {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(directory, "*"+recordSuffix))
	if err != nil {
		t.Fatalf("listing the records in %s: %v", directory, err)
	}
	sort.Strings(paths)
	records := make([]Record, 0, len(paths))
	for _, path := range paths {
		content, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("reading the record %s: %v", path, err)
		}
		var record Record
		if err := json.Unmarshal(content, &record); err != nil {
			t.Fatalf("decoding the record %s: %v", path, err)
		}
		records = append(records, record)
	}
	return records
}

// Replay is a record laid out on this machine, with its placeholders filled in.
type Replay struct {
	// Home, MachineRoot and WorkingDirectory are the record's three directories.
	Home, MachineRoot, WorkingDirectory string
	// BuilderPath is the account-directory builder, or empty when the record has none.
	BuilderPath string
	// Arguments, Environment, Stdout and Stderr are the record's own, with this machine's paths.
	Arguments      []string
	Environment    map[string]string
	Stdout, Stderr string
	// LedgerAfter is the round-robin ledger as the recorded run left it, or nil when it left none.
	LedgerAfter *string
}

// Materialize lays a record's fixture out under a temporary directory and fills in its
// placeholders. The directory is removed when the test ends.
func (r Record) Materialize(t *testing.T) Replay {
	t.Helper()
	root := t.TempDir()
	replay := Replay{
		Home:             filepath.Join(root, replayHomePath),
		MachineRoot:      filepath.Join(root, replayMachinePath),
		WorkingDirectory: filepath.Join(root, replayWorkPath),
		Environment:      map[string]string{},
	}
	fill := strings.NewReplacer(
		HomePlaceholder, replay.Home,
		MachinePlaceholder, replay.MachineRoot,
		WorkPlaceholder, replay.WorkingDirectory,
		CanaryPlaceholder, FakeCredentialCanary(),
		CanaryValuePlaceholder, FakeSecretValue(),
	).Replace

	for _, directory := range []string{replay.Home, replay.MachineRoot, replay.WorkingDirectory} {
		if err := os.MkdirAll(directory, fixtureDirectoryMode); err != nil {
			t.Fatalf("creating %s: %v", directory, err)
		}
	}
	layOut(t, replay.Home, r.Files, fill)
	layOut(t, replay.MachineRoot, r.Machine, fill)
	if r.Builder != nil {
		replay.BuilderPath = filepath.Join(root, replayBuilderPath)
		layOut(t, root, []RecordedFile{{Path: replayBuilderPath, Content: *r.Builder, IsExecutable: true}}, fill)
	}

	for _, argument := range r.Arguments {
		replay.Arguments = append(replay.Arguments, fill(argument))
	}
	for name, value := range r.Environment {
		replay.Environment[name] = fill(value)
	}
	replay.Stdout, replay.Stderr = fill(r.Stdout), fill(r.Stderr)
	if r.LedgerAfter != nil {
		ledger := fill(*r.LedgerAfter)
		replay.LedgerAfter = &ledger
	}
	return replay
}

// layOut writes recorded entries under a directory.
func layOut(t *testing.T, directory string, entries []RecordedFile, fill func(string) string) {
	t.Helper()
	for _, entry := range entries {
		path := filepath.Join(directory, entry.Path)
		var err error
		switch {
		case entry.IsDirectory:
			err = os.MkdirAll(path, fixtureDirectoryMode)
		case entry.LinkTarget != "":
			if err = os.MkdirAll(filepath.Dir(path), fixtureDirectoryMode); err == nil {
				err = os.Symlink(fill(entry.LinkTarget), path)
			}
		default:
			err = writeRecordedFile(path, entry, fill)
		}
		if err != nil {
			t.Fatalf("laying out the recorded entry %s: %v", entry.Path, err)
		}
	}
}

// writeRecordedFile writes one recorded file with its permissions and its modification time.
func writeRecordedFile(path string, entry RecordedFile, fill func(string) string) error {
	if err := os.MkdirAll(filepath.Dir(path), fixtureDirectoryMode); err != nil {
		return fmt.Errorf("creating its directory: %w", err)
	}
	mode := os.FileMode(fixtureFileMode)
	if entry.IsExecutable {
		mode = executableFileMode
	}
	if err := os.WriteFile(path, []byte(fill(entry.Content)), mode); err != nil {
		return fmt.Errorf("writing it: %w", err)
	}
	if entry.ModifiedEpoch == 0 {
		return nil
	}
	modified := time.Unix(entry.ModifiedEpoch, 0)
	if err := os.Chtimes(path, modified, modified); err != nil {
		return fmt.Errorf("setting its modification time: %w", err)
	}
	return nil
}

// IsAlive reports whether a process id was alive when the record was made. A replay answers from
// the record, so that it does not depend on which processes this machine happens to run.
func (r Record) IsAlive(pidText string) bool {
	for _, alive := range r.AliveProcesses {
		if alive == pidText {
			return true
		}
	}
	return false
}
