# AGENTS.md

wrkq is the Go and SQLite owner for tasks, rooms, mail, project events, attachments, and workflows.

## Dogfooding

Use `prae` to track your own work in this repo. Use `prae task list`,
`prae task get`, `prae task comment create`, and `prae task update` as part of
normal flow. When testing an owner binary, run the binary under test by explicit
path.

Use [pbc/](pbc/) as a concrete example of workflow templates, evidence
contracts, descriptions, and generated explanatory artifacts.

## Build, validate, and release

Use `just --list` to find recipes and the [change validation guide](docs/change-validation.md)
to choose a validation tier. For offline or sandboxed validation, use
`scripts/agent-check.sh`. Keep `go.mod`, `vendor/`, and `vendor/modules.txt` in sync.

Commit before `just install`. Untracked files and the install-rewritten
`packages/client/bun.lock` do not trip its dirty-tree check. Seed each fleet
consumer's loopback registry with the exact immutable `@wrkq/client` version
already published by the producer. A producer install publishes only when the client inputs
change. Run `just sync-downstream` explicitly when consumer checkouts need it.

On the canonical daemon node, install and restart together. For migrations, take
a file-level database backup, boot out the launchd job, and wait until both the
job and its process are gone. Install and migrate before bootstrapping the plist.
Migration dry-run and status use read-only connections and remain available.
Never migrate under a serving daemon. Doing so corrupted the canonical store
in T-10158.

Upgrade mini first, then max3, alphawin and thestill because a new client refuses
an old server. The [operations runbook](docs/wrkq-operations.md) covers daemon deployment,
the [per-node upgrade steps](docs/wrkq-operations.md#upgrading-other-nodes-from-max3),
and database configuration.

## Transport and claims

Point smoke tests at a scratch database with `WRKQ_DB=<scratch.db>` or `--db`.
For a conflicting legacy database locator, follow the diagnostic naming
`WRKQ_DB`. Use environment variables or `_FILE` inputs for secrets. Keep tokens,
SQLite files, and attachment contents out of Git. Start Bun operator bridges
with `bun --env-file=/dev/null` when they require explicit transport authority.

Use daemon-authenticated node identity for claims. A `prae task claim --take-over`
supersedes the holder and advances the generation. Holder-guarded completion uses
the current claimant's credentials. Preserve remote HTTP and auth errors through
task lookup, including HTTP 401.

## Commits & PRs

Conventional Commits with optional scopes (`fix(mcp): ...`). Mention affected
commands or migration IDs.

Every wrkq owner-surface change must state in its delivery evidence “projected
in the praesidium kernel or declared human-only” (the Coverage design rule in the
praesidium-kernel README). Include the concrete `prae describe <type>` or document
readback showing the changed field or operation. For human-only coverage, cite the
explicit ruling and scope.

## Territory docs

- [Documentation catalog](docs/README.md) lists every guide and runbook.
- [Invariants](architecture/INVARIANTS.md) lists the rules that the code and tests
  don't show. Read it before you change claims, identity, deletion, attachments or rooms.
- [WorkRPC methods, types and error codes, and workflow recovery](docs/wrkf-rpc.md)
- [Search index operations](internal/search/README.md)
- [Embedded CLI guide](internal/rpccli/embedded/WRKQ-USAGE.md)
- [Rule-authoring template](docs/rule-template.md) for the seven-field candidate
  and when-to-use policy for any new build-failing rule.
