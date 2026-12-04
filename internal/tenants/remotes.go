package tenants

import (
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

// What reading a directory's remotes can come to.
const (
	// RemotesRead means the directory is a repository with at least one remote.
	RemotesRead = "ok"
	// RemotesNoRepository means the directory is not a git repository, and RemotesNone that it is
	// one with no remote.
	RemotesNoRepository = "no-repo"
	RemotesNone         = "no-remotes"
	// RemotesGitError means git could not be asked. That is not "there is nothing here": a
	// repository git cannot read may be one a route names.
	RemotesGitError = "git-error"
)

// Kinds of remote, by what its URL parses to.
const (
	// RemoteOnGitHub is a GitHub URL with an owner, RemoteNotGitHub a URL of another host or a
	// local path, and RemoteUnparsable a URL that names GitHub and cannot be read. The last still
	// counts as a GitHub remote: nothing is guessed about it.
	RemoteOnGitHub   = "github"
	RemoteNotGitHub  = "not-github"
	RemoteUnparsable = "unparsable"
)

// git's exit codes for the one question asked of its configuration.
const (
	gitFoundAMatch = 0
	gitFoundNone   = 1
	// gitNotStarted stands for a git that could not be run at all.
	gitNotStarted = -1
)

// The shape of the lines git prints for a repository's remotes: `remote.<name>.url <url>`.
const (
	remoteKeyPrefix = "remote."
	remoteKeySuffix = ".url"
)

// Arguments of the two questions git is asked.
var (
	remoteURLsQuestion   = []string{"config", "--get-regexp", `^remote\..*\.url$`}
	isRepositoryQuestion = []string{"rev-parse", "--git-dir"}
)

// Hosts that are GitHub: the site, its SSH endpoint on port 443, and the `github-<name>` aliases
// an SSH configuration uses to bind one account's key to the site. A GitHub Enterprise host is
// left out on purpose: it has accounts of its own.
const (
	gitHubHost      = "github.com"
	gitHubSSHHost   = "ssh.github.com"
	gitHubHostAlias = "github-"
)

// Remote is one remote of a repository.
type Remote struct {
	// Name is the remote's name and URL where it points.
	Name, URL string
	// Owner is the user or organisation a GitHub URL names, and empty for any other remote.
	Owner string
	// Kind is one of the Remote kinds above.
	Kind string
}

// Remotes is what a directory's git configuration says about where it is pushed.
type Remotes struct {
	// State is one of the Remotes states above.
	State string
	// Fault is git's own first line when the state is RemotesGitError.
	Fault string
	// List holds every remote, in the order git lists them: all of them and not only origin,
	// because in a fork the work repository is the upstream.
	List []Remote
}

// GitRunner asks git one question about a directory. It returns everything git printed, on both
// streams, and git's exit code.
type GitRunner func(directory string, arguments ...string) (printed string, exitCode int)

// GitCommand is the runner that starts the machine's git with the given environment. A nil
// environment is this process's own.
//
// The run has no time limit. Both questions are answered from the repository's own files, and the
// reference picker sets none either.
func GitCommand(environment []string) GitRunner {
	return func(directory string, arguments ...string) (string, int) {
		command := exec.Command("git", append([]string{"-C", directory}, arguments...)...)
		command.Env = environment
		printed, err := command.CombinedOutput()
		var exitError *exec.ExitError
		switch {
		case err == nil:
			return string(printed), gitFoundAMatch
		case errors.As(err, &exitError):
			return string(printed), exitError.ExitCode()
		default:
			// git is not installed, or could not be started.
			return err.Error(), gitNotStarted
		}
	}
}

// ReadRemotes reads a directory's remotes with one run of git on the common path, and a second
// only for a directory that names none.
//
// git's exit code carries the answer: 0 for a match, 1 for none, and anything else for a
// repository it could not read at all. Taking that last one for "not a repository" would route a
// work repository by its place, silently.
func ReadRemotes(directory string, git GitRunner) Remotes {
	printed, exitCode := git(directory, remoteURLsQuestion...)
	printed = strings.TrimRight(printed, "\n")
	if exitCode != gitFoundAMatch && exitCode != gitFoundNone {
		// git's own message is kept: a missing git, a deleted directory and a repository on
		// someone else's disk are fixed in three different places.
		fault, _, _ := strings.Cut(printed, "\n")
		if fault == "" {
			fault = fmt.Sprintf("git exited %d with no message", exitCode)
		}
		return Remotes{State: RemotesGitError, Fault: fault}
	}
	remotes := Remotes{State: RemotesNoRepository}
	for _, line := range strings.Split(printed, "\n") {
		key, url, hasURL := strings.Cut(line, " ")
		// git's warnings are in the same text. Only a line that really is a remote's is one.
		isRemoteKey := strings.HasPrefix(key, remoteKeyPrefix) && strings.HasSuffix(key, remoteKeySuffix) &&
			len(key) >= len(remoteKeyPrefix)+len(remoteKeySuffix)
		if !hasURL || !isRemoteKey {
			continue
		}
		name := strings.TrimSuffix(strings.TrimPrefix(key, remoteKeyPrefix), remoteKeySuffix)
		owner, kind := OwnerOf(url)
		remotes.List = append(remotes.List, Remote{Name: name, URL: url, Owner: owner, Kind: kind})
	}
	if len(remotes.List) > 0 {
		remotes.State = RemotesRead
		return remotes
	}
	// git's configuration was readable, so a failure here really is "not a repository".
	if _, exitCode := git(directory, isRepositoryQuestion...); exitCode == gitFoundAMatch {
		remotes.State = RemotesNone
	}
	return remotes
}

// OwnerOf reads the owner out of a remote's URL, and says what kind of remote it is.
//
// It reads the four forms git accepts: `user@host:owner/repo`, and `ssh://`, `https://` and
// `git://` with or without a user and a port. A rule that failed to read one of them would take a
// work repository for a personal one, with no error.
func OwnerOf(url string) (owner, kind string) {
	if url == "" {
		return "", RemoteUnparsable
	}
	var host, path string
	if _, afterScheme, hasScheme := strings.Cut(url, "://"); hasScheme {
		rest := afterFirst(afterScheme, "@")
		if !strings.Contains(rest, "/") {
			return "", RemoteUnparsable
		}
		host, path, _ = strings.Cut(rest, "/")
		host, _, _ = strings.Cut(host, ":")
	} else if strings.Contains(url, ":") {
		rest := afterFirst(url, "@")
		host, _, _ = strings.Cut(rest, ":")
		path = afterFirst(rest, ":")
	} else {
		// A local path or a plain name: no remote to route on, and no parse failure either.
		return "", RemoteNotGitHub
	}

	host = strings.ToLower(host)
	if host != gitHubHost && host != gitHubSSHHost && !strings.HasPrefix(host, gitHubHostAlias) {
		return "", RemoteNotGitHub
	}
	owner, _, hasRepository := strings.Cut(strings.TrimPrefix(path, "/"), "/")
	if !hasRepository || owner == "" {
		return "", RemoteUnparsable
	}
	return owner, RemoteOnGitHub
}

// afterFirst is what follows the first separator in text, or all of text when it holds none.
func afterFirst(text, separator string) string {
	if _, after, hasSeparator := strings.Cut(text, separator); hasSeparator {
		return after
	}
	return text
}
