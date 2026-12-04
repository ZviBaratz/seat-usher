package reference

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
	"unicode/utf8"
)

// The recorder's own scripts. The wrapper stands where the picker's command stands, the dump prints
// the pool table the picker sees, and the row function notes each row of the table as it runs.
var (
	//go:embed recording/capture-wrapper.zsh
	captureWrapperSource string
	//go:embed recording/pool-table.zsh
	poolTableDumpSource string
	//go:embed recording/logging-check.sh
	loggingCheckSource string
)

// RecordIntoVariable names the directory the recorder writes its records into. The recorder runs
// only when it is set, beside DotfilesVariable.
const RecordIntoVariable = "SEAT_USHER_RECORD_INTO"

// Paths of the picker's files, relative to a dotfiles root, and of the recorder's copy of them.
const (
	tablePath          = "scripts/test-claude-pick.sh"
	pickerCopyPath     = "scripts/claude-pick-reference"
	tableDumpPath      = "scripts/pool-table.zsh"
	buildLimitsModule  = "zsh/zshrc.buildlimits"
	ownerParserModule  = "zsh/functions/github.sh"
	captureDirectory   = "capture"
	rowLogName         = "rows.tsv"
	lastCaseName       = "last-case"
	caseDirectoryGlob  = "case-*"
	tableOutputName    = "table.out"
	tableHomeDirectory = "home"
	tableWorkDirectory = "cwd"
	tableTempDirectory = "tmp"
)

// tableCheckLine is the line of the table that defines its row function. The recorder replaces
// that one line and no other, so every row keeps its line number.
const tableCheckLine = 45

// inheritedZone is the zone of a run of the command that sets none of its own.
const inheritedZone = "UTC"

// tableRunLimit is how long the table may take. It starts the picker several hundred times.
const tableRunLimit = 15 * time.Minute

// The table's own canary strings, in parts, so that this file holds nothing shaped like a token. A
// record holds a placeholder where a fixture held one of them.
var (
	tableCanary      = "gho_" + "AAAABBBBCCCCDDDDEEEEFFFFGGGGHHHHIIII"
	tableCanaryValue = "deadbeefcafef00d" + "feedfacedecafbad0badc0de"
)

// tableVerdictPattern reads the table's last line.
var tableVerdictPattern = regexp.MustCompile(`=== (\d+) passed, (\d+) failed ===`)

// commandRowPattern matches a row that asserts on what the command printed or how it ended: the
// variables the table's helpers leave a run's answer in, and its canary helper.
var commandRowPattern = regexp.MustCompile(`CLI_OUT|CLI_ERR|CLI_RC|\$out\b|\$rc\b|canary_run|"\$\?"`)

// pidFieldPattern finds the process id a live-session file names.
var pidFieldPattern = regexp.MustCompile(`"pid"\s*:\s*"?(-?[0-9]+)"?`)

// TestRecordTheCommandCases runs a copy of the picker's test table with a wrapper standing where
// the picker's command stands, and writes one record for each run of the command.
//
// It records nothing unless every row of the table passes: a table that fails under the wrapper is
// not the table. The picker and its table are only read; the copy lives in a temporary directory.
func TestRecordTheCommandCases(t *testing.T) {
	dotfiles := Dotfiles(t)
	into := os.Getenv(RecordIntoVariable)
	if into == "" {
		t.Skipf("%s is not set: nothing to record into", RecordIntoVariable)
	}
	work := t.TempDir()
	tree := filepath.Join(work, "tree")
	capture := filepath.Join(work, captureDirectory)
	buildTableTree(t, dotfiles, tree, capture)
	runTable(t, work, tree)

	tableLines := strings.Split(readText(t, filepath.Join(dotfiles, tablePath)), "\n")
	rowsByCase := commandRowsByCase(t, filepath.Join(capture, rowLogName), tableLines)
	caseDirectories, err := filepath.Glob(filepath.Join(capture, caseDirectoryGlob))
	if err != nil || len(caseDirectories) == 0 {
		t.Fatalf("the table ran and no command was captured (%v)", err)
	}
	sort.Strings(caseDirectories)

	var records []Record
	for index, caseDirectory := range caseDirectories {
		record, err := recordOf(caseDirectory, index+1, work)
		if err != nil {
			t.Fatalf("turning %s into a record: %v", filepath.Base(caseDirectory), err)
		}
		record.Rows = rowsByCase[index+1]
		if len(record.Rows) == 0 {
			// A run no row asserts on pins nothing, and most likely means a row went to the
			// wrong run.
			t.Fatalf("no row of the table asserts on the run %s; nothing was written", record.Name)
		}
		records = append(records, record)
	}
	writeRecords(t, into, records, work)
	rowCount := 0
	for _, record := range records {
		rowCount += len(record.Rows)
	}
	t.Logf("recorded %d runs of the command, asserted on by %d rows of the table", len(records), rowCount)
}

