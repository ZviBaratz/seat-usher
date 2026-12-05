package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ZviBaratz/seat-usher/internal/reference"
)

// sceneMoment is the second a scene's clock stands at unless a test moves it.
const sceneMoment = 1_800_000_000

// sceneCacheAgeSeconds is how long before the scene's moment its usage caches were written.
const sceneCacheAgeSeconds = 30

// scene is a fixture HOME, and what a run on it is given besides its arguments.
type scene struct {
	home *reference.Home
	// moment is the second the scene's clock stands at.
	moment int64
	// variables are the run's environment, and stdin its standard input.
	variables map[string]string
	stdin     string
	// clock, when set, is read in place of moment: a clock that moves while the run reads it.
	clock func() int64
	// elapsed is what the run's stopwatch reads, or nil for a run with none.
	elapsed func() time.Duration
	// gitRuns counts how many times a run asked git about a directory.
	gitRuns int
	// version is the version the scene's program was built at, or empty for a build with none.
	version string
}

// newScene makes an empty fixture whose runs read no real clock, no real load and no real git.
func newScene(t *testing.T) *scene {
	t.Helper()
	home := reference.NewHome(t)
	return &scene{home: home, moment: sceneMoment, variables: map[string]string{
		"HOME":                     home.Dir,
		"TZ":                       "UTC",
		"CLAUDE_ACCOUNT_DIRS_ROOT": home.AccountRoot(),
		"CLAUDE_PICK_PROC_ROOT":    home.MachineWithNoReadings(),
	}}
}

// addSeat registers a seat with a 5h window at the given utilization, measured half a minute ago.
func (s *scene) addSeat(t *testing.T, profile, fiveHourUtilization string) {
	t.Helper()
	cache := reference.TeamSeat{FiveHourUtilization: fiveHourUtilization, FetchedSecondsAgo: sceneCacheAgeSeconds}.Cache(s.moment)
	s.home.AddProfile(t, profile, cache)
	s.home.SetCacheAge(t, profile, s.moment, sceneCacheAgeSeconds)
}

// addBuilder writes an account-directory builder into the fixture and returns its path.
func (s *scene) addBuilder(t *testing.T, script string) string {
	t.Helper()
	s.home.WriteFile(t, sideBuilderPath, script)
	path := filepath.Join(s.home.Dir, sideBuilderPath)
	if err := os.Chmod(path, 0o755); err != nil {
		t.Fatalf("making the builder runnable: %v", err)
	}
	return path
}

// now reads the scene's clock.
func (s *scene) now() int64 {
	if s.clock != nil {
		return s.clock()
	}
	return s.moment
}

// run runs the command once on the scene.
func (s *scene) run(arguments ...string) ownAnswer {
	var stdout, stderr bytes.Buffer
	exitCode := Run(arguments, System{
		Stdin:  strings.NewReader(s.stdin),
		Stdout: &stdout,
		Stderr: &stderr,
		Lookup: func(name string) (string, bool) {
			value, isSet := s.variables[name]
			return value, isSet
		},
		Environment:      []string{},
		Now:              s.now,
		WorkingDirectory: s.home.Dir,
		Program:          "seat-usher",
		IsAlive:          func(string) bool { return false },
		Elapsed:          s.elapsed,
		Version:          s.version,
		Git: func(string, ...string) (string, int) {
			// No directory of a scene is a repository.
			s.gitRuns++
			return "", 1
		},
	})
	return ownAnswer{exitCode: exitCode, stdout: stdout.String(), stderr: stderr.String()}
}

// journalLines reads the scene's journal, a line an entry, from where a run keeps it by default.
func (s *scene) journalLines(t *testing.T) []string {
	t.Helper()
	return linesOf(t, filepath.Join(s.home.Dir, stateHomeBelowHome, journalBelowStateHome))
}

// linesOf reads a file's lines, and none for a file that does not exist.
func linesOf(t *testing.T, path string) []string {
	t.Helper()
	content, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatalf("reading %s: %v", path, err)
	}
	return strings.Split(strings.TrimSuffix(string(content), "\n"), "\n")
}
