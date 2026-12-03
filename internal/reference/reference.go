// Package reference runs today's zsh picker against a throwaway HOME, so a test can put the Go
// answer beside the answer it has to match.
//
// It is test support. Nothing in it runs unless SEAT_USHER_REFERENCE_DOTFILES names a dotfiles
// checkout that holds the picker; without it every caller's test skips, so the suite needs neither
// zsh nor the dotfiles. The picker is only ever read and run: its HOME is a temporary directory, and
// nothing under the real one is written.
package reference

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// DotfilesVariable names the environment variable that turns the side-by-side tests on.
const DotfilesVariable = "SEAT_USHER_REFERENCE_DOTFILES"

// FixtureTimeZone is the zone every reference run uses. It is deliberately not UTC: an instant parser
// that ignores the zone is indistinguishable from a correct one on a UTC machine. `XXX-3` is the POSIX
// spelling of UTC+3 and needs no tzdata.
const FixtureTimeZone = "XXX-3"

// Paths inside a fixture HOME, relative to it.
const (
	clauthRootPath    = ".clauth"
	accountRootPath   = ".local/state/claude-account-dirs"
	pickerFunctions   = "zsh/zshrc.herdr"
	absentTenantsFile = "/nonexistent"
)

// zshRunLimit is how long one reference run may take before it is killed. A run sources one file and
// calls a few functions; a healthy one takes well under a second.
var zshRunLimit = 30 * time.Second

// pipeCloseDelay is how long a finished run's pipes stay open for a child that still holds them.
const pipeCloseDelay = 2 * time.Second

// fixtureDirectoryMode and fixtureFileMode are the permissions of everything a fixture creates.
const (
	fixtureDirectoryMode = 0o755
	fixtureFileMode      = 0o644
)

// Dotfiles returns the dotfiles root the side-by-side tests compare against. It skips the calling
// test when none is named, or when the named one has no picker or the machine has no zsh or jq.
func Dotfiles(t *testing.T) string {
	t.Helper()
	root := os.Getenv(DotfilesVariable)
	if root == "" {
		t.Skipf("%s is not set: no reference picker to compare with", DotfilesVariable)
	}
	functionsFile := filepath.Join(root, pickerFunctions)
	if _, err := os.Stat(functionsFile); err != nil {
		t.Skipf("%s holds no picker at %s: %v", DotfilesVariable, functionsFile, err)
	}
	for _, tool := range []string{"zsh", "jq"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("the reference picker needs %s, which is not on PATH", tool)
		}
	}
	return root
}

// Zsh returns the zsh to run, for a test that needs a shell and not the picker. It skips the calling
// test when the side-by-side tests are off: one switch turns on everything that starts a shell.
func Zsh(t *testing.T) string {
	t.Helper()
	if os.Getenv(DotfilesVariable) == "" {
		t.Skipf("%s is not set: the tests that start a zsh are off", DotfilesVariable)
	}
	zsh, err := exec.LookPath("zsh")
	if err != nil {
		t.Skipf("zsh is not on PATH: %v", err)
	}
	return zsh
}

// Home is a throwaway HOME directory holding the files a picker reads.
type Home struct {
	// Dir is the directory itself.
	Dir string
}

// NewHome makes an empty fixture HOME with the directories clauth and the picker expect. It is
// removed when the test ends.
func NewHome(t *testing.T) *Home {
	t.Helper()
	home := &Home{Dir: t.TempDir()}
	for _, directory := range []string{
		filepath.Join(clauthRootPath, "profiles"),
		accountRootPath,
	} {
		if err := os.MkdirAll(filepath.Join(home.Dir, directory), fixtureDirectoryMode); err != nil {
			t.Fatalf("creating fixture directory %s: %v", directory, err)
		}
	}
	return home
}

// ClauthRoot is the fixture's clauth directory.
func (h *Home) ClauthRoot() string { return filepath.Join(h.Dir, clauthRootPath) }

// AccountRoot is the fixture's directory of per-seat account directories, holders and the ledger.
func (h *Home) AccountRoot() string { return filepath.Join(h.Dir, accountRootPath) }

// ProfileDir is the fixture's clauth directory for one seat.
func (h *Home) ProfileDir(profile string) string {
	return filepath.Join(h.ClauthRoot(), "profiles", profile)
}

