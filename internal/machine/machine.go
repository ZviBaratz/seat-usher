// Package machine reads how loaded the machine itself is, and says when a new session would thrash.
//
// A seat with headroom is no use on a machine that is already swapping. The figures come from the
// kernel's own files, read under a root that is empty on a real machine and a fixture in a test.
package machine

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/ZviBaratz/seat-usher/internal/reading"
	"github.com/ZviBaratz/seat-usher/internal/tuning"
)

// The kernel files read, relative to the root.
const (
	loadAverageFile = "proc/loadavg"
	onlineCPUFile   = "sys/devices/system/cpu/online"
	memoryInfoFile  = "proc/meminfo"
)

const (
	hundredths          = 100
	swapTotalLabel      = "SwapTotal:"
	swapFreeLabel       = "SwapFree:"
	loadFractionDigits  = 2
	tenthsPerHundredths = 10
)

// Load is the machine's load as the picker measures it.
type Load struct {
	// OneMinuteHundredths is the one-minute load average times 100.
	OneMinuteHundredths reading.Integer
	// CPUThreads is the number of CPU threads online.
	CPUThreads reading.Integer
	// SwapUsedPercent is the share of swap in use.
	SwapUsedPercent reading.Integer
}

// ReadLoad reads the machine's load under root. A figure that cannot be read is absent, never zero.
func ReadLoad(root string) Load {
	return Load{
		OneMinuteHundredths: readLoadAverage(filepath.Join(root, "/", loadAverageFile)),
		CPUThreads:          readOnlineCPUs(filepath.Join(root, "/", onlineCPUFile)),
		SwapUsedPercent:     readSwapUsed(filepath.Join(root, "/", memoryInfoFile)),
	}
}

// readLoadAverage reads the first figure of the load-average file as hundredths.
//
// The fraction contributes its first two digits as a number, so `1.5` reads as 105 and not 150.
// The kernel always writes two digits, where the two readings agree; the arithmetic is the picker's.
func readLoadAverage(path string) reading.Integer {
	raw, err := os.ReadFile(path)
	if err != nil {
		return reading.Integer{}
	}
	first, _, _ := strings.Cut(strings.TrimRight(string(raw), "\n"), " ")
	whole, fraction, hasFraction := strings.Cut(first, ".")
	wholeValue, isWholeNumber := unsignedInteger(whole)
	if !isWholeNumber {
		return reading.Integer{}
	}
	if !hasFraction {
		return reading.MeasuredInteger(wholeValue * hundredths)
	}
	if _, isFractionNumber := unsignedInteger(fraction); !isFractionNumber {
		return reading.Integer{}
	}
	leadingDigits := fraction[:min(len(fraction), loadFractionDigits)]
	fractionValue, _ := unsignedInteger(leadingDigits)
	return reading.MeasuredInteger(wholeValue*hundredths + fractionValue)
}

// readOnlineCPUs counts the CPU threads in the kernel's online list, such as `0-7` or `0-3,8-11`.
func readOnlineCPUs(path string) reading.Integer {
	raw, err := os.ReadFile(path)
	if err != nil {
		return reading.Integer{}
	}
	var threads int64
	for _, part := range strings.Split(strings.TrimRight(string(raw), "\n"), ",") {
		low, high, isRange := strings.Cut(part, "-")
		lowValue, isLowNumber := unsignedInteger(low)
		if !isLowNumber {
			continue
		}
		if !isRange {
			threads++
			continue
		}
		if highValue, isHighNumber := unsignedInteger(high); isHighNumber {
			threads += highValue - lowValue + 1
		}
	}
	if threads <= 0 {
		return reading.Integer{}
	}
	return reading.MeasuredInteger(threads)
}

// readSwapUsed reads the share of swap in use from the memory-info file. A machine with no swap has
// no figure.
func readSwapUsed(path string) reading.Integer {
	raw, err := os.ReadFile(path)
	if err != nil {
		return reading.Integer{}
	}
	var totalText, freeText string
	lines := strings.Split(string(raw), "\n")
	// The picker reads line by line, so whatever follows the last newline is not read.
	for _, line := range lines[:len(lines)-1] {
		switch {
		case strings.HasPrefix(line, swapTotalLabel):
			totalText = secondWord(line)
		case strings.HasPrefix(line, swapFreeLabel):
			freeText = secondWord(line)
		}
	}
	total, isTotalNumber := unsignedInteger(totalText)
	free, isFreeNumber := unsignedInteger(freeText)
	if !isTotalNumber || !isFreeNumber || total <= 0 {
		return reading.Integer{}
	}
	return reading.Integer{Quality: reading.Measured, Value: (total - free) * hundredths / total, Unsigned: free <= total}
}

// secondWord is the second blank-separated word of a line, or nothing.
func secondWord(line string) string {
	words := strings.Fields(line)
	if len(words) < 2 {
		return ""
	}
	return words[1]
}

// maxDigits bounds a figure's digits so that it cannot overflow.
const maxDigits = 15

// unsignedInteger reads text that is nothing but digits.
func unsignedInteger(text string) (int64, bool) {
	if text == "" || len(text) > maxDigits {
		return 0, false
	}
	for i := 0; i < len(text); i++ {
		if text[i] < '0' || text[i] > '9' {
			return 0, false
		}
	}
	value, err := strconv.ParseInt(text, 10, 64)
	return value, err == nil
}

// Pressure is what the machine's load means for a new session.
type Pressure struct {
	// Warnings say what is high, in the picker's words.
	Warnings []string
	// IsPastCeiling is true when a configured ceiling was reached. A headless pick refuses then.
	IsPastCeiling bool
}

// Assess compares the machine's load with the thresholds.
//
// The ceilings only apply past the warning line, as in the picker: a ceiling set below its own
// warning threshold refuses nothing until the warning fires too.
func Assess(load Load, thresholds tuning.Machine) Pressure {
	var pressure Pressure
	threads := load.CPUThreads
	if load.OneMinuteHundredths.IsMeasured() && threads.IsMeasured() && threads.Value > 0 {
		loadHundredths := load.OneMinuteHundredths.Value
		// Hundredths of load per thread is the load as a percentage of the threads.
		loadPercent := loadHundredths / threads.Value
		if loadPercent >= thresholds.LoadWarnPercent {
			wholeLoad := loadHundredths / hundredths
			loadFractionHundredths := loadHundredths % hundredths
			wholeLoadPerThread := loadPercent / hundredths
			loadPerThreadFractionTenths := loadPercent % hundredths / tenthsPerHundredths
			pressure.Warnings = append(pressure.Warnings, fmt.Sprintf(
				"machine: load %d.%02d on %d threads (%d.%dx) — a new session will thrash",
				wholeLoad, loadFractionHundredths, threads.Value,
				wholeLoadPerThread, loadPerThreadFractionTenths))
			if thresholds.LoadMaxPercent > 0 && loadPercent >= thresholds.LoadMaxPercent {
				pressure.IsPastCeiling = true
			}
		}
	}
	if swap := load.SwapUsedPercent; swap.IsMeasured() && swap.Value >= thresholds.SwapWarnPercent {
		pressure.Warnings = append(pressure.Warnings,
			fmt.Sprintf("machine: swap %d%% used — a new session will thrash", swap.Value))
		if thresholds.SwapMaxPercent > 0 && swap.Value >= thresholds.SwapMaxPercent {
			pressure.IsPastCeiling = true
		}
	}
	return pressure
}
