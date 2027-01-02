# 10. RPC and @wrkq/client

wrkq and wrkf share one JSON-RPC protocol (`protocolVersion` `2026-06-30`, pinned by `protocolSchemaHash`;
`sha256:961682b476da48ec...` since `wrkq.ext.listView` took `order` (T-16121); `sha256:e5418b422198ca72...` from
8475809 (`wrkq.comment.update`); it was `sha256:8bad5cda395c7005...` since
1af571d, after six moves since `ec61561e` for typed codes, workstream coverage and reads, and container detail;
`sha256:ec61561e0e7994d0...` since cb84f74 added `wrkq.project.setShort` and `short` (T-14699); `sha256:3f36f085...`
from c0e607e (`failureDetail`/`dischargedBy` on `WrkqEnvelope`, T-13013); it was
`sha256:7ef5b72a...` since `wrkq.commit.wait` and the `ext` methods (6c0582b..b3339db), `sha256:c79874ef...` from
5fbf10c and `sha256:3d3ffa73...` from 95b3340).
`wrkq rpc --stdio` and `wrkf rpc --stdio` serve it over stdin and stdout, either against a local store
(`--db path`) or bridged to a daemon (`rpc://`). `@wrkq/client` is the Bun TypeScript client. It spawns that
stdio server and exposes `client.wrkq.*` and `client.wrkf.*`. Every CLI also rides the same protocol. Code:
`internal/workrpc/` (catalog, codec, errors), `internal/rpccli/rpc.go`, and `packages/client/`
(`src/client.ts`, `src/stdio-transport.ts`, `src/wrkq/`, `src/wrkf/`). Contract: `docs/wrkf-rpc.md`; client usage: `packages/client/README.md`.

## Sub-features

- **Initialize.** `rpc.initialize {protocolVersion, client}` returns `protocolVersion`, `protocolSchemaHash`,
  `capabilities`, `database`, `methods` and `server {name, version, revision, pid, entrypoint}`. A missing or
  wrong `protocolVersion` is refused `-32602 invalid protocolVersion` (`data.code` reads `WRKF_VALIDATION` even
  on `wrkq rpc`), and `error.data` carries `expected`, `serverProtocolSchemaHash` and `serverRevision`.
- **Methods.** `wrkq.task.create|show|update|list`, `wrkq.workflow.*`, `wrkq.projectEvent.post`, `wrkf.*` and
  more. An unknown method fails with JSON-RPC `-32601 method not found`. Domain errors carry
  `error.data.code` (`WRKQ_VALIDATION`, `WRKQ_CONFLICT`, ...) and `retryable`. An unknown param key is refused
  `-32602 invalid params: unknown field "tsak" for wrkq.task.show`, with `data.field`, so a misspelled selector
  no longer slips through. `wrkq rpc` without `--stdio` is refused. The catalog has 200 methods (199 before 8475809
  added `wrkq.comment.update`; 191 before the eight workstream ones, feature 2), among them
  `wrkq.commit.wait` (feature 1), `wrkq.comment.update` (feature 3) and `wrkq.ext.put|show|listView|delete` (feature 2); new codes include
  `WRKQ_EXT_INVALID`, `WRKQ_EXT_QUOTA`, `WRKQ_META_KEY_RESERVED`, `WRKQ_COVERS_REQUIRES_WORKSTREAM` and
  `WRKQ_WORKSTREAM_NOT_CLAIMABLE`. These, `WRKQ_EXT_QUOTA` and `WRKQ_WORKSTREAM_KIND_FIXED` ride on JSON-RPC `-32602`
  with `retryable:false` since 203fe16 (`-32603` before it). Branch on `error.data.code` (driven 2026-12-07, T-15949). A raw
  `wrkq.task.create {kind:"workstream"}` returns a `W-` id, and `wrkq.task.show {task:"W-n"}` reads it. A string
  `timeoutMs` is a bare `-32602 invalid params` with no `data.field`.
- **Bootstrap views.** Three read-only, bounded, cross-owner pages with no CLI verb, for consumers that rebuild
  state (96051e4, 5fbf10c): `wrkq.promise.listView {states?, limit?, cursor?}` (default `["open"]`),
  `wrkq.envelope.listView {states?, ids?, limit?, cursor?}` (default `pending`/`presented`/`deferred` unless `ids`
  is given; never presents or acks) and `wrkq.workflow.instancesView {statuses?, tasks?, limit?, cursor?}` (default
  `open`/`active`/`waiting`). Each returns `{items, nextCursor?}`. `limit` is 1-500 (default 500), and 0 or 501 is
  refused `-32602` `WRKQ_VALIDATION` with `data.field: "limit"`. An unknown state or status is refused naming the
  valid ones (`instancesView` just says `invalid workflow status`), and a foreign or garbled cursor is
  `invalid cursor`. An empty `states`, `ids` or `tasks` array returns no items, not the default. The client
  exposes them as `client.wrkq.promise.listView`, `client.wrkq.envelope.listView` and
  `client.wrkq.workflow.instancesView`. Features 4, 6 and 8 say what each shows. Driven 2026-11-02, T-12309.
