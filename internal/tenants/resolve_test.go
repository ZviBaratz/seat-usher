package tenants

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// fixtureHome is the home directory the tests' tables are read for. Nothing is read from it.
const fixtureHome = "/fixture/home"

// noRepository answers that a directory is not a git repository.
func noRepository(string) Remotes { return Remotes{State: RemotesNoRepository} }

// remotesOf answers with a repository that has the given remotes, each `name url`.
func remotesOf(remotes ...string) func(string) Remotes {
	return func(string) Remotes {
		answer := Remotes{State: RemotesRead}
		for _, remote := range remotes {
			name, url, _ := strings.Cut(remote, " ")
			owner, kind := OwnerOf(url)
			answer.List = append(answer.List, Remote{Name: name, URL: url, Owner: owner, Kind: kind})
		}
		return answer
	}
}

func TestADocumentIsSplitByTheOneRule(t *testing.T) {
	document, err := ParseDocument([]byte(`{
		"pools": {"t1": "a1  b2\tc3", "t2": " "},
		"overflow": {"t1": "o1"}, "spill": {"t1": "s1 s2"},
		"buckets": ["a1 b2", "c3"], "flat_pool": ["a1", "b2"],
		"rates": {"m:e": "20"}, "a_key_of_a_later_version": 1
	}`))
	if err != nil {
		t.Fatalf("a document with a key this version does not know was refused: %v", err)
	}
	table := document.Table()
	want := Table{
		Pools:    map[string][]string{"t1": {"a1", "b2", "c3"}, "t2": nil},
		Overflow: map[string][]string{"t1": {"o1"}},
		Spill:    map[string][]string{"t1": {"s1", "s2"}},
		FlatPool: []string{"a1", "b2"},
		Buckets:  [][]string{{"a1", "b2"}, {"c3"}},
	}
	if _, hasEmptyPool := table.Pools["t2"]; !hasEmptyPool {
		t.Errorf("a tenant whose entry names no seat lost its key: an empty pool must not read as no entry")
	}
	for tenant, seats := range table.Pools {
		if len(seats) == 0 {
			table.Pools[tenant] = nil
		}
	}
	if !reflect.DeepEqual(table, want) {
		t.Errorf("the table:\n got  %#v\n want %#v", table, want)
	}
	if document.Rates["m:e"] != "20" {
		t.Errorf("the rate table was not read: %v", document.Rates)
	}
}

func TestTextThatIsNotADocumentIsRefused(t *testing.T) {
	for _, text := range []string{"", "CLAUDE_TENANT_POOL=( t1 a1 )", `{"pools": ["a1"]}`, `[]`} {
		if _, err := ParseDocument([]byte(text)); err == nil {
			t.Errorf("%q was read as a pool table", text)
		}
	}
}

