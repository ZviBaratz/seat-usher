// Package cli is seat-usher's command line: the flags, the exit codes and the order in which a run
// reads, decides and prints. It decides nothing itself. The pick is the policy package's, the gate
// the admitting package's, and every line printed the report package's.
package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/ZviBaratz/seat-usher/internal/clauthstore"
	"github.com/ZviBaratz/seat-usher/internal/machine"
	"github.com/ZviBaratz/seat-usher/internal/policy"
	"github.com/ZviBaratz/seat-usher/internal/report"
	"github.com/ZviBaratz/seat-usher/internal/tenants"
	"github.com/ZviBaratz/seat-usher/internal/tuning"
)

// ExitUsage is the exit code of a command that was called wrongly.
const ExitUsage = 64

// Where a run reads from when the caller does not say.
const (
	homeVariable        = "HOME"
	clauthRootBelowHome = "/.clauth"
)

// System is everything a run reads from and writes to besides its arguments.
type System struct {
	// Stdin is where the pool table is read from when the caller says so.
	Stdin io.Reader
	// Stdout takes the answer, and Stderr everything said about it.
	Stdout, Stderr io.Writer
	// Lookup reads the environment.
	Lookup tuning.Lookup
	// Environment is the environment handed to the account-directory builder and to git. Nil is
	// this process's own.
	Environment []string
	// Now reads the clock, in epoch seconds.
	Now func() int64
	// WorkingDirectory is the directory a pick is routed for when the caller names none.
	WorkingDirectory string
	// Program is the name the command was started under.
	Program string
	// IsAlive reports whether a process can be signalled. Nil asks the machine.
	IsAlive func(pidText string) bool
	// Elapsed reads how long the run has taken, for the journal. Nil leaves the time out.
	Elapsed func() time.Duration
	// Git asks git about a directory, to route it by its remotes. Nil starts the machine's git
	// with Environment.
	Git tenants.GitRunner
	// Version is the version this program was built at, or empty for a build that recorded none.
	Version string
}

// Run runs the command once and returns its exit code.
func Run(arguments []string, system System) int {
	invocation, err := Parse(arguments, system.Program)
	program := invocation.Program
	var usageError *UsageError
	if errors.As(err, &usageError) {
		say(system.Stderr, program+": "+usageError.Message+"\n"+usageText(program))
		return ExitUsage
	}
	if invocation.WantsHelp {
		say(system.Stdout, usageText(program))
		return policy.ExitPicked
	}
	if invocation.WantsVersion {
		say(system.Stdout, versionLine(system.Version))
		return policy.ExitPicked
	}
	// A run has one moment. Every age in the answer and the journal's stamp are read off the same
	// second, however long the account-directory builder takes.
	moment := system.Now()
	system.Now = func() int64 { return moment }
	if invocation.VerdictProfile != "" {
		return runVerdict(invocation, system)
	}

	outcome, rates, err := decide(invocation, system)
	var noCredential *policy.NoCredentialError
	if errors.As(err, &noCredential) {
		say(system.Stderr, program+": "+noCredential.Error()+"\n")
		journal(invocation, system, policy.ExitNoProfiles, nil, noCredential.Error())
		return policy.ExitNoProfiles
	}

	answer := report.Answer{Outcome: outcome, Model: invocation.Model, SaysFiveHourLimit: invocation.WantsFiveHourLimit}
	if invocation.HasGate {
		gate := &report.GateAnswer{Effort: invocation.Effort, EstimatedMinutes: invocation.EstimatedMinutes}
		knobs := tuning.GateFrom(system.Lookup, rates, invocation.Model, invocation.Effort)
		gate.Decision, gate.WasAsked = answer.Outcome.ApplyGate(tuning.WholeFrom(invocation.EstimatedMinutes), knobs)
		answer.Gate = gate
	}
	// The gate runs before the account directory is built: the builder reconciles the seat's
	// credential store as it goes, and a seat the gate refuses should leave nothing behind but the
	// answer. A caller that builds its own account directories asks for none: the pick is still a
	// real one, its ledger entry is written, and a builder named beside it is not run.
	wantsDirectory := !invocation.IsDryRun && !invocation.SkipsAccountDirectory
	if picked := answer.Outcome; picked.ExitCode == policy.ExitPicked && picked.Profile != "" && wantsDirectory {
		answer.ConfigDir = buildAccountDirectory(invocation.BuilderPath, picked.Profile, system.Environment)
		if answer.ConfigDir == "" {
			answer.Outcome.Warnings = append(answer.Outcome.Warnings,
				fmt.Sprintf("could not build an account dir for '%s' — config_dir is null on a successful pick", picked.Profile))
		}
	}
	printAnswer(invocation, system, answer)
	journal(invocation, system, answer.Outcome.ExitCode, &answer, "")
	return answer.Outcome.ExitCode
}

// journal writes the run's one line to the journal: what was asked, and the answer or the fault
// that ended the run before one.
func journal(invocation Invocation, system System, exitCode int, answer *report.Answer, fault string) {
	entry := report.JournalEntry{
		AtEpoch: system.Now(),
		Program: invocation.Program,
		Request: report.JournalRequest{
			Directory:        directoryOf(invocation, system),
			Tenant:           invocation.Tenant,
			Profile:          invocation.Profile,
			Model:            invocation.Model,
			Effort:           invocation.Effort,
			EstimatedMinutes: invocation.EstimatedMinutes,
			IsStrict:         invocation.IsStrict,
			IsForced:         invocation.IsForced,
			IsDryRun:         invocation.IsDryRun,
			HasGate:          invocation.HasGate,
			SkipsDirectory:   invocation.SkipsAccountDirectory,
		},
		ExitCode: exitCode,
		Answer:   answer,
		Fault:    fault,
	}
	if system.Elapsed != nil {
		entry.ElapsedMilliseconds, entry.HasElapsed = system.Elapsed().Milliseconds(), true
	}
	appendJournalLine(journalPath(system.Lookup), report.JournalLine(entry))
}

