# wrkq feature map

There is one file per feature. Each has the same sections: Sub-features, How to get to it, Driving it, Gotchas
and Proven when. The last lines of each file name the drive that last proved it and where its evidence is.

| # | Feature | File | Drive on |
| --- | --- | --- | --- |
| 1 | Store and daemon (`wrkqadm init/migrate/doctor`, `wrkqd` serve and auth, SIGHUP listener handoff, `/v1/client/wrkq`, request log and `caller`, `wrkq.commit.wait`, health, locator precedence, whoami, `WRKQ_PROFILE`, offline `config`/`db`/`state`/`patch`) | [01-store-daemon.md](01-store-daemon.md) | scratch; health and initialize read-only on canonical |
| 2 | Tasks and containers (create, project shorts, `mkdir -p`, cat, etag set, update replay, ls/tree/find/search, mv, cp, rm/restore, container archive, rmdir, rename, named subtasks, relations, `ext` extensions, workstreams with their coverage writes and reads, apply, diff, ack, check-inbox, timeline, log) | [02-tasks-containers.md](02-tasks-containers.md) | scratch |
| 3 | Comments, attachments and handoffs (comment add/ls/edit `wrkq.comment.update`, attach put/ls/get, handoff create/list/acknowledge, successor `--to`) | [03-comments-attachments-handoffs.md](03-comments-attachments-handoffs.md) | scratch |
| 4 | Claims and promises (node-authenticated claim, takeover, release; promise add/ready/renew/resolve) | [04-claims-promises.md](04-claims-promises.md) | scratch |
| 5 | Campaigns (convert, `mkdir --campaign`, activate, close, enrollment, members, portfolio) | [05-campaigns.md](05-campaigns.md) | scratch |
| 6 | Rooms, wrkc (say, body source and routing, obligations, notes, reply-is-ack, inbox, recipient FYI clearing, defer, withdraw, bounded log, members) | [06-rooms.md](06-rooms.md) | scratch; own inbox read-only on canonical |
| 7 | Project facts, wrkp (post and idempotency, show, log, cursor and follow, types, git producers, the `just` shim and `run.settled`, project roots) | [07-project-facts.md](07-project-facts.md) | scratch; types read-only on canonical |
| 8 | Workflows, wrkf (templates, attach, next, evidence, blocked and checked transitions, inspect, timeline, watch) | [08-workflows.md](08-workflows.md) | scratch; template list read-only on canonical |
| 9 | Monitor and webhooks (`monitor wait/watch`, envelope groups, container and global webhooks) | [09-monitor-webhooks.md](09-monitor-webhooks.md) | scratch with a local sink; global list read-only |
| 10 | RPC and `@wrkq/client` (stdio JSON-RPC, errors, idempotency, CAS, the bootstrap views, the published client, `wrkq self-update`) | [10-rpc-client.md](10-rpc-client.md) | scratch; initialize read-only on canonical |

## Keeping the map honest

- When you change a feature, change its file in the same commit. A file with no drive behind it is a draft, and
  should say so at its end.
- When a drive turns up something the file doesn't say, add it to Gotchas with the date and the evidence path.
  When a Gotcha stops being true, delete it, or say which commit ended it.
- Re-drive a feature after any change to its code. Put the evidence under your task's `artifact_dir` in the
  layout from [SKILL.md](../SKILL.md) (`NN-<feature>/drive.txt`, `evidence/<scratch>/`, `live/`), and update the
  file's last line.
- `docs/wrkf-rpc.md` says where the RPC methods, types and error codes are defined. These files say what the installed build does and how to watch it do it.
