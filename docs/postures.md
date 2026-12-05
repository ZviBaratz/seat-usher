# The two postures

Two parts of seat-usher decide on the same facts about a seat, and they decide differently on purpose.

- **The ranker** (`internal/ordering`) puts the seats of a pool in order for any session. It is
  tolerant: it believes a reading up to an hour old, and it does not refuse a seat for what it could
  not read. A seat it cannot measure ranks after every measured one and is still there to be picked.
  What the picker's record weighs against a stricter ranker is a false hard block: every headless
  caller refusing while work was still possible.
- **The gate** (`internal/admitting`) decides whether a headless lane may start on one seat. It is
  strict: it believes a reading up to ten minutes old, and it refuses what it cannot measure. A lane
  runs unwatched, and one started on a spent seat dies mid-task.

Most of these rules rest on a measurement. Some rest on a decision taken before the measurement
existed, or on reasoning about what each posture is for, and each row says which. The list is kept as
three tests, so that it cannot go stale: `TestWhereTheGateAndTheRankerDifferOnPurpose`,
`TestWhereTheGateAndTheRankerMustAgree` and
`TestWhereTheGateAndTheRankerDifferWithEvidenceOnOneSideOnly`, in
`internal/admitting/posture_test.go`. Each row there is one seat, what each posture says about it, and
where the picker's own record decides it. This page is the same list for a reader.

A row checks the ranker's class and its reason and, where the row is about them, its verdict on the
model's own window and the week as it counts it. On the gate's side it checks the verdict, the state
and the cause the refusal names. What the pick then does with a seat, demoting one that bills and
warning about it, belongs to the pick and is pinned there, in `internal/policy`.

## Where they differ on purpose

| The seat | The ranker | The gate | Why |
| --- | --- | --- | --- |
| Its reading is a thousand seconds old | `eligible`: fresh for an hour | Refused, unmeasured: stale after ten minutes | One variable, `CLAUDE_PICK_CACHE_MAX_AGE`, with two defaults. An hour keeps the ranking alive through an outage of whatever refreshes the readings. Ten minutes is for the gate: the picker's record cites two seats that went from 7% to 100% in forty minutes. |
| It has no reading at all | `unknown`: ranked last, still picked when nothing else is left | Refused, unmeasured | "Unknown" must never read as room for an unwatched lane. |
| Its 5h window has already reset | `eligible`: the old figure is an upper bound on the new window, so it is safe to rank on | Refused, unmeasured: the window has rolled | The figure describes a window that no longer exists. A file touched without being rewritten once passed for fresh. |
| Its 5h figure is above zero and names no reset | `eligible`: the class does not read the 5h reset, and an unknown one costs the seat only its bonus | Refused, unmeasured: no reset | The age dates the reading, never the window it describes. Exactly zero is exempt, and there the two agree. |
| It is at 40% of its 5h window | `eligible`: its wall is at 97%, now | Refused, projected: 40% now plus the lane's rate times its length passes the cap of 95% | The ranker asks where the seat is. The gate asks where it will be when the lane ends, which takes a lane length the ranker does not have. |
| `CLAUDE_PICK_WEEK_SPENT` is set to a word | Falls back to 100, and keeps the word for the pick's warning | Refused, misconfigured, naming the variable and the value | The word once read as 0 and turned one typo into a refusal on every seat, so the ranker falls back. The gate never takes a default for a setting it cannot read: a rate read as 0 once admitted a lane at 90%. |
| Its model's window is spent, its reset is past, and the reading has no fetch stamp | Clear: a past reset is a lapse | Refused, unmeasured: undated | With only the file's time, a rewrite that touched the plan alone keeps a cache fresh while the window lapsed and refilled. |
| Its model's window is spent and live, and its spend cannot be read | Still ranked: the window reads as billing, so the pick demotes the seat and warns that it may bill | Refused, unmeasured: spend unreadable | Missing data is not a wall to the ranker. The gate is never optimistic. |
| Its week is spent and live, and its spend cannot be read | Still ranked: the week counts as spent, so the pick demotes the seat | Refused, unmeasured: spend unreadable | The same rule, for the aggregate week. |
| Its model's window has a utilization that cannot be read | `unknown`: ranked last | Refused, unmeasured | The window governs the lane, so "cannot tell" is not "not spent". |
| Its model's window is spent and names no reset | `unknown`: ranked last | Refused, unmeasured: undated | An absent reset is not a lapse. |
| Its week is spent and names no reset, and it has nothing to bill with | `exhausted`: a wall | Refused, unmeasured: undated | To the ranker, whether the wall applies and whether its reset can be dated are two questions. An absent reset is not a lapse, so the week still counts and the wall stands with its reset unknown. The gate does not call a window it cannot date a measured wall. Both refuse the seat, and they differ in what they call it. |
| Its week is spent and names no reset, and it can still bill | Still ranked: the week counts as spent, so the pick demotes the seat | Refused, unmeasured: undated | The same two rules. Lifting the demotion on missing data would be optimism, and the gate's test for an undated window does not look at the spend. |
| It is behind its week's wall and its model's wall at once | `exhausted`, naming the week | Refused, a wall, naming the model's window | The ranker reports the longer, seat-wide wall, the one that settles whether anything can run. The gate lists the week last, so that on a tie the lane's own window is the one reported. |
| It is quarantined, and a caller pins it | `excluded`: never ranked, and a pin only warns | Judged on its windows like any other seat, and admitted when they have room | A pin overrides the ranking. It does not override the gate, which is about the window and not the choice of seat. The picker's record states the rule, and its table has no row for it. |

