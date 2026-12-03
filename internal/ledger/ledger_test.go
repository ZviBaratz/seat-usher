package ledger_test

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/ZviBaratz/seat-usher/internal/ledger"
	"github.com/ZviBaratz/seat-usher/internal/locktest"
)

// Names of the ledger's files, as the zsh picker and this program both know them.
const (
	ledgerFile = ".pick-ledger"
	lockFile   = ".pick-ledger.lock"
)

// Moments two picks are recorded at.
const (
	firstPickEpoch  = 1_800_000_000
	secondPickEpoch = 1_800_000_060
)

// How long a test waits for a lock it expects to get, and for one it expects to be refused.
const (
	uncontendedWait = time.Second
	contendedWait   = 150 * time.Millisecond
	// contendedCeiling is how long a refused lock may take before the test calls it a hang.
	contendedCeiling = 5 * time.Second
	// endlessWait is any negative wait: one that has no end.
	endlessWait = -time.Second
	// stillWaitingAfter is how long an endless wait is watched before the test believes it is one.
	stillWaitingAfter = 300 * time.Millisecond
)

const fixtureFileMode = 0o644

// TestMain lets this test binary stand in for a second process that holds the lock.
func TestMain(m *testing.M) {
	locktest.HoldIfAsked()
	os.Exit(m.Run())
}

// inodeOf is the inode of the ledger file.
func inodeOf(t *testing.T, accountRoot string) uint64 {
	t.Helper()
	info, err := os.Stat(filepath.Join(accountRoot, ledgerFile))
	if err != nil {
		t.Fatalf("the ledger is not there: %v", err)
	}
	status, isUnixStatus := info.Sys().(*syscall.Stat_t)
	if !isUnixStatus {
		t.Skip("this system does not report inodes")
	}
	return status.Ino
}

// The table's rows about the ledger as a file.
func TestRecordKeepsEverySeatAndReplacesTheFileWhole(t *testing.T) {
	accountRoot := filepath.Join(t.TempDir(), "accounts")
	book := ledger.Ledger{AccountRoot: accountRoot}

	if err := book.Record("a1", firstPickEpoch); err != nil {
		t.Fatalf("recording the first pick: %v", err)
	}
	stamps := book.Read()
	if got := ledger.StampOf(stamps, "a1"); got != firstPickEpoch {
		t.Errorf("the ledger records the pick: a1 is stamped %d, want %d", got, firstPickEpoch)
	}
	firstInode := inodeOf(t, accountRoot)

	if err := book.Record("b2", secondPickEpoch); err != nil {
		t.Fatalf("recording the second pick: %v", err)
	}
	stamps = book.Read()
	if len(stamps) != 2 || ledger.StampOf(stamps, "a1") != firstPickEpoch || ledger.StampOf(stamps, "b2") != secondPickEpoch {
		t.Errorf("a second pick does not lose the first: the ledger holds %v", stamps)
	}
	// A reader must never see half a ledger, so the file is replaced and never truncated in place.
	if secondInode := inodeOf(t, accountRoot); secondInode == firstInode {
		t.Errorf("the ledger kept inode %d across a write, want a new file renamed into place", firstInode)
	}
}

// How a ledger line is read: the way the shell's `read` splits it on tabs.
func TestReadSplitsALineAsTheShellDoes(t *testing.T) {
	accountRoot := t.TempDir()
	content := "a1\t100\n" +
		"\tb2\t\t200\t\n" + // tabs at either end are dropped, and a run of them is one separator
		"c3\t300\textra\n" + // the stamp is the rest of the line
		"lonely\n" + // no stamp
		"\t\n" + // nothing at all
		"a1\t150\n" + // a later line replaces an earlier one
		"d4\t400" // no newline, so the shell never reads it
	if err := os.WriteFile(filepath.Join(accountRoot, ledgerFile), []byte(content), fixtureFileMode); err != nil {
		t.Fatalf("writing the ledger: %v", err)
	}
	stamps := ledger.Ledger{AccountRoot: accountRoot}.Read()
	want := map[string]string{"a1": "150", "b2": "200", "c3": "300\textra"}
	if len(stamps) != len(want) {
		t.Errorf("the ledger reads as %v, want %v", stamps, want)
	}
	for profile, stamp := range want {
		if stamps[profile] != stamp {
			t.Errorf("%s is stamped %q, want %q", profile, stamps[profile], stamp)
		}
	}
	if got := ledger.StampOf(stamps, "c3"); got != 0 {
		t.Errorf("a stamp that is not a whole number reads as %d, want 0", got)
	}
	if got := ledger.StampOf(stamps, "never-picked"); got != 0 {
		t.Errorf("a seat the ledger does not name reads as %d, want 0", got)
	}
}

