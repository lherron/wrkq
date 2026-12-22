# wrkp — project events

`wrkp` posts foreign facts into wrkq's shared ledger and reads them together
with wrkq mutations through the project timeline.

```bash
wrkp post [project] --type T -m SUMMARY|- --attr key=value [--attr key=value ...]
          [--task T-x] [--key K] [--occurred-at TS]
wrkp git commit
wrkp git push <remote> <url>   # pre-push ref lines on stdin
wrkp just [-- just-args...]    # via the `just` shim; see below
wrkp cursor [project]          # forward cursor at the timeline head
wrkp cursor <project> <project>...   # one <project>=<cursor> line each
wrkp log [project] [--after CURSOR] [--since 4h|TS] [--before TS] [--type a,b,session.*]
         [--all-types] [--task T-x] [--limit N] [--follow] [--json|--ndjson] [--porcelain]
wrkp log --follow <project> <project>... --ndjson [--type a,b] [--all-types]
         [--after <project>=CURSOR]... [--timeout D] [--stall-after D]
wrkp show <uuid>
wrkp types [project]
wrkp info
```

## The envelope is wrkq's; the vocabulary is the producer's

wrkq validates shape and bounds only. It never reads an attribute value, keeps
no registry of types, and carries no producer's vocabulary. A producer declares
its types and attribute keys in its own repo and owns their stability.

- `--type`: dotted lowercase. The FIRST segment names the SUBJECT of the fact,
  never the producer: a session manager writes `session.born`, a git hook
  writes `git.commit`, a daemon writes `server.started`. wrkq-owned namespaces
  (`task`, `container`, `campaign`, `workflow`, `promise`, `comment`, `room`,
  `envelope`, `member`, `handoff`, `attachment`, `actor`, `config`, `system`)
  are refused. The subject rule is a convention the server cannot check.
- `-m`: one line, at most 512 characters. What a reader sees on the timeline.
- `--attr key=value`: REQUIRED, repeatable. A flat map of string values: at
  least one key, at most 32, keys `^[a-z][a-z0-9_]*$`, values at most 1024
  characters. Stored and rendered in the order given, so lead with what a
  reader scans for. `source` and `node` are conventional keys, not rules.
- `--task` or `[project]`: exactly one. A task-attached fact threads under the
  task on the timeline; a project fact sits at the top level.
- `--key`: idempotency, scoped per project. A replay prints the same uuid with
  `(existing)` and never overwrites the stored row.
- `--occurred-at`: the producer's clock; server time when omitted.
- Principal and scope are recorded when the runtime supplies them and null
  otherwise. Nothing is minted for a caller that has none.

Identity is a uuid. Every event renders by one rule: type and principal, the
summary, then `key=value` pairs in the producer's order.

`wrkp log` hides `turn.*` facts by default, including under `--follow` and
JSON/NDJSON reads. Use `--type 'turn.*'` (or an exact turn type) or `--all-types`
to include them. The timeline API accepts `allTypes: true` for the same include.
`wrkp types` still lists every stored fact type.

`wrkp log --follow` starts at now unless `--since` is supplied. It polls the
bounded timeline reader and owns its cursor locally; posting never wakes an
agent or drives a turn. `--before` is an exclusive RFC3339 upper bound on the
server timestamp; `--since` is inclusive, so adjacent `[since,before)` spans
partition history without overlap or gaps. For example, read
`--since 2026-09-01T00:00:00Z --before 2026-09-02T00:00:00Z`, then use that
first `--before` value as the next `--since`. A duration `--since` is resolved
once when the read starts. With `--before`, `--follow` stops after its upper
bound passes and the final page is read.

The merged timeline also includes ad-hoc room messages when an endpoint was in
this project at send time. Those entries are `message` records with
`membership: participant` and no task path. The affiliation is an immutable
project UUID stamp, so renaming a project or reusing an old slug cannot move
history; messages written before stamps existed remain excluded.

`wrkp git commit` and `wrkp git push` are best-effort Git-hook producers. They
resolve the current checkout through the registered project roots; a linked
worktree (`git worktree add`) that is not itself registered resolves to the
registered main checkout that owns it, via its Git common directory, while
commit, branch, and push-ref details still come from the worktree. They attribute
facts to the current principal when there is one, and always exit zero so
observability can never block a commit or push. Diagnostics are one-line
`wrkp git:` messages on stderr.

## Reading forward from a cursor

