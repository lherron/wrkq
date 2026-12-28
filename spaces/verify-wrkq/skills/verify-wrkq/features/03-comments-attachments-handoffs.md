# 3. Comments, attachments and handoffs

These are the records hung on tasks and seats: comments on a task, attachment files stored by the daemon, and
session handoffs that a seat creates for its successor and the successor acknowledges. Code:
`internal/rpccli/` (`comment.go`, `comment_rm.go`, `attach.go`, `handoff*.go`), `internal/attach/`,
`internal/store/handoffs.go`, `internal/admincli/attachadm.go`, and the server side in `internal/wrkqapi/`
(`comments.go`, `attachments*.go`, `handoffs.go`, `api.go` for the scope header).

## Sub-features

- **Comments.** `wrkq comment add <task> -m ...` and `wrkq comment ls <task> --json` give
  `C-<n>` ids attributed to the caller. `comment add --json` is inert: the output mode follows only whether
  stdout is a TTY (on a TTY it prints `Comment created: C-<n>` even with `--json`). A container target
  (`comment add inbox -m ...`) falls back to the container and the JSON carries `container_id`, not `task_id`;
  `wrkq.comment.show` and `wrkq comment rm` work on container comments too (8b5446b).
  `wrkq comment rm C-<n> --yes` soft-deletes (hidden from `ls`, shown with `ls --include-deleted` with
  `deleted_at`); `--purge` hard-deletes, and purged comment IDs are never reused (8475809). Comment `--meta` stays open
  (000073 closes task meta only). Driven 2026-11-09, T-12762; container show/purge and ID non-reuse driven 2026-12-21,
  T-17074.
- **Comment editing (`wrkq.comment.update`, 8475809, T-16850; RPC and `@wrkq/client` only, no CLI verb).** Edits a task
  or container comment's `body` and/or `meta` with required `ifMatch > 0`. Non-authors are refused `WRKQ_FORBIDDEN`
  (`-32031`, `"only the comment author may edit it"`), blank bodies `WRKQ_VALIDATION` (`field: "body"`), stale fences
  `WRKQ_CONFLICT` (`data: {currentEtag, expectedEtag}`), and soft-deleted comments `WRKQ_NOT_FOUND`. Omitting `body` or
  `meta` preserves the existing value; `meta: {}` clears `meta`. Bumps `etag`, sets `updatedAt`, logs `comment.updated`
  (with `previous_body`/`previous_meta`/`body`/`meta`, surfaced on `wrkp log` and container timelines as `type:
  "comment"`), and dispatches `comment_updated` to task webhooks (feature 9). Caller-scoped `idempotencyKey` replays
  return the original edited DTO even after a later edit moved `etag`, and a different payload under the same key is
  `WRKQ_CONFLICT`. Driven 2026-12-21, T-17074 (both raw RPC and `@wrkq/client` `client.wrkq.comment.update`).
- **Comment receipts.** A raw `wrkq.comment.add` with an `idempotencyKey` commits the comment and its receipt together
  (586453c): the same frame returns the same `C-<n>`, another body under the key is `WRKQ_CONFLICT`. To ask whether a key
  was used, send only `{body, idempotencyKey}`: `WRKQ_CONFLICT` means yes, `WRKQ_VALIDATION` with `data.fields:
  ["task","container"]` means no, and nothing is written. `wrkq.comment.delete {ifMatch}` checks its fence inside the
  delete transaction (8f38977). Driven 2026-12-07, T-15949.
