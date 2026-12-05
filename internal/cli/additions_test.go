package cli

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/ZviBaratz/seat-usher/internal/reference"
)

// What the additions' scenes are built with.
const (
	// verdictModel is a model with a weekly window of its own in the fixture's caches.
	verdictModel = "fable"
	// staleCacheAgeSeconds is older than the ranker believes a reading for.
	staleCacheAgeSeconds = 4000
	// builderMarkerName is the file a marking builder leaves when it is run.
	builderMarkerName = "builder-was-run"
)

// ledgerOf reads the round-robin ledger a scene's runs left, and whether there is one.
func ledgerOf(t *testing.T, scene *scene) (string, bool) {
	t.Helper()
	return ledgerIn(t, scene.home)
}

// addMarkingBuilder writes a builder that leaves a marker when it is run, and returns its path
// and the marker's.
func addMarkingBuilder(t *testing.T, scene *scene) (builder, marker string) {
	t.Helper()
	marker = filepath.Join(scene.home.Dir, builderMarkerName)
	return scene.addBuilder(t, "#!/bin/sh\n: > '"+marker+"'\nprintf '%s' /built\n"), marker
}

func TestAPickCanLeaveTheAccountDirectoryToItsCaller(t *testing.T) {
	plain := newScene(t)
	plain.addSeat(t, "a1", "5.0")
	plain.run("--json")
	wantLedger, hasLedger := ledgerOf(t, plain)
	if !hasLedger {
		t.Fatalf("a plain pick left no ledger to compare with")
	}

	rows := []struct {
		what        string
		arguments   []string
		hasBuilder  bool
		wantsLedger bool
	}{
		{"alone", []string{"--json", "--no-account-dir"}, false, true},
		{"beside a builder, which is then not run", []string{"--json", "--no-account-dir"}, true, true},
		{"for a strict caller", []string{"--json", "--strict", "--no-account-dir"}, true, true},
		{"beside --dry-run, which still writes no ledger", []string{"--json", "--dry-run", "--no-account-dir"}, true, false},
	}
	for _, row := range rows {
		scene := newScene(t)
		scene.addSeat(t, "a1", "5.0")
		arguments, marker := row.arguments, ""
		if row.hasBuilder {
			var builder string
			builder, marker = addMarkingBuilder(t, scene)
			arguments = append(arguments, "--account-dir-builder", builder)
		}
		answer := scene.run(arguments...)
		object := decoded(t, answer)
		if answer.exitCode != 0 || object["profile"] != "a1" || object["config_dir"] != nil {
			t.Errorf("%s: got exit %d, seat %v and config_dir %v; want the seat and no directory",
				row.what, answer.exitCode, object["profile"], object["config_dir"])
		}
		if warnings := strings.Join(warningsOf(object), "\n"); strings.Contains(warnings, "could not build") {
			t.Errorf("%s: warned about a directory nobody asked for: %s", row.what, warnings)
		}
		if marker != "" && linesOf(t, marker) != nil {
			t.Errorf("%s: the builder was run", row.what)
		}
		ledger, hasLedger := ledgerOf(t, scene)
		if hasLedger != row.wantsLedger || (row.wantsLedger && ledger != wantLedger) {
			t.Errorf("%s: the ledger is %q (written: %v); want what a plain pick leaves, %q (written: %v)",
				row.what, ledger, hasLedger, wantLedger, row.wantsLedger)
		}
		request := journalEntryOf(t, scene.journalLines(t)[0])["request"].(map[string]any)
		if request["no_account_dir"] != true {
			t.Errorf("%s: the journal's request says no_account_dir is %v", row.what, request["no_account_dir"])
		}
	}
}

func TestAPickByNameThatBuildsNoDirectoryPrintsTheSeatAlone(t *testing.T) {
	scene := newScene(t)
	scene.addSeat(t, "a1", "5.0")
	answer := scene.run("--no-account-dir")
	if answer.exitCode != 0 || answer.stdout != "a1\n" || answer.stderr != "" {
		t.Errorf("got exit %d, %q and %q; want the seat's name and nothing else", answer.exitCode, answer.stdout, answer.stderr)
	}
}

