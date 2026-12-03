package ledger_test

import (
	"bufio"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ZviBaratz/seat-usher/internal/ledger"
	"github.com/ZviBaratz/seat-usher/internal/reference"
)

// shellLifetime is how long a zsh started by these tests may live before it is killed.
const shellLifetime = 30 * time.Second

// What the zsh snippets print.
const (
	shellHeld  = "held"
	shellTaken = "taken"
	shellBusy  = "busy"
)

// holdLockInZsh is a zsh that takes the lock the way the picker does, says so, and keeps it until
// its standard input closes. `zsystem flock` opens the file without creating it.
const holdLockInZsh = `zmodload zsh/system || exit 3
zsystem flock -f lock_fd "$1" || exit 4
print -r -- held
read -r unused
exit 0`

// tryLockInZsh is a zsh that asks for the lock as the picker does, with a one-second wait, and
// prints whether it got it.
const tryLockInZsh = `zmodload zsh/system || exit 3
if zsystem flock -t 1 -f lock_fd "$1" 2>/dev/null; then print -r -- taken; else print -r -- busy; fi`

// lockFileIn creates the lock file under an account root and returns its path.
func lockFileIn(t *testing.T, accountRoot string) string {
	t.Helper()
	lockPath := filepath.Join(accountRoot, lockFile)
	if err := os.WriteFile(lockPath, nil, fixtureFileMode); err != nil {
		t.Fatalf("creating the lock file: %v", err)
	}
	return lockPath
}

// A shell that still runs the zsh picker and this program must keep each other out of the ledger:
// the two will run side by side on one machine while callers move over.
func TestAZshPickerHoldingTheLockKeepsThisProgramOut(t *testing.T) {
	zsh := reference.Zsh(t)
	accountRoot := t.TempDir()
	lockPath := lockFileIn(t, accountRoot)

	ctx, cancel := context.WithTimeout(context.Background(), shellLifetime)
	defer cancel()
	holder := exec.CommandContext(ctx, zsh, "-f", "-c", holdLockInZsh, "zsh", lockPath)
	stdin, err := holder.StdinPipe()
	if err != nil {
		t.Fatalf("opening the shell's input: %v", err)
	}
	stdout, err := holder.StdoutPipe()
	if err != nil {
		t.Fatalf("opening the shell's output: %v", err)
	}
	if err := holder.Start(); err != nil {
		t.Fatalf("starting zsh: %v", err)
	}
	defer func() {
		_ = stdin.Close()
		_ = holder.Wait()
	}()
	if firstLine, err := bufio.NewReader(stdout).ReadString('\n'); err != nil || strings.TrimSpace(firstLine) != shellHeld {
		t.Fatalf("zsh did not report the lock held: read %q, error %v", firstLine, err)
	}

	book := ledger.Ledger{AccountRoot: accountRoot}
	held, err := book.Lock(contendedWait)
	if !errors.Is(err, ledger.ErrLockBusy) {
		held.Release()
		t.Fatalf("locking a ledger a zsh holds returned %v, want ErrLockBusy", err)
	}

	if err := stdin.Close(); err != nil {
		t.Fatalf("closing the shell's input: %v", err)
	}
	if err := holder.Wait(); err != nil {
		t.Fatalf("the shell that held the lock ended badly: %v", err)
	}
	held, err = book.Lock(uncontendedWait)
	if err != nil {
		t.Fatalf("the lock was not free after the shell let go: %v", err)
	}
	held.Release()
}

// The other direction: while this program holds the lock, the zsh picker's own call is refused.
func TestThisProgramHoldingTheLockKeepsAZshPickerOut(t *testing.T) {
	zsh := reference.Zsh(t)
	accountRoot := t.TempDir()
	lockPath := lockFileIn(t, accountRoot)
	tryLock := func() string {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), shellLifetime)
		defer cancel()
		output, err := exec.CommandContext(ctx, zsh, "-f", "-c", tryLockInZsh, "zsh", lockPath).Output()
		if err != nil {
			t.Fatalf("running zsh: %v", err)
		}
		return strings.TrimSpace(string(output))
	}

	held, err := ledger.Ledger{AccountRoot: accountRoot}.Lock(uncontendedWait)
	if err != nil {
		t.Fatalf("taking the lock: %v", err)
	}
	if got := tryLock(); got != shellBusy {
		held.Release()
		t.Fatalf("with this program holding the lock, zsh's attempt printed %q, want %q", got, shellBusy)
	}
	held.Release()
	if got := tryLock(); got != shellTaken {
		t.Errorf("after this program let go, zsh's attempt printed %q, want %q", got, shellTaken)
	}
}