- **Attachments.** `wrkq attach put <task> <file>`, `wrkq attach put <task> - --name x` (stdin),
  `wrkq attach ls <task> --json`, `wrkq attach get ATT-<n>` (to stdout by default) and
  `wrkq attach rm ATT-<n> --yes`. The daemon stores files under its own attachment dir at
  `tasks/<task uuid>/<name>`. A plain filename is required: empty, `.`, `..`, `/`, `\` and `\x00` are refused
  `WRKQ_VALIDATION` (`field: "filename"`, b950bcb). Files publish via `os.Link`, so concurrent uploads and macOS
  case-only collisions (`keep.txt` vs `KEEP.txt`) refuse `WRKQ_CONFLICT` without overwriting stored bytes (b950bcb).
  A second put of the same filename on a task is refused, a stdin put without
  `--name` is refused, and a missing source path is refused client-side (`cannot read attachment source`).
  On `wrkq.attachment.addBytes`, repeating an `idempotencyKey` verifies the full byte stream (re-chunked identical bytes
  replay using the `uploadId` from `seq: 0`, returning `committed: true` and the original `ATT-<n>` on `final: true`;
  changed bytes refuse `WRKQ_CONFLICT` with `retryable: false`, `"upload key already used with different bytes"`;
  8b5446b, 376637f). Driven 2026-12-21, T-17074.
- **Handoffs.** `wrkq handoff create --scope <agent>@<project> -t ... --body-file -`,
  `wrkq handoff list --scope ... --json` (`{handoffs[], next_cursor, truncated}`), `wrkq handoff get H-<n>`,
  `wrkq handoff search`, and `wrkq handoff acknowledge H-<n> --if-match <etag> --note ...` (`wrkq handoff --help`
  documents exit codes 1..6 since 08b1cbd). Acknowledging is the
  only way a handoff retires. An acknowledged handoff leaves the default pending list and stays readable with
  `get`. `handoff list` filters by `--status pending|acknowledged|all` (there is no `--state`).
- **Successor handoffs.** `wrkq handoff create --to <agent>@<project> --as agent:<you> ...` (d43d2f9) files the
  row in the **successor's** scope (`scope_ref`, `agent_id` = successor) with you as author (`created_by_agent_id`),
  so the successor lists and acknowledges it as itself (`acknowledged_by_agent_id`). A human `list` adds a `From`
  column only on a page holding a handoff someone else wrote, and human `get` prints `From: <author>`. `--to` with
  `--scope` is refused (`validation_error`, exit 2), and `--scope` naming another agent still is
  (`self_scope_violation`, exit 1). Driven 2026-11-02, T-12309.
- **Handoff idempotency.** `handoff create --idempotency-key K` returns the same `H-<n>` with
  `idempotent_replay: true` on a repeat, and a different body under K is `idempotency_payload_mismatch`, exit 3.
  `wrkqadm --db F attach path ATT-<n>` prints the stored file's path. Driven 2026-11-09, T-12762.
- **Scope on the record (b72248e).** A raw `wrkq rpc --stdio` frame whose `actor` isn't the seat's agent is refused
  `request scope must match actor` (`field: X-Wrkq-Scope-Ref`); unsetting `HRC_SESSION_REF`/`AGENT_SCOPE_REF` alone
  doesn't lift it (`ASP_*` still resolve the seat). A matching frame's `comment.created` event carries the handle
  (`clod@wrkq:T-12762`), a plain `comment add` the full seat scope (`agent:clod:project:wrkq:task:T-12762`). Comment
  and attachment commits wake `wrkq.commit.wait` within about 1 s (feature 1). Driven 2026-11-09, T-12762.

## How to get to it

Run `eval "$(wv env <name>)"`. The scratch daemon's attachment dir is `$WV_STATE/attachments`. Handoff scopes
are `<agent>@wv-<name>`.

## Driving it

```bash
~/.local/bin/wrkq comment add T-00002 -m "WV comment marker WV-C-1" && ~/.local/bin/wrkq comment ls T-00002 --json
echo "wv attachment payload" > "$WV_STATE/note.txt" && ~/.local/bin/wrkq attach put T-00002 "$WV_STATE/note.txt"
echo "piped payload" | ~/.local/bin/wrkq attach put T-00002 - --name piped.txt
~/.local/bin/wrkq attach ls T-00002 --json && ~/.local/bin/wrkq attach get ATT-00001
find "$WV_STATE/attachments" -type f
printf 'Objective: wv drive.\nNext: acknowledge.\n' | ~/.local/bin/wrkq handoff create --scope clod@wv-<name> -t "WV handoff" --body-file - --json
~/.local/bin/wrkq handoff acknowledge H-00001 --as agent:clod:project:wv-<name> --if-match 2 --note "stale" --json   # etag_mismatch, exit 6
~/.local/bin/wrkq handoff acknowledge H-00001 --as agent:clod:project:wv-<name> --if-match 1 --note "Consumed; wv drive" --json
~/.local/bin/wrkq handoff list --scope clod@wv-<name> --json | jq -c '.handoffs'      # []
~/.local/bin/wrkq handoff get H-00001 --json | jq -c '{id,status,etag,acknowledgement_note}'
H=$(printf 'Next: cody acks.\n' | ~/.local/bin/wrkq handoff create --to cody@wv-<name> --as agent:clod -t "WV successor handoff" --body-file - --json | jq -r .handoff.id)
~/.local/bin/wrkq handoff list --scope cody@wv-<name> --as agent:cody --human        # ID Scope From Status ...: From = clod
~/.local/bin/wrkq handoff get "$H" --human | grep -E '^(Agent|From):'                 # Agent: cody / From: clod
~/.local/bin/wrkq handoff create --to cody@wv-<name> --scope cody@wv-<name> --as agent:clod -t x --body y   # mutually exclusive, exit 2
~/.local/bin/wrkq handoff create --scope cody@wv-<name> --as agent:clod -t x --body y                       # self_scope_violation, exit 1
~/.local/bin/wrkq handoff acknowledge "$H" --as agent:cody --if-match 1 --note "Consumed by successor" --json | jq -c '.handoff | {status,acknowledged_by_agent_id,created_by_agent_id}'
```

## Gotchas

- Use the running agent in place of `clod` in the self-scoped examples. A different runtime agent can
  create its own handoff even when a copied negative example expects `self_scope_violation`. Pick a distinct
  successor. Keep the full digits in `C-100000`, `ATT-100000` and `H-100000` (`internal/id/id.go#sequencePattern`).
  Driven 2026-12-28, T-17843.

