package report

import "strconv"

// JournalEntry is one run of the command, as the journal keeps it: what was asked and what was
// answered.
//
// The journal is a file a person or a comparison reads afterwards. It holds the answer as the
// JSON object states it and nothing a run did not already say, so a credential that reaches
// neither stream cannot reach the journal either.
type JournalEntry struct {
	// AtEpoch is the second the run read its clock.
	AtEpoch int64
	// Program is the name the run answered under.
	Program string
	// Request is what the caller asked for.
	Request JournalRequest
	// ExitCode is the run's exit code.
	ExitCode int
	// ElapsedMilliseconds is how long the run took, and HasElapsed whether that was measured.
	ElapsedMilliseconds int64
	HasElapsed          bool
	// Answer is the run's answer, or nil for a run that ended before any pick was made.
	Answer *Answer
	// Fault is why a run ended before any pick was made, or empty.
	Fault string
}

// JournalRequest is the part of a run's command line that decides its answer.
type JournalRequest struct {
	// Directory is the directory the pick was routed for.
	Directory string
	// Tenant and Profile are the caller's pins, or empty.
	Tenant, Profile string
	// Model, Effort and EstimatedMinutes are the lane's, as the caller wrote them.
	Model, Effort, EstimatedMinutes string
	// The switches the caller set.
	IsStrict, IsForced, IsDryRun, HasGate bool
	// SkipsDirectory is a pick whose caller builds its own account directory.
	SkipsDirectory bool
}

// JournalLine prints one entry as one line of JSON, without the line's end.
func JournalLine(entry JournalEntry) string {
	request := entry.Request
	var elapsed, answer any
	if entry.HasElapsed {
		elapsed = number(strconv.FormatInt(entry.ElapsedMilliseconds, 10))
	}
	if entry.Answer != nil {
		answer = answerObject(*entry.Answer)
	}
	var estimatedMinutes any
	if request.HasGate {
		estimatedMinutes = wholeNumber(request.EstimatedMinutes)
	}
	return renderCompactJSON(object{
		{"at", number(strconv.FormatInt(entry.AtEpoch, 10))},
		{"program", entry.Program},
		{"request", object{
			{"dir", textOrNull(request.Directory)},
			{"tenant", textOrNull(request.Tenant)},
			{"profile", textOrNull(request.Profile)},
			{"strict", request.IsStrict},
			{"force", request.IsForced},
			{"dry_run", request.IsDryRun},
			{"no_account_dir", request.SkipsDirectory},
			{"gate", request.HasGate},
			{"model", textOrNull(request.Model)},
			{"effort", textOrNull(request.Effort)},
			{"est_minutes", estimatedMinutes},
		}},
		{"exit_code", number(strconv.Itoa(entry.ExitCode))},
		{"elapsed_ms", elapsed},
		{"fault", textOrNull(entry.Fault)},
		{"answer", answer},
	})
}