func TestAnUnusableTableResolvesNothing(t *testing.T) {
	pool := map[string]string{"t1": "a1"}
	rows := []struct {
		what     string
		document Document
		want     string
	}{
		{"a route with no tenant", Document{Pools: pool, Routes: []string{"acme="}},
			"CLAUDE_TENANT_ROUTES entry is not 'owner-pattern=tenant': 'acme='"},
		{"a route with no separator", Document{Pools: pool, Routes: []string{"acme"}},
			"CLAUDE_TENANT_ROUTES entry is not 'owner-pattern=tenant': 'acme'"},
		{"a route with no pattern", Document{Pools: pool, Routes: []string{"=t1"}},
			"CLAUDE_TENANT_ROUTES entry is not 'owner-pattern=tenant': '=t1'"},
		{"an owner pattern that starts with a tilde", Document{Pools: pool, Routes: []string{"~acme=t1"}},
			"CLAUDE_TENANT_ROUTES owner pattern may only contain letters, digits, - _ . and the * ? wildcards: '~acme'"},
		{"an owner pattern with a bracket", Document{Pools: pool, Routes: []string{"ac[me]=t1"}},
			"CLAUDE_TENANT_ROUTES owner pattern may only contain letters, digits, - _ . and the * ? wildcards: 'ac[me]'"},
		{"a path route with no tenant", Document{Pools: pool, PathRoutes: []string{"/work="}},
			"CLAUDE_TENANT_PATH_ROUTES entry is not 'absolute-prefix=tenant': '/work='"},
		{"a path route under a named user", Document{Pools: pool, PathRoutes: []string{"~someone/work=t1"}},
			"CLAUDE_TENANT_PATH_ROUTES prefix '~someone/work' is a named directory (~user); write the absolute path"},
		{"a path route that is not absolute", Document{Pools: pool, PathRoutes: []string{"work=t1"}},
			"CLAUDE_TENANT_PATH_ROUTES prefix must be an absolute path (a leading ~/ is expanded): 'work'"},
		{"a route to a tenant with no pool", Document{Pools: pool, Routes: []string{"acme=t9"}},
			"tenant 't9' is named by a route, the default, an overflow or a spill entry but has no CLAUDE_TENANT_POOL entry"},
		{"a path route to a tenant with no pool", Document{Pools: pool, PathRoutes: []string{"/work=t9"}},
			"tenant 't9' is named by a route, the default, an overflow or a spill entry but has no CLAUDE_TENANT_POOL entry"},
		{"an overflow for a tenant with no pool", Document{Pools: pool, Overflow: map[string]string{"t8": "a1"}},
			"tenant 't8' is named by a route, the default, an overflow or a spill entry but has no CLAUDE_TENANT_POOL entry"},
		{"a spill for a tenant with no pool", Document{Pools: pool, Spill: map[string]string{"t7": "a1"}},
			"tenant 't7' is named by a route, the default, an overflow or a spill entry but has no CLAUDE_TENANT_POOL entry"},
		{"a default with a pool of only spaces", Document{Pools: map[string]string{"t1": " \t"}, Default: "t1"},
			"tenant 't1' is named by a route, the default, an overflow or a spill entry but has no CLAUDE_TENANT_POOL entry"},
		{"a default alone", Document{Default: "t1"},
			"tenant 't1' is named by a route, the default, an overflow or a spill entry but has no CLAUDE_TENANT_POOL entry"},
		{"a seat that is not a name, in a pool", Document{Pools: map[string]string{"t1": "a1 b/2"}},
			"pool member 'b/2' may only contain letters, digits, - _ and ."},
		{"a seat that is not a name, in an overflow", Document{Pools: pool, Overflow: map[string]string{"t1": "o$1"}},
			"pool member 'o$1' may only contain letters, digits, - _ and ."},
		{"a seat that is not a name, in a spill", Document{Pools: pool, Spill: map[string]string{"t1": "s:1"}},
			"pool member 's:1' may only contain letters, digits, - _ and ."},
	}
	for _, row := range rows {
		got := row.document.Resolve("/anywhere", fixtureHome, func(string) Remotes {
			t.Errorf("%s: git was asked about a directory although the table is unusable", row.what)
			return Remotes{}
		})
		want := Resolution{State: StateBadTable, Why: row.want}
		if got != want {
			t.Errorf("%s:\n got  %+v\n want %+v", row.what, got, want)
		}
	}
}

