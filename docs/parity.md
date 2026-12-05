# Parity with the zsh picker

Version 1 of seat-usher is a port. It must give the answer the zsh picker gives, including the
answers that look wrong: a caller that works today must work unchanged. A rule that deserves to change
is changed later, on its own, where the change can be seen.

## What is compared

**Ported rows.** The picker has an acceptance table of 657 rows. A row that covers a finished part of
this program is a Go test, named for what it pins.

**The side-by-side run.** One fixture HOME holds a few hundred synthetic seats. Each goes through the
picker's own functions and through this code, and the two answers are compared field by field:

- what was read from the usage cache: both utilizations, both resets as a duration and as an instant,
  the reading's age, the plan tier, the spend state and its text, the fetch stamp, and whether the
  plan has a 5h limit;
- the verdict on the session model's own weekly window: its kind, state, label, utilization, reset and
  reason;
- the seat's class and the reason for it.

The seats come from three places: the fixtures the picker's table builds, caches whose shape no row
covers (wrong types, odd numbers, text that needs escaping), and a fixed sample of the cross product
of the inputs the class reads. The table's seats are compared again under each of a dozen settings of
the environment knobs.

The picker reads the real clock and this code is handed one. A comparison therefore accepts the answer
for any second between the start and the end of the picker's run.

The timestamp parser has its own run: about 3,400 strings, well-formed and not, through both parsers.

**The pick, side by side.** 133 fixtures go through the picker's one entry point and through
`policy.Pick`: 73 written by hand, one per path through the pick, and 60 drawn in a fixed
pseudo-random order from the seat shapes, the table shapes and the seat states (quarantined,
disabled, held by live and dead sessions). Each fixture is picked from six times: interactive and
headless, with and without a model, and forced. Everything the picker publishes is compared:

- the exit code, the seat, the state, the class and the reason;
- the picked seat's figures, score, holders, load, spend and model window;
- the spill and overflow flags, the least-bad seat and both quoted resets;
- the machine's load, thread count and swap as the pick read them;
- every warning and every skipped entry, in order;
- the ranking row of every seat looked at, column by column, and the same for every exhausted seat;
- the exhausted-pool report, line by line.

A pick reads the clock several times in the picker and is handed one moment here, or two: the moment
figures are measured from, and the moment a wait is turned back into a time of day. Each field is
therefore compared on its own against every pair of moments the picker's run spanned.

One answer of the picker's is that of no moment. It measures each exhausted seat's wait from its own
reading of the clock, and names the seat with the shortest wait as the earliest to reset. When two
seats reset at the same second and the clock ticks between the two readings, the second seat's wait
is one second shorter, and the picker names it. This code measures both from one moment and names
the first, as the picker does when the clock does not tick. The comparison fails on such a fixture
when that happens and passes when it is run again: it was seen once, on 2026-12-04, in the fixture
of a walled Max pool that spills.

One more pick per fixture is made for real, and the ledger each implementation leaves is compared.

The comparison itself is checked. A copy of the code with eight rules broken, one in each part of
the pick, must fail the run, and each broken rule must show in the field it governs. A comparison
that cannot fail proves nothing, so the check is repeated whenever the comparison changes.

**The gate, side by side.** 190 seat shapes go through the picker's command, pinned to the seat
with `--profile` and gated, and through `admitting.Decide`. They are the fixtures of the picker's own
gate rows, the odd shapes measured on it since (a utilization below zero, a reset in year 1, a reading
from the future), a disabled seat and a quarantined one that are pinned anyway, and a fixed sample of
the cross product of what the gate reads. Each is asked about a Fable lane and an Opus lane, and
seven of them are asked again under each of 59 settings: the
cap, the rate and its table, the age limit, the spent line, the lane's length, and values written
oddly (padded with zeros, signed, blank, a word). What is compared is the answer's state, reason, exit
code and seat, and every key of its gate object: 13,481 fields in all, with no difference on 2026-12-04.

Seventeen more picks are ranked and then gated, through the picker's command and through
`policy.Pick` followed by `ApplyGate`: a seat the ranker admits and the gate refuses, a seat walled
for the model that never reaches the gate, a seat that bills, a seat with no 5h limit, the unknown
tier, the least-bad seat, the last resort, and a walled seat picked through `CLAUDE_PICK_SPENT_OK`.
That is 232 more fields, with no difference.

