package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// journalEntryOf decodes one journal line.
func journalEntryOf(t *testing.T, line string) map[string]any {
	t.Helper()
	var entry map[string]any
	if err := json.Unmarshal([]byte(line), &entry); err != nil {
		t.Fatalf("a journal line is not JSON: %v\n%s", err, line)
	}
	return entry
}

func TestEveryPickWritesOneJournalLine(t *testing.T) {
	scene := newScene(t)
	scene.addSeat(t, "a1", "5.0")
	scene.elapsed = func() time.Duration { return 42 * time.Millisecond }
	answer := scene.run("--dry-run", "--json", "--program", "caller", "--dir", "/srv/work", "--strict",
		"--gate", "--model", sideModel, "--effort", sideEffort, "--est-minutes", "45")
	scene.run("--dry-run")

	lines := scene.journalLines(t)
	if len(lines) != 2 {
		t.Fatalf("two picks left %d journal lines", len(lines))
	}
	entry := journalEntryOf(t, lines[0])
	wantRequest := map[string]any{
		"dir": "/srv/work", "tenant": nil, "profile": nil, "strict": true, "force": false, "dry_run": true,
		"gate": true, "model": sideModel, "effort": sideEffort, "est_minutes": 45.0,
	}
	for key, want := range wantRequest {
		if got := entry["request"].(map[string]any)[key]; got != want {
			t.Errorf("request.%s is %v, want %v", key, got, want)
		}
	}
	for key, want := range map[string]any{"at": float64(sceneMoment), "program": "caller", "exit_code": 0.0, "elapsed_ms": 42.0, "fault": nil} {
		if entry[key] != want {
			t.Errorf("%s is %v, want %v", key, entry[key], want)
		}
	}
	// The journal's answer is the answer: the same object, key for key.
	journalled, err := json.Marshal(entry["answer"])
	if err != nil {
		t.Fatalf("encoding the journalled answer: %v", err)
	}
	printed, err := json.Marshal(decoded(t, answer))
	if err != nil {
		t.Fatalf("encoding the printed answer: %v", err)
	}
	if string(journalled) != string(printed) {
		t.Errorf("the journalled answer differs from the printed one:\n journal %s\n printed %s", journalled, printed)
	}
	second := journalEntryOf(t, lines[1])
	if second["elapsed_ms"] != 42.0 || second["request"].(map[string]any)["est_minutes"] != nil {
		t.Errorf("a pick with no gate journalled a lane length: %v", second["request"])
	}
}

func TestARefusalAndAPinWithNoCredentialAreJournalled(t *testing.T) {
	scene := newScene(t)
	refused := scene.run("--dry-run", "--strict")
	pinned := scene.run("--profile", "nobody")
	lines := scene.journalLines(t)
	if len(lines) != 2 {
		t.Fatalf("two runs left %d journal lines", len(lines))
	}
	first, second := journalEntryOf(t, lines[0]), journalEntryOf(t, lines[1])
	if first["exit_code"] != float64(refused.exitCode) || first["answer"] == nil {
		t.Errorf("the refusal's line: exit code %v and answer %v", first["exit_code"], first["answer"])
	}
	wantFault := "no clauth profile 'nobody' with a credential — 'clauth login nobody'"
	if second["exit_code"] != float64(pinned.exitCode) || second["answer"] != nil || second["fault"] != wantFault {
		t.Errorf("the pin's line: exit code %v, answer %v, fault %v", second["exit_code"], second["answer"], second["fault"])
	}
	if second["elapsed_ms"] != nil {
		t.Errorf("a run with no stopwatch journalled a time: %v", second["elapsed_ms"])
	}
}

func TestARunThatMakesNoPickWritesNoJournalLine(t *testing.T) {
	scene := newScene(t)
	scene.run("--help")
	scene.run("--nope")
	if lines := scene.journalLines(t); lines != nil {
		t.Errorf("the usage text and a usage fault were journalled: %v", lines)
	}
}

