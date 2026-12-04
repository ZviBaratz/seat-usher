// Command seat-usher answers two questions about a pool of Claude seats: which seat a session
// should use, and whether a headless lane may start on a seat.
package main

import (
	"os"
	"path/filepath"
	"time"

	"github.com/ZviBaratz/seat-usher/internal/cli"
)

// main runs the command once on this process's arguments, streams, environment and clock.
func main() {
	started := time.Now()
	// A working directory that cannot be read is an empty one: a pick with no `--dir` is then
	// routed for no directory, which matches no path route and falls to the table's default.
	workingDirectory, _ := os.Getwd()
	os.Exit(cli.Run(os.Args[1:], cli.System{
		Stdin:            os.Stdin,
		Stdout:           os.Stdout,
		Stderr:           os.Stderr,
		Lookup:           os.LookupEnv,
		Now:              func() int64 { return time.Now().Unix() },
		WorkingDirectory: workingDirectory,
		Program:          filepath.Base(os.Args[0]),
		Elapsed:          func() time.Duration { return time.Since(started) },
	}))
}
