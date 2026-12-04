package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ZviBaratz/seat-usher/internal/reference"
)

// Files of a seat's store that the canary is planted in, under the seat's directory.
const (
	credentialFileName       = "credentials.json"
	hiddenCredentialFileName = "." + credentialFileName
)

// canaryRuns are command lines that between them reach every way the command answers: by name, as
// JSON, explained, gated, pinned, refused, and with an account directory built.
var canaryRuns = [][]string{
	{"--dry-run"},
	{"--dry-run", "--json"},
	{"--dry-run", "--explain"},
	{"--json", "--explain"},
	{"--strict", "--json", "--explain"},
	{"--dry-run", "--json", "--explain", "--model", sideModel},
	{"--dry-run", "--json", "--explain", "--gate", "--model", sideModel, "--effort", sideEffort},
	{"--profile", "a1", "--json", "--explain", "--gate", "--model", sideModel, "--effort", sideEffort, "--est-minutes", "600"},
	{"--profile", "spent", "--json", "--explain"},
	{"--profile", "spent", "--dry-run"},
	{"--profile", "nobody", "--json"},
	{"--tenant", "t1", "--json", "--explain"},
	{"--tenant", "nobody", "--json", "--explain"},
	{"--dir", "/srv/work", "--json", "--explain"},
	{"--nope"},
	{"--help"},
}

// canaryRunsWithNoPick is how many of canaryRuns end before a pick: the usage fault and the help.
const canaryRunsWithNoPick = 2

// TestNoCredentialReachesAStreamOrTheJournal plants a string shaped like a credential in every
// seat's credential file, and in every other file of the seats' store, and runs the command every
// way it answers. The string may appear on neither stream and in no journal line.
//
// The credential file is the one that matters, and the command never opens it: it asks only
// whether the file is there. The other plants pin that nothing read from the store is passed on
// whole.
func TestNoCredentialReachesAStreamOrTheJournal(t *testing.T) {
	canary, secret := reference.FakeCredentialCanary(), reference.FakeSecretValue()
	credential := `{"claudeAiOauth":{"accessToken":"` + canary + `","refreshToken":"` + secret + `"}}` + "\n"
	poolTable := `{"pools":{"t1":"a1 spent"},"default":"t1","rates":{"` + sideModel + ":" + sideEffort + `":"20"}}`
	for _, table := range []string{"", poolTable} {
		scene := newScene(t)
		scene.stdin = table
		scene.addSeat(t, "a1", "5.0")
		scene.addSeat(t, "spent", "100.0")
		for _, profile := range []string{"a1", "spent"} {
			directory := filepath.Join(".clauth", "profiles", profile)
			scene.home.WriteFile(t, filepath.Join(directory, credentialFileName), credential)
			scene.home.WriteFile(t, filepath.Join(directory, hiddenCredentialFileName), credential)
			scene.home.WriteProfileConfig(t, profile, "token = \""+canary+"\"\n")
			planted := strings.Replace(readFixtureFile(t, scene, reference.UsageCachePath(profile)), "{",
				`{"access_token":"`+canary+`","note":"`+secret+`",`, 1)
			scene.home.WriteFile(t, reference.UsageCachePath(profile), planted)
			scene.home.SetCacheAge(t, profile, sceneMoment, sceneCacheAgeSeconds)
		}
		scene.home.WriteProfileList(t, "auth_broken = []\n# "+canary+"\ntoken = \""+secret+"\"\n")
		builder := scene.addBuilder(t, sideBuilderThatBuilds)

		for _, run := range canaryRuns {
			arguments := append([]string{"--account-dir-builder", builder}, run...)
			if table != "" {
				arguments = append([]string{"--pool-table", standardInput}, arguments...)
			}
			answer := scene.run(arguments...)
			for name, stream := range map[string]string{"standard output": answer.stdout, "standard error": answer.stderr} {
				if strings.Contains(stream, canary) || strings.Contains(stream, secret) {
					t.Errorf("seat-usher %s: a planted credential came out on %s", strings.Join(arguments, " "), name)
				}
			}
		}
		lines := scene.journalLines(t)
		if wantLines := len(canaryRuns) - canaryRunsWithNoPick; len(lines) != wantLines {
			t.Errorf("%d runs that make a pick left %d journal lines", wantLines, len(lines))
		}
		for _, line := range lines {
			if strings.Contains(line, canary) || strings.Contains(line, secret) {
				t.Errorf("a planted credential reached the journal")
			}
		}
	}
}

// readFixtureFile reads one file of a scene's fixture.
func readFixtureFile(t *testing.T, scene *scene, relativePath string) string {
	t.Helper()
	content, err := os.ReadFile(filepath.Join(scene.home.Dir, relativePath))
	if err != nil {
		t.Fatalf("reading the fixture's %s: %v", relativePath, err)
	}
	return string(content)
}
