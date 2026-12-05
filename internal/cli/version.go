package cli

// What `--version` prints.
const (
	// ownName is this program's name, whatever name a caller has it answer under.
	ownName = "seat-usher"
	// unrecordedVersion stands for the version of a build that recorded none.
	unrecordedVersion = "unknown"
)

// versionLine is the answer to `--version`: this program's own name and the version it was built
// at.
//
// The name is never the caller's (`--program`). The line says which build is answering, for a
// caller that pins one, and that is the same build under every name.
func versionLine(version string) string {
	if version == "" {
		version = unrecordedVersion
	}
	return ownName + " " + version + "\n"
}
