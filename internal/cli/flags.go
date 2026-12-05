package cli

import "strings"

// Invocation is what the caller asked for on the command line.
type Invocation struct {
	// Directory is the directory to route for. Empty means the caller's working directory.
	Directory string
	// Tenant pins the tenant and skips the resolver. Profile pins the seat and skips the ranking.
	Tenant, Profile string
	// IsStrict is a headless caller, and IsForced one that proceeds past a machine ceiling.
	IsStrict, IsForced bool
	// WantsJSON asks for the object on standard output, and WantsExplanation for the table on
	// standard error.
	WantsJSON, WantsExplanation bool
	// IsDryRun writes no ledger and builds no account directory.
	IsDryRun bool
	// HasGate asks whether a headless lane may start on the picked seat.
	HasGate bool
	// Model and Effort are what the session will launch with.
	Model, Effort string
	// EstimatedMinutes is how long the lane is expected to run, as written, and
	// HasEstimatedMinutes whether the caller wrote it: left out, it is the default.
	EstimatedMinutes    string
	HasEstimatedMinutes bool
	// WantsHelp asks for the usage text and nothing else.
	WantsHelp bool
	// WantsVersion asks which build of this program is answering, and for nothing else.
	WantsVersion bool

	// Program is the caller's name, for the messages and the report.
	Program string
	// PoolTablePath is the file the pool table is read from: empty for none, and standardInput
	// for the caller's standard input.
	PoolTablePath string
	// BuilderPath is the command that builds a seat's account directory, or empty for none.
	BuilderPath string
	// SkipsAccountDirectory makes a real pick, ledger entry included, and builds no directory.
	SkipsAccountDirectory bool
	// VerdictProfile is the one seat the caller wants the ranker's verdict on, or empty for a pick.
	VerdictProfile string
	// WantsFiveHourLimit asks the JSON object to say whether the picked seat's plan has no 5h
	// limit: a key the contract's object does not have.
	WantsFiveHourLimit bool
}

// What the parser fills in when the caller does not say.
const (
	defaultEstimatedMinutes = "30"
	// standardInput is the pool-table path that means the caller's standard input.
	standardInput = "-"
	// endOfOptions ends the options. Nothing may follow it: the command takes no operand.
	endOfOptions = "--"
)

// UsageError says the command was called wrongly. It is far from the refusals on purpose, so that
// a caller cannot confuse "you called me wrong" with "the seats are spent".
type UsageError struct {
	// Message is the fault, without the program's name.
	Message string
}

// Error is the fault's text.
func (e *UsageError) Error() string { return e.Message }

// valueOption is an option that takes a value, written `--name value` or `--name=value`.
type valueOption struct {
	name string
	// missing is the fault when the value is absent or empty.
	missing string
	target  func(invocation *Invocation) *string
}

// valueOptions are the options that take a value that only has to be there.
var valueOptions = []valueOption{
	{"--dir", "--dir needs a directory", func(i *Invocation) *string { return &i.Directory }},
	{"--tenant", "--tenant needs a non-empty value", func(i *Invocation) *string { return &i.Tenant }},
	{"--profile", "--profile needs a non-empty value", func(i *Invocation) *string { return &i.Profile }},
	{"--model", "--model needs a value", func(i *Invocation) *string { return &i.Model }},
	{"--effort", "--effort needs a value", func(i *Invocation) *string { return &i.Effort }},
	{"--program", "--program needs a name", func(i *Invocation) *string { return &i.Program }},
	{"--pool-table", "--pool-table needs a file, or - for standard input", func(i *Invocation) *string { return &i.PoolTablePath }},
	{"--account-dir-builder", "--account-dir-builder needs a command", func(i *Invocation) *string { return &i.BuilderPath }},
	{"--verdict", "--verdict needs a seat's name", func(i *Invocation) *string { return &i.VerdictProfile }},
}

// switches are the options that take no value.
var switches = map[string]func(invocation *Invocation){
	"--strict":  func(i *Invocation) { i.IsStrict = true },
	"--force":   func(i *Invocation) { i.IsForced = true },
	"--json":    func(i *Invocation) { i.WantsJSON = true },
	"--explain": func(i *Invocation) { i.WantsExplanation = true },
	"--dry-run": func(i *Invocation) { i.IsDryRun = true },
	"--gate":    func(i *Invocation) { i.HasGate = true },
	// Not part of the contract: see the usage text's additions.
	"--no-account-dir":  func(i *Invocation) { i.SkipsAccountDirectory = true },
	fiveHourLimitOption: func(i *Invocation) { i.WantsFiveHourLimit = true },
}

