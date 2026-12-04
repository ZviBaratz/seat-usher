package cli

import (
	"os"
	"path/filepath"

	"github.com/ZviBaratz/seat-usher/internal/tuning"
)

// Where the journal is kept.
const (
	// journalVariable names the journal's file. Set and empty, it turns the journal off.
	journalVariable = "SEAT_USHER_JOURNAL"
	// stateHomeVariable names the directory programs keep their state under, and
	// stateHomeBelowHome is where that is when the variable is unset.
	stateHomeVariable  = "XDG_STATE_HOME"
	stateHomeBelowHome = ".local/state"
	// journalBelowStateHome is the journal's place under the state directory.
	journalBelowStateHome = "seat-usher/journal.jsonl"
	// olderJournalSuffix ends the name of the one older journal that is kept.
	olderJournalSuffix = ".1"
)

// How the journal is written.
const (
	// journalRotateBytes is the size past which the journal is set aside and a new one started.
	// With the one older journal that is kept, the two never hold much more than twice this.
	journalRotateBytes = 4 << 20
	// The journal names the directories a person works in, so only they may read it.
	journalFileMode      = 0o600
	journalDirectoryMode = 0o700
)

// journalPath is the file a run's journal line goes to, or empty when the journal is off: turned
// off by an empty SEAT_USHER_JOURNAL, or with no home directory to keep it under.
func journalPath(lookup tuning.Lookup) string {
	if path, isSet := lookup(journalVariable); isSet {
		return path
	}
	if stateHome, _ := lookup(stateHomeVariable); filepath.IsAbs(stateHome) {
		return filepath.Join(stateHome, journalBelowStateHome)
	}
	home, _ := lookup(homeVariable)
	if home == "" {
		return ""
	}
	return filepath.Join(home, stateHomeBelowHome, journalBelowStateHome)
}

// appendJournalLine adds one line to the journal, starting a new journal first when this one has
// grown past its size.
//
// It reports nothing. The journal is a record of answers and never part of one: a journal that
// cannot be written must change neither stream nor the exit code, and there is no third place to
// say so. The line is one write to a file opened for appending, so two runs at once never mix
// their lines. Two runs that set the journal aside at once can lose the older journal, and never
// a line of the current one.
func appendJournalLine(path, line string) {
	if path == "" {
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), journalDirectoryMode); err != nil {
		return
	}
	if info, err := os.Stat(path); err == nil && info.Size() > journalRotateBytes {
		// A failed rename leaves the journal growing, which the next run tries again to fix.
		_ = os.Rename(path, path+olderJournalSuffix)
	}
	journal, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, journalFileMode)
	if err != nil {
		return
	}
	_, _ = journal.WriteString(line + "\n")
	_ = journal.Close()
}
