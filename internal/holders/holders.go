// Package holders counts the sessions already running on a seat.
//
// Two sources say a session holds a seat. A launcher drops a file named after its process id under
// the seat's `holders` directory, and clauth records the sessions it started itself. A session
// counts while its process is alive.
package holders

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"github.com/ZviBaratz/seat-usher/internal/clauthstore"
)

// holdersDirectory is the directory under a seat's account directory that holds its pidfiles.
const holdersDirectory = "holders"

// Counter counts holders for the seats of one pick.
type Counter struct {
	// AccountRoot is the directory that holds each seat's account directory.
	AccountRoot string
	// LiveSessions are the sessions clauth has recorded, read once for the pick.
	LiveSessions []clauthstore.LiveSession
	// Buckets are groups of seats that share one upstream limit. A seat in a group carries the
	// holders of every seat in it.
	Buckets [][]string
	// IsAlive reports whether a process can be signalled. Nil means ProcessIsAlive.
	IsAlive func(pidText string) bool
}

// Count is the number of live sessions on the seat's bucket: the seat itself when no bucket names
// it, and otherwise every seat of the first bucket that does.
func (c Counter) Count(profile string) int64 {
	bucket := []string{profile}
	for _, group := range c.Buckets {
		if contains(group, profile) {
			bucket = group
			break
		}
	}
	var total int64
	for _, member := range bucket {
		total += c.countOne(member)
	}
	return total
}

// countOne is the number of live sessions on one seat. A pidfile whose process is gone is removed,
// which is the picker's own housekeeping: nothing else ever clears a holder that was killed.
func (c Counter) countOne(profile string) int64 {
	isAlive := c.IsAlive
	if isAlive == nil {
		isAlive = ProcessIsAlive
	}
	var live int64
	directory := filepath.Join(c.AccountRoot, profile, holdersDirectory)
	entries, err := os.ReadDir(directory)
	if err == nil {
		for _, entry := range entries {
			name := entry.Name()
			// Plain files only, and never a name that starts with a dot, as the picker's glob.
			if !entry.Type().IsRegular() || strings.HasPrefix(name, ".") {
				continue
			}
			if isAlive(name) {
				live++
				continue
			}
			// Best effort: a pidfile that cannot be removed is counted dead again next time.
			_ = os.Remove(filepath.Join(directory, name))
		}
	}
	for _, session := range c.LiveSessions {
		if session.Profile == profile && session.PIDText != "" && isAlive(session.PIDText) {
			live++
		}
	}
	return live
}

// ProcessIsAlive reports whether the process named by pidText can be signalled by this user, which
// is the shell's `kill -0`. Text that is not a process id names no process. A process owned by
// someone else does not count: the signal is refused, and so the picker reads it as gone.
func ProcessIsAlive(pidText string) bool {
	digits := strings.TrimPrefix(pidText, "-")
	if digits == "" {
		return false
	}
	for i := 0; i < len(digits); i++ {
		if digits[i] < '0' || digits[i] > '9' {
			return false
		}
	}
	pid, err := strconv.Atoi(pidText)
	if err != nil {
		return false
	}
	return syscall.Kill(pid, 0) == nil
}

// contains reports whether names holds name.
func contains(names []string, name string) bool {
	for _, candidate := range names {
		if candidate == name {
			return true
		}
	}
	return false
}
