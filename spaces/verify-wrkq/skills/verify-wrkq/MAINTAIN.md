# Maintain: the upkeep pass

This is the recurring pass that keeps this skill true as wrkq changes. Once fitkit's `verify-upkeep` is stood up
for project wrkq, the wrkq foundry resident files each pass as a task on its upkeep schedule tick and dispatches
an agent to it. Anyone can also run a pass by hand the same way. The pass follows foundry's verify-foundry
MAINTAIN.md.

**Edit scope:** this skill directory, including `wv`. No product code. A product defect becomes a wrkq task.

**The last pass** is the `head` of the newest `verify.upkeep` fact
(`prae project timeline wrkq --type verify.upkeep --order desc --limit 1 --json`, then
`.result.entries[0].projectEvent.attributes.head`). When there is none, it is the skill's first commit
(`git log --reverse --format=%H -- spaces/verify-wrkq | head -1`). Below, "since the last pass" always means
`<that sha>..HEAD`.

**Evidence** goes under the pass task's `artifact_dir` (`~/praesidium/var/wrkq-artifacts/<task>/`), in the layout
[SKILL.md](SKILL.md) "Evidence" describes: `index/` (step 1), `sources/NN.md` (step 2), `plan.md` (step 3), one
`NN-<feature>/drive.txt` per feature (step 4), `evidence/<scratch name>/` from each `wv evidence`, `live/` for the
canonical reads, and `ship.txt` (step 6).

**A pass never installs.** It never runs `just install`, never migrates, and never restarts `wrkqd`, ACP or
HRC. It drives what is installed. If it has to drive uninstalled code, it builds `bin/` and runs
`WV_BIN=$PWD/bin wv up`.

## 1. Index hygiene

Check `features/README.md` against `features/*.md`: every file is linked, every link resolves, and each row's
summary still names what its file covers. Then compare the binaries' verbs with the map:
`for b in wrkq wrkc wrkf wrkp wrkqadm; do $b --help; done`. Every user-facing verb should be named in some feature
file. Map any verb that isn't, in step 6, unless it is truly internal (say which in `index/unmapped.txt`). Save
the comparison in `index/`.

## 2. Source reads, one per feature

For each feature file, read the code it names, plus `git log <last pass>..HEAD -- <those paths>`, and answer two
questions. What does the code do now? Which Sub-features, Gotchas or Proven-when lines have probably drifted?
Also flag any behavior the file doesn't mention at all. Cite file:line. When the session can, fan these reads out
as read-only subagents. Otherwise read them one after another. Write one note per feature to
`<artifact_dir>/sources/NN.md`.

## 3. Reconcile

Merge the source notes into a plan that drives every feature on as few scratches as practical. One
`wv up --name <task>` usually serves all ten, run in file order. Name each scratch after the pass task, so its ids
and facts start empty. For each feature, list its drive and the suspected drift and new behavior the drive must
confirm or clear. Write the plan to `<artifact_dir>/plan.md`.

## 4. Live pass in scratch, over every feature

Drive every feature on every pass (ten today), even when no wrkq commit landed since the last pass. Drift also
comes from what wrkq runs on and with: the HRC session env, the `just` shim, the published `@wrkq/client`, and
the Go and Bun toolchains. The source reads in step 2 don't see those.

The cheapest full drive is to replay the last pass. Its `drive.txt` files rerun as written, so run every command
in their global timestamp order on the fresh scratch, renamed to this pass's scratch, then diff each output
against the last pass's. Matching ids make the outputs comparable, and every difference gets triaged. The
T-11873 pass did this with `parse.py`, `gen.py` and `compare.py` in its `artifact_dir/replay/`; T-12309 reused them
and added `triage.md`, one row per difference. Three traps (2026-11-02, T-12309):

