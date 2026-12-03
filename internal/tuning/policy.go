package tuning

import "strconv"

// Names of the knobs the score reads.
const (
	ExpireWeightVariable     = "CLAUDE_PICK_W_EXPIRE"
	HolderWeightVariable     = "CLAUDE_PICK_W_HOLDER"
	CrowdWeightVariable      = "CLAUDE_PICK_W_CROWD"
	WeekLowVariable          = "CLAUDE_PICK_WEEK_LOW"
	WeekExpireWeightVariable = "CLAUDE_PICK_W_WEEK_EXPIRE"
)

// The score's defaults.
const (
	DefaultExpireWeight     = 50
	DefaultHolderWeight     = 3
	DefaultCrowdWeight      = 15
	DefaultWeekLowPercent   = 15
	DefaultWeekExpireWeight = 200
)

// Score holds the weights of the ranker's score. Each is read as the shell's arithmetic reads it.
type Score struct {
	// ExpireWeight scales the use-it-or-lose-it bonus of a 5h window that resets soon.
	ExpireWeight int64
	// HolderWeight is the cost of one session already on the seat, in points.
	HolderWeight int64
	// CrowdWeight makes each holder cost more the fuller the seat's 5h window is.
	CrowdWeight int64
	// WeekLowPercent is the weekly headroom below which the whole score is scaled down.
	WeekLowPercent int64
	// WeekExpireWeight scales the consume-first bonus of a week that resets soon.
	WeekExpireWeight int64
}

// ScoreFrom reads the score's weights.
func ScoreFrom(lookup Lookup) Score {
	return Score{
		ExpireWeight:     shellInteger(lookup, ExpireWeightVariable, DefaultExpireWeight),
		HolderWeight:     shellInteger(lookup, HolderWeightVariable, DefaultHolderWeight),
		CrowdWeight:      shellInteger(lookup, CrowdWeightVariable, DefaultCrowdWeight),
		WeekLowPercent:   shellInteger(lookup, WeekLowVariable, DefaultWeekLowPercent),
		WeekExpireWeight: shellInteger(lookup, WeekExpireWeightVariable, DefaultWeekExpireWeight),
	}
}

// Names of the knobs the pick itself reads.
const (
	RoundRobinBandVariable = "CLAUDE_PICK_RR_BAND"
	LockWaitVariable       = "CLAUDE_PICK_LOCK_WAIT"
	SpentOKVariable        = "CLAUDE_PICK_SPENT_OK"
	LoadWarnVariable       = "CLAUDE_PICK_LOAD_WARN"
	SwapWarnVariable       = "CLAUDE_PICK_SWAP_WARN"
	LoadMaxVariable        = "CLAUDE_PICK_LOAD_MAX"
	SwapMaxVariable        = "CLAUDE_PICK_SWAP_MAX"
	ProcRootVariable       = "CLAUDE_PICK_PROC_ROOT"
	AccountRootVariable    = "CLAUDE_ACCOUNT_DIRS_ROOT"
)

// The pick's defaults.
const (
	// DefaultRoundRobinBand is the score difference, in centipoints, inside which two seats count
	// as tied and the least recently picked one wins.
	DefaultRoundRobinBand = 800
	// DefaultLockWaitSeconds is how long a pick waits for the ledger lock before going on without.
	DefaultLockWaitSeconds = 2
	// DefaultLoadWarnPercent is the one-minute load, as a percentage of the CPU threads, at which
	// a pick warns.
	DefaultLoadWarnPercent = 150
	// DefaultSwapWarnPercent is the swap in use at which a pick warns.
	DefaultSwapWarnPercent = 60
	// DefaultMachineCeiling is "no ceiling": the machine never refuses a pick unless one is set.
	DefaultMachineCeiling = 0
)

// Pick holds the knobs the pick's policy reads.
type Pick struct {
	RoundRobinBand int64
	// LockWaitSeconds is how long to wait for the ledger lock, and LockWaitText the same value as
	// it was written, for the warning that quotes it. Zero is one try. A negative wait has no end,
	// as the shell's lock reads it.
	LockWaitSeconds int64
	LockWaitText    string
	// IsSpentPoolAllowed is true when an interactive caller has asked to be let onto a pool that is
	// spent for the week.
	IsSpentPoolAllowed bool
	Machine            Machine
}

// Machine holds the thresholds for the machine's own load.
type Machine struct {
	LoadWarnPercent int64
	SwapWarnPercent int64
	// LoadMaxPercent and SwapMaxPercent refuse a headless pick at or past them. Zero is no ceiling.
	LoadMaxPercent int64
	SwapMaxPercent int64
}

// PickFrom reads the pick's knobs.
func PickFrom(lookup Lookup) Pick {
	lockWaitText, isSet := lookup(LockWaitVariable)
	if !isSet || lockWaitText == "" {
		lockWaitText = strconv.Itoa(DefaultLockWaitSeconds)
	}
	spentOK, _ := lookup(SpentOKVariable)
	return Pick{
		RoundRobinBand:     shellInteger(lookup, RoundRobinBandVariable, DefaultRoundRobinBand),
		LockWaitSeconds:    shellInteger(lookup, LockWaitVariable, DefaultLockWaitSeconds),
		LockWaitText:       lockWaitText,
		IsSpentPoolAllowed: spentOK != "",
		Machine: Machine{
			LoadWarnPercent: shellInteger(lookup, LoadWarnVariable, DefaultLoadWarnPercent),
			SwapWarnPercent: shellInteger(lookup, SwapWarnVariable, DefaultSwapWarnPercent),
			LoadMaxPercent:  shellInteger(lookup, LoadMaxVariable, DefaultMachineCeiling),
			SwapMaxPercent:  shellInteger(lookup, SwapMaxVariable, DefaultMachineCeiling),
		},
	}
}

// accountRootBelowHome is where the per-seat account directories, the holders and the ledger live
// when CLAUDE_ACCOUNT_DIRS_ROOT does not say otherwise.
const accountRootBelowHome = ".local/state/claude-account-dirs"

// AccountRoot is the directory that holds the per-seat account directories, the holders and the
// ledger. The path is joined as the picker joins it, with no cleaning, because callers are shown it.
func AccountRoot(lookup Lookup, home string) string {
	if root, isSet := lookup(AccountRootVariable); isSet && root != "" {
		return root
	}
	return home + "/" + accountRootBelowHome
}

// ProcRoot is the directory under which `proc` and `sys` are read. It is empty on a real machine and
// a fixture directory in a test.
func ProcRoot(lookup Lookup) string {
	root, _ := lookup(ProcRootVariable)
	return root
}
