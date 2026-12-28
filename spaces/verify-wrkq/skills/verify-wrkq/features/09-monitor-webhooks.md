# 9. Monitor and webhooks

There are two ways to watch the ledger from outside. `wrkq monitor` streams events and blocks until a
condition holds; it is the agent observation feed for the Claude Monitor tool. **Webhooks** make the daemon
POST to subscribed URLs when tasks, workflows, containers, promises or rooms change. Webhooks can be per container (inherited
downward) or global, on the internal root. Code: `internal/rpccli/monitor.go`, `internal/rpccli/webhook.go`,
`internal/rpccli/container.go` (`container set --webhook-*`), `internal/webhooks/` and `internal/webhooksub/`.

## Sub-features

- **monitor wait.** `wrkq monitor wait <TASK|W-|EN...> --until state=<s>|all-terminal|terminal --timeout D
  [--stall-after D]` prints one `wrkq.monitor.terminal` line. Exit codes: 0 when the condition is met, 1 when
  the timeout or stall leaves it unmet, 2 for a selector error, 3 for a stream error. Since 7f26a88 `wait` and
  `watch` take a commit token before their first read and park on `wrkq.commit.wait` (feature 1) between reads,
  for the shortest of 25 s, the time left to `--timeout` and to `--stall-after`, instead of polling: a `wait`
  started 2 s before the `set` returned 2.1 s after start. Stall (2.0 s) and timeout exits are unchanged. A wait
  that ends on its timeout logs its cancelled `wrkq.commit.wait` as `info` "caller cancelled" (dc2c881; T-12764's
  false `-32603` is gone: 0 lines over 500 ms, 1 s, 1.2 s and 2 s waits). A workstream waits by its `W-` id.
  Driven 2026-11-16, T-13642.
- **monitor watch.** `wrkq monitor watch [TASK...] [--state-only] [--until ...] [--raw] [--since <event id>]
  [--timeout D]` streams events. `--raw` gives event-log rows (`id`, `event_type`, `resource_id`, `principal_ref`,
  `scope_ref`, `payload` as a JSON string, so use `fromjson`). Without `--since` it **replays the whole log from
  event 1**, and it ignores task selectors (`monitor watch T-99999 --raw` still streams every event). Every watch
  ends with a `{"type":"wrkq.monitor.terminal",...}` row. A watch without `--until` that runs out of time exits 0
  (`result: timeout`). `--stall-after D` ends a wait or a watch after D with no new events, with or without
  `--until`: `monitor wait` reports `result: stall` and exits 1 (`Error: monitor wait ended: stall`), a watch without
  `--until` reports `result: stall` and exits 0 (driven 2026-10-20, T-11374: both ended at 2s under `--timeout 30s`). Refusals, all exit 2: `--until` with no selector, `monitor wait` without `--until`, and
  `--scope` (`not implemented yet`).
