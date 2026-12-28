# 1. Store and daemon

wrkq keeps one SQLite store and serves it through `wrkqd`. Every client (`wrkq`, `wrkc`, `wrkf`, `wrkp`,
`@wrkq/client`) reaches it over `rpc://host[:port]` (port 7171 by default) with a bearer token. `wrkqadm` owns
the store's lifecycle: `init`, `migrate`, `doctor`, `db`, `state`, `attach`. Code: `cmd/wrkqd/main.go`,
`internal/wrkqd/` (`daemon.go`, `handoff.go`, `client_download.go`, `request_log.go`), `internal/workrpc/commit_wait.go`, `internal/admincli/` (`initadm.go`, `migrateadm.go`, `doctoradm.go`), `internal/db/`
(`sequences.go`) and `internal/rpccli/server.go` + `server_launchd.go`. Operations: AGENTS.md "Justfile is the lifecycle" and
`docs/wrkq-operations.md`.

## Sub-features

- **Commit wait.** `wrkq.commit.wait {since?, timeoutMs?}` (065bfbb, T-12538) returns `{token, changed}`, a wake hint,
  never a durable cursor. No `since`, or a stale or foreign one (`bogus`), answers `changed:true` at once with the
  current token (`<incarnation uuid>:<n>`). A current token parks until the next commit (`changed:true`, new token)
  or `timeoutMs` (`changed:false`, the same token). `timeoutMs` defaults to 25000 and is clamped to 1000..30000, so
  10 waits about 1 s. An unknown key (`sinse`) or a string `timeoutMs` is `-32602`. `monitor`, `wrkf watch`,
  `wrkp log --follow` and `wrkc say --wait` park on it between reads (7f26a88). Driven 2026-11-09, T-12762.
  At most 512 waits park at once; the next answers `changed:false` at once without parking (`internal/workrpc/commit_wait.go#registerCommitWait`,
  source-only).
- **Shutdown drains parked waits** (908ffb7, T-13697). On SIGTERM `http.Server.Shutdown` runs `workrpc.Server.Drain`:
  every parked `commit.wait`, and any that arrives after, answers at once `changed:false` with the caller's **own**
  token, so its next wait against the restarted daemon replays the cursor. Before, each SIGTERM sat out the 5 s
  shutdown deadline and exited 1 (`context deadline exceeded`). A `monitor wait` parked across the stop ends rc=3
  with "daemon unreachable ... retrying is safe" on its next read. Driven 2026-11-23, T-14442 on a dedicated scratch
  (6 parked waits, exit 52 ms after TERM, 0 `deadline exceeded` lines; `evidence/t-14442-drain.wrkqd.log`). Send the
  TERM yourself (`kill $(cat $WV_STATE/pid)`) and copy `wrkqd.log` out before `wv down`, which deletes it. Replayed
  2026-12-07, T-15949: 6 waiters, exit 61 ms.
- **SIGHUP hands the listener to a new image** (694983d). On HUP the daemon logs `daemon.handoff.begin`, drains
  exactly as on SIGTERM (parked waits answer `changed:false` with their own token), then logs `daemon.handoff.exec
  {executable}` and `exec`s its own binary in the **same pid**, passing the listening socket as `WRKQD_LISTEN_FD`. The
  new image logs `http.listen` with `inherited:"true"`. Every response, 401s included, carries `X-Wrkqd-Instance`,
  which changes per image, so a pre-HUP `commit.wait` token is foreign afterwards (`changed:true`, new token). A bad
  inherited fd (`WRKQD_LISTEN_FD=2`) is refused `invalid WRKQD_LISTEN_FD value "2"`, exit 1, before the store opens.
  Driven 2026-11-30, T-14888 on `t-14888-hup` with `kill -HUP`: same pid, new instance, parked wait answered 24 ms after
  HUP, 60/60 health reads 200 across it. `wrkq server restart` sends the HUP through `launchctl kill`, watches
  `X-Wrkqd-Instance` and reports `method: handoff|respawn|reload` (`--reload` forces bootout/bootstrap); that half needs
  a launchd job (source-only).
