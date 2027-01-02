---
id: wrkq/operations
title: wrkq operations - database, backup, daemon, attribution
kind: runbook
authority: descriptive
status: active
visibility: internal
provenance: authored
---

# wrkq operations

Operational reference for locating, backing up, and running wrkq's canonical
database and daemon, plus how principal attribution actually resolves at
runtime. Derived from `wrkqadm`/`wrkq` `--help` output and
live configuration in this environment.

## Database location

Resolution order:

1. `--db` CLI flag. Point it at a scratch file to keep a smoke test off the
   shared ledger.
2. `WRKQ_DB`, from the process environment or the selected `.env.local`. It
   accepts a local path or `rpc://host[:port]` (default port `7171`).
3. `db_locator` in `~/.config/wrkq/config.yaml`.
4. `WRKQ_DB_PATH` or the path read from `WRKQ_DB_PATH_FILE`, from the
   process environment or the selected `.env.local`. These compatibility
   inputs accept local paths. If one names a different database from
   `WRKQ_DB` or `db_locator`, commands refuse with an error naming
   `WRKQ_DB`. A matching path is accepted, and an explicit `--db` bypasses
   the conflict.
5. Built-in default: if `.wrkq/wrkq.db` exists in the current directory it is
   used; otherwise there is no implicit path, and DB-needing commands fail
   with a message naming `WRKQ_DB` and `--db`. `wrkqadm init` without
   `--db` initializes the configured local locator and refuses an `rpc://`
   one rather than silently creating `.wrkq/wrkq.db`.

The loader uses the nearest `.env.local` found by walking up from the current
directory. If none is found, it looks at `$PRAESIDIUM_HOME/.env.local` or
`~/praesidium/.env.local` when `PRAESIDIUM_HOME` is unset. It loads one file
and preserves process environment values.

Admin/daemon path-owning surfaces are local-path-only by design and reject
`rpc://`: `wrkqadm --db`, `wrkqd --db`, `wrkq server --db-path`.

`wrkq whoami` shows the locator the production CLI actually uses (see the
live RPC example below). `wrkqadm config doctor` reports the **local**
configuration surface:

```bash
wrkqadm config doctor
wrkqadm config doctor --json
```

Example output from a seat in the `wrkq` checkout with a remote `WRKQ_DB`:

```text
Database:
  WRKQ_DB_PATH:
    Source: environment variable WRKQ_DB
    Status: ✗ File does not exist

Attachments:
  WRKQ_ATTACH_DIR:
    Source: config file
    Status: ✗ Directory does not exist

Project Root:
  WRKQ_PROJECT_ROOT: wrkq
    Source: environment variable WRKQ_PROJECT_ROOT
    Status: ✓ Loaded

Actor:
  Principal: (not set)
    Source: default_principal_ref setting
    Status: ✗ Not configured
```

Read it with three caveats. `wrkqadm` never follows `rpc://`, so a shell
whose `WRKQ_DB` names a remote daemon (where `wrkq whoami` resolves fine)
still shows no local DB. The `Source` labels name the highest-precedence input
that is set, not the one that won: the built-in `.wrkq/wrkq.db` default
reads `config file`. And `Principal` ignores the seat scope, so a seat that
attributes writes correctly still reads `(not set)` (T-11431).

### Live RPC example

Client nodes reach the canonical daemon on mini. For example, a client that
can resolve the host as `mini` can set these in its environment:

```text
WRKQ_DB=rpc://mini
WRKQD_TOKEN_FILE=/Users/lherron/.config/wrkq/node-token
```

```bash
$ wrkq whoami --json
{
  "db_locator": "rpc://mini",
  "db_mode": "remote",
  "principal_ref": "agent:mable",
  "remote_endpoint": "mini:7171",
  "scope_ref": "agent:mable:project:taskboard:task:primary"
}
```