- **Idempotency.** `idempotencyKey` on create replays the same task. The replay returns the original response,
  so its `etag` can be stale. Read the current etag (`wrkq.task.show`) before a CAS update. `wrkq.task.update`
  replays the same way (a30b776, feature 2): the same frame returns its first result before any etag or claim
  check, and a changed request under the key is `WRKQ_CONFLICT`.
- **Caller attribution.** Each frame may carry a top-level `caller`; the stdio bridge fills it from
  `PRAESIDIUM_CALLER`, then `ASP_HANDLE`, and the client from `componentName`. It reaches wrkqd's request log as
  `data.caller` (feature 1): `PRAESIDIUM_CALLER=wvcaller`, a frame `"caller":"wvframe"` and
  `createClient({componentName:"wvclient"})` each logged their name. Over `rpc://` the bridge also forwards the seat
  scope as `X-Wrkq-Scope-Ref` when it matches the principal. Driven 2026-11-09, T-12762.
- **CAS.** `expectEtag` on update. A stale etag fails `WRKQ_CONFLICT`.
- **The client.** `createClient({command, dbLocator, principalRef, role, clientInfo})` takes `command` as the
  binary to spawn; pass the install path (`~/.local/bin/wrkq` or `~/.local/bin/wrkf`), since a bare name is a
  PATH lookup a prae seat cannot make (T-12652). It runs
  `rpc.initialize` before it resolves. An `rpc://` locator goes through `WRKQ_DB`, so the client never parses
  CLI output and never calls wrkqd HTTP itself. Errors are `WorkRpcError` with `domainCode` and `retryable`.
  `client.wrkq.commit.wait()` acquires (`changed:true`) and `commit.wait({since, timeoutMs:1000})` times out
  `changed:false` with the same token (published `0.1.0-dev.20261217081013`, driven 2026-12-21, T-17074, with
  `client.wrkq.task.createLinked`, `client.wrkq.workstream.linkTask|taskSummary`, and `client.wrkq.comment.update`).
  Over HTTP `/v1/rpc`, `rpc.shutdown` and `rpc.exit` are refused `-32602 WRKQ_VALIDATION` ("only available over stdio")
  without shutting down the shared server (2785a49; feature 1; driven 2026-12-21, T-17074).
- **Publishing.** A main-checkout `just install` on a producer node with a clean tracked tree (source read: `justfile`) publishes changed `@wrkq/client` inputs as a timestamped release to the node's
  Verdaccio (`npm view @wrkq/client dist-tags`). Consumers pin it. Only the **Go** client (every Go CLI over `rpc://`)
  refuses a server whose protocol hash differs (`pkg/client/transport.go#validateInitializeResult`): a staged 44ccf3b
  `wrkq` against 161d208 fails `incompatible with wrkqd (rpc protocol mismatch)`, naming both hashes, exit 1 (2026-12-07,
  T-15949). The TS client never
  compares: `createClient` only awaits `rpc.initialize` (`packages/client/src/client.ts#createClient`), so `0.1.0-dev.20261111054154`
  (pinned `7ef5b72a`) ran `client-drive.ts` clean against `3f36f085` (2026-11-23, T-14442) and against `ec61561e`
  (2026-11-30, T-14888) and `8bad5cda` (2026-12-14, T-16549). The server refuses
  only a wrong `protocolVersion`.