func TestTheJournalIsKeptWhereTheCallerSays(t *testing.T) {
	const homeToken = "{{HOME}}"
	rows := []struct {
		what      string
		variables map[string]string
		wantPath  string
	}{
		{"by default", nil, ".local/state/seat-usher/journal.jsonl"},
		{"under the state directory", map[string]string{"XDG_STATE_HOME": homeToken + "/state"}, "state/seat-usher/journal.jsonl"},
		{"under a state directory that is not absolute", map[string]string{"XDG_STATE_HOME": "state"}, ".local/state/seat-usher/journal.jsonl"},
		{"at a named file", map[string]string{"SEAT_USHER_JOURNAL": homeToken + "/picks.jsonl", "XDG_STATE_HOME": homeToken + "/state"}, "picks.jsonl"},
		{"nowhere", map[string]string{"SEAT_USHER_JOURNAL": ""}, ""},
	}
	for _, row := range rows {
		scene := newScene(t)
		scene.addSeat(t, "a1", "5.0")
		for name, value := range row.variables {
			scene.variables[name] = strings.ReplaceAll(value, homeToken, scene.home.Dir)
		}
		scene.run("--dry-run")
		var written []string
		err := filepath.WalkDir(scene.home.Dir, func(path string, _ os.DirEntry, err error) error {
			if err == nil && strings.HasSuffix(path, ".jsonl") {
				relative, relativeErr := filepath.Rel(scene.home.Dir, path)
				if relativeErr != nil {
					return relativeErr
				}
				written = append(written, relative)
			}
			return err
		})
		if err != nil {
			t.Fatalf("%s: walking the fixture: %v", row.what, err)
		}
		if got := strings.Join(written, " "); got != row.wantPath {
			t.Errorf("%s: the journal was written to %q, want %q", row.what, got, row.wantPath)
		}
	}
}

func TestOnlyItsOwnerMayReadTheJournal(t *testing.T) {
	scene := newScene(t)
	scene.addSeat(t, "a1", "5.0")
	scene.run("--dry-run")
	path := filepath.Join(scene.home.Dir, stateHomeBelowHome, journalBelowStateHome)
	for _, entry := range []struct {
		path string
		want os.FileMode
	}{{path, journalFileMode}, {filepath.Dir(path), journalDirectoryMode}} {
		info, err := os.Stat(entry.path)
		if err != nil {
			t.Fatalf("reading %s: %v", entry.path, err)
		}
		if got := info.Mode().Perm(); got != entry.want {
			t.Errorf("%s has permissions %o, want %o", entry.path, got, entry.want)
		}
	}
}

func TestAJournalPastItsSizeIsSetAsideOnce(t *testing.T) {
	scene := newScene(t)
	scene.addSeat(t, "a1", "5.0")
	path := filepath.Join(scene.home.Dir, "picks.jsonl")
	scene.variables["SEAT_USHER_JOURNAL"] = path
	scene.run("--dry-run")
	if err := os.Truncate(path, journalRotateBytes+1); err != nil {
		t.Fatalf("growing the journal: %v", err)
	}
	scene.run("--dry-run")
	scene.run("--dry-run")

	older, err := os.Stat(path + olderJournalSuffix)
	if err != nil || older.Size() != journalRotateBytes+1 {
		t.Fatalf("the grown journal was not set aside whole: %v, %v", older, err)
	}
	if lines := linesOf(t, path); len(lines) != 2 {
		t.Errorf("the new journal holds %d lines, want the two picks made since", len(lines))
	}
}

func TestAJournalThatCannotBeWrittenChangesNoAnswer(t *testing.T) {
	scene := newScene(t)
	scene.addSeat(t, "a1", "5.0")
	want := scene.run("--dry-run", "--json")

	scene.home.WriteFile(t, "a-file", "")
	scene.variables["SEAT_USHER_JOURNAL"] = filepath.Join(scene.home.Dir, "a-file", "journal.jsonl")
	if got := scene.run("--dry-run", "--json"); got != want {
		t.Errorf("with a journal that cannot be written the answer changed:\n got  %+v\n want %+v", got, want)
	}
}

// TestTheJournalIsStampedWithTheSecondTheAnswerWasComputedAt runs a pick on a clock that moves
// between reads. The line's stamp must be the second every age in its answer was measured from,
// and not a later one.
func TestTheJournalIsStampedWithTheSecondTheAnswerWasComputedAt(t *testing.T) {
	scene := newScene(t)
	scene.addSeat(t, "a1", "5.0")
	var earlierReads int64
	scene.clock = func() int64 {
		secondOfThisRead := scene.moment + earlierReads
		earlierReads++
		return secondOfThisRead
	}
	scene.run("--dry-run", "--json")

	lines := scene.journalLines(t)
	if len(lines) != 1 {
		t.Fatalf("one pick left %d journal lines", len(lines))
	}
	if stamp := journalEntryOf(t, lines[0])["at"]; stamp != float64(scene.moment) {
		t.Errorf("the journal line is stamped %v, and the answer was computed at %d", stamp, scene.moment)
	}
}