- **No initialize needed over HTTP** (c41b7fd). wrkqd skips the initialize gate: a bare `curl` POST of
  `wrkq.commit.wait` or `wrkq.task.list` to `/v1/rpc` answers. A local `wrkq --db F rpc --stdio` still refuses a business
  frame before `rpc.initialize` (`-32602 WRKQ_VALIDATION "rpc.initialize must be called first"`). Over HTTP `/v1/rpc`,
  `rpc.shutdown` and `rpc.exit` are refused `-32602 WRKQ_VALIDATION` (`"<method> is only available over stdio"`,
  `retryable: false`) without shutting down the shared server (2785a49; driven 2026-12-21, T-17074). Driven 2026-11-30,
  T-14888.
- **Init.** `wrkqadm --db P init` creates and migrates a store, creates `attachments/` next to it, and seeds the
  principal-owned and plain `inbox` projects.
- **Serve.** `wrkqd -addr H:P -db P` takes either `-token` or `-node-tokens`/`-node-tokens-file`. With node
  tokens, each bearer credential maps to a `nodeId`, which task claims require (feature 4). It needs a wrkf hook
  catalog (`WRKF_HOOK_CATALOG`) and refuses to start without one. It also refuses a non-loopback listen without
  a token, unless it gets `-unsafe-no-token`.
- **Routes.** wrkqd serves `/v1/health`, `/v1/rpc` and `/v1/client/wrkq` (9350dcd, T-12856; 914bc34). The old REST
  paths (`/v1/tasks/*`, `/v1/containers/tree`, `/v1/comments/*`, `/v1/relations/*`) answer 404 `route: unmatched`,
  with or without a token (driven 2026-11-16, T-13642).
