// Package locktest lets a test hold the pick ledger's lock from a second process.
//
// The lock belongs to a process: one that asks again for a lock it already holds is simply given
// it. So a test of a contended lock needs a second process, and the test binary itself plays that
// part. A test package calls HoldIfAsked first thing in its TestMain, and HoldInAnotherProcess
// starts the same binary again with the request in its environment.
package locktest

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sync"
	"testing"
	"time"

	"github.com/ZviBaratz/seat-usher/internal/ledger"
)

// accountRootVariable names the environment variable that turns a test binary into a lock holder.
// Its value is the account root whose ledger lock to hold.
const accountRootVariable = "SEAT_USHER_TEST_HOLD_LEDGER_LOCK"

// heldLine is what the holder prints once it has the lock.
const heldLine = "held"

// How long the holder waits for the lock, and how long it may live before it is killed.
const (
	holderLockWait = 5 * time.Second
	holderLifetime = 60 * time.Second
)

// Exit codes of the holder process.
const (
	exitHeldAndReleased = 0
	exitCouldNotLock    = 1
)

// HoldIfAsked turns the calling process into a lock holder when its environment asks for one, and
// returns at once when it does not. As a holder it takes the lock, says so on standard output,
// keeps the lock until its standard input closes, and exits without returning.
func HoldIfAsked() {
	accountRoot := os.Getenv(accountRootVariable)
	if accountRoot == "" {
		return
	}
	held, err := ledger.Ledger{AccountRoot: accountRoot}.Lock(holderLockWait)
	if err != nil {
		fmt.Fprintf(os.Stderr, "the lock holder could not take the lock: %v\n", err)
		os.Exit(exitCouldNotLock)
	}
	fmt.Println(heldLine)
	// The parent closes this pipe when it is done; a parent that dies closes it too.
	_, _ = io.Copy(io.Discard, os.Stdin)
	held.Release()
	os.Exit(exitHeldAndReleased)
}

// HoldInAnotherProcess starts a second process that holds the ledger lock under accountRoot, and
// returns once that process has it. Calling release ends the holder and waits for it; the test's
// cleanup does the same if the test has not.
func HoldInAnotherProcess(t *testing.T, accountRoot string) (release func()) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), holderLifetime)
	holder := exec.CommandContext(ctx, os.Args[0])
	holder.Env = append(os.Environ(), accountRootVariable+"="+accountRoot)
	holder.Stderr = os.Stderr
	stdin, err := holder.StdinPipe()
	if err != nil {
		cancel()
		t.Fatalf("opening the lock holder's input: %v", err)
	}
	stdout, err := holder.StdoutPipe()
	if err != nil {
		cancel()
		t.Fatalf("opening the lock holder's output: %v", err)
	}
	if err := holder.Start(); err != nil {
		cancel()
		t.Fatalf("starting the lock holder: %v", err)
	}

	var once sync.Once
	release = func() {
		once.Do(func() {
			_ = stdin.Close()
			_ = holder.Wait()
			cancel()
		})
	}
	t.Cleanup(release)

	firstLine, err := bufio.NewReader(stdout).ReadString('\n')
	if err != nil || firstLine != heldLine+"\n" {
		release()
		t.Fatalf("the lock holder did not report the lock held: read %q, error %v", firstLine, err)
	}
	return release
}
