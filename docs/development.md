# Development

## The check

```sh
just check
```

It runs `gofmt`, `go vet`, [staticcheck](https://staticcheck.dev) and the tests. staticcheck runs
twice: its default checks over everything, and then unused code with the tests left out, so that
code only a test uses counts as unused. It is installed at the version the justfile pins. It is not a
`go.mod` tool, because it needs a newer Go than this module's floor:

```sh
go install honnef.co/go/tools/cmd/staticcheck@$(just --evaluate staticcheck_version)
```

CI (`.github/workflows/ci.yml`) runs this recipe on the Go release the workflow names, and then the
tests again under the race detector. That release and the staticcheck version move together: a
staticcheck release cannot read what a Go release newer than itself compiles. Two more jobs run
`go vet` and the tests on the Go version `go.mod` names, and scan the whole history for secrets.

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
part of the pick, and every one of them showed. The gate's comparisons were checked with fifteen
rules broken one at a time, each in a copy of its own: breaking them together hides one rule behind
another, because a refusal ends the gate's tests where it happens.

The command's tests were checked the same way on 2026-12-04, with 57 rules broken one at a time: in
the flags, the exit codes, the JSON and its formatting, `--explain`, the pin, the builder, the tenant
resolver, the owner parser, and the three things the command adds (a pick that builds no account
directory, the verdict on one named seat, the caller's own resolution). 56 copies failed. The other
one builds an account directory after a refusal, and changes nothing: a refusal has already cleared
the seat there is to build for. The replay of the recorded answers alone, which is all a machine
without the picker has, failed 30 of the 57; tests that need no picker failed the other 26, so none
of the 56 needs the picker to be caught. The resolver, the owner parser and the three additions are
not reached by any record, because no row of the picker's table routes a directory or uses an
addition; they are pinned by their unit tests and, where the picker is at hand, by the side-by-side
run.

The two additions made before the first release were checked the same way on 2026-12-05, with 12
rules broken one at a time: five of `--version` (it reads on past itself, it goes on to a pick, it
prints the caller's name, a build with no version, the usage text) and seven of the key
`--json-5h-limit` adds (printed unasked, always false, true for every unmeasured 5h figure, taken
without `--json`, taken beside `--verdict`, asked for and not printed, printed under another name).
All 12 copies failed, each in a test that needs no picker.

The posture tables in [postures.md](postures.md) compare nothing with the picker: each row states
what the ranker and the gate say about one seat. They were checked the same way all the same, with
19 rules of the two broken one at a time, and each had to fail the row it belongs to. Two of the 19
keep a refusal's state and change only its cause, which is why every row whose gate refuses names
the words of the refusal's reason.

## The recorded answers

```sh
just record /path/to/dotfiles
```

This replaces `testdata/reference/`, the picker's recorded answers that the replay in
[parity.md](parity.md) runs on. Record again when the picker's table gains or changes a command-level
row. It needs what the side-by-side run needs, and the picker's table at `scripts/test-claude-pick.sh`.

The recorder copies the picker and its table into a temporary directory and puts a wrapper where the
table expects the picker's command. The table then runs as it always does, from an empty environment
and a made-up HOME, and the wrapper keeps each run: the fixture HOME before the run, the arguments,
the environment, the pool table as the picker read it, the second the clock stood at, both streams,
the exit code and the ledger afterwards. A run is started at the top of a second and is thrown away,
with the whole recording, if the clock moved during it: a record must be the answer for one moment.

Three things keep a record from being wrong or private:

- Nothing is written unless every row of the table passed under the wrapper. A wrapper that changed
  an answer would fail a row.
- A row is attached to the last run of the command before it, and a run that no row asserts on
  stops the recording. The attachment reads the table as it is written today: a row counts as
  command-level when it names the variables the table keeps a run's answer in. A table that came to
  assert through a saved copy of an answer, or through a new helper, would need the recorder taught
  about it, and the replay holds the number of runs and rows so that such a change shows.
- Every path of the recording machine is replaced by a placeholder, the environment is kept by an
  allow-list, and a record that still names the recording user's home, the temporary directory or one
  of the table's canary strings stops the recording.

The table takes about 80 seconds. It runs under the same ceiling as the side-by-side run, for the
same reason.

## The journal

Every run that reaches a pick adds one line to `$SEAT_USHER_JOURNAL`, or by default to
`seat-usher/journal.jsonl` under `$XDG_STATE_HOME` (`~/.local/state`). A line is one JSON object: `at`
(epoch seconds), `program`, `request` (the directory, the pins, the lane and the switches),
`exit_code`, `elapsed_ms`, `fault` (why a run ended before a pick, such as a pinned seat with no
credential) and `answer`, which is the object `--json` prints, key for key. A verdict on one seat
(`--verdict`) picks nothing and writes no line.

The file is readable by its owner only, because it names the directories a person works in. Past
4 MiB it is renamed to `journal.jsonl.1`, replacing the one before it, and a new file is started.
Setting `SEAT_USHER_JOURNAL` to nothing turns the journal off. A journal that cannot be written is
skipped without a word: it is a record of answers and never part of one.

## Layout

| Package | Job |
| --- | --- |
| `cmd/seat-usher` | The program: one run of the command on the process's arguments, streams, environment and clock. |
| `internal/cli` | The command line: the flags, the exit codes, and the order a run reads, decides, prints and journals in. |
| `internal/report` | What a run prints: the JSON object as jq would write it, `--explain`, the refusal line, the journal line. |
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
| `internal/tenants` | The pool table: which seats a tenant may use, spill onto and borrow, and which tenant a directory belongs to, by its remotes' owners, its place and the default. |
| `internal/policy` | The pick: pool, spill and overflow, tiers, the tie-break, least-bad, the refusals, the last resort. |
| `internal/reference` | Test support: fixture seats and repositories, running the zsh picker beside this code, and recording and replaying its command's answers. |
| `internal/locktest` | Test support: holding the ledger lock from a second process. |

Two postures read the same facts. The ranker (`ordering`) is tolerant: it believes an older reading and
does not refuse a seat for what it could not read. The gate (`admitting`) is strict: it refuses what
it cannot measure. Keeping the facts in one place and the two decisions apart is the point of the
layout, and [postures.md](postures.md) lists the places the two differ and the places they must
agree, each with its evidence.
