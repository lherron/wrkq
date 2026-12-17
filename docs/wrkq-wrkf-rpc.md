# wrkq/wrkf unified RPC protocol — machine contract

Status: maintained wire-contract reference

Protocol version: **2026-06-30**  
Companion: [wrkf recovery and client guide](docs/wrkf-rpc.md)
Implementation: `internal/workrpc`

Active architecture records and contracts take precedence over this reference;
see `wrkq.contract.wrkf-rpc`, `wrkq.rpc.remote-transport-locator`, and
`wrkq.wrkf-rpc.stdout-purity` under `architecture/`.

---

## 1. Transport

The stdio transport is **JSON-RPC 2.0** framed as **NDJSON** (newline-delimited JSON):

```
- One compact JSON object per line, terminated by exactly one '\n'
- stdout: JSON-RPC frames only (no log output, no human text)
- stderr: logs, hook output, diagnostics
- stdin: JSON-RPC request and notification frames
- Pretty-printing on stdout is forbidden
- Inbound frame max size: 8 MiB (default); over-limit frames return a
  structured validation error and leave the connection usable
- Request ids may be string or number; responses must preserve id exactly
- Null id is used for responses to notification-shaped requests and for
  error responses where the id cannot be determined
```

Remote locators (`rpc://host[:port]`, default port 7171) use authenticated HTTP
`POST /v1/rpc` carrying one JSON-RPC request/response object, not an NDJSON
stream. The stdio entrypoints bridge remote locators to that endpoint; local
SQLite serving requires a `wrkq_local` build. Portable builds refuse local
locators before opening a database. Transport selection lives in `pkg/client`
and `internal/rpccli/transport.go`.

HTTP callers may supply `X-Wrkq-Principal-Ref` as the default mutation
principal and `X-Wrkq-Scope-Ref` as the default mutation scope. The scope
header accepts a full agent ScopeRef or scope handle with a project; runtime
lane suffixes are discarded and the scope is stored in collaboration handle
form (for example `cody@wrkq:primary`). Malformed headers return
`WRKQ_VALIDATION`. Explicit method scope parameters on task updates and comment
creation take precedence and retain their existing normalization; otherwise
the header scope must match the effective caller principal. An absent scope
header preserves principal-only attribution, and task requester attribution
remains independent of creator attribution. These headers are caller assertions,
not authenticated agent identity (`wrkq.attribution.caller-asserted`), and are
outside the protocol schema hash.

Request logging attribution uses the optional top-level `caller` envelope field
and, over HTTP, `X-Praesidium-Caller` (the header takes precedence when present).
Values match `[A-Za-z0-9._:@/+-]{1,128}`; absent, invalid and non-string values log
as `unknown` without refusing the request. Every wrkqd request line includes
`data.caller`; quiet-poll sampling groups by client, caller, remote and op.
This transport metadata is outside the method DTO catalog and protocol schema
hash. Older servers ignore the envelope field, and older clients remain valid.

Go transports resolve the caller once per connection from `Profile.ComponentName`,
then `PRAESIDIUM_CALLER`, then `ASP_HANDLE`, then `tty` when stdin is a terminal
or `unknown`. The typed Go client exposes `WithComponentName` for remote calls.
`@wrkq/client` uses `createClient({componentName})` and the same order with its
merged process/child environment. The stdio bridge preserves an explicit frame
caller and supplies its resolved caller when absent. Named components also pass
their name in the child environment; wrkq binaries have no component name and
preserve inherited hints. Attribution is independent of principal/scope authority
and preserves `wrkq.attribution.caller-asserted` and `wrkq.wrkf-rpc.stdout-purity`.

Both entrypoints produce identical stdio behavior:

```
wrkq rpc --stdio
wrkf rpc --stdio
```

---

### Bounded commit wake hint

`wrkq.commit.wait {since?: string, timeoutMs?: int}` returns
`{token: string, changed: bool}`. The opaque token combines a server incarnation
with an in-memory commit sequence; it is never a durable cursor. Missing, stale,
or foreign-incarnation tokens return immediately with `changed: true`. A current
token parks until an event-logging commit or the timeout (default 25,000 ms,
clamped to 1,000–30,000 ms). Timeout and capacity refusal return the input token
with `changed: false`. At most 512 requests park; excess requests return at once.

Waiters hold no database connection or transaction and cancel on request context
cancellation. The existing post-commit broadcaster covers `event_log`,
`project_events`, and `workflow_events` commits in this process; parked-waiter
notifications coalesce to at most one per 100 ms. External-process writes and
time-based materialization are discovered at the caller's next bounded read.
HTTP responses and remote stdio forwarding allow 35 seconds, above the maximum
wait. The normal 20-second database-read deadline does not apply to this wait.

Take the token **before** reading the existing bounded view, then wait with that
token and repeat. A commit crossing the read advances the sequence synchronously,
so the next wait returns immediately even before a coalesced notification flushes.
Durable view cursors remain authoritative across restarts. This is the sole
bounded-wait exception in `wrkq.wrkf-rpc.bounded-polling-streaming` (ADR 0004),
with no subscription, event payload, filter, or retained per-client state.

The Go client exposes `Client.CommitWait(CommitWaitParams)` and the TypeScript
facade exposes `client.wrkq.commit.wait({ since?, timeoutMs? })`, returning the
wire `{ token, changed }` unchanged. `since` is opaque and must not be parsed or
used as a view cursor. Omitting the params acquires the initial token.

The Go CLI/SDK loops (`monitor watch|wait`, raw history follow, `wrkc say --wait`,
`RoomService.Say` with Wait, and `wrkf watch`) acquire a token before their first
view read. They drain available bounded pages, then wait with `timeoutMs` bounded
by 25 seconds and their own nearest timeout/stall clock. A short HTTP request
context enforces clocks below the server's one-second minimum. The caller still
renders exactly its existing terminal record and exit code. Capacity refusal
backs off one condition-poll interval; it does not introduce an old-server
fallback. `wrkf watch --poll-interval` remains accepted and validated for command
compatibility, while commits now drive the loop.

Adding the operation changes the exact protocol schema hash and requires the
coordinated producer/Go-client cutover described in the approved D1 spec.

---

## 2. Ownership boundary

**`wrkq.*` owns task records and all direct task mutation.**

`wrkq.*` methods may:
- Create, show, list, update, acknowledge, delete, or restore tasks
- Add, list, show, or remove comments, attachments, and relations
- Attach a workflow to a task (`wrkq.workflow.attach`)
- Query the workflow instance or complete generation history attached to a task
  (`wrkq.workflow.inspect`, `wrkq.workflow.instances`,
  `wrkq.workflow.timeline`, `wrkq.workflow.refresh`)

**`wrkf.*` owns workflow templates, instances, evidence, obligations, checks,
transitions, runs, and effects.**

`wrkf.*` methods may:
- Accept a `task` selector to resolve the attached workflow instance
- Produce side effects on the wrkq task projection as a consequence of a
  committed workflow state transition (internal transition side effect only)

`wrkf.*` methods must **never** expose direct task mutation. The following are
explicitly forbidden in the public RPC registry:

```
wrkf.task.create
wrkf.task.update
wrkf.task.setState
wrkf.task.comment.add
wrkf.task.attachment.add
wrkf.task.relation.add
wrkf.task.syncMeta
wrkf.task.attach
wrkf.task.inspect
wrkf.task.timeline
wrkf.task.refresh
wrkf.workflow.attach
```

---

## 3. Entrypoint equivalence

`wrkq rpc --stdio` and `wrkf rpc --stdio` must expose **identical** protocol
behavior:

```
- same protocolVersion (2026-06-30)
- same protocolSchemaHash
- same capabilities object
- same method catalog
- same DTO JSON field names
- same error shapes and data.code values
- same stdout/stderr discipline
- same behavior for every method
```

The only permitted difference is the diagnostic-only `server.entrypoint` field
in the `rpc.initialize` response:

```json
{
  "server": {
    "name": "wrkq-wrkf-rpc",
    "version": "0.1.0",
    "revision": "0123456789abcdef0123456789abcdef01234567",
    "pid": 12345,
    "entrypoint": "wrkq"
  }
}
```

`wrkf rpc --stdio` may set `entrypoint: "wrkf"`. No other behavior may differ.

### protocolSchemaHash vs database.migrationHash

`rpc.initialize` returns two distinct hashes:

| Field | Meaning |
|---|---|
| `protocolSchemaHash` | SHA-256 of the protocol version, canonical method catalog, error-code catalog, DTO catalog names, and reflected DTO exported-field / JSON-tag shape. Identical across entrypoints and across DB instances. Changes only when the RPC protocol itself changes. |
| `database.migrationHash` | SHA-256 of the applied DB migration set. Specific to the running DB instance. |

Clients use `protocolSchemaHash` to verify they are talking to a compatible
server version. Clients use `database.migrationHash` for DB-level diagnostics.
DTO shape hashing covers the Go DTO types registered in `dtoCatalog`, including
nested wrkq/wrkf DTO structs reachable through catalog entries; adding or
removing an exported DTO field, or changing a JSON tag, is a protocol contract
change.

---

## 4. Lifecycle methods

Lifecycle control is scoped under `rpc.*` (not `wrkf.*`):

```
rpc.initialize
rpc.shutdown
rpc.exit
$/cancelRequest
```

`rpc.initialize` must be the first call. On the local stdio server, business
methods called before initialization return a structured validation error
(`WRKQ_VALIDATION`). wrkqd does not refuse them, and neither does the remote
stdio bridge, which forwards to it: every HTTP client shares one dispatcher, so
a process-wide flag enforced nothing per client and refused long-lived clients
after each restart. Clients still initialize first to verify the protocol
version, schema hash and surface.

The stdio server accepts `$/cancelRequest` as a no-op. The remote stdio bridge
drops the notification. HTTP request-context cancellation is a separate
mechanism.

### rpc.initialize

Params:

```json
{
  "protocolVersion": "2026-06-30",
  "client": { "name": "@wrkq/client", "version": "0.1.0" }
}
```

Result:

```json
{
  "protocolVersion": "2026-06-30",
  "protocolSchemaHash": "sha256:<hex64>",
  "server": {
    "name": "wrkq-wrkf-rpc",
    "version": "0.1.0",
    "revision": "0123456789abcdef0123456789abcdef01234567",
    "pid": 12345,
    "entrypoint": "wrkq"
  },
  "database": {
    "path": "/absolute/path/to/wrkq.db",
    "migrationHash": "sha256:<hex64>"
  },
  "capabilities": {
    "cancel": true,
    "wrkq": true,
    "wrkf": true,
    "effectClaimLease": true,
    "runExternalBinding": true
  },
  "methods": [
    "rpc.initialize",
    "wrkq.task.create",
    "wrkq.workflow.attach",
    "..."
  ]
}
```

`capabilities.cancel: true` indicates that the protocol recognizes
`$/cancelRequest`. The current stdio handler performs no cancellation.

`server.revision` is diagnostic build provenance, not a compatibility
authority. A stamped `wrkqd` reports its full Git revision and retains the
dirty-bearing build string in `server.version`; unstamped development servers
report `revision: "unknown"`. Clients continue to fail closed on
`protocolVersion`, `protocolSchemaHash`, required methods, and capabilities.
When the requested `protocolVersion` differs, `rpc.initialize` returns a
validation error whose data includes `expected` (the server protocol), `actual`
(the client protocol), `serverProtocolSchemaHash`, and `serverRevision` (the
full revision, or `"unknown"` for an unstamped build). Version- and
schema-mismatch diagnostics name both protocol versions and schema hashes plus
the wrkqd revision. Operators should update the affected host's wrkq checkout
to at least that wrkqd revision and run `just install`. If the host is
deliberately ahead of the canonical wrkqd, redeploy wrkqd from the host's
revision instead; host binaries never lead wrkqd.

### rpc.shutdown / rpc.exit

`rpc.shutdown` marks the protocol session as shutting down, returns `{}`, and
refuses subsequent business requests. It does not stop the shared daemon or
provide an in-flight drain barrier. `rpc.exit` ends a stdio serving loop; it is
not a daemon lifecycle command. See `internal/workrpc/server.go`.

---

## 5. Error contract

All errors use one JSON-RPC error envelope. `error.data.code` is the stable
machine-readable code. `error.message` is diagnostic text only.

```json
{
  "jsonrpc": "2.0",
  "id": "req_12",
  "error": {
    "code": -32009,
    "message": "workflow revision mismatch",
    "data": {
      "code": "WRKF_STALE_REVISION",
      "retryable": true,
      "instanceId": "wfi_...",
      "expectedRevision": 3,
      "actualRevision": 4
    }
  }
}
```

Every domain error must include:

```json
{ "code": "WRKQ_* or WRKF_*", "retryable": false }
```

### Error code table

| `data.code` | JSON-RPC code | Retryable | Meaning |
|---|---:|:---:|---|
| `WRKQ_NOT_FOUND` | -32004 | false | task/comment/attachment/container/relation not found |
| `WRKQ_VALIDATION` | -32602 | false | malformed wrkq params or invalid task mutation |
| `WRKQ_EXT_INVALID` | -32602 | false | invalid extension subject, key, body, or parameters |
| `WRKQ_EXT_QUOTA` | -32602 | false | extension count limit reached for the subject |
| `WRKQ_META_KEY_RESERVED` | -32602 | false | metadata key is outside wrkq-owned task metadata |
| `WRKQ_COVERS_REQUIRES_WORKSTREAM` | -32602 | false | only workstreams can specify covered subjects |
| `WRKQ_WORKSTREAM_NOT_CLAIMABLE` | -32602 | false | workstreams cannot be claimed |
| `WRKQ_WORKSTREAM_KIND_FIXED` | -32602 | false | a task cannot change between task and workstream kinds |
| `WRKQ_CONFLICT` | -32021 | true | task update conflict, stale etag, or conflicting unique constraint |
| `WRKQ_PERMISSION_DENIED` | -32022 | false | principal/scope cannot perform wrkq operation |
| `WRKQ_DB_MIGRATION_REQUIRED` | -32023 | false | DB schema behind required migration |
| `WRKQ_DB_BUSY` | -32024 | true | SQLite write contention that outlasted `busy_timeout`; `data.reason="sqlite_busy"`. Back off and retry the operation. |
| `WORKRPC_TIMEOUT` | -32034 | true | wrkqd cut a pure read off at its 20-second server deadline, or refused it at once because 16 earlier reads are still running past theirs; `data` carries `method`, `reason` (`read_deadline` or `abandoned_reads_saturated`) and `timeoutMs`. Writes are never bounded. Retry. Like `WRKQ_DB_BUSY`, it is outside the protocol schema hash. |
| `WRKQ_ALREADY_CLAIMED` | -32027 | false | task already has a holder; data names holder, scope, node, and generation |
| `WRKQ_WRONG_STATE` | -32028 | false | task state is not claimable |
| `WRKQ_CLAIM_SUPERSEDED` | -32029 | false | supplied claim tuple is stale; data names the current holder |
| `WRKQ_NODE_IDENTITY_REQUIRED` | -32030 | false | request did not authenticate as one configured node identity |
| `WRKQ_FORBIDDEN` | -32031 | false | caller crosses a resource ownership boundary |
| `WRKQ_CURSOR_INVALID` | -32032 | false | ledger incarnation changed; retire the cursor and start a new projection |
| `WRKQ_ALREADY_PRESENTED` | -32033 | false | operation refused because the envelope has already been presented |
| `WRKF_NOT_FOUND` | -32004 | false | workflow template/instance/effect/run/evidence not found |
| `WRKF_VALIDATION` | -32602 | false | malformed wrkf params, invalid template, bad protocol version |
| `WRKF_STALE_REVISION` | -32009 | true | transition `expectRevision` mismatch |
| `WRKF_TRANSITION_BLOCKED` | -32011 | false | blockers/guards/obligations/checks prevent transition |
| `WRKF_ROLE_DENIED` | -32012 | false | role cannot perform transition |
| `WRKF_IDEMPOTENCY_MISMATCH` | -32013 | false | same idempotency key with different request hash |
| `WRKF_LEASE_CONFLICT` | -32014 | true | effect ack/fail with wrong or expired lease, or action claim with an unacknowledged predecessor |
| `WRKF_EFFECT_NOT_DELIVERABLE` | -32015 | false | effect cannot be delivered in current state |
| `WRKF_HOOK_FAILED` | -32016 | context-dependent | hook/check execution failed |
| `WRKF_KIND_ROLE_DENIED` | -32018 | false | supplied role cannot produce evidence kind |
| `WRKF_LINKAGE_UNRESOLVED` | -32019 | false | declared evidence linkage did not resolve |
| `WRKF_LINKAGE_STALE` | -32020 | false | latest linkage points at superseded evidence |
| `WRKF_SUSPENSION_NOT_FOUND` | -32025 | false | no active suspension matches the supplied id (including already resolved) |
| `WRKF_SUSPENDED` | -32026 | false | instance has an active suspension; `data.suspension` carries that record |
| `WORKRPC_INTERNAL` | -32603 | false | unclassified internal error |

Standard JSON-RPC protocol errors (parse error, invalid request, method not
found) may omit `data.code`. Clients must classify those as protocol errors,
not domain errors.

