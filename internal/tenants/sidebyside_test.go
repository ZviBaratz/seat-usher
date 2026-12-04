package tenants

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/ZviBaratz/seat-usher/internal/reference"
)

// ownerParserPath is the file that holds the reference picker's owner parser, relative to the
// dotfiles root. The picker's command loads it before its own functions.
const ownerParserPath = "zsh/functions/github.sh"

// sideSeparator separates the parts of a line the reference shell prints. No fixture holds it.
const sideSeparator = "\x1f"

// sideHomeToken stands for the fixture HOME in a case's directory and in a table's entries.
const sideHomeToken = "{{HOME}}"

// remoteURLs are remote URLs in every form the parser tells apart.
var remoteURLs = []string{
	"git@github.com:acme/widgets.git", "github.com:acme/widgets", "GIT@GITHUB.COM:Acme/Widgets.git",
	"ssh://git@github.com/acme/widgets.git", "ssh://git@ssh.github.com:443/acme/widgets.git",
	"https://github.com/acme/widgets", "https://someone:secret@github.com/acme/widgets.git",
	"https://someone@github.com:8443/acme/widgets", "git://GitHub.com/acme/widgets.git",
	"git@github-work:acme/widgets.git", "github-:acme/widgets", "git@github.com:/acme/widgets.git",
	"git@gitlab.com:acme/widgets.git", "https://github.example.com/acme/widgets", "https://notgithub.com/acme/widgets",
	"/srv/git/widgets.git", "widgets", "./widgets", "file:///srv/git/widgets.git", "C:/repos/widgets",
	"https://github.com/onlyowner", "https://github.com", "https://github.com/", "git@github.com:widgets.git",
	"git@github.com:/widgets", "https://github.com//widgets", "git@github.com:", "://github.com/acme/widgets",
	"a@b@github.com:acme/widgets", "https://a@b@github.com/acme/widgets", "github.com:acme/widgets/extra/parts",
	"https://github.com:acme/widgets", "git@github.com:acme/", "ssh://github.com:acme/widgets",
}

// TestOwnersAgreeWithTheReferenceParser reads every URL with the reference picker's parser and
// with OwnerOf, and fails where the two say something else.
func TestOwnersAgreeWithTheReferenceParser(t *testing.T) {
	dotfiles := reference.Dotfiles(t)
	home := reference.NewHome(t)
	quoted := make([]string, len(remoteURLs))
	for index, url := range remoteURLs {
		quoted[index] = reference.Quote(url)
	}
	snippet := strings.Join([]string{
		"source " + reference.Quote(filepath.Join(dotfiles, ownerParserPath)),
		"for url in " + strings.Join(quoted, " ") + "; do",
		`  _gh_url_owner "$url"`,
		`  print -r -- "${url}` + sideSeparator + `${_GH_URL_STATE}"`,
		"done",
	}, "\n")
	printed := map[string]string{}
	for _, line := range home.RunFunctions(t, dotfiles, snippet).Lines() {
		url, state, _ := strings.Cut(line, sideSeparator)
		printed[url] = state
	}
	if len(printed) != len(remoteURLs) {
		t.Fatalf("the reference parser answered for %d of %d URLs", len(printed), len(remoteURLs))
	}
	for _, url := range remoteURLs {
		owner, kind := OwnerOf(url)
		got := kind
		if kind == RemoteOnGitHub {
			got = "owner " + owner
		}
		if got != printed[url] {
			t.Errorf("%q: OwnerOf says %q, the reference parser %q", url, got, printed[url])
		}
	}
}

// sideDirectory is one directory of the comparison's fixture, with the remotes it has as a
// repository. A directory with hasNoRepository set is a plain one.
type sideDirectory struct {
	path            string
	remotes         []reference.RepositoryRemote
	hasNoRepository bool
}

// sideDirectories are the directories every table of the comparison is resolved for.
var sideDirectories = []sideDirectory{
	{path: "plain", hasNoRepository: true},
	{path: "work/plain", hasNoRepository: true},
	{path: "work-other/plain", hasNoRepository: true},
	{path: "missing/not-there", hasNoRepository: true},
	{path: "repos/empty"},
	{path: "work/empty"},
	{path: "repos/acme", remotes: []reference.RepositoryRemote{{Name: "origin", URL: "git@github.com:acme/widgets.git"}}},
	{path: "repos/shouting", remotes: []reference.RepositoryRemote{{Name: "origin", URL: "https://github.com/ACME-Labs/widgets"}}},
	{path: "repos/fork", remotes: []reference.RepositoryRemote{
		{Name: "origin", URL: "git@github.com:someone/widgets.git"}, {Name: "upstream", URL: "git@github.com:acme/widgets.git"}}},
	{path: "work/stranger", remotes: []reference.RepositoryRemote{{Name: "origin", URL: "git@github.com:someone/widgets.git"}}},
	{path: "work/odd", remotes: []reference.RepositoryRemote{{Name: "origin", URL: "https://github.com/onlyowner"}}},
	{path: "work/mirror", remotes: []reference.RepositoryRemote{{Name: "origin", URL: "git@gitlab.com:acme/widgets.git"}}},
	{path: "work/mixed", remotes: []reference.RepositoryRemote{
		{Name: "mirror", URL: "git@gitlab.com:acme/widgets.git"}, {Name: "odd", URL: "https://github.com/onlyowner"},
		{Name: "origin", URL: "git@github.com:someone/widgets.git"}}},
	{path: "work/dotted", remotes: []reference.RepositoryRemote{{Name: "up.stream", URL: "git@github-work:lab-7/widgets.git"}}},
}

// brokenRepositoryPath is a repository whose configuration git cannot read.
const brokenRepositoryPath = "work/broken"