- **Client download** (914bc34, 362146f; its request and response shape is frozen). `GET /v1/client/wrkq?os=&arch=`
  with a token serves `$WRKQD_CLIENTS_DIR` (default `~/.local/share/wrkq/clients`)`/<daemon revision>/wrkq-<os>-<arch>`
  for **any** staged platform: 200 `application/octet-stream` with `X-Wrkq-Revision: <40-hex>`. A selector outside
  `^[a-z0-9]+$` (`Darwin`), a missing one, or an unstaged platform (`plan9`) is 404 `{"code":"client_unavailable"}`;
  no token 401, POST 405. `just install` stages darwin/arm64 and linux/amd64 per revision (newest 5 kept). The route's
  request-log lines carry `node` (the token's node id). Driven 2026-11-30, T-14888: both platforms, bytes equal to the
  staged file. Feature 10 drives the client side (`wrkq self-update`).
- **Health.** `wrkq server health --addr H:P` reads `/v1/health` with the caller's token. A node-token daemon
  answers 401 to an unauthenticated health read. With a wrong token, `server health` still exits 0 and prints
  `{"auth":"unauthorized","status":"ok"}` plus a stderr notice that the daemon rejected the caller's token, so
  check `auth`, not the exit code. `wrkq server status` reports this node's launchd job and pid
  file, plus `binaryStale`. Every response carries `X-Wrkqd-Instance` (above).
- **Request log.** `wrkqd` writes one JSON line per HTTP request on **stdout**
  (`internal/wrkqd/request_log.go`, a01fa92..e36728f): `{level, component: "http", event: "http.request",
  data: {method, path, route, listener, client, caller, status, durationMs, remote, op?, suppressed?, code?, message?, node?}, ts}`,
  plus one `http.listen` line per listener at startup (`inherited:"true"` after a SIGHUP handoff) and, from component
  `daemon`, `daemon.handoff.begin`/`daemon.handoff.exec`. `node` appears only on `/v1/client/wrkq` lines. `client` is the User-Agent's leading `<name>/<version>`
  (`unknown` without one). Every wrkq binary, and the stdio bridge that `@wrkq/client` spawns, sends
  `wrkq/<version>`, so the caller's `rpc.initialize` `clientInfo` never reaches the log. `caller` (fef364a, T-12517)
  names the seat instead: the `X-Praesidium-Caller` header beats the frame's `caller` member, and a client fills them
  from `PRAESIDIUM_CALLER`, then `ASP_HANDLE` (a seat logs `clod@wrkq:T-12762`), then `unknown`; `@wrkq/client`'s
  `componentName` sets it too. An invalid value logs `unknown` and is still served. A `/v1/rpc` line names
  its JSON-RPC method as `op`. A frame that fails inside HTTP 200 logs `warn` with the JSON-RPC `code` and
  `message`, except one whose caller hung up: that logs `info` with `message: "caller cancelled"` and no `code`
  (dc2c881, T-12764; driven 2026-11-16, T-13642). A non-2xx logs `warn` (`error` at 5xx) with the body's message (`unauthorized` for a 401).
  Successful polls (`rpc.initialize`, `wrkq.envelope.pendingView`, monitor, timeline, history and `wrkf.watch.*`
  views) log at most once per `-poll-sample-window` (default 1m) per client, caller, remote and op, and the next
  admitted line carries `suppressed: N`. `wrkq.commit.wait` is not sampled: every parked wait logs one line, at its
  end (`durationMs` up to the wait). Diagnostics stay on stderr. On mini, launchd sends stdout to
  `var/logs/wrkq/wrkqd.log` and stderr to `var/logs/wrkq/wrkqd.err.log`. Driven 2026-10-26, T-11873.
- **Locator and auth precedence.** CLI flags, then env, then `./.env.local`, then `~/praesidium/.env.local`,
  then `~/.config/wrkq/config.yaml`. A client with no token is refused with a message naming both token inputs.
  An unreachable locator is refused with "nothing reached the daemon, so retrying is safe" and the
  `server health` command to run next.
- **Migrate.** `wrkqadm migrate` refuses a serving store (`MIGRATION_DATABASE_SERVING`, naming the pid and the
  offline procedure). Its `lsof` and `launchctl` probes allow 30 s under host load (c895f14, source-only).
  `migrate --status` and `--dry-run` use read-only connections and work while the daemon serves.
- **Doctor.** `wrkqadm doctor [--json] [--fix]` checks the file, WAL, foreign keys, integrity, schema, root,
  orphans, duplicate slugs, sequence drift, the attachment dir and the counts. `--fix --json` emits only JSON
  and reports the post-repair checks (2026-10-26, T-11953 `01-store-daemon/drive.txt`).
- **whoami.** `wrkq whoami --json` shows the locator, the mode, the principal and the scope the caller resolves.
- **Profile.** `WRKQ_PROFILE=1 <any client verb>` adds a wall-time breakdown on stderr after the verb's own output:
  one row per wrkqd round trip (`connect`, `send`, `wait`, `read`, `total`, response bytes), then process start,
  round-trip total and client-side time. Stdout is unchanged. Against a local `--db` path it reports 0 RPC calls.
- **Offline admin.** These run against the store **file** (`--db <path>`), never over `rpc://`, and are safe on a
  serving scratch store. `wrkqadm config doctor` prints the effective DB, attachment dir, project root and
  principal, with the source of each. `wrkqadm db snapshot --out F [--json]` takes an online-backup copy.
  `wrkqadm state export --out F` writes the canonical task-ledger JSON snapshot (containers, tasks, comments,
  promises, links; not rooms, handoffs, workflows, events or `ext` rows; a workstream's `covers` exports as null,
  product task T-12717, reproduced 2026-11-09 T-12762; a workstream row exports under its `W-` id and the export
  still verifies canonical, 2026-11-16 T-13642), and `state verify F` checks the file is
  byte-identical to the canonical encoding of its content: a `state export --no-canonical` file or a `jq -S`
  reformat fails `✗ snapshot is not canonical: difference at byte N`, exit 4 (8bc0075; before it, every
  parseable file passed). `wrkqadm patch create --from S0 --to S1 --out P`, `patch summarize --patch P` and
  `patch validate --base S0 --patch P` diff two snapshots as RFC 6902. `patch rebase --old-base S0 --new-base S3
  --patch P --out P2 --json` writes only the `--out` file: it replays P's own changes onto the new base and
  renumbers clashing friendly ids (`code_rewrites`), so it never emits `remove` ops for what the new base gained
  (23f102a; driven 2026-11-02, T-12309: `removes: 0`, and P2 validates against S3). `patch apply` and
  `state import` write the store, so a verification drive doesn't run them.

## How to get to it

- Scratch: `wv up --name <task>` (it runs `wrkqadm init` and `wrkqd` for you), then `eval "$(wv env <name>)"`.
  The state root is `$WV_STATE`: `wrkq.db`, `wrkqd.log`, `hooks.json`, `node-tokens`, `token`, `token-wv2`.
  `wv up` sends the daemon's stdout and stderr both to `wrkqd.log`, so the request log's JSON lines are
  interleaved with plain stderr diagnostics. Read it with `jq -R -c 'fromjson? | ...'`.
- Live, read only: `wrkq whoami`, `wrkq server health --addr mini:7171`, and an `rpc.initialize` frame through
  `wrkq rpc --stdio` (feature 10). Its `server.revision` is the canonical daemon's build.

## Driving it

```bash
wv up --name <task> && eval "$(wv env <task>)"
~/.local/bin/wrkq version --json | jq -c '{version,commit,build_date}'
curl -sS -o /dev/null -w '%{http_code}\n' "http://127.0.0.1:${WRKQ_DB##*:}/v1/health"   # 401
~/.local/bin/wrkq server health --addr "127.0.0.1:${WRKQ_DB##*:}"                                    # {"status":"ok"}
WRKQD_TOKEN_FILE=/dev/null ~/.local/bin/wrkq projects                                                # 401 refusal naming the token inputs
WRKQ_DB=rpc://127.0.0.1:1 ~/.local/bin/wrkq projects                                                 # unreachable, "retrying is safe"
~/.local/bin/wrkq whoami --json
wrkqadm --db "$WV_STATE/wrkq.db" doctor --json | jq -c '[.checks[] | select(.status!="ok")]'
wrkqadm --db "$WV_STATE/wrkq.db" migrate --status | tail -3
wrkqadm --db "$WV_STATE/wrkq.db" migrate        # refused: MIGRATION_DATABASE_SERVING
```

Then the additions (offline admin reads run on the scratch store file):

```bash
WRKQD_TOKEN=wv-bogus WRKQD_TOKEN_FILE= ~/.local/bin/wrkq server health --addr "127.0.0.1:${WRKQ_DB##*:}"   # auth: unauthorized, exit 0
WRKQ_PROFILE=1 ~/.local/bin/wrkq projects --json >/dev/null                                           # breakdown on stderr
D="--db $WV_STATE/wrkq.db"
wrkqadm $D config doctor
wrkqadm $D db snapshot --out "$WV_STATE/snap0.db" --json
wrkqadm $D state export --out "$WV_STATE/s0.json" && wrkqadm $D state verify "$WV_STATE/s0.json"
# ...after feature 2 has written tasks:
wrkqadm $D state export --out "$WV_STATE/s1.json"
wrkqadm $D patch create --from "$WV_STATE/s0.json" --to "$WV_STATE/s1.json" --out "$WV_STATE/p01.json" --json
wrkqadm $D patch summarize --patch "$WV_STATE/p01.json" && wrkqadm $D patch validate --base "$WV_STATE/s0.json" --patch "$WV_STATE/p01.json"
wrkqadm $D state export --no-canonical --out "$WV_STATE/s2nc.json"; wrkqadm $D state verify "$WV_STATE/s2nc.json"   # not canonical, exit 4
wrkqadm $D state export --out "$WV_STATE/s3.json"
wrkqadm $D patch rebase --old-base "$WV_STATE/s0.json" --new-base "$WV_STATE/s3.json" --patch "$WV_STATE/p01.json" \
  --out "$WV_STATE/p01-rebased.json" --json | jq -c '{ops,adds,replaces,removes}'                                 # removes 0
wrkqadm $D patch validate --base "$WV_STATE/s3.json" --patch "$WV_STATE/p01-rebased.json"
```

The request log, after the other features have driven traffic:

```bash
L="$WV_STATE/wrkqd.log"
jq -R -c 'fromjson? | select(.event=="http.listen")' "$L"
jq -R -c 'fromjson? | select(.event=="http.request") | .data.client' "$L" | sort | uniq -c      # wrkq/<version>, curl/<v>
jq -R -c 'fromjson? | select(.level!="info") | .data | {route,status,op,code,message}' "$L"     # rpc errors as warn
jq -R -c 'fromjson? | select(.data.suppressed) | {op: .data.op, suppressed: .data.suppressed}' "$L"
curl -sS -o /dev/null -A "" -H "Authorization: Bearer $(cat "$WRKQD_TOKEN_FILE")" "http://127.0.0.1:${WRKQ_DB##*:}/v1/nope"
tail -1 "$L" | jq -c '.data | {client, route, status}'                                          # unknown, unmatched, 404
```

Never migrate, restart (`wrkq server restart` included: it HUPs this node's launchd job) or bootout the canonical
daemon in a verification drive. `kill -HUP $(cat $WV_STATE/pid)` drives the handoff on a scratch.

## Gotchas

- Use `wrkq agent-context --json` to inspect the resolved seat and database. `wrkq agent-info` prints the embedded guide. All five CLIs offer `completion bash`.
  Driven 2026-12-28, T-17843.

- **The wrong-token health probe needs a one-line token.** `WRKQD_TOKEN_FILE=$WV_STATE/node-tokens` sends the
  whole two-line file and fails client-side (`invalid header field value for "Authorization"`, exit 1) before the
  daemon sees it. Use `WRKQD_TOKEN=wv-bogus WRKQD_TOKEN_FILE=` (2026-10-20, T-11374 `01-store-daemon/drive.txt`).
- **`wrkqadm` file verbs refuse the `wv env` locator.** With `WRKQ_DB=rpc://...` exported, even
  `wrkqadm state verify F` (a file check) refuses `remote database locator ... is not valid for this local command`.
  Pass `--db "$WV_STATE/wrkq.db"` to every `wrkqadm` verb (2026-10-20, T-11374).
- **`wrkqadm config doctor` misreports the principal.** In a seat it says `Principal: (not set) ... ✗ Not
  configured` although `wrkq whoami` resolves one from the seat scope, and `WRKQ_PRINCIPAL_REF` beats `--as`.
  Read the principal from `wrkq whoami`. Product task T-11431 (2026-10-20, T-11374 `01-store-daemon/drive.txt`; still
  reproduces at 401c525, 2026-11-09 replay 01 #13).
- Doctor's `sequence_drift` checks `event_log` against its own AUTOINCREMENT row in `sqlite_sequence`
  (named `event_log`). Before T-10327 it read the dead `event_seq` row and flagged every store with an event.
- Doctor's `attach_dir_exists` needs `WRKQ_ATTACH_DIR` (or `attach_dir` in config) on the **caller's** side.
  `wv env` exports it. Without it, a correct store reports an error row, and `doctor --json` still exits 0, so
  read the rows (2026-10-05, T-10349 `01-store-daemon/drive.txt`).
- A malformed `X-Wrkq-Principal-Ref` header on `/v1/rpc` is refused `WRKQ_VALIDATION` ("principal attribution
  only supports agent identities"). The CLI validates the flag first, so prove the server side with `curl`.
- **`X-Wrkq-Scope-Ref` (b72248e).** A scope header without a project (`agent:probe`) is refused `WRKQ_VALIDATION`
  "caller scope must include a project"; a valid one is stamped on the write (`created_by_scope_ref:
  probe@wv-<name>`, handle form). Only `wrkq rpc --stdio`, `wrkq ext`, wrkc and `@wrkq/client`/`pkg/client` send it,
  so a plain `wrkq touch` from a seat leaves `created_by_scope_ref` null (2026-11-09, T-12762). Since a4481f1
  (T-12975) the header goes through the session-ref parser: a canonical `agent:<id>:project:<p>/lane:<l>` is admitted
  and stamped without the lane, while a handle with a lane (`probe@wv-<name>/lane:main`) and an empty lane
  (`.../lane:`) are refused `WRKQ_VALIDATION "invalid sessionRef: ..."` (2026-11-16, T-13642 drift).
- **A `-32603` in the request log is not always a daemon fault.** The cancelled-wait false `-32603` is gone since
  dc2c881 (T-12764), and the typed ext, meta, covers and workstream refusals log as `-32602` since 203fe16. A
  transition on a closed instance logs `-32011` since b6b6186 (feature 8). A full pass now leaves **no** `-32603` line in the
  scratch log (2026-12-14, T-16549 `10-rpc-client/drive.txt`), so treat one as new.
- In an agent seat an unattributed write doesn't reach the "principalRef is required" refusal: the CLI resolves
  the principal from `ASP_AGENT_ID`/`AGENT_ACTOR` even with `WRKQ_PRINCIPAL_REF`, `HRC_SESSION_REF` and
  `AGENT_SCOPE_REF` unset (T-10349).
- `wrkqd` won't start without a hook catalog:
  `failed to initialize workrpc registry: hook catalog configuration is required`. The canonical job sets
  `WRKF_HOOK_CATALOG`. A hand-started daemon has to set it too.
- `wrkq server status` describes **this node's** launchd job and pid file, not the daemon your locator names.
  On a client node (max3) it says `running: false` while mini serves normally. Use `server health --addr`.
- A copy of the canonical store carries its webhook URLs. A daemon serving that copy posts to live ACP/Discord.
  Use `wv up` (a fresh store), or clear `webhook_urls` before you serve a copy.

## Proven when

On a fresh `wv up`, health is ok with the token and 401 without it, a tokenless client gets the token refusal,
a dead locator gets the "retrying is safe" refusal, `whoami` names the scratch locator, doctor reports every row
ok, `migrate --status` lists every migration as applied (000076_project_short last at 161d208), and `migrate` refuses
the serving store. `WRKQ_PROFILE=1` prints the breakdown, the snapshot, `state verify` and `patch validate`
reads succeed on the scratch file, `state verify` refuses a `--no-canonical` export (exit 4), and `patch rebase`
emits no `remove` ops. The daemon log has an `http.listen` line and one `http.request` line per request
with `client: wrkq/<installed version>`, a `caller` and an `op`, the refusals as `warn` lines with their code and
message, and sampled polls with a `suppressed` count. `commit.wait` answers a fresh acquire `changed:true`, a
current token `changed:false` after the 1 s clamp, and wakes within about 1 s of a write; on SIGTERM parked waits
answer `changed:false` with their own token and the daemon exits well under 1 s; on SIGHUP the same pid serves a new
instance with no refused request; `/v1/client/wrkq` serves the staged client and refuses bad selectors; a bare HTTP
business call needs no initialize. On the canonical daemon, read only:
health is ok and `rpc.initialize` names a revision.

Driven 2026-12-21 on wv `t-17074` (T-17074 upkeep) with installed c895f14: `var/wrkq-artifacts/T-17074/01-store-daemon/drive.txt`,
`evidence/t-17074/` and `evidence/t-17074-hup/` (SIGHUP: same pid, 60/60 health reads 200; HTTP `rpc.shutdown`/`rpc.exit`
refused `-32602 WRKQ_VALIDATION` while daemon stays healthy), live reads in `live/reads.txt` (canonical mini serves
8475809, hash `sha256:e5418b42...`, 200 methods, same hash as installed c895f14). Every feature's drive.txt starts with
a replay of T-16549's drives (each entry after a `NOTE replay T-16549 ...` line), diffed in `replay/compare.txt`, triaged
in `replay/triage.md`, then W52 drift drives after `NOTE drift T-17074` / `NOTE drift-b T-17074` lines.

Verified 2026-12-28 on installed `73e108d`. See `var/wrkq-artifacts/T-17843/`
under `01-store-daemon/drive.txt` and `redrive/01-store-daemon/drive.txt`.