func TestNoTableAtAllIsNoTenant(t *testing.T) {
	got := Document{Rates: map[string]string{"m:e": "20"}, FlatPool: []string{"a1"}}.Resolve("/anywhere", fixtureHome, func(string) Remotes {
		t.Errorf("git was asked about a directory although there is no table")
		return Remotes{}
	})
	if want := (Resolution{State: StateNone}); got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestADirectoryIsRoutedByOwnerThenPlaceThenDefault(t *testing.T) {
	document := Document{
		Pools:      map[string]string{"work": "w1", "home": "h1", "lab": "l1"},
		Routes:     []string{"ac*=work", "Lab-?=lab", "acme=home"},
		PathRoutes: []string{"/srv/work=work", "~/lab=lab"},
		Default:    "home",
	}
	rows := []struct {
		what      string
		directory string
		remotes   func(string) Remotes
		want      Resolution
	}{
		{"an owner a route names", "/elsewhere", remotesOf("origin git@github.com:acme/widgets.git"),
			Resolution{"work", StateMatched, "remote 'origin' owner 'acme' matches route 'ac*'"}},
		{"an owner in another case", "/elsewhere", remotesOf("origin https://github.com/ACME/widgets"),
			Resolution{"work", StateMatched, "remote 'origin' owner 'ACME' matches route 'ac*'"}},
		{"a pattern in another case", "/elsewhere", remotesOf("origin https://github.com/lab-7/x"),
			Resolution{"lab", StateMatched, "remote 'origin' owner 'lab-7' matches route 'Lab-?'"}},
		{"a fork whose upstream a route names", "/elsewhere", remotesOf("origin git@github.com:me/widgets.git", "upstream git@github.com:acme/widgets.git"),
			Resolution{"work", StateMatched, "remote 'upstream' owner 'acme' matches route 'ac*'"}},
		{"the first route wins over the first remote", "/elsewhere", remotesOf("origin git@github.com:lab-1/x.git", "upstream git@github.com:acme/x.git"),
			Resolution{"work", StateMatched, "remote 'upstream' owner 'acme' matches route 'ac*'"}},
		{"a GitHub remote no route names, under a path route", "/srv/work/fork", remotesOf("origin git@github.com:someone/x.git"),
			Resolution{"home", StateDefault, "no route matched any remote — CLAUDE_TENANT_DEFAULT"}},
		{"a GitHub URL nobody can read, under a path route", "/srv/work/odd", remotesOf("origin https://github.com/onlyowner"),
			Resolution{"home", StateDefault, "remote 'origin' looks like GitHub but its URL could not be parsed — not routed by path — CLAUDE_TENANT_DEFAULT"}},
		{"a remote on another host, under a path route", "/srv/work/mirror", remotesOf("origin git@gitlab.com:acme/x.git"),
			Resolution{"work", StateMatched, "no route matched any remote — under path route '/srv/work'"}},
		{"no repository, at a path route", "/srv/work", noRepository,
			Resolution{"work", StateMatched, "not a git repository — no remote to route on — under path route '/srv/work'"}},
		{"no repository, beside a path route", "/srv/work-other", noRepository,
			Resolution{"home", StateDefault, "not a git repository — no remote to route on — CLAUDE_TENANT_DEFAULT"}},
		{"no repository, under the home directory", fixtureHome + "/lab/notes", noRepository,
			Resolution{"lab", StateMatched, "not a git repository — no remote to route on — under path route '~/lab'"}},
		{"a repository with no remote", "/elsewhere", func(string) Remotes { return Remotes{State: RemotesNone} },
			Resolution{"home", StateDefault, "git repository with no remotes — nothing to route on — CLAUDE_TENANT_DEFAULT"}},
		{"a repository git cannot read", "/srv/work/broken", func(string) Remotes {
			return Remotes{State: RemotesGitError, Fault: "fatal: bad config line 1 in file .git/config"}
		}, Resolution{"", StateGitError, "git could not read '/srv/work/broken' — the remote is UNKNOWN, so no tenant was selected: fatal: bad config line 1 in file .git/config"}},
		{"a git that failed and said nothing", "/srv/work/broken", func(string) Remotes { return Remotes{State: RemotesGitError} },
			Resolution{"", StateGitError, "git could not read '/srv/work/broken' — the remote is UNKNOWN, so no tenant was selected: (no message)"}},
	}
	for _, row := range rows {
		if got := document.Resolve(row.directory, fixtureHome, row.remotes); got != row.want {
			t.Errorf("%s:\n got  %+v\n want %+v", row.what, got, row.want)
		}
	}
}

func TestNothingMatchedAndNoDefaultIsNoTenant(t *testing.T) {
	document := Document{Pools: map[string]string{"work": "w1"}, PathRoutes: []string{"/srv/work=work"}}
	got := document.Resolve("/elsewhere", fixtureHome, noRepository)
	want := Resolution{State: StateNone, Why: "not a git repository — no remote to route on, and CLAUDE_TENANT_DEFAULT is unset"}
	if got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestAPathRouteFollowsLinksOnBothSides(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatalf("resolving the test's directory: %v", err)
	}
	checkout := filepath.Join(root, "real", "checkout")
	if err := os.MkdirAll(checkout, 0o755); err != nil {
		t.Fatalf("creating the checkout: %v", err)
	}
	for link, target := range map[string]string{"work": "real", "elsewhere": "real/checkout"} {
		if err := os.Symlink(filepath.Join(root, target), filepath.Join(root, link)); err != nil {
			t.Fatalf("linking %s: %v", link, err)
		}
	}
	document := Document{Pools: map[string]string{"work": "w1"}, PathRoutes: []string{filepath.Join(root, "work") + "=work"}}
	for _, directory := range []string{checkout, filepath.Join(root, "work", "checkout"), filepath.Join(root, "elsewhere")} {
		if got := document.Resolve(directory, fixtureHome, noRepository); got.Tenant != "work" || got.State != StateMatched {
			t.Errorf("%s was not found under the linked path route: %+v", directory, got)
		}
	}
}

func TestAnOwnerIsReadFromEveryFormGitAccepts(t *testing.T) {
	rows := []struct{ url, owner, kind string }{
		{"git@github.com:acme/widgets.git", "acme", RemoteOnGitHub},
		{"github.com:acme/widgets", "acme", RemoteOnGitHub},
		{"ssh://git@github.com/acme/widgets.git", "acme", RemoteOnGitHub},
		{"ssh://git@ssh.github.com:443/acme/widgets.git", "acme", RemoteOnGitHub},
		{"https://github.com/acme/widgets", "acme", RemoteOnGitHub},
		{"https://someone:secret@github.com/acme/widgets.git", "acme", RemoteOnGitHub},
		{"git://GitHub.com/acme/widgets.git", "acme", RemoteOnGitHub},
		{"git@github-work:acme/widgets.git", "acme", RemoteOnGitHub},
		{"git@github.com:/acme/widgets.git", "acme", RemoteOnGitHub},
		{"git@gitlab.com:acme/widgets.git", "", RemoteNotGitHub},
		{"https://github.example.com/acme/widgets", "", RemoteNotGitHub},
		{"/srv/git/widgets.git", "", RemoteNotGitHub},
		{"widgets", "", RemoteNotGitHub},
		{"https://github.com/onlyowner", "", RemoteUnparsable},
		{"https://github.com", "", RemoteUnparsable},
		{"git@github.com:widgets.git", "", RemoteUnparsable},
		{"git@github.com:/widgets", "", RemoteUnparsable},
		{"https://github.com//widgets", "", RemoteUnparsable},
		{"", "", RemoteUnparsable},
	}
	for _, row := range rows {
		if owner, kind := OwnerOf(row.url); owner != row.owner || kind != row.kind {
			t.Errorf("%q: got owner %q, kind %q; want owner %q, kind %q", row.url, owner, kind, row.owner, row.kind)
		}
	}
}

// scriptedGit answers git's two questions from a script: what the first prints and exits with,
// and whether the second finds a repository.
func scriptedGit(printed string, exitCode int, isRepository bool) GitRunner {
	return func(_ string, arguments ...string) (string, int) {
		if arguments[0] == isRepositoryQuestion[0] {
			if isRepository {
				return ".git\n", gitFoundAMatch
			}
			return "fatal: not a git repository (or any of the parent directories): .git\n", 128
		}
		return printed, exitCode
	}
}

func TestRemotesAreReadFromWhatGitPrints(t *testing.T) {
	rows := []struct {
		what string
		git  GitRunner
		want Remotes
	}{
		{"two remotes", scriptedGit("remote.origin.url git@github.com:me/x.git\nremote.up.stream.url https://gitlab.com/acme/x\n", 0, true),
			Remotes{State: RemotesRead, List: []Remote{
				{"origin", "git@github.com:me/x.git", "me", RemoteOnGitHub},
				{"up.stream", "https://gitlab.com/acme/x", "", RemoteNotGitHub},
			}}},
		{"a warning among the remotes", scriptedGit("warning: something about the config\nremote.origin.url git@github.com:me/x.git\n", 0, true),
			Remotes{State: RemotesRead, List: []Remote{{"origin", "git@github.com:me/x.git", "me", RemoteOnGitHub}}}},
		{"a URL that holds a space", scriptedGit("remote.origin.url /srv/my repos/x\n", 0, true),
			Remotes{State: RemotesRead, List: []Remote{{"origin", "/srv/my repos/x", "", RemoteNotGitHub}}}},
		{"a repository with no remote", scriptedGit("", 1, true), Remotes{State: RemotesNone}},
		{"a directory that is no repository", scriptedGit("", 1, false), Remotes{State: RemotesNoRepository}},
		{"only a warning, in a repository", scriptedGit("warning: nothing to see\n", 0, true), Remotes{State: RemotesNone}},
		{"a repository git cannot read", scriptedGit("fatal: bad config line 3 in file .git/config\nhint: fix it\n", 128, true),
			Remotes{State: RemotesGitError, Fault: "fatal: bad config line 3 in file .git/config"}},
		{"a git that failed and said nothing", scriptedGit("", 129, true),
			Remotes{State: RemotesGitError, Fault: "git exited 129 with no message"}},
		{"a git that could not be started", scriptedGit("exec: \"git\": executable file not found in $PATH", gitNotStarted, false),
			Remotes{State: RemotesGitError, Fault: "exec: \"git\": executable file not found in $PATH"}},
	}
	for _, row := range rows {
		if got := ReadRemotes("/anywhere", row.git); !reflect.DeepEqual(got, row.want) {
			t.Errorf("%s:\n got  %+v\n want %+v", row.what, got, row.want)
		}
	}
}
