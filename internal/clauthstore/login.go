package clauthstore

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// HasCredential reports whether clauth holds a credential file for the profile.
//
// Only existence is tested, and the file is never opened. A directory under profiles/ is not a
// profile: clauth leaves runtime directories behind under names it no longer registers, and they
// look exactly like profiles to a glob. A symbolic link counts even when its target is missing,
// which is the picker's own test.
func (s Store) HasCredential(profile string) bool {
	_, err := os.Lstat(filepath.Join(s.profileDirectory(profile), credentialFile))
	return err == nil
}

// disabledLine matches clauth's `disabled = true` in a profile's config, and not a commented-out
// template line. It is not anchored at the end, as the picker's own pattern is not.
var disabledLine = regexp.MustCompile(`^[ \t\v\f\r]*disabled[ \t\v\f\r]*=[ \t\v\f\r]*true`)

// IsDisabled reports whether the profile's own config marks it disabled. A config that is missing or
// cannot be read marks nothing.
func (s Store) IsDisabled(profile string) bool {
	raw, err := os.ReadFile(filepath.Join(s.profileDirectory(profile), profileConfigFile))
	if err != nil {
		return false
	}
	for _, line := range bytes.Split(raw, []byte("\n")) {
		if disabledLine.Match(line) {
			return true
		}
	}
	return false
}

// Quarantine is clauth's `auth_broken` list: the profiles whose login clauth itself has given up on.
type Quarantine struct {
	// Asked is false when the question could not be put: the profile list is unreadable, or the
	// list in it is not an array of names. An unreadable list excludes nobody. Treating it as
	// evidence once collapsed a whole pool, each healthy account labelled as broken.
	Asked bool
	// Names are the quarantined profiles. Empty with Asked true is the ordinary state: clauth omits
	// the key entirely when nothing is quarantined.
	Names []string
}

// Holds reports whether the profile is quarantined. A list that could not be asked holds nobody.
func (q Quarantine) Holds(profile string) bool {
	if !q.Asked {
		return false
	}
	for _, name := range q.Names {
		if name == profile {
			return true
		}
	}
	return false
}

// authBrokenStart matches the line that opens clauth's quarantine list.
var authBrokenStart = regexp.MustCompile(`^[ \t\v\f\r]*auth_broken[ \t\v\f\r]*=`)

// Characters allowed between the names of the list, and in a name. The second set is clauth's own
// rule for a profile name.
const (
	betweenNamesCharacters = " \t\r\n,"
	profileNameCharacters  = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789._@+-"
)

// ReadQuarantine reads clauth's quarantine list.
//
// clauth writes the list across several lines, in the same file and with the same writer as its
// `profiles = [` array, so a range is read and then its interior is checked: between the first `[`
// and the first `]` an array of names holds nothing but quoted names, commas and white space. A span
// that fails the check is not trusted at all. Without the check, an empty `auth_broken = [` followed
// by `profiles = [ "p1", ]` closes on the other array's bracket and reads every profile as
// quarantined.
func (s Store) ReadQuarantine() Quarantine {
	raw, err := os.ReadFile(filepath.Join(s.Root, profileListFile))
	if err != nil {
		return Quarantine{}
	}
	span := authBrokenSpan(raw)
	if span == "" {
		return Quarantine{Asked: true}
	}
	_, afterOpen, hasOpen := strings.Cut(span, "[")
	if !hasOpen {
		return Quarantine{}
	}
	interior, _, hasClose := strings.Cut(afterOpen, "]")
	if !hasClose {
		return Quarantine{}
	}
	// Split on the quote: fields at even indexes lie between names, fields at odd indexes are names.
	fields := strings.Split(interior, `"`)
	for index := 0; index < len(fields); index += 2 {
		if strings.Trim(fields[index], betweenNamesCharacters) != "" {
			return Quarantine{}
		}
	}
	// A member must look like a name. Checking only what lies between the names never validates a
	// name: a span cut short inside a member flips quote parity, and a neighbouring assignment then
	// lands in a name's position. Checked in its own pass, so a refusal leaves no partial list.
	for index := 1; index < len(fields); index += 2 {
		if strings.Trim(fields[index], profileNameCharacters) != "" {
			return Quarantine{}
		}
	}
	quarantine := Quarantine{Asked: true}
	for index := 1; index < len(fields); index += 2 {
		if fields[index] != "" {
			quarantine.Names = append(quarantine.Names, fields[index])
		}
	}
	return quarantine
}

// authBrokenSpan returns the lines of the profile list from the one that opens the quarantine list
// through the first line, that one included, that holds a closing bracket. It returns everything to
// the end of the file when no line closes the list, and nothing when no line opens it. Trailing
// newlines are dropped.
func authBrokenSpan(raw []byte) string {
	var span []string
	inSpan := false
	for _, line := range bytes.Split(raw, []byte("\n")) {
		if !inSpan {
			if !authBrokenStart.Match(line) {
				continue
			}
			inSpan = true
		}
		span = append(span, string(line))
		if bytes.IndexByte(line, ']') >= 0 {
			break
		}
	}
	return strings.TrimRight(strings.Join(span, "\n"), "\n")
}

// LoginState says whether a profile has a login that can be used.
type LoginState int

const (
	// LoginUsable means clauth holds a credential and has not marked the profile.
	LoginUsable LoginState = iota
	// LoginNoCredential means clauth holds no credential file for the name.
	LoginNoCredential
	// LoginDisabled means the profile's own config says `disabled = true`.
	LoginDisabled
	// LoginAuthBroken means clauth has quarantined the login.
	LoginAuthBroken
)

// Login states whether the profile's login can be used, testing in the picker's order: a credential
// first, then the disabled flag, then the quarantine list.
func (s Store) Login(profile string, quarantine Quarantine) LoginState {
	switch {
	case !s.HasCredential(profile):
		return LoginNoCredential
	case s.IsDisabled(profile):
		return LoginDisabled
	case quarantine.Holds(profile):
		return LoginAuthBroken
	default:
		return LoginUsable
	}
}
