# 8. Workflows (wrkf)

wrkf attaches versioned workflow templates to wrkq tasks and moves them through declared states. A transition
moves only when its role is allowed, its required evidence exists, and its checks (hooks from the daemon's hook
catalog) return a verdict that selects an outcome. Ledger, obligations, effects, suspensions, runs and a
supervisor role sit on top. Code: `cmd/wrkf/`, `internal/wrkfcli/`, `internal/workflow/` (`transition.go`,
`service.go`, `suspension_resolve.go`, `instance_cancel.go`), `internal/wrkfapi/`, and `internal/workrpc/`
(`wrkf.*` methods). Contract: `docs/wrkf-rpc.md`. Sample template: `pbc/`.

## Sub-features

- **Templates.** `wrkf workflow validate|install <file>`, `diff <old file> <new file>`, `list`, and
  `show|discontinue|reinstate <id@version>`. The template schema is `wrkf.workflow-template.v0`. Re-installing the
  same file returns `installed: false`. Source read, not driven: the daemon's hook catalog is pinned into the
  template at install, and a later catalog change makes check runs fail `hook catalog hash mismatch`.
- **Attach.** `wrkf task attach <task> --workflow id@version` creates an instance at the template's `initial`
  state, revision 0. Re-attaching without `--supersede` onto a task that already has a live instance refuses
  `WRKF_VALIDATION` (`field: "task"`) naming the live `wfi_...` instance (8b5446b; driven 2026-12-21, T-17074).
  `--supersede` replaces a live instance, and it needs `--predecessor-instance <wfi_...>` and
  `--predecessor-revision N`. Alone it is refused `WRKF_VALIDATION: predecessor instance id is required for supersede`.
- **Next.** `wrkf next <task> --role R --json` lists the role's actions (for example `collect_implementation` for the fixture, with
  `why` and `unblocks`) and `blockedTransitions` with what each one is waiting on.
- **Evidence.** `wrkf evidence add <task> --kind K --ref REF --facts '{...}' --summary ...` creates `ev_<n>`.
  Facts of a declared kind are validated (`facts.verdict must be one of "ready", "needs_patch"`). An undeclared
  kind is accepted as free evidence (driven: `--kind nope` made `ev_000001`). Source read: only
  `wrkf evidence schema` refuses it.
- **Transition.** `wrkf transition <task> <id> [--run-checks] [--dry-run] [--expect-revision N]`. Missing
  evidence, or any check whose latest verdict isn't `pass`, blocks with `WRKF_TRANSITION_BLOCKED`. A wrong role
  is `WRKF_ROLE_DENIED`, a revision mismatch is `WRKF_STALE_REVISION`, and `--dry-run` leaves the revision alone.
  Since b6b6186 (T-16122) a block carries `data.instanceId`, `data.transition` and `data.blocksOn[]` (`kind`
  `evidence`, `check`, `state`, or since 8b5446b `active_run` when a `requiresNoActiveRun` transition meets an open
  action run, with `ref` and `message`), and a stale fence carries `data.instanceId`, `actualRevision`
  and the exact `expectedRevision` (9007199254740993 comes back unrounded), over `rpc://` and on a local store alike. The
  fence is checked before the state, so `--expect-revision 9` on a closed instance is `WRKF_STALE_REVISION`.
  `task attach --supersede --predecessor-revision` and `instance cancel --expect-revision` refuse with the same data. A
  refusal writes no event. `WRKF_ROLE_DENIED` still carries only `retryable`. Driven 2026-12-14, T-16549.
  With `--run-checks`, the hook runs, its exit maps to a verdict through the check's `exitMap`, and a `pass`
  verdict selects the outcome (`checkVerdict`). Check runs persist as `chk_<n>` (`wrkf check list <task>`).
- **Inspect.** `wrkf task inspect|instances|timeline|refresh <task>`. The timeline holds `workflow.attached`
  and `workflow.transitioned` events.
- **Cross-task page.** The RPC-only `wrkq.workflow.instancesView {statuses?, tasks?, limit?, cursor?}` (5fbf10c, no
  CLI verb) pages instances across tasks in `(created_at, id)` order, `open`/`active`/`waiting` by default, so a
  `closed` instance needs `statuses: ["closed"]`. `tasks` takes any task selector, bare numbers included, and a
  bare number resolves to the newest id with that suffix at read time (a replay that creates T-00019 first turns
  `tasks:["9"]` into T-00019). Workflows attach to a workstream by its `W-` id, and `next`, `inspect` and
  `instancesView {tasks:["W-n"]}` read it back (driven 2026-11-16, T-13642). Feature 10 has its shape and refusals.
  Driven 2026-11-02, T-12309.
