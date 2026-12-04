package clauthstore

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Names of the files clauth keeps about what is running now.
const (
	liveSessionsDirectory = "live_sessions"
	liveSessionSuffix     = ".json"
	statusFile            = "status.json"
)

// LiveSession is one running session clauth knows of.
type LiveSession struct {
	// Profile is the seat the session is on now: the member it has switched to, or the profile it
	// started on.
	Profile string
	// PIDText is the session's process id as clauth wrote it. It is text because the picker tests
	// it as text: only plain digits name a process.
	PIDText string
}

// ReadLiveSessions lists the sessions clauth has recorded as running.
//
// It reproduces the picker's one jq run over every `live_sessions/*.json`. jq reads its files as one
// stream, in name order: a value may begin in one file and end in the next, a byte order mark is
// skipped at the very start and nowhere else, a value of the wrong shape is skipped, and text that
// is not JSON ends the run, so the files after it are not read. A file that cannot be opened ends
// the run too, one value later: jq looks for such a file before each value it reads, and by then
// the next value is already on its way. Both endings are today's behaviour and look wrong: one bad
// file hides the holders listed after it.
func (s Store) ReadLiveSessions() []LiveSession {
	directory := filepath.Join(s.Root, liveSessionsDirectory)
	entries, err := os.ReadDir(directory)
	if err != nil {
		return nil
	}
	var paths []string
	for _, entry := range entries {
		name := entry.Name()
		// The picker's glob takes plain files only, and never a name that starts with a dot.
		if !entry.Type().IsRegular() || strings.HasPrefix(name, ".") || !strings.HasSuffix(name, liveSessionSuffix) {
			continue
		}
		paths = append(paths, filepath.Join(directory, name))
	}
	sort.Strings(paths)

	stream := &liveSessionStream{paths: paths, firstFailureOffset: noFailureOffset}
	defer stream.closeCurrent()
	decoder := json.NewDecoder(stream)
	decoder.UseNumber()
	var sessions []LiveSession
	// jq looks for a file it could not open before each value, and opens a file only when it
	// needs its text: so the value that was being read when a file failed is still taken.
	isOneMoreValueOwed := false
	for stream.failedFiles == 0 || isOneMoreValueOwed {
		var value any
		if err := decoder.Decode(&value); err != nil {
			// The end of the last file, text that is not JSON, or half a byte order mark.
			break
		}
		if session, isSession := liveSessionOf(value); isSession {
			sessions = append(sessions, session)
		}
		// jq takes a bare string as soon as its closing quote arrives, and this decoder reads one
		// byte further first. Where that byte was to come from a file that cannot be opened, jq
		// has not met the file yet, and reads one more value before it does.
		_, isBareString := value.(string)
		isOneMoreValueOwed = isBareString && decoder.InputOffset() == stream.firstFailureOffset
	}
	return sessions
}

// noFailureOffset is a stream's firstFailureOffset while every file has opened.
const noFailureOffset = -1

// errPartialByteOrderMark is the stream's error when its text starts with part of a byte order
// mark and goes on with something else. jq ends its run on that.
var errPartialByteOrderMark = errors.New("the live-session files start with part of a byte order mark")

// liveSessionStream reads the live-session files as jq reads its file operands: as one stream, in
// order, opening each file only when the one before it is used up, and without the byte order mark
// the stream may start with.
type liveSessionStream struct {
	// paths are the files not opened yet, and current the one being read, if any.
	paths   []string
	current *os.File
	// failedFiles counts the files that could not be opened, or failed while they were read.
	failedFiles int
	// deliveredByteCount is how much text the stream has handed over, and firstFailureOffset how
	// much it had handed over when the first file failed: where in the text that file's would
	// have begun.
	deliveredByteCount int64
	firstFailureOffset int64
	// markBytesSkipped counts the bytes of a byte order mark skipped at the stream's start, and
	// isPastStart says the start is over: the mark was skipped whole, or the stream has none.
	markBytesSkipped int
	isPastStart      bool
}

// Read fills buffer with the stream's next text. It returns io.EOF after the last file, and
// errPartialByteOrderMark for a stream that starts with part of a byte order mark.
func (s *liveSessionStream) Read(buffer []byte) (int, error) {
	if len(buffer) == 0 {
		return 0, nil
	}
	for {
		count, err := s.readFromFiles(buffer)
		if err != nil {
			return 0, err
		}
		keptCount, err := s.dropLeadingMark(buffer[:count])
		if err != nil {
			return 0, err
		}
		if keptCount > 0 {
			s.deliveredByteCount += int64(keptCount)
			return keptCount, nil
		}
	}
}

// readFromFiles fills buffer from the file being read, and moves on to the next file when one
// ends. A file that cannot be opened or read is counted and passed over. It returns io.EOF after
// the last file, and never a count of zero without it.
func (s *liveSessionStream) readFromFiles(buffer []byte) (int, error) {
	for {
		if s.current == nil {
			if len(s.paths) == 0 {
				return 0, io.EOF
			}
			nextPath := s.paths[0]
			s.paths = s.paths[1:]
			file, err := os.Open(nextPath)
			if err != nil {
				s.noteFailedFile()
				continue
			}
			s.current = file
		}
		count, err := s.current.Read(buffer)
		if err != nil {
			if !errors.Is(err, io.EOF) {
				s.noteFailedFile()
			}
			s.closeCurrent()
		}
		if count > 0 {
			return count, nil
		}
	}
}

