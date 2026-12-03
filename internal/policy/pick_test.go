package policy

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/ZviBaratz/seat-usher/internal/locktest"
	"github.com/ZviBaratz/seat-usher/internal/reference"
	"github.com/ZviBaratz/seat-usher/internal/tenants"
	"github.com/ZviBaratz/seat-usher/internal/tuning"
)

// Resets the rows use, in seconds from now.
const (
	inTwelveHours = 43200
	inOneDay      = 86400
	inFiveDays    = 432000
	inSixDays     = 518400
)

// holdersOnTheBusySeat is how many live sessions the crowding row puts on one seat.
const holdersOnTheBusySeat = 11

// spentWeekLive is a week that is spent and still running.
func spentWeekLive(now int64) string {
	return reference.Window(now, "100.0", inOneDay)
}

// The table's first rows of the one code path: tiers are ranks, and a measurement outranks none.
func TestPickRanksTiersBeforeScores(t *testing.T) {
	scene := newScene(t).seat(t, "a1", fiveHourAt("10.0")).seat(t, "b2", reference.NoUsageCache)
	wantSummary(t, "an eligible seat beats an unreadable one outright", scene.pick(interactive), "0:a1:picked:eligible")

	scene = newScene(t).seat(t, "a1", reference.NoUsageCache).seat(t, "b2", reference.NoUsageCache)
	wantSummary(t, "with only unreadable seats one is still chosen, as class unknown", scene.pick(interactive), "0:*:picked:unknown")

	scene = newScene(t).seat(t, "a1", reference.NoUsageCache).seat(t, "b2", fiveHourAndWeek("96.0", "100.0"))
	wantSummary(t, "a measured near-spent seat still beats an unreadable one", scene.pick(interactive), "*:b2:*:weekly-spent")

	scene = newScene(t).seat(t, "a1", reference.NoUsageCache).seat(t, "b2", fiveHourAndWeek("5.0", "100.0"))
	wantSummary(t, "weekly-spent outranks unknown, because a measurement outranks its absence", scene.pick(interactive), "*:b2:*:weekly-spent")
}

// The weekly axis: consume-first inside the eligible tier, and a spent week as a tier of its own.
func TestPickWeighsTheWeek(t *testing.T) {
	scene := newScene(t)
	scene.seat(t, "a1", freshFiveHourAndWeek(scene.now, "60.0", inSixDays))
	scene.seat(t, "b2", freshFiveHourAndWeek(scene.now, "80.0", inTwelveHours))
	wantSummary(t, "consume-first: the seat whose week resets sooner is picked with an empty ledger", scene.pick(interactive), "*:b2:*:*")
	// The preference clears the tie band, so the ledger cannot turn it into a coin flip.
	justPicked := fmt.Sprintf("a1\t1\nb2\t%d\n", scene.now)
	if err := os.WriteFile(scene.ledgerPath(), []byte(justPicked), fixtureFileMode); err != nil {
		t.Fatalf("writing the ledger: %v", err)
	}
	wantSummary(t, "and still that seat when the ledger just picked it", scene.pick(interactive), "*:b2:*:*")

	scene = newScene(t)
	scene.seat(t, "a1", freshFiveHourAndWeek(scene.now, "99.0", inFiveDays))
	scene.seat(t, "b2", freshFiveHourAndWeek(scene.now, "20.0", inFiveDays))
	wantSummary(t, "an idle seat at 99% of its week loses to one at 20%", scene.pick(interactive), "*:b2:*:*")

	// Measured 2026-09-10: a spent week left a seat idle, and the emptiness read as headroom.
	scene = newScene(t).seat(t, "a1", fiveHourAndWeek("61.0", "33.0")).seat(t, "b2", fiveHourAndWeek("0.0", "100.0"))
	for holder := 0; holder < holdersOnTheBusySeat; holder++ {
		scene.home.WriteFile(t, filepath.Join(".local/state/claude-account-dirs/a1/holders", fmt.Sprint(1000+holder)), "")
	}
	scene.isAlive = func(string) bool { return true }
	wantSummary(t, "a seat with weekly headroom beats an idle, weekly-spent one", scene.pick(interactive), "*:a1:*:eligible")

	scene = newScene(t).seat(t, "a1", fiveHourAndWeek("0.0", "100.0")).seat(t, "b2", fiveHourAndWeek("20.0", "100.0"))
	wantSummary(t, "a pool that is entirely weekly-spent still picks, and does not refuse", scene.pick(interactive), "0:*:picked:weekly-spent")
	wantSummary(t, "and refuses no harder for a headless caller either", scene.pick(headless), "0:*:picked:*")

	scene = newScene(t).seat(t, "a1", fiveHourAndWeek("5.0", "10.0")).seat(t, "b2", fiveHourAndWeek("5.0", "100.0"))
	scene.table = tenants.Table{
		Pools:    map[string][]string{"t1": {"b2"}},
		Overflow: map[string][]string{"t1": {"a1"}},
	}
	wantSummary(t, "a weekly-spent pool member is used rather than borrowing from overflow",
		scene.pickFor("t1", "", interactive), "*:b2:*:weekly-spent")
}