// buildTableTree copies the picker, the modules it sources and its table into a tree of the
// recorder's own, and puts the wrapper where the picker's command stands.
func buildTableTree(t *testing.T, dotfiles, tree, capture string) {
	t.Helper()
	for _, path := range []string{pickerFunctions, buildLimitsModule, ownerParserModule} {
		copyFile(t, filepath.Join(dotfiles, path), filepath.Join(tree, path))
	}
	copyFile(t, filepath.Join(dotfiles, pickerCommand), filepath.Join(tree, pickerCopyPath))
	writeText(t, filepath.Join(tree, tableDumpPath), poolTableDumpSource)
	if err := os.MkdirAll(capture, fixtureDirectoryMode); err != nil {
		t.Fatalf("creating the capture directory: %v", err)
	}

	jqPath, err := exec.LookPath("jq")
	if err != nil {
		t.Fatalf("finding jq: %v", err)
	}
	wrapper := strings.NewReplacer(
		"@CAPTURE@", shellQuote(capture),
		"@PICKER@", shellQuote(filepath.Join(tree, pickerCopyPath)),
		"@JQ@", shellQuote(jqPath),
		"@TABLE_DUMP@", shellQuote(filepath.Join(tree, tableDumpPath)),
	).Replace(captureWrapperSource)
	wrapperPath := filepath.Join(tree, pickerCommand)
	writeText(t, wrapperPath, wrapper)
	if err := os.Chmod(wrapperPath, executableFileMode); err != nil {
		t.Fatalf("making the wrapper executable: %v", err)
	}

	lines := strings.Split(readText(t, filepath.Join(dotfiles, tablePath)), "\n")
	if len(lines) < tableCheckLine || !strings.HasPrefix(lines[tableCheckLine-1], "check() {") {
		t.Fatalf("line %d of the table is not its row function; the table has changed", tableCheckLine)
	}
	lines[tableCheckLine-1] = strings.NewReplacer(
		"@LAST@", filepath.Join(capture, lastCaseName),
		"@ROWS@", filepath.Join(capture, rowLogName),
	).Replace(strings.TrimSuffix(loggingCheckSource, "\n"))
	writeText(t, filepath.Join(tree, tablePath), strings.Join(lines, "\n"))
}

// runTable runs the tree's copy of the table, from an empty environment and a HOME of its own, and
// fails unless every row passed.
func runTable(t *testing.T, work, tree string) {
	t.Helper()
	jqPath, err := exec.LookPath("jq")
	if err != nil {
		t.Fatalf("finding jq: %v", err)
	}
	for _, directory := range []string{tableHomeDirectory, tableWorkDirectory, tableTempDirectory} {
		if err := os.MkdirAll(filepath.Join(work, directory), fixtureDirectoryMode); err != nil {
			t.Fatalf("creating the table's %s directory: %v", directory, err)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), tableRunLimit)
	defer cancel()
	command := exec.CommandContext(ctx, "bash", filepath.Join(tree, tablePath))
	command.Env = []string{
		homeVariable + "=" + filepath.Join(work, tableHomeDirectory),
		pathVariable + "=" + filepath.Dir(jqPath) + ":" + systemProgramPath,
		"TMPDIR=" + filepath.Join(work, tableTempDirectory),
		// A run that sets no zone of its own inherits this one, and its record says so. Without
		// it such a run would print times of day in the zone of whoever recorded.
		zoneVariable + "=" + inheritedZone,
	}
	command.Dir = filepath.Join(work, tableWorkDirectory)
	command.WaitDelay = pipeCloseDelay
	var output bytes.Buffer
	command.Stdout = &output
	command.Stderr = &output
	runError := command.Run()
	writeText(t, filepath.Join(work, tableOutputName), output.String())
	if ctx.Err() != nil {
		t.Fatalf("the table did not finish within %s", tableRunLimit)
	}
	verdict := tableVerdictPattern.FindStringSubmatch(output.String())
	if verdict == nil {
		t.Fatalf("the table printed no verdict (%v); its last output:\n%s", runError, lastLines(output.String()))
	}
	if verdict[2] != "0" {
		t.Fatalf("%s rows of the table failed under the wrapper, so nothing is recorded:\n%s",
			verdict[2], failedRows(output.String()))
	}
	t.Logf("the table passed under the wrapper: %s rows", verdict[1])
}

