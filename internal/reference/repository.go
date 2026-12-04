package reference

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

// RepositoryRemote is one remote of a fixture repository.
type RepositoryRemote struct {
	// Name is the remote's name and URL where it points.
	Name, URL string
}

// What git needs to take a directory for a repository.
const (
	gitDirectory     = ".git"
	gitHeadContent   = "ref: refs/heads/main\n"
	gitConfigHeader  = "[core]\n\trepositoryformatversion = 0\n"
	gitRemoteSection = "[remote %q]\n\turl = %s\n"
)

// AddRepository makes a git repository under the fixture HOME with the given remotes, in order.
//
// The repository is written by hand, a file at a time, so that building a fixture starts no
// process. It holds no commit: the picker asks git only for a repository's remotes.
func (h *Home) AddRepository(t *testing.T, relativePath string, remotes ...RepositoryRemote) {
	t.Helper()
	var config strings.Builder
	config.WriteString(gitConfigHeader)
	for _, remote := range remotes {
		fmt.Fprintf(&config, gitRemoteSection, remote.Name, remote.URL)
	}
	git := filepath.Join(relativePath, gitDirectory)
	h.WriteFile(t, filepath.Join(git, "HEAD"), gitHeadContent)
	h.WriteFile(t, filepath.Join(git, "config"), config.String())
	h.WriteFile(t, filepath.Join(git, "objects", ".keep"), "")
	h.WriteFile(t, filepath.Join(git, "refs", ".keep"), "")
}
