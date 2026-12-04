package cli

import (
	"os/exec"
	"strings"
)

// buildAccountDirectory runs the caller's builder for one seat and returns the directory it
// printed, or nothing when there is no builder, it could not be run, it failed or it printed
// nothing.
//
// The builder is the caller's own: this program builds no account directory itself. Its standard
// error is not passed on, because it belongs to neither of this program's answers.
func buildAccountDirectory(builderPath, profile string, environment []string) string {
	if builderPath == "" {
		return ""
	}
	command := exec.Command(builderPath, profile)
	command.Env = environment
	printed, err := command.Output()
	if err != nil {
		// Not a refusal: the seat was chosen correctly and only its directory could not be built.
		// The caller is told by a warning, since nothing on a successful exit would say so.
		return ""
	}
	return strings.TrimRight(string(printed), "\n")
}