// The table's rows on the spend wall, as the pick sees it.
func TestPickTellsABillingSeatFromAWalledOne(t *testing.T) {
	scene := newScene(t)
	scene.seat(t, "a1", fmt.Sprintf(`{%s,"seven_day":%s,"spend":{"enabled":true,"used":10.0,"limit":250.0}}`,
		reference.FreshFiveHour, spentWeekLive(scene.now)))
	wantSummary(t, "a billing seat is picked in the weekly-spent tier", scene.pick(interactive), "0:*:*:weekly-spent")

	scene = newScene(t)
	scene.seat(t, "a1", fmt.Sprintf(`{%s,"seven_day":%s,"spend":%s}`, reference.FreshFiveHour, spentWeekLive(scene.now), reference.SpendOff))
	wantSummary(t, "a Max seat with spend disabled is refused, not demoted, and names no class", scene.pick(interactive), "2::exhausted:")
	wantSummary(t, "but CLAUDE_PICK_SPENT_OK=1 still opens the door",
		scene.with(tuning.SpentOKVariable, "1").pick(interactive), "0:a1:picked:least-bad")

	scene = newScene(t)
	scene.seat(t, "a1", fmt.Sprintf(`{%s,"seven_day":{"utilization":100.0,"resets_at":"2000-01-01T00:00:00Z"},"spend":%s}`,
		reference.FreshFiveHour, reference.SpendAtLimit))
	wantSummary(t, "a lapsed spent week behind a spend wall is picked as eligible, not weekly-spent", scene.pick(interactive), "0:a1:picked:eligible")

	// The pair measured 2026-09-18.
	const weekResetsIn, otherWeekResetsIn = 216000, 194400
	scene = newScene(t)
	scene.seat(t, "a1", fmt.Sprintf(`{%s,"seven_day":%s,"weekly_scoped":%s,"spend":%s}`, reference.FreshFiveHour,
		reference.Window(scene.now, "86.0", weekResetsIn), reference.FableWindows(scene.now, "100.0", weekResetsIn), reference.SpendWithRoom))
	scene.seat(t, "b2", fmt.Sprintf(`{%s,"seven_day":%s,"weekly_scoped":%s,"spend":%s}`, reference.FreshFiveHour,
		reference.Window(scene.now, "100.0", otherWeekResetsIn), reference.FableWindows(scene.now, "63.0", otherWeekResetsIn), reference.SpendAtLimit))
	wantSummary(t, "of the 2026-09-18 pair, the pick is the seat that is not at its spend limit", scene.pick(interactive), "*:a1:*:eligible")

	scene = newScene(t)
	scene.seat(t, "a1", fmt.Sprintf(`{%s,"seven_day":%s,"spend":%s}`, reference.FreshFiveHour, spentWeekLive(scene.now), reference.SpendAtLimit))
	wantSummary(t, "a headless caller refuses a pool behind the spend wall", scene.pick(headless), "2:*:exhausted:*")

	scene = newScene(t).seat(t, "a1", fiveHourAndWeek("99.0", "100.0"))
	wantSummary(t, "a 5h-exhausted seat stays exhausted even with the weekly tier", scene.pick(headless), "2:*:exhausted:*")
}

// An exhausted pool: a headless caller is refused, and an interactive one proceeds on the seat
// whose wall ends soonest.
func TestPickSettlesAnExhaustedPool(t *testing.T) {
	scene := newScene(t)
	scene.seat(t, "a1", `{"five_hour":{"utilization":99.0,"resets_at":"2099-02-01T00:00:00.000000+00:00"},"seven_day":{"utilization":40.0}}`)
	scene.seat(t, "b2", `{"five_hour":{"utilization":98.0,"resets_at":"2099-01-01T00:00:00.000000+00:00"},"seven_day":{"utilization":40.0}}`)
	wantSummary(t, "a headless caller is refused with exit 2 and nothing chosen", scene.pick(headless), "2::exhausted:")
	wantSummary(t, "an interactive caller proceeds on the least-bad member", scene.pick(interactive), "0:b2:picked:least-bad")
}