These comparisons are checked like the others, one rule at a time: fifteen rules of the gate were
each broken in a copy of their own, and every copy failed, in the field its rule governs. The
fifteen are the projection (one point high), the exemption of a 5h figure of exactly zero, a 5h
window that has rolled, which of two tied walls is reported, the fetch stamp a lapse needs, spend
disabled as a wall, what counts as a measured bill, the aggregate week's name in a reason, a lapsed
week on a seat with no 5h limit, the blanking of a setting at fault, a window exactly at the spent
line, the age limit, the seat cleared by a refusal, the age of the pick's own reading, and a quarantined
seat refused where the picker admits it.

**The score** has its own run: a grid of about 13,600 points under nine settings of its weights, each
scored by the picker's function and by this code.

**The ledger lock** is tested across the two programs: a zsh holding the lock the way the picker takes
it keeps this program out, and this program holding it keeps a zsh out.

**Recorded answers.** 294 rows of the picker's table assert on the picker run as a command. Those
rows are not ported one by one. The table itself was run once with a wrapper around the picker's
command, and each of its 154 runs was kept whole in `testdata/reference/`: the fixture HOME, the
arguments, the environment, the pool table, the second the clock stood at, and the answer. The replay
(`TestRecordedAnswersOfTheReferencePicker`) lays each record out, runs this command on it with the
clock at the recorded second, and compares the exit code, both streams and the ledger left behind,
byte for byte. A row of the table is a function of those, so a record that replays pins every row
that asserted on its run, and each record lists them. That is 288 of the rows, on 151 records. The
other six rows assert on three runs this command answers differently on purpose, listed under "Rows
with nothing to port": there the replay requires a difference and pins this command's own answer.
A test holds the two counts, 154 runs and 294 rows, so that a record cannot go missing unnoticed.

The replay sees what a record holds and no more. It compares one file after the run, the ledger, so
a run that left something else behind would pass. Only one recorded run is a real pick: the table's
other runs are previews, pins and refusals, so the ledger after a pick that follows another, after a
pinned pick and after a pick the gate refuses is compared with the live picker instead, below. No
record has a pool table that routes, a live session, or a machine that is measured and healthy:
those are pinned below the command, by the ported rows and the side-by-side runs of each part.

The replay needs neither the picker nor zsh, so it runs everywhere. A record names nothing of the
machine it was made on: its paths are placeholders, its seats are the table's made-up ones, and
recording stops unless every row of the table passes. The records were made twice, a few minutes
apart, and both sets replay with no difference.

**The command, side by side.** What no row of the table reaches is compared with the live picker
instead, each side on its own copy of one fixture, on the whole of both streams:

- 37 command lines the parser refuses or answers without a pick;
- 42 picks, on both streams and on the ledger each leaves: lanes of other lengths than the default,
  a builder that fails or prints nothing, a real pick the gate refuses, a pinned real pick, a pool
  that is used up, and pool tables that route by path and by a repository's owner or cannot be used;
- the 13 of those picks that have a pool table, run again the way a wrapper in the picker's own
  shell would run them: the picker's resolver names the tenant, the pool table carries its answer,
  and this command picks on it without asking git;
- the verdict on one named seat, for 13 seats, against the picker's own one-seat verdict, its test
  for a registered seat and the wall it names;
- the key `--json-5h-limit` adds, for 4 picks, against the variable the picker's function sets for
  its callers: a plan with no 5h limit, a seat with a 5h window, a seat that was never measured and
  a pool that is used up. The pick's own comparison holds the same variable on all its fixtures;
- the tenant resolver over 7 tables and 15 directories, with every reason it gives;
- the owner parser over 34 remote URLs in every form git accepts and every way one can be wrong;
- the JSON writer over 43 strings that need escaping or are not UTF-8, against jq itself.

**The credential canary.** A string shaped like a credential is planted in every seat's credential
file and in every other file of the seats' store, and the command is run every way it answers. The
string may appear on neither stream and in no journal line. The table's own canary rows are among the
records, and the replay searches the journal each of them leaves too.

**Speed.** The port had to be no slower than the picker. On 2026-12-04, alone on an 8-core laptop,
each program answered the same requests on its own copy of two fixtures, 40 times each. A preview
took the picker a median of 51 ms with one seat and 111 ms with six, and this command 2.0 ms and
2.4 ms. A real pick, which writes the ledger and runs the account-directory builder (a stub here),
took the picker 56 ms and 112 ms, and this command 2.9 ms and 3.0 ms.

## Where this code answers differently

Twelve inputs, none of which clauth writes or a caller sets. In each, the picker's answer is an
accident of the shell, and reproducing it would mean reproducing the accident.
`TestDocumentedDifferencesFromTheReferencePicker`, `TestDocumentedDifferencesInThePick` and
`TestDocumentedDifferencesInTheGate` pin each row but two from both sides on at least one input, so
those cannot go stale without a test failing. The rows about the locale and the holder's pid depend on
the machine the picker runs on, and are pinned from this side only.