// estimatedMinutesOption is the one option whose value is checked as it is read.
const estimatedMinutesOption = "--est-minutes"

// versionOption asks which build of this program is answering, and for nothing else.
const versionOption = "--version"

// fiveHourLimitOption adds one key to the JSON object, and so means nothing without the object.
const (
	fiveHourLimitOption      = "--json-5h-limit"
	fiveHourLimitWithoutJSON = fiveHourLimitOption + " adds a key to the JSON object, so it needs --json"
)

// Parse reads the command line, option by option, and stops at the first fault.
//
// The invocation it returns beside a fault holds what was read before it, the program's name
// included, so that the fault can be printed under the name the caller gave.
func Parse(arguments []string, program string) (Invocation, error) {
	invocation := Invocation{EstimatedMinutes: defaultEstimatedMinutes, Program: program}
	for index := 0; index < len(arguments); index++ {
		argument := arguments[index]
		name, inlineValue, hasInlineValue := strings.Cut(argument, "=")
		if set, isSwitch := switches[argument]; isSwitch {
			set(&invocation)
			continue
		}
		if argument == "-h" || argument == "--help" {
			invocation.WantsHelp = true
			return invocation, nil
		}
		if argument == versionOption {
			// Like --help, it ends the reading: what follows is not looked at, a fault included.
			invocation.WantsVersion = true
			return invocation, nil
		}
		if argument == endOfOptions {
			if index+1 < len(arguments) {
				return invocation, &UsageError{"unexpected argument: " + arguments[index+1]}
			}
			break
		}
		value := inlineValue
		if !hasInlineValue {
			name = argument
			if index+1 < len(arguments) {
				value = arguments[index+1]
			}
		}
		if name == estimatedMinutesOption {
			if !isPositiveWholeNumber(value) {
				return invocation, &UsageError{"--est-minutes needs a positive integer (got '" + value + "')"}
			}
			invocation.EstimatedMinutes, invocation.HasEstimatedMinutes = value, true
		} else if option, isKnown := valueOptionNamed(name); !isKnown {
			return invocation, &UsageError{"unknown option: " + argument}
		} else if value == "" {
			return invocation, &UsageError{option.missing}
		} else {
			*option.target(&invocation) = value
		}
		if !hasInlineValue {
			index++
		}
	}
	if invocation.HasGate && (invocation.Model == "" || invocation.Effort == "") {
		return invocation, &UsageError{"--gate needs --model and --effort"}
	}
	if fault := verdictFault(invocation); fault != "" {
		// Reached only by a command line that asks for a verdict, which the contract has none of.
		return invocation, &UsageError{fault}
	}
	if invocation.WantsFiveHourLimit && !invocation.WantsJSON {
		// An option that would be ignored without a word is refused instead.
		return invocation, &UsageError{fiveHourLimitWithoutJSON}
	}
	return invocation, nil
}

// valueOptionNamed finds the option of a given name.
func valueOptionNamed(name string) (valueOption, bool) {
	for _, option := range valueOptions {
		if option.name == name {
			return option, true
		}
	}
	return valueOption{}, false
}

// maxLaneLengthDigits is the most digits a lane's length may be written with. Every number that
// short is read whole; a longer one cannot be told from a wrapped one, and the gate must never
// admit a lane on a length it could not read. A length that is read whole can still be too large
// to multiply by a rate: that product wraps here exactly as it does in the picker, and
// docs/parity.md lists it among what is kept.
const maxLaneLengthDigits = 18

// isPositiveWholeNumber reports whether text is nothing but digits, more than zero, and short
// enough to compute with. A lane of no minutes is not a request, and a word is not a number.
func isPositiveWholeNumber(text string) bool {
	if text == "" || len(text) > maxLaneLengthDigits {
		return false
	}
	for index := 0; index < len(text); index++ {
		if text[index] < '0' || text[index] > '9' {
			return false
		}
	}
	return strings.Trim(text, "0") != ""
}
