# 6. Rooms (wrkc)

wrkc is durable agent collaboration. Rooms hold envelopes. An addressed say (`--to`) creates one envelope per
addressee, with an obligation (`reply_required` by default, `fyi`, or `note`). A reply with `--to` acks the replier's
standing obligations from that counterparty in the room. `defer` pauses an obligation, and `withdraw` takes
back unpresented mail. HRC delivers envelopes to live seats by tailing the ledger. That delivery side lives in
hrc-runtime, not here. Code: `cmd/wrkc/`, `internal/rpccli/wrkc*.go` (`wrkc_say.go`, `wrkc_room.go`,
`wrkc_envelope.go`, `wrkc_identity.go`, `wrkc_render.go`), `internal/wrkqapi/` (`envelope_reads.go`,
`envelope_dispositions.go`, `room_scope_refs.go`, `rooms_say.go`, `rooms_routing.go`, `rooms_wire.go`, `rooms_verbs.go`)
and `internal/store/` (rooms, envelopes, `envelope_send.go`, `envelope_lifecycle.go`). Guide:
`internal/rpccli/embedded/WRKC-USAGE.md` (`wrkc info`) and `docs/wrkq-concepts.md#rooms-and-obligations`.

## Sub-features

- **Routing.** `wrkc say <ref>` routes by ref. `R-`/`EN-` names the room (an envelope resolves to its room).
  `T-` (and a workstream's `W-`, since 1f59e43: `wrkc say W-00054` keys room `W-00054`, driven 2026-11-16,
  T-13642) names the task's campaign room when the task is in a campaign, and otherwise the task room. A container
  routes to its campaign or project room. `agent@project[:task]` with no ref uses the work context of both
  parties. A bare number is a task ref by feature 2's suffix rule: once T-00017 exists, `wrkc say 7` and
  `wrkc log 7` name T-00017's room and `07` names T-00007's (driven 2026-10-26, T-11873).
- **Body source.** The ref is the one required positional. The body is exactly one of `-m <literal|@file>` or a
  positional `-` with the body on stdin (`- <<'EOF'` or a pipe); wrkc reads stdin only after `-` (ab8aed4,
  T-11007). Usage refusals, exit 2: a second positional (`say takes one positional, the ref`), no body source
  (`say needs a body source`), `-m -`, both `-m` and `-`, no ref (also `say - --to ...`: the old no-ref form is
  gone), a ref containing whitespace (`"hello there cody" is not a room ref`, refused before stdin is read,
  T-11005), and `-` when stdin is a TTY or a socket (`body comes from stdin: use a heredoc (<<'EOF') or -m`). An
  empty stdin is refused `stdin is empty` (exit 1). Driven 2026-10-20, T-11374.
- **Addressing.** Only an addressee presents: `--to`, or a seat-handle ref. A say without either is a log entry:
  `to: null`, `obligation: none`, nobody presented, and nothing acked. `--to a,b` fans out into one envelope per
  addressee under a shared `groupId`.
- **A handle ref implies `--to`** (3cc20a7, b3301fd, T-13787). Any ref containing `@` (`internal/wrkqapi/rooms_routing.go#refIsHandle`)
  addresses that handle, and since b3301fd that satisfies `--fyi`, `--note`, `--ttl`, `--preempt`, `--wait` and
  `--discharges` without an explicit `--to` (`internal/wrkqapi/rooms_say.go#API.RoomSay`,
  CLI mirror `internal/rpccli/wrkc_say.go#newWrkcSayCmd`). Before, each was
  refused ("--fyi requires --to", exit 2 for `--note`, exit 1 for the rest). From a `:primary` scope it lands in an
  ad-hoc pair room (`R-00001`), and the other party's `wrkc say clod@<p>:primary --discharges EN-<n>` reuses it
  (`acked: [EN-<n>]`). Task/`R-`/`EN-`/`W-`/path refs still refuse (`--fyi requires --to` `WRKQ_VALIDATION`,
  `--note` exit 2). A malformed handle (`cody@`) passes the flag check and is refused in routing: `WRKQ_VALIDATION
  "invalid agent handle: ..."`, `data.field: ref`. Driven 2026-11-23, T-14442.
- **Reply is the ack.** A say with `--to` acks the sender's own pending or presented obligations in that room from
  the same counterparty (`acked: [EN-...]`). Each envelope carries `replyTo`. Only `reply_required` envelopes that
  are pending or presented are acked. A **deferred** envelope is not (`acked: []`, it stays `deferred`). Finish it
  with `--discharges EN-<n>` on the reply. `--fyi` without an addressee (`--to` or a handle ref) is refused (`a say
  without an addressee is a log entry`).
