package holders

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/ZviBaratz/seat-usher/internal/clauthstore"
	"github.com/ZviBaratz/seat-usher/internal/reference"
)

// deadProcessID is a process id above the kernel's default ceiling of 4194304, so nothing has it.
const deadProcessID = "9999999"

// liveSessionsDirectory is clauth's directory of live-session files, under its root.
const liveSessionsDirectory = "live_sessions"

// fixtureDirectoryMode is the mode of a directory a test creates by hand.
const fixtureDirectoryMode = 0o755

// counterFor counts holders in a fixture, reading the live sessions it holds now.
func counterFor(home *reference.Home, buckets ...[]string) Counter {
	store := clauthstore.Store{Root: home.ClauthRoot()}
	return Counter{AccountRoot: home.AccountRoot(), LiveSessions: store.ReadLiveSessions(), Buckets: buckets}
}

// holderFile is the path of one pidfile, relative to the fixture HOME.
func holderFile(home *reference.Home, profile, pid string) string {
	absolute := filepath.Join(home.AccountRoot(), profile, holdersDirectory, pid)
	relative, err := filepath.Rel(home.Dir, absolute)
	if err != nil {
		panic(fmt.Sprintf("the account root is not under the fixture HOME: %v", err))
	}
	return relative
}

// liveSessionFile is the path of one of clauth's live-session files, relative to the fixture HOME.
func liveSessionFile(name string) string {
	return filepath.Join(".clauth", liveSessionsDirectory, name)
}

// wantCount fails the test when a seat's holder count is not the one expected.
func wantCount(t *testing.T, what string, got, want int64) {
	t.Helper()
	if got != want {
		t.Errorf("%s: holders = %d, want %d", what, got, want)
	}
}

// The table's "holders" rows about the two launch paths. A pidfile sees only a launch through the
// picker's own callers, and a `clauth start` session appears only in clauth's live sessions.
// Neither side alone counts both, and a count that misses one hands the next session the busiest
// seat.
func TestCountSumsPidfilesAndLiveSessions(t *testing.T) {
	ownPID := strconv.Itoa(os.Getpid())
	home := reference.NewHome(t)
	home.WriteFile(t, holderFile(home, "a1", ownPID), "")
	wantCount(t, "a pidfile alone counts", counterFor(home).Count("a1"), 1)

	home.WriteFile(t, liveSessionFile("s1.json"), fmt.Sprintf(`{"pid":%s,"start_profile":"a1"}`+"\n", ownPID))
	wantCount(t, "a pidfile and a live session are summed", counterFor(home).Count("a1"), 2)

	deadSession := liveSessionFile("dead.json")
	home.WriteFile(t, deadSession, fmt.Sprintf(`{"pid":%s,"start_profile":"a1"}`+"\n", deadProcessID))
	wantCount(t, "a dead live-session pid is not counted", counterFor(home).Count("a1"), 2)
	// clauth owns those files. Pruning them from here would race its writer.
	if _, err := os.Stat(filepath.Join(home.Dir, deadSession)); err != nil {
		t.Errorf("the dead live-session file was removed, and it is clauth's to remove: %v", err)
	}
}

// A session started with a fallback moves between seats, and start_profile is where it began.
func TestCountFollowsTheSeatASessionIsOnNow(t *testing.T) {
	home := reference.NewHome(t)
	home.WriteFile(t, liveSessionFile("s.json"),
		fmt.Sprintf(`{"pid":%d,"start_profile":"a1","current_member":"b2"}`+"\n", os.Getpid()))
	counter := counterFor(home)
	wantCount(t, "current_member wins over start_profile", counter.Count("b2"), 1)
	wantCount(t, "the start profile is not counted", counter.Count("a1"), 0)
}

// A dead pidfile is this layer's own, so it is pruned as it is counted.
func TestCountPrunesADeadPidfile(t *testing.T) {
	home := reference.NewHome(t)
	deadHolder := holderFile(home, "a1", deadProcessID)
	home.WriteFile(t, deadHolder, "")
	wantCount(t, "a dead pidfile is not counted", counterFor(home).Count("a1"), 0)
	if _, err := os.Stat(filepath.Join(home.Dir, deadHolder)); !os.IsNotExist(err) {
		t.Errorf("the dead pidfile is still there (stat error: %v), want it removed", err)
	}
}

// The table's "buckets" rows: seats that share one upstream limit share their holders.
func TestCountSumsABucket(t *testing.T) {
	ownPID := strconv.Itoa(os.Getpid())
	home := reference.NewHome(t)
	home.WriteFile(t, holderFile(home, "a1", ownPID), "")
	home.WriteFile(t, holderFile(home, "b2", ownPID), "")
	bucket := []string{"a1", "b2"}

	wantCount(t, "without a bucket each seat counts only its own", counterFor(home).Count("a1"), 1)
	wantCount(t, "bucket members are summed", counterFor(home, bucket).Count("a1"), 2)
	wantCount(t, "for every member of the bucket", counterFor(home, bucket).Count("b2"), 2)
	wantCount(t, "an unrelated seat is untouched by it", counterFor(home, bucket).Count("c3"), 0)
}

// An empty live-sessions directory is an ordinary resting state, and so is no state at all.
func TestCountIsZeroWithNothingToCount(t *testing.T) {
	home := reference.NewHome(t)
	wantCount(t, "no holders anywhere", counterFor(home).Count("a1"), 0)
	if err := os.MkdirAll(filepath.Join(home.ClauthRoot(), liveSessionsDirectory), fixtureDirectoryMode); err != nil {
		t.Fatalf("creating the live-sessions directory: %v", err)
	}
	wantCount(t, "an empty live-sessions directory", counterFor(home).Count("a1"), 0)
}

// What `kill -0` accepts as a process to signal, measured on the zsh picker 2026-12-03.
func TestProcessIsAliveReadsAPidAsTheShellDoes(t *testing.T) {
	ownPID := strconv.Itoa(os.Getpid())
	rows := []struct {
		name    string
		pidText string
		want    bool
	}{
		{"this process", ownPID, true},
		{"a leading zero", "0" + ownPID, true},
		{"zero is this process's own group", "0", true},
		{"a plus sign is not a pid", "+" + ownPID, false},
		{"a fraction is not a pid", ownPID + ".0", false},
		{"a word is not a pid", "true", false},
		{"nothing is not a pid", "", false},
		{"a pid nothing has", deadProcessID, false},
		// The shell truncates such a number and signals whatever id is left; docs/parity.md records it.
		{"more digits than a process id has", "99999999999999999999", false},
		{"init cannot be signalled by an ordinary user", "1", os.Geteuid() == 0},
	}
	for _, row := range rows {
		if got := ProcessIsAlive(row.pidText); got != row.want {
			t.Errorf("%s: ProcessIsAlive(%q) = %t, want %t", row.name, row.pidText, got, row.want)
		}
	}
}