Inside the ranker one shape reads two ways: a spent week that names no reset is a wall, and a spent
model window that names no reset is unmeasured. The record states each rule and does not reconcile
them.

## Where they must agree

Most of these were apart once, or wrong together, and were brought together by a measurement, a
review or a failure in use. One was never apart. To agree, here, is to give the seat the same name:
a wall, usable, unmeasured, room or clear. A difference in that name is a defect, and most of them
showed as a gated pick that chose a seat and then refused it. Agreeing on the name is not doing the
same with the seat: one that both call unmeasured is still ranked, last, and still refused by the
gate, as the table above says of a seat with no reading.

| The seat | Both say | Why |
| --- | --- | --- |
| Its week is spent and it has no spend limit configured | A wall | Measured 2026-09-27: such a seat refused every model. Until then the gate called it unmeasured and the ranker only demoted it. |
| Its model's window is spent and it has no spend limit configured | A wall | Measured 2026-12-02: one prompt on that model came back refused, with the seat's week at 68%. |
| Its model's window is spent and its spend headroom is gone | A wall | Found in use: the ranker was blind to the model and ranked such a seat first, and the session started on it was refused. |
| Its model's window is spent and it has spend headroom | Usable: it bills | A spent window is a wall only where the seat cannot bill past it. The two were never apart here. |
| It has no 5h limit, and its week is under the spent line | Measured, and usable | Such a plan has no 5h window to read. Its reading's age and its weekly windows decide. Before that, both were wrong together: unknown to the ranker, unmeasured to the gate. |
| It has no 5h limit, and no weekly window governs the session | Unmeasured | Ranking it first, or admitting it, would be deciding on no data. Found by a review, with both wrong together. |
| It has no 5h limit, and its week's reset is past | Room | The week rolled over after the reading. When the two disagreed, a gated pick chose this seat and then refused it. |
| It has no 5h limit, its week cannot be read, and the week's reset is still ahead | Unmeasured | Only a past reset is a lapse. This is the other side of the row above. |
| Its 5h figure is exactly zero and names no reset | Usable | clauth leaves the reset out precisely where a window has not started, and zero means the same in any window. Found in use: the gate's refusal became a hard block once a lane had a single seat. |
| Another model's window is spent | Usable: that window does not govern the session | Which window governs a model is one rule, shared by both, so that they cannot disagree about it. |
| Its week is spent and its reset is past, on a seat with a 5h limit | Clear | A lapsed week is unmeasured, not spent, to both. The gate asks the week for no fetch stamp, unlike a model's window. |
| Its model's window is spent, its reset is past, and the reading has a fetch stamp | Clear | A lapse allows whatever the spend. This is the agreeing half of the row about a lapse with no fetch stamp. |

## Differences with evidence on one side only

Three more places where the two differ. Each is today's behaviour, so it is kept. They are set apart
because the record explains one half, and nothing written down says the other half was a decision.

| The seat or the setting | The ranker | The gate | What the record has |
| --- | --- | --- | --- |
| Its reading's age cannot be read | Not held against it: `eligible` | Refused, unmeasured | The gate's half: a number of unknown age is not a fresh one. The ranker calls a reading stale only when it knows the age, and the record names that as a hazard to steer round, never as a choice. |
| `CLAUDE_PICK_CACHE_MAX_AGE` is set to a word | Reads the word as 0, so every reading with an age is stale: `unknown` | Refused, misconfigured, naming the variable and the value | The gate's half: a setting it cannot read is never a silent default. The ranker's note on the knobs it leaves unvalidated names two others and not this one. |
| `CLAUDE_PICK_WEEK_EXHAUSTED` is armed, at 100 | `exhausted` at that line, whatever the spend | Never reads it: admits the seat, which bills | The ranker's half: the knob is kept, out of reach at its default, for whoever wants the strict behaviour back. Nothing says the gate leaves it unread on purpose. |