// sideDocuments are the tables every directory of the comparison is resolved with.
var sideDocuments = []Document{
	{
		Pools:      map[string]string{"work": "w1 w2", "home": "h1", "lab": "l1"},
		Routes:     []string{"ac*=work", "Lab-?=lab"},
		PathRoutes: []string{sideHomeToken + "/work=work"},
		Default:    "home",
	},
	{
		Pools:      map[string]string{"work": "w1", "home": "h1"},
		PathRoutes: []string{"~/work=work", "~/repos=home"},
	},
	{
		Pools:   map[string]string{"work": "w1", "home": "h1"},
		Routes:  []string{"someone=home", "acme=work"},
		Default: "work",
	},
	{Pools: map[string]string{"work": "w1"}},
	{Pools: map[string]string{"work": "w1"}, Routes: []string{"acme=nobody"}},
	{Pools: map[string]string{"work": "w1"}, PathRoutes: []string{"work=work"}},
	{},
}

// TestTenantsAgreeWithTheReferenceResolver resolves every directory of the fixture with every
// table, by the reference picker's resolver and by Resolve, and fails on any tenant, state or
// reason that differs.
func TestTenantsAgreeWithTheReferenceResolver(t *testing.T) {
	dotfiles := reference.Dotfiles(t)
	home := reference.NewHome(t)
	directories := make([]string, 0, len(sideDirectories)+1)
	for _, directory := range sideDirectories {
		directories = append(directories, directory.path)
		switch {
		case !directory.hasNoRepository:
			home.AddRepository(t, directory.path, directory.remotes...)
		case !strings.HasPrefix(directory.path, "missing/"):
			if err := os.MkdirAll(filepath.Join(home.Dir, directory.path), 0o755); err != nil {
				t.Fatalf("creating %s: %v", directory.path, err)
			}
		}
	}
	home.AddRepository(t, brokenRepositoryPath)
	home.WriteFile(t, filepath.Join(brokenRepositoryPath, ".git", "config"), "[core\n")
	directories = append(directories, brokenRepositoryPath)

	git := GitCommand([]string{"HOME=" + home.Dir, "PATH=" + os.Getenv("PATH")})
	comparedAnswers := 0
	for index, document := range sideDocuments {
		document = filledDocument(document, home.Dir)
		snippet := []string{"source " + reference.Quote(filepath.Join(dotfiles, ownerParserPath)), tableAsZsh(document)}
		for _, directory := range directories {
			snippet = append(snippet,
				"_claude_tenant_for "+reference.Quote(filepath.Join(home.Dir, directory)),
				`print -r -- "`+directory+sideSeparator+`${_CLAUDE_TENANT}`+sideSeparator+`${_CLAUDE_TENANT_STATE}`+sideSeparator+`${_CLAUDE_TENANT_WHY}"`)
		}
		printed := map[string]Resolution{}
		for _, line := range home.RunFunctions(t, dotfiles, strings.Join(snippet, "\n")).Lines() {
			parts := strings.SplitN(line, sideSeparator, 4)
			if len(parts) != 4 {
				t.Fatalf("table %d: the reference resolver printed a line that is not an answer: %q", index, line)
			}
			printed[parts[0]] = Resolution{Tenant: parts[1], State: parts[2], Why: parts[3]}
		}
		for _, directory := range directories {
			want, wasAnswered := printed[directory]
			if !wasAnswered {
				t.Errorf("table %d: the reference resolver gave no answer for %s", index, directory)
				continue
			}
			got := document.Resolve(filepath.Join(home.Dir, directory), home.Dir, func(directory string) Remotes {
				return ReadRemotes(directory, git)
			})
			if got != want {
				t.Errorf("table %d, %s:\n Resolve                 %+v\n the reference resolver  %+v", index, directory, got, want)
			}
			comparedAnswers++
		}
	}
	t.Logf("%d answers compared over %d tables and %d directories", comparedAnswers, len(sideDocuments), len(directories))
}

// filledDocument is a table with the fixture HOME in place of its token.
func filledDocument(document Document, home string) Document {
	filled := document
	filled.PathRoutes = nil
	for _, entry := range document.PathRoutes {
		filled.PathRoutes = append(filled.PathRoutes, strings.ReplaceAll(entry, sideHomeToken, home))
	}
	return filled
}

// tableAsZsh writes a table as the zsh the reference picker reads one from.
func tableAsZsh(document Document) string {
	list := func(entries []string) string {
		quoted := make([]string, len(entries))
		for index, entry := range entries {
			quoted[index] = reference.Quote(entry)
		}
		return "( " + strings.Join(quoted, " ") + " )"
	}
	pairs := func(entries map[string]string) string {
		tenants := make([]string, 0, len(entries))
		for tenant := range entries {
			tenants = append(tenants, tenant)
		}
		sort.Strings(tenants)
		var flat []string
		for _, tenant := range tenants {
			flat = append(flat, tenant, entries[tenant])
		}
		return list(flat)
	}
	return strings.Join([]string{
		"typeset -gA CLAUDE_TENANT_POOL CLAUDE_TENANT_OVERFLOW CLAUDE_TENANT_SPILL",
		"typeset -ga CLAUDE_TENANT_ROUTES CLAUDE_TENANT_PATH_ROUTES",
		"CLAUDE_TENANT_POOL=" + pairs(document.Pools),
		"CLAUDE_TENANT_OVERFLOW=" + pairs(document.Overflow),
		"CLAUDE_TENANT_SPILL=" + pairs(document.Spill),
		"CLAUDE_TENANT_ROUTES=" + list(document.Routes),
		"CLAUDE_TENANT_PATH_ROUTES=" + list(document.PathRoutes),
		fmt.Sprintf("CLAUDE_TENANT_DEFAULT=%s", reference.Quote(document.Default)),
	}, "\n")
}