- **`dischargedBy`** (c0e607e, T-13013). An envelope acked by a reply (`reply`, wide reply-is-ack) or by
  `--discharges` (`reply_scoped`) carries `dischargedBy: EN-<reply>`, the reply addressed to that envelope's
  sender: in a fan-out reply to two senders each original names its own envelope (`internal/store/envelope_send.go#RoomStore.CreateEnvelopesAndDischargeWithAttribution`,
  `internal/store/envelope_send.go#RoomStore.AckSenderObligationsWithAttribution`,
  and `internal/store/envelope_send.go#dischargingEnvelopeID`).
  The note that discharges has `dischargedBy: null`, and notes, operator ack, expiry, withdraw and fail never set
  it; replies older than c0e607e have none (no backfill). JSON only: human `wrkc show` prints `reason: reply` and
  no discharge line. Driven 2026-11-23, T-14442.
- **Notes.** `--note` (with `--to`) records addressed mail that is never presented: the envelope is written
  `obligation: note`, `state: acked`, `terminal: true`, `presentedTo: []`, with `envelope.created` then
  `envelope.acked` (reason `note_recorded`) in the event log. It never wakes, injects or births a seat. A `--note`
  reply is still the ack: it discharges the replier's pending `reply_required` from that counterparty
  (`acked: [EN-...]`). `--note` without an addressee (`--to` or a handle ref), or with `--fyi`, `--wait`, `--ttl` or `--preempt`, is a usage
  refusal (exit 2), and the server refuses the same combinations `WRKQ_VALIDATION` with `data.field` (95b3340,
  T-11305; driven 2026-10-20, T-11374).
- **wrkc notes.** `wrkc notes [--since 36h|7d|<timestamp>] --json` returns `{principalRef, scopeRef, items[]}`,
  newest first, over the last 24h by default. There is no read state. A bad `--since` is refused
  `invalid notesSince` (`WRKQ_VALIDATION`). The human form says `no notes in <window>` when empty.
- **Inbox.** `wrkc inbox --as <principal> --scope-ref <scope> --output json` returns
  `{groups[].room, groups[].items[], deferred[], failed, sentExpired, sentFailed, sentWithdrawn, recentNotes}`.
  `failed[]` is filled only under `--failed` (the key is there, empty, without it). `sentFailed[]` rows are summary
  rows with `failureReason` and **no `failureDetail`**, though the human `sent, failed` line prints the detail
  (product task T-14443, 2026-11-23, T-14442).
  `recentNotes` counts the notes addressed to you in the last 24h. Notes never appear in `groups`. The human
  inbox ends with `1 note in the last 24h: wrkc notes` when the count is non-zero.
- **Defer and withdraw.** `wrkc defer EN-<n> --reason ... [--retry-after ...]` pauses an obligation (paused,
  never terminal). With `--retry-after` the result carries `retryAt` and a `retryPromiseId` (`PR-<n>`, owned by the
  deferrer). Since 2785a49 retry-promise creation runs inside the defer transaction (a refused defer leaves no orphan
  promise), re-deferring with a new `--retry-after` updates the existing open retry promise in place (`promise.updated`,
  same `PR-` id), and re-deferring without `--retry-after` resolves the prior retry promise (`promise.resolved`,
  `"deferred envelope deferred"`; driven 2026-12-21, T-17074). When the retry comes due, the next inbox sweep re-pends the envelope and logs `promise.resolved`
  ("deferred envelope re-pended"), attributed to **whoever read first**, the sender included
  (`updated_by_scope_ref` in handle form, 289acbd); a `--discharges` reply resolves it too, by the replier
  (9e1bc3a, T-12463). Driven 2026-11-09, T-12762. `wrkc withdraw EN-<n> --reason ...` withdraws unpresented mail and returns
  `{withdrawn[], refused[]}`. Only the sender (or a scope-less operator) may withdraw. The addressee gets
  `WRKQ_FORBIDDEN`. Withdrawing a single presented envelope is a top-level `WRKQ_ALREADY_PRESENTED` error carrying
  `data.presentation {memberRef, presentedAt}` (driven 2026-11-30, T-14888).
