package tuning

import "testing"

func TestScoreFromUsesThePickersDefaults(t *testing.T) {
	want := Score{ExpireWeight: 50, HolderWeight: 3, CrowdWeight: 15, WeekLowPercent: 15, WeekExpireWeight: 200}
	if got := ScoreFrom(environment(nil)); got != want {
		t.Errorf("defaults = %+v, want %+v", got, want)
	}
}

// Each weight is read from its own variable. A pair read from one name would still pass a test of
// the defaults.
func TestScoreFromReadsEachWeightFromItsOwnKnob(t *testing.T) {
	got := ScoreFrom(environment(map[string]string{
		ExpireWeightVariable:     "1",
		HolderWeightVariable:     "2",
		CrowdWeightVariable:      "3",
		WeekLowVariable:          "4",
		WeekExpireWeightVariable: "5",
	}))
	want := Score{ExpireWeight: 1, HolderWeight: 2, CrowdWeight: 3, WeekLowPercent: 4, WeekExpireWeight: 5}
	if got != want {
		t.Errorf("weights = %+v, want %+v", got, want)
	}
}

func TestPickFromUsesThePickersDefaults(t *testing.T) {
	want := Pick{
		RoundRobinBand:  800,
		LockWaitSeconds: 2,
		LockWaitText:    "2",
		// No ceiling by default: the machine warns and never refuses unless a ceiling is set.
		Machine: Machine{LoadWarnPercent: 150, SwapWarnPercent: 60},
	}
	if got := PickFrom(environment(nil)); got != want {
		t.Errorf("defaults = %+v, want %+v", got, want)
	}
}

func TestPickFromReadsEachKnobFromItsOwnVariable(t *testing.T) {
	got := PickFrom(environment(map[string]string{
		RoundRobinBandVariable: "1",
		LockWaitVariable:       "3",
		SpentOKVariable:        "1",
		LoadWarnVariable:       "4",
		SwapWarnVariable:       "5",
		LoadMaxVariable:        "6",
		SwapMaxVariable:        "7",
	}))
	want := Pick{
		RoundRobinBand:     1,
		LockWaitSeconds:    3,
		LockWaitText:       "3",
		IsSpentPoolAllowed: true,
		Machine:            Machine{LoadWarnPercent: 4, SwapWarnPercent: 5, LoadMaxPercent: 6, SwapMaxPercent: 7},
	}
	if got != want {
		t.Errorf("knobs = %+v, want %+v", got, want)
	}
}

// The warning about a lock that could not be taken quotes the knob as it was written, so the text
// is kept beside the number the wait is computed from.
func TestPickFromKeepsTheLockWaitAsWritten(t *testing.T) {
	rows := []struct {
		name        string
		value       string
		wantSeconds int64
		wantText    string
	}{
		{"zero is one try and no wait", "0", 0, "0"},
		{"a bare word is 0 to the shell, and is quoted as the word", "oops", 0, "oops"},
		{"an empty value is the default", "", DefaultLockWaitSeconds, "2"},
		// Measured on zsh 2026-12-04: `zsystem flock -t -1` waits until the holder lets go.
		{"a negative wait is kept, and has no end", "-1", -1, "-1"},
	}
	for _, row := range rows {
		got := PickFrom(environment(map[string]string{LockWaitVariable: row.value}))
		if got.LockWaitSeconds != row.wantSeconds || got.LockWaitText != row.wantText {
			t.Errorf("%s: wait = %d s quoted as %q, want %d s quoted as %q",
				row.name, got.LockWaitSeconds, got.LockWaitText, row.wantSeconds, row.wantText)
		}
	}
}

// The override is any non-empty value, as the picker's `[[ -n ]]` reads it: `0` allows too.
func TestPickFromReadsTheSpentPoolOverrideAsSetOrNot(t *testing.T) {
	rows := []struct {
		name  string
		value string
		want  bool
	}{
		{"unset", "", false},
		{"set to 1", "1", true},
		{"set to 0, which is still set", "0", true},
	}
	for _, row := range rows {
		got := PickFrom(environment(map[string]string{SpentOKVariable: row.value}))
		if got.IsSpentPoolAllowed != row.want {
			t.Errorf("%s: IsSpentPoolAllowed = %t, want %t", row.name, got.IsSpentPoolAllowed, row.want)
		}
	}
}

func TestAccountRootDefaultsBelowHome(t *testing.T) {
	rows := []struct {
		name     string
		override string
		home     string
		want     string
	}{
		{"below HOME by default", "", "/home/someone", "/home/someone/.local/state/claude-account-dirs"},
		{"the path is joined as written, not cleaned", "", "/home/someone/", "/home/someone//.local/state/claude-account-dirs"},
		{"the override wins", "/srv/seats", "/home/someone", "/srv/seats"},
	}
	for _, row := range rows {
		variables := map[string]string{}
		if row.override != "" {
			variables[AccountRootVariable] = row.override
		}
		if got := AccountRoot(environment(variables), row.home); got != row.want {
			t.Errorf("%s: account root = %q, want %q", row.name, got, row.want)
		}
	}
}

func TestProcRootIsEmptyOnARealMachine(t *testing.T) {
	if got := ProcRoot(environment(nil)); got != "" {
		t.Errorf("proc root = %q with nothing set, want empty", got)
	}
	fixtureRoot := "/tmp/fixture"
	if got := ProcRoot(environment(map[string]string{ProcRootVariable: fixtureRoot})); got != fixtureRoot {
		t.Errorf("proc root = %q, want %q", got, fixtureRoot)
	}
}