func TestAPickThatAsksForADirectorySaysItInTheJournal(t *testing.T) {
	scene := newScene(t)
	scene.addSeat(t, "a1", "5.0")
	scene.run("--json")
	request := journalEntryOf(t, scene.journalLines(t)[0])["request"].(map[string]any)
	if request["no_account_dir"] != false {
		t.Errorf("the journal's request says no_account_dir is %v for a pick that asked for a directory", request["no_account_dir"])
	}
}

// verdictRow is one seat, and what the ranker is expected to say of it.
type verdictRow struct {
	what string
	// build puts the seat into the scene, or does nothing for a name clauth does not know.
	build func(t *testing.T, scene *scene)
	model string
	// wantVerdict is the whole text. wantWhy and wantWall are nil where the object says null.
	wantVerdict, wantClass string
	wantWhy, wantWall      any
	wantRegistered         bool
}

// seatWith registers a1 with a usage cache written half a minute before the scene's moment.
func seatWith(cache func(now int64) string) func(t *testing.T, scene *scene) {
	return func(t *testing.T, scene *scene) {
		t.Helper()
		scene.home.AddProfile(t, "a1", cache(scene.moment))
		scene.home.SetCacheAge(t, "a1", scene.moment, sceneCacheAgeSeconds)
	}
}

// spentWeek is an aggregate week used up, resetting in two and a half days.
func spentWeek(now int64) string {
	return reference.Window(now, "100.0", reference.HealthyWeekResetSeconds)
}