- **`wrkq watch` is gone.** It now fails, naming `wrkq monitor watch --raw`.
- **Tail identity.** The RPC `wrkq.history.tailView {cursor, limit}` (what tailers such as HRC's kicker read)
  returns `{items, high_water, incarnation, head}` since 495d0d1: `incarnation` is the store's
  `collaboration_ledger_meta` id and `head` is `MAX(event_log.id)`, both read in the same snapshot as `items`. A
  cursor above `head` keeps it as `high_water` (cursor 999999 -> `high_water 999999`, `head 125`). A client can tell a
  restored or replaced store from a quiet one. Driven 2026-11-02, T-12309 against `sqlite3 -readonly` on the scratch file.
- **Event classes** (`wrkq container set --help`; `internal/webhooks/webhooks.go#subscriptionMatchesEvent`). A bare URL
  gets every family. `--webhook-events` takes `task`, `workflow`, `container`, `promise`/`promise.*`,
  `envelope`/`envelope.*`/`room`/`room.*`/`collaboration`, or an exact event name (an unknown name such as
  `nope.event` is accepted, rc 0). `container set --help` lists all five classes and each one's placeholders. A bare
  `/bare/{ticket_id}` URL also gets `envelope.created` and `promise.created`, POSTed to the **literal**
  `/bare/%7Bticket_id%7D`: the placeholder doesn't expand for those families (product task T-14444). Use
  `{envelope_id}` with `collaboration` and `{promise_id}` with `promise` (`/env/EN-<n>`, `/pr/PR-<n>`). A standalone or
  detached promise (no task or container) sends no webhook, not even to a global webhook (`container set --help`,
  08b1cbd). Driven 2026-11-23, T-14442; help check driven 2026-12-21, T-17074.
- **Container webhooks.** `wrkq container set <c> --webhook-url URL [--webhook-events <class>|<name>]`,
  plus `--add-webhook-url`, `--remove-webhook-url`, `--webhook-urls '<json>'` and `--all`. `{ticket_id}` in a URL
  expands to the task id and `{project_id}` to the subscribing container's `P-<n>`. The body carries `event`,
  `ticket_id`, `event_seq` and more. Every POST carries `User-Agent: wrkq/<version>` (0655f69; all 15 sink rows
  read `wrkq/v0.1.0-555-g401c525`, driven 2026-11-09, T-12762) and `X-Praesidium-Caller: wrkqd:webhooks` (76af1a4;
  driven 2026-12-07, T-15949 with `fixtures/sink-caller.py` from its artifact dir, since `sink.py` doesn't record it). A comment on a task posts `comment_added` to the `task` class, and editing a task comment via `wrkq.comment.update`
  posts `comment_updated` (`changed: ["comment"]`, `changes.comment.to`) to the `task` class and writes `comment.updated`
  to `monitor watch --raw` (8475809; driven 2026-12-21, T-17074).
  An `ext put` writes a `task.ext.put` row to the raw feed and POSTs nothing (a `P-` subject's `container.ext.put`
  too, even to a `*`-class URL: 0 sink lines, 2026-11-30, T-14888), and a replayed `task.update`
  idempotency key POSTs one `updated`, not two (driven 2026-11-09, T-12762).
  `--webhook-events` without a URL is refused. `--webhook-url` replaces the container's whole list, and
  `--add-webhook-url` appends. Without `--webhook-events` the result lists plain URL strings, with it
  `{url, events}` objects (driven 2026-10-20, T-11374).
- **Global webhooks.** `wrkq webhook list|add|rm <url>` manage subscriptions on the internal root (`P-00000`), which every
  project inherits. A second `add` of the same URL returns `changed: false` and preserves any existing `events`
  narrowing set via `container set P-00000 --add-webhook-url ... --webhook-events ...` (8b5446b; driven 2026-12-21,
  T-17074), and a bad URL is refused (`invalid webhook url`). `list --json` (hidden, feature 2) and `list --output json` both print one
  `{"url": ...}` object per line, and an empty list prints nothing (2026-10-20, T-11374).

## How to get to it

Run `eval "$(wv env <name>)"`. For webhooks, start a throwaway HTTP sink on a free loopback port that appends
each POST to a file under `$WV_STATE` as `{path, user_agent, body}`. The 10-line Python sink is `~/praesidium/wrkq/spaces/verify-wrkq/fixtures/sink.py`. Subscribe a scratch
container to it.

Live, read only: `wrkq webhook list --output json` shows the global sinks: on 2026-12-07 two, ACP
(`:18470/v1/webhooks/wrkq`) and taskboard (`:18450/api/webhooks/wrkq`), both on the max3 tailnet address; the
loopback ACP sink of 2026-10-05 is gone. Never add or remove one on
the canonical daemon.

## Driving it

```bash
W=$(~/.local/bin/wrkq touch inbox/wv-watch -t "WV monitor target" --json | jq -r '.[0].id')        # id depends on how many drives ran before
( ~/.local/bin/wrkq monitor wait $W --until state=completed --timeout 30s; echo "exit=$?" ) & sleep 2
~/.local/bin/wrkq set $W --state completed; wait                                                  # result met, exit 0
~/.local/bin/wrkq monitor wait $W --until state=cancelled --timeout 3s; echo "exit=$?"      # timeout, exit 1
~/.local/bin/wrkq monitor watch --raw --timeout 3s | jq -c 'select(.id) | {id,event_type}' | tail -3   # not `| head`: SIGPIPE = exit 141
python3 ~/praesidium/wrkq/spaces/verify-wrkq/fixtures/sink.py <port> "$WV_STATE/sink.jsonl" &
~/.local/bin/wrkq container set inbox --webhook-url "http://127.0.0.1:<port>/hook/{ticket_id}" --webhook-events task
~/.local/bin/wrkq touch inbox/wv-hook -t "WV webhook target"; ~/.local/bin/wrkq set inbox/wv-hook --priority 1; sleep 3
jq -c '{path, user_agent, body: (.body|fromjson|{event, ticket_id, event_seq})}' "$WV_STATE/sink.jsonl"
kill %2   # stop the sink before wv down
```

## Gotchas

- `wrkq monitor wait EN-99999 --until acked --timeout 1s --json` expands a group and lists
  unmet IDs in numeric order, including `EN-99999` before `EN-100000`. Clearing one FYI leaves only the other
  unmet. Clearing both yields `met` (`internal/wrkqapi/monitorview.go#evaluateEnvelopeCondition`).
  Driven 2026-12-28, T-17843.

- `monitor wait` exits 1 on a timeout and also prints `Error: monitor wait ended: timeout` on stderr. That is
  the documented unmet-condition exit, not a crash.
- A scratch store starts with no webhooks. A **copy** of the canonical store carries the canonical
  `webhook_urls` (ACP, taskboard) and would post scratch events to them. Never serve a copy without clearing
  them first (feature 1).
- Delivery is asynchronous. Give the sink a few seconds before you count its lines, and prove "no delivery" with
  a count after a fixed wait.
- The sink is your own process. `wv down` doesn't stop it.
- **A `monitor wait` across a daemon stop** ends rc=3 ("daemon unreachable ... retrying is safe") on its next read,
  right after the TERM, not at its `--timeout`: its parked `commit.wait` is answered by the drain (feature 1;
  2026-11-23, T-14442).

## Proven when

`monitor wait` returns `result: met` and exits 0 within about 0.1 s of the task completing, and returns `result:
timeout` with exit 1 for a state that never arrives. `watch --raw` streams event rows. With the container subscription set, creating
and then updating a task in it POSTs exactly two `task` events (`created`, `updated`) to `/hook/<task id>`, with
increasing `event_seq` (a comment adds a third, `comment_added`).

Driven 2026-12-21 on wv `t-17074` (T-17074 upkeep) with installed c895f14:
`var/wrkq-artifacts/T-17074/09-monitor-webhooks/drive.txt` and `evidence/t-17074/sink.jsonl`: the T-16549 replay
(T-14444 bare `{ticket_id}` literal-path half still reproduces; its help-text half was fixed in 027a028) plus W52
drift drives (`comment_updated` sink delivery and `monitor watch --raw` `comment.updated`, root `P-00000` `webhook add`
preserving `events: ["task"]`, and `container set --help`). Live read of the global sinks (ACP and taskboard on the
tailnet address): `live/reads.txt`.

Verified 2026-12-28 on installed `73e108d`. See `var/wrkq-artifacts/T-17843/`
under `09-monitor-webhooks/drive.txt` and `redrive/09-monitor-webhooks/drive.txt`.
