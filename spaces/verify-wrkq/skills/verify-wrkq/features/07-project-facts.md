# 7. Project facts (wrkp)

wrkp posts **foreign facts**, attributed and typed, onto a project's timeline. It reads that timeline merged with
wrkq's own task and message entries. Two built-in producers feed it: the git hooks (`git.commit`, `git.push`)
and the `just` shim (`run.settled`). Fitkit consumes these facts, including `verify.upkeep` from this skill's
MAINTAIN.md. Code: `cmd/wrkp/`, `internal/rpccli/wrkp*.go` (`wrkp.go`, `wrkp_log.go`, `wrkp_git.go`,
`wrkp_just.go`), `tools/just/just` (the shim), `tools/hooks/`, and `internal/rpccli/set.go` (`--root`). Guide:
`internal/rpccli/embedded/WRKP-USAGE.md` (`wrkp info`).

## Sub-features

- **Post.** `wrkp post <project> --type a.b --key K -m SUMMARY --attr k=v ... [--task T] [--occurred-at TS]`.
  The same `--key` again returns the same uuid, so a repeated post is a single fact.
- **Read.** `wrkp log <project> [--after CURSOR] [--since] [--type a,b,x.*] [--task T] [--json|--ndjson]`. Each
  entry is `{type: "project.event"|task.*|comment|message, principalRef, projectEvent: {type, summary, attributes}}`.
  `task.created` is visible by default for every task (781d176, T-10783). `task.edited` and `task.moved` stay
  quiet: they show only when `--type` names them (`task.*` or exactly). Driven 2026-10-20, T-11374: an unfiltered
  read after a create, an edit and a move returned only `task.created`. Editing a comment via `wrkq.comment.update`
  (8475809) surfaces as a `type: "comment"` entry on both default and `--type comment` reads, including across
  `--after` cursor resumes (driven 2026-12-21, T-17074).
- **Forward cursor.** `wrkp cursor <project>` captures a point, and `wrkp log --after C` reads oldest-first from
  it up to now. A cursor binds its request: resuming with a different `--type` is refused `WRKQ_VALIDATION
  "timeline cursor does not match the request"`.
- **Follow.** `wrkp log --follow --timeout T [--type ...] --ndjson` parks on `wrkq.commit.wait` (feature 1): a post
  through wrkqd shows within about 1 s (0d11ab7), and the stream ends with `{"type":"wrkp.log.terminal",
  "result":"timeout", cursor}` and exit 0. A remote (`rpc://`) follower trusts an unchanged commit token and forces a
  read only every 5 min (0c9a663), so a fact written straight to the store file (`wrkp --db <file> post`) stayed
  invisible to a 40 s follow; `--after <its terminal cursor>` with the same `--type` then returns it. `--all-types`
  is accepted. `--since 1s` with nothing new prints `wrkp: no entries in <p> since 1s; newest is ...` on stderr.
  Driven 2026-11-09, T-12762.
- **Multi-project follow.** `wrkp log --follow a b --ndjson [--after a=C]...` follows several projects on ONE
  `wrkq.commit.wait`; each entry gains `"project"` (container path), the terminal record carries `"cursors":{a,b}`
  instead of `cursor`, and `wrkp cursor a b` prints `a=C`/`b=C` lines usable as `--after` (`--json`: an array of
  `{project, cursor}`). Only with `--follow --ndjson`: without `--follow`, or without `--ndjson`, it is `WRKQ_USAGE`
  "more than one project is accepted only with --follow and --ndjson"; `--task/--before/--limit/--since`, a bare
  `--after` and a project named twice ("project <p> is named twice") are exit 2. The check compares the argument
  text, so the same project named by slug and by short (`wvd wv-x-d`, or `/slug`) is admitted and every fact arrives
  twice (product task T-14889, 2026-11-30, T-14888). An unknown project fails before the
  first entry, exit 1, with the server's typed error prefixed by the name (`no-such-proj: container not found: ...`).
  The daemon's request log shows one caller making sequential `wrkq.commit.wait` calls (3 in an 8 s follow with two
  posts); the per-project `timelineView` reads are sampled, so count them from `suppressed`. Driven 2026-11-16,
  T-13642 (T-12864).