The platform-wide canonical store lives on mini at
`/Users/lherron/.praesidium-data/wrkq/wrkq.db`, served by `wrkqd` (see
[Daemon deployment](#daemon-deployment-wrkqd)); other machines reach it as
clients via `WRKQ_DB=rpc://<host>:7171`.

## Backup and snapshotting

Two distinct mechanisms exist; pick based on what you need.

### 1. WAL-safe binary snapshot (`wrkqadm db snapshot`)

Uses SQLite's `VACUUM INTO` to create a consistent point-in-time copy at a new
path. The result opens without the source database's WAL or SHM files. Use
this for scratch working copies or as the SQLite portion of a recovery backup.

```bash
wrkqadm --db /path/source.db db snapshot --out ./wrkq-snapshot-$(date +%Y%m%d).db
wrkqadm --db /path/source.db db snapshot --out ./snap.db --json
```

### 2. Canonical JSON state export (`wrkqadm state`)

For disaster recovery, use `wrkqadm db snapshot` or copy the database file
while the daemon is stopped. Preserve the configured attachment directory
separately to recover attachment bytes, which live outside SQLite.

A snapshot is the complete *task-ledger domain* (T-07498):

- every container, task, comment, promise and task relation (`links`) —
  archived containers and tasks, deleted-state tasks and soft-deleted comments
  included, because live rows reference them;
- every domain column of those rows, written back verbatim on import (ids,
  etags, timestamps, attribution, claims, workstream coverage);
- friendly-id high-water marks (`meta.sequences`), so a restore never reissues
  the id of a purged row.

Outside the snapshot model, and therefore NOT restored by import: rooms,
room members, envelopes and presentations, handoffs, extension records
(`ext`), wrkf workflow runtime
(`workflow_*`), attachments and their blobs, task causes / role assignments /
transitions / evidence items, the event log and project events
(`--include-events` adds those two for reading; import does not replay them),
legacy actors and `*_actor_uuid` columns (attribution is principal-only), and
idempotency caches. Normalised on the way through: `tasks.start_at`/`due_at`
`''` restore as NULL; label sets (`''`, `[]`, element order) restore as a
sorted JSON array or NULL.

Canonical JSON uses a fixed top-level order, sorts object keys below it,
and omits insignificant whitespace. Each export stamps `meta.generated_at`,
so canonical bytes and the snapshot revision can differ across exports even
when ledger rows are unchanged.

```bash
wrkqadm --db /path/source.db state export --out .wrkq/state.json
wrkqadm --db /path/source.db state export --out full.json --include-events
wrkqadm --db /path/source.db state verify .wrkq/state.json  # canonical encoding check
wrkqadm --db /path/fresh.db init                           # root + seeded inbox counts as empty
wrkqadm --db /path/fresh.db state import --from .wrkq/state.json
```

Import requires an essentially empty database (root plus at most the inbox
`init` seeds). `--force` truncates the modelled tables first; deleting those
rows cascade-deletes or nulls the out-of-model rows that reference them
(rooms, envelopes, workflow instances, attachments, ...), so `--force` refuses
when any exist unless `--allow-cascade` is also given. `wrkqadm patch apply`
writes through the same forced import and takes the same flag. Never run
either against a live ledger.

RFC 6902 JSON patches can be layered on top of state snapshots for
patch-first Git workflows:

```bash
wrkqadm patch create ...
wrkqadm patch validate ...
wrkqadm patch apply ...
wrkqadm patch rebase ...
wrkqadm patch summarize ...
```

## Database health

```bash
wrkqadm doctor                 # schema/config/attachment health checks
wrkqadm doctor --verbose --json
wrkqadm doctor --fix           # auto-repair issues where supported
```

`wrkqadm migrate` applies any pending migrations (embedded from
`internal/db/migrations`); `wrkqadm init` initializes a fresh database and
config. Applying migrations (including init) refuses a serving database before
opening SQLite. `migrate --dry-run` and `--status` use `mode=ro`/`query_only`
connections and remain available while the daemon serves. The typed
`MIGRATION_DATABASE_SERVING` error names the daemon PID or loaded launchd job
and prints the bootout → wait unloaded/process exited → migrate → bootstrap
sequence. No live-migration override is provided.

The guard uses the job's resolved database and `lsof` to detect existing daemons,
plus a persistent `<db>.migration-lock` lease to exclude startup during
migration. Leave that sidecar in place. Symlink and relative paths share the
resolved lease. Applying migrations and daemon startup
refuse hardlinked databases and URI/query DSNs, which can split SQLite WAL or
lease identity. Inspection failures fail closed. Disable legacy standalone launchers before migrating:
a future pre-guard binary cannot participate in the new lease protocol.

## Actor attribution

wrkq resolves caller attribution to a principal ref (`agent:<id>`).
The daemon authenticates the bearer token separately. The optional attribution
on `wrkq.projectEvent.post` is an exception to the principal requirement.
Resolution precedence for mutating commands:

1. `--principal-ref <ref>` / `--as <ref>` flag — accepts `agent:<id>` or a
   full agent ScopeRef (e.g. `agent:<id>:project:<projectId>`), reduced to
   `agent:<id>`. If both flags are given, they must resolve to the same
   agent.
2. `WRKQ_PRINCIPAL_REF` env var — same accepted forms.
3. A validated runtime scope: `AGENT_SCOPE_REF`, or `ASP_SCOPE_REF`, or
   `ASP_HANDLE`, or `ASP_AGENT_ID` + `ASP_PROJECT`, in that order — reduced
   to `agent:<agentId>`.
4. `default_principal_ref` in `~/.config/wrkq/config.yaml`.

Explicitly **not** attribution sources: bare slugs, actor UUIDs, `A-*` actor
IDs, `system:*`, `WRKQ_ACTOR`, `WRKQ_ACTOR_ID` — these are
legacy/display-cache inputs only. Passing a full ScopeRef as a principal
input keeps only the reduced agent identity; the fuller runtime scope
provenance is recorded separately via `scope_ref`.

Inspect what will actually be used:

```bash
wrkq whoami                 # resolved principal_ref + scope_ref
wrkq agent-context           # scope resolution debug view, works without a DB connection
wrkq agent-context --scope agent:cody:project:wrkq
```

## Daemon deployment (`wrkqd`)

`wrkqd` serves token-authenticated HTTP over TCP or a Unix socket. See the
[HTTP route surface](#http-route-surface) for the registered routes.

```bash
# Run directly
wrkqd -addr 127.0.0.1:7171 -token dev -db /path/to/wrkq.db
wrkqd -unix /tmp/wrkqd.sock -token dev -db /path/to/wrkq.db

# Per-node bearer tokens (nodeId=token pairs), supersedes -token
wrkqd -node-tokens "mini=abc123,max3=def456" -db /path/to/wrkq.db
wrkqd -node-tokens-file /path/to/tokens.txt -db /path/to/wrkq.db

# Inspect build and RPC compatibility metadata without starting the daemon
wrkqd version
wrkqd version --json

# Via the wrkq CLI wrapper
wrkq server serve --addr 127.0.0.1:7171 --token dev   # foreground
wrkq server start                                      # background
wrkq server status
wrkq server health
wrkq server stop
wrkq server restart
```

`-unsafe-no-token` allows a non-loopback listener without a bearer token —
dev-only, never for a reachable deployment.

On macOS, `wrkq server restart` first asks the running launchd-owned daemon
to hand off its listening socket. On SIGHUP, wrkqd drains requests for up to
five seconds, closes the database, and execs the binary at its original path
with the same arguments and environment. The TCP or Unix socket stays open
and queues connections while the new image starts. The CLI requires a new
`X-Wrkqd-Instance` value from the health endpoint, which also sends it on
HTTP 401. A new instance with the same PID reports `method: handoff`. A new
instance from launchd's KeepAlive with a different PID reports
`method: respawn`. If the old image sends no instance ID or the handoff
cannot be confirmed within ten seconds of signaling, the CLI reloads the job
and reports `method: reload`. Use `wrkq server restart --reload` after
changing a loaded job's plist so launchd reads its new arguments, environment,
and paths.

The reload path uses `bootout`, waits for the job to disappear, runs
`bootstrap`, and reports success after the daemon answers.

For ad-hoc-signed builds, launchd can pin the requirement to the cdhash of the
binary present at bootstrap. A respawn after replacement can then fail with
`OS_REASON_CODESIGNING` before wrkqd writes to the log. A bootout/bootstrap
cycle refreshes that requirement. On macOS, `just install` attempts to sign
`wrkqd` with the dedicated Praesidium keychain and falls back to the ad-hoc
build if that signing is unavailable.

When `just install` finds different on-disk and running cdhashes for the
launchd job, its read-only migration probe permits an automatic restart
when there are no pending migrations. It resolves the database from the
job's own `--db` or launchd environment independently of the caller's shell
(`scripts/resolve-job-db.sh`). If resolution or the probe fails, or migrations
are pending, it leaves the daemon armed and exits non-zero after installing.
For a migration release, take a backup, boot out the job and wait for it to
unload and its process to exit, then run `just install`, `wrkqadm --db <path>
migrate`, bootstrap the plist, and check `wrkq server health`. Never apply
migrations under a serving daemon: that preceded canonical-store corruption on
2026-10-04 (T-10158). `wrkq server stop` refuses under launchd. `wrkq server
status` reports `binaryStale`, and `wrkq server health` fails on it. Only the
authorized service operator activates the canonical daemon.

Handoff limits:

- Follow the offline procedure above for releases with pending migrations.
- A new image that fails during startup creates a crash window until recovery.
  The login-time code pin (`managed LWCR` in `launchctl print`) does not kill
  the first handoff after a reboot: on mini on 2026-12-27 it kept its pid, and
  one of 4,763 health probes failed during the install.
- A request that runs past the five-second shutdown cap or is written to a
  keep-alive connection as it closes can fail. Connections beyond the listen
  backlog can also fail.
- Replace the installed binary by removing the old file and copying in the new
  file. Overwriting the running file in place can cause `OS_REASON_CODESIGNING`.
- For a plist that runs a wrapper such as `wrkq server serve`, wrkqd hands off
  to its own binary path. The existing code-hash comparison still uses the
  plist program.
- Keep `--addr`, `--unix`, and their environment defaults pointed at the
  launchd job being restarted. An override aimed at a different wrkqd can make
  the CLI miss the handoff and reload the job.

`wrkq server health` resolves the daemon's token the way the CLI transport does
(`WRKQD_TOKEN`, else `WRKQD_TOKEN_FILE`). On a node running per-node tokens an
unauthenticated caller gets HTTP 401. The CLI treats that response as proof
of liveness, reports `auth: unauthorized` in JSON, and still checks the
installed binary. An unexpected HTTP status, a connection failure, or a
stale running image fails the command.

`pull_recipients` in the daemon host's `~/.config/wrkq/config.yaml` lists the
principals that read their mail only by polling, for example
`pull_recipients: [agent:dot]`. wrkqd reads it at startup, so restart after an
edit and check the `pull recipients:` line in `wrkqd.err.log`. Removing a
principal makes its never-presented mail older than 24 hours fail at the next
check.

`wrkq server status` and `wrkq server health` probe the address the launchd job
actually binds (its `--addr` argument or `WRKQD_ADDR`), not the `127.0.0.1:7171`
default.

The canonical daemon runs on mini as the launchd job
`com.praesidium.wrkq-server`: `wrkqd --addr 0.0.0.0:7171 --db
/Users/lherron/.praesidium-data/wrkq/wrkq.db --node-tokens-file
~/.config/wrkq/node-tokens`. The plist sets `ProcessType` to `Interactive`; without
it, launchd limits the daemon's CPU and I/O, and it runs at a lower priority than
HRC and the kernel. Its stdout, `var/logs/wrkq/wrkqd.log`, is the
request log. JSON `http.request` entries include the JSON-RPC method as `op`
when available. Successful polls listed in `sampledPollOps` log at most once
a minute for each combination of client, caller, remote host, and method,
with a `suppressed` count when polls were skipped. Startup emits an
`http.listen` line with the listener name, transport, and bound address.
This also covers the optional `--unix` HTTP socket. Request
lines carry a supplied `X-Request-ID` as `requestId` (bounded to 500 bytes).
CLI health and status probes use the same shared `wrkq/<version>` client name
as RPC calls. Its stderr, `var/logs/wrkq/wrkqd.err.log`, holds the diagnostics. Both
sit under `var/logs/*/`, which is where the collective's log-rotation job
looks. The repo's
`launchd/com.praesidium.wrkq-server.plist` is a different, dev variant
(`wrkq server serve` on `127.0.0.1:7171` with token `dev`); installing it over
mini's job would take the ledger away from every remote node.
`just launchd-install` therefore refuses to replace an installed plist that
differs from the repo copy and prints the diff (T-08044); never pass
`--force` on mini. The claim-authority node identity is derived exclusively
from the per-node bearer token presented to `wrkqd` — a claiming caller
cannot supply or spoof which node it's claiming from.

### Repeated installs

A clean `just install` reuses the installed Go binaries and staged host client
when their inputs and files match. A documentation-only commit can therefore
leave the reported build revision unchanged. Embedded guides and migrations
are build inputs. The launchd safety checks still run. Remove
`~/.local/share/wrkq/native-install` to force a fresh copy from the checkout.

On a producer, changed client inputs trigger a timestamped publication.
Unchanged installs use the last successful local publication record without
contacting the registry. If the registry was reset, run `just client-publish-dev`.
Run `just sync-downstream` separately when the four consumer checkouts need to
pull the release. The legacy `no-sync=1` argument is accepted.

### Upgrading other nodes from max3

All nodes are reachable by `ssh <host>`. Check first with `wrkq version --json`
there and compare `commit` to max3's.

- **mini** (canonical wrkqd, producer): `ssh mini` is a non-login shell, so
  export `PATH=$HOME/.local/bin:$HOME/.bun/bin:$HOME/go/bin:/opt/homebrew/bin:$PATH`
  first, then `cd ~/praesidium/wrkq && git pull --ff-only && just install`.
  A migration release follows the offline sequence above. Upgrade mini first
  and the other nodes after it: a new client refuses an old server.
- **alphawin** (Windows HRC node): a client-only node. From max3, run
  `just install-windows-client`. It builds `wrkq.exe`, copies it to
  `~/.local/bin` and checks the commit it reports. Windows Defender excludes
  that one file path and nothing beside it.
- **thestill** (Lance's laptop): a client-only node with no wrkqd, no HRC and
  just `~/.local/bin/wrkq` plus `~/.config/wrkq/node-token`. Don't build there.
  From max3, run `just install-thestill`. It copies max3's installed `wrkq`,
  keeps the old one as `wrkq.bak`, and proves the new one reaches wrkqd. A stale
  copy fails with `rpc protocol mismatch`.

### HTTP route surface

`wrkqd` registers three HTTP routes. Unregistered paths return HTTP 404.

```text
GET  /v1/health       health check with a "node" field under per-node tokens
POST /v1/rpc          JSON-RPC 2.0, the full workrpc method catalog
GET  /v1/client/wrkq  staged client binary for the running daemon revision
```

The client download uses the same bearer authentication as RPC. Supply
`os=<goos>&arch=<goarch>` as query parameters. A successful response is
`application/octet-stream` with the revision in `X-Wrkq-Revision`. An
unavailable revision or platform returns HTTP 404 with `client_unavailable`.
The route works across WorkRPC schema revisions. On protocol mismatch, an
installed `~/.local/bin/wrkq` can update itself when
`client_self_update_endpoint` in the user's wrkq config matches the active
remote endpoint. This updates the standalone CLI. Package consumers still
need the matching `@wrkq/client` release.

`docs/wrkf-rpc.md` says where the WorkRPC methods, types and error codes are
defined. They are served through `POST /v1/rpc`, which the production `wrkq` CLI, `@wrkq/client`, and MCP server use.

## Attachment storage

- If the DB is the default `.wrkq/wrkq.db`, attachments default to
  `.wrkq/attachments`.
- Otherwise `WRKQ_ATTACH_DIR` (or `attach_dir` in config) must be set
  explicitly.
- Bytes live at `<attach_dir>/tasks/<task_uuid>/...`, keyed by task UUID so
  moving/renaming a task never moves its attachment bytes. Purging a task
  removes its attachment directory.

`wrkqadm attach path` exposes filesystem paths and is explicitly documented
as administrative-only — not for agent use.