// The machine: a ceiling refuses only a headless caller, only when set, and --force passes it.
func TestPickDefersToAMachineCeilingOnlyWhenHeadless(t *testing.T) {
	scene := newScene(t).seat(t, "a1", fiveHourAt("10.0"))
	procRoot := t.TempDir()
	loadedMachine := map[string]string{
		"proc/loadavg":                  "24.00 1.00 1.00 1/1 1\n",
		"sys/devices/system/cpu/online": "0-7\n",
		"proc/meminfo":                  "MemTotal:       1 kB\nSwapTotal: 8000000 kB\nSwapFree:  4000000 kB\n",
	}
	for relativePath, content := range loadedMachine {
		path := filepath.Join(procRoot, relativePath)
		if err := os.MkdirAll(filepath.Dir(path), fixtureDirectoryMode); err != nil {
			t.Fatalf("creating the directory of %s: %v", relativePath, err)
		}
		if err := os.WriteFile(path, []byte(content), fixtureFileMode); err != nil {
			t.Fatalf("writing %s: %v", relativePath, err)
		}
	}
	loaded := scene.with(tuning.ProcRootVariable, procRoot)
	capped := loaded.with(tuning.LoadMaxVariable, "200")
	loadWarning := "machine: load 24.00 on 8 threads (3.0x) — a new session will thrash"

	wantSummary(t, "a loaded machine does not refuse a headless caller by default", loaded.pick(headless), "0:a1:*:*")
	// The table's row "the machine numbers survive the call that decided on them".
	read := loaded.pick(headless).Machine
	published := []string{read.OneMinuteHundredths.Text(), read.CPUThreads.Text(), read.SwapUsedPercent.Text()}
	wantLines(t, "the pick publishes the load it was decided on", published, []string{"2400", "8", "50"})
	refused := capped.pick(headless)
	wantSummary(t, "it refuses once the load ceiling is set and exceeded", refused, "3::backpressure:")
	if refused.Reason != loadWarning {
		t.Errorf("the machine refusal's reason is %q, want the warning that tripped it, %q", refused.Reason, loadWarning)
	}
	wantSummary(t, "but never refuses an interactive one", capped.pick(interactive), "0:a1:*:*")

	forced := Pick(Request{IsStrict: true, IsForced: true}, capped.environment())
	wantSummary(t, "--force overrides the ceiling", forced, "0:a1:picked:eligible")
	wantLines(t, "and records that it did", forced.Warnings,
		[]string{loadWarning, "--force: proceeding past a machine ceiling that would otherwise refuse"})
}

// The two faults a person must fix come before the transient one, and neither widens the pool.
func TestPickRefusesWithoutProfilesOrAPool(t *testing.T) {
	wantSummary(t, "no registered profile with a credential is exit 5", newScene(t).pick(interactive), "5::no-profiles:")

	scene := newScene(t).seat(t, "a1", fiveHourAt("10.0"))
	noEntry := scene.pickFor("nosuchtenant", "", interactive)
	wantSummary(t, "a tenant with no pool entry is exit 4, never a widened pool", noEntry, "4::bad-table:")
	if want := "tenant 'nosuchtenant' has no CLAUDE_TENANT_POOL entry — refusing to widen the pool to every account"; noEntry.Reason != want {
		t.Errorf("the refusal's reason is %q, want %q", noEntry.Reason, want)
	}

	scene.table = tenants.Table{Pools: map[string][]string{"t": {}, "other": {"a1"}}}
	emptyEntry := scene.pickFor("t", "", interactive)
	wantSummary(t, "a tenant whose pool entry is empty is exit 4 too", emptyEntry, "4::bad-table:")
	if want := "tenant 't' has an EMPTY CLAUDE_TENANT_POOL entry — refusing to widen the pool to every account"; emptyEntry.Reason != want {
		t.Errorf("the refusal's reason is %q, want %q", emptyEntry.Reason, want)
	}
	wantSummary(t, "while a pool with members is unchanged", scene.pickFor("other", "", interactive), "0:a1:*:*")

	// A table that is configured and resolved nothing must not fall back to every seat.
	unresolved := Pick(Request{Tenant: tenants.Resolution{State: "bad-table", Why: "line 3"}}, scene.environment())
	wantSummary(t, "a configured table that resolved nothing is exit 4", unresolved, "4::bad-table:")
	if want := "the tenant table is configured but resolved nothing (bad-table: line 3) — refusing to widen the pool to every account"; unresolved.Reason != want {
		t.Errorf("the refusal's reason is %q, want %q", unresolved.Reason, want)
	}
	scene.table.FlatPool = []string{"a1"}
	wantSummary(t, "unless a flat pool says which seats a tenant-less pick may use", scene.pick(interactive), "0:a1:*:*")
}