- **Types.** `wrkp types <project>` lists every stored fact type with its count.
- **Show.** `wrkp show <uuid> --json` returns the full row, including `idempotencyKey`, `occurredAt`,
  `principalRef` and `scopeRef`.
- **Post refusals** (all `WRKQ_VALIDATION`, exit 1): a reserved first segment (`--type task.x`,
  `reserved_namespace`), a type that isn't dotted lowercase (`Foo`, `invalid_format`), and no `--attr` at all
  (`attributes are required`).
- **Git producers.** `wrkp git commit` (post-commit) and `wrkp git push` (pre-push, reads ref lines on stdin)
  resolve the checkout through the **registered project roots**. They always exit 0, and anything they can't do
  is reported as one `wrkp git: ...` line on stderr. `wrkp git commit --project <slug>` skips the root lookup
  and posts from an unregistered checkout, but still needs a git checkout as its cwd. `wrkp git push <remote>
  <url>` reads pre-push ref lines on stdin and posts one `git.push` per ref (`local_ref`, `local_sha`,
  `remote_ref`, `remote_sha`, `commits`, `forced`, `tasks`); with no ref lines it posts nothing (driven 2026-10-20,
  T-11374). A **new branch** counts only the commits the remote lacks (`<local> --not --remotes=<remote>`, 8c050b5): a
  2-commit branch off a pushed main is `commits: 2`, a new name for a pushed commit is `0` with no `tasks`, but a push
  by URL (`$1` is the URL) excludes nothing (5). `tasks` keeps whole `T-` ids within 1024 bytes, at most 128: a 130-commit
  branch posts `commits: 130` with 128 ids in 1023 B (before, it was refused `value_too_long` and posted nothing).
  Driven 2026-11-30, T-14888 with a throwaway repo, a bare remote and the tracked `tools/hooks/pre-push`. `--project`
  and every wrkp project argument also take a P- id or a project short (cb84f74; `post`/`log`/`cursor wvd`, `git commit
  --project wvd`, same day).
- **just producer.** The shim at `~/.local/bin/just` (installed by `just install`) hands every invocation to
  `wrkp just` (always `$HOME/.local/bin/wrkp`, d2f7508, so a `WV_BIN` build is never exercised through it). On max3
  it leads PATH through `~/.local/shims/just`, a symlink to it, with `WRKP_JUST_BIN=/opt/homebrew/bin/just` naming the
  real just (`~/.zprofile`, 2026-11-05). A justfile that contains the line `# wrkp: run.settled`, or whose
  checkout has `git config --local wrkp.runSettled true` (linked worktrees share it), gets one
  `run.settled` fact per top-level recipe run (`recipe`, `status`, `duration_ms`, `source: wrkp-just`, ...,
  then `load1` and `ncpu`, the machine load sampled once before just starts, omitted together when unreadable;
  f05b312, T-10466).
  Listings and other non-run modes go straight to the real `just`, and so does a recipe the justfile lacks
  (`just nope`, `just x=1 nope`: just's own error, exit 1, no fact; 09c5444). A `just` run inside a recipe posts
  nothing (only the outer recipe posts). With no real just besides itself on PATH and no `WRKP_JUST_BIN`, the shim
  exits 127 `no real just binary on PATH besides this shim`. The exit status is always just's. The attributes are
  `argv, duration_ms, justfile, load1, ncpu, node, recipe, repo, source, started_at, status`. Driven 2026-11-09,
  T-12762.
- **Project roots.** `wrkq set <project> --root <dir>` stores a top-level project's checkout root (as `~/...`
  under `$HOME`). `wrkq projects --json` shows it as `root` and returns `null` when unset.
  `wrkq container cat <project> --json` and `prae project get <project> --json` read the stored root with
  the same owner row's `etag`. Detail omits `root` when unset or when reading an ordinary container.

## How to get to it

Run `eval "$(wv env <name>)"`. The scratch project `wv-<name>` has no root until you set one, so make a
throwaway git repo under `$WV_STATE` for the producers.