| Input | The picker | seat-usher |
| --- | --- | --- |
| A 5h utilization of 1e17 or more, which jq prints as `1e+20` | Keeps the text. It is not `unknown`, so the seat counts as measured; it is not digits, so no test compares it. The seat is `eligible`. | No reading: `unknown`. |
| A weekly utilization of 1e17 or more | The weekly test has no digits guard, so the shell compares the text as a float: `exhausted:weekly window 1e+20% used`. | The figure is unreadable, and the seat is judged without it. |
| A cache file holding two JSON values | jq prints two lines, and they are split as one row. The first value mostly wins. | The reading is lost: `unknown`. |
| One of clauth's JSON files holding a `nan` literal | jq accepts it as a number. In a usage cache that one field is absent; a status file or a live-session file reads as if the `nan` were not there. | Go's decoder refuses the file. A usage cache is lost: `unknown`. A status file names no last resort. A live-session file ends the count of holders there. |
| A fraction in a numeric knob the picker does not validate | The shell computes in floating point: a comparison is a float comparison, and a score is printed as a float. | The knob falls back to its default. |
| An expression in one of those knobs, such as `3+2` | The shell evaluates it. | The knob falls back to its default. |
| Text the shell cannot evaluate in one of those knobs, such as `2x` | Each use fails in its own way. A comparison is false, so a threshold never applies. A score is empty. The tie-break chooses nobody, and the pick ends in "no usable account". A lock wait stops the shell with an error, and no pick comes back. | The knob falls back to its default. |
| A word in one of those knobs that names a variable the picker's shell has set, such as `UID` | The shell reads the variable: the knob is the user's id. | 0, as for any other bare word. |
| A ledger stamp that is not a whole number | The shell evaluates the text as arithmetic: a fraction is compared as one, and text it cannot evaluate never wins a tie. | The stamp reads as 0, which is "never picked". |
| Seat names that the locale orders differently from their bytes, such as `a1` beside `a-10`, or mixed case | Sorted by the shell's locale. Under `en_US.UTF-8` that is `a1 A1 a-10`; under `C` it is `A1 a-10 a1`. | Always bytewise, the `C` order. |
| A whole-number knob written with 19 digits or more | The shell truncates the number, says so on standard error, and computes with what is left. Twenty digits are a huge number: a threshold that never applies, a cap that admits every lane. Thirty overflow to below zero: a threshold that always applies, a cap that refuses every lane as a projection past it. | Not a number. The ranker's knob falls back to its default. The gate refuses as `gate-misconfigured`, naming the variable and the value, as it does for every setting it cannot use. |
| A holder's pid with more digits than a process id has | The shell truncates the number and signals whatever id is left. | Not a pid: the holder is not counted, and its pidfile is pruned like any other that names no live process. |

The picker already validates one knob, `CLAUDE_PICK_WEEK_SPENT`, and falls back to the default when it
is not a whole number. The three rows about knobs apply that rule to the knobs it does not
validate: the two exhaustion thresholds, the cache's maximum age, the score's five weights, the tie
band, the lock wait and the four machine thresholds.

The order of names decides three things: which of two seats wins a tie that nothing else breaks, the
order of the seats in a report, and the order clauth's live-session files are read in. Names of one
shape, such as `work-0`, `work-1` and `home-0`, sort the same either way.

Two more follow from the same cause and change no decision:

- **Day and month names in a reset time** are the shell's locale's in the picker and English here.
- **Dead pidfiles are pruned by a dry run** in both. It is today's behaviour, and it is kept.

### In the command

Five more are about the command itself. The first is checked by every comparison of a usage text,
which adds the block to the picker's text before comparing the two. `TestDocumentedDifferencesInTheCommand`
pins the next three from both sides. The last depends on the shell's hash order, and is pinned from
this side only.

| Input | The picker | seat-usher |
| --- | --- | --- |
| Any usage text: `--help`, or a command line at fault | The contract's usage text. | The same text, then a block that lists the options this program adds. |
| `--est-minutes` written with 19 digits | The shell truncates the number, says so on standard error twice, computes with what is left, and refuses the lane by its projection (exit 2). | A usage fault (exit 64): a length that long cannot be computed with. |
| `--est-minutes` written with 20 digits or more | A usage fault (exit 64), after the shell's own line about the truncation. | The same usage fault, without the shell's line. |
| A `TZ` that carries a daylight-saving rule of its own, such as `EST5EDT,M3.2.0,M11.1.0` | The C library applies the rule to every time of day it prints. | Times of day are printed in UTC. A zone given by name, and a name with a fixed offset, print as in the picker. |
| A pool table with two faults | Names whichever its hash order reaches first. | Names the first by tenant name. |

