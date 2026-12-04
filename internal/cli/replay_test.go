package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/ZviBaratz/seat-usher/internal/reference"
	"github.com/ZviBaratz/seat-usher/internal/tuning"
)

// recordsDirectory holds the reference picker's recorded answers, relative to this package.
const recordsDirectory = "../../testdata/reference"

// referenceProgram is the name the reference picker prints itself under.
const referenceProgram = "claude-pick"

// ledgerName is the round-robin ledger's file under the account directories.
const ledgerName = ".pick-ledger"

// What the records held when they were last made. A recording that changes either number is a
// change to what the replay pins, and is made on purpose: with the picker's table, and here.
const (
	recordedRunCount = 154
	recordedRowCount = 294
)

// zshOnlyAnswer is why a recorded run is answered differently on purpose, and what seat-usher
// answers to it instead.
type zshOnlyAnswer struct {
	why string
	// wantExitCode and wantState are seat-usher's own answer on the record's fixture, pinned so
	// that "differs from the picker" is not the only thing asserted about these runs.
	wantExitCode int
	wantState    string
}

// decodeFails is why the three runs below differ.
const decodeFails = "the stand-in jq fails the decode of the per-model windows"

// zshOnlyRecords are the recorded runs seat-usher answers differently on purpose.
//
// All of them test a layer that exists only between two of the picker's shell functions: the
// windows are handed from one to the other encoded, and the run's jq is a stand-in that fails the
// decode. seat-usher has no such layer, so it reads the windows the fixture holds, and answers on
// them. Only a run whose jq was the stand-in may be listed.
var zshOnlyRecords = map[string]zshOnlyAnswer{
	// A healthy seat: the lane is admitted on the windows the picker could not decode.
	"108-gw_decode_fails": {decodeFails, 0, "picked"},
	// The aggregate week is a wall on both sides. The picker's answer has no window for the model.
	"110-gw_decode_fails_agg_wall": {decodeFails, 2, "gate-spend-wall"},
	// The model's window and the week are both spent, and the seat bills past them: admitted.
	"111-gw_decode_fails_agg_room": {decodeFails, 0, "picked"},
}

// TestRecordedAnswersOfTheReferencePicker replays every recorded run of the reference picker's
// command: the same fixture, the same arguments, the same environment and the same clock must give
// the same exit code and the same two streams, byte for byte.
//
// It pins the command-level rows of the picker's test table. Each record lists the rows that
// assert on it, and a row is a function of what the record holds whole.
func TestRecordedAnswersOfTheReferencePicker(t *testing.T) {
	records := reference.LoadRecords(t, recordsDirectory)
	if len(records) == 0 {
		t.Fatalf("no record in %s: the replay would assert nothing", recordsDirectory)
	}
	for _, record := range records {
		t.Run(record.Name, func(t *testing.T) {
			answer := replayOf(t, record)
			differences := answer.differencesFrom(record)
			own, isZshOnly := zshOnlyRecords[record.Name]
			switch {
			case isZshOnly && !record.UsesJQShim:
				t.Errorf("this run is listed as answered differently on purpose, and its jq was the real one: only a run on the stand-in may be listed")
			case isZshOnly && len(differences) == 0:
				t.Errorf("this run is listed as answered differently on purpose (%s), and it is answered the same: take it off the list", own.why)
			case isZshOnly:
				state, _ := decodedText(t, answer.stdout)["state"].(string)
				if answer.exitCode != own.wantExitCode || state != own.wantState {
					t.Errorf("seat-usher answers exit %d and state %q on this fixture; want exit %d and %q",
						answer.exitCode, state, own.wantExitCode, own.wantState)
				}
			case len(differences) > 0:
				t.Errorf("seat-usher %s\n%s\nrows of the table that assert on this run: %s",
					strings.Join(answer.arguments, " "), strings.Join(differences, "\n"), rowsOf(record))
			}
		})
	}
}

// TestEveryZshOnlyRecordExists fails when the list of runs answered differently on purpose names
// a record that is gone, so that the list cannot outlive what it excuses.
func TestEveryZshOnlyRecordExists(t *testing.T) {
	names := map[string]bool{}
	for _, record := range reference.LoadRecords(t, recordsDirectory) {
		names[record.Name] = true
	}
	for name := range zshOnlyRecords {
		if !names[name] {
			t.Errorf("the record %s is listed as answered differently on purpose, and there is no such record", name)
		}
	}
}

// TestTheRecordsHoldEveryCommandLevelRow fails when a record or a row has gone missing: a replay
// of fewer records passes as easily as a replay of all of them.
func TestTheRecordsHoldEveryCommandLevelRow(t *testing.T) {
	records := reference.LoadRecords(t, recordsDirectory)
	rowCount := 0
	for _, record := range records {
		if len(record.Rows) == 0 {
			t.Errorf("no row of the table asserts on the record %s", record.Name)
		}
		rowCount += len(record.Rows)
	}
	if len(records) != recordedRunCount || rowCount != recordedRowCount {
		t.Errorf("%d records list %d rows; the recording held %d runs and %d rows",
			len(records), rowCount, recordedRunCount, recordedRowCount)
	}
}