## Driving it

```bash
C=$(~/.local/bin/wrkp cursor wv-<name>)
~/.local/bin/wrkp post wv-<name> --type wv.probe --key wv-probe:1 -m "WV fact WV-P-1" --attr outcome=ok --attr n=1 --json | jq -r .uuid
~/.local/bin/wrkp post wv-<name> --type wv.probe --key wv-probe:1 -m "repeat" --attr outcome=ok --json | jq -r .uuid     # same uuid
~/.local/bin/wrkp log wv-<name> --after "$C" --ndjson | jq -c '.projectEvent | {type, summary, attributes}'
~/.local/bin/wrkp types wv-<name>                                                                          # wv.probe count 1
mkdir -p "$WV_STATE/repo" && cd "$WV_STATE/repo" && git init -q -b main \
  && printf '# wrkp: run.settled\nhello:\n\techo wv-just-ok\nfail:\n\texit 3\n' > justfile \
  && git add justfile && git -c user.name=wv -c user.email=wv@local commit -qm "wv seed"
~/.local/bin/wrkp git commit                                   # "wrkp git: ... is not a registered project root; skipping", exit 0
~/.local/bin/wrkq set wv-<name> --root "$WV_STATE/repo"
~/.local/bin/wrkp git commit && ~/.local/bin/wrkp log wv-<name> --type git.commit --json | jq -c '[.[].projectEvent | {summary, attributes}]'
~/.local/bin/just hello; ~/.local/bin/just fail; ~/.local/bin/just --list >/dev/null   # the shim by path (Gotchas)
~/.local/bin/wrkp log wv-<name> --type run.settled --json | jq -c '[.[].projectEvent | {summary, recipe: .attributes.recipe, status: .attributes.status, load1: .attributes.load1, ncpu: .attributes.ncpu}]'
C1=$(~/.local/bin/wrkp cursor wv-<name>); ~/.local/bin/wrkq touch inbox/wv-visible -t "WV visible"; ~/.local/bin/wrkq set inbox/wv-visible --priority 1; ~/.local/bin/wrkq mv inbox/wv-visible area2/
~/.local/bin/wrkp log wv-<name> --after "$C1" --ndjson | jq -c .type                      # "task.created" only
~/.local/bin/wrkp log wv-<name> --after "$C1" --type 'task.*' --ndjson | jq -c .type      # task.created, task.edited, task.moved
printf 'refs/heads/main %s refs/heads/main %s\n' "$(git rev-parse HEAD)" 0000000000000000000000000000000000000000 \
  | ~/.local/bin/wrkp git push origin file:///dev/null                                     # one git.push
~/.local/bin/wrkq mkdir /wv-<name>-b --kind project                                      # a second project
CA=$(~/.local/bin/wrkp cursor wv-<name>); CB=$(~/.local/bin/wrkp cursor wv-<name>-b)
( ~/.local/bin/wrkp log --follow wv-<name> wv-<name>-b --ndjson --after wv-<name>=$CA --after wv-<name>-b=$CB --timeout 8s > "$WV_STATE/multi.ndjson" ) & sleep 2
~/.local/bin/wrkp post wv-<name> --type wv.multi --key m:1 -m a --attr n=1; ~/.local/bin/wrkp post wv-<name>-b --type wv.multi --key m:2 -m b --attr n=2; wait
jq -c '{type, project, s: .projectEvent.summary, cursors: ((.cursors // {}) | keys)}' "$WV_STATE/multi.ndjson"   # two entries, then terminal with both cursors
```

Live, read only: `wrkp types wrkq` and `wrkp log wrkq --type verify.upkeep --limit 1 --json`.

## Gotchas

- In a registered scratch checkout, run the same recipe with and without `git config --local wrkp.runSettled true`.
  Without the marker, false and true yield zero and one fact respectively. The marker still posts with false
  (`internal/rpccli/wrkp_just.go#wrkpJustOptedIn`). Filtered `wrkp log --after` reads retain the nested
  `taskPath` for creation, comment, message and linked project events.
  Driven 2026-12-28, T-17843.

