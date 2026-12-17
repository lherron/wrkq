# wrkq invariants

Rules that still bind and that code, types, tests and the guides do not show. 25 lines at most.
How to work in this repository is in [AGENTS.md](../AGENTS.md).

- A caller's identity is asserted, never proven: any caller on a node with a token can write as any agent. Never use a principal, a scope or a message's sender to grant access or to prove who acted. The checks that only an addressee or owner may act stop mistakes, not impersonation. (Lance, 2026-09-27)
- Check the caller's `agent:<id>` before storing anything, files included. A missing or invalid identity is an error, never a system default. Only two writes differ: a project event may leave it out, and a handoff falls back to the agent in its scope.
- Every wrkqd route checks the token, including the client download. A claim's node comes only from that token, never from the request.
- A claim's scope names the task being claimed and the agent claiming it. Without the holder's credentials nobody completes a claimed task, or releases it without `--force`, and a caller with no verified node counts as not the holder. Claims never expire on their own: wrkq can't tell slow work from dead work, and HRC judges whether a session is alive. Only a person or agent takes a claim over, never a timer.
- The server never prompts or guesses intent, so the CLI must ask before it purges anything, deletes a project, a non-empty container or an attachment, takes over a claim or force-releases one. `--yes` skips the question, but never for a project.
- A purge never destroys a room or another task's `caused_by` link. It refuses, and the caller archives instead. This holds for every task and container it would remove, not only the one named.
- A purge removes the attachment files of every task it deletes. A recursive container delete also needs the counts its caller saw, and refuses if they have changed.
- An attachment's file stays inside its own task's directory, whatever its filename says. A refused or failed upload leaves no file behind and never touches another attachment's bytes.
- Attachment bytes cross RPC as data with a size and checksum, and the reader checks both. A path on the server means nothing to a remote caller.
- wrkq is the only durable home of rooms, messages and the replies they owe. It keeps HRC's ids as opaque text and works with every HRC daemon down. (Lance, 2026-08-27)
- No message is refused for what its room is or what it says: not finished work, age, a hidden label or its wording. Show a notice instead. Only an empty body is an error. (Lance, 2026-08-29)
- A message can reach an agent twice after a crash. Keep its id visible, so that the agent can check before repeating an outside effect. (Lance, 2026-07-22)
- A message expires when someone reads it, not on a timer, so a raw row can look pending after its deadline. Read through the API. (Lance, 2026-09-02)
- RPC never pushes or streams. Clients poll bounded pages and own the loop, the clocks and the cursor. `wrkq.commit.wait` is only a hint to look again: it waits 30 seconds at most and is never a cursor. Webhooks are hints too: one can be lost or repeated, so nothing may depend on it arriving.
- On its own, the client replaces its binary only from the server named for updates in the user's config. A database locator alone gives no such permission; only a person running `wrkq self-update` can use it that way.
- RPC methods never read project or seat settings from the environment. The caller resolves its project and scope first, because the server runs on another machine.
- `project_events` holds facts from other systems, and `event_log` holds wrkq's own changes. Never copy one into the other, and never prune `project_events`.
- A workflow ledger entry is a note, never a reason to allow or block a step. Unknown keys under `refs` are accepted on purpose, so that a malformed note is kept. (Lance, 2026-07-11)
- A new binary may replace a built-in workflow under the same version, and running instances then follow the new definition. That is how stuck instances are recovered. (Lance, 2026-06-22)
