// Package clauthstore reads the files clauth keeps for its profiles.
//
// clauth owns these files. This package only ever reads them, and it never reads a credential: the
// one question it asks about a credential file is whether it exists.
//
// The readers reproduce what the zsh picker's readers accept and reject, shape for shape. The picker
// reads the usage cache with one jq program, and an input that program fails on loses the whole
// reading; that is behaviour callers have today, so it is behaviour here.
package clauthstore

import "path/filepath"

// Names of the files and directories clauth keeps under its root.
const (
	profilesDirectory = "profiles"
	profileListFile   = "profiles.toml"
	usageCacheFile    = "usage_cache.json"
	credentialFile    = "credentials.json"
	profileConfigFile = "config.toml"
)

// Store reads clauth's files under one root directory.
type Store struct {
	// Root is clauth's own directory: `$HOME/.clauth` on a real machine, a fixture in a test.
	Root string
}

// profileDirectory is the directory clauth keeps for one profile.
func (s Store) profileDirectory(profile string) string {
	return filepath.Join(s.Root, profilesDirectory, profile)
}

// UsageCachePath is where clauth keeps one profile's last usage reading.
func (s Store) UsageCachePath(profile string) string {
	return filepath.Join(s.profileDirectory(profile), usageCacheFile)
}