// A dry run decides and records nothing. A real pick records itself.
func TestPickRecordsItselfUnlessDry(t *testing.T) {
	scene := newScene(t).seat(t, "a1", fiveHourAt("10.0"))
	dry := Pick(Request{IsDryRun: true}, scene.environment())
	wantSummary(t, "a dry run picks", dry, "0:a1:picked:eligible")
	if _, err := os.Stat(scene.ledgerPath()); !os.IsNotExist(err) {
		t.Errorf("a dry-run pick left a ledger behind (stat error: %v), want none", err)
	}
	real := scene.pick(interactive)
	if len(real.Warnings) != 0 {
		t.Errorf("an uncontended pick takes the lock and says nothing, but it warned: %q", real.Warnings)
	}
	content, err := os.ReadFile(scene.ledgerPath())
	if want := fmt.Sprintf("a1\t%d\n", scene.now); err != nil || string(content) != want {
		t.Errorf("a real pick left the ledger as %q (error %v), want %q", content, err, want)
	}
}

// The table's row "a held lock does not block the pick past the timeout, and warns".
func TestPickGoesOnUnlockedAndSaysSo(t *testing.T) {
	scene := newScene(t).seat(t, "a1", fiveHourAt("10.0"))
	release := locktest.HoldInAnotherProcess(t, scene.home.AccountRoot())
	defer release()

	outcome := scene.with(tuning.LockWaitVariable, "0").pick(interactive)
	wantSummary(t, "a held lock does not stop the pick", outcome, "0:a1:picked:eligible")
	wantLines(t, "and the pick says it went on unlocked", outcome.Warnings, []string{
		"could not take the pick ledger lock within 0s — proceeding unlocked, so two launches in the same second may choose the same account",
	})
}

// A knob that cannot be read is warned about once, by the pick, and never refuses.
func TestPickWarnsAboutAnUnusableWeekSpentKnob(t *testing.T) {
	scene := newScene(t).seat(t, "a1", fiveHourAt("10.0"))
	unusable := scene.with(tuning.WeekSpentVariable, "oops").pick(interactive)
	wantSummary(t, "an unusable CLAUDE_PICK_WEEK_SPENT still picks", unusable, "0:a1:picked:eligible")
	wantLines(t, "and is warned about, once", unusable.Warnings, []string{
		"CLAUDE_PICK_WEEK_SPENT must be a non-negative integer (percent of the weekly window), got 'oops' — using the default 100",
	})
	if usable := scene.with(tuning.WeekSpentVariable, "100").pick(interactive); len(usable.Warnings) != 0 {
		t.Errorf("a usable CLAUDE_PICK_WEEK_SPENT raised %q, want nothing", usable.Warnings)
	}
}

// An unreadable quarantine list excludes nobody, and the pick says so.
func TestPickWarnsWhenTheQuarantineListCannotBeRead(t *testing.T) {
	scene := newScene(t).seat(t, "a1", fiveHourAt("0.0"))
	scene.home.WriteProfileList(t, "auth_broken = [\nprofiles = [\n  \"a1\",\n]\n")
	outcome := scene.pick(interactive)
	wantSummary(t, "a runaway quarantine list excludes nobody", outcome, "0:a1:picked:eligible")
	if got := countContaining(outcome.Warnings, "auth_broken list"); got != 1 {
		t.Errorf("an unreadable quarantine list raised %d warnings about it in %q, want 1", got, outcome.Warnings)
	}

	// No list at all cannot be asked either. The warning is then the last one, so it is what a
	// machine refusal quotes: the order of the warnings is behaviour.
	if err := os.Remove(filepath.Join(scene.home.ClauthRoot(), "profiles.toml")); err != nil {
		t.Fatalf("removing the profile list: %v", err)
	}
	missing := scene.pick(interactive)
	wantLines(t, "a missing profile list is warned about too", missing.Warnings, []string{
		"clauth's auth_broken list in ~/.clauth/profiles.toml could not be read — no account is being excluded for quarantine, so a quarantined one may be picked; 'claude-doctor' reports the file's state",
	})
}