// noteFailedFile counts a file that could not be opened or read, and notes where in the stream's
// text the first such file stood.
func (s *liveSessionStream) noteFailedFile() {
	if s.failedFiles == 0 {
		s.firstFailureOffset = s.deliveredByteCount
	}
	s.failedFiles++
}

// dropLeadingMark removes from the bytes just read what belongs to a byte order mark at the very
// start of the stream, moves the rest to the front, and returns how many bytes are left. The mark
// may arrive in pieces, and from more than one file. Part of a mark followed by anything else is
// errPartialByteOrderMark.
func (s *liveSessionStream) dropLeadingMark(bytesRead []byte) (int, error) {
	skippedCount := 0
	for !s.isPastStart && skippedCount < len(bytesRead) {
		switch {
		case bytesRead[skippedCount] == utf8ByteOrderMark[s.markBytesSkipped]:
			skippedCount++
			s.markBytesSkipped++
			s.isPastStart = s.markBytesSkipped == len(utf8ByteOrderMark)
		case s.markBytesSkipped == 0:
			s.isPastStart = true
		default:
			return 0, errPartialByteOrderMark
		}
	}
	copy(bytesRead, bytesRead[skippedCount:])
	return len(bytesRead) - skippedCount, nil
}

// closeCurrent closes the file being read, if there is one. The file was only read, so a failure
// to close it loses nothing.
func (s *liveSessionStream) closeCurrent() {
	if s.current != nil {
		_ = s.current.Close()
		s.current = nil
	}
}

// liveSessionOf reads one JSON value as a session. A value that is not an object, or names no
// profile or no process, is not one.
func liveSessionOf(value any) (LiveSession, bool) {
	object, isObject := value.(jqObject)
	if !isObject {
		return LiveSession{}, false
	}
	member := jqOrNull(object["current_member"])
	if member == nil {
		member = jqOrNull(object["start_profile"])
	}
	pid := jqOrNull(object["pid"])
	if member == nil || pid == nil {
		return LiveSession{}, false
	}
	profile, isProfileScalar := scalarAsWritten(member)
	pidText, isPIDScalar := scalarAsWritten(pid)
	if !isProfileScalar || !isPIDScalar {
		return LiveSession{}, false
	}
	return LiveSession{Profile: profile, PIDText: pidText}, true
}

// scalarAsWritten prints a string, a number or `true` as jq's @tsv prints one that it was handed
// unchanged. An array or an object cannot be printed, and jq fails on that value alone.
func scalarAsWritten(value any) (string, bool) {
	switch typed := value.(type) {
	case string:
		return jqTSVText(typed), true
	case json.Number:
		return typed.String(), true
	case bool:
		return jqToString(typed), true
	default:
		return "", false
	}
}

// activeProfileSeparator joins the names of a status file that answers more than once, as the
// shell's command substitution joins the lines jq printed.
const activeProfileSeparator = "\n"

// ActiveProfile is the profile clauth itself has active, from its status file. ok is false when the
// file is missing or unreadable, or names no profile.
//
// It reproduces the picker's jq run over the file, `.active_profile | select(type == "string") |
// select(. != "")`. The file is one JSON value in practice. Were it several, every one that names a
// profile answers, a value that is neither an object nor null fails the whole run, and two answers
// come back as one name with a line break in it, which no seat has.
func (s Store) ActiveProfile() (profile string, ok bool) {
	raw, err := os.ReadFile(filepath.Join(s.Root, statusFile))
	if err != nil {
		return "", false
	}
	values, err := decodeEveryJSONValue(raw)
	if err != nil {
		return "", false
	}
	var names []string
	for _, value := range values {
		active, err := jqField(value, "active_profile")
		if err != nil {
			return "", false
		}
		if name, isString := active.(string); isString && name != "" {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return "", false
	}
	return strings.Join(names, activeProfileSeparator), true
}

// HasCredentialFile reports whether the profile's credential is a plain file, following a symbolic
// link to its target. It is the stricter test the last resort applies: a link whose target is gone
// counts for a pool member and not here.
func (s Store) HasCredentialFile(profile string) bool {
	info, err := os.Stat(filepath.Join(s.profileDirectory(profile), credentialFile))
	return err == nil && info.Mode().IsRegular()
}

// HasProfileDirectory reports whether clauth keeps a directory under this name at all, with or
// without a credential in it. A session's record can name a seat that has since been removed.
func (s Store) HasProfileDirectory(profile string) bool {
	info, err := os.Stat(s.profileDirectory(profile))
	return err == nil && info.IsDir()
}

// RegisteredProfiles lists the profiles clauth holds a credential for, in name order.
//
// A directory under profiles/ is not a profile unless it holds a credential file: clauth leaves
// runtime directories behind under names it no longer registers. Names are ordered bytewise. The
// picker orders them by the shell's locale, and the two agree on names of one shape, such as
// `work-0`, `work-1` and `home-0`. They part on mixed case and on `a1` beside `a-10`, which
// docs/parity.md records.
func (s Store) RegisteredProfiles() []string {
	entries, err := os.ReadDir(filepath.Join(s.Root, profilesDirectory))
	if err != nil {
		return nil
	}
	var profiles []string
	for _, entry := range entries {
		name := entry.Name()
		if !entry.IsDir() || strings.HasPrefix(name, ".") || !s.HasCredential(name) {
			continue
		}
		profiles = append(profiles, name)
	}
	sort.Strings(profiles)
	return profiles
}