- **`wrkq self-update`** (914bc34, d528ae8; only the `wrkq` binary). `wrkq self-update` replaces the installed
  `~/.local/bin/wrkq` (resolved through `$HOME`) with the client the `rpc://` daemon serves at `/v1/client/wrkq`
  (feature 1) when the revisions differ, keeps the old one as `wrkq.bak` and prints `wrkq: self-updated
  ~/.local/bin/wrkq <old> -> <40-hex> to match wrkqd; previous kept as wrkq.bak` on stderr; at the same revision it says
  `already at <commit>`. Any other path is refused `self-update requires the installed ~/.local/bin/wrkq`, a local
  locator `self-update requires an rpc:// database locator`. Separately, with `client_self_update_endpoint: <host:port>`
  in `~/.config/wrkq/config.yaml` matching the locator, every `wrkq` verb (not `rpc`, `version`, `help`, `info`,
  `server`, ...) swaps and re-execs **only on a protocol-hash mismatch**; a same-hash daemon at another revision leaves it
  alone. `wrkq version --json` carries `protocol_schema_hash`. The Go clients wrkf, wrkc and wrkp still hard-fail on a
  mismatch (the Go error now names `install-thestill`). Driven 2026-11-30, T-14888 with `HOME=$WV_STATE/home` and a
  copy of the staged 914bc34 client (swap, `.bak`, already-at, both refusals, no swap on the same-hash auto path, 0
  route GETs). Driven 2026-12-07, T-15949: an opted-in 44ccf3b copy (another hash) ran `projects -1`, swapped itself to
  161d208, kept `wrkq.bak` and printed the list, exit 0. Copy an older client from `~/.local/share/wrkq/clients/`
  (newest 5 revisions) and compare `version --json` hashes to pick the path you want. On 2026-12-14 all five staged clients
  shared one hash, so T-16549 rebuilt 44ccf3b from git into `$SCRATCH` (its `replay/build-old.sh`) for the mismatch path.
  The swap takes `~/.local/bin/.wrkq-self-update.lock`: a 44a3b71 build waited out a held lock, then swapped (2026-12-14,
  T-16549).
- **Windows doesn't self-update.** `wrkq.exe self-update` is refused "self-update is not supported on windows; install
  from max3 with `just install-windows-client`", exit 1, with no lock file left. The Windows client didn't compile from
  self-update's arrival until 44a3b71 (`undefined: unix.Flock`; 2cce4ac still fails), so before a release run
  `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build ./cmd/wrkq ./cmd/wrkf`. Driven 2026-12-14, T-16549 (both builds and
  44a3b71 on `alphawin`); `wrkq.exe` on `alphawin` was verified read-only at c895f14 (`sha256:e5418b42...`) on 2026-12-21,
  T-17074. Source read: an opted-in Windows client skips the
  automatic path and fails on the hash mismatch.
- **Cancel is a no-op.** `rpc.initialize` advertises `capabilities.cancel: true`, but `$/cancelRequest` does
  nothing on the stdio server (`internal/workrpc/server.go#Server.dispatch`) and the `rpc://` bridge drops notifications
  (`internal/workrpc/remote_stdio.go#ServeRemoteStdio`): a 3 s `commit.wait` cancelled at once still answered `changed:false` after 3.0 s.
  See the transport behavior in `docs/wrkf-rpc.md#transport-and-initialization` and the capability in
  `internal/workrpc/lifecycle.go`.

## How to get to it

Run `eval "$(wv env <name>)"`. For raw frames, pipe JSON lines into `wrkq rpc --stdio`. For the client, install
the **published** package into a scratch dir **that has its own `package.json`**:
`mkdir "$WV_STATE/client" && cd "$WV_STATE/client" && echo '{"name":"wv-client","private":true}' > package.json && bun add @wrkq/client@latest`.
Copy `~/praesidium/wrkq/spaces/verify-wrkq/fixtures/client-drive.ts` there and run it with `bun --env-file=/dev/null`. Bun autoloads
`.env.local`, and that would swap the locator back to canonical.

Live, read only: one `rpc.initialize` frame against canonical names the serving revision.

## Driving it

```bash
INIT='{"jsonrpc":"2.0","id":1,"method":"rpc.initialize","params":{"protocolVersion":"2026-06-30","client":{"name":"wv","version":"0"}}}'
printf '%s\n' "$INIT" '{"jsonrpc":"2.0","id":2,"method":"wrkq.nope"}' \
  '{"jsonrpc":"2.0","id":3,"method":"wrkq.task.show","params":{"task":"T-00001"}}' \
  | ~/.local/bin/wrkq rpc --stdio | jq -c '{id, hash: .result.protocolSchemaHash, task: (.result.id // null), err: .error.code}'
printf '%s\n' "$INIT" '{"jsonrpc":"2.0","id":2,"method":"wrkq.task.create","params":{"title":"x","path":"wv-<name>/inbox/x"}}' \
  | ~/.local/bin/wrkq --principal-ref agent:clod rpc --stdio | jq -c '{id, by: .result.createdByPrincipalRef, err: .error.data.code}' # see Gotchas
cd "$WV_STATE/client" && bun --env-file=/dev/null run client-drive.ts
# {"created":{...,"by":"agent:clod"}} {"replay_same_id":true} {"stale_update_refused":"WRKQ_CONFLICT"} {"cas_update":{"priority":1,...}}
```

## Gotchas

- The published `@wrkq/client` version `0.1.0-dev.20261227082627` accepts `cleared_by_recipient`
  on `client.wrkq.envelope.ack` (feature 6, `packages/client/src/wrkq/collaboration.ts#WrkqEnvelopeAckParams`).
  The older `0.1.0-dev.20261111054154` still completes the CAS drive through the installed Go bridge.
  Driven 2026-12-28, T-17843.