An action claim refused for an unacknowledged predecessor carries
`data.predecessor` as the cataloged `WrkfActionClaimPredecessor` DTO:

```ts
interface WrkfActionClaimPredecessor {
  runId: string;
  owner?: string;
  claimedAt: string;
  heartbeatAt?: string;
  expiresAt?: string;
  settleStatus: string;
  settled: boolean;
  terminalResult?: string;
  sideEffectClasses: string[];
  externalRunRef?: string;
  workspaceRef?: string;
  evidenceWritten: WrkfActionClaimEvidenceRecord[];
}
```

`settled` is computed by the producer from the engine's terminal-run predicate.
Consumers must use it as the classification discriminator and retain
`settleStatus` only as the exact status value for diagnostics; they must not
maintain their own terminal-status enumeration.

The remote stdio bridge also reports upstream HTTP and transport failures as
protocol-level errors with no `data.code`. Its safe diagnostic data includes
`kind` (`authentication`, `authorization`, `http`, `transport`, or `protocol`),
`retryable`, and `httpStatus` when an HTTP response was received. Credentials
and upstream response bodies are never copied into the error envelope.

Structured validation data shape:

```json
{
  "code": "WRKQ_VALIDATION",
  "retryable": false,
  "field": "title",
  "message": "title is required",
  "expected": "non-empty string",
  "allowed": ["task", "bug", "spike"],
  "fix": { "title": "..." }
}
```

---

## 6. Method catalog

The sections below describe selected method families and their contracts; they
are not an exhaustive registry dump. The serving revision's `rpc.initialize`
`methods` result is the complete available catalog. `internal/workrpc/registry.go`
registers handlers; `catalog.go` and `schema.go` define the fingerprinted method
and DTO catalogs. Rooms/promises, role bindings, suspensions, and action-claim
operations also appear there and in the typed clients.

### 6.1 Protocol controls

```
rpc.initialize
rpc.shutdown
rpc.exit
$/cancelRequest
```

### 6.2 wrkq namespace

#### Envelope bootstrap read

`wrkq.envelope.listView { states?, ids?, limit?, cursor? }` returns
`{ items: WrkqEnvelope[], nextCursor? }`. It is a pure read with no principal
or expiry sweep; overdue envelopes retain their stored state. Items match
`wrkq.envelope.show`, including `presentedTo`. Without `ids`, states default
to `pending`, `presented`, and `deferred`; with `ids` (up to 500 EN- IDs or
UUIDs), all states are eligible unless `states` is supplied. Unknown IDs are
omitted; an empty selector array matches nothing. Unknown states and limits
outside 1..500 are `WRKQ_VALIDATION`. Limit defaults to 500. Pages use numeric
message sequence ascending and an opaque keyset cursor; `nextCursor` is
omitted on the last page. Room lookups are batched per page. This additive
surface follows invariant `wrkq.collaboration-ledger.authority`.

#### Promise and workflow instance bootstrap reads

`wrkq.promise.listView { states?, limit?, cursor? }` returns
`{ items: WrkqPromise[], nextCursor? }`. It reads every owner, defaults to
`states: ["open"]`, and accepts `open`, `resolved`, and `abandoned`. Items
match `wrkq.promise.show`; `ready` and `readyFor` are computed at read time.
The order is `(created_at, uuid)` ascending.

`wrkq.workflow.instancesView { statuses?, tasks?, limit?, cursor? }` returns
`{ items: Instance[], nextCursor? }`. Statuses default to `open`, `active`,
and `waiting`; `closed` is also accepted. Optional `tasks` selects up to 500
task selectors; an unresolved selector is `WRKQ_NOT_FOUND`. Items match
`wrkq.workflow.instances`, including suspension and lineage. The order is
`(created_at, id)` ascending; the existing per-task accessor retains its order.

Both methods are pure reads with no principal or writes. Empty filter arrays
match nothing. Limits default to 500 and must be 1..500; invalid limits,
states/statuses, or cursors return `WRKQ_VALIDATION`. Pages use opaque keyset
cursors with a limit+1 probe; `nextCursor` is omitted on the last page.
`@wrkq/client` exposes both methods under the matching wrkq namespaces.

#### Task methods

```
wrkq.task.create      [required]
wrkq.task.createLinked
wrkq.task.createFromWorkstream
wrkq.workstream.linkTask
wrkq.workstream.taskSummary
wrkq.workstream.taskGraph
wrkq.workstream.taskDone
wrkq.workstream.timelineKeys
wrkq.workstream.timelineRows
wrkq.task.show        [required]
wrkq.task.catView     [CLI compatibility projection — see note]
wrkq.task.lsView      [CLI compatibility list projection — see note]
wrkq.task.findListView [CLI compatibility list projection — see note]
wrkq.task.treeView    [CLI compatibility tree projection — see note]
wrkq.task.blockedView [CLI compatibility projection — see note]
wrkq.task.inboxView   [CLI compatibility list projection — see note]
wrkq.history.listView [CLI compatibility history read model — see note]
wrkq.history.tailView [CLI compatibility bounded raw tail — see monitor/watch note]
wrkq.monitor.eventsView [CLI compatibility bounded filtered event page — see monitor/watch note]
wrkq.monitor.stateView  [CLI compatibility --until condition snapshot — see monitor/watch note]
wrkq.task.list        [required]
wrkq.task.update      [required]
wrkq.task.claim       [required for cross-node coordinators]
wrkq.task.claimValidate [required for claim fencing]
wrkq.task.release     [required for claim lifecycle]
wrkq.task.acknowledge
wrkq.task.delete
wrkq.task.restore
wrkq.task.copy        [new mutation method — server-owned deep copy; see copy note]
```

> **Task claim authority.** `wrkq.task.claim { task, principalRef, scope,
> takeOver? }` atomically moves a claimable task to `in_progress` and records
> `{ claimedBy, claimedScope, claimedNode, claimedAt, claimGeneration }`,
> returning those fields plus a one-time `claimToken`. `claimedNode` is derived
> only from the authenticated per-node wrkqd bearer mapping; it is never a
> request parameter. A normal claim refuses with `WRKQ_ALREADY_CLAIMED` and the
> current holder/node; a non-claimable state refuses with `WRKQ_WRONG_STATE`.
> `takeOver` always increments the durable generation. `wrkq.task.claimValidate`
> compares principal, exact task scope, authenticated node, generation, and
> token; stale authority returns `WRKQ_CLAIM_SUPERSEDED` with the current holder.
> `wrkq.task.release` clears current holdership but deliberately preserves the
> monotonic generation; non-force release requires current token authority.
> The CLI owns takeover/force-release confirmation (`--yes` bypass), while the
> RPC methods remain explicitly noninteractive. Claims have no TTL or lease.
> Completion of a claimed task is guarded by the same tuple inside the task
> update transaction; append-only comments remain unrestricted.