A machine with no git at all is the sixth, and no caller can meet it where the picker runs: both
refuse to pick a tenant (`git-error`), and each quotes its own message for the missing program. It
is pinned from this side only.

## What the command adds

None of these changes an answer the picker gives. Each is something the picker has no word for.

- **`--program NAME`** is the name the messages and the report are printed under. A caller that keeps
  the picker's contract passes the picker's name.
- **`--pool-table FILE`** reads the pool table as one JSON document, from a file or from standard
  input. The picker sources a zsh file instead. A document that cannot be read, or is not the
  document, is an unusable table (exit 4): never "every seat".
- **`--account-dir-builder COMMAND`** names the builder of a seat's account directory. The picker
  finds its own beside itself.
- **`--no-account-dir`** makes a real pick and builds no directory: the ledger is written exactly as
  a plain pick writes it, `config_dir` is null, and there is no warning about it. It is for a caller
  that builds its own. The picker's command can only do both or, with `--dry-run`, neither. A builder
  named beside it is not run, so a wrapper may name one always.
- **`--verdict SEAT [--model M]`** makes no pick. It prints one JSON object with the ranker's verdict
  on that seat as it stands: `verdict` is the text the picker's own one-seat verdict prints,
  `eligible` or `<class>:<why>`; `class` and `why` are its two parts; `wall` names the limit an
  exhausted seat is behind (`5h`, `week`, `model`), as a pick's report names it; `registered` says
  whether clauth keeps a directory under the name; and the reading the verdict rests on follows.
  It exits 0 whatever the verdict. It reads no pool table, ranks nothing, measures no machine load
  and writes neither the ledger nor the journal. An option that would shape a pick is a usage fault
  beside it, and so is a name that could not be a seat's. It is for the caller that puts a resumed
  session back on the seat it ran on.
- **`--json-5h-limit`** adds one key to the JSON object's `usage`, below the 5h figure:
  `no_five_hour_limit`. It is true when the reading the pick was made on says that the picked
  seat's plan has no 5h limit, and false otherwise: for a seat with a 5h window, for one that was
  never measured, for a last-resort seat that no pass looked at, and for a refusal, which names no
  seat. `usage.five_hour` is null both for such a plan and for a seat that was not measured, and
  the picker's object cannot tell the two apart. The picker's function tells the shell that called
  it, in a variable, and the key is that variable. Without the option the object is the contract's,
  key for key. The option needs `--json`: it is a usage fault without it, and beside `--verdict`.
  It is for a caller that reads the answer where it used to read the picker's shell variables.
- **`--version`** prints `seat-usher`, then the version the build was made at, and nothing else.
  That is the release's tag for a build installed at one (`go install …@v0.1.0`), and whatever the
  Go toolchain recorded for a build from a checkout: a pseudo-version, or `(devel)`. The name is
  this program's whatever `--program` says. Like `--help`, it ends the reading. It is for a caller
  that pins a release and checks which one is installed.