// commandRowsByCase reads the row log and keeps, for each run of the command, the rows that assert
// on it: those whose statement reads the command's answer.
func commandRowsByCase(t *testing.T, rowLogPath string, tableLines []string) map[int][]RecordedRow {
	t.Helper()
	rows := map[int][]RecordedRow{}
	for _, logLine := range strings.Split(strings.TrimSuffix(readText(t, rowLogPath), "\n"), "\n") {
		fields := strings.SplitN(logLine, "\t", 4)
		if len(fields) != 4 {
			t.Fatalf("the row log holds a line that is not a row: %q", logLine)
		}
		line, lineError := strconv.Atoi(fields[0])
		caseNumber, caseError := strconv.Atoi(fields[1])
		if lineError != nil || caseError != nil || line < 1 || line > len(tableLines) {
			t.Fatalf("the row log holds a row with no place in the table: %q", logLine)
		}
		if caseNumber == 0 || !commandRowPattern.MatchString(statementAt(tableLines, line)) {
			continue
		}
		rows[caseNumber] = append(rows[caseNumber], RecordedRow{Line: line, Name: fields[3]})
	}
	return rows
}

// statementAt is the shell statement that starts on a line of the table: the line itself and every
// line it continues onto.
func statementAt(tableLines []string, line int) string {
	statement := tableLines[line-1]
	for index := line; index < len(tableLines) && strings.HasSuffix(tableLines[index-1], `\`); index++ {
		statement += "\n" + tableLines[index]
	}
	return statement
}

// recordOf turns one captured run into a record that names nothing of this machine.
func recordOf(caseDirectory string, caseNumber int, work string) (Record, error) {
	read := func(name string) (string, bool) {
		content, err := os.ReadFile(filepath.Join(caseDirectory, name))
		return string(content), err == nil
	}
	environment := map[string]string{}
	environmentText, _ := read("environment")
	for _, entry := range strings.Split(environmentText, "\x00") {
		if name, value, hasValue := strings.Cut(entry, "="); hasValue {
			environment[name] = value
		}
	}
	home := environment[homeVariable]
	machineRoot, _ := read("machine-root")
	workingDirectory, _ := read("working-directory")
	if home == "" || machineRoot == "" || workingDirectory == "" {
		return Record{}, errors.New("the capture names no HOME, no machine directory or no working directory")
	}
	if accountRoot, isSet := environment[accountRootVariable]; isSet && !strings.HasPrefix(accountRoot, home+"/") {
		return Record{}, fmt.Errorf("the account directories at %s are outside the fixture HOME, so the record would not hold them", accountRoot)
	}
	// The longest path first, so that a directory under another is not named by its parent.
	places := [][2]string{{home, HomePlaceholder}, {machineRoot, MachinePlaceholder}, {workingDirectory, WorkPlaceholder}}
	sort.Slice(places, func(i, j int) bool { return len(places[i][0]) > len(places[j][0]) })
	var replacements []string
	for _, place := range places {
		replacements = append(replacements, place[0], place[1])
	}
	replacements = append(replacements, tableCanary, CanaryPlaceholder, tableCanaryValue, CanaryValuePlaceholder)
	scrub := strings.NewReplacer(replacements...).Replace

	record := Record{
		Name:           fmt.Sprintf("%03d-%s", caseNumber, labelOf(home)),
		Environment:    map[string]string{},
		AliveProcesses: []string{},
	}
	result, _ := read("result")
	var clockBefore, clockAfter int64
	if _, err := fmt.Sscanf(result, "%d %d %d", &clockBefore, &clockAfter, &record.ExitCode); err != nil {
		return Record{}, fmt.Errorf("reading how the run ended: %w", err)
	}
	if clockBefore != clockAfter {
		return Record{}, fmt.Errorf("the run started in second %d and ended in %d; record again", clockBefore, clockAfter)
	}
	record.Clock = clockBefore

	argumentsText, _ := read("arguments")
	record.Arguments = []string{}
	if argumentsText != "" {
		for _, argument := range strings.Split(strings.TrimSuffix(argumentsText, "\x00"), "\x00") {
			record.Arguments = append(record.Arguments, scrub(argument))
		}
	}
	for name, value := range environment {
		isOwn := name == homeVariable || name == zoneVariable || strings.HasPrefix(name, "CLAUDE_")
		if isOwn && name != tenantsFileVariable {
			record.Environment[name] = scrub(value)
		}
	}
	record.Environment[procRootVariable] = MachinePlaceholder

	var err error
	if record.Files, err = snapshotOf(filepath.Join(caseDirectory, "home"), scrub); err != nil {
		return Record{}, fmt.Errorf("reading the fixture HOME: %w", err)
	}
	if record.Machine, err = snapshotOf(filepath.Join(caseDirectory, "machine"), scrub); err != nil {
		return Record{}, fmt.Errorf("reading the machine's readings: %w", err)
	}
	record.AliveProcesses = aliveProcessesIn(record.Files)

	poolTable, _ := read("pool-table.json")
	if dumpFault, _ := read("pool-table.stderr"); dumpFault != "" || !json.Valid([]byte(poolTable)) {
		return Record{}, fmt.Errorf("the pool table was not dumped cleanly: %s", dumpFault)
	}
	record.PoolTable = json.RawMessage(strings.TrimSpace(scrub(poolTable)))
	if source, hasSource := read("tenants-file"); hasSource {
		record.PoolTableSource = scrub(source)
	}
	if builder, hasBuilder := read("builder"); hasBuilder {
		builder = scrub(builder)
		record.Builder = &builder
	}
	if ledger, hasLedger := read("ledger-after"); hasLedger {
		ledger = scrub(ledger)
		record.LedgerAfter = &ledger
	}
	jqUsed, _ := read("jq-path")
	realJQ, _ := exec.LookPath("jq")
	record.UsesJQShim = strings.TrimSpace(jqUsed) != realJQ

	stdout, _ := read("stdout")
	stderr, _ := read("stderr")
	if strings.Contains(stdout+stderr, tableCanary) || strings.Contains(stdout+stderr, tableCanaryValue) {
		return Record{}, errors.New("the picker printed a canary; that is a finding about the picker, not a record")
	}
	record.Stdout, record.Stderr = scrub(stdout), scrub(stderr)
	return record, nil
}

// labelOf is the label the table gave a fixture HOME: the directory's own name.
func labelOf(home string) string {
	label := []byte(filepath.Base(home))
	for index, character := range label {
		isPlain := character == '_' || character == '-' ||
			(character >= '0' && character <= '9') || (character >= 'a' && character <= 'z') || (character >= 'A' && character <= 'Z')
		if !isPlain {
			label[index] = '-'
		}
	}
	return string(label)
}

// snapshotOf lists a captured directory: every directory, link and file under it, in order. A
// directory that was not captured lists nothing.
func snapshotOf(directory string, scrub func(string) string) ([]RecordedFile, error) {
	entries := []RecordedFile{}
	if _, err := os.Stat(directory); errors.Is(err, fs.ErrNotExist) {
		return entries, nil
	}
	err := filepath.WalkDir(directory, func(path string, entry fs.DirEntry, walkError error) error {
		if walkError != nil {
			return walkError
		}
		relative, err := filepath.Rel(directory, path)
		if err != nil || relative == "." {
			return err
		}
		recorded := RecordedFile{Path: relative}
		switch {
		case entry.IsDir():
			recorded.IsDirectory = true
		case entry.Type()&fs.ModeSymlink != 0:
			target, err := os.Readlink(path)
			if err != nil {
				return err
			}
			recorded.LinkTarget = scrub(target)
		case entry.Type().IsRegular():
			content, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			if !utf8.Valid(content) {
				return fmt.Errorf("%s is not text", relative)
			}
			information, err := entry.Info()
			if err != nil {
				return err
			}
			recorded.Content = scrub(string(content))
			recorded.ModifiedEpoch = information.ModTime().Unix()
			recorded.IsExecutable = information.Mode()&0o111 != 0
		default:
			return fmt.Errorf("%s is neither a directory, a link nor a file", relative)
		}
		entries = append(entries, recorded)
		return nil
	})
	return entries, err
}

// aliveProcessesIn lists the process ids a fixture names, as a holder's file or in a live-session
// file, that this user can signal now. The picker asked the same question a moment ago.
func aliveProcessesIn(files []RecordedFile) []string {
	alive := []string{}
	consider := func(pidText string) {
		pid, err := strconv.Atoi(pidText)
		if err == nil && syscall.Kill(pid, 0) == nil {
			alive = append(alive, pidText)
		}
	}
	for _, file := range files {
		if file.IsDirectory || file.LinkTarget != "" {
			continue
		}
		directory := filepath.Base(filepath.Dir(file.Path))
		switch directory {
		case "holders":
			consider(filepath.Base(file.Path))
		case "live_sessions":
			for _, match := range pidFieldPattern.FindAllStringSubmatch(file.Content, -1) {
				consider(match[1])
			}
		}
	}
	return alive
}

// writeRecords replaces the records in a directory, after checking that none of them names this
// machine: its temporary directory or the home directory of whoever recorded.
func writeRecords(t *testing.T, into string, records []Record, work string) {
	t.Helper()
	forbidden := []string{work, tableCanary, tableCanaryValue}
	if realHome, err := os.UserHomeDir(); err == nil && realHome != "" {
		forbidden = append(forbidden, realHome)
	}
	texts := make([][]byte, len(records))
	for index, record := range records {
		var text bytes.Buffer
		encoder := json.NewEncoder(&text)
		encoder.SetEscapeHTML(false)
		encoder.SetIndent("", "  ")
		if err := encoder.Encode(record); err != nil {
			t.Fatalf("encoding the record %s: %v", record.Name, err)
		}
		for _, secret := range forbidden {
			if bytes.Contains(text.Bytes(), []byte(secret)) {
				t.Fatalf("the record %s names this machine or holds a canary (%q); nothing was written", record.Name, secret)
			}
		}
		texts[index] = text.Bytes()
	}
	if err := os.MkdirAll(into, fixtureDirectoryMode); err != nil {
		t.Fatalf("creating %s: %v", into, err)
	}
	stale, err := filepath.Glob(filepath.Join(into, "*"+recordSuffix))
	if err != nil {
		t.Fatalf("listing the records already in %s: %v", into, err)
	}
	for _, path := range stale {
		if err := os.Remove(path); err != nil {
			t.Fatalf("removing the stale record %s: %v", path, err)
		}
	}
	for index, record := range records {
		path := filepath.Join(into, record.Name+recordSuffix)
		if err := os.WriteFile(path, texts[index], fixtureFileMode); err != nil {
			t.Fatalf("writing the record %s: %v", path, err)
		}
	}
}

// copyFile copies one file, creating the directory it goes into.
func copyFile(t *testing.T, from, to string) {
	t.Helper()
	writeText(t, to, readText(t, from))
}

// readText reads a whole file as text.
func readText(t *testing.T, path string) string {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading %s: %v", path, err)
	}
	return string(content)
}

// writeText writes a whole file, creating the directory it goes into.
func writeText(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), fixtureDirectoryMode); err != nil {
		t.Fatalf("creating the directory of %s: %v", path, err)
	}
	if err := os.WriteFile(path, []byte(content), fixtureFileMode); err != nil {
		t.Fatalf("writing %s: %v", path, err)
	}
}

// shownTailLines is how many of the table's last lines a failure quotes.
const shownTailLines = 15

// lastLines is the end of the table's output, for a failure message.
func lastLines(output string) string {
	lines := strings.Split(strings.TrimSuffix(output, "\n"), "\n")
	if len(lines) > shownTailLines {
		lines = lines[len(lines)-shownTailLines:]
	}
	return strings.Join(lines, "\n")
}

// failedRows is every line of the table's output that reports a failed row.
func failedRows(output string) string {
	var failed []string
	for _, line := range strings.Split(output, "\n") {
		if strings.Contains(line, "✗") {
			failed = append(failed, line)
		}
	}
	return strings.Join(failed, "\n")
}
