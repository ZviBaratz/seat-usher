package cli

import "strings"

// contractUsage is the usage text of the contract this program keeps, line by line. The one word
// that changes is the program's name.
var contractUsage = []string{
	"Usage: %PROGRAM% [--dir D] [--tenant T] [--profile P] [--strict] [--force]",
	"              [--json] [--explain] [--dry-run]",
	"              [--model M [--effort E]] [--gate --model M --effort E [--est-minutes N]]",
	"",
	"  --dir D       the directory to route for (default: $PWD)",
	"  --tenant T    pin the tenant; skips the resolver, not the ranking",
	"  --profile P   pin the account outright; no ranking at all",
	"  --strict      headless: refuse an exhausted pool instead of",
	"                proceeding on its least-bad member",
	"  --force       proceed past a machine ceiling that would refuse",
	"  --json        one object on stdout instead of the bare name",
	"  --explain     the per-candidate table, on stderr",
	"  --dry-run     do not write the ledger and do not build the",
	"                account dir (config_dir is then null)",
	"  --model M     rank past a seat whose own weekly window for M is",
	"                spent with no spend headroom (with or without --gate);",
	"                --effort is read by --gate only",
	"  --gate --model M --effort E [--est-minutes N]",
	"                refuse (exit 2) when the picked seat's projected 5h",
	"                use exceeds 95% (CLAUDE_PICK_GATE_MAX), or is unmeasured,",
	"                or its usage reading is older than 600 s",
	"                (CLAUDE_PICK_CACHE_MAX_AGE), or its 5h reset is",
	"                already past, absent or unreadable, or a live weekly",
	"                window governing the lane (the aggregate, or the",
	"                model's own) is at or past CLAUDE_PICK_WEEK_SPENT",
	"                (100%) with no spend headroom left, or on a Max seat",
	"                (spend disabled) (gate-spend-wall), or with spend",
	"                unknown, or such a window is undated or unreadable",
	"                (gate-unmeasured), or a tuning value does not parse",
	"                (never a silent default). A plan with no 5h limit (a",
	"                Max seat) skips the 5h tests and needs a weekly",
	"                window governing the lane instead",
	"",
	"Exit: 0 picked · 2 refused (exhausted, or the gate) · 3 refused (machine)",
	"      4 unusable tenant table · 5 no profiles · 64 usage",
}

// additionsUsage is the usage text of what this program adds to the contract. It follows the
// contract's own text and changes none of it.
var additionsUsage = []string{
	"",
	"Added by seat-usher, beside the contract above:",
	"  --program NAME  the caller's name, for the messages and the report",
	"  --pool-table F  the pool table, as JSON, read from the file F, or from",
	"                standard input when F is -",
	"  --account-dir-builder C",
	"                the command that builds a seat's account directory: it is",
	"                run with the seat's name and prints the directory",
	"  --no-account-dir",
	"                pick for real, ledger entry included, and build no account",
	"                directory: for a caller that builds its own. config_dir is",
	"                null, and a builder named beside it is not run",
	"  --verdict P [--model M]",
	"                no pick: one JSON object with the ranker's verdict on the",
	"                seat P as it stands, for M when one is named. Exit 0",
	"                whatever the verdict",
	"  --json-5h-limit",
	"                with --json: add \"no_five_hour_limit\" to the object's",
	"                \"usage\", true when the picked seat's plan has no 5h limit",
	"                and false otherwise. Without it the object is the",
	"                contract's, key for key",
	"  --version     print this program's name and the version it was built at,",
	"                and nothing else",
	"",
	"The pool table may carry the caller's own answer to \"which tenant\", as",
	"\"resolution\": {\"tenant\", \"state\", \"why\"}. It is then taken as it is, and",
	"the directory is not resolved here.",
}

// programToken stands for the program's name in the usage text.
const programToken = "%PROGRAM%"

// ContractUsage is the usage text of the contract, as the reference picker prints it under the
// given name.
func ContractUsage(program string) string {
	return strings.ReplaceAll(strings.Join(contractUsage, "\n"), programToken, program) + "\n"
}

// AdditionsUsage is the usage text of what seat-usher adds to the contract.
func AdditionsUsage() string {
	return strings.Join(additionsUsage, "\n") + "\n"
}

// usageText is the whole usage text: the contract's, then the additions.
func usageText(program string) string {
	return ContractUsage(program) + AdditionsUsage()
}