// directoryOf is the directory a pick is routed for: the one the caller named, or the one the
// command was started in.
func directoryOf(invocation Invocation, system System) string {
	if invocation.Directory != "" {
		return invocation.Directory
	}
	return system.WorkingDirectory
}

// decide makes the pick the caller asked for, and returns it with the pool table's rate table.
//
// It returns a NoCredentialError, and no pick, when the caller pinned a seat that has no
// credential file.
func decide(invocation Invocation, system System) (policy.Outcome, map[string]string, error) {
	home, _ := system.Lookup(homeVariable)
	environment := environmentOf(invocation, system)
	request := policy.Request{
		IsStrict: invocation.IsStrict,
		IsForced: invocation.IsForced,
		IsDryRun: invocation.IsDryRun,
		Model:    invocation.Model,
	}

	document, err := readPoolTable(invocation.PoolTablePath, system.Stdin)
	if err != nil {
		// A table that cannot be read is an unusable table: a fix in a file, and never "every
		// seat". The machine is still measured, as on every other exit.
		return policy.Outcome{
			ExitCode: policy.ExitBadTable,
			State:    policy.StateBadTable,
			Reason:   err.Error(),
			Skipped:  []string{err.Error()},
			Machine:  machine.ReadLoad(environment.ProcRoot),
		}, nil, nil
	}
	environment.Table = document.Table()

	if invocation.Profile != "" {
		// A pin skips the ranking entirely, and the tenant with it.
		outcome, err := policy.Pin(request, environment, invocation.Profile)
		return outcome, document.Rates, err
	}
	request.Tenant = tenants.Resolution{Tenant: invocation.Tenant}
	if resolution, wasResolved := document.CallerResolved(); invocation.Tenant == "" && wasResolved {
		// The caller resolved the directory with its own resolver. Its answer is taken whole, a
		// refusal included, and git is not asked a second time.
		request.Tenant = resolution
	} else if invocation.Tenant == "" {
		git := system.Git
		if git == nil {
			git = tenants.GitCommand(system.Environment)
		}
		request.Tenant = document.Resolve(directoryOf(invocation, system), home, func(directory string) tenants.Remotes {
			return tenants.ReadRemotes(directory, git)
		})
	}
	return policy.Pick(request, environment), document.Rates, nil
}

// environmentOf is what a decision reads from, apart from the pool table.
func environmentOf(invocation Invocation, system System) policy.Environment {
	home, _ := system.Lookup(homeVariable)
	return policy.Environment{
		Store:       clauthstore.Store{Root: home + clauthRootBelowHome},
		AccountRoot: tuning.AccountRoot(system.Lookup, home),
		ProcRoot:    tuning.ProcRoot(system.Lookup),
		Lookup:      system.Lookup,
		Now:         system.Now(),
		Zone:        zoneFrom(system.Lookup),
		IsAlive:     system.IsAlive,
		Program:     invocation.Program,
	}
}

// readPoolTable reads the pool table from where the caller said it is. No path is no table: the
// seats of a machine with one account.
func readPoolTable(path string, stdin io.Reader) (tenants.Document, error) {
	if path == "" {
		return tenants.Document{}, nil
	}
	var text []byte
	var err error
	if path == standardInput {
		text, err = io.ReadAll(stdin)
	} else {
		text, err = os.ReadFile(path)
	}
	if err != nil {
		return tenants.Document{}, fmt.Errorf("the pool table could not be read: %w", err)
	}
	return tenants.ParseDocument(text)
}

// printAnswer writes a run's answer: on standard error what the pick itself said, the refusal's one line
// or the `--explain` block, and on standard output the JSON object or the seat's bare name.
func printAnswer(invocation Invocation, system System, answer report.Answer) {
	outcome := answer.Outcome
	program := invocation.Program
	for _, line := range outcome.Report {
		say(system.Stderr, line+"\n")
	}
	// Every refusal names itself on standard error, but for three that something else already
	// said: an exhausted pool has its report, `--explain` its own last line, and the JSON object
	// its state and reason.
	isRefusal := outcome.ExitCode != policy.ExitPicked
	if isRefusal && !invocation.WantsExplanation && !invocation.WantsJSON && outcome.State != policy.StateExhausted {
		say(system.Stderr, report.RefusalLine(program, outcome)+"\n")
	}
	if invocation.WantsExplanation {
		home, _ := system.Lookup(homeVariable)
		explanation := report.Explanation{Program: program, Directory: directoryOf(invocation, system), Home: home, Model: invocation.Model}
		for _, line := range report.Explain(outcome, explanation) {
			say(system.Stderr, line+"\n")
		}
	}
	switch {
	case invocation.WantsJSON:
		say(system.Stdout, report.JSON(answer)+"\n")
	case !isRefusal:
		say(system.Stdout, outcome.Profile+"\n")
	}
}

// say writes text to one of the two streams. A stream that cannot be written to has no reader left
// to tell, and the exit code still carries the answer, so the fault is dropped.
func say(stream io.Writer, text string) {
	_, _ = io.WriteString(stream, text)
}