// NoUsageCache is the usage-cache body that tells AddProfile to write no cache file.
const NoUsageCache = ""

// AddProfile registers a seat with an empty credential file and the given usage cache. Pass
// NoUsageCache for a seat that has never been measured.
func (h *Home) AddProfile(t *testing.T, profile, usageCache string) {
	t.Helper()
	h.WriteFile(t, filepath.Join(clauthRootPath, "profiles", profile, "credentials.json"), "")
	if usageCache != NoUsageCache {
		h.WriteFile(t, filepath.Join(clauthRootPath, "profiles", profile, "usage_cache.json"), usageCache+"\n")
	}
}

// WriteFile writes one file under the fixture HOME, creating its directory.
func (h *Home) WriteFile(t *testing.T, relativePath, content string) {
	t.Helper()
	path := filepath.Join(h.Dir, relativePath)
	if err := os.MkdirAll(filepath.Dir(path), fixtureDirectoryMode); err != nil {
		t.Fatalf("creating the directory of %s: %v", relativePath, err)
	}
	if err := os.WriteFile(path, []byte(content), fixtureFileMode); err != nil {
		t.Fatalf("writing %s: %v", relativePath, err)
	}
}

// SetModified sets the modification time of one file under the fixture HOME.
func (h *Home) SetModified(t *testing.T, relativePath string, modified time.Time) {
	t.Helper()
	path := filepath.Join(h.Dir, relativePath)
	if err := os.Chtimes(path, modified, modified); err != nil {
		t.Fatalf("setting the modification time of %s: %v", relativePath, err)
	}
}

// Answer is what one reference run printed, with the two clock readings that bracket it.
type Answer struct {
	// Stdout is the run's standard output, without its final newline.
	Stdout string
	// NotBefore and NotAfter are epoch seconds read just before the run started and just after it
	// ended. The picker read its own clock somewhere between them.
	NotBefore, NotAfter int64
}

// Lines splits the answer into its lines.
func (a Answer) Lines() []string {
	if a.Stdout == "" {
		return nil
	}
	return strings.Split(a.Stdout, "\n")
}

// RunFunctions sources the picker's functions with HOME set to the fixture and runs snippet in the
// same shell. The snippet is zsh; whatever it prints is the answer.
//
// The shell starts from an empty environment, reads no startup file, and is told the tenant table
// does not exist, exactly as the picker's own test table runs its function-level rows.
func (h *Home) RunFunctions(t *testing.T, dotfiles, snippet string) Answer {
	t.Helper()
	functionsFile := filepath.Join(dotfiles, pickerFunctions)
	script := strings.Join([]string{
		"source " + shellQuote(functionsFile) + " >/dev/null 2>&1",
		snippet,
	}, "\n")

	ctx, cancel := context.WithTimeout(context.Background(), zshRunLimit)
	defer cancel()
	command := exec.CommandContext(ctx, "zsh", "-f", "-c", script)
	command.Env = []string{
		"HOME=" + h.Dir,
		"PATH=" + os.Getenv("PATH"),
		"TZ=" + FixtureTimeZone,
		"CLAUDE_TENANTS_FILE=" + absentTenantsFile,
		"CLAUDE_PICK_SOURCING=1",
	}
	command.Dir = h.Dir
	command.WaitDelay = pipeCloseDelay
	var stdout, stderr bytes.Buffer
	command.Stdout = &stdout
	command.Stderr = &stderr

	notBefore := time.Now().Unix()
	err := command.Run()
	notAfter := time.Now().Unix()
	if ctx.Err() != nil {
		t.Fatalf("the reference picker gave no answer within %s", zshRunLimit)
	}
	var exitError *exec.ExitError
	if err != nil && !errors.As(err, &exitError) {
		t.Fatalf("starting the reference picker: %v", err)
	}
	return Answer{
		Stdout:    strings.TrimSuffix(stdout.String(), "\n"),
		NotBefore: notBefore,
		NotAfter:  notAfter,
	}
}

// shellQuote wraps text in single quotes for zsh.
func shellQuote(text string) string {
	return "'" + strings.ReplaceAll(text, "'", `'\''`) + "'"
}

// Quote is shellQuote for callers that build a snippet.
func Quote(text string) string { return shellQuote(text) }