// The table's "the lock is actually TAKEN" rows. A lock file that nothing creates is a lock that is
// never once acquired, and a truncating create would clear a lock file another process is holding.
func TestLockCreatesItsFileAndNeverTruncatesIt(t *testing.T) {
	accountRoot := filepath.Join(t.TempDir(), "not-yet-there")
	book := ledger.Ledger{AccountRoot: accountRoot}
	held, err := book.Lock(uncontendedWait)
	if err != nil {
		t.Fatalf("an uncontended lock on a fresh machine was not taken: %v", err)
	}
	held.Release()
	lockPath := filepath.Join(accountRoot, lockFile)
	if _, err := os.Stat(lockPath); err != nil {
		t.Errorf("the lock file was not created: %v", err)
	}

	const sentinel = "sentinel\n"
	if err := os.WriteFile(lockPath, []byte(sentinel), fixtureFileMode); err != nil {
		t.Fatalf("writing the lock file: %v", err)
	}
	held, err = book.Lock(uncontendedWait)
	if err != nil {
		t.Fatalf("taking the lock on an existing file: %v", err)
	}
	held.Release()
	content, err := os.ReadFile(lockPath)
	if err != nil || string(content) != sentinel {
		t.Errorf("the lock file reads %q (error %v) after a lock, want it left as %q", content, err, sentinel)
	}
}

// The table's row "a held lock does not block the pick past the timeout". A stuck lock must never
// block a launch: the worst case of going on unlocked is two sessions on one seat, and the worst
// case of blocking is that nothing starts.
func TestLockGivesUpWhenAnotherProcessHoldsIt(t *testing.T) {
	accountRoot := t.TempDir()
	book := ledger.Ledger{AccountRoot: accountRoot}
	release := locktest.HoldInAnotherProcess(t, accountRoot)

	started := time.Now()
	held, err := book.Lock(contendedWait)
	waited := time.Since(started)
	if !errors.Is(err, ledger.ErrLockBusy) {
		held.Release()
		t.Fatalf("locking a ledger another process holds returned %v, want ErrLockBusy", err)
	}
	if waited < contendedWait || waited > contendedCeiling {
		t.Errorf("the refused lock took %s, want at least the %s asked for and no hang", waited, contendedWait)
	}

	release()
	held, err = book.Lock(uncontendedWait)
	if err != nil {
		t.Fatalf("the lock was not free after its holder let go: %v", err)
	}
	held.Release()
}

// Kept because it is today's behaviour: the picker hands `CLAUDE_PICK_LOCK_WAIT` to the shell's lock
// unchecked, and the shell reads a negative timeout as "wait until the holder lets go" (measured on
// zsh 2026-12-04). Clamping it to zero would turn that wait into an unlocked pick.
func TestLockWaitsWithoutEndWhenTheWaitIsNegative(t *testing.T) {
	accountRoot := t.TempDir()
	book := ledger.Ledger{AccountRoot: accountRoot}
	release := locktest.HoldInAnotherProcess(t, accountRoot)

	type attempt struct {
		held *ledger.Held
		err  error
	}
	finished := make(chan attempt, 1)
	go func() {
		held, err := book.Lock(endlessWait)
		finished <- attempt{held, err}
	}()

	select {
	case early := <-finished:
		early.held.Release()
		release()
		t.Fatalf("an endless wait on a held lock returned early with error %v", early.err)
	case <-time.After(stillWaitingAfter):
	}

	release()
	select {
	case late := <-finished:
		if late.err != nil {
			t.Fatalf("the lock was not taken once its holder let go: %v", late.err)
		}
		late.held.Release()
	case <-time.After(contendedCeiling):
		t.Fatalf("the lock was still not taken %s after its holder let go", contendedCeiling)
	}
}

// A nil lock is what a pick holds after a refused one, and releasing it must be safe.
func TestReleasingNoLockIsSafe(t *testing.T) {
	var held *ledger.Held
	held.Release()
}