> **`wrkq.task.copy`** is a NEW mutation method (T-05111, daedalus hrcchat#10196)
> backing `wrkq cp`. It is the server-owned ONE source-task copy envelope: source
> resolution, destination-container resolution, source `expectEtag` CAS, the
> create-or-overwrite decision, the task-row write, the attachment-metadata
> cascade, an optional SAME-STORE attachment-file copy (NOT byte-transfer over the
> protocol), a `task.copied` event, and a post-commit `created` webhook carrying a
> synthetic `source_uuid` change. The CLI owns multi-source fan-out, stdin
> sources, the `>5`-source prompt/abort/`--yes`, the dry-run plan,
> nullglob/continue-on-error/jobs, output rendering, project-root scoping, and
> `-r/--recursive` compatibility. Legacy parses `--recursive` but still resolves
> only source tasks; the mirror accepts and ignores it for task sources, while
> container sources continue to fail through task resolution.
> `WrkqTaskCopyParams{ source, destination, overwrite?, withAttachments?,
> shallow?, expectEtag?, actor?, idempotencyKey? }` → `WrkqTaskCopyResult{
> source_id, source_uuid, dest_id, dest_uuid, dest_path, attachments_copied?,
> with_files? }`. The result DTO keeps the LEGACY `copyResult` snake_case output
> keys (byte-parity for `wrkq cp` machine output). FILE-COPY SAFETY: the physical
> attachment-file copy is NOT inside the SQLite tx and is **not** claimed fully
> transactional — files are staged into a temp `.copy-*` under the destination
> task dir before commit; a staging failure rolls the DB tx back + cleans the
> temps (no RPC-visible partial durable state), and only after commit are the
> staged temps atomically renamed into place. `idempotencyKey` is mandatory-style
> (create-like under client fan-out → a retried copy must not duplicate the task).

> **`wrkq.task.lsView`** is a CLI compatibility list read model for `wrkq ls`,
> **not** canonical `wrkq.task.list`. The server owns mixed task/container
> listing, container rollup counts (recursive CTE), in-memory merge-sort by the
> requested sort field, and cursor pagination over the merged set — INCLUDING the
> multi-path merge (the per-path query runs the cursor's WHERE/LIMIT in SQL, then
> all paths' entries are merge-sorted and limit+1/next-cursor truncated over the
> COMBINED set, exactly as legacy `runLs`):
> `{ path?, paths?, sort?, reverse?, limit?, cursor?, type?, includeHidden? }` →
> `{ items: WrkqLsEntry[], next_cursor }`. `path` is the single-path form; `paths`
> is the multi-path form (the CLI sends `paths` when more than one path is given,
> `path` otherwise). When both are empty the view lists the top-level (root)
> containers. Rows are legacy-shaped (snake_case). `task_count`/`active_task_count`
> are container rollups using the same descendant-residency, non-deleted total,
> and `idea|draft|open|in_progress|blocked` active rules as
> `wrkq.container.taskCounts`. Cataloged + fingerprinted.
> The mirror `ls` command is command-parity-green across its FULL read surface:
> --json/--ndjson/--porcelain, table/human/yaml/tsv, --one/--nul, --type/--all/
> --sort/--reverse/--limit/--cursor, multi-path, and --recursive (a legacy no-op).

> **`wrkq.task.findListView`** is a CLI compatibility list read model for
> `wrkq find`, **not** canonical `wrkq.task.list`. The server owns recursive
> path-prefix matching (`path = ? OR path LIKE ?||'/%'`, or GLOB for `*` paths),
> all metadata filters (state/type/kind/slug-glob/labels/assignee/claimed-by/claimed-node/parent-task/
> requested-by/assigned-project/due-before/due-after/ack-pending/has-outcome), assignee
> normalization + parent-task selector→UUID resolution, cursor.Apply + limit+1 +
> sort-validation + BuildNextCursor over the filtered set, and the legacy
> mixed-type in-memory merge-sort:
> `{ paths?, type?, slugGlob?, state?, dueBefore?, dueAfter?, kind?, labels?, assignee?, claimedBy?, claimedNode?,
> parentTask?, requestedBy?, assignedProject?, causedBy?, ackPending?, hasOutcome?, sort?,
> reverse?, limit?, cursor? }` → `{ items: WrkqFindEntry[], next_cursor }`. Rows
> are legacy-shaped (snake_case `findResult`); each task row carries current
> `claimed_by`, `claimed_scope`, `claimed_node`, `claimed_at`, and monotonic
> `claim_generation` (plus `caused_by`)
> (array of friendly IDs) when non-empty. `causedBy` filters to tasks whose
> lineage contains that task ID; `hasOutcome` filters to task rows whose
> normalized nullable outcome is present. `labels` requires exact,
> case-sensitive membership in canonical `tasks.labels`; every distinct value
> must be present, duplicate values are idempotent, and a label-filtered find
> returns task rows only. The predicates are applied before cursor/limit
> pagination. PINNED PARITY QUIRKS the server
> reproduces exactly: (1) when NO `--type` is given (searchBoth) the cursor is
> IGNORED — pagination/limit run over the merged in-memory set with no
> cursor.Apply; only a single `type` (`t`|`p`) applies the cursor SQL-side; (2)
> empty result renders as `[]` (legacy inits `[]findResult{}`), distinct from
> `lsView`'s `null`; (3) findTasks/findContainers errors carry the
> `finding tasks:` / `finding containers:` message prefix. Project-root scoping is
> caller-side (the mirror scopes paths + `--parent-task` before sending). Compat
> read model, not a canonical resource. Cataloged + fingerprinted (registering it
> changes the method catalog and `protocolSchemaHash`).
> **`wrkq.task.treeView`** is a CLI compatibility tree read model for `wrkq tree`,
> **not** a canonical resource. The server owns the entire recursive hierarchy
> walk: child-container + task traversal, empty-container pruning (default; `inbox`
> always shown), the recursive "all done" rollup (`all_tasks_completed`), in-set
> subtask nesting (a task whose parent is also visible nests under it), and the
> hidden-container count. Params:
> `{ path?, maxDepth?, includeArchived?, openOnly? }` →
> `WrkqTreeView{ path, project_id?, children: WrkqTreeNode[], hidden_containers_not_displayed, wire_raw_path? }`.
> The nested `children` are residency-scoped machine content and reproduce legacy's
> `tree --json` node shape byte-for-byte. A node may also carry explicit
> `external_children` presentation rows (`external_backlink`, `external_project_id`,
> `external_path`) for human tree rendering of cross-project parent backlinks; the
> CLI strips those rows from JSON/NDJSON/porcelain machine outputs.
> Three `wire_*` carriers (`wire_created_at`, `wire_parent_task_uuid` on each node;
> `wire_raw_path` on the view) are **real, fingerprinted protocol fields** present in
> the RPC JSON; they carry state the CLI needs to rebuild the NDJSON stream + nesting.
> They are non-canonical compat carriers (named `wire_*`) and the CLI **strips them from
> the user-facing `tree --json` projection** (legacy never exposed them) — they are
> hidden from `tree --json`, NOT from the RPC response.
> The CLI owns ONLY byte rendering (json / ndjson / porcelain / forced
> `--pretty`). The forced pretty renderer uses these same carriers; parity tests
> pin `WRKQ_NOW` for relative `opened N ago` text while ANSI remains terminal-gated.
> Cataloged + fingerprinted (TestReadModelResponsesMarshalTheGoldenKeyOrderAndTypes).

> **`wrkq.history.listView`** is the CLI compatibility **history read model** for
> `wrkq log`, **not** `wrkf.event.query`. It reads the generic `event_log` table
> (the durable per-resource change log); `wrkf.event.query` reads `workflow_events`
> (typed to `workflow.transitioned`) and is NOT the substrate here. It is also NOT
> a canonical event-stream API — it exists solely to reproduce legacy `wrkq log`.
> The server owns resource resolution: the already-CALLER-scoped `target` resolves
> to exactly one `(resource_type, resource_uuid)` among task/container/actor, by
> friendly ID (`T-*`/`P-*`/`A-*`) AND UUID — actor (`A-*`) history included. It also
> owns `since`/`until` filtering (legacy time-format parsing + error text) and
> `cursor.Apply` + `limit+1` + `BuildNextCursor` over `event_log.id DESC` (cursor
> sort `[id]` over `e.id`). Server default `limit=50` (`0`=unlimited) is applied in
> the registry handler ONLY when the caller omits `limit`; the mirror always sends
> the flag value so legacy byte parity holds. Params:
> `{ target, since?, until?, limit?, cursor? }` →
> `WrkqHistoryListView{ items: WrkqLogEvent[], next_cursor }`. `WrkqLogEvent` is in
> LEGACY STRUCT ORDER (NOT alphabetical):
> `{ id, timestamp, actor_uuid?, actor_slug?, actor_id?, principal_ref?, scope_ref?,
> resource_type, resource_uuid, event_type, etag?, payload? }`. `payload` stays a
> raw STRING (not parsed JSON); `--patch` is rendered CLIENT-side from it (no extra
> RPC, no server-side patch projection). Empty history encodes `--json` as `null`
> (legacy `var events []logEvent`), NOT `[]`. A path target resolves
> to a task first, then a container (T-10327); a miss is
> `resource not found: <target>`. Legacy error wrapping is reproduced: the view returns the full
> `failed to resolve resource: …` / `failed to query event log: …` text
> (prefixLogError preserves the domain code; the mirror strips the code prefix).
> Project-root is CALLER-scoped (the mirror scopes the raw target before sending;
> the view never reads project-root env/flags). Compat read model, not a canonical
> resource. Cataloged + fingerprinted (TestReadModelResponsesMarshalTheGoldenKeyOrderAndTypes;
> registering it changes the method catalog and `protocolSchemaHash`).

> **`wrkq.monitor.eventsView` / `wrkq.monitor.stateView` / `wrkq.history.tailView`**
> back the live-tailing surfaces `wrkq monitor watch|wait` (+ `monitor watch
> --raw`, which replaced the retired `wrkq watch`). Daedalus ruled (#10211) monitor + watch IN SCOPE as
> **BOUNDED POLLING over RPC — NO server push/subscribe/stream in v1**
> (`wrkq.wrkf-rpc.bounded-polling-streaming` arch record, shared by both). The
> SERVER owns only stateless bounded read models; the CLIENT (production wrkq) owns the
> blocking poll loop, the interval, the monotonic high-water cursor carried across
> polls, the timeout/stall clocks, the per-event NDJSON lines, EXACTLY ONE terminal
> NDJSON record, the exit codes (0=met, 1=timeout/stall, 2=selector/usage,
> 3=stream), and human/NDJSON rendering. These read
> the generic `event_log` table (NOT `workflow_events`; `wrkf.event.query` is a
> distinct substrate).
> - **`wrkq.monitor.eventsView`** is the bounded ASCENDING filtered event page for
>   `monitor watch`. Server-owned: selector resolution (a bad selector →
>   `WRKQ_VALIDATION`, the legacy exit-2 path), `resource_id` hydration, comment→task
>   backfill, `isEventIncluded` / `isStateChangeEvent`, event-type filtering, and the
>   high-water cursor of the LAST RAW row scanned (so a filtered-out tail still
>   advances the client past it). Params:
>   `{ tasks?, stateOnly?, eventTypes?, cursor, limit?, lastN? }` →
>   `WrkqMonitorEventsView{ items: WrkqMonitorEvent[], high_water }`. When `lastN > 0`
>   eventsView is a `--last N` START-CURSOR RESOLUTION call: it returns an EMPTY page
>   with `high_water` = the legacy `COALESCE(MIN(id),0)-1` over the last N EXISTING
>   event_log rows (by id DESC), gap-independent; the client then streams forward from
>   that cursor. `tasks` empty =
>   match ALL applicable task/comment events. The per-page `limit` is hard-capped
>   server-side (`monitorMaxPageLimit`). `WrkqMonitorEvent` is the legacy
>   monitorEventLine data row MINUS the client-owned `type` discriminator (the mirror
>   re-stamps `"wrkq.monitor.event"` on render):
>   `{ id, timestamp, resource_type, resource_uuid?, resource_id?, event_type, payload? }`.
>   There is intentionally no `scope` param today: legacy non-raw
>   `monitor watch --scope` returns `--scope is not implemented yet`, and
>   `monitor watch --raw` bypasses that legacy gate into the unfiltered raw tail.
> - **`wrkq.monitor.stateView`** is the SINGLE authoritative `--until` condition
>   snapshot for `monitor watch --until` / `monitor wait`. It evaluates the condition
>   ONCE against current task state and NEVER sleeps/times out/stalls/emits terminal
>   lines — the client owns the loop and re-calls it each cycle. Params:
>   `{ tasks, condition }` → `WrkqMonitorStateView{ met, unmet }`. A missing/bad
>   condition or selector → `WRKQ_VALIDATION` (exit 2); a watched task that no longer
>   exists → `WRKQ_INTERNAL` (the legacy exit-3 "one or more watched tasks no longer
>   exist"). Because eventsView + stateView are TWO independent snapshots, the
>   client's terminal decision is intentionally RACE-TOLERANT.
> - **`wrkq.history.tailView`** is a SIBLING of `wrkq.history.listView` in the
>   `history` namespace (generic audit-log tailing) backing
>   `monitor watch --raw` (the retired `wrkq watch` used it too): a bounded ASCENDING raw `event_log` page with actor
>   slug/id + `resource_id` hydration. Params: `{ cursor, limit? }` →
>   `WrkqHistoryTailView{ items: WrkqWatchEvent[], high_water, incarnation, head }`.
>   `incarnation` is the string from `collaboration_ledger_meta`; `head` is the
>   int64 `COALESCE(MAX(event_log.id), 0)`. Both share the page's read-only snapshot
>   transaction and are returned even for empty or fully filtered pages.
>   A separately initialized database has a different incarnation; a file-copy
>   restore keeps it. Consumers can detect a restore below their cursor via
>   `head < cursor`. `high_water` retains its existing behavior, including an
>   unchanged cursor when it exceeds head. It MUST NOT reuse
>   `WrkqLogEvent` — `WrkqWatchEvent` is the legacy watchEvent row shape, which
>   INCLUDES `resource_id`, uses a STRING timestamp (raw `event_log.timestamp`), and
>   has a nullable `resource_uuid` (omitempty): `{ id, timestamp, actor_uuid?,
>   actor_slug?, actor_id?, principal_ref?, scope_ref?, resource_type,
>   resource_uuid?, resource_id?, event_type, etag?, payload? }`.
> All three are cataloged + fingerprinted
> (`TestReadModelResponsesMarshalTheGoldenKeyOrderAndTypes`; registering them changes the method catalog
> and `protocolSchemaHash`). Compat read models, not canonical resources.

> **`wrkq.task.catView` is a CLI compatibility read model, not a domain
> resource.** Unlike `wrkq.task.show` (the stable camelCase `WrkqTask` DTO), it
> returns the exact legacy `wrkq cat --json` per-task object: snake_case field
> names, legacy time formats, and nested `comments` / `relations` (both
> directions) / `blocked_by` (incomplete blockers only), assembled server-side
> under a single read transaction. The snapshot covers the **resolved task
> UUID's** projection; selector→UUID resolution happens before the transaction,
> so it is not part of the snapshot. Params: `{ task: string; includeComments?:
> boolean /* default true */ }`. `artifact_dir` is a **server-local host path
> hint** (meaningful on the canonical host, not a remote-filesystem guarantee).
> The projection includes nullable `outcome`, which raw `cat` renders as a
> front-matter block and the styled card renders as its own section.
> It also carries the optional `campaign: { id, path, membership }` object — the
> task's EFFECTIVE campaign membership under
> `wrkq.campaign.canonical-portfolio-authority`, `membership` being `resident`
> (the task's container IS the campaign) or `enrolled` (`tasks.campaign_uuid`,
> the cross-project form). Residency wins; campaign state is not consulted, so a
> member of a completed campaign still reads as a member. The key is omitted
> entirely for a task in no campaign, so a non-member's projection is unchanged.
> Raw `cat` renders it as the front-matter line
> `campaign: <id> <path> <membership>` directly after `project_uuid`.
> Do not add its projection fields to `wrkq.task.show`. Registering it changes
> the method catalog and `protocolSchemaHash`.
>
> `wrkq.task.catView` also backs `wrkq diff`: the mirror reads BOTH operands
> through it (`includeComments:false`) and performs the field-by-field comparison
> + `{fields_changed, changes}` rendering CLI-side — no `diff`-specific RPC method
> or DTO exists, because the diff object is a pure presentation projection, not
> durable state.

> **`wrkq.task.blockedView`** is a CLI compatibility read model for
> `wrkq check blocked`, **not** a canonical resource. It resolves the (already
> project-root-scoped) selector and enumerates the incomplete tasks that block it
> via the same store query legacy uses (`store.Tasks.BlockedBy`: `blocks`-relation
> sources whose state is `NOT IN (completed,archived,deleted,cancelled,idea)`).
> Params: `{ task: string }` → `WrkqTaskBlockedView { task_id, task_uuid,
> is_blocked, blockers: WrkqTaskBlockedEntry[] }` (each entry `{ id, uuid, slug,
> title, state }`), reproducing the legacy `BlockedResult` JSON exactly (`blockers`
> is always a non-null array). A selector that does not resolve surfaces the **raw**
> resolve error (the CLI re-wraps it as `failed to resolve task: <err>`). Cataloged
> + fingerprinted.

> **`wrkq.task.inboxView`** is a CLI compatibility list read model for
> `wrkq check-inbox`, **not** a canonical resource. The CLI passes the already
> project-root-scoped inbox container path and (optionally) the configured project
> id — the view never reads project-root env/flags. Params:
> `{ inboxPath: string; projectId?: string }` → `WrkqInboxView { items:
> WrkqInboxEntry[] }`. It reproduces the two legacy queries in order: open tasks
> under the inbox container path, then (when `projectId` is set) `completed`/
> `cancelled` tasks requested by that project with `acknowledged_at IS NULL`. Rows
> are legacy `inboxTask`-shaped (snake_case); `items` is always a non-null array
> (empty → `[]`). Cataloged + fingerprinted.

Params/results (canonical task fields use camelCase; compatibility views above
retain their documented legacy keys):

```ts
interface WrkqTaskCreateParams {
  subtaskOwner?: string; // with slug, instead of path/project/parentTask/campaign
  slug?: string;         // required with subtaskOwner; invalid alone
  path?: string;
  project?: string;
  title: string;
  description?: string;
  specification?: string;
  kind?: "task" | "subtask" | "spike" | "bug" | "chore" | "workstream";
  covers?: { container?: string; tasks?: string[] };
  priority?: number;
  state?: WrkqTaskState;
  riskClass?: string;
  parentTask?: string;
  assigneePrincipalRef?: string | null;
  requesterPrincipalRef?: string | null; // who asked; scope alone derives it (T-09978)
  requesterScopeRef?: string | null;     // canonical ScopeRef or handle; agent must match
  requestedBy?: string;
  assignedProject?: string;
  resolution?: "done" | "wont_do" | "duplicate" | "needs_info";
  labels?: string[];
  meta?: Record<string, unknown>;
  metaRaw?: string; // compatibility carrier: validated JSON object/null stored verbatim
  dueAt?: string;
  startAt?: string;
  causedBy?: string[];   // causal lineage: friendly task IDs (^T-[0-9]{5}$), ordered + de-duplicated server-side
  campaign?: string;  // campaign ENROLMENT at create time: container selector, no project constraint
  forceUuid?: string; // lowercase UUIDv4, mirrors `wrkq touch --force-uuid`
  principalRef?: string;
  idempotencyKey?: string;
}

interface WrkqTaskCreateLinkedParams extends WrkqTaskCreateParams {
  workstreamId: string;
  idempotencyKey: string;
}
interface WrkqTaskCreateLinkedResult { task: WrkqTask; workstream: WrkqTask }
type WrkqTaskCreateFromWorkstreamParams = WrkqTaskCreateLinkedParams;
interface WrkqTaskCreateFromWorkstreamResult {
  task: WrkqTask;
  workstream?: WrkqTask;
  legacyReplay: boolean;
}
interface WrkqWorkstreamLinkTaskParams {
  workstreamId: string;
  taskId: string;
  idempotencyKey: string;
}
interface WrkqWorkstreamLinkTaskResult { workstream: WrkqTask; added: boolean }

interface WrkqTaskShowParams { task: string }

interface WrkqTaskListParams {
  subtasks?: boolean;
  subtaskOwner?: string;
  ownerState?: string; // requires subtasks; terminal or one state
  path?: string;
  state?: WrkqTaskState | WrkqTaskState[];
  kind?: string | string[];
  assignee?: string;
  claimedBy?: string;
  claimedNode?: string;
  labels?: string[];
  includeDeleted?: boolean;
  limit?: number;
  cursor?: string;
  sort?: "created_at" | "updated_at" | "priority" | "id" | "path";
  direction?: "asc" | "desc";
  recursive?: boolean;   // include descendant containers under path
  summary?: boolean;     // omit description/specification bodies; keep has* booleans
}

interface WrkqTaskUpdateParams {
  task: string;
  patch: {
    slug?: string;
    title?: string;
    description?: string;
    specification?: string;
    outcome?: string; // blank/whitespace normalizes to NULL
    state?: WrkqTaskState;
    priority?: number;
    kind?: string;
    riskClass?: string;
    campaign?: string; // enrollment selector; empty clears
    parentTask?: string; // task selector; empty string clears parent
    labels?: string[];
    meta?: Record<string, unknown>;
    metaRaw?: string; // compatibility carrier: validated JSON object/null stored verbatim
    assigneePrincipalRef?: string | null;
    requesterPrincipalRef?: string | null; // "" clears requester and scope
    requesterScopeRef?: string | null;     // "" clears scope only
    requestedBy?: string;
    assignedProject?: string;
    resolution?: "done" | "wont_do" | "duplicate" | "needs_info";
    dueAt?: string | null;
    startAt?: string | null;
    causedBy?: string[];   // replaces the full causal-lineage set; [] clears, absent = no change (absent-vs-empty preserved)
  };
  expectEtag?: number;   // CAS precondition; see §8.1
  idempotencyKey?: string;
  claimScope?: string;      // current task-scoped sessionRef when completing a claimed task
  claimGeneration?: number;
  claimToken?: string;
}

interface WrkqTaskClaimParams {
  task: string;
  principalRef: string;
  scope: string;          // exact task-scoped agent sessionRef
  takeOver?: boolean;
}

interface WrkqTaskClaimValidateParams {
  task: string;
  principalRef: string;
  scope: string;
  claimGeneration: number;
  claimToken: string;
}

interface WrkqTaskReleaseParams {
  task: string;
  principalRef: string;
  scope?: string;
  claimGeneration?: number;
  claimToken?: string;
  force?: boolean;
}

interface WrkqTaskClaim {
  task: string;
  claimedBy: string;
  claimedScope: string;
  claimedNode: string;    // authenticated server-side bearer identity
  claimedAt: string;
  claimGeneration: number;
  claimToken?: string;    // returned only when fresh authority is minted
}

interface WrkqTaskMoveParams {
  task: string;
  targetPath: string;     // existing container, or parent path + final task slug
  overwriteTask?: boolean; // replace existing destination task when targetPath names one
  expectEtag?: number;    // CAS precondition; see §8.1
}

interface WrkqTask {
  uuid: string;
  id: string;
  slug: string;
  title: string;
  projectUuid: string;
  campaignUuid?: string;
  riskClass?: string;
  roomLocator?: string;
  subtaskOwner?: string;
  subtaskOwnerUuid?: string;
  openSubtaskCount: number;
  subtasks?: { id: string; slug: string; title: string; state: string; claimedBy?: string }[];
  path: string;          // canonical current task path
  state: WrkqTaskState;
  priority: number;
  kind: string;
  description: string;
  specification: string;
  outcome?: string;
  hasDescription: boolean;    // trim-aware presence of description
  hasSpecification: boolean;  // trim-aware presence of specification
  labels: string[];
  meta: Record<string, unknown>;
  etag: number;
  startAt?: string;      // RFC3339
  dueAt?: string;        // RFC3339
  causedBy?: string[];   // causal lineage friendly IDs (ordered); omitted when empty
  createdAt: string;     // RFC3339
  updatedAt: string;     // RFC3339
  completedAt?: string;
  archivedAt?: string;
  deletedAt?: string;
  acknowledgedAt?: string; // RFC3339; set by wrkq.task.acknowledge
  assigneePrincipalRef?: string;
  requesterPrincipalRef?: string;
  requesterScopeRef?: string;
  claimedBy?: string;
  claimedScope?: string;
  claimedNode?: string;
  claimedAt?: string;
  claimGeneration?: number;
  createdByPrincipalRef?: string;
  updatedByPrincipalRef?: string;
}

type WrkqTaskState =
  | "idea" | "draft" | "open" | "in_progress"
  | "completed" | "blocked" | "cancelled" | "archived" | "deleted";

interface WrkqTaskAcknowledgeParams {
  task: string;
  force?: boolean; // allow ack on non-terminal tasks (mirrors `wrkq ack --force`)
}

interface WrkqTaskDeleteParams {
  task: string;
  mode?: "archive" | "purge"; // EXPLICIT disposition; absent = legacy reversible delete
}

interface WrkqTaskRestoreParams {
  task: string;
  state?: string;       // target state (default "open"); archived/deleted rejected
  toPath?: string;      // move-on-restore destination (parent path + final slug)
  title?: string;       // field update on restore (empty = unchanged)
  description?: string; // field update on restore (empty = unchanged)
  priority?: number;    // field update on restore (1-4; 0 = unchanged)
  labels?: string;      // JSON array string; field update on restore ("" = unchanged)
  assignee?: string;    // compat actor/principal ref; field update on restore
  comment?: string;     // appended as a comment on restore
  ifMatch?: number;     // conditional etag precondition; mismatch → WRKQ_CONFLICT
}
```

When `summary` is true, `wrkq.task.list` returns `description: ""` and
`specification: ""` on each item to keep list payloads small. The server still
returns `hasDescription` and `hasSpecification`, computed with
`TRIM(COALESCE(body,''))`, so whitespace-only bodies report `false`. Omitting
`summary` preserves full-body list behavior.

The CLI accepts comma-separated or JSON-array `--labels` input and sends this
compatibility field as an encoded JSON array string. The server/wire contract
above does not accept shorthand directly; omitted remains unchanged, while the
CLI encodes both explicit clear forms as `"[]"`.

Outcome writes preserve the normal task update/CAS/attribution envelope and also
append one `task.outcome_set` event. Its payload carries `task_uuid`, the full
outcome snapshot (`null` when cleared), and production-time `container_uuid` plus
effective `campaign_uuid` (explicitly `null` outside a campaign). Outcome is
editable history, not a completion gate: completing a task without an outcome
always remains valid. A final comment is the worker's raw record; outcome is the
curated plain-terms projection of what changed.

`metaRaw` exists for CLI-compatibility projections that must preserve the legacy
stored JSON bytes, including key order, for `--meta` / `--meta-file` parity. Normal
RPC callers should prefer structured `meta`; when `metaRaw` is supplied, the
server validates it as a JSON object or `null` and stores that exact trimmed text.

`wrkq.task.acknowledge` records a terminal-state receipt (`acknowledgedAt`).
The task must be `completed` or `cancelled` unless `force: true`
(else `WRKQ_VALIDATION`). An already-acknowledged task is a no-op: the current
`WrkqTask` is returned with its stable `acknowledgedAt` and no etag bump.

`wrkq.task.delete` disposes of a task per the **caller-owned-confirmation**
invariant: the disposition is the EXPLICIT, caller-supplied `mode` — the server
never prompts, inspects a TTY, reads stdin, or infers confirmation from
transport. Modes:

- **absent** (legacy, PRESERVED): reversible delete — sets `state="deleted"` +
  `deletedAt` (never `archivedAt`), cascade-deletes subtasks; re-deleting an
  already-deleted task is a no-op.
- **`"archive"`**: soft-archive — `state="archived"` + `archivedAt` (legacy
  `wrkq rm` default).
- **`"purge"`**: hard-delete the task + clean attachment files and the task
  attachment dir (legacy `wrkq rm --purge`). Irreversible; never a default.
- any other value → `WRKQ_VALIDATION`.

The CLI mirror (`wrkq rm`) owns ALL human interaction — the legacy purge prompt
text, abort, `--yes`, dry-run, non-TTY rendering — and ALWAYS passes an explicit
`mode` (`archive` for the default, `purge` for `--purge`); it never relies on the
absent-mode tombstone behavior.

`wrkq.task.restore` is the inverse: the current state must be `archived` or
`deleted` (else `WRKQ_VALIDATION`); it clears `archivedAt`/`deletedAt`/
`deletedBy`, restores to `state` (default `open`, archived/deleted targets
rejected), and cascade-restores subtasks (to the same target state, without
propagating field updates / move / comment to children).

Per the **caller-owned-confirmation** B-ruling (T-05100), restore carries the
WHOLE legacy `wrkq restore` semantic op SERVER-side rather than composing it
client-side (which would expose intermediate states + drift): `toPath`
(move-on-restore — parent + final slug resolved + slug-conflict-checked inside
the op), the `title`/`description`/`priority`/`labels`/`assignee` field updates,
`comment`, and `ifMatch`. Error precedence mirrors legacy: state/priority/labels/
assignee validation → not-deleted-or-archived check → `ifMatch` mismatch
(`WRKQ_CONFLICT`, "etag mismatch: expected N, got M") → `toPath` resolve +
slug-conflict (`WRKQ_CONFLICT`, "slug conflict: task with slug '…' already exists
at destination"). The restore UPDATE intentionally does NOT bump the etag (legacy
parity). The server dispatches the restore webhook (`updated` event, the
archived/deleted→target transition, per-field changed payload, `origin.via="rpc"`)
for the ROOT task AND each cascade-restored subtask — webhook delivery is part of
the mutation contract, not just the event log. restore NEVER prompts, so the
mirror carries no confirmation flow — it owns only the caller-side scoping of the
task ref + the `toPath` destination and the legacy output rendering, and it calls
`wrkq.task.restore` first (no speculative `task.show`) so the server's
validation-before-resolution precedence holds end to end. Container restore no
longer shares this task method; it is handled by the narrow
`wrkq.container.restore` method below after a genuine task miss.

#### Handoff methods

```
wrkq.handoff.create      [new mutation method — caller-owned scope; see handoff note]
wrkq.handoff.get
wrkq.handoff.listView    [caller-scoped list projection]
wrkq.handoff.searchView  [caller-scoped search projection]
wrkq.handoff.acknowledge [new mutation method — server-owned etag CAS]
```

> **Handoff family** (T-05117, daedalus hrcchat#10211) backs `wrkq handoff
> create/get/list/search/acknowledge`. Handoffs are agent-scoped session-continuity
> records. Scope is **caller-owned but NOT project-root**: the mirror resolves
> `--scope` / agent-runtime env (`AGENT_SCOPE_REF` → `ASP_SCOPE_REF` → `ASP_HANDLE` →
> `ASP_AGENT_ID`+`ASP_PROJECT`) via `scope.Resolve` and **enforces self-scope for
> create** (`scope.EnforceSelfScope`) BEFORE submitting. The SERVER receives the
> EXPLICIT effective scope/actor fields (`scopeRef`/`agentId`/`projectId` +
> `actorAgentId`/`principalRef`) and MUST NOT read `ASP_SCOPE_REF` / `ASP_HANDLE` /
> `ASP_AGENT_ID` / `ASP_PROJECT`. The current daemon authenticates a logical
> node, not the caller agent, so the caller-side self-scope gate remains
> necessary; server-side scope/identity coherence validation is not proof of
> an authenticated caller agent.
>
> The `WrkqHandoff` DTO reproduces the legacy `handoffJSON` field ORDER + tags
> EXACTLY (snake_case, pointer/omitempty parity) so the mirror re-marshals it into
> byte-identical `wrkq handoff` output; cataloged + fingerprinted
> (`TestReadModelResponsesMarshalTheGoldenKeyOrderAndTypes`).
>
> - **`wrkq.handoff.create`** writes a pending handoff (`handoff.created`) or
>   returns an idempotent replay (`idempotentReplay=true`); a same-key replay with a
>   different title/body is `WRKQ_CONFLICT`
>   (`HandoffIdempotencyPayloadMismatchError`). `dryRun` projects the prospective
>   handoff (next id + etag 1 + pending) WITHOUT writing.
> - **`wrkq.handoff.get`** returns one handoff by friendly ID or UUID;
>   missing → `WRKQ_NOT_FOUND` (the store keeps the legacy "handoff not found:
>   <ref>" prefix so the mirror reproduces the CLI wording + exit 4).
> - **`wrkq.handoff.listView`** is the caller-scoped page: `{ scopeRef, status?,
>   limit?, cursor? }` → `{ items: WrkqHandoff[], nextCursor }`, owning the legacy
>   cursor pagination server-side. `scopeRef` is the CALLER-resolved canonical
>   project scope; the server never derives it from env.
> - **`wrkq.handoff.searchView`** is the caller-scoped search page:
>   `{ query, scopeRef, status?, limit?, cursor? }` →
>   `{ handoffs: WrkqHandoff[], next_cursor, truncated, stale?, stale_event_count?,
>   index_warning? }`. The server owns the search sidecar, best-effort
>   `IndexPending`, `resource_type=handoff` search, result hydration, and the
>   legacy base64 offset cursor. The mirror still owns caller-side scope
>   diagnostics and renders the legacy `handoffSearchOutput` JSON/NDJSON/human
>   shape.
> - **`wrkq.handoff.acknowledge`** transitions pending → acknowledged
>   (`handoff.acknowledged`). The server owns the etag CAS (`ifMatch` mismatch →
>   `WRKQ_CONFLICT`, the mirror maps to exit 6 "etag mismatch"), the
>   "already acknowledged" mapping (`WRKQ_CONFLICT` reason `already_acknowledged` →
>   mirror exit 5), and `dryRun` (returns the projected post-state, no write). The
>   caller passes the resolved acting identity (`actorAgentId`/`principalRef`/acting
>   `scopeRef`); the server never reads env.

#### Comment methods

```
wrkq.comment.add      [required]
wrkq.comment.catView  [CLI compatibility projection]
wrkq.comment.listView [CLI compatibility list projection]
wrkq.comment.list     [required]
wrkq.comment.show
wrkq.comment.delete
```

> **`wrkq.comment.listView`** is a CLI compatibility list read model for
> `wrkq comment ls`, **not** the canonical `wrkq.comment.list`. It owns the legacy
> cursor pagination server-side: `{ task?, tasks?, limit?, cursor?, includeDeleted?,
> sort?, desc? }` → `{ items: WrkqCommentCatView[], next_cursor }`, using
> `cursor.Apply` + `limit+1` + `BuildNextCursor` so the cursor token is
> byte-identical to legacy. Legacy accepts MULTIPLE task arguments: `tasks` carries
> the list (`task` is the single-task back-compat form, used when `tasks` is empty).
> With multiple tasks the server reproduces legacy accumulation EXACTLY — it applies
> the same cursor predicate + `limit+1` to each task's query, appends the rows in
> task order, then truncates the combined set at `limit` and builds the next cursor
> from the last surviving row. `sort` accepts `created_at`/`updated_at`/`id` (others
> are a clean WRKQ_VALIDATION error — a deliberate, pinned divergence from legacy's
> raw "no such column" leak); `desc` reverses the order. The RPC CLI scopes each
> raw task arg through the project-root scoper (caller semantics) before the call,
> renders items (JSON array / NDJSON / YAML / TSV / table), and routes `next_cursor`
> to stderr only in porcelain mode, exactly as legacy does. Cataloged + fingerprinted.

> **`wrkq.comment.catView`** is a CLI compatibility read model, **not** a canonical
> resource DTO. It returns the legacy `wrkq comment cat` per-comment object
> (snake_case, alphabetical keys, conditional actor/scope/deletion-provenance
> fields) for one comment ref (`{ comment: string }`). Do not add its display
> fields (`actor_slug`/`actor_role`/scope refs) to `WrkqComment`. Cataloged +
> fingerprinted; changing its field shape is a deliberate contract change.

```ts
interface WrkqCommentAddParams {
  task?: string;                 // exactly one of task or container
  container?: string;
  kind?: "blocker" | "decision" | "postmortem" | "digest";
  body: string;
  meta?: Record<string, unknown>;
  idempotencyKey?: string;
}

interface WrkqCommentListParams {
  task?: string;                 // exactly one of task or container
  container?: string;
  includeDeleted?: boolean;
  limit?: number;
  cursor?: string;
}

interface WrkqComment {
  uuid: string;
  id: string;
  task?: string;
  container?: string;
  kind?: "blocker" | "decision" | "postmortem" | "digest";
  body: string;
  meta: Record<string, unknown>;
  etag: number;
  createdAt: string;
  updatedAt?: string;
  deletedAt?: string;
  createdByPrincipalRef?: string;
}

interface WrkqCommentDeleteParams {
  id: string;                 // comment friendly id (C-XXXXX) or uuid
  mode?: "soft" | "purge";    // EXPLICIT disposition; absent ≡ "soft"
  ifMatch?: number;           // etag precondition (>0); mismatch → WRKQ_CONFLICT
  actor?: string;
}
```

Comment `kind` is nullable: omission means plain conversation. The complete
seeded judgment vocabulary is `blocker|decision|postmortem|digest`; unknown
values are validation errors. Vocabulary extension requires architecture
consultation and a matching schema migration. Comment bodies are never parsed
for marker prefixes.

`wrkq.comment.delete` disposes of a comment per the **caller-owned-confirmation**
invariant: the disposition is the EXPLICIT, caller-supplied `mode` — the server
never prompts, inspects a TTY, or reads stdin. Modes:

- **absent / `"soft"`**: reversible soft-delete — sets `deletedAt` +
  deletion provenance, bumps `etag`, logs `comment.deleted`. The row is preserved
  and returned.
- **`"purge"`**: hard-delete the comment row + logs `comment.purged`.
  Irreversible; never a default. Returns the pre-purge DTO snapshot.
- any other value → `WRKQ_VALIDATION`.

`ifMatch` (> 0) is a machine-checkable etag precondition (mismatch →
`WRKQ_CONFLICT`); `0`/absent skips the check. The CLI mirror (`wrkq comment rm`)
owns ALL human interaction — the legacy `[y/N]` prompt (accepting `y`/`Y`, and
prompting EVEN for soft-delete, distinct from `rm --purge`'s "yes" shape), abort,
`--yes`, the unknown-ref warn-and-continue, dry-run, and the non-TTY JSON-array
rendering. A stale `--if-match` (client precheck or this server CAS) fails that
item with `WRKQ_CONFLICT`; the other ids still run, the array lists only what was
deleted, and the command exits 1 (T-12765) — and ALWAYS passes an explicit
`mode` (`soft` for the default, `purge` for `--purge`).

#### Attachment methods

```
wrkq.attachment.add
wrkq.attachment.addBytes  [byte-transfer upload — see byte-transfer note]
wrkq.attachment.getBytes  [byte-transfer download — see byte-transfer note]
wrkq.attachment.listView  [CLI compatibility list projection]
wrkq.attachment.list
wrkq.attachment.show
wrkq.attachment.remove
```

> **`wrkq.attachment.listView`** is a CLI compatibility list read model for
> `wrkq attach ls`, **not** canonical `wrkq.attachment.list`. DB-only (does not
> touch attachment storage); server owns cursor pagination
> (`{ task, limit?, cursor? }` → `{ items, next_cursor }`, created_at ASC,
> `cursor.Apply` + `limit+1` + `BuildNextCursor`). Rows are legacy-shaped
> (snake_case, alphabetical keys). Cataloged + fingerprinted.

```ts
interface WrkqAttachmentAddParams {
  task: string;
  path: string;          // server-local file path; co-located fast path only
  filename?: string;
  mimeType?: string;
  idempotencyKey?: string;
}

interface WrkqAttachmentListParams { task: string; limit?: number; cursor?: string }
interface WrkqAttachmentShowParams { id: string }
interface WrkqAttachmentRemoveParams { id: string }

interface WrkqAttachment {
  uuid: string;
  id: string;
  taskUuid: string;
  filename: string;
  relativePath?: string;
  mimeType?: string;
  sizeBytes: number;
  checksum?: string;     // content checksum (DB/CLI field name; not "sha256")
  createdAt: string;
  createdByPrincipalRef?: string;
}
```

`wrkq.attachment.add` is the **local fast path** for a co-located real file: the
mirror sends the host **path string** (the server reads the bytes) and re-projects
the camelCase `WrkqAttachment` into legacy's snake_case `attach put` map. `attach
rm` uses `wrkq.attachment.remove` by ID and is remote-safe. The path-based
`add` method requires a co-located file. Against a remote locator, real-file
`attach put` reads the caller-local file and uses `addBytes`, just like stdin.

##### Byte transfer (daedalus OPTION 1, T-05103)

Attachment CONTENT that must cross the client↔server boundary — **`attach get`**
(server → client) and **`attach put -`** (client stdin → server) — crosses as
explicit **protocol data** (base64 + declared size + checksum), NEVER as a
server-local host path. The server owns storage/size-validation/checksum/metadata/
cleanup; the CLI owns reading local stdin/files and writing decoded bytes to
stdout or `--output-file <path>`. RAW bytes are emitted ONLY by `production wrkq` after RPC-
frame decode — the JSON-RPC server stdout stays pure.

Transfers are **chunked**: the frame cap (8 MiB) is below the default attach limit
(50 MB), so a single base64 frame cannot carry a max-size attachment. `getBytes`
returns up to 1 MiB raw per frame plus the whole-file size/checksum; `addBytes`
stages chunks into a server temp file and **atomically renames** into place on the
final chunk (temp+atomic-rename cleanup parity with `attachment.add`).

```ts
interface WrkqAttachmentGetBytesParams { id: string; offset?: number; limit?: number }
interface WrkqAttachmentBytes {       // one read chunk + whole-file metadata
  uuid: string; id: string; taskUuid: string; filename: string;
  mimeType?: string; sizeBytes: number; checksum?: string;
  offset: number; contentBase64: string; eof: boolean;
}

interface WrkqAttachmentAddBytesParams {  // first call omits uploadId
  task?: string; filename?: string; mimeType?: string; actor?: string;
  idempotencyKey?: string;
  uploadId?: string;                      // echoed on chunks after the first
  seq: number;                            // 0-based monotonic
  contentBase64?: string;
  final?: boolean;                        // last chunk → finalize + commit
}
interface WrkqAttachmentAddBytesResult {
  uploadId: string; seq: number; bytesReceived: number;
  committed: boolean; attachment?: WrkqAttachment;  // present on the committing chunk
}
```

`getBytes`: missing row → `WRKQ_NOT_FOUND`; missing file-on-disk → `WRKQ_NOT_FOUND`
(kind `attachment file`). `addBytes`: task resolves BEFORE the `--name` check
(legacy precedence); duplicate filename → `WRKQ_CONFLICT`; size over the limit →
`WRKQ_VALIDATION` (temp file cleaned up); `idempotencyKey` replays the committed
DTO. Both `WrkqAttachmentBytes` and `WrkqAttachmentAddBytesResult` are cataloged +
fingerprinted (byte-transfer boundary, **not canonical**). Absence of byte
capability (no explicit attach dir) hard-gates with `WRKQ_VALIDATION`; there is no
silent host-path fallback. See invariant `wrkq.wrkf-rpc.attachment-byte-transfer`.

Attachment storage config (attach dir + max size) is sourced from the SAME wrkq
configuration on both the `wrkq` and `wrkf` rpc entrypoints. When no attach dir
is explicitly configured (`WRKQ_ATTACH_DIR` unset and no `attach_dir` in config),
`wrkq.attachment.add` returns `WRKQ_VALIDATION` rather than writing to the
implicit host path. A duplicate filename for a task → `WRKQ_CONFLICT`; size over
the limit → `WRKQ_VALIDATION` (the partial file is cleaned up). `idempotencyKey`
is enforced (replay on match, `WRKQ_CONFLICT` on hash mismatch, no duplicate file
or row).

#### Relation methods

```
wrkq.relation.add
wrkq.relation.list
wrkq.relation.listView  [CLI compatibility list projection]
wrkq.relation.remove
```

> **`wrkq.relation.listView`** is a CLI compatibility list read model, **not** the
> canonical `WrkqRelation` resource. It returns the legacy `wrkq relation ls` rows
> (`CatViewRelation`: direction/kind/task_id/task_uuid/task_slug/task_title/
> created_at/created_by_id, outgoing then incoming, ordered by kind,id) for one
> task (`{ task: string }`). **No cursor** — legacy `relation ls` exposes no
> limit/cursor and the set is bounded by the task. Do not back-propagate these
> rows into `WrkqRelation`. Cataloged + fingerprinted (via `CatViewRelation`).
> The RPC CLI renders these rows as an indented JSON array (`--json`), NDJSON
> (`--ndjson`/`--porcelain`/non-TTY default), or — when stdout is an interactive
> terminal — the legacy padded table (Direction/Kind/Task ID/Slug/Title; empty →
> "No relations found"). Rendering is CLI-side; the projection is mode-agnostic.

```ts
interface WrkqRelationAddParams {
  fromTask: string;
  kind: "blocks" | "relates_to" | "duplicates" | string;
  toTask: string;
  idempotencyKey?: string;
}

interface WrkqRelationListParams { task: string }

interface WrkqRelationRemoveParams {
  fromTask: string;
  kind: "blocks" | "relates_to" | "duplicates" | string;
  toTask: string;
}

interface WrkqRelation {
  fromTask: string;
  toTask: string;
  kind: string;
  direction?: string;   // "outgoing" | "incoming" relative to the queried task
  createdAt?: string;
}
```

Relations are identified by the composite key `(fromTask, kind, toTask)` — there
is no synthetic `id`. `relation.add` validates the kind, rejects self-relations
(`WRKQ_VALIDATION`), maps unknown tasks to `WRKQ_NOT_FOUND`, maps a duplicate to
`WRKQ_CONFLICT`, and enforces `idempotencyKey`. `relation.list` returns both
outgoing and incoming relations, each tagged with `direction`. `relation.remove`
deletes by composite key; a 0-row delete → `WRKQ_NOT_FOUND`.

#### Container/project methods

```
wrkq.container.show
wrkq.container.catView  [CLI compatibility projection]
wrkq.container.list
wrkq.container.taskCounts [complete producer-owned subtree-count aggregate]
wrkq.project.listView   [CLI compatibility projection for `wrkq projects`]
wrkq.project.setRoot    [dedicated top-level project checkout-root mutation]
wrkq.project.setShort   [dedicated top-level project short-name mutation]
wrkq.projectEvent.post  [attributed foreign-fact mutation]
wrkq.projectEvent.get
wrkq.projectEvent.typesView
wrkq.container.update
wrkq.container.campaignConvert
wrkq.container.campaignActivate
wrkq.container.campaignUpdate
wrkq.container.campaignClose
wrkq.container.campaignPortfolio
wrkq.container.timelineView
wrkq.container.move
wrkq.container.webhookSet
wrkq.container.archive
wrkq.container.restore
wrkq.container.delete
wrkq.container.deleteRecursive
```

> **`wrkq.container.catView`** is a CLI compatibility read model, **not** a
> canonical resource DTO. It returns the legacy `wrkq container cat` object
> (snake_case: `description`, friendly `parent_id`, `parent_path`, `sort_index`,
> `webhook_urls`, `created_by`/`updated_by` actor slugs) for one container
> (`{ container?: string; path?: string }`), assembled under a single read
> transaction over the **resolved container UUID** (selector resolution happens
> before the snapshot). Campaign content fields are also canonical
> `WrkqContainer` fields; the remaining legacy-only projection fields must not
> be back-propagated.
> The response includes `campaign_state` for campaigns and omits it for ordinary
> containers. Its persisted value (`draft`, `active`, `completed`, or `cancelled`)
> comes from the same container row and read transaction as `etag`.
> For a top-level project with a registered checkout root, `root` is the
> stored string from the same row as `etag`. This projection backs
> `prae project get`. It omits `root` for an unset or cleared root and for
> ordinary containers. `wrkq.project.listView` represents an unset root
> as explicit `null`.
> Cataloged + fingerprinted. All `wrkq container cat` render modes
> (json/ndjson/porcelain/markdown/raw) are produced **CLI-side** from this one
> projection — no scalar is missing — so no per-mode RPC surface exists.

> **`wrkq.container.taskCounts`** is the general container-tree count
> aggregate; it is separate from the campaign-specific `campaignPortfolio`.
> `{ includeArchived?: boolean }` returns
> `{ items: WrkqContainerTaskCount[] }` as one complete, unpaginated snapshot
> under one SQLite read transaction and one recursive aggregate SQL statement.
> Rows are ordered by canonical container `path`, then UUID, and carry
> `{uuid,id,path,kind,projectUuid?,projectId?,projectSlug?,archivedAt?,
> totalTaskCount,activeTaskCount}`. The system root is omitted; project roots,
> nested containers, and empty containers receive rows. By default archived
> containers do not receive rows; `includeArchived=true` includes them. In
> either mode, a selected row's counts cover its complete descendant-container
> subtree, including archived descendants, matching `wrkq.task.lsView` ancestry.
> Residency is exclusively `tasks.project_uuid`; task parent edges and campaign
> enrollment do not alter counts. `totalTaskCount` includes every non-deleted
> task state (including completed, cancelled, and archived) and excludes both
> `state=deleted` and a non-null `deleted_at`. `activeTaskCount` includes exactly
> `idea|draft|open|in_progress|blocked` tasks whose `archived_at` and
> `deleted_at` are null. There is no cursor or limit, so consumers neither fan
> out per project nor manage task pagination. Cataloged + fingerprinted and
> exported as `client.wrkq.container.taskCounts()` by `@wrkq/client`.

> **`wrkq.project.listView`** is a CLI compatibility read model for
> `wrkq projects`. It returns only root-child project containers, ignores
> project-root scoping, filters archived projects unless requested, and paginates
> by slug using the legacy cursor envelope:
> `{ items: WrkqProjectEntry[], next_cursor? }`, where each entry is
> `{type,id,slug,title,path,root,short?}`. `root` is nullable and returned exactly as
> stored; consumers expand `~/...` for their own host. The optional `short`
> is the input alias registered by the project.

> **`wrkq.project.setRoot`** accepts
> `{project,root,expectEtag?,actor?}` and returns the updated
> `WrkqProjectEntry`. It is restricted to direct root-child `kind=project`
> containers; task IDs and nested/non-project containers are
> `WRKQ_VALIDATION`. Empty `root` clears the nullable field. Otherwise the
> server stores the supplied string verbatim. The `wrkq set <project> --root`
> caller normalizes absolute paths beneath its `$HOME` to `~/...`; paths outside
> `$HOME` remain absolute. This dedicated method does not widen the narrow
> `wrkq.container.update` patch.

> **`wrkq.project.setShort`** accepts `{project,short,expectEtag?,actor?}`
> and returns the updated `WrkqProjectEntry`. An empty string clears the alias.
> Otherwise, the short must match `^[a-z][a-z0-9-]{1,15}$` and cannot equal any
> top-level slug or another project's short. Invalid values return
> `WRKQ_VALIDATION`. A collision returns `WRKQ_CONFLICT` with the holder's slug,
> including when a project create or rename attempts to take a reserved short.
> `wrkq set <project> --short` uses this method. Project selectors resolve a
> short as an exact input token or as the first path segment. Reads and
> mutations return canonical paths and identities. Project rows in container
> show, list, catView, and timelineView expose the optional `short` field.

```ts
interface WrkqContainerShowParams { path?: string; project?: string }
interface WrkqContainerListParams {
  project?: string;
  includeArchived?: boolean;
  limit?: number;
  cursor?: string;
}

interface WrkqContainer {
  uuid: string;
  id: string;
  slug: string;
  short?: string;
  title: string;
  description: string;  // campaign brief; available on every container
  specification?: string;
  labels: string[];      // exact task-label semantics; never null
  campaignState?: "draft" | "active" | "completed" | "cancelled";
  kind: string;
  parentUuid?: string;
  path: string;          // computed full container path
  etag: number;
  createdAt: string;
  updatedAt: string;
  archivedAt?: string;
}

interface WrkqContainerListResult { items: WrkqContainer[]; nextCursor?: string }

interface WrkqContainerUpdateParams {
  container: string;       // path / friendly-id / uuid selector
  patch: { slug?: string; title?: string };  // NARROW — any other key → WRKQ_VALIDATION
  expectEtag?: number;     // optional etag CAS; stale → WRKQ_CONFLICT
  actor?: string;
  idempotencyKey?: string;
}
// returns the updated WrkqContainer

interface WrkqContainerCampaignConvertParams {
  container: string;
  state?: "draft" | "active"; // default active
  description?: string;
  specification?: string;
  labels?: string[];
  expectEtag?: number;
  actor?: string;
}

interface WrkqContainerCampaignUpdateParams {
  container: string;
  description?: string;
  specification?: string;
  labels?: string[];
  expectEtag?: number;
  actor?: string;
}

interface WrkqContainerCampaignActivateParams {
  container: string;
  expectEtag?: number;
  actor?: string;
}

interface WrkqContainerCampaignCloseParams {
  container: string;
  state: "completed" | "cancelled";
  expectEtag?: number;
  actor?: string;
}

interface WrkqCampaignMemberDiagnostic {
  uuid: string;
  id: string;
  path: string;
  state: WrkqTaskState;
  membership: "resident" | "enrolled";
}

interface WrkqCampaignTransitionResult {
  container: WrkqContainer;
  previousState: "draft" | "active" | "completed" | "cancelled" | null;
  campaignState: "draft" | "active" | "completed" | "cancelled";
  missingOutcomes: WrkqCampaignMemberDiagnostic[];
  eventId: number;
  eventTimestamp: string;
}

// campaignConvert, campaignActivate, and campaignClose return
// WrkqCampaignTransitionResult;
// campaignUpdate returns the updated WrkqContainer.

interface WrkqContainerCampaignPortfolioParams {
  states?: ("draft" | "active" | "completed" | "cancelled")[];
  includeArchived?: boolean;
}

interface WrkqCampaignProject {
  uuid: string;
  id: string;
  slug: string;
  title: string;
}

interface WrkqCampaignFootprint {
  project: WrkqCampaignProject;
  memberCount: number;
}

interface WrkqCampaignPortfolioRow {
  container: WrkqContainer;
  totalMembers: number;
  stateCounts: Record<string, number>;
  residentCount: number;
  enrolledCount: number;
  inProgressCount: number;
  missingOutcomeCount: number;
  footprint: WrkqCampaignFootprint[];
  lastActivityAt: string;
}

interface WrkqCampaignPortfolio {
  items: WrkqCampaignPortfolioRow[];
}

interface WrkqContainerTimelineViewParams {
  container: string;
  cursor?: string;
  limit?: number;          // default 100; maximum 1000
  scope?: "container" | "subtree";
  types?: string[];
  task?: string;
  since?: string;
  entriesOnly?: boolean;
  tail?: boolean;
}

interface WrkqTimelineContainer {
  uuid: string;
  id: string;
  slug: string;
  title: string;
  description: string;     // brief; present for plain and campaign containers
  specification?: string;
  labels: string[];
  kind: string;
  parentUuid?: string;
  path: string;
  etag: number;
  createdAt: string;
  updatedAt: string;
  archivedAt?: string;
}

interface WrkqCampaignAdornment {
  state: "draft" | "active" | "completed" | "cancelled";
  archived: boolean;       // projection of archivedAt, not campaign state
  archivedAt?: string;
}

interface WrkqTimelineMember {
  uuid: string;
  id: string;
  path: string;
  title: string;
  state: WrkqTaskState;
  outcome?: string;
  membership: "resident" | "enrolled";
  project: WrkqCampaignProject;
}

type WrkqTimelineEntry =
  | ({ type: "comment"; comment: {
        id?: string; kind?: WrkqCommentKind; body: string;
        meta?: Record<string, unknown>;
      } } & WrkqTimelineEntryBase)
  | ({ type: "task.outcome"; outcome: { text: string | null } }
      & WrkqTimelineEntryBase)
  | ({ type: "task.state"; taskState: {
        from?: WrkqTaskState;
        state: WrkqTaskState | "purged";
        sourceEventType:
          | "task.updated" | "task.archived" | "task.deleted"
          | "task.restored" | "task.purged";
      } } & WrkqTimelineEntryBase)
  | ({ type: "container.state"; containerState: {
        from: "active" | null;
        to: "active" | "completed" | "cancelled";
      } } & WrkqTimelineEntryBase)
  | ({ type: "project.event"; projectEvent: {
        fid: string; type: string; source: string; node?: string;
        principalRef: string; summary: string;
        payload?: Record<string, unknown>; occurredAt: string;
      } } & WrkqTimelineEntryBase);

interface WrkqTimelineEntryBase {
  eventId: number;
  timestamp: string;
  principalRef?: string;
  resourceUuid?: string;
  taskUuid?: string;
  taskId?: string;
  taskPath?: string;
  membership?: "resident" | "enrolled" | "subtree" | "participant";
  campaignUuid: string | null;
  containerUuid?: string;
}

interface WrkqContainerTimelineView {
  container: WrkqTimelineContainer;
  campaign: WrkqCampaignAdornment | null;
  members: WrkqTimelineMember[];
  rollup: { terminal: number; total: number };
  footprint: WrkqCampaignFootprint[];
  lastActivityAt: string;
  missingOutcomes: WrkqCampaignMemberDiagnostic[];
  decisionTasks: WrkqTimelineMember[];
  entries: WrkqTimelineEntry[];
  snapshotEventId: number;
  snapshotProjectEventId?: number;
  nextCursor?: string;
}

// wrkq.container.timelineView returns WrkqContainerTimelineView.
// wrkq.container.campaignPortfolio returns WrkqCampaignPortfolio.

interface WrkqContainerMoveParams {
  container: string;        // path / friendly-id / uuid selector
  destination: string;      // existing container selector OR new container path
  destinationIsContainer?: boolean; // true => move into existing destination
  dryRun?: boolean;         // validate only; no mutation
  expectEtag?: number;      // optional etag CAS; stale → WRKQ_CONFLICT
  actor?: string;
}
// returns the source WrkqContainer after validation/mutation

// A subscription entry is EITHER a bare URL string (every event family) or
// { url, events } narrowed to event classes ("task" | "workflow" | "container",
// "*" / "all") or exact event names. Both forms coexist in one list; a list
// written as bare strings is stored and returned as bare strings.
type WrkqWebhookSubscription = string | { url: string; events?: string[] };

interface WrkqContainerWebhookSetParams {
  container?: string;       // required unless all=true; path / friendly-id / uuid selector
  all?: boolean;            // apply add/remove delta to all non-archived containers
  replace?: boolean;        // true => webhookUrls replaces the stored list
  webhookUrls?: WrkqWebhookSubscription[];    // replacement list; trimmed + http(s)-with-host validated
  addWebhookUrls?: WrkqWebhookSubscription[]; // delta add list; keyed by URL — re-adding a
                                              // known URL re-points its events, never duplicates
  removeWebhookUrls?: string[]; // delta remove list; removal matches by URL (bare or structured)
  expectEtag?: number;      // optional single-container etag CAS; stale → WRKQ_CONFLICT
  actor?: string;
}
// returns the legacy map-shaped `container set` result in MAP-ALPHABETICAL key order:
//   single: { container_path, container_uuid, count, updated, webhook_urls }
//   all:    { all, updated }

interface WrkqContainerDeleteParams {
  container?: string; path?: string; project?: string;
  expectEtag?: number;     // optional etag CAS
  actor?: string;
}

interface WrkqContainerArchiveParams {
  container?: string; path?: string; project?: string;
  expectEtag?: number;     // optional etag CAS
  actor?: string;
}

interface WrkqContainerRestoreParams {
  container?: string; path?: string; project?: string;
  actor?: string;
}

interface WrkqContainerDeleteRecursiveParams {
  container?: string; path?: string; project?: string;
  dryRun?: boolean;        // phase 1: return impact, no mutation
  expectEtag?: number;     // root-container etag CAS
  expected?: {             // phase 2 (commit): impact CAS / race guard
    containers: number;    // recursive descendant count INCLUDING the target
    tasks: number;
    attachments: number;
    bytes: number;
  };
  actor?: string;
}

// dryRun shape: { container, containers, tasks, attachments, bytes }
// commit shape: { deleted, containersDeleted, tasksDeleted, attachmentsDeleted,
//                 bytesFreed, fileCleanupErrors? }
interface WrkqContainerDeleteRecursiveResult { /* see above */ }
```

`container.show` resolves by `path` or `project`; a miss → `WRKQ_NOT_FOUND`.

Campaign lifecycle is `plain -> draft|active`, `draft -> active|cancelled`, and
`active -> completed|cancelled`. Draft campaigns can accept resident and
explicitly enrolled tasks. Completed/cancelled campaigns retain current members
but reject new create, move, copy, and enrollment admissions; members may still
move or unenroll out. Campaign labels have the exact task-label wire semantics:
ordered strings preserve whitespace, case, order, and duplicates; `[]` clears
and `null` is invalid. Labels are mutated only by campaign convert/update;
`wrkq.container.update` remains the narrow slug/title patch.

`wrkq.container.campaignPortfolio` returns the complete selected aggregate in
one read transaction. It has no cursor and includes no member identities.
Omitted `states` selects draft+active and archived containers are excluded by
default. Rows sort by `createdAt DESC, uuid ASC`. Footprint groups effective
members by stable top-level `kind=project` identity.
`lastActivityAt` is exactly the maximum of the campaign container's
`updated_at` and its current effective members' `updated_at`. Consumers use
`timelineView` lazily for member identities and must derive expanded grouping
from that returned member list.

`wrkq.container.timelineView` is the single server-owned composite snapshot for
plain containers and campaign-adorned containers. Selector resolution, base
content, nullable campaign adornment, current effective members with stable
top-level project identity, footprint, last activity, rollup, missing-outcome
diagnostics, open `awaiting-lance` decisions, the event
high-water mark, and the requested event page are read in one database
transaction. Continuation cursors carry `snapshotEventId` and the last emitted
event id, so concurrent appends never enter later pages of an existing
snapshot. Entries are ordered solely by `event_log.id`.

Historical affiliation comes only from the immutable `campaign_uuid` and
`container_uuid` stamps captured in each event payload, never from current task
membership. The task-state projection admits exactly state-bearing
`task.updated`, `task.archived`, `task.deleted`, `task.restored`, and
`task.purged`; it deliberately excludes claim, release, unblocked, moved,
copied, created, and non-state update events. The other discriminants are
`comment.created` → `comment`, `task.outcome_set` → `task.outcome`, and
`container.campaign_state_changed` → `container.state`.

An ad-hoc room has no owning task or container. At envelope creation only, each
project-bearing endpoint scope is resolved to its current top-level project UUID
and stored as a nullable, non-owning historical stamp. A stamped ad-hoc fan-out
appears once in every matching endpoint project's timeline as `type: "message"`,
`membership: "participant"`, and no task path. Reads compare UUID stamps only:
room membership, delivery state, later project renames, and slug reuse cannot
move a message; pre-stamp rows remain excluded.

`wrkq.container.move` backs the container-source branch of legacy `wrkq mv`. It is
deliberately **separate** from `wrkq.container.update`: update remains the narrow
slug/title surface for `rename-container`, while move handles the legacy `mv`
command's parent/slug semantics. With `destinationIsContainer=true`, the server
resolves `destination` as an existing container and moves the source under it via
the store's `container.moved` path. Otherwise, `destination` is treated as a new
path: the server resolves the parent container plus final slug, performs the
legacy sibling-conflict check, then updates `slug` and `parent_uuid` in one store
update. `dryRun` performs the same validation without mutating. The CLI mirror
owns project-root scoping, source-type probing (task first, then container), and
legacy output rendering.

`wrkq.container.update` renames a container **in place** — the FIRST patch surface
is deliberately **NARROW**: only `{ slug?, title? }` (T-05112 daedalus ruling
hrcchat#10196). It is **identity-preserving**: the container's UUID, friendly ID,
children, and history all survive (an in-place `UPDATE`, never delete+recreate),
and `v_container_paths` rebuilds so the container's path and all descendant paths
reflect the new slug. The slug is normalized + validated **server-side**; the
method records attribution and logs a `container.updated` event (carrying the
changed fields + bumped etag). Error mapping is **typed** (never a raw store leak):

- empty / absent patch, an unknown patch key (`kind`/`parentUuid`/`webhookUrls`/
  `archived`/…), or an invalid slug → `WRKQ_VALIDATION`;
- a slug collision with an existing sibling (unique-in-parent) → `WRKQ_CONFLICT`
  with a **stable, implementation-free** message
  (`container slug already exists in parent`) — the raw SQLite UNIQUE-constraint /
  store text (`UNIQUE constraint failed: containers.parent_uuid, containers.slug`)
  is NEVER leaked;
- a stale `expectEtag` → `WRKQ_CONFLICT` (`container etag precondition failed`,
  with `currentEtag` in the error data);
- an unresolvable `container` selector → `WRKQ_NOT_FOUND`.

Adding any field beyond `slug`/`title` (kind, parent, webhook URLs, archive state,
…) requires **explicit separate daedalus review** — do not widen this method into
an overbroad mutation sink. `wrkq rename-container` mirrors it: the CLI owns the
`--dry-run` rendering and the project-root scoping of the container selector; the
slug/title patch + CAS + event are server-owned. The method is **non-destructive**
(no prompt).

`wrkq.container.webhookSet` is the dedicated compatibility mutation for
`wrkq container set`, not an extension of `wrkq.container.update`. It updates only
`webhook_urls` on one resolved container or applies an add/remove delta to all
non-archived containers. Each entry is a bare URL string or a
`{ url, events }` object narrowed to event classes (`task` | `workflow` |
`container`, `*` / `all`) or exact event names — the same grammar the dispatcher
reads, so class-isolated subscriptions are writable from every client. Event
names are trimmed and required to be non-empty but are otherwise not validated
against a vocabulary. Replacement and added URLs are validated as http/https URLs
with a host; removals match by URL (bare or structured) and are not URL-validated,
matching legacy. The server records attribution and emits the normal
`container.updated` event through the store update path. The CLI mirror owns
legacy flag precedence, project-root scoping for the single-container selector,
and TTY vs non-TTY rendering.

`wrkq.container.archive` soft-archives one resolved container by setting
`archived_at` and logging `container.archived`. In the same transaction it
cancels every resident task in `idea`, `draft`, `open`, `in_progress`, or
`blocked` across the complete descendant-container subtree. Each task changed by
that cascade receives a reserved `_wrkq_archive_cascade` meta marker containing
the root container UUID, archive event id, and its exact prior state. The
operation remains valid on an already-archived container so newly live
stragglers are cancelled. It never recursively deletes. `wrkq rm <container>
--purge` uses
`wrkq.container.delete`, which remains empty-only; recursive subtree purge stays
on `wrkq.container.deleteRecursive` via `wrkq rmdir --force`.

`wrkq.container.restore` clears `archived_at` for one resolved container and logs
`container.restored` with the legacy `{"action":"restored"}` payload. It does not
bump the container etag, matching legacy restore behavior. In that same
transaction it restores exactly the still-cancelled resident descendant tasks
whose cascade marker names this container UUID, to their recorded prior states,
then removes only the reserved marker. Pre-existing cancelled tasks have no
marker and remain cancelled. The `wrkq restore` mirror calls `wrkq.task.restore`
first so task flag validation precedence remains unchanged; only a genuine task
miss falls through to this container method.

`wrkq.container.delete` hard-deletes an EMPTY container (root rejected →
`WRKQ_VALIDATION`; non-empty → `WRKQ_VALIDATION` "not empty"). `wrkq rmdir`
(no `--force`) mirrors it.

`wrkq.container.deleteRecursive` is the **TWO-PHASE** destructive subtree purge
per the **caller-owned-confirmation** invariant — there is NO one-call recursive
delete:

1. **`dryRun: true`** preflights and returns the impact `{ containers, tasks,
   attachments, bytes }` (recursive; `containers` INCLUDES the target itself) with
   no mutation.
2. The CLI mirror (`wrkq rmdir --force`) renders the legacy WARNING block from the
   impact and prompts `Are you sure? (yes/no):` (requiring EXACTLY `yes`) — only
   when the container is non-empty — then **commits** by echoing
   `expected: { … }` with the exact preflight numbers. The server recomputes the
   impact inside the delete transaction and compares: a mismatch (concurrent
   change between preflight and commit) → `WRKQ_CONFLICT` (the race guard).
   Commit cleans attachment files after the DB commit. Root rejected.

The server is non-interactive end-to-end: it never prompts or reads stdin; the
disposition is fully determined by `dryRun`/`expected`.

#### Global webhook methods

```
wrkq.webhook.add
wrkq.webhook.remove
wrkq.webhook.listView  [CLI compatibility list projection]
```

These manage the **GLOBAL** webhook subscriptions — URLs stored on the
**singleton root container** (`kind='root'`) and inherited by every project via
the container chain. This is a **DEDICATED** family (T-05119 daedalus #10211),
deliberately **separate** from `wrkq.container.update`: that method's patch surface
stays narrow (`{ slug?, title? }` only) and **rejects** `webhookUrls`, so webhook
mutation does not reopen the overbroad-mutation-sink it was kept narrow to avoid.
The server owns the root resolution, URL validation, the idempotent add/remove
delta, and the `webhook_urls` write + attribution + `container.updated` event.

```ts
interface WrkqWebhookMutateParams {
  url: string;             // the single webhook target
  expectEtag?: number;     // OPTIONAL root-container etag CAS; stale → WRKQ_CONFLICT
  actor?: string;
}
// returns the legacy MUTATION RESULT in MAP-ALPHABETICAL key order (built from a
// map, NOT a struct — this OVERRIDES the struct-field-order convention):
//   changed:   { changed: true,  count, target, webhook_urls }
//   no-change: { changed: false, webhook_urls }
// The global family is URL-only, but it PRESERVES any structured entry written on
// the root by `container set`: webhook_urls may therefore contain { url, events }
// objects, and add/remove key on the URL.

interface WrkqWebhookListViewParams {}   // empty
interface WebhookRow { url: string }      // legacy {url:<value>} row
// wrkq.webhook.listView returns WebhookRow[] in stored order
```

- **`wrkq.webhook.add`** validates the URL server-side (http/https with a host); an
  invalid URL → `WRKQ_VALIDATION` (message `invalid webhook url: <url>`). It is
  **idempotent**: adding an already-present URL is a no-change.
- **`wrkq.webhook.remove`** removes by **exact match** (no validation, matching
  legacy); removing an absent URL is a no-change.
- The optional **`expectEtag`** is a CAS over the **root container's** etag. It is
  **OFF by default** (absent → legacy no-CAS last-writer-wins). The `wrkq webhook`
  CLI mirror NEVER sends it, so it is **byte-for-byte** with legacy; a raw RPC
  caller MAY opt in to reduce the concurrent last-writer-wins risk (a stale etag →
  `WRKQ_CONFLICT`).

Webhook deliveries use schema_version `2`. Task mutations continue to use the
legacy snake_case event names (`created`, `updated`, `moved`, `archived`,
`purged`, `unblocked`, etc.). wrkf workflow mutations publish through the same
webhook path with distinct event names:

- `workflow_attached` for persisted `workflow.attached`
- `workflow_transitioned` for persisted `workflow.transitioned`

The workflow payload keeps the task fields populated and adds:
`subject.{ticket_id,ticket_uuid,workflow_instance_id}` plus a `workflow` object
with `instance_id`, wrkf `event_id`/`event_seq`, `schema_version:
"wrkf.workflow-event.v0"`, `type`, `transition`, `outcome`, `from`, `to`,
`principal_ref`, `role`, `run_id`, revision fields, task-doc hash fields, and
`context_hash`. Bare webhook URL strings receive all event families. A stored
object entry can opt into workflow events without forcing task-only subscribers to
receive them:

```json
[
  "https://task-only.example/hook",
  {"url":"https://workflow.example/hook","events":["workflow.*"]}
]
```

`wrkq webhook` (list / add / rm) mirrors this family: the CLI owns ONLY the TTY vs
non-TTY output rendering (non-TTY list = one `{"url":<value>}` NDJSON line per URL;
non-TTY add/rm = the indented map-alphabetical mutation JSON; TTY = the legacy human
lines). There is **no** `--project` scoping (the target is always the root) and
**no** `--if-match` flag (legacy has no CAS here).

Campaign state transitions use the separate, container-native
`wrkq.campaign-transition.v1` payload (`CampaignPayload` in
`internal/webhooks/webhooks.go`). They are post-commit best-effort hints with the
committed event id as the idempotency key. The `container` subscription family
is disjoint from `task`; bare/empty/all subscriptions continue to receive every
family. There is no webhook outbox, so a consumer that must not miss a
transition reads the event log.

#### Task-workflow methods

```
wrkq.workflow.attach    [required]
wrkq.workflow.inspect   [required]
wrkq.workflow.instances [required]
wrkq.workflow.timeline  [required]
wrkq.workflow.refresh
wrkq.workflow.syncMeta
```

Workflow attachment is a `wrkq` verb because it mutates the task/workflow
binding. There must be no `wrkf.task.attach` or `wrkf.workflow.attach` method.

```ts
interface WrkqWorkflowAttachParams {
  task: string;
  workflow: string;      // template ref, e.g. "code_change@1"
  supersede?: boolean;   // explicit live-generation replacement opt-in
  predecessorInstanceId?: string; // required with supersede
  predecessorRevision?: number;   // required with supersede
  attachDiscontinued?: boolean;   // explicit discontinued-version override
  actor?: string;
  idempotencyKey?: string;
}

interface WrkqWorkflowAttachResult {
  task: WrkqTask;
  instance: WrkfInstance;
  attached: boolean;     // true = newly attached, false = already existed
}

interface WrkqWorkflowInspectParams { task: string }

interface WrkqWorkflowInstancesParams { task: string }

interface WrkqWorkflowInstancesResult {
  instances: WrkfInstance[];
}

interface WrkqWorkflowTimelineParams { task: string }

interface WrkqWorkflowSyncMetaParams { task?: string; actor?: string }
interface WrkqWorkflowSyncMetaResult { synced: number }
```

`wrkq.workflow.syncMeta` is the explicit task-owned projection repair method;
there is no `wrkf.task.syncMeta` alias.

`wrkq.workflow.inspect` remains the singleton accessor and returns
`{instance: WrkfInstance}`; its typed not-found behavior is unchanged.
`wrkq.workflow.instances {task}` is the additive list accessor. A known task
with no workflow history returns `{instances:[]}`; an unknown task returns
typed `WRKQ_NOT_FOUND`. A populated task returns every generation, including
closed and superseded history, ordered by non-closed first, then
`createdAt DESC`, then `id DESC`. Element zero therefore agrees with singleton
inspect. There is no `wrkf.task.instances` method.

The CLI exposes the list as `wrkf task instances TASK --json`. JSON is the
stable indented envelope. Without `--json`, an empty list prints
`No workflow instances.`; populated output is one tab-separated
`id status phase template@version createdAt` row per instance and is
presentation-only.

#### Search + index methods

```
wrkq.search.listView    [CLI compatibility search read model — see search note]
wrkq.index.status       [server-owned sidecar status]
wrkq.index.update       [server-owned incremental index]
wrkq.index.rebuild      [server-owned full rebuild]
wrkq.index.vacuum       [server-owned sidecar VACUUM]
wrkq.index.pause        [server-owned indexing pause]
wrkq.index.resume       [server-owned indexing resume]
```

> **`wrkq.search.*` / `wrkq.index.*`** are the search + index family (T-05114,
> daedalus hrcchat#10211). The derived `<db>.search.sqlite` sidecar + the dense
> embedder are SERVER-OWNED and live BEHIND the RPC boundary. The server owns:
> opening + migrating the sidecar, freshness, FTS5/vec/lexical queries, RRF
> fusion, canonical filtering, status, and lifecycle mutation. `EnsureLlamaReady`
> MOVES to the server / index-lifecycle host — `wrkq.index.update` and
> `wrkq.index.rebuild` kickstart ONLY the SERVER host's configured embedder, NEVER
> the caller's launchd; if the server cannot ready its embedder, dense
> degrades/fails per the existing contract and never reaches back to the client.
> The CLI mirror owns project-root path scoping (paths are pre-scoped before the
> call) + presentation ONLY; the mirror MUST NOT open the sidecar or call
> `EnsureLlamaReady` (importguard-proven). The server index path defaults from the
> server DB config (`<db>.search.sqlite`), overridable by the server's
> `WRKQ_SEARCH_DB_PATH`. When search is disabled the methods report
> `WRKQ_VALIDATION` "search is disabled".
> A non-empty `labels` request is checked against canonical `tasks.labels` after
> candidate retrieval but before aggregation/sort/paging. Membership is exact
> and case-sensitive, all distinct requested values are required, duplicates are
> idempotent, and neither indexed label metadata nor matching prose can satisfy
> the predicate. `query` remains required.
>
> **Field order:** `WrkqSearchListView` reproduces the legacy `search.Response`
> STRUCT order; `WrkqSearchResult` the legacy `search.Result` STRUCT order;
> `WrkqIndexStatus` the legacy `indexdb.Status` STRUCT order (NOT alphabetical —
> these are legacy struct-marshal shapes). The lifecycle methods
> (update/rebuild/vacuum/pause/resume) return LEGACY map-shaped acks whose JSON
> keys are map-ALPHABETICAL (`rebuilt`/`status`, `updated`/`status`, `vacuumed`,
> `status`), with the nested `status` block in `indexdb.Status` struct order.

```ts
interface WrkqSearchListViewParams {
  query: string;
  paths?: string[];               // pre-scoped path prefixes (caller scopes)
  state?: string;                 // "" → open only; "all" → non-deleted
  kind?: string;
  labels?: string[];              // exact case-sensitive canonical membership; AND
  assigneePrincipalRef?: string;
  limit?: number;                 // default 20
  candidateLimit?: number;        // default 300
  sort?: string;                  // "relevance" (default) | "updated_at" | "created_at"
  reverse?: boolean;
  fresh?: boolean;                // WRKQ_VALIDATION if stale, rather than stale rows
  explain?: boolean;
}
// → WrkqSearchListView{ query, stale, status, results, total_matches, offset }
//   results: WrkqSearchResult[] (legacy search.Result struct order)
//   status:  WrkqIndexStatus    (legacy indexdb.Status struct order)

interface WrkqIndexLifecycleParams { foreground?: boolean }  // rebuild surface parity
// wrkq.index.status   → WrkqIndexStatus
// wrkq.index.update   → { status: WrkqIndexStatus, updated: true }   (map-alphabetical)
// wrkq.index.rebuild  → { rebuilt: true, status: WrkqIndexStatus }   (map-alphabetical)
// wrkq.index.vacuum   → { vacuumed: true }
// wrkq.index.pause    → { status: "paused" }
// wrkq.index.resume   → { status: "ready" }
```

### 6.3 wrkf namespace

#### Workflow template registry

```
wrkf.workflow.validate
wrkf.workflow.show
wrkf.workflow.list
wrkf.workflow.diff
wrkf.workflow.install   [required]
wrkf.workflow.discontinue
wrkf.workflow.reinstate
```

These are template registry operations. They do not attach a workflow to a task.

Template create/validation requests are content-bearing; the server never
interprets a caller path:

```ts
interface WrkfWorkflowContentParams {
  body: string;
  sourceName?: string; // diagnostic label only
}
interface WrkfWorkflowDiffParams {
  oldBody: string;
  newBody: string;
  oldSourceName?: string;
  newSourceName?: string;
}
interface WrkfWorkflowInstallParams extends WrkfWorkflowContentParams {
  principal_ref?: string;
}
```

`validate` takes `WrkfWorkflowContentParams`; `install` takes
`WrkfWorkflowInstallParams`; `diff` takes `WrkfWorkflowDiffParams`. The deleted
`path`/`oldPath`/`newPath` request variant is not accepted. Each decoded body is
limited to 1 MiB, diff bodies to 2 MiB aggregate, and HTTP `/v1/rpc` envelopes
to 8 MiB.

`wrkf.workflow.discontinue` and `wrkf.workflow.reinstate` take
`{ ref: "id@version", principal_ref?: string }` and return the current
`WrkfWorkflowShowResult { template, hash, discontinuedAt?, discontinuedBy? }`.
`WrkfWorkflowTemplateSummary` carries the same optional marker fields.
Discontinuation belongs to the exact registry key `id@version`, not its hash:
idempotent install, same-version built-in supersede, and catalog amendment
preserve the marker; only reinstate clears it. No registry event is emitted.

`wrkq.workflow.attach` performs template lookup, discontinued guard, and
instance insert in one IMMEDIATE transaction. It refuses a marked version
unless `attachDiscontinued` is true. Existing instances remain operable, and
attachment authority is not duplicated under `wrkf.*`.

Hook/check/effect execution selects hook specs from the attached template
version's stored `hook_catalog_json`. A daemon-configured deployed catalog must
match the stored `hook_catalog_hash` or execution fails closed. The configured
catalog supplies the executable bundle root; it cannot replace stored law.
Remote callers cannot pass `--hook-catalog`; `hook list/show` report the
daemon's active catalog. The HTTP daemon reads only an explicit
`WRKF_HOOK_CATALOG` path and never performs workspace/home autodiscovery.

#### Instance state access

Use `instance`, not `task`, for wrkf-side workflow instance inspection:

```
wrkf.instance.show   [required]
wrkf.instance.next   [required]
wrkf.instance.cancel [required]
```

```ts
interface WrkfInstanceShowParams {
  instanceId?: string;
  task?: string;
  // At least one must be supplied.
}

interface WrkfInstanceNextParams {
  instanceId?: string;
  task?: string;
  role?: string;
}

interface WrkfInstanceCancelParams {
  instanceId?: string;
  task?: string;
  expectRevision?: number;
  explanation?: string;
  principal_ref?: string;
  role?: string;
}

interface WrkfTerminalizedRunSummary {
  runId: string;
  status: string;
  completedAt: string;
  terminalResult: string; // deterministic cause metadata; never a bearer token
}

interface WrkfInstanceCancelResult {
  task: string;
  instanceId: string;
  state: WrkfState;
  revision: number;
  eventId: string;
  effects: WrkfEffect[];
  terminalizedRuns: WrkfTerminalizedRunSummary[];
  instance?: WrkfInstance;
}
```

`wrkf.instance.cancel` accepts only an active, unsuspended instance. Task and
instance selectors use the ordinary exact-match rule, and `expectRevision` is
the ordinary revision CAS. In one IMMEDIATE transaction it closes the instance
as cancelled, terminalizes every active run with status `cancelled`, clears
every bearer token, emits one `workflow.run_finished` event per affected run
plus `workflow.instance_cancelled`, creates template cancel effects, and updates
task workflow metadata. A suspended instance returns `WRKF_SUSPENDED` with the
matching suspension id and recovery through `wrkf suspension resolve
SUSPENSION_ID --disposition cancel`; a closed/non-active instance returns a
typed state refusal. Builtin effects retain the standard post-commit partial
result semantics.

`wrkf.suspension.resolve` keeps its matching suspension-id and revision gates.
`resume` clears only the suspension and preserves every active run authority
field. `close|cancel` use the same atomic run terminalization fence as instance
cancel. Its result adds `terminalizedRuns` for terminal dispositions (empty or
omitted for resume), and its event payload records the terminalized count and
token-free summaries.

Do **not** expose `wrkf.task.inspect`, `wrkf.task.timeline`, `wrkf.task.refresh`,
or `wrkf.task.syncMeta`.

#### Evidence

```
wrkf.evidence.add     [required]
wrkf.evidence.list
wrkf.evidence.show
wrkf.evidence.suggest
wrkf.evidence.schema
wrkf.ledger.append    [required]
wrkf.ledger.list
```

```ts
interface WrkfEvidenceAddParams {
  task?: string;
  instanceId?: string;
  kind: string;
  ref?: string;
  summary?: string;
  facts?: Record<string, unknown>;
  data?: unknown;
  principal_ref?: string;
  role?: string;
  runId?: string;        // persisted; see §8.7
  idempotencyKey?: string;
}
```

`wrkf.evidence.schema { task, kind }` returns the template-declared
`WrkfEvidenceSchema` for that evidence kind.

#### Ledger

```
wrkf.ledger.append    [required]
wrkf.ledger.list
```

`ledger.append` accepts `{ taskId, kind, aboutPrincipalRef, body? }`. The server stamps
`seq`, `ts`, and `writtenBy` from its resolved canonical caller; `writtenBy` is not an
input field. `ledger.list` accepts `{ taskId?, aboutPrincipalRef?, kind?, since?, until?,
limit?, cursor? }`. Task replay is `(instanceId, seq)` ascending. Cross-instance projections
use the opaque cursor for `(ts, instanceId, seq)` ascending and require `aboutPrincipalRef`.

`runId` must be persisted to the evidence row and returned in the evidence DTO.

#### Event Query

```
wrkf.event.query   [required]
```

`wrkf.event.query` is a replayable read-model over durable workflow events. It
returns one item per admitted workflow event in stable
`(created_at, id)` order. It is not a SQL-shaped event dump; callers filter
through typed workflow/task/project/role fields.

```ts
interface WrkfEventQueryParams {
  eventType?: "workflow.transitioned" | "workflow.suspended" |
    "workflow.suspension_resolved" | "workflow.instance_cancelled";
  project?: string;                    // project uuid, id, or slug
  fromPhase?: string;
  toPhase?: string;
  riskClass?: string;
  riskClasses?: string[];
  excludeRiskClass?: string;
  excludeRiskClasses?: string[];
  boundRole?: string;                  // current wrkf role binding required
  includeRoleBindings?: boolean;       // include all current bindings
  limit?: number;                      // capped by server
  cursor?: string;                     // opaque nextCursor from prior page
}

interface WrkfEventQueryResult {
  items: WrkfQueriedEvent[];
  nextCursor?: string;
  hasMore: boolean;
}

interface WrkfQueriedEvent {
  id: string;                          // durable workflow event id
  eventType: "workflow.transitioned" | "workflow.suspended" |
    "workflow.suspension_resolved" | "workflow.instance_cancelled";
  instanceId: string;
  seq: number;
  task: {
    uuid: string;
    id: string;
    slug?: string;
    ref?: string;
    projectUuid?: string;
    projectId?: string;
    projectSlug?: string;
    riskClass?: string;
  };
  transition?: string;
  outcome?: string;
  from?: WrkfState;
  to?: WrkfState;
  fromPhase?: string;
  toPhase?: string;
  occurredAt: string;
  principal_ref?: string;
  role?: string;
  suspension?: WrkfSuspension;
  disposition?: "resume" | "close" | "cancel";
  beforeRevision: number;
  afterRevision: number;
  matchingRoleBindings: WrkfRoleBinding[];
  roleBindings?: WrkfRoleBinding[];
  payload?: Record<string, unknown>;
}
```

`boundRole` and `matchingRoleBindings` use current `workflow_role_bindings` at
query time. They are current eligibility, not an event-time snapshot. Legacy
`task_role_assignments` do not qualify for this contract. Multiple bindings for
the same role return one event item with `matchingRoleBindings` sorted
deterministically; consumers must key downstream delivery by `event.id`.

#### Obligations

```
wrkf.obligation.list
wrkf.obligation.show
wrkf.obligation.satisfy
wrkf.obligation.waive
wrkf.obligation.cancel
wrkf.obligation.create
```

`wrkf.obligation.create` accepts `{ task, kind, ownerRole?, ownerActor?,
blocking?, reason? }` and returns the created obligation.

#### Supervisor and bounded watch reads

```
wrkf.supervisor.call
wrkf.supervisor.escalate
wrkf.watch.snapshot
wrkf.watch.events
```

Supervisor methods accept `{ task, reason? }` and return the pending effect.
`wrkf.watch.snapshot { selector, until? }` returns one durable predicate
snapshot. `wrkf.watch.events { selector, afterCursor?, limit? }` returns
`{ events, nextCursor }`; the server caps pages at 500 and never waits. The
opaque cursor binds the resolved target kind plus `instanceId`/`runId` and
sequence. If a task selector advances to a successor instance, the identity
mismatch resets the page sequence to zero so early successor events are not
suppressed. Poll interval, timeout, predicate loop, terminal output, and exit
status remain client-owned.

#### Checks and hooks

```
wrkf.check.preflight
wrkf.check.run
wrkf.check.show
wrkf.check.list
wrkf.hook.list
wrkf.hook.show
wrkf.hook.run
```

Hook output must go to stderr or structured RPC result fields. Never raw stdout.

wrkqd runs RPC handlers concurrently (T-09997): no lock serializes one
request behind another. SQLite serializes writes (`_txlock=immediate` +
`busy_timeout`); pure reads are bounded by a 20-second deadline (`WORKRPC_TIMEOUT`). Only the
stdio transport, where process stdout can be the frame channel, swaps stdout
per request, and it exempts hook/check/effect execution from that swap. The daemon refuses a deployed
hook whose effective timeout exceeds 25 seconds (`timeoutMs` absent/zero means
the five-minute local default and is therefore also refused remotely). This
ceiling stays below the daemon's 30-second response deadline. Refusal happens
before check persistence or effect claiming, and request cancellation stops a
running hook before any post-execution persistence.

#### Transitions

```
wrkf.transition.apply   [required]
```

```ts
interface WrkfTransitionApplyParams {
  task?: string;
  instanceId?: string;
  // At least one of task/instanceId required.
  // If both supplied, must resolve to same instance.
  transition: string;
  role?: string;
  principal_ref?: string;
  expectRevision?: number;   // sole CAS token; see §8.3
  idempotencyKey?: string;
  checkIds?: string[];        // persisted runs returned by wrkf.check.run
  dryRun?: boolean;
}

interface WrkfTransitionResult {
  task: string;
  instanceId: string;
  state: WrkfState;
  revision: number;
  eventId: string;
  effects: WrkfEffect[];
  obligations: WrkfObligation[];
}
```

`wrkf.transition.apply` never executes hooks and rejects `runChecks: true` with
`WRKF_VALIDATION`. `wrkf transition --run-checks` is client orchestration: it
first calls `wrkf.check.run`, then passes every returned persisted run id in
`checkIds` to `wrkf.transition.apply`. The committing transaction recomputes
each run's input hash against current task/evidence/obligation state, so a
change between those calls closes as a blocked transition rather than consuming
a stale verdict. No external process runs while the transition holds the SQLite
writer transaction.

#### Runs

```
wrkf.run.start         [required]
wrkf.run.bindExternal
wrkf.run.finish
wrkf.run.fail
wrkf.run.show
wrkf.run.list
```

```ts
interface WrkfRunStartParams {
  task?: string;
  instanceId?: string;
  role?: string;
  principal_ref?: string;
  idempotencyKey?: string;
  deliveryRef?: string;
  lane?: string;
  externalRunRef?: string;
}
```

#### Actions (low-ceremony composition)

The `wrkf.action.*` surface composes the run / evidence / transition primitives
into single semantic task-lifecycle calls. It is not a second ledger: an action
run *is* a `workflow_runs` row (carrying a semantic `action` label), evidence is
recorded via `wrkf.evidence.add`, and state moves go through `wrkf.transition.apply`.
When no workflow is attached and none is supplied, the built-in
`wrkq-simple-task@5` workflow is installed and attached automatically. The action
surface never reads or writes legacy task scalar linkage fields.

```
wrkf.action.start
wrkf.action.bindExternal
wrkf.action.complete
wrkf.action.fail
wrkf.action.show
wrkf.action.list
```

```ts
interface WrkfActionStartParams {
  task?: string;
  instanceId?: string;
  workflow?: string;            // defaults to built-in wrkq-simple-task@5
  action: "triage" | "implement" | "review" | "verify" | (string & {});
  role?: string;                // defaults from action (triage→triager, ...)
  principal_ref?: string;
  lane?: string;                // defaults from action
  deliveryRef?: string | object;
  externalRunRef?: string;
  idempotencyKey?: string;
}

interface WrkfActionRun {
  actionRunId: string;          // == runId (workflow_runs.id)
  runId: string;
  task: string;
  instanceId: string;
  workflow: { id: string; version: string; hash?: string };
  action: string;
  role: string;
  principal_ref?: string;
  lane?: string;
  deliveryRef?: string;
  externalRunRef?: string;      // HRC bindings standardized as hrc:<runId>
  status: string;
  startedAt: string;
  completedAt?: string;
  terminalResult?: string;
  evidenceIds?: string[];       // run-linked (show/list)
  evidenceKinds?: string[];
  transitionEventIds?: string[];
}

interface WrkfActionCompleteParams {
  actionRunId: string;
  evidence?: {                  // default kind <action>_result, ref wrkf-action:<id>
    kind?: string; ref?: string; summary?: string;
    facts?: object; data?: object; contentHash?: string; idempotencyKey?: string;
  };
  transition?: string | false;  // omit: default-resolve; false: skip
  transitionIdempotencyKey?: string;
  runSummary?: string;
}

interface WrkfActionListParams {
  task?: string;
  instanceId?: string;
  includeClosedInstances?: boolean;   // span all instances of the task
  status?: string;
  action?: string;
  limit?: number;
  cursor?: string;
}
```

#### Effects

```
wrkf.effect.list
wrkf.effect.show
wrkf.effect.claim      [required]
wrkf.effect.ack
wrkf.effect.fail
wrkf.effect.retry
wrkf.effect.deliver
```

`wrkf.effect.ack` and `wrkf.effect.fail` accept optional `force: true` for the
operator override exposed by the CLI. Without it, `leaseToken` remains the
authority gate.

---

## 7. DTO reference

Canonical wrkq resource DTOs generally use **camelCase** JSON field names.
Compatibility projections retain legacy snake_case keys; workflow DTOs and
provenance fields also retain the explicitly cataloged tags (for example
`principal_ref`). The registered Go DTO types in `internal/workrpc/schema.go`
and their reflected schema hash define the exact wire shape; do not infer tags
by applying a casing rule to internal field names.

Named DTOs required (no `Record<string, any>` for stable resources):

```
WrkqTask
WrkqTaskListResult
WrkqComment
WrkqCommentListResult
WrkqAttachment
WrkqRelation
WrkqWorkflowAttachResult
WrkqWorkflowInspectResult
WrkqWorkflowInstancesResult
WrkqWorkflowSyncMetaResult
WrkfInstance
WrkfEvent
WrkfEvidence
WrkfEvidenceSchema
WrkfObligation
WrkfEffect
WrkfRun
WrkfCheckRun
WrkfTransitionResult
WrkfWorkflowTemplateSummary
WrkfWorkflowListResult
WrkfWorkflowShowResult
WrkfInstallResult
WrkfDiffResult
WrkfSuggestResult
WrkfEffectClaimResult
WrkfWatchSnapshot
WrkfWatchEventsResult
```

Raw `Record<string, unknown>` is acceptable for explicit metadata/template/
facts/data fields only.

---

## 8. Idempotency semantics

### 8.1 wrkq task update CAS

`wrkq.task.update` supports `expectEtag`. If supplied, the update is atomic:

```sql
UPDATE tasks SET ... WHERE uuid = ? AND etag = ?
```

Rows affected = 0 returns `WRKQ_CONFLICT` with current etag when available.

### 8.2 wrkq idempotency

These wrkq mutations enforce replay when a non-empty `idempotencyKey` is supplied:

```
wrkq.task.create
wrkq.task.createLinked
wrkq.task.createFromWorkstream
wrkq.workstream.linkTask
wrkq.task.update
wrkq.task.copy
wrkq.comment.add
wrkq.attachment.add
wrkq.attachment.addBytes
wrkq.relation.add
wrkq.container.update
wrkq.workflow.attach
```

Replay semantics:

```
same namespace + same key + same canonical request hash → original result
same namespace + same key + different canonical request hash → WRKQ_CONFLICT
```

Workflow-attach replay returns the stored task/instance with `attached: false`.

`wrkq.comment.add` supports a receipt-presence check for an existing key in
its comment-add namespace. In an authenticated WorkRPC session, supply only
`body` (a non-empty internal marker) and `idempotencyKey`. The owner checks
the receipt before requiring a task or container. `WRKQ_CONFLICT` with the
same `data.idempotencyKey` means a receipt exists. `WRKQ_VALIDATION` with
`data.fields: ["task", "container"]` means there is no receipt for the key.
Treat any other response as unresolved. This check creates no comment, event,
or receipt. It reports presence at the time of the check. Callers still use
`comment.add` with a parent to publish or replay the actual comment.

`wrkq.task.update` checks its owner receipt before resolving the task selector
or evaluating its current etag. Repeating the same key and canonical request,
including the original `expectEtag`, returns the original committed task DTO,
even after later edits. A fresh key with a stale fence still refuses
`WRKQ_CONFLICT`; changing any request field under an existing key also refuses
`WRKQ_CONFLICT`. Effective caller principal, scope and authenticated node bind
the receipt; claim credentials remain part of the request hash. Attribution is
validated before replay. A new claimed-task completion still checks the current
holder inside the mutation transaction.

Task-update receipt lookup, mutation, event rows, result snapshot and receipt
storage share one `BEGIN IMMEDIATE` transaction. Concurrent identical requests
perform one mutation, and any failure rolls back both receipt and mutation.
Replay produces no extra event or webhook. Other methods retain their individual
transaction/replay mechanisms; an accepted DTO field alone does not establish
atomic replay for another method. See `internal/wrkqapi/task_update.go` and
`internal/store/task_update.go`.

#### Workstream coverage

`wrkq.task.createLinked` accepts the flat create request and atomically creates
the task and appends its ID to the workstream's `covers.tasks`.
`wrkq.workstream.linkTask` appends the ID of an existing task. Both require a
nonempty key and an exact canonical W-id or legacy T-id of a nonterminal
workstream. An existing subject requires an exact T-id, including named
subtasks, and may be from any project or a terminal state other than deleted.
The subject must be a task distinct from the workstream. The add preserves
`covers.container` and existing task IDs in order, including unresolved IDs.
An already-covered subject under a fresh key returns `added: false` with the
current snapshot and emits no workstream edit. Legacy `wrkq.task.update` still
supports replacing or clearing covers with an optional etag fence.

`wrkq.task.createFromWorkstream` uses the same flat request and atomic add
for kernel automatic creation. The bound caller scope must name the exact
canonical W-id. A fresh create returns the task and workstream with
`legacyReplay: false`. During cutover it may replay a matching ordinary
create receipt when the original `task.created` event records the same
creator principal and normalized scope. Such a replay returns the original
task and `legacyReplay: true`, with no workstream field. It preserves the
original receipt and leaves coverage and events untouched, even if the
workstream is no longer open or present. The legacy hash covers the original
ordinary parameters, including any requester fields. Legacy receipts have
no authenticated node identity.

The three create methods share a receipt namespace. The two workstream
create modes hash their mode, full request fields, effective writer principal
and scope, and authenticated node. The explicit link method binds the same
caller and node metadata in its own namespace. Changing a request or crossing
create modes under a used key returns `WRKQ_CONFLICT`, subject to the automatic
cutover replay above. Ordinary create retains its original hash and task result.
Successful replays return the committed snapshot before lifecycle or selector
checks. Attribution comes from the caller binding. A per-frame `principalRef`
on a linked create must agree with that binding.

Receipt lookup, task creation, workstream coverage, mutation events, and
snapshots commit under one SQLite writer transaction. Workstream edits emit
the existing `task.updated` event with the `covers` object. Webhook dispatch
follows commit. Clients and owner must activate with the same strict catalog
hash. An owner lacking these methods refuses them by name.

### 8.3 wrkf transition CAS

`wrkf.transition.apply` enforces `expectRevision` inside the
committing transaction (not as a preflight-only check):

```sql
BEGIN IMMEDIATE
  resolve instance
  check idempotency key + canonical request hash
  check role/guards/blockers/obligations
  UPDATE workflow_instances ... WHERE id=? AND revision=?
  verify rows affected = 1
  insert event/effects/obligations
  store committed TransitionResult for idempotency replay
  perform allowed task projection as internal transition side effect
COMMIT
```

Stale revision/context fails before any event/effect/obligation insert.

### 8.4 wrkf transition idempotency

Persist the committed `WrkfTransitionResult` keyed by `(instanceId, idempotencyKey)`.

Do not reconstruct from current tables — obligations/effects may have changed.

Same key + same canonical request hash → return original committed result.  
Same key + different canonical request hash → `WRKF_IDEMPOTENCY_MISMATCH`.

### 8.5 wrkf run idempotency

`wrkf.run.start` persists `idempotencyKey` and canonical request hash.  
`externalRunRef` must be unique when non-empty.

### 8.6 wrkf effect leases

```
- claim atomically selects deliverable effects and sets status='leased'
- claim writes leasedBy, leasedUntil, and leaseToken
- ack/fail require matching, unexpired leaseToken
- wrong or expired leaseToken → WRKF_LEASE_CONFLICT
- terminal paths clear lease fields
```

### 8.7 wrkf evidence idempotency

`wrkf.evidence.add` exposes `idempotencyKey`. An accepted key must be enforced;
silent acceptance of an unenforced key is forbidden.

Persist committed evidence keyed by `(instanceId, idempotencyKey)`. Canonical
request hash covers normalized params (`kind`, `ref`, `summary`, `facts`, `data`,
`principal_ref`, `role`, `runId`) excluding the key itself.

Replay semantics:

```
same (instanceId, key) + same hash → return original committed evidence; no-op
same (instanceId, key) + different hash → WRKF_IDEMPOTENCY_MISMATCH
```

Persistent evidence replay is implemented in `internal/workflow/evidence.go`
using `workflow_evidence_idempotency` in the evidence transaction.

### 8.8 Dual-selector mismatch

Any method accepting both `task` and `instanceId` must verify they resolve to
the same workflow instance before any read-modify-write, event, effect,
obligation, or task projection. Mismatch fails with `WRKF_VALIDATION` before
mutation begins. For mutating methods this check is part of the committing
transaction.

---

## 9. Negative tests (registry contract)

The test suite at `internal/workrpc/registry_contract_test.go` asserts the
following names are **absent** from the unified registry (dispatching an unknown
method returns method-not-found):

```
wrkf.task.attach
wrkf.task.inspect
wrkf.task.timeline
wrkf.task.refresh
wrkf.task.syncMeta
wrkf.workflow.attach
wrkf.initialize
```

And the following are **present**:

```
rpc.initialize
wrkq.task.create
wrkq.workflow.attach
wrkf.workflow.install
wrkf.workflow.discontinue
wrkf.workflow.reinstate
wrkf.transition.apply
wrkf.instance.show
wrkf.instance.next
wrkf.instance.cancel
wrkf.event.query
```

These are implemented registry tests, compiled with `wrkq_local`. The lists
above summarize the contract; the test and `registry.go` contain the maintained
required/forbidden sets.

---

## 10. Stdout discipline

The server must guarantee that nothing other than JSON-RPC 2.0 frames appears
on stdout:

- All handler output must be captured before writing
- Handlers and hooks that write to `os.Stdout` must be redirected to stderr
  before invocation
- The stdlib `fmt.Println` / `log.Println` paths must not reach the protocol
  stream

The tests at `internal/workrpc/server_contract_test.go` cover this invariant.

## Named subtasks (v1)

`wrkq.task.create` accepts `subtaskOwner` (ID/path/UUID) plus required `slug`.
It builds the composite ID on the server. These fields refuse `path`, `project`,
`parentTask` and `campaign`; `slug` without an owner is invalid. Unknown request
keys remain refused. Task create/list request DTOs are catalogued with the read
and write fields in the protocol schema hash and Go/TypeScript clients.

`wrkq.task.show` returns owner subtask summaries (ID, slug, title, state, claim
holder), `subtaskOwner` references, and `openSubtaskCount`. Compatibility cat
uses `subtask_owner_id`/`subtask_owner_uuid` beside child-task parent fields.
`wrkq.task.list` supports `subtasks`, `subtaskOwner`, and `ownerState`; the latter
requires subtasks and accepts `terminal` or one state. `lsView` accepts `subtasks`
with an owner path; `findListView` accepts `subtasks` and `ownerState`. Lists/tree
expose `open_subtask_count` computed with their query. Default container membership
excludes named subtasks. Search's `subtasks` opt-in includes their text. Rooms
expose `openSubtaskCount` and route their subjects through the owner effective room.

Ordinary task selectors in monitor event reads, history list/tail, room log task
filters and timeline/project-event filters cover the owner plus its subtasks;
subtask selectors remain exact and each event keeps its own task ID. State-only
predicates remain exact. These reads never apply task membership exclusion.
Webhook v2 adds optional `subtask_owner_id` and `subtask_owner_uuid` while keeping
`ticket_id` and `ticket_uuid` as the event's own task.


### Subject extension register (`wrkq.ext.*`)

Subjects use exactly one public ID field: `{task: "T-…"}`,
`{container: "P-…"}`, or `{room: "R-…"}`.

| Method | Parameters | Result |
|---|---|---|
| `wrkq.ext.put` | `subject, ns, kind, id, body, ifMatch?, principalRef?` | `{ext, created}` |
| `wrkq.ext.show` | `subject, ns, kind, id` | `{ext}` |
| `wrkq.ext.listView` | `subject?, ns?, kind?, subjectStates?, limit?, cursor?` | `{items, nextCursor}` |
| `wrkq.ext.delete` | `subject, ns, kind, id, ifMatch?` | `{deleted}` |

`ifMatch` omitted means last-writer-wins; zero means create-only; positive values
must match the extension's current etag. Each put increments its own etag. A row
carries its subject's public ID, never its UUID. List items carry a
`subject: {type, id, state}` descriptor. `subjectStates` is an array filtering the
subject task's state. Pagination uses an opaque `cursor`/`nextCursor`; the
maximum `limit` is 500.

Namespace and kind accept 1–4 dot-separated segments, each beginning lowercase,
alphanumeric, at most 64 characters per segment and 128 bytes total. IDs are
1–200 bytes without control characters. Body must be a JSON object at most
65,536 bytes; a task or room subject may hold at most 256 rows, and a container subject is not capped. Validation refuses
`ext_invalid`, quota refuses `ext_quota`, an unknown subject refuses `not_found`,
and a stale/create-only fence refuses `conflict`.

Writes use caller principal attribution and the `X-Wrkq-Scope-Ref` header. Each
admitted put/delete writes one event under its subject's resource type and UUID,
with event type `task.ext.put`/`task.ext.deleted` (or `container.`/`room.`) and
payload `{ns, kind, id, etag}`. The ledger excludes bodies. Extension writes do
not change the subject etag, updated time, or `taskDocHash`; they emit no webhook.

Task metadata is closed to the wrkq-owned top-level keys `workflow` and
`_wrkq_archive_cascade`. Task create/update refuses any other key with
`WRKQ_META_KEY_RESERVED` (`meta_key_reserved`) and guidance naming `wrkq ext put`.
This applies to structured `meta` and raw `metaRaw`, including a foreign key
carried unchanged or set to null, regardless of whether an extension exists.
Empty/null metadata clears and read-modify-write of the wrkq keys remain admitted.
The earlier conditional migrated-key mapping is removed. Migration 000073 strips
foreign keys after the recorded census and backup; it preserves wrkq values and
leaves clean rows untouched.

### Workstream task kind and coverage

`wrkq.task.create` and `wrkq.task.update` accept `kind: "workstream"` and optional
`covers: {container?: "P-…", tasks?: ["T-…"]}`. Each ID must exist or the call
refuses `not_found`. Explicit `covers: null` clears coverage; omission on update
leaves it unchanged. Coverage is fenced by the task etag and appears in task
DTOs, show/list/cat views, and the `task.updated` change payload, outside
`taskDocHash`. Setting coverage on another kind or changing away from workstream
while coverage remains set refuses `covers_requires_workstream`.
`wrkq.task.claim` refuses `workstream_not_claimable` for workstreams.
`wrkq.task.list {kind: "workstream"}` and
`wrkq.task.findListView {kind: "workstream"}` filter by the singular wire field
`kind`.


### Workstream set reads

These read-only methods are available through WorkRPC and the matching Go and TypeScript workstream clients. Each call uses one owner read snapshot. Completed, archived and cancelled workstreams remain readable, including legacy T-id workstreams. The batch reads omit unknown and deleted workstreams. Single-workstream reads return `WRKQ_NOT_FOUND` for those IDs.

| Method and parameters | Result |
| --- | --- |
| `taskSummary {workstreamIds}` | `{workstreams: [{workstreamId, coverageEtag, active, doneCount}]}` with directly covered active task rows and the exact terminal count. |
| `taskGraph {workstreamIds, originTaskIds?}` | `{workstreams: [{workstreamId, coverageEtag, active}], activeOrigins}` with active `{id, project}` selectors. Supply empty `workstreamIds` for an origin-only read. |
| `taskDone {workstreamId, cursor?, limit?}` | `{workstreamId, coverageEtag, doneCount, items, nextCursor?}` with terminal task rows in ascending binary canonical-ID order. The default page is 20 rows and the maximum is 200. |
| `timelineKeys {workstreamId}` | `{workstreamId, coverageEtag, sourceRevision, comments, tasks, actionLinks, evidence, attachments}`. The comment keys carry identity and reference tokens, plus image claim metadata when present. The task keys carry canonical IDs, timestamps, states and etags. Action links and evidence carry the existing ACP thread extension bodies or null. Attachment keys cover thread-owned attachments claimed by the visible thought comments. |
| `timelineRows {workstreamId, sourceRevision, commentIds, taskIds}` | `{sourceRevision, comments, tasks}` with up to 40 requested IDs combined. Matching live comments use the ordinary comment DTO and matching covered tasks use the plain task row. |

Coverage comes from exact public IDs in `covers.tasks`, with missing, deleted and workstream targets omitted. The coverage etag is the workstream's task etag. Active states are `idea`, `draft`, `open`, `in_progress` and `blocked`. Done states are `completed`, `archived` and `cancelled`. Graph traversal follows both ordinary and named edges through live terminal ancestors. Each selector uses the task's resident root project slug. Plain task rows carry `id`, `project`, `path`, `title`, `state`, `createdAt` and optional `completedAt`, `archivedAt`, `outcome` and `assigneePrincipalRef`.

Active summary rows also carry `updatedAt` (RFC3339) and, when claimed,
`claimedScope`. Both match `wrkq.task.show` for the task as observed in the
summary snapshot.

A Done cursor binds its workstream, exclusive ID boundary and the revision of the ordered terminal ID/state set and coverage etag. Title and outcome edits on covered tasks preserve the cursor. Timeline hydration checks the view-local source revision against the same snapshot it uses to return bodies. A changed fence returns `WRKQ_CONFLICT` with `data.reason = "cursor_changed"` and `data.retryable = true`, with no result rows. The client should restart the affected read from its first page or key projection.

### Envelope terminal event fields

`WrkqEnvelope` (including `wrkq.envelope.show`, room log/history, envelope
list/member pages, inbox views and disposition results) carries two optional
strings from its terminal event:

- `failureDetail` is the stored `detail` on `envelope.failed`, byte for byte,
  including the write-time UTF-8-safe byte bound. It is omitted when empty and
  for all other states. `failureReason` remains the class: `undeliverable`,
  `runtime_terminated`, `ignored`, `unconfirmed`, or legacy `legacy`.
- `dischargedBy` is the EN id in `discharged_by` on `envelope.acked`, recorded
  by explicit scoped discharge (`reason: reply_scoped`) and wide reply-is-ack
  (`reason: reply`). Each obligation names the reply addressed to its own sender,
  including fan-out and `--note` replies. Notes themselves are acknowledged with
  `note_recorded`, without a `dischargedBy`. Presentation, operator ack,
  `consumed_by_wait`, expiry, withdrawal and failure never supply this field.
  Historical replies without the event field omit it; no backfill or room-order
  inference is performed.

No column or migration is added. These fields share the existing terminal-event
lookup used for acknowledgement `reason`. `wrkc show --json` and the TypeScript
client preserve both fields; human `wrkc show` prints the failure detail on the
state line. The praesidium kernel's `room.mail.get` passes the envelope JSON
through. The reflected DTO change requires lockstep daemon/client activation.