// verdictRows are the seats a verdict is asked about, for scenes whose clock stands at now.
func verdictRows(now int64) []verdictRow {
	teamSeat := func(seat reference.TeamSeat) func(t *testing.T, scene *scene) {
		seat.FetchedSecondsAgo = sceneCacheAgeSeconds
		return seatWith(seat.Cache)
	}
	maxSeatSpentForFable := seatWith(reference.MaxSeat{Week: "30.0", FableWeek: "100.0", FetchedSecondsAgo: sceneCacheAgeSeconds}.Cache)
	return []verdictRow{
		{
			what: "a seat with room", build: teamSeat(reference.TeamSeat{}),
			wantVerdict: "eligible", wantClass: "eligible", wantRegistered: true,
		},
		{
			what: "a seat whose 5h window is used up", build: teamSeat(reference.TeamSeat{FiveHourUtilization: "99.0"}),
			wantVerdict: "exhausted:5h window 99% used", wantClass: "exhausted", wantWhy: "5h window 99% used", wantWall: "5h", wantRegistered: true,
		},
		{
			what:        "a seat whose week is spent with nothing to bill past it",
			build:       teamSeat(reference.TeamSeat{SevenDay: spentWeek(now), Spend: reference.SpendAtLimit}),
			wantVerdict: "exhausted:weekly window 100% used and no spend headroom", wantClass: "exhausted",
			wantWhy: "weekly window 100% used and no spend headroom", wantWall: "week", wantRegistered: true,
		},
		{
			// The class tests the 5h window first and the wall's name puts the longer wall first.
			what:        "a seat behind its 5h window and its week at once",
			build:       teamSeat(reference.TeamSeat{FiveHourUtilization: "99.0", SevenDay: spentWeek(now), Spend: reference.SpendAtLimit}),
			wantVerdict: "exhausted:5h window 99% used", wantClass: "exhausted", wantWhy: "5h window 99% used", wantWall: "week", wantRegistered: true,
		},
		{
			what:        "a seat whose week is spent and that bills past it",
			build:       teamSeat(reference.TeamSeat{SevenDay: spentWeek(now), Spend: reference.SpendWithRoom}),
			wantVerdict: "eligible", wantClass: "eligible", wantRegistered: true,
		},
		{
			what: "a seat whose window for the session's model is used up", build: maxSeatSpentForFable, model: verdictModel,
			wantVerdict: "exhausted:7d fable window 100% used and no spend limit configured", wantClass: "exhausted",
			wantWhy: "7d fable window 100% used and no spend limit configured", wantWall: "model", wantRegistered: true,
		},
		{
			what: "the same seat, asked about with no model", build: maxSeatSpentForFable,
			wantVerdict: "eligible", wantClass: "eligible", wantRegistered: true,
		},
		{
			what: "a seat that was never measured",
			build: func(t *testing.T, scene *scene) {
				scene.home.AddProfile(t, "a1", reference.NoUsageCache)
			},
			wantVerdict: "unknown:no usage reading", wantClass: "unknown", wantWhy: "no usage reading", wantRegistered: true,
		},
		{
			what: "a seat whose reading is too old to rank on",
			build: func(t *testing.T, scene *scene) {
				scene.home.AddProfile(t, "a1", reference.TeamSeat{FetchedSecondsAgo: staleCacheAgeSeconds}.Cache(now))
				scene.home.SetCacheAge(t, "a1", now, staleCacheAgeSeconds)
			},
			wantVerdict: "unknown:usage reading is 4000s old", wantClass: "unknown", wantWhy: "usage reading is 4000s old", wantRegistered: true,
		},
		{
			what: "a directory clauth left behind, with no credential in it",
			build: func(t *testing.T, scene *scene) {
				scene.home.AddProfileWithoutCredential(t, "a1", reference.TeamSeat{}.Cache(now))
			},
			wantVerdict: "excluded:no credential", wantClass: "excluded", wantWhy: "no credential", wantRegistered: true,
		},
		{
			what: "a name clauth does not know", build: func(*testing.T, *scene) {},
			wantVerdict: "excluded:no credential", wantClass: "excluded", wantWhy: "no credential", wantRegistered: false,
		},
		{
			what: "a seat clauth has quarantined",
			build: func(t *testing.T, scene *scene) {
				teamSeat(reference.TeamSeat{})(t, scene)
				scene.home.Quarantine(t, "a1")
			},
			wantVerdict: "excluded:auth broken — clauth login a1", wantClass: "excluded", wantWhy: "auth broken — clauth login a1", wantRegistered: true,
		},
		{
			what: "a seat that is switched off",
			build: func(t *testing.T, scene *scene) {
				teamSeat(reference.TeamSeat{})(t, scene)
				scene.home.WriteProfileConfig(t, "a1", "disabled = true\n")
			},
			wantVerdict: "excluded:disabled", wantClass: "excluded", wantWhy: "disabled", wantRegistered: true,
		},
	}
}

func TestAVerdictIsTheRankersOnOneNamedSeat(t *testing.T) {
	for _, row := range verdictRows(sceneMoment) {
		scene := newScene(t)
		row.build(t, scene)
		arguments := []string{"--verdict", "a1"}
		if row.model != "" {
			arguments = append(arguments, "--model", row.model)
		}
		answer := scene.run(arguments...)
		if answer.exitCode != 0 || answer.stderr != "" {
			t.Errorf("%s: got exit %d and %q on standard error; a verdict is an answer whatever it says", row.what, answer.exitCode, answer.stderr)
		}
		object := decoded(t, answer)
		want := map[string]any{
			"profile": "a1", "verdict": row.wantVerdict, "class": row.wantClass, "why": row.wantWhy,
			"wall": row.wantWall, "registered": row.wantRegistered,
		}
		if row.model != "" {
			want["model"] = row.model
		} else {
			want["model"] = nil
		}
		for key, wantValue := range want {
			if object[key] != wantValue {
				t.Errorf("%s: %s is %v, want %v", row.what, key, object[key], wantValue)
			}
		}
		if _, hasLedger := ledgerOf(t, scene); hasLedger {
			t.Errorf("%s: a verdict wrote the ledger", row.what)
		}
		if lines := scene.journalLines(t); lines != nil {
			t.Errorf("%s: a verdict wrote the journal: %v", row.what, lines)
		}
	}
}

