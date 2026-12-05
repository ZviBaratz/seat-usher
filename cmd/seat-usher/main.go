// Command seat-usher answers two questions about a pool of Claude seats: which seat a session
// should use, and whether a headless lane may start on a seat.
package main

import (
	"os"
	"path/filepath"
	"runtime/debug"
	"time"

	"github.com/ZviBaratz/seat-usher/internal/cli"
)

// workingDirectoryVariable is where a shell keeps the directory it is in for the programs it
// starts.
const workingDirectoryVariable = "PWD"

// startDirectory is the directory the command was started in.
//
// A directory that has been removed since can no longer be read. The shell's own record of it is
// then used, which is what the picker routes for: a pick with no `--dir` is routed for a
// directory that does not exist, and where a pool table is given git says so by name.
func startDirectory(readWorkingDirectory func() (string, error), lookup func(string) (string, bool)) string {
	if directory, err := readWorkingDirectory(); err == nil {
		return directory
	}
	recorded, _ := lookup(workingDirectoryVariable)
	return recorded
}

// buildVersion is the version the Go toolchain recorded for this build: the release's tag when the
// program was installed at one, and a pseudo-version or the toolchain's own word for none when it
// was built from a checkout. It is empty for a build that carries no record at all.
func buildVersion(readBuildInfo func() (*debug.BuildInfo, bool)) string {
	buildInfo, isRecorded := readBuildInfo()
	if !isRecorded {
		return ""
	}
	return buildInfo.Main.Version
}

// main runs the command once on this process's arguments, streams, environment and clock.
func main() {
	started := time.Now()
	workingDirectory := startDirectory(os.Getwd, os.LookupEnv)
	os.Exit(cli.Run(os.Args[1:], cli.System{
		Stdin:            os.Stdin,
		Stdout:           os.Stdout,
		Stderr:           os.Stderr,
		Lookup:           os.LookupEnv,
		Now:              func() int64 { return time.Now().Unix() },
		WorkingDirectory: workingDirectory,
		Program:          filepath.Base(os.Args[0]),
		Elapsed:          func() time.Duration { return time.Since(started) },
		Version:          buildVersion(debug.ReadBuildInfo),
	}))
}