- **T-12376 changes the protocol identity.** Replacing the conditional migrated-key
  refusal with `WRKQ_META_KEY_RESERVED` changes the error-code catalog fingerprint.
  Upgrade the canonical daemon before clients; keep the Go producer and published
  TypeScript client's protocol hash together. Task metadata admits only `workflow`
  and `_wrkq_archive_cascade`; use `wrkq.ext.put` for other owners' data.

- **`bun add` without a local `package.json` writes the `~/praesidium` workspace.** Bun walks up to the nearest
  `package.json`, which is the monorepo root. A bare `bun add @wrkq/client@latest` in `$WV_STATE/client` rewrote
  `~/praesidium/package.json` (`"latest"` became a pinned dev version), its `bun.lock` and the root `node_modules`.
  Create the scratch `package.json` first. If it already happened, put back only the `@wrkq/client` line
  (2026-10-05, T-10349 `10-rpc-client/drive.txt`).

- **The session principal is a default, not an override.** `wrkq --principal-ref agent:X rpc --stdio` (or
  `--as`) attributes a write that carries no `principalRef`/`actor` to `agent:X`, locally and over `rpc://`: the
  proxy sends it as the `X-Wrkq-Principal-Ref` header and wrkqd defaults from it (T-10328). A per-frame principal
  still wins. `--principal-ref` and `--as` naming different agents are refused before serving. The published
  client's session `principalRef` now attributes over `rpc://` too, with no per-call principal (T-10349).
  Against a wrkqd older than T-10328 the header is ignored and the write is refused
  `WRKQ_VALIDATION: principalRef is required`; if you see that over `rpc://`, check the serving revision
  before calling it a defect. A malformed header value is refused `WRKQ_VALIDATION`, never ignored.
- **The daemon's request log never names your `clientInfo`.** The client and a raw `wrkq rpc --stdio` both reach
  wrkqd through the stdio bridge, which sends `User-Agent: wrkq/<version>`. A frame initialized with
  `client: {name: "wvprobe"}` left no `wvprobe` in the log (2026-10-26, T-11873 `10-rpc-client/drive.txt`; replay
  identical 2026-11-09). Name a caller with `caller`/`componentName` instead (Sub-features).
- `dbPath` and `dbLocator` must not disagree, and the client refuses `actor` as a session option. Pass
  `principalRef`.
- The repo's `packages/client/dist` may not be what consumers run. Drive the published version and record it
  (`jq -r .version node_modules/@wrkq/client/package.json`).
- `internal/wrkqapi/task_update.go#API.TaskUpdate` resolves attribution before checking a stale `expectEtag`.
  The 2026-11-09 drive (T-12762) still got `WRKQ_CONFLICT` with `WRKQ_PRINCIPAL_REF`, `HRC_SESSION_REF`,
  `AGENT_SCOPE_REF` and `ASP_AGENT_ID` unset. The remaining seat environment could still supply a principal.

## Proven when

On the scratch, raw frames return the protocol hash, `-32601` for an unknown method and the task for
`task.show`, and the three bootstrap views page with a cursor and refuse a bad `limit`. The published client
creates a task attributed to your principal, replays the same id on the same
`idempotencyKey`, refuses a stale `expectEtag` with `WRKQ_CONFLICT`, and applies a correct CAS update (etag +1).
The published client's three view methods and `commit.wait` answer. `wrkq self-update` swaps a stale installed copy
to the daemon's revision and keeps `wrkq.bak`. Live: `rpc.initialize` names the canonical
revision and the same hash.

Driven 2026-12-21 on wv `t-17074` (T-17074 upkeep) with installed c895f14:
`var/wrkq-artifacts/T-17074/10-rpc-client/drive.txt`, published `@wrkq/client@0.1.0-dev.20261217081013` with
`spaces/verify-wrkq/fixtures/client-drive.ts` and the pass's `fixtures/client-views.ts`, `fixtures/client-workstream.ts`
and `fixtures/client-comment-update.ts`: the T-16549 replay (same-hash `self-update` from staged 8475809, old-hash
refusal and auto-update from staged 2cce4ac, `alphawin` read-only check at c895f14) plus `client.wrkq.comment.update`.
Live: `live/reads.txt` (canonical mini serves 8475809, hash `sha256:e5418b42...`, 200 methods, same hash as installed
c895f14).

Verified 2026-12-28 on installed `73e108d`. See `var/wrkq-artifacts/T-17843/`
under `10-rpc-client/drive.txt` and `redrive/10-rpc-client/drive.txt`.
