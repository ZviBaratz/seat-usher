# Development

## The check

```sh
just check
```

It runs what CI runs: `gofmt`, `go vet`, unused-code detection and the tests. Unused code is found by
[staticcheck](https://staticcheck.dev) at the version the justfile pins. It is not a `go.mod` tool,
because it needs a newer Go than this module's floor:

```sh
go install honnef.co/go/tools/cmd/staticcheck@$(just --evaluate staticcheck_version)
```

## The side-by-side run

```sh
just side-by-side /path/to/dotfiles
```

This runs the same tests with `SEAT_USHER_REFERENCE_DOTFILES` set, which turns on the comparisons with
the zsh picker described in [parity.md](parity.md). It needs `zsh` and `jq`, and a checkout that holds
the picker at `zsh/zshrc.herdr`.

Without the variable those tests skip, so `just check` needs neither the picker nor zsh.

### Why it runs under a cap

The side-by-side tests start shells that source the picker and call its functions, a few thousand
short processes in all. Two of them also start a shell that holds the ledger lock. A test whose subject can start processes can also start too many, so the
recipe runs inside a transient systemd scope with a ceiling on tasks and on run time:

```sh
systemd-run --user --scope --quiet --slice-inherit -p TasksMax=256 -p RuntimeMaxSec=600 …
```

The ceiling was sized from a measurement, not picked: the full side-by-side run followed by the plain
check peaked at 46 tasks (`pids.peak` of the scope, on an 8-core machine, 2026-12-04). 256 leaves room
for a machine with more cores and is far below what a runaway needs to hurt. `--slice-inherit` keeps the scope inside
whatever slice the caller is already in, so an outer limit still applies.

The recipe needs a systemd user manager. On a machine without one, set the variable and run
`go test ./...` yourself, under whatever limit that machine offers.

The picker is only read and run. Its HOME is a temporary directory that the test removes, it starts
from an empty environment, and nothing under the real HOME is written. The machine's load is read
from a fixture too, so a busy machine changes no answer.

### Checking the comparison itself

A comparison that cannot fail proves nothing. After changing a side-by-side test, copy the module,
break a rule in the copy, and run the side-by-side there: it must fail, in the field that rule
governs. The pick's comparison was last checked this way with eight rules broken at once, one in each
part of the pick, and every one of them showed. The gate's comparisons were checked with fourteen
rules broken one at a time, each in a copy of its own: breaking them together hides one rule behind
another, because a refusal ends the gate's tests where it happens.

## Layout

| Package | Job |
| --- | --- |
| `internal/reading` | A figure and how far it can be trusted: measured, absent, unreadable or stale. |
| `internal/instant` | The picker's timestamp parser. |
| `internal/clauthstore` | Reads clauth's files: the usage cache, the login state, the quarantine list. |
| `internal/judge` | States the facts about one seat at one moment. Decides nothing. |
| `internal/tuning` | Reads the `CLAUDE_PICK_*` environment knobs. |
| `internal/ordering` | The ranker's posture: a seat's class, the verdict on its model's window, and its score. |
| `internal/admitting` | The gate's posture: whether a headless lane may start on a seat, and what it would bill. |
| `internal/holders` | Counts the live sessions on a seat, from this layer's pidfiles and clauth's live sessions. |
| `internal/ledger` | The round-robin ledger and its lock, both shared with shells that still run the zsh picker. |
| `internal/machine` | Reads the machine's load and swap, and says when a new session would thrash. |
| `internal/tenants` | The pool table: which seats a tenant may use, spill onto and borrow. |
| `internal/policy` | The pick: pool, spill and overflow, tiers, the tie-break, least-bad, the refusals, the last resort. |
| `internal/reference` | Test support: fixture seats, and running the zsh picker beside this code. |
| `internal/locktest` | Test support: holding the ledger lock from a second process. |

Two postures read the same facts. The ranker (`ordering`) is tolerant: it believes an older reading and
never turns missing data into a refusal. The gate (`admitting`) is strict: it refuses what it cannot
measure. Keeping the facts in one place and the two decisions apart is the point of the layout, and
[postures.md](postures.md) lists every place the two differ on purpose, each with its evidence.
