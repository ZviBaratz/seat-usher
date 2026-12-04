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
// It reproduces the picker's one jq run over every `live_sessions/*.json`: the files are read in
// name order, each may hold several JSON values, a value of the wrong shape is skipped, and a file
// that is not JSON ends the run, so the files after it are not read. That last part is today's
// behaviour and looks wrong: one corrupt file hides the holders listed after it.
func (s Store) ReadLiveSessions() []LiveSession {
	directory := filepath.Join(s.Root, liveSessionsDirectory)
	entries, err := os.ReadDir(directory)
	if err != nil {
		return nil
	}
	var names []string
	for _, entry := range entries {
		name := entry.Name()
		// The picker's glob takes plain files only, and never a name that starts with a dot.
		if !entry.Type().IsRegular() || strings.HasPrefix(name, ".") || !strings.HasSuffix(name, liveSessionSuffix) {
			continue
		}
		names = append(names, name)
	}
	sort.Strings(names)

	var sessions []LiveSession
	for _, name := range names {
		fileSessions, err := readLiveSessionFile(filepath.Join(directory, name))
		sessions = append(sessions, fileSessions...)
		if err != nil {
			break
		}
	}
	return sessions
}

// readLiveSessionFile reads every session one file holds. It returns the sessions read before an
// error together with the error.
func readLiveSessionFile(path string) ([]LiveSession, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	decoder := json.NewDecoder(file)
	decoder.UseNumber()
	var sessions []LiveSession
	for {
		var value any
		if err := decoder.Decode(&value); err != nil {
			if errors.Is(err, io.EOF) {
				return sessions, nil
			}
			return sessions, err
		}
		if session, isSession := liveSessionOf(value); isSession {
			sessions = append(sessions, session)
		}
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
