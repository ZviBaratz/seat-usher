// Package ledger remembers when each seat was last picked.
//
// Scores separate seats that differ meaningfully. Inside the tie band the difference is noise, and
// picking the same seat every time would pile every session onto it. So a tie breaks by least
// recently picked, and this file is what remembers that.
//
// The ledger and its lock are shared with shells that still run the zsh picker, so the file format
// and the kind of lock are theirs: one `profile<TAB>epoch` line per seat, and an fcntl lock on a
// file beside it.
package ledger

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// Names of the ledger's files under the account root.
const (
	ledgerFileName = ".pick-ledger"
	lockFileName   = ".pick-ledger.lock"
)

// Permissions of what the ledger creates.
const (
	directoryMode = 0o755
	fileMode      = 0o644
)

const fieldSeparator = "\t"

// Ledger reads and writes the pick ledger under one account root.
type Ledger struct {
	// AccountRoot is the directory that holds the ledger, its lock and each seat's account
	// directory.
	AccountRoot string
}

// path is the ledger file.
func (l Ledger) path() string { return filepath.Join(l.AccountRoot, ledgerFileName) }

// lockPath is the file the lock is taken on.
func (l Ledger) lockPath() string { return filepath.Join(l.AccountRoot, lockFileName) }

// Read returns each seat's stamp as written. A ledger that is missing or unreadable is empty.
//
// A line is read the way the shell's `read` splits it on tabs: tabs at either end are dropped, the
// first field is the seat, and the rest of the line is the stamp. A line with either part missing is
// skipped, a later line for the same seat replaces an earlier one, and a last line with no newline
// is not read at all.
func (l Ledger) Read() map[string]string {
	stamps := map[string]string{}
	raw, err := os.ReadFile(l.path())
	if err != nil {
		return stamps
	}
	lines := bytes.Split(raw, []byte("\n"))
	// Whatever follows the last newline is an unterminated line, or nothing.
	for _, line := range lines[:len(lines)-1] {
		trimmed := strings.Trim(string(line), fieldSeparator)
		profile, rest, hasSeparator := strings.Cut(trimmed, fieldSeparator)
		stamp := strings.TrimLeft(rest, fieldSeparator)
		if !hasSeparator || profile == "" || stamp == "" {
			continue
		}
		stamps[profile] = stamp
	}
	return stamps
}

// StampOf is when a seat was last picked, as a number. A seat the ledger does not name was picked
// at 0, which is "never". A stamp that is not a whole number is 0 as well, which is how the shell
// reads a word.
func StampOf(stamps map[string]string, profile string) int64 {
	stamp, err := strconv.ParseInt(stamps[profile], 10, 64)
	if err != nil {
		return 0
	}
	return stamp
}

// Record writes that a seat was picked at nowEpoch, keeping every other seat's stamp.
//
// The file is replaced by renaming a temporary one, so a reader never sees half a ledger. Call it
// with the lock held: two writers without it each keep the other's seat at its old stamp.
func (l Ledger) Record(profile string, nowEpoch int64) error {
	if err := os.MkdirAll(l.AccountRoot, directoryMode); err != nil {
		return fmt.Errorf("creating the ledger's directory: %w", err)
	}
	stamps := l.Read()
	stamps[profile] = strconv.FormatInt(nowEpoch, 10)

	profiles := make([]string, 0, len(stamps))
	for name := range stamps {
		profiles = append(profiles, name)
	}
	sort.Strings(profiles)
	var content strings.Builder
	for _, name := range profiles {
		content.WriteString(name + fieldSeparator + stamps[name] + "\n")
	}

	temporaryName := fmt.Sprintf(".%s.%d", ledgerFileName, os.Getpid())
	temporaryPath := filepath.Join(l.AccountRoot, temporaryName)
	if err := os.WriteFile(temporaryPath, []byte(content.String()), fileMode); err != nil {
		_ = os.Remove(temporaryPath)
		return fmt.Errorf("writing the ledger: %w", err)
	}
	if err := os.Rename(temporaryPath, l.path()); err != nil {
		_ = os.Remove(temporaryPath)
		return fmt.Errorf("replacing the ledger: %w", err)
	}
	return nil
}