- **Producers need a registered root.** Without `--root`, `wrkp git` and `wrkp just` resolve no project
  (`wrkp git --project <slug>` skips the root lookup, driven 2026-10-20). They
  skip with a one-line stderr notice and exit 0, so nothing fails visibly. A linked worktree resolves to the
  registered main checkout that owns it.
- **The shim only works when it leads PATH.** On 2026-11-02 (T-12309) max3 login shells put Homebrew first, so a
  plain `just` posted no `run.settled` (T-12310). Since the 2026-11-05 `~/.zprofile` change `command -v just` is
  `~/.local/shims/just` in the Claude Code bash shell and `zsh -lc`, and `zsh -c` in a prae seat finds the farm's
  `~/.local/bin/just` (also the shim); the replayed plain `just hello; just fail` posted both facts (2026-11-09,
  T-12762). Nothing reports it if the order regresses (T-12310 stays open for that check), so check `command -v
  just` before the drive. The drive above calls `~/.local/bin/just` by path rather than prepending `~/.local/bin`
  to PATH, which on a prae seat would re-expose the owner CLIs its PATH filter hides (T-12652).
- The shim posts with the caller's environment, so a `just` run inside a shell with `wv env` evaluated posts to
  the **scratch** daemon. A `just` run in the real wrkq checkout from that shell would post its `run.settled`
  to the scratch, not to canonical.
- `git.commit` facts carry `source: lefthook` even when you run `wrkp git commit` by hand.
- The log projection has no `idempotencyKey` field, so `.projectEvent.idempotencyKey` reads null even for a keyed
  post. `wrkp show <uuid>` carries it. The direct proof of idempotency is the replayed `post --json` returning
  `{"uuid": <same>, "created": false}`. A replay with a different summary or attributes still returns the
  original row unchanged, with no conflict (2026-10-05, T-10349 `07-project-facts/drive.txt`).
- Scratch facts carry your seat's canonical `scopeRef` (SKILL.md "Launch").
- `wrkp log` hides `turn.*` facts and the quiet task entries (`task.edited`, `task.moved`) unless `--type` names
  them. `--timeout` and
  `--stall-after` without `--follow` are a usage error (exit 2).
- `just -n <recipe>` and `just --summary` are non-run modes, like `--list`. They post nothing.

## Proven when

The keyed post repeats to the same uuid and `types` counts it once. The forward read after the cursor returns
exactly the new fact, with its attributes and your principal. `wrkp git commit` skips before `--root` and
posts a `git.commit` (sha, branch, author, `files_changed`, plus node, insertions, deletions, parents) after it. `just hello`/`just fail` post
`run.settled` with status 0 and 3, each carrying `load1` and `ncpu`, the listing and `just -n` post nothing, and
just's exit code passes through (3). An unfiltered `wrkp log` shows a new task's `task.created` but not its
`task.edited` or `task.moved`. A plain `just` posts (the shim leads PATH), an unknown recipe posts nothing, a
followed post arrives within about 1 s and the follow ends with a `wrkp.log.terminal` row. A two-project follow
delivers each project's post tagged with its `project` path and ends with `cursors` for both. A new-branch push counts
only what the remote lacks, and the `tasks` attribute stops at 128 ids.

Driven 2026-12-21 on wv `t-17074` (T-17074 upkeep) with installed c895f14:
`var/wrkq-artifacts/T-17074/07-project-facts/drive.txt`, the T-16549 replay plus the 8475809 `comment.updated`
`wrkp log --after` drive (filtered `--type comment` and unfiltered). T-14889 (follow named by slug and short delivers
twice) still reproduces at c895f14. Live reads: `live/reads.txt` (`wrkp types wrkq`).

T-15471 drove the project-root detail round-trip on a disposable daemon, including stale fence refusal,
literal tilde and absolute roots, clearing, and ordinary-container detail. See
`var/wrkq-artifacts/T-15471/07-project-facts/drive.txt`.

Verified 2026-12-28 on installed `73e108d`. See `var/wrkq-artifacts/T-17843/`
under `07-project-facts/drive.txt` and `redrive/07-project-facts/drive.txt`.