A plain `wrkp log` reads newest-first (`--limit N` keeps the N most recent;
the human timeline prints that window oldest-first, as `--follow` would, while
`--json`/`--ndjson` keep newest-first), and the `next_cursor` that
`--porcelain` writes to stderr pages further back into history. To read what
changed SINCE a point, start from a forward cursor:

```bash
C=$(wrkp cursor foundry)                         # capture first
...list current state...                          # e.g. wrkq find, git log
wrkp log foundry --after "$C" --ndjson --porcelain  # everything after C, then stop
```

A forward `--after` read delivers entries oldest-first up to now, stops, and
with `--porcelain` always writes the next forward cursor. Capturing the cursor
before listing gives a consistent cut: a change made during the listing is
delivered again rather than lost. `--limit N` bounds one read; continue from
the printed cursor.

## Following several projects in one process

```bash
wrkp cursor foundry wrkq                        # foundry=<cursor> / wrkq=<cursor>
wrkp log --follow foundry wrkq --ndjson \
  --after foundry=<cursor> --after wrkq=<cursor> --stall-after 30m
```

More than one project is accepted only with `--follow` and `--ndjson`; with
several projects `--task`, `--before`, `--limit` and `--since` are usage errors
(exit 2). Every project is resolved before the first entry is written: one the
server refuses fails the command (exit 1) with the server's typed error and
the project named.

Each entry line is the line a single-project follow prints plus one key,
`"project"`, holding that project's container path. `--after` is repeated as
`<project>=<cursor>`, `<project>` being the argument as given; a bare cursor is
a usage error, and a project with no `--after` starts at its head. `wrkp
cursor` with several projects prints exactly those values, in argument order.
When `--timeout` or `--stall-after` ends the follow, the `wrkp.log.terminal`
record carries `"cursors": {"<project>": "<cursor>", ...}` in place of
`"cursor"`, so a restart resumes every project where it stopped.

The process holds ONE `wrkq.commit.wait` for all its projects: a wake (or the
forced-read interval) reads every project and drains each until its cursor
stops moving, then parks again. It is a client loop over the per-project
timeline; the server's timeline and cursors stay per project. Single-project
`wrkp log` and `wrkp cursor` output is unchanged.

## Task entries

`task.created` is visible by default for every task. It carries the initial
state in `taskState`, and `requester` (`principalRef`, `scopeRef`) when the
task was created with requester fields.

`task.edited` (a task update that sets no state: title, priority, labels,
description, ...) and `task.moved` are quiet: they are delivered only to a read
whose `--type` filter names them, exactly or by glob (`task.*`), and an
unfiltered read never shows them. They carry only the task identity, and a
mirror re-reads the task.

`task.claimed` and `task.claim_released` are always visible; their `claim`
detail carries the holder `principalRef`, `scopeRef`, `node` and `generation`
(a release's entry principal is whoever released it). `wrkp log --task
T-12345` covers the owner and all its named subtasks. A move appears on the
timeline of the container it left as well as the one it entered. Events
written before the affiliation stamp existed are not placed on any timeline.

## `just` runs: `run.settled`

`just` keeps no history, so its runs reach the timeline as facts. wrkq's
`just install` puts a `just` shim ahead of the real binary on PATH; the shim
hands each invocation to `wrkp just`. A justfile opts in with one line:

```just
# wrkp: run.settled
```

A repo that should not carry the marker, such as a public one, opts in through
the checkout's own git config instead. Linked worktrees share the setting; a
fresh clone needs it set again:

```sh
git config --local wrkp.runSettled true
```

Then each top-level recipe run posts `run.settled` to the project whose
registered root holds the justfile (a linked worktree resolves to its owning
main checkout, as for the Git hooks), threaded under the caller's task when the
seat's scope names a task in that project. Attributes, in order: `source`
(`wrkp-just`), `node`, `recipe`, `repo`, `status` (just's exit code, 128+N for
a signal), `duration_ms`, `signal` (when signalled), `argv`, `justfile`,
`started_at`, then `load1` (1-minute load average, 2 dp) and `ncpu` (logical
CPUs), both sampled once just before just starts and omitted together when the
load cannot be read. Listings and other non-run modes (`--list`, `--summary`,
`--dry-run`, ...), recipes that just runs from inside an observed run, and
justfiles with neither opt-in are passed straight to the real `just` with exec.
The exit status is always just's; a failed post is one `wrkp just:` line on
stderr.