- `drive.txt` times before 2026-11-16 are whole seconds, and the replay breaks a same-second tie by feature-file
  order. Drives from two features that shared a second can swap, so a snapshot or a count taken then can differ
  (T-12309: `s1` held 3 tasks, not 5). Check the timestamps before you call such a diff a change. A fast replay
  makes this worse: T-12762's ran ~5 drives/s, and T-13642 traced 12 diffs to ties (a bare `tasks:["9"]` even
  resolved to a different task). Since T-13642 `wv rec` stamps milliseconds (`## 2026-11-16T09:28:34.922Z`), so a
  replay of a T-13642-or-later pass orders exactly; `parse.py` must accept the optional fraction (T-13642's does).
- Export everything the replay needs **before** you read it. `export A=... SINKPORT=$(cat $A/...)` reads `$A`
  before it is set, so feature 9's sink port came out empty and the replay had to be rerun on a fresh scratch.
- A replay runs in your harness shell, and its `just` must be the wrkp shim (feature 7 Gotchas). Check
  `command -v just` first.

Two more (2026-11-09, T-12762):

- Create every `NN-<feature>/` directory before the replay. `replay.sh` appends each `NOTE replay` line with a plain
  `>>` before `wv rec` (which makes the directory), so a missing directory drops the first NOTE, half-writes the
  drive.txt and leaves the scratch dirty: split the partial run out, `wv down`/`wv up`, and rerun.
- In a prae seat a replayed bare `wrkq ...` is `command not found` (SKILL.md "Binaries"). Have `gen.py` rewrite
  owner CLIs in command position to `~/.local/bin/<cli>` (and to `$HOME/.local/bin/<cli>` inside double quotes),
  drop `PATH="$HOME/.local/bin:$PATH"` prepends, and have `compare.py` strip those prefixes before diffing.
  T-12762's `replay/gen.py` and `compare.py` do this.

One more (2026-11-16, T-13642):

- Copy the prior pass's helpers into your artifact_dir before the replay. Its drives source `$A/replay/lv.sh` and
  copy `$A/fixtures/*` (`client-views.ts`, `bad-state.json`, `bad-token.json`), and `$A` is now *your* dir, so the
  first T-13642 run lost 8 entries to exit 127 (`replay/aborted-run1/`). `grep -o '\$A/[^ "]*' replay.sh | sort -u`
  lists them.

Two more (2026-11-23, T-14442):

- Order a replay of a replay by the prior pass's own `replay.sh`, not by timestamps. A pass's replayed entries keep
  the stamps of the drives *it* ran (whole seconds before 2026-11-16), so their ties are still ambiguous; its
  `replay.sh` lists the exact order it ran them, keyed by each `NOTE replay <task> <feature> #<k>` line. T-14442's
  `replay/gen.py` sorts those by `replay.sh` position, then the drift entries by their ms stamps: 0 tie diffs (T-13642
  had 12).
- Write a drift drive's command with `read -r -d '' CMD <<'X' || true` and `r <feature> "$CMD"`, never
  `r <feature> "$(cat <<'X' ... X)"`. macOS `/bin/bash` is 3.2, and it mangles a heredoc inside `"$(...)"`: T-14442's
  first drain drive lost the braces of its JSON-RPC frames and parked nothing (kept in 01's drive.txt with a re-record
  NOTE).

Two more (2026-11-30, T-14888):

- Before T-14888, `wv rec` wrote a multi-line command as one `$ ` line followed by its other lines with no marker, so
  `parse.py` took the first line as the command and the rest as output, and the replay ran only first lines. T-14442's
  drain drive replayed as a bare `wv up t-14442-drain` and left that scratch running. `wv rec` now writes continuation
  lines as `> <line>`, and T-14888's `replay/parse.py` joins them. A drive.txt from T-14442 or earlier still has
  unmarked multi-line entries: re-run them from that pass's own `replay/drift*.sh` (T-14888's `replay/prior-drift/run.sh`
  tags each with the prior index), and have `compare.py` drop the old continuation lines from the prior output.
- Make `evidence/` before any drive that copies into it. A replayed drain drive `cp`s its daemon log there before
  `wv down` deletes it; T-14888's copy failed because the directory did not exist yet.

Three more (2026-12-07, T-15949):

- Every T-14888 entry has a millisecond stamp and that pass ran serially, so `replay/gen.py` now just sorts by timestamp.
  It skips one entry, a truncated drain drive that would leave a scratch running.
- Export `WV_HOME=~/praesidium/var/state/wrkq-wv` before the replay. The `wv down` still-running drive builds
  `$WV_HOME/fake`, and without it aims at `/fake` (`replay/rerun64.sh` re-ran it).