func TestAVerdictIsOneObjectWithTheReadingItRestsOn(t *testing.T) {
	scene := newScene(t)
	seatWith(reference.MaxSeat{Week: "30.0", FableWeek: "100.0", FetchedSecondsAgo: sceneCacheAgeSeconds}.Cache)(t, scene)
	answer := scene.run("--verdict", "a1", "--model", verdictModel)
	weekResetsAt := reference.JSONText(decoded(t, answer)["resets_at"].(map[string]any)["weekly"])
	want := strings.Join([]string{
		`{`,
		`  "profile": "a1",`,
		`  "model": "fable",`,
		`  "registered": true,`,
		`  "verdict": "exhausted:7d fable window 100% used and no spend limit configured",`,
		`  "class": "exhausted",`,
		`  "why": "7d fable window 100% used and no spend limit configured",`,
		`  "wall": "model",`,
		`  "tier": "Max",`,
		`  "usage": {`,
		`    "five_hour": null,`,
		`    "weekly": 30,`,
		`    "cache_age_s": 30,`,
		`    "spend": "disabled",`,
		`    "model_window": {`,
		`      "label": "7d fable",`,
		`      "utilization": 100,`,
		`      "resets_at": ` + weekResetsAt + `,`,
		// The window's own state, as a pick's answer reports it: the verdict on it is the class.
		`      "state": "live"`,
		`    }`,
		`  },`,
		`  "resets_at": {`,
		`    "five_hour": null,`,
		`    "weekly": ` + weekResetsAt,
		`  }`,
		`}`,
		``,
	}, "\n")
	if answer.stdout != want {
		t.Errorf("got:\n%s\nwant:\n%s", answer.stdout, want)
	}
	if !strings.HasPrefix(weekResetsAt, `"20`) || !strings.HasSuffix(weekResetsAt, `Z"`) {
		t.Errorf("the week's reset is %s, want an instant in UTC", weekResetsAt)
	}
}

func TestAVerdictTakesWhatAWrapperAlwaysPasses(t *testing.T) {
	scene := newScene(t)
	scene.addSeat(t, "a1", "5.0")
	builder, marker := addMarkingBuilder(t, scene)
	scene.stdin = "not a pool table"
	answer := scene.run("--program", "caller", "--pool-table", standardInput, "--account-dir-builder", builder, "--json", "--verdict", "a1")
	if answer.exitCode != 0 || answer.stderr != "" || decoded(t, answer)["verdict"] != "eligible" {
		t.Errorf("got exit %d, %q and %q; want the verdict", answer.exitCode, answer.stdout, answer.stderr)
	}
	if linesOf(t, marker) != nil {
		t.Errorf("a verdict ran the builder")
	}
	if scene.gitRuns != 0 {
		t.Errorf("a verdict asked git %d times", scene.gitRuns)
	}
}