// decodedText reads a JSON object out of a stream.
func decodedText(t *testing.T, stream string) map[string]any {
	t.Helper()
	var object map[string]any
	if err := json.Unmarshal([]byte(stream), &object); err != nil {
		t.Fatalf("the answer is not JSON: %v\n%s", err, stream)
	}
	return object
}

// replayedAnswer is what seat-usher answered to one record, with the record's own answer as this
// machine's paths make it.
type replayedAnswer struct {
	arguments              []string
	exitCode               int
	stdout, stderr         string
	wantStdout, wantStderr string
	// ledger is the round-robin ledger after the run, and hasLedger whether there is one.
	// wantLedger is the ledger the recorded run left, or nil when it left none.
	ledger     string
	hasLedger  bool
	wantLedger *string
}

// replayOf lays a record out and runs seat-usher on it, as a caller that keeps the reference
// picker's contract would: under the picker's name, with the pool table on standard input and the
// fixture's own account-directory builder.
func replayOf(t *testing.T, record reference.Record) replayedAnswer {
	t.Helper()
	replay := record.Materialize(t)
	arguments := []string{"--program", referenceProgram, "--pool-table", standardInput}
	if replay.BuilderPath != "" {
		arguments = append(arguments, "--account-dir-builder", replay.BuilderPath)
	}
	arguments = append(arguments, replay.Arguments...)

	var stdout, stderr bytes.Buffer
	lookup := func(name string) (string, bool) {
		value, isSet := replay.Environment[name]
		return value, isSet
	}
	answer := replayedAnswer{arguments: arguments, wantStdout: replay.Stdout, wantStderr: replay.Stderr, wantLedger: replay.LedgerAfter}
	answer.exitCode = Run(arguments, System{
		Stdin:            bytes.NewReader(record.PoolTable),
		Stdout:           &stdout,
		Stderr:           &stderr,
		Lookup:           lookup,
		Environment:      []string{},
		Now:              func() int64 { return record.Clock },
		WorkingDirectory: replay.WorkingDirectory,
		Program:          "seat-usher",
		IsAlive:          record.IsAlive,
	})
	answer.stdout, answer.stderr = stdout.String(), stderr.String()

	// The usage text is the one place the two differ by design: seat-usher's goes on to list what
	// it adds to the contract.
	if record.ExitCode == ExitUsage {
		answer.wantStderr += AdditionsUsage()
	}
	if strings.HasPrefix(record.Stdout, "Usage: ") {
		answer.wantStdout += AdditionsUsage()
	}

	ledger, err := os.ReadFile(filepath.Join(tuning.AccountRoot(lookup, replay.Home), ledgerName))
	switch {
	case err == nil:
		answer.ledger, answer.hasLedger = string(ledger), true
	case !errors.Is(err, fs.ErrNotExist):
		t.Fatalf("reading the ledger the run left: %v", err)
	}
	// The run's journal is under the fixture HOME. The streams are compared with the recorded
	// ones, which hold no canary; the journal has no recorded counterpart, so it is searched.
	journal, err := os.ReadFile(filepath.Join(replay.Home, stateHomeBelowHome, journalBelowStateHome))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("reading the journal the run left: %v", err)
	}
	for _, canary := range []string{reference.FakeCredentialCanary(), reference.FakeSecretValue()} {
		if strings.Contains(answer.stdout+answer.stderr, canary) {
			t.Errorf("a canary planted in the fixture came out on a stream")
		}
		if strings.Contains(string(journal), canary) {
			t.Errorf("a canary planted in the fixture reached the journal")
		}
	}
	return answer
}

// differencesFrom lists where the answer differs from the record's, one entry per part.
func (a replayedAnswer) differencesFrom(record reference.Record) []string {
	var differences []string
	if a.exitCode != record.ExitCode {
		differences = append(differences, "exit code: got "+itoa(a.exitCode)+", recorded "+itoa(record.ExitCode))
	}
	if a.stdout != a.wantStdout {
		differences = append(differences, "standard output:\n--- got\n"+a.stdout+"--- recorded\n"+a.wantStdout)
	}
	if a.stderr != a.wantStderr {
		differences = append(differences, "standard error:\n--- got\n"+a.stderr+"--- recorded\n"+a.wantStderr)
	}
	switch {
	case a.wantLedger == nil && a.hasLedger:
		differences = append(differences, "ledger: the run left one, and the recorded run left none:\n"+a.ledger)
	case a.wantLedger != nil && !a.hasLedger:
		differences = append(differences, "ledger: the run left none, and the recorded run left:\n"+*a.wantLedger)
	case a.wantLedger != nil && a.ledger != *a.wantLedger:
		differences = append(differences, "ledger:\n--- got\n"+a.ledger+"--- recorded\n"+*a.wantLedger)
	}
	return differences
}

// rowsOf lists the table rows that assert on a record, by line.
func rowsOf(record reference.Record) string {
	var rows []string
	for _, row := range record.Rows {
		rows = append(rows, itoa(row.Line)+" ("+row.Name+")")
	}
	return strings.Join(rows, "; ")
}

// itoa prints a whole number.
func itoa(value int) string { return strconv.Itoa(value) }