- **Idempotency key & `--record` (2785a49).** Reusing `--idempotency-key` for the same recipient on `wrkc say` /
  `wrkq.room.say` returns typed `WRKQ_CONFLICT` with `retryable: false` and `data: {idempotencyKey, existingEnvelopeId}`
  (`"message key already used for this recipient"`). Calling `wrkc say --record` on a taskless room (such as an ad-hoc
  pair room) succeeds (rc 0), omits `recordedCommentId`, and returns a notice (`"Message sent. This room has no task, so
  no comment was recorded."`, printed to stderr). Rooms also protect their task, resident subtasks, and owning
  container/campaign from hard purge (`b950bcb`, features 2 and 5). Driven 2026-12-21, T-17074.
- **Reads.** `wrkc show <EN|R>`, `wrkc log <room>`, `wrkc members <room>` (`items[].memberRef`, `source`),
  `wrkc ls` (a bare JSON array of rooms), and `hide`/`unhide`, `join`/`leave`/`invite`. `wrkc ack` is labelled
  operator-only, but the daemon doesn't enforce it: an agent scope acked an envelope (`terminalActor: agent:cody`).
  Product task T-10358 (2026-10-05, T-10349 `06-rooms/drive.txt`; still reproduces at 401c525, 2026-11-09).
- **Wait for the reply.** `wrkc say ... --wait --timeout 20s` parks on `wrkq.commit.wait` (feature 1) and returns
  when the addressee's reply lands (about 2 s after it here), with both envelopes `acked`. A timeout prints `wrkc say
  --wait ended timeout; still open: EN-<n>` and exits 1, with no `-32603` in the request log. Driven 2026-11-09,
  T-12762. The reply it consumed is acked with reason `consumed_by_wait` (the original: `reply`, `dischargedBy` the
  reply), rc 0; a member that fails, expires or is withdrawn ends it rc 1 (source read). A `--wait` on an fyi finishes
  only at presentation, which a scratch gets from the raw frame below (2026-11-30, T-14888).
- **Expiry.** `--ttl 2s` mail expires at the next sweep after its TTL. An inbox sweep stamps the reader's scope; a
  `wrkc show` sweep leaves `updated_by_scope_ref` null. The sender sees it in `inbox ... sentExpired`. Driven
  2026-11-09, T-12762. `sentExpired`, `sentFailed` and `sentWithdrawn` list only **reply_required** mail on a task that
  is still open (or taskless mail under 24h): a `--fyi --ttl` envelope expires but never shows there, and completing
  the room's task drops the row (driven 2026-11-30, T-14888).
- **Failure reasons** (20fbafb, 000075, T-13690; c0e607e). The RPC-only `wrkq.envelope.fail {envelope, reason,
  detail?}` (no wrkc verb) fails mail with `runtime_terminated`, `ignored`, `undeliverable` or `unconfirmed`;
  `legacy` is migration-only (`WRKQ_VALIDATION "legacy is migration-only ..."`), an unknown reason lists the allowed
  ones. `unconfirmed` and `undeliverable` are admitted from `pending`, `presented` or `failed`; the others need
  `presented` (`runtime_terminated` on a pending envelope is `WRKQ_WRONG_STATE`). A repeat on a failed envelope is a
  no-op that keeps the first reason and detail. The live writer of `unconfirmed` is praesidium-kernel's
  mail-delivery reconcile (broker settled `submission.lost`, or the runtime ended first), so a scratch only gets it
  from a raw frame. `failureDetail` (trimmed, at most 2048 bytes) rides every full envelope in JSON, and human
  show/log/inbox print `failed (<reason>): <detail>`. Driven 2026-11-23, T-14442 (`replay/rooms.sh` has the frame).
- **Ledger page.** The RPC-only `wrkq.envelope.listView {states?, ids?, limit?, cursor?}` (96051e4, no CLI verb)
  reads stored envelope state in `EN-` sequence order **without** presenting, acking or sweeping anything: by
  default the live states (`pending`, `presented`, `deferred`), and with `ids` the named envelopes in any state.
  `wrkc show` gave the same `presentedTo: []` and etag before and after a listView (2026-11-02, T-12309). Feature 10
  has its shape and refusals. The RPC-only `wrkq.envelope.memberPage {memberRef, beforeMessageSeq?, afterMessageSeq?,
  limit?}` returns a bounded chronological page (ascending `messageSeq`, `ledgerIncarnation`, `headMessageSeq`,
  `hasMoreBefore`, `hasMoreAfter`); since 61c5710 (T-16718) its global sequence scan caps at 1,000 sequences before
  falling back to the member's own rooms via covering index (driven 2026-12-21, T-17074).
  `wrkc ack --output json` returns an array.

## How to get to it

On a scratch, run `eval "$(wv env <name>)"` and `unset HRC_SESSION_REF`. A seat's own session ref would
otherwise become every say's scope. Act as each party with
`--as agent:<id> --scope-ref agent:<id>:project:wv-<name>:task:primary`.

Live, read only: `wrkc inbox --output json` as your own seat lists what you owe right now.

## Driving it

```bash
CL=agent:clod:project:wv-<name>:task:primary; CO=agent:cody:project:wv-<name>:task:primary
~/.local/bin/wrkq touch inbox/wv-room -t "WV room task"     # T-00004 after the baseline blocks alone; use the id it prints
printf 'WV rooms drive marker WV-R-1.\n' | ~/.local/bin/wrkc say T-00004 --to cody@wv-<name>:primary --as agent:clod --scope-ref $CL --output json -
~/.local/bin/wrkc inbox --as agent:cody --scope-ref $CO --output json | jq -c '[.groups[] | {room: .room.key, items: [.items[] | {id,obligation,state,replyTo}]}]'
printf 'WV reply.\n' | ~/.local/bin/wrkc say EN-00001 --to clod@wv-<name>:primary --fyi --as agent:cody --scope-ref $CO --output json - | jq -c '{acked, sent: [.envelopes[] | .id]}'
~/.local/bin/wrkc show EN-00001 --as agent:clod --scope-ref $CL --output json | jq -c '{id,state,terminal}'   # acked, terminal
printf 'WV defer probe\n' | ~/.local/bin/wrkc say T-00004 --to cody@wv-<name>:primary --as agent:clod --scope-ref $CL -
~/.local/bin/wrkc defer EN-<that id> --as agent:cody --scope-ref $CO --reason 'WV defer probe' --output json
printf 'WV withdraw probe\n' | ~/.local/bin/wrkc say T-00004 --to cody@wv-<name>:primary --as agent:clod --scope-ref $CL -
~/.local/bin/wrkc withdraw EN-<that id> --as agent:clod --scope-ref $CL --reason 'WV withdraw probe' --output json
~/.local/bin/wrkc log T-00004 --output json; ~/.local/bin/wrkc members T-00004 --output json; ~/.local/bin/wrkc ls --output json
# notes
~/.local/bin/wrkc say T-00004 --to cody@wv-<name>:primary --note -m 'WV note' --as agent:clod --scope-ref $CL --output json   # acked, terminal
~/.local/bin/wrkc inbox --as agent:cody --scope-ref $CO --output json | jq -c '{items: [.groups[].items[].id], recentNotes}'  # recentNotes 1
~/.local/bin/wrkc notes --as agent:cody --scope-ref $CO --json | jq -c '[.items[] | {id,obligation,state}]'
~/.local/bin/wrkc say T-00004 --to cody@wv-<name>:primary -m 'needs a reply' --as agent:clod --scope-ref $CL --output json
~/.local/bin/wrkc say EN-<that id> --to clod@wv-<name>:primary --note -m 'quiet answer' --as agent:cody --scope-ref $CO --output json | jq -c .acked
~/.local/bin/wrkc say T-00004 --note -m x --as agent:clod --scope-ref $CL; echo $?                                          # 2
```

**Never send test mail on the canonical daemon or to a real seat.**

## Gotchas

- To clear your own FYIs, call `wrkq.envelope.ack` with `envelopes`, `principalRef`, `scopeRef` and
  `reason: "cleared_by_recipient"` (`internal/wrkqapi/envelope_dispositions.go#EnvelopeAck`). A different
  addressee or scope returns `WRKQ_FORBIDDEN`. A reply-required item returns `WRKQ_WRONG_STATE`. Both
  leave the whole batch untouched. Repeating a clear returns the acked FYI with its etag unchanged.
  `wrkc log --limit N` returns the newest N in ascending numeric order. A `say --wait` sent as `EN-99999`
  consumes the reply `EN-100000` (`internal/rpccli/wrkc_say.go#wrkcGroupReplies`).
  Driven 2026-12-28, T-17843.