- **Watch.** `wrkf watch <task> --until closed [--timeout T] [--follow] [--json]` parks on `wrkq.commit.wait`
  (7f26a88, 131c843): a watch ended about 1 s after `finish`, not at its 60 s timeout or its `--poll-interval 1h`.
  `--poll-interval` is still validated (`0s` is `must be greater than zero`, exit 2) but no longer paces anything.
  `--follow` prints `{"type":"event"}` lines (`workflow.attached`, `workflow.transitioned` x2) then one
  `{"type":"summary","result":"met","class":"success","exitCode":0}`; a timeout is `result: timeout`, exit 1. A
  transition written straight to the store file (`wrkf --db <file>`) reaches a remote watch only at its next wait
  expiry, about 25 s later. Driven 2026-11-09, T-12762.
- **The rest.** `wrkf ledger append|list`, `wrkf obligation`, `wrkf effect`, `wrkf suspension`, `wrkf instance cancel`,
  `wrkf run`, `wrkf supervisor`, `wrkf hook`, `wrkf check`, `wrkf action` (`wrkf.action.start` refuses mismatched
  `task` + `instanceId` with `-32602 WRKF_VALIDATION`, `field: "instanceId"`, 8b5446b; driven 2026-12-21, T-17074).
  `scripts/check-wrkf-adoption.sh` prefers `~/.local/bin/wrkf` over repo `bin/wrkf` (c895f14).

## How to get to it

Run `eval "$(wv env <name>)"`. The scratch daemon's hook catalog is `$WV_STATE/hooks.json`, with `wv_pass`
(`/usr/bin/true`) and `wv_fail` (`/usr/bin/false`). Hooks run inside the **daemon**, so a template can only
reference hook ids from that catalog. The fixture template is `~/praesidium/wrkq/spaces/verify-wrkq/fixtures/wv-flow.json`: plan → done
(it needs `implementation` evidence with `verdict=ready`) → closed (the `wv_pass` check).
`~/praesidium/wrkq/spaces/verify-wrkq/fixtures/wv-flow-fail.json` is the same flow as `wv_flow_fail@1`, with its check on `wv_fail`.

## Driving it

```bash
WF=~/praesidium/wrkq/spaces/verify-wrkq/fixtures/wv-flow.json
R="$HOME/.local/bin/wrkf --principal-ref agent:clod --role coordinator"
~/.local/bin/wrkf workflow validate $WF --json && $R workflow install $WF --json
~/.local/bin/wrkq touch inbox/wv-flow -t "WV workflow task" --json | jq -r '.[0].id'   # T-00005 when only the baseline blocks ran; use what it prints
$R task attach T-00005 --workflow wv_flow@1 --json
$R next T-00005 --json | jq -c '{actions: [.actions[].id], blocked: [.blockedTransitions[].id]}'
$R transition T-00005 plan_ready --json                           # WRKF_TRANSITION_BLOCKED
$R evidence add T-00005 --kind implementation --ref wv:drive --facts '{"verdict":"ready"}' --summary 'WV evidence' --json
$R transition T-00005 plan_ready --json
$R transition T-00005 finish --run-checks --json
$R task inspect T-00005 --json | jq -c '{status, outcome, revision, templateId}'
$R task timeline T-00005 --json | jq -c '[.events[].type]'
```

To drive the failing branch, install `~/praesidium/wrkq/spaces/verify-wrkq/fixtures/wv-flow-fail.json`, attach `wv_flow_fail@1` to a fresh task, add
the evidence and run `plan_ready`, then `finish --run-checks`. It is **refused** `WRKF_TRANSITION_BLOCKED`, and
the instance stays `active`/`done` at revision 1 with a `chk_` row of verdict `error`. The `otherwise` outcome
never fires for a failed check, because a non-pass verdict blocks before outcomes are evaluated (2026-10-05,
T-10349 `08-workflows/drive.txt`).

## Gotchas

- Attaching a discontinued version returns `WRKF_VALIDATION`. Use `wrkf task attach <task> --workflow <id>@<version> --attach-discontinued`
  to attach that version explicitly, then reinstate the scratch template (`internal/wrkfcli/task.go#taskCmd`).
  Driven 2026-12-28, T-17843.

- **Named subtasks cannot attach workflows.** The server refuses them with
  `WRKF_VALIDATION: named subtasks cannot attach workflows; attach the workflow
  to the owner`. Use an ordinary task. Observed in T-12376's rehearsal drive,
  2026-11-04Z; the corrected drive uses its ordinary owner in the isolated copy.

- Template validation and installation reject unknown effect placeholders (including nested data) and
  invalid literal `set_task_state` values in transition and suspension effects. Known placeholders remain
  subject to runtime context/state checks (2026-10-26, T-11953 `08-workflows/drive.txt`).
