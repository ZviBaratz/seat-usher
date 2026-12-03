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

## Where this code answers differently

Six inputs, none of which clauth writes or a caller sets. In each, the picker's answer is an accident
of the shell, and reproducing it would mean reproducing the accident.
`TestDocumentedDifferencesFromTheReferencePicker` pins every row from both sides, so this table cannot
go stale without a test failing.

| Input | The picker | seat-usher |
| --- | --- | --- |
| A 5h utilization of 1e17 or more, which jq prints as `1e+20` | Keeps the text. It is not `unknown`, so the seat counts as measured; it is not digits, so no test compares it. The seat is `eligible`. | No reading: `unknown`. |
| A weekly utilization of 1e17 or more | The weekly test has no digits guard, so the shell compares the text as a float: `exhausted:weekly window 1e+20% used`. | The figure is unreadable, and the seat is judged without it. |
| A cache file holding two JSON values | jq prints two lines, and they are split as one row. The first value mostly wins. | The reading is lost: `unknown`. |
| A cache holding a `nan` literal | jq accepts it and prints null: that one field is absent. | Go's decoder refuses the file. The reading is lost: `unknown`. |
| A fraction in `CLAUDE_PICK_5H_EXHAUSTED`, `CLAUDE_PICK_WEEK_EXHAUSTED` or `CLAUDE_PICK_CACHE_MAX_AGE` | The shell compares in floating point. | The knob falls back to its default. |
| An expression in one of those three knobs, such as `3+2` | The shell evaluates it. | The knob falls back to its default. |

The picker already validates a fourth knob, `CLAUDE_PICK_WEEK_SPENT`, and falls back to the default
when it is not a whole number. The last two rows apply that rule to the three it does not validate.

## What is kept although it looks wrong

Parity cuts both ways. These are today's behaviour, so they are this program's:

- **A bare word in an unvalidated knob is 0.** `CLAUDE_PICK_5H_EXHAUSTED=oops` makes every measured
  seat exhausted, because the shell reads the word as the name of an unset variable.
- **A malformed zone still yields an instant.** `2099-01-01T00:00:00+1:30` is not RFC 3339, and the
  picker's arithmetic turns it into a number all the same. The parser here does the same arithmetic.
- **A day past the end of its month carries over.** `2099-02-31` is read as 3 March.
- **A utilization that is present and not a number loses the whole reading** in the 5h block, and only
  itself in the weekly block. The picker's one jq program fails on the first and tolerates the second.