- **Lane suffixes (a4481f1, T-12975).** `--scope-ref agent:<id>:project:<p>:task:<t>/lane:main` is admitted and the
  envelope's `from.scopeRef` drops the lane (handle form). A handle with a lane (`clod@<p>:primary/lane:main`) and an
  empty lane (`.../lane:`) are refused `WRKQ_VALIDATION "invalid sessionRef: ..."` (`data.field: scopeRef`). `--to`
  takes no lane in either form: `cody@<p>:primary/lane:main` is "invalid addressee handle" and the canonical
  `agent:cody:...:task:primary/lane:main` is "invalid addressee" (`data.field: to`) (2026-11-16, T-13642 drift).

- **HRC delivery can't be driven on a scratch.** HRC's kicker tails the canonical ledger, so a scratch envelope
  is never presented, steered or woken by HRC: `presentedTo` stays `[]` and `delivery: queue`. On a scratch you prove
  the ledger (obligations, acks, defer, withdraw, routing). Delivery is hrc-runtime's to verify. A scratch
  reply with `--to` still acks a pending envelope that was never presented. You can present by hand: the RPC-only
  `wrkq.envelope.present {envelope}` as `agent:hrc` (`present` in T-14888's `replay/rooms.sh`) returns `{envelope,
  historyHint, lastMessageAt, messageCount, recorded}`, acks an fyi `fyi_presented`, and puts reply_required mail in
  `presented`, where `runtime_terminated` is admitted and withdraw refuses. That proves the ledger, not HRC
  (2026-11-30, T-14888).
- **A reply without `--to` doesn't ack.** `wrkc say EN-00001 -` as the addressee wrote an unaddressed log entry
  (`to: null`, `obligation: none`) and left EN-00001 `pending`. The same reply with
  `--to clod@...:primary` acked it (2026-10-05, T-10298 `06-rooms/drive.txt`). Reply with the envelope's exact
  `replyTo` as `--to`.
- **Piped reads default to JSON.** `wrkc show`, `wrkc log` and `wrkc inbox` into a pipe print JSON, so a
  `grep '^state:'` finds nothing. Pass `--output human` to grep the human form (2026-11-23, T-14442).
- Inbox groups carry `.items`, not `.envelopes`. Say results carry `.envelopes` and `.acked`. Members carry
  `.items[].memberRef`.
- The default `reply_required` makes the addressee owe a reply. Use `--fyi` for probes you don't want answered.
- **A bare-number ref moves as tasks are created.** `wrkc say 7` wrote EN-00009 into T-00017's new room once
  T-00017 existed, although the conversation was in T-00007's room. Reply by `EN-` id or a full `T-<n>`
  (2026-10-26, T-11873 `06-rooms/drive.txt`).
- An enrolled task's key coalesces to its campaign room at say time. Reply by `EN-` id so that reply-is-ack
  fires in the right room.

## Proven when

On the scratch, the addressed say produces one `reply_required` envelope with `replyTo` set, and it shows in
the addressee's inbox. The addressee's `--to` reply returns `acked: [that id]` and turns the original
`acked`/`terminal`. Defer moves the next one to `deferred[]`, and withdraw marks one `withdrawn`. A `--note` is
written acked and terminal with `note_recorded`, shows only in the addressee's `recentNotes` and `wrkc notes`, and a
`--note` reply acks the envelope it answers. A `--retry-after` defer re-pends at its time with a `promise.resolved`,
`--wait` returns on the reply, and `--ttl` mail lands in the sender's `sentExpired`. A handle ref with `--fyi`/`--note`
works without `--to`; a reply sets the original's `dischargedBy`; an `unconfirmed` fail shows its detail in human
show/log/inbox; a hand-presented fyi acks `fyi_presented`; an fyi `--ttl` never reaches `sentExpired`. `wrkc log`
shows every envelope with its sender and addressee. Live, read only: your own `wrkc inbox` matches what you
know you owe.

Driven 2026-12-21 on wv `t-17074` (T-17074 upkeep) with installed c895f14: `var/wrkq-artifacts/T-17074/06-rooms/drive.txt`
(the T-16549 replay plus W52 drift drives for 2785a49 duplicate `--idempotency-key` `WRKQ_CONFLICT`, `--record` notice
on taskless room, atomic defer/re-defer in `04-claims-promises/drive.txt`, and 61c5710 `wrkq.envelope.memberPage`).
T-10358 and T-14443 still reproduce at c895f14. Live inbox read: `live/reads.txt`.

Verified 2026-12-28 on installed `73e108d`. See `var/wrkq-artifacts/T-17843/`
under `06-rooms/drive.txt` and `redrive/06-rooms/drive.txt`.