func TestAVerdictRefusesWhatWouldShapeAPick(t *testing.T) {
	const (
		nameFault  = "--verdict needs a seat's name (letters, digits, - _ and .), got '"
		shapeFault = "--verdict asks about one seat as it stands: only --model may shape the question"
	)
	rows := []struct {
		arguments []string
		wantFault string
	}{
		{[]string{"--verdict"}, "--verdict needs a seat's name"},
		{[]string{"--verdict="}, "--verdict needs a seat's name"},
		{[]string{"--verdict", "../a1"}, nameFault + "../a1'"},
		{[]string{"--verdict", "a/1"}, nameFault + "a/1'"},
		{[]string{"--verdict", "a 1"}, nameFault + "a 1'"},
		{[]string{"--verdict", "."}, nameFault + ".'"},
		{[]string{"--verdict", ".."}, nameFault + "..'"},
		{[]string{"--verdict", "a1", "--profile", "a1"}, shapeFault},
		{[]string{"--verdict", "a1", "--tenant", "t1"}, shapeFault},
		{[]string{"--verdict", "a1", "--dir", "/srv"}, shapeFault},
		{[]string{"--verdict", "a1", "--strict"}, shapeFault},
		{[]string{"--verdict", "a1", "--force"}, shapeFault},
		{[]string{"--verdict", "a1", "--explain"}, shapeFault},
		{[]string{"--verdict", "a1", "--dry-run"}, shapeFault},
		{[]string{"--verdict", "a1", "--effort", "high"}, shapeFault},
		{[]string{"--verdict", "a1", "--est-minutes", "45"}, shapeFault},
		{[]string{"--verdict", "a1", "--est-minutes=30"}, shapeFault},
		{[]string{"--verdict", "a1", "--no-account-dir"}, shapeFault},
		{[]string{"--verdict", "a1", "--json", "--json-5h-limit"}, shapeFault},
		{[]string{"--verdict", "a1", "--gate", "--model", "m", "--effort", "e"}, shapeFault},
	}
	for _, row := range rows {
		scene := newScene(t)
		scene.addSeat(t, "a1", "5.0")
		answer := scene.run(row.arguments...)
		wantStderr := "seat-usher: " + row.wantFault + "\n" + ContractUsage("seat-usher") + AdditionsUsage()
		if answer.exitCode != ExitUsage || answer.stdout != "" || answer.stderr != wantStderr {
			t.Errorf("%v: got exit %d, %q and a standard error that starts %q; want exit %d and the fault %q",
				row.arguments, answer.exitCode, answer.stdout, firstLine(answer.stderr), ExitUsage, row.wantFault)
		}
	}
}

// firstLine is a text's first line.
func firstLine(text string) string {
	line, _, _ := strings.Cut(text, "\n")
	return line
}

func TestASeatNameWithDotsInItIsAName(t *testing.T) {
	for _, name := range []string{"work-0", "home_1", "a.b", "...", "A1"} {
		answer := newScene(t).run("--verdict", name)
		if answer.exitCode != 0 || decoded(t, answer)["profile"] != name {
			t.Errorf("--verdict %s: got exit %d and %q", name, answer.exitCode, answer.stderr)
		}
	}
}

// resolvedTable is a pool table of two tenants whose default is t1, with a caller's resolution.
func resolvedTable(resolution string) string {
	return `{"pools":{"t1":"a1","t2":"b2"},"default":"t1","resolution":` + resolution + `}`
}