- **`resolution` in the pool table** is the caller's own answer to "which tenant": `{"tenant",
  "state", "why"}`. It is taken as it is, a refusal included, and the directory is then not resolved
  here and git is not asked. It is for a caller that shares its resolver with other tools and must
  say what they say. `--tenant` still comes first.
- **The journal.** Every run that reaches a pick, a preview included, adds one line of JSON to a file
  under the caller's state directory: what was asked, the answer as the JSON object states it, and
  how long the run took. It goes to neither stream, a journal that cannot be written changes no
  answer, and `SEAT_USHER_JOURNAL=` turns it off.

## Rows with nothing to port

Seven rows of the picker's gate section test a failed decode of the per-model windows: the picker
passes them between two of its functions as base64, and a jq that fails the decode must refuse the
lane rather than lose a wall. This code reads the windows once, as values, and has no such layer. A
malformed window is covered where it can still happen, in the reader: one bad element is one window,
and never hides the ones listed after it.

Three recorded runs of the command test the same layer, with a stand-in jq that fails the decode.
Six rows of the table assert on them. The replay lists the three (`zshOnlyRecords`), requires each to
have been run on the stand-in and to differ from this command's answer, so that the list cannot hide
a record that has come to agree, and pins what this command answers on the same seats instead: it
reads the windows the picker could not decode, so it admits the healthy seat and the seat that bills
past its spent windows, and refuses the seat behind its aggregate week as the picker does.

One row of the table reads the picker's source: it counts the places the command loads a file of
shell functions it must not depend on. It asserts on no run, and this program has no such file.

## What is kept although it looks wrong

Parity cuts both ways. These are today's behaviour, so they are this program's:

- **A bare word in an unvalidated knob is 0.** `CLAUDE_PICK_5H_EXHAUSTED=oops` makes every measured
  seat exhausted, because the shell reads the word as the name of an unset variable.
- **A knob of blanks only is 0 too.** The shell reads ` ` as it reads a word that names nothing.
- **A malformed zone still yields an instant.** `2099-01-01T00:00:00+1:30` is not RFC 3339, and the
  picker's arithmetic turns it into a number all the same. The parser here does the same arithmetic.
- **A zone written without a colon keeps all four digits as its hours.** `+0530` is read as 530
  hours and 30 minutes. `+0000` reads right, and clauth writes `+00:00`.
- **A day past the end of its month carries over.** `2099-02-31` is read as 3 March.
- **A utilization that is present and not a number loses the whole reading** in the 5h block, and only
  itself in the weekly block. The picker's one jq program fails on the first and tolerates the second.
- **A negative tie band chooses nobody.** `CLAUDE_PICK_RR_BAND=-1` puts even the best seat outside the
  band. The pick then goes on to the exhausted seats and the last resort, and a refusal that follows
  still carries the class of the tier it could not choose from.
- **A negative lock wait has no end.** `CLAUDE_PICK_LOCK_WAIT=-1` waits for the ledger lock until its
  holder lets go, because that is how the shell's lock reads a negative timeout. Zero is one try.
- **A live-session file that is not JSON hides the files after it.** The picker reads every such
  file in one jq run, in name order, and jq stops at the first text it cannot parse. The sessions
  listed in the later files are not counted as holders.
- **A live-session file that cannot be opened hides the files after it, but for one value.** jq
  looks for such a file before each value it reads, and by then the next value is on its way: that
  one is still read, and nothing after it.
- **The live-session files are one stream.** A value may begin in one file and end in the next. A
  byte order mark is skipped at the very start and nowhere else: in a later file it is not JSON,
  and ends the run there.
- **A missing profile list is a warning on every pick**, and because a machine refusal quotes the last
  warning, it is then that warning the refusal quotes.
- **The last warning is the machine refusal's reason**, whatever that warning is about.
- **One fraction digit of load is read as hundredths.** A one-minute load of `1.5` is read as 1.05.
  The kernel always writes two digits, so the picker never meets the case.
- **A week exhausted only by the armed `CLAUDE_PICK_WEEK_EXHAUSTED` knob quotes a 5h reset.** The knob
  is inert at its default, and the picker's record keeps this as a known choice.
- **A gated last resort is always refused as unmeasured.** The gate judges the figures the pick
  published, and a last-resort seat was looked at by no pass, so it has none, however healthy its
  cache is. The refusal says the seat "has no measured 5h window".
- **A pinned seat is gated even when it is disabled or quarantined.** A pin overrides the ranking and
  warns; the gate then judges the seat's reading like any other.
- **Only the first setting at fault is named and blanked.** A second bad setting beside it is
  reported in the answer as it was written.
- **The gate's reasons print a year without padding.** A reset in year 1 reads `1-01-01T00:00:00Z`,
  as the C library prints it. clauth writes no such instant.
- **A projection too large for 64 bits wraps.** A rate and a lane's length of up to 18 digits are
  each read whole, and their product can pass what the shell computes with, and so what this code
  does. The projection is then whatever the wrapped number is. `--est-minutes 100000000000000000`
  projects a figure below zero, which is under every cap, and the lane is admitted. No caller
  writes such a length.
- **A pick the gate refuses has still taken its turn in the ledger.** The pick is made first and the
  gate is asked about the seat it ended on, so the next pick sees a turn no session used. A pinned
  pick ranks nothing and takes no turn.
- **A pinned seat with no credential prints one line and nothing else.** With `--json` too: the run
  ends before there is an answer to print, and exits 5.
- **`--help` ends the reading.** Whatever follows it on the command line is not looked at, a fault
  included.
- **An account directory that could not be built is a warning, and only where warnings are
  printed.** The pick still succeeds, and a caller that asked for the bare name is told nothing.
- **git is asked about the directory whenever there is a pool table**, even one with no route by
  owner. A directory that does not exist is therefore a refusal (`git-error`, exit 4) and not the
  table's default.
- **A GitHub remote that matches no route keeps the directory out of the path table.** Such a
  directory gets the default tenant even under a path route: its remote has already answered.
