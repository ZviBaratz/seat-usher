package ledger

import (
	"errors"
	"fmt"
	"io"
	"os"
	"syscall"
	"time"
)

// lockPollInterval is how often a waiting pick tries the lock again.
const lockPollInterval = 25 * time.Millisecond

// ErrLockBusy means the lock was still held by another process when the wait ran out.
var ErrLockBusy = errors.New("the pick ledger lock is held by another process")

// Held is a ledger lock this process holds.
type Held struct {
	file *os.File
}

// Release gives the lock up.
func (h *Held) Release() {
	if h == nil || h.file == nil {
		return
	}
	// Closing the file releases an fcntl lock, so a failure here leaves nothing held.
	_ = h.file.Close()
	h.file = nil
}

// Lock takes the ledger lock, waiting up to wait for another holder to let go. A wait of zero is one
// try, and a negative wait has no end: it is how `zsystem flock -t` reads a negative timeout, and
// the picker hands it the knob unchecked.
//
// The lock is an fcntl write lock on the whole lock file, the kind zsh's `zsystem flock` takes, so
// this program and a shell that still runs the zsh picker exclude each other. It returns ErrLockBusy
// when the wait runs out, and another error when the lock file cannot be opened at all. The caller
// decides what an unlocked pick is worth; the picker goes on and warns.
func (l Ledger) Lock(wait time.Duration) (*Held, error) {
	if err := os.MkdirAll(l.AccountRoot, directoryMode); err != nil {
		return nil, fmt.Errorf("creating the ledger's directory: %w", err)
	}
	file, err := os.OpenFile(l.lockPath(), os.O_RDWR|os.O_CREATE, fileMode)
	if err != nil {
		return nil, fmt.Errorf("opening the ledger lock: %w", err)
	}
	wholeFile := syscall.Flock_t{Type: syscall.F_WRLCK, Whence: io.SeekStart}
	deadline := time.Now().Add(wait)
	for {
		err := syscall.FcntlFlock(file.Fd(), syscall.F_SETLK, &wholeFile)
		if err == nil {
			return &Held{file: file}, nil
		}
		isHeldElsewhere := errors.Is(err, syscall.EAGAIN) || errors.Is(err, syscall.EACCES)
		if !isHeldElsewhere && !errors.Is(err, syscall.EINTR) {
			_ = file.Close()
			return nil, fmt.Errorf("locking the ledger: %w", err)
		}
		hasDeadline := wait >= 0
		if hasDeadline && !time.Now().Before(deadline) {
			_ = file.Close()
			return nil, ErrLockBusy
		}
		time.Sleep(lockPollInterval)
	}
}