- **Over `rpc://` the CLI reads the file and streams it** (source read, since 6245bea: `attach.go`), so
  `attach put <task> <path>` should work from any node against any daemon. A scratch's client always takes the streamed
  `wrkq.attachment.addBytes` path (wv exports only `rpc://`); its duplicate refusal names the task (`attachment with
  filename "x" already exists for task T-n`), which is how you tell the paths apart. Both create through one shared
  transaction since 26ed248 (`internal/wrkqapi/attachment*.go`). The client-side `cannot read attachment source` refusal for a missing path is
  consistent with streaming.
- `attach put --json` (or a non-TTY stdout) prints JSON. Both `put` and `attach ls --json` carry the size as
  `size_bytes`. There is no `size` key, so `.size` reads null (2026-10-05, T-10349).
- `attach get --output-file`/`-o <path>` writes to a file (`-`, the default, is stdout). `--as` on `attach get` is
  the global principal alias, like every other verb.
- **A handoff acknowledge resolves the actor from the runtime env when `--as` is absent.** In an HRC seat whose
  project (`HRC_SESSION_REF`/`ASP_PROJECT`) differs from the handoff's, it refuses with
  `ambiguous project: runtime scope resolved "<seat project>" but handoff row project_id is "<handoff project>"`.
  Pass `--as agent:<id>`. The bare form is enough (2026-10-05, T-10349
  `03-comments-attachments-handoffs/drive.txt`). Source read, not driven: an explicit `--as` keeps only the agent
  (`handoff_ack.go`), so a `:project:` suffix on it is never checked.
- Acknowledge exit codes: 6 `etag_mismatch` (stale `--if-match`), 5 `already_acknowledged`,
  4 `handoff_not_found`, 1 for validation.
- **Handoff JSON shapes differ by verb.** `handoff create --json` and `acknowledge --json` wrap the row as
  `{handoff: {...}, idempotent_replay}`. `handoff get --json` returns the row flat. The row's lifecycle field is
  `status` (`pending`/`acknowledged`), not `state`, and the note is `acknowledgement_note`. `handoff list`
  filters with `--status pending|acknowledged|all`; there is no `--state` (2026-10-20, T-11374
  `03-comments-attachments-handoffs/drive.txt`).
- **A stale `comment rm --if-match` exits 1 with `WRKQ_CONFLICT`.** `comment rm C-<n> --if-match 99 --yes --json`
  prints `[]` on stdout, `{"error":{"code":"WRKQ_CONFLICT",...}}` on stderr and exits 1; the comment survives. The
  fence is checked before the preview, so `--dry-run` with a stale `--if-match` is refused the same way. With
  several ids the matching ones still delete, an unknown id only warns (`Warning: comment not found: C-99999`), and
  the error is `"N comment deletions failed"` with one `hint` line per refused id. Before T-12765 (fixed 2026-11-09)
  it warned, skipped and exited 0. Driven 2026-11-16, T-13642.
- **A duplicate attachment is `WRKQ_CONFLICT` with `retryable:true`.** `attach put` of an existing filename answers
  `{"code":"WRKQ_CONFLICT","data":{"filename":"...","retryable":true}}`; the same put can never succeed, so pick
  another `--name`. Handoff refusals keep their own snake-case envelope (`{"error":{"code":"handoff_not_found",
  "handoff_id",...}}`, exit 4) (2026-11-16, T-13642).
- `comment add` keeps its own `--json`, so the every-verb `--json` (feature 2) doesn't reach it. On a TTY,
  `script -q /dev/null wrkq comment add T-2 -m x --json` still prints `Comment created: C-<n>` (2026-10-20, T-11374).

## Proven when

The comment comes back attributed to you, both attachments are listed and `get` returns the bytes you put, the
files exist under the daemon's attachment dir, a stale-etag acknowledge is refused, the right one moves the
handoff to `acknowledged` with your note, and the pending list is empty afterwards. A `--to` handoff lands in the
successor's scope with you as author, shows `From`, and the successor acknowledges it as itself. A repeated
idempotency key replays the handoff, a soft-deleted comment shows only with `--include-deleted`, and a raw frame for
another agent is refused on the scope header. A keyed comment replays to one row.

Driven 2026-12-21 on wv `t-17074` (T-17074 upkeep) with installed c895f14:
`var/wrkq-artifacts/T-17074/03-comments-attachments-handoffs/drive.txt`, the T-16549 replay (with the self-scoped
handoff lifecycle driven as runtime agent `neon@wv-t-17074`) plus W52 drift drives (`wrkq.comment.update` full contract,
container comment show/purge and ID non-reuse, attachment filename validation and case-collision protection, multi-chunk
`addBytes` byte-verified replay and non-retryable changed-bytes conflict, and `handoff --help` exit codes).

Verified 2026-12-28 on installed `73e108d`. See `var/wrkq-artifacts/T-17843/`
under `03-comments-attachments-handoffs/drive.txt` and `redrive/03-comments-attachments-handoffs/drive.txt`.