- The self-update drives name staged client revisions, and only the newest 5 stay staged. Map them in `gen.py`'s `SUB`
  to the installed revision and an older one with the same `protocol_schema_hash`.

Two more (2026-12-14, T-16549):

- Renaming the scratch in `replay.sh` isn't enough: the copied helpers and `fixtures/*` name it too. T-16549's first
  `client-workstream.ts` run wrote to the old project and got `WRKQ_NOT_FOUND`. Check with
  `grep -rn <old task number> fixtures replay/*.sh` before the replay.
- The hash-refusal and auto-update drives need a client with **another** protocol hash, and staging may no longer hold one.
  `replay/build-old.sh` rebuilds 44ccf3b from `git archive` into `$SCRATCH`, and `gen.py` points the drive there.

One more (2026-12-21, T-17074):

- When a different agent runs a replay (for example `neon` replaying `clod`'s pass), replayed `wrkq handoff create --scope <prior-agent>@...`
  drives hit `self_scope_violation` under the running seat's `ASP_AGENT_ID`, omitting those `H-` rows and shifting later
  `event_log` and `H-` ids. Rewrite self-scoped handoff drives to the running agent (or drive the self-scoped handoff
  lifecycle separately as the runtime agent) before concluding handoffs regressed.

Run Doctor first, and again after any surprise. Drive each feature's "Driving it" section on the scratch, **plus
every drift or new behavior that step 2 flagged**, with `wv rec` into `NN-<feature>/drive.txt`. Do the canonical
read-only reads (SKILL.md "Launch") into `live/`. Check each result against "Proven when". Run
`wv evidence <name> <artifact_dir>/evidence/<name>` before `wv down`, so the evidence survives cleanup. Count the
features you drove to their Proven when (`driven`). Name any feature you couldn't drive, with the prerequisite
that stopped you.

## 5. Triage every failure

| Class | Meaning | Action |
| --- | --- | --- |
| Doc drift | The build is right and the file is stale | Fix the feature file (a Gotcha with the date and evidence) |
| Harness gap | `wv` or this skill can't reach or observe it | Fix `wv` or SKILL.md, and re-drive |
| Product gap | The build is wrong | File it under `wrkq/inbox` with the failing drive, using `prae task create … --kind bug`: Foundry's scheduled bug-fix job finds faults by kind. Never paper over it in the map |

## 6. Ship

Make at most one commit, holding the proven map and harness fixes, and re-drive each fix before you commit it.
Commit with explicit paths and a private index, and push to origin/main only when `origin/main..HEAD` is all
yours (shared-checkout rules). Keep the commit, push and verification output in `ship.txt`. Comment the outcome
and coverage on the pass task:

- `clean`: nothing changed;
- `changed`: the commit SHA and what moved;
- `blocked`: what stopped the pass, and the task that tracks it.

Add `driven/features`, the evidence path, any product tasks you filed, and a **source-only, undriven** list:
each finding from step 2 that went into the map without a drive behind it, with why it wasn't driven.

## 7. Post the fact

End every pass by posting `verify.upkeep`, including a blocked or shortened pass.
The `consumes` block in Foundry's `resources/fitkit/verify-upkeep@3.json`
defines the attributes. Set `PASS_TASK` to the pass's T-id, `OUTCOME` to
`clean`, `changed` or `blocked`, `FEATURES` to the number of feature files
other than README.md, and `DRIVEN` to the number driven to their Proven when.
Post the fact after the task comment so its occurrence time records the end of the pass.

```bash
PASS_HEAD=$(git rev-parse HEAD)
FACT_UUID=$(prae project fact post wrkq --type verify.upkeep \
  --summary "verify-wrkq upkeep $PASS_TASK: $OUTCOME" --task "$PASS_TASK" \
  --action-id "verify-upkeep:$PASS_TASK" \
  --attr "outcome=$OUTCOME" --attr "features=$FEATURES" --attr "driven=$DRIVEN" \
  --attr "head=$PASS_HEAD" --attr "task=$PASS_TASK" --json | jq -er '.result.uuid')
prae project fact get "$FACT_UUID" --json
```

This posts to the canonical owner. Use the same action ID and inputs to replay
the post for this pass. Confirm the readback before completing the task. Leave
the task open if the pass is blocked and record the blocker.