func TestACallersOwnResolutionIsTakenAsItIs(t *testing.T) {
	const refusal = " — refusing to widen the pool to every account"
	rows := []struct {
		what       string
		resolution string
		arguments  []string
		wantExit   int
		// wantSeat, wantTenant and wantState are nil where the answer says null.
		wantSeat, wantTenant, wantState any
		wantReason                      string
		wantsGit                        bool
	}{
		{
			what: "a tenant the caller matched", resolution: `{"tenant":"t2","state":"matched","why":"owner acme"}`,
			wantSeat: "b2", wantTenant: "t2", wantState: "matched",
		},
		{
			what: "a tenant with no state beside it", resolution: `{"tenant":"t2"}`,
			wantSeat: "b2", wantTenant: "t2", wantState: nil,
		},
		{
			what: "a resolver that could not ask git", resolution: `{"tenant":"","state":"git-error","why":"git exited 128: boom"}`,
			wantExit: 4, wantState: "git-error",
			wantReason: "the tenant table is configured but resolved nothing (git-error: git exited 128: boom)" + refusal,
		},
		{
			what: "a state seat-usher's own resolver never gives", resolution: `{"state":"unsupported","why":"no owner parser is loaded"}`,
			wantExit: 4, wantState: "unsupported",
			wantReason: "the tenant table is configured but resolved nothing (unsupported: no owner parser is loaded)" + refusal,
		},
		{
			what: "a resolution that says nothing", resolution: `{}`,
			wantExit: 4, wantState: nil,
			wantReason: "the tenant table is configured but resolved nothing (no state)" + refusal,
		},
		{
			what: "a tenant the table does not hold", resolution: `{"tenant":"t9","state":"matched"}`,
			wantExit: 4, wantTenant: "t9", wantState: "matched",
			wantReason: "tenant 't9' has no CLAUDE_TENANT_POOL entry" + refusal,
		},
		{
			what: "a tenant named on the command line beside it", resolution: `{"tenant":"t2","state":"matched"}`,
			arguments: []string{"--tenant", "t1"}, wantSeat: "a1", wantTenant: "t1", wantState: nil,
		},
		{
			what: "no resolution, which leaves the resolving here", resolution: `null`,
			wantSeat: "a1", wantTenant: "t1", wantState: "default", wantsGit: true,
		},
	}
	for _, row := range rows {
		scene := newScene(t)
		scene.addSeat(t, "a1", "5.0")
		scene.addSeat(t, "b2", "50.0")
		scene.stdin = resolvedTable(row.resolution)
		answer := scene.run(append([]string{"--dry-run", "--json", "--pool-table", standardInput}, row.arguments...)...)
		object := decoded(t, answer)
		if answer.exitCode != row.wantExit || object["profile"] != row.wantSeat || object["tenant"] != row.wantTenant || object["tenant_state"] != row.wantState {
			t.Errorf("%s: got exit %d, seat %v, tenant %v (%v); want exit %d, seat %v, tenant %v (%v)", row.what,
				answer.exitCode, object["profile"], object["tenant"], object["tenant_state"], row.wantExit, row.wantSeat, row.wantTenant, row.wantState)
		}
		if row.wantReason != "" && object["reason"] != row.wantReason {
			t.Errorf("%s: the reason is %q, want %q", row.what, object["reason"], row.wantReason)
		}
		if wasGitAsked := scene.gitRuns > 0; wasGitAsked != row.wantsGit {
			t.Errorf("%s: git was asked %d times; asked at all should be %v", row.what, scene.gitRuns, row.wantsGit)
		}
	}
}

func TestAResolutionOfTheWrongShapeIsAnUnusableTable(t *testing.T) {
	for _, resolution := range []string{`"t2"`, `["t2"]`, `{"tenant":7}`} {
		scene := newScene(t)
		scene.addSeat(t, "a1", "5.0")
		scene.stdin = resolvedTable(resolution)
		answer := scene.run("--dry-run", "--json", "--pool-table", standardInput)
		object := decoded(t, answer)
		reason, _ := object["reason"].(string)
		if answer.exitCode != 4 || object["state"] != "bad-table" || object["profile"] != nil ||
			!strings.HasPrefix(reason, "the pool table is not the JSON document seat-usher reads: ") {
			t.Errorf("resolution %s: got exit %d, state %v, seat %v and reason %q; want exit 4 and an unusable table",
				resolution, answer.exitCode, object["state"], object["profile"], reason)
		}
	}
}

// A caller that resolves no directory at all hands over a resolution that names no tenant. The
// pick is then the flat pool's, as it is in the picker for a caller that passes no directory, and
// never the table's default tenant.
func TestAResolutionThatNamesNoTenantPicksFromTheFlatPool(t *testing.T) {
	scene := newScene(t)
	scene.addSeat(t, "a1", "5.0")
	scene.addSeat(t, "b2", "50.0")
	scene.stdin = `{"pools":{"t1":"a1"},"default":"t1","flat_pool":["b2"],"resolution":{"tenant":"","state":"","why":""}}`
	answer := scene.run("--dry-run", "--json", "--pool-table", standardInput)
	object := decoded(t, answer)
	if answer.exitCode != 0 || object["profile"] != "b2" || object["tenant"] != nil {
		t.Errorf("got exit %d, seat %v and tenant %v; want the flat pool's seat b2 and no tenant", answer.exitCode, object["profile"], object["tenant"])
	}
	if scene.gitRuns != 0 {
		t.Errorf("git was asked %d times about a directory the caller chose not to resolve", scene.gitRuns)
	}
}