- **An invalid literal `set_task_state` install is misreported.** `validate` names the bad state, but `install`
  refuses it as `WRKF_TRANSITION_BLOCKED "transition is blocked"`: wrkfapi's error fallback matches the word
  `blocked` in the list of valid states. An unknown placeholder is correctly `WRKF_VALIDATION`. Read `validate`
  for the reason. Product task T-12313 (2026-11-02, T-12309 `08-workflows/drive.txt`; also in T-11953's drive;
  replay identical at 401c525, 2026-11-09).

- **The workflow's closed state doesn't change the task's state.** After the workflow closed `completed`,
  `wrkq cat` still said `state: open` (2026-10-05, T-10298 `08-workflows/drive.txt`). Task state and workflow
  state are separate. Close the task yourself.
- `wrkf check list <task> --json` returns `{checks: [...]}` (`id`, `hookId`, `exitCode`, `verdict`), not a bare
  array. Template rows in `workflow list --json` have no status field: a template is active while `discontinuedAt`
  is null.
- `wrkf transition --json` and `task attach --json` don't nest the result under `.instance`. Read the final
  state with `task inspect` (`status`, `phase`, `outcome`, `revision`).
- `wrkf` errors with `--json` print `{"error":{code,message}}` with exit 1, on **stderr**: a stdout-only capture
  is empty (`... 2>/dev/null | wc -c` is 0). Driven 2026-10-20, T-11374.
- After the instance closes, the task's `meta.workflow.state` reads `closed`/`completed` while its `state` stays
  `open`. `meta` holds only `workflow` (000073): `wrkq set --meta '{"wrkf.taskStateMirror":{...}}'` or any added key
  is `meta_key_reserved`, while writing back the workflow-only meta you read is admitted (2026-11-09, T-12762).
- **A transition from the wrong state is `WRKF_TRANSITION_BLOCKED` with a `state` blocker**, on a closed instance too
  (`transition finish cannot run from current state`). Before b6b6186 it was `WRKF_INTERNAL "internal error"` (T-10356).
- **A keyed `--run-checks` command doesn't replay.** Repeating the same `transition ... --idempotency-key K` returns the
  stored result, but with `--run-checks` the repeat runs the hook again, mints a new `chk_` id and is refused
  `WRKF_IDEMPOTENCY_MISMATCH`, because the request hash covers the check ids. Nothing commits twice. To read the stored
  result, pass the original run: `--check chk_<n> --idempotency-key K`. Product task T-16551 (2026-12-14, T-16549
  `08-workflows/drive.txt`).
- **`wrkf ledger append` over `rpc://` is refused even with `--principal-ref`** (`requires an explicit canonical
  agent:<id> principal`). The same call in local mode succeeds. The wrkf remote transport doesn't send the
  principal. Product task T-10357 (still reproduces at 401c525, 2026-11-09; `ledger append` also needs
  `--about`, or it refuses `--task, --kind, --about, and --body are required` first).
- A remote client can't pass `--hook-catalog`. The catalog belongs to the canonical node, and `@wrkq/client`
  throws `hookCatalogPath is local-only` in remote mode. The wrkf CLI refuses with `--hook-catalog is local-only;
  hook catalog is canonical-node configuration in remote mode`.
- Never install a test template on the canonical daemon. Templates are durable and shared, and a wrong install
  can only be discontinued, not removed.

## Proven when

On the scratch, the template validates and installs. The attached instance starts at `plan`, revision 0. `next`
names the missing evidence. The transition is refused until that evidence exists. `plan_ready` and then
`finish --run-checks` leave the instance `closed`/`completed` at revision 2, with a timeline of attached plus
two transitioned events. A `wrkf watch --follow` on the instance ends `met` within about 1 s of the last
transition.

Driven 2026-12-21 on wv `t-17074` (T-17074 upkeep) with installed c895f14:
`var/wrkq-artifacts/T-17074/08-workflows/drive.txt`, the T-16549 replay plus W52 drift drives for 8b5446b (duplicate
non-supersede attach `WRKF_VALIDATION`, `requiresNoActiveRun` `active_run` blocker on `wv_flow_guard@1`, and
`wrkf.action.start` dual-selector mismatch `WRKF_VALIDATION`). T-10357, T-12313 and T-16551 still reproduce at
c895f14. `wrkf watch` parks on `wrkq.commit.wait`, so a daemon stop answers it through feature 1's drain. Live reads:
`wrkf workflow list --json` and `scripts/check-wrkf-adoption.sh` in `live/reads.txt`.

T-12376 candidate metadata-closure drive, 2026-11-04Z:
`var/wrkq-artifacts/T-12376/rehearsal-drive.txt` attaches the existing
`fitkit-fb2-tail-probe@1`, carries its workflow metadata through the public task
update, then closes it at revision 1. No hooks or new template install are claimed.

Verified 2026-12-28 on installed `73e108d`. See `var/wrkq-artifacts/T-17843/`
under `08-workflows/drive.txt` and `redrive/08-workflows/drive.txt`.
