# The two postures

Two parts of seat-usher decide on the same facts about a seat, and they decide differently on purpose.

- **The ranker** (`internal/ordering`) puts the seats of a pool in order for any session. It is
  tolerant: it believes a reading up to an hour old, and it never turns missing data into a refusal.
  A seat it cannot measure ranks after every measured one and is still there to be picked. A person
  blocked by missing data is the worse outcome.
- **The gate** (`internal/admitting`) decides whether a headless lane may start on one seat. It is
  strict: it believes a reading up to ten minutes old, and it refuses what it cannot measure. A lane
  runs unwatched, and one started on a spent seat dies mid-task.

Both rules were arrived at by measurement, and each place they part has its own evidence. The list is
kept as two tests, so that it cannot go stale: `TestWhereTheGateAndTheRankerDifferOnPurpose` and
`TestWhereTheGateAndTheRankerMustAgree`, in `internal/admitting/posture_test.go`. Each row there is one
seat, what each posture says about it, and where the picker's own record decides it. This page is the
same list for a reader.

## Where they differ on purpose

| The seat | The ranker | The gate | Why |
| --- | --- | --- | --- |
| Its reading is a thousand seconds old | `eligible`: fresh for an hour | Refused, unmeasured: stale after ten minutes | One variable, `CLAUDE_PICK_CACHE_MAX_AGE`, with two defaults. An hour keeps the ranking alive through an outage of whatever refreshes the readings. Ten minutes is for the gate: two seats were measured going from 7% to 100% in forty minutes. |
| It has no reading at all | `unknown`: ranked last, still picked when nothing else is left | Refused, unmeasured | "Unknown" must never read as room for an unwatched lane. |
| Its reading's age cannot be read | Not held against it | Refused, unmeasured | The ranker calls a reading stale only when it knows the age. Every other test of the gate rests on the reading being current. |
| Its 5h window has already reset | `eligible`: the old figure is an upper bound on the new window, so it is safe to rank on | Refused, unmeasured | The figure describes a window that no longer exists. A file touched without being rewritten once passed for fresh. |
| Its 5h figure is above zero and names no reset | `eligible`: an absent reset is the common case | Refused, unmeasured | The age dates the reading, never the window it describes. Exactly zero is exempt, and there the two agree. |
| It is at 40% of its 5h window | `eligible`: its wall is at 97%, now | Refused, projected: 40% now plus the lane's rate times its length passes the cap of 95% | The ranker asks where the seat is. The gate asks where it will be when the lane ends. |
| `CLAUDE_PICK_WEEK_SPENT` is set to a word | Falls back to 100 and warns | Refused, misconfigured, naming the variable and the value | The word once read as 0 and turned one typo into a refusal on every seat, so the ranker falls back. The gate never takes a default for a setting it cannot read: a rate read as 0 once admitted a lane at 90%. |
| Its model's window is spent, its reset is past, and the reading has no fetch stamp | Clear: a past reset is a lapse | Refused, unmeasured: undated | With only the file's time, a rewrite that touched the plan alone keeps a cache fresh while the window lapsed and refilled. |
| Its model's window is spent and live, and its spend cannot be read | Demoted, with a warning that it may bill | Refused, unmeasured | Missing data is not a wall to the ranker. The gate is never optimistic. |
| Its week is spent and live, and its spend cannot be read | Demoted | Refused, unmeasured | The same rule, for the aggregate week. |
| Its model's window has a utilization that cannot be read | `unknown`: ranked last | Refused, unmeasured | The window governs the lane, so "cannot tell" is not "not spent". |
| Its model's window is spent and names no reset | `unknown`: ranked last | Refused, unmeasured: undated | An absent reset is not a lapse. |

## Where they must agree

These were apart once. Each was brought together on a measurement or a review, and a difference here
is a defect: a gated pick would choose a seat and then refuse it.

| The seat | Both say | Why |
| --- | --- | --- |
| Its week is spent and it has no spend limit configured | A wall | Measured 2026-09-27: such a seat refused every model. Until then the gate called it unmeasured and the ranker only demoted it. |
| Its model's window is spent and it has no spend limit configured | A wall | Measured 2026-12-02: one prompt on that model came back refused, with the seat's week at 68%. |
| Its model's window is spent and its spend headroom is gone | A wall | The ranker was once blind to the model: it ranked such a seat first, and the gate then refused it. |
| Its model's window is spent and it has spend headroom | Usable: it bills | A spent window is a wall only where the seat cannot bill past it. |
| It has no 5h limit, and its week is under the spent line | Measured, and usable | Such a plan has no 5h window to read. Its reading's age and its weekly windows decide. |
| It has no 5h limit, and no weekly window governs the session | Unmeasured | Ranking it first, or admitting it, would be deciding on no data. |
| It has no 5h limit, and its week's reset is past | Room | The week rolled over after the reading. When the two disagreed, a gated pick chose this seat and then refused it. |
| Its 5h figure is exactly zero and names no reset | Usable | clauth leaves the reset out precisely where a window has not started, and zero means the same in any window. |

## One difference with evidence on one side only

A spent aggregate week that names no reset, on a seat with nothing to bill past it, is `exhausted` to
the ranker and unmeasured to the gate. Both refuse it. The picker's record explains the gate's side (an
absent reset is not a lapse, so the window is undated) and says nothing about the ranker's, which has
never dated the aggregate week. It is today's behaviour, so it is kept, and
`TestGateAndRankerNameAnUndatedSpentWeekDifferently` pins it.
