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

The side-by-side tests start a shell that sources the picker and calls its functions, a few thousand
short processes in all. A test whose subject can start processes can also start too many, so the
recipe runs inside a transient systemd scope with a ceiling on tasks and on run time:

```sh
systemd-run --user --scope --quiet --slice-inherit -p TasksMax=256 -p RuntimeMaxSec=600 …
```

The ceiling was sized from a measurement, not picked: the full check, cold build cache included, peaked
at 38 tasks (`pids.peak` of the scope, on an 8-core machine, 2026-12-03). 256 leaves room for a machine
with more cores and is far below what a runaway needs to hurt. `--slice-inherit` keeps the scope inside
whatever slice the caller is already in, so an outer limit still applies.

The recipe needs a systemd user manager. On a machine without one, set the variable and run
`go test ./...` yourself, under whatever limit that machine offers.

The picker is only read and run. Its HOME is a temporary directory that the test removes, it starts
from an empty environment, and nothing under the real HOME is written.

## Layout

| Package | Job |
| --- | --- |
| `internal/reading` | A figure and how far it can be trusted: measured, absent, unreadable or stale. |
| `internal/instant` | The picker's timestamp parser. |
| `internal/clauthstore` | Reads clauth's files: the usage cache, the login state, the quarantine list. |
| `internal/judge` | States the facts about one seat at one moment. Decides nothing. |
| `internal/tuning` | Reads the `CLAUDE_PICK_*` environment knobs. |
| `internal/ordering` | The ranker's posture: a seat's class, and the verdict on its model's window. |
| `internal/reference` | Test support: fixture seats, and running the zsh picker beside this code. |

Two postures read the same facts. The ranker (`ordering`) is tolerant: it believes an older reading and
never turns missing data into a refusal. The gate, which comes later, is strict. Keeping the facts in
one place and the two decisions apart is the point of the layout.
