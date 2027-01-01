# wrkf RPC — recovery and client guide

Both `wrkq rpc --stdio` and `wrkf rpc --stdio` expose one registry. Workflow
binding and task-record operations use `wrkq.workflow.*`, and workflow
execution uses `wrkf.*`. This page covers where the contract is defined, how a
workflow fits together, recovery and client usage. Source paths in code spans are
relative to the repository root.

## Where the contract is defined

- **Methods:** the `methods` list in the `rpc.initialize` result is complete
  for the running server. Follow the method registration in
  [`internal/workrpc/registry.go`][registry] to its parameter type and handler
  to see what it accepts and returns.
- **Fields:** the Go types in the `types` files of `internal/wrkqapi` and
  `internal/wrkfapi`. Some `wrkfapi` types are aliases of types in
  `internal/workflow`. `@wrkq/client` exports matching TypeScript types from
  `packages/client/src`.
- **Error codes:** [`internal/workrpc/errors.go`][errors] maps domain codes
  to JSON-RPC numbers. Unmapped domain codes use `-32603`.
  Read the domain code and retry flag from the response.

## How a workflow fits together

A template declares states, roles, evidence kinds, checks and transitions, and
is installed as `id@version`. Attaching it to a task creates an instance, which
holds the current state and a revision. A transition names the states it leaves
and the roles that may run it. For roles other than `system` and `supervisor`,
a nonempty template principal list takes precedence (`*` allows any principal).
Otherwise, if the instance binds the role, the caller must match a binding.

Evidence is a typed record on the instance: its `facts` can decide a route and
its `data` is for readers. wrkf evaluates facts without opening
the artifact they describe. A check runs a hook, a stored condition or a built-in
test, and stores a verdict. An open blocking obligation stops every
transition until it is satisfied, waived or cancelled.
When nothing blocks a transition, its first outcome whose condition holds is
committed: it moves or suspends the instance, raises the revision, and can open
obligations and queue effects. An effect is a delivery job that an adapter claims
under a lease and acknowledges. See the [sample template][pbc] in
`pbc/workflow-template.json`.

## Transport and initialization

Stdio uses JSON-RPC 2.0 as NDJSON: one compact frame per stdout line, with
diagnostics and hook output on stderr. The default inbound frame limit is
8 MiB. The shared registry is also available through authenticated wrkqd
HTTP at `/v1/rpc`.

Call `rpc.initialize` first with protocol version `2026-06-30`. Its result
includes `protocolSchemaHash`, `database.migrationHash`, `capabilities`, and
`methods`. Check compatibility before business dispatch. Lifecycle methods
are `rpc.shutdown` and the `rpc.exit` notification. Stdin EOF also ends stdio.
The stdio server accepts `$/cancelRequest` as a no-op, and the remote stdio
bridge drops it. Remote hook execution honors HTTP request-context cancellation
and refuses post-execution persistence after cancellation.

Use `WRKQ_DB` or `--db` for a local path or `rpc://host[:port]` locator.
Local `wrkq rpc --stdio` starts without a hook catalog. Local `wrkf rpc --stdio`
requires one via `--hook-catalog` or `WRKF_HOOK_CATALOG`. Neither searches parent
directories. For remote calls, configure hooks on the daemon. Remote `wrkf`
rejects `--hook-catalog` and does not forward the local environment setting.

For wrkf mutation attribution, use `--principal-ref agent:<id>`,
`WRKF_PRINCIPAL_REF`, a valid runtime scope, or `default_principal_ref`.
Legacy actor names/IDs are not authority inputs. Transport authentication
and caller attribution are separate concerns.

## Recovering from errors

Read `error.data.code`, not human message text. Domain errors carry a boolean
`data.retryable`; standard JSON-RPC parse/method/params errors may omit
`data.code`. Unknown non-domain errors map to `WORKRPC_INTERNAL`.
The code mappings live in [workrpc/errors.go][errors]
and typed workflow errors in [wrkfapi/errors.go][workflow-errors].

| Code | Recovery |
| --- | --- |
| `WRKF_STALE_REVISION` | Reload instance state and re-evaluate the intended transition before retrying with its revision. |
| `WRKF_TRANSITION_BLOCKED` | Inspect `blocksOn`; satisfy evidence/check/obligation requirements before retrying. |
| `WRKF_IDEMPOTENCY_MISMATCH` | Read the original operation; do not reuse its key for different params. |
| `WRKF_LEASE_CONFLICT` | Read current ownership and predecessor history; never reuse superseded authority. |
| `WRKF_SUSPENDED` | Read the suspension and use `wrkf.suspension.resolve`. |
| `WRKF_KIND_ROLE_DENIED`, `WRKF_LINKAGE_UNRESOLVED`, `WRKF_LINKAGE_STALE` | Use structured `field`, `expected`, `allowed`, and `fix` details to correct evidence role/linkage. |

Transition revision CAS, evidence writes, events, effects, and internal task
projections commit atomically. An identical idempotent replay returns the
stored result; a changed payload is refused. Run authority is fenced by owner
token and generation. Expiry makes an action claim contestable; it does not
revoke the current holder. A successor claim must acknowledge the predecessor
through `priorRun` (explicit `null` for the first claim).

`wrkf.transition.apply` rejects `runChecks: true`. Run `wrkf.check.run`, then
pass persisted `checkIds`; transactional input-hash revalidation catches drift.
Hooks never run inside the transition writer transaction. Effect claim/ack/fail
use lease tokens; wrong or expired tokens are refused.

## Clients and validation

The TypeScript package is `@wrkq/client` in `packages/client`, with sibling
`client.wrkq` and `client.wrkf` facades. The shared Go transport is
`github.com/lherron/wrkq/pkg/client`. Both preserve initialize/schema/auth/error
behavior across local and remote transports. Template operations carry bounded
content, and watch operations return bounded snapshots/event pages; clients own
polling loops and caller-local files.

Run `just verify-rpc` for client typechecking, unit tests, integration tests
against repo-local binaries and isolated databases, and the scratch guarantee
gate. `just verify` includes this recipe. The [change-validation guide][validation]
explains the full gate and installed-surface smoke requirements.

[registry]: ../internal/workrpc/registry.go
[errors]: ../internal/workrpc/errors.go
[workflow-errors]: ../internal/wrkfapi/errors.go
[pbc]: ../pbc/workflow-template.json
[validation]: change-validation.md
