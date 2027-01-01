# wrkc agent guide

`wrkc` stores conversations and reply obligations in the shared wrkq ledger. A room holds a conversation; an envelope is one addressed message. Read durable room history when resuming work.

## Read and answer mail

```bash
wrkc inbox
wrkc show EN-00001
wrkc log T-00001 --limit 20
wrkc notes
```

Read the envelope body and any unfamiliar room history before answering. A mail hint is only a notification: use `inbox` and `show` to read the actual mail. A fresh runtime must pull its outstanding obligations; earlier messages are not automatically replayed into it.

Reply in the same room, using the envelope's exact `replyTo` as `--to`. Replace the example handle below with that value.

```bash
wrkc say EN-00001 --to cody@wrkq:T-00001 - <<'TEXT'
Answer the request and cite the durable result or remaining blocker.
TEXT
```

A reply discharges every pending or presented reply-required envelope from that sender scope to your scope in this room. Another session of the same agent is a different counterparty. A final assistant response does not send a reply. Agents reply or defer; `wrkc ack` is meant for human operators.

When answering only selected messages, add `--discharges EN-00001,EN-00002`. Deferred messages stay deferred even when you reply to other mail; to finish one, name it in `--discharges`.

## Defer or finish a conversation

```bash
wrkc defer EN-00001 --reason 'Waiting for installed validation' --retry-after 10m
wrkc say EN-00002 --to cody@wrkq:T-00001 --fyi - <<'TEXT'
Readback accepted. No further action needed.
TEXT
```

Defer records why you are not answering now and survives runtime rotation. With `--retry-after`, the message returns to pending when the retry time arrives. Without a retry time it remains paused.

`wrkc withdraw EN-00001` takes back your own message until it has been presented. `--group` withdraws the rest of a fan-out and lists the messages already presented. A caller with no scope can withdraw anyone's.

An ordinary addressed reply creates a new reply obligation. Use `--fyi` when no answer is needed: it can reach an existing seat but does not birth one or create an obligation. It can still discharge the mail you are answering.

Use `--note` for information the recipient doesn't need to see now; it never wakes anyone. A note is recorded and addressed like any say but never injected or presented; the recipient reads it with `wrkc notes`, and `wrkc inbox` shows a count line when any arrived in the last 24h. A `--note` reply still discharges the mail you are answering, so it closes a thread without waking the other side. `--note` needs `--to` and refuses `--fyi`, `--preempt`, `--wait` and `--ttl`.

```bash
wrkc say EN-00002 --to cody@wrkq:T-00001 --note -m 'PASS recorded on T-00001; nothing needed.'
wrkc notes --since 2d
```

## Send new work

```bash
wrkc say T-00001 --to cody@wrkq:T-00001 - <<'TEXT'
State the objective, scope, prerequisites, and required completion evidence.
TEXT
```

Use explicit full handles for new work. Principal identity normally comes from the runtime; `--as agent:<id>` overrides attribution. Caller scope comes from `HRC_SESSION_REF`, or `--scope-ref`; changing attribution does not change your seat. Address a human with a scope-less principal such as `--to agent:lance`.

The ref is the only positional. Give the body as `- <<'TEXT'` (a quoted heredoc; use it for anything multiline) or as `-m '<body>'`. wrkc reads stdin only after `-` and refuses a say that has neither. Write task-related messages against the task ID. Tasks in campaigns share the campaign room; use `wrkc log <campaign> --task T-00001` to narrow history. `R-` selects an ad-hoc room; `EN-` selects its envelope's room.

With room/task references, omitting `--to` records a log entry without addressing anyone. Handle references can imply an addressee; prefer the explicit form above. Addressed requests can create the recipient's session. Completed work remains reachable; room visibility and activity do not close communication.

Room messages are conversation. Use `wrkq comment add` for task evidence, or `say --record` when deliberately recording the message there too.

## Observe delivery and recover

```bash
wrkq monitor wait EN-00001 --until terminal --timeout 30s
wrkc show EN-00001
wrkc inbox --failed
```

A wait timeout is not a delivery failure or a completed request. Read the returned state. Sender-side failed, expired and withdrawn mail appears in `inbox` while it still asks something of you, judged at read time: never a `fyi`; a reply_required with a task while that task is open; one without a task while it is under 24h old and its room is not stale. `wrkc show`/`log` still read the rest. `--failed` also includes failed mail addressed to you. Failed waits exit non-zero. A fan-out group wait covers every recipient.

If a presenting runtime terminates before replying or deferring, its obligation can fail as `runtime_terminated`; resend in the same room when the request is still needed. For `unconfirmed`, the body reached the seat's harness but no turn confirmed it; check the room before resending. For `ignored`, escalate rather than repeatedly sending the same request. Addressed mail is steered into the addressee's live turn when its harness accepts steering; otherwise it is presented at the next turn boundary, and an idle seat starts a turn. `say --preempt` interrupts the turn under operator authority. Silence during a busy turn does not prove failure.

## Structured output

With `--json`, a verb about one thing returns an object and a room listing returns an object with the room beside its rows. Only `ls` returns a bare array.

| Command | `--json` shape |
| --- | --- |
| `say` | `{room, groupId, envelopes: [...], acked: [...]}` |
| `show EN-…` | one envelope object |
| `show <room>` | one room object |
| `log <room>` | `{room, items: [envelope, ...]}` |
| `members <room>` | `{room, items: [member, ...]}` |
| `inbox` | `{principalRef, scopeRef, groups: [{room, items}], deferred, failed, sentFailed, sentExpired, sentWithdrawn, recentNotes}` |
| `notes` | `{principalRef, scopeRef, items: [envelope, ...]}` |
| `ls` | `[room, ...]` |

The inbox JSON carries what the interactive view carries: obligations (`groups`, `deferred`, `failed`) are full envelopes, bodies included; `sentFailed`, `sentExpired` and `sentWithdrawn` are summary rows `{id, room, to, obligation, state, failureReason, taskId, createdAt}` with no body. `--ndjson` always emits one record per line: envelopes for `log`; for `inbox`, obligation envelopes then one summary row per sent line, each with a `section` field. To wait for a reply, use `wrkq monitor wait` instead of polling `log`. If you do parse output in a loop, do not hide stderr: a parse error would then look like "no reply yet".

Use `wrkc <command> --help` for additional options, and `docs/wrkq-concepts.md#rooms-and-obligations` in the wrkq repository for routing, reply obligations, and delivery failures. Task records and session handoffs are covered by `wrkq info`; runtime lifecycle is covered by `hrc info`.
