package machine

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/ZviBaratz/seat-usher/internal/tuning"
)

// Swap figures the table's fixtures use, in kB.
const (
	swapTotal        = "8000000"
	swapAllFree      = "8000000"
	swapHalfFree     = "4000000"
	swapQuarterFree  = "2000000"
	noSwap           = "0"
	eightThreads     = "0-7"
	fourOfEightCores = "0-1,4-5"
)

const (
	fixtureDirectoryMode = 0o755
	fixtureFileMode      = 0o644
)

// procFixture writes a machine's load, online CPUs and swap under a fresh root and returns the root.
func procFixture(t *testing.T, loadAverage, onlineCPUs, swapTotalKB, swapFreeKB string) string {
	t.Helper()
	root := t.TempDir()
	files := map[string]string{
		loadAverageFile: fmt.Sprintf("%s 1.00 1.00 1/1 1\n", loadAverage),
		onlineCPUFile:   onlineCPUs + "\n",
		memoryInfoFile:  fmt.Sprintf("MemTotal:       1 kB\nSwapTotal: %s kB\nSwapFree:  %s kB\n", swapTotalKB, swapFreeKB),
	}
	for relativePath, content := range files {
		path := filepath.Join(root, relativePath)
		if err := os.MkdirAll(filepath.Dir(path), fixtureDirectoryMode); err != nil {
			t.Fatalf("creating the directory of %s: %v", relativePath, err)
		}
		if err := os.WriteFile(path, []byte(content), fixtureFileMode); err != nil {
			t.Fatalf("writing %s: %v", relativePath, err)
		}
	}
	return root
}

// thresholdsFrom reads the machine thresholds from a fixed set of variables.
func thresholdsFrom(variables map[string]string) tuning.Machine {
	return tuning.PickFrom(func(name string) (string, bool) {
		value, isSet := variables[name]
		return value, isSet
	}).Machine
}

// The table's "backpressure" rows: measured, warned about, and not refused unless a ceiling is set.
func TestAssessWarnsAndRefusesOnlyPastASetCeiling(t *testing.T) {
	quiet := func(t *testing.T) string { return procFixture(t, "1.00", eightThreads, swapTotal, swapAllFree) }
	loaded := func(t *testing.T) string { return procFixture(t, "24.00", eightThreads, swapTotal, swapHalfFree) }
	swapping := func(t *testing.T) string { return procFixture(t, "1.00", eightThreads, swapTotal, swapQuarterFree) }
	rows := []struct {
		name          string
		root          func(t *testing.T) string
		variables     map[string]string
		wantWarnings  int
		wantPastLimit bool
	}{
		{"a quiet machine warns about nothing", quiet, nil, 0, false},
		{"a loaded machine warns, and does not refuse, because no ceiling is set", loaded, nil, 1, false},
		{"it refuses once the load ceiling is set and exceeded", loaded, map[string]string{tuning.LoadMaxVariable: "200"}, 1, true},
		{"and not when the ceiling is above the load", loaded, map[string]string{tuning.LoadMaxVariable: "400"}, 1, false},
		{"swap alone warns", swapping, nil, 1, false},
		{"and refuses only with the swap ceiling set", swapping, map[string]string{tuning.SwapMaxVariable: "70"}, 1, true},
		// A machine with no swap is not a machine at 100% swap.
		{"no swap at all is skipped, not read as 100%",
			func(t *testing.T) string { return procFixture(t, "1.00", eightThreads, noSwap, noSwap) }, nil, 0, false},
		// Online CPUs are counted, not the highest index: load 6 on 4 threads is 150%.
		{"offline cpus are excluded from the thread count",
			func(t *testing.T) string { return procFixture(t, "6.00", fourOfEightCores, swapTotal, swapAllFree) }, nil, 1, false},
		{"the same load on 8 threads is quiet",
			func(t *testing.T) string { return procFixture(t, "6.00", eightThreads, swapTotal, swapAllFree) }, nil, 0, false},
		// An unreadable /proc must not invent a number.
		{"an unreadable proc warns about nothing and does not refuse",
			func(t *testing.T) string { return t.TempDir() }, map[string]string{tuning.LoadMaxVariable: "1", tuning.SwapMaxVariable: "1"}, 0, false},
	}
	for _, row := range rows {
		pressure := Assess(ReadLoad(row.root(t)), thresholdsFrom(row.variables))
		if len(pressure.Warnings) != row.wantWarnings || pressure.IsPastCeiling != row.wantPastLimit {
			t.Errorf("%s: %d warnings %q and past a ceiling = %t, want %d warnings and %t",
				row.name, len(pressure.Warnings), pressure.Warnings, pressure.IsPastCeiling, row.wantWarnings, row.wantPastLimit)
		}
	}
}

// The warning's numbers, not just its existence: the load itself, then the ratio.
func TestAssessNamesTheLoadAndTheRatio(t *testing.T) {
	root := procFixture(t, "24.00", eightThreads, swapTotal, swapQuarterFree)
	pressure := Assess(ReadLoad(root), thresholdsFrom(nil))
	want := []string{
		"machine: load 24.00 on 8 threads (3.0x) — a new session will thrash",
		"machine: swap 75% used — a new session will thrash",
	}
	if len(pressure.Warnings) != len(want) {
		t.Fatalf("the warnings are %q, want %q", pressure.Warnings, want)
	}
	for index, warning := range want {
		if pressure.Warnings[index] != warning {
			t.Errorf("warning %d is %q, want %q", index, pressure.Warnings[index], warning)
		}
	}
}

// The table's row "the machine numbers survive the call that decided on them".
func TestReadLoadReportsTheThreeFigures(t *testing.T) {
	load := ReadLoad(procFixture(t, "24.00", eightThreads, swapTotal, swapHalfFree))
	got := fmt.Sprintf("%s %s %s", load.OneMinuteHundredths.Text(), load.CPUThreads.Text(), load.SwapUsedPercent.Text())
	if want := "2400 8 50"; got != want {
		t.Errorf("the load reads as %q, want %q", got, want)
	}
}

// How the one-minute load is read: the shell takes the fraction's first two digits as a number.
func TestReadLoadReadsTheLoadAverageAsTheShellDoes(t *testing.T) {
	rows := []struct {
		loadAverage string
		want        string
	}{
		{"0.07", "7"},
		{"3.99", "399"},
		{"12", "1200"},
		// One fraction digit is read as hundredths, which is the picker's own arithmetic.
		{"1.5", "105"},
		{"1.509", "150"},
		{"busy", "unknown"},
		{"1.x", "unknown"},
	}
	for _, row := range rows {
		load := ReadLoad(procFixture(t, row.loadAverage, eightThreads, swapTotal, swapAllFree))
		if got := load.OneMinuteHundredths.Text(); got != row.want {
			t.Errorf("a load average of %q reads as %s, want %s", row.loadAverage, got, row.want)
		}
	}
}
