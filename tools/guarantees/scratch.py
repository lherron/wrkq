#!/usr/bin/env python3
"""Seeded WorkRPC drive against a freshly migrated, disposable wrkqd."""

import argparse
from collections import Counter
from contextlib import closing, contextmanager
import json
import os
from pathlib import Path
import random
import socket
import sqlite3
import subprocess
import sys
import tempfile
import time
from urllib.error import URLError

from claim_replay import observe, replay_task, snapshot
from workrpc import RPCError, call, initialize

TOKENS = {"one": "fixture-one", "two": "fixture-two"}
PROJECT = "guarantees"
SEEDS = (15721, 23063, 65027)
KINDS = ("edit", "move", "copy", "ack", "delete", "archive", "purge",
         "explicit-link-create", "automatic-link-create", "link", "claims")
FIXTURE_ENV = ("WRKQ", "WRKF", "HRC_", "ASP_", "AGENT_")


class Violation(Exception):
    pass


def require(condition, message):
    if not condition:
        raise Violation(message)


@contextmanager
def sandbox(bin_dir):
    # Neither inherited locators nor a checkout's dotenv may pick the daemon,
    # credentials, index, attachments or database for this drive.
    env = {k: v for k, v in os.environ.items() if not k.startswith(FIXTURE_ENV)}
    with tempfile.TemporaryDirectory(prefix="wrkq-guarantees-") as directory:
        root = Path(directory)
        db = root / "wrkq.db"
        env["WRKQ_DB"] = str(db)
        env["WRKQ_ATTACH_DIR"] = str(root / "attachments")
        env["WRKQ_RUNTIME_DIR"] = str(root / "run")
        catalog = root / "hooks.json"
        catalog.write_text('{"schemaVersion":"wrkf.hook-catalog.v0","hooks":{}}')
        env["WRKF_HOOK_CATALOG"] = str(catalog)
        subprocess.run([bin_dir / "wrkqadm", "--db", db, "init"], cwd=root, env=env,
                       stdout=subprocess.DEVNULL, check=True, timeout=30)
        with socket.socket() as listener:
            listener.bind(("127.0.0.1", 0))
            address = "127.0.0.1:" + str(listener.getsockname()[1])
        endpoint = "http://" + address
        tokens = root / "nodes"
        tokens.write_text("".join(f"{node}={token}\n" for node, token in TOKENS.items()))
        with (root / "daemon.log").open("wb") as log:
            daemon = subprocess.Popen([bin_dir / "wrkqd", "--db", db, "--addr", address,
                                       "--node-tokens-file", tokens],
                                      cwd=root, env=env, stdout=log, stderr=log)
            try:
                for _ in range(100):
                    try:
                        owner = initialize(endpoint, TOKENS["one"], timeout=0.2)
                        require(owner["server"]["pid"] == daemon.pid
                                and Path(owner["database"]["path"]).samefile(db), "scratch owner identity")
                        break
                    except (URLError, TimeoutError):
                        if daemon.poll() is not None:
                            raise Violation(f"scratch daemon exited {daemon.returncode}")
                        time.sleep(0.05)
                else:
                    raise Violation("scratch owner failed to initialize")
                yield db, endpoint
            finally:
                if daemon.poll() is None:
                    daemon.terminate()
                    try:
                        daemon.wait(timeout=10)
                    except subprocess.TimeoutExpired:
                        daemon.kill()
                        daemon.wait()


class Drive:
    def __init__(self, db, endpoint, seed, plant):
        self.db = db
        self.endpoint = endpoint
        self.rng = random.Random(seed)
        self.seed = seed
        self.plant = plant
        self.sequence = 0
        self.steps = 0
        self.operation = "setup"
        self.comparisons = Counter()
        self.mutations = Counter()
        self.rollbacks = Counter()
        self.denied = Counter()
        self.replay_cases = Counter()

    def rpc(self, method, params, *, node="one", principal="agent:fixture-one", scope=None):
        return call(self.endpoint, TOKENS[node], "wrkq." + method, params,
                    principal=principal, scope=scope)

    def rows(self, keys):
        return {key: self.conn.execute("""
            SELECT uuid, id, state, etag, slug, project_uuid, priority, acknowledged_at,
                   deleted_at, archived_at, completed_at, covers, parent_task_uuid,
                   claim_generation, claimed_by_principal_ref, claimed_scope_ref, claimed_node,
                   updated_by_principal_ref, updated_by_scope_ref
            FROM tasks WHERE uuid = ? OR id = ? OR (project_uuid = ? AND slug = ?)
        """, key).fetchone() for key in keys}

    @staticmethod
    def target(identifier):
        return identifier, identifier, None, None

    @staticmethod
    def destination(container, slug):
        return None, None, container, slug

    def events_after(self, seq, uuid=None):
        return self.conn.execute("""
            SELECT id, resource_uuid, event_type, etag, principal_ref, scope_ref FROM event_log
            WHERE id > ? AND resource_type = 'task' AND (? IS NULL OR resource_uuid = ?)
            ORDER BY id
        """, (seq, uuid, uuid)).fetchall()

    def marker(self):
        return self.conn.execute("SELECT coalesce(max(id), 0) FROM event_log").fetchone()[0]

    def direct(self, label, method, params, targets, *, identity=None, denial=None, fault=True):
        """Expected events are declared per direct target, even if the RPC changes related rows."""
        self.steps += 1
        self.operation = label
        identity = identity or {}
        before = self.rows(targets)
        seq = self.marker()
        event_kinds = {event for event in targets.values() if event}
        if fault and event_kinds:
            # For linked creates this refuses the second (thread) event, so the
            # earlier new row and its event must both roll back.
            refused = "task.updated" if "task.updated" in event_kinds else next(iter(event_kinds))
            require(refused in EVENT_KINDS, "unknown scratch trigger event")
            self.conn.execute(f"""
                CREATE TRIGGER guarantee_refuse BEFORE INSERT ON event_log
                WHEN NEW.event_type = '{refused}' AND NEW.resource_type = 'task'
                BEGIN SELECT RAISE(ABORT, 'guarantee refused event'); END
            """)
            try:
                try:
                    self.rpc(method, params, **identity)
                except RPCError:
                    pass
                else:
                    raise Violation(f"atomicity: refused {refused} but RPC succeeded")
            finally:
                self.conn.execute("DROP TRIGGER guarantee_refuse")
            after = self.rows(targets)
            events = self.events_after(seq)
            require(after == before and not events,
                    f"atomicity: {refused} left row changes or events {events}")
            self.rollbacks[label] += 1

        try:
            result = self.rpc(method, params, **identity)
        except RPCError as err:
            require(denial is not None and str(err) == denial, f"RPC {method} returned {err}")
            result = None
        else:
            require(denial is None, f"RPC {method} accepted {label} expected refusal {denial}")
        after = self.rows(targets)
        for key, expected in targets.items():
            old, new = before[key], after[key]
            require(old is not None or new is not None, f"missing direct target {key}")
            uuid = (new or old)[0]
            if self.plant == "history" and label == "edit" and expected:
                self.conn.execute("DELETE FROM event_log WHERE id > ? AND resource_uuid = ? AND event_type = ?",
                                  (seq, uuid, expected))
            events = self.events_after(seq, uuid)
            if expected:
                require(old != new and len(events) == 1 and events[0][2] == expected,
                        f"direct-history: {uuid} expected {expected}; row etag "
                        f"{old[3] if old else None}->{new[3] if new else None}; events={events}")
                recorded = events[0][3]
                require(expected in OPTIONAL_ETAG if recorded is None else new is not None and recorded == new[3],
                        f"direct-history: {uuid} {expected}; row etag "
                        f"{old[3] if old else None}->{new[3] if new else None}; events={events}")
                self.comparisons[f"{expected}:etag" if recorded is not None else f"{expected}:no-etag"] += 1
            else:
                require(old == new and not events,
                        f"direct-history: {uuid} unexpected row change or events {events}")
                self.comparisons["unchanged:no-event"] += 1
        self.mutations[label] += 1
        return result

    def new_slug(self):
        self.sequence += 1
        return f"seed-{self.seed}-{self.sequence}-{self.rng.randrange(10000)}"

    def create(self, *, kind="task", container="left", slug=None, **extra):
        slug = slug or self.new_slug()
        params = dict(path=f"/{PROJECT}/{container}/{slug}", title=slug, kind=kind,
                      idempotencyKey=slug, **extra)
        target = self.destination(self.containers[container], slug)
        result = self.direct(f"create-{kind}", "task.create", params, {target: "task.created"})
        self.direct("create-receipt", "task.create", params, {target: None})
        require(self.rows([target])[target][0:2] == (result["uuid"], result["id"]),
                "create result did not identify the committed row")
        return result

    def edit(self, task):
        key = self.target(task["uuid"])
        etag = self.rows([key])[key][3]
        params = dict(task=task["id"], patch={"priority": self.rng.choice((1, 3))},
                      expectEtag=etag, idempotencyKey=self.new_slug())
        self.direct("edit", "task.update", params, {key: "task.updated"})
        self.direct("edit-receipt", "task.update", params, {key: None})
        self.direct("edit-stale-fence", "task.update", {**params, "idempotencyKey": self.new_slug()},
                    {key: None}, denial="WRKQ_CONFLICT")
        self.direct("edit-empty", "task.update", dict(task=task["id"], patch={}), {key: None})

    def move(self, task):
        key = self.target(task["uuid"])
        params = dict(task=task["id"], targetPath=f"/{PROJECT}/right",
                      expectEtag=self.rows([key])[key][3])
        self.direct("move", "task.move", params, {key: "task.moved"})
        require(self.rows([key])[key][5] == self.containers["right"], "move destination row")
        self.direct("move-noop", "task.move", {**params, "expectEtag": self.rows([key])[key][3]}, {key: None})
        slug = self.new_slug()
        self.direct("path-rename", "task.update", dict(task=task["id"], patch={"slug": slug}),
                    {key: "task.updated"})
        require(self.rows([key])[key][4] == slug, "rename destination path")

    def copy(self, task):
        slug = task["path"].rsplit("/", 1)[1]
        source = self.target(task["uuid"])
        dest = self.destination(self.containers["right"], slug)
        params = dict(source=task["id"], destination=f"/{PROJECT}/right", idempotencyKey=self.new_slug())
        result = self.direct("copy", "task.copy", params, {source: None, dest: "task.copied"})
        self.direct("copy-receipt", "task.copy", params, {source: None, dest: None})
        require(self.rows([dest])[dest][0] == result["dest_uuid"], "copy destination row")

    def ack(self, task):
        key = self.target(task["uuid"])
        params = dict(task=task["id"], force=True)
        self.direct("ack", "task.acknowledge", params, {key: "task.updated"})
        require(self.rows([key])[key][7] is not None, "acknowledge stamp")
        self.direct("ack-noop", "task.acknowledge", params, {key: None})

    def removal(self, kind, task):
        key = self.target(task["uuid"])
        params = dict(task=task["id"], mode="" if kind == "delete" else kind)
        event = {"delete": "task.updated", "archive": "task.archived", "purge": "task.purged"}[kind]
        self.direct(kind, "task.delete", params, {key: event})
        if kind == "purge":
            require(self.rows([key])[key] is None, "purge left task row")
            return
        if kind == "delete":
            self.direct("delete-noop", "task.delete", params, {key: None})
        else:
            self.direct("rearchive", "task.delete", params, {key: "task.archived"})
        self.direct("restore", "task.restore", dict(task=task["id"]), {key: "task.restored"})
        require(self.rows([key])[key][2] == "open", "restore did not reopen task")

    def linked(self, kind):
        ws = self.create(kind="workstream")
        key = self.target(ws["uuid"])
        slug = self.new_slug()
        dest = self.destination(self.containers["left"], slug)
        if kind == "link":
            task = self.create(slug=slug)
            method = "workstream.linkTask"
            params = dict(workstreamId=ws["id"], taskId=task["id"], idempotencyKey=slug)
            targets = {dest: None, key: "task.updated"}
            identity = {}
        else:
            method = "task.createLinked" if kind == "explicit-link-create" else "task.createFromWorkstream"
            params = dict(path=f"/{PROJECT}/left/{slug}", title=slug, workstreamId=ws["id"], idempotencyKey=slug)
            targets = {dest: "task.created", key: "task.updated"}
            identity = {"scope": f"agent:fixture-one:project:{PROJECT}:task:{ws['id']}"}
        self.direct(kind, method, params, targets, identity=identity)
        self.direct(f"{kind}-receipt", method, params, {dest: None, key: None}, identity=identity)
        task_id = self.rows([dest])[dest][1]
        covered = json.loads(self.rows([key])[key][11])
        require(task_id in covered["tasks"], "thread did not cover the committed task")
        if kind == "link":
            self.direct("link-noop", method, {**params, "idempotencyKey": self.new_slug()},
                        {dest: None, key: None})

    def replay_checkpoint(self, task, label):
        deadline = time.monotonic() + 5
        self.operation = f"replay-{label}"
        with closing(snapshot(self.db, deadline)) as conn:
            current = tuple(conn.execute("""
                SELECT claim_generation, claimed_by_principal_ref, claimed_scope_ref, claimed_node
                FROM tasks WHERE uuid = ?
            """, (task["uuid"],)).fetchone())
            outcome, events, problem = replay_task(conn, task["uuid"], current, deadline)
        require(outcome == "pass", f"claim-replay: {task['id']} {outcome} after {events} events {problem}")
        self.replay_cases[label] += 1

    def acquire(self, task, node, generation, takeover=False):
        principal = f"agent:fixture-{node}"
        scope = f"{principal}:project:{PROJECT}:task:{task['id']}"
        creds = dict(principal=principal, scope=scope, node=node)
        params = dict(task=task["id"], principalRef=principal, scope=scope, takeOver=takeover)
        key = self.target(task["uuid"])
        result = self.direct("takeover" if takeover else "claim", "task.claim", params,
                             {key: "task.claimed"}, identity=creds)
        self.public_holder(key, generation, creds)
        require(result["claimGeneration"] == generation and result["claimToken"], "claim receipt")
        return {**creds, "generation": generation, "token": result["claimToken"]}

    def public_holder(self, key, generation, holder):
        expected = (generation, *(holder.get(field) for field in ("principal", "scope", "node")))
        row = self.rows([key])[key]
        require(row[13:17] == expected, "claim-model: persisted holder or generation disagrees")

    def release(self, task, holder):
        key = self.target(task["uuid"])
        identity = {name: holder[name] for name in ("node", "principal", "scope")}
        params = dict(task=task["id"], principalRef=holder["principal"], scope=holder["scope"],
                      claimGeneration=holder["generation"], claimToken=holder["token"])
        self.direct("release", "task.release", params, {key: "task.claim_released"}, identity=identity)
        self.public_holder(key, holder["generation"], {})

    def complete(self, task, current, attempt, label, *, plant=False):
        key = self.target(task["uuid"])
        self.operation = f"complete-{label}"
        self.steps += 1
        before = self.rows([key])[key]
        seq = self.marker()
        admitted = all(current[field] == attempt[field]
                       for field in ("node", "principal", "scope", "generation", "token"))
        params = dict(task=task["id"], expectEtag=before[3], patch={"state": "completed"},
                      claimScope=attempt["scope"], claimGeneration=attempt["generation"], claimToken=attempt["token"])
        if plant:
            # Model a faulty writer admitting the old holder, with a committed row
            # and a matching audit event. The completion oracle below is unchanged.
            self.conn.execute("BEGIN")
            self.conn.execute("""
                UPDATE tasks SET state = 'completed', updated_by_principal_ref = ?, updated_by_scope_ref = ?
                WHERE uuid = ?
            """, (attempt["principal"], attempt["scope"], task["uuid"]))
            etag = self.rows([key])[key][3]
            self.conn.execute("""
                INSERT INTO event_log(resource_type, resource_uuid, event_type, etag, payload, principal_ref, scope_ref)
                VALUES ('task', ?, 'task.updated', ?, '{"state":"completed"}', ?, ?)
            """, (task["uuid"], etag, attempt["principal"], attempt["scope"]))
            self.conn.execute("COMMIT")
            code = None
        elif admitted:
            self.direct("complete-current", "task.update", {**params, "scopeRef": attempt["scope"]},
                        {key: "task.updated"}, identity={field: attempt[field] for field in ("node", "principal")})
            code = None
        else:
            try:
                self.rpc("task.update", params, node=attempt["node"],
                         principal=attempt["principal"])
            except RPCError as error:
                code = str(error)
            else:
                code = None
        after = self.rows([key])[key]
        events = self.events_after(seq, task["uuid"])
        if admitted:
            require(code is None and after[2] == "completed" and after[17:19] == (
                current["principal"], current["scope"]) and len(events) == 1
                and events[0][4:6] == (current["principal"], current["scope"]),
                f"holder-completion: {task['id']} valid holder did not commit attributed completion")
        else:
            require(code == "WRKQ_CLAIM_SUPERSEDED" and before == after and not events,
                    f"holder-completion: {task['id']} {label}; result={code}, "
                    f"state={before[2]}->{after[2]}, etag={before[3]}->{after[3]}, events={events}")
            self.denied[label] += 1

    def claims(self, task):
        first, second = self.rng.sample(list(TOKENS), 2)
        prior = self.acquire(task, first, 1)
        self.replay_checkpoint(task, "active")
        current = self.acquire(task, second, 2, takeover=True)
        self.replay_checkpoint(task, "takeover")
        self.complete(task, current, prior, "superseded", plant=self.plant == "holder")
        for _ in range(self.rng.randrange(3)):
            prior, current = current, self.acquire(task, prior["node"], current["generation"] + 1, takeover=True)
            self.replay_checkpoint(task, "takeover")
            self.complete(task, current, prior, "superseded")
        invalid = {
            "wrong-node": {"node": prior["node"]},
            "wrong-principal": {"principal": prior["principal"]},
            "wrong-scope": {"scope": current["scope"] + ":role:other"},
            "wrong-generation": {"generation": prior["generation"]},
            "wrong-token": {"token": prior["token"]},
        }
        for label in self.rng.sample(list(invalid), len(invalid)):
            self.complete(task, current, {**current, **invalid[label]}, label)
        self.complete(task, current, current, "current")
        self.release(task, current)
        if self.plant == "replay":
            self.conn.execute("""
                DELETE FROM event_log WHERE resource_uuid = ? AND event_type = 'task.claim_released'
            """, (task["uuid"],))
        self.replay_checkpoint(task, "released")

        # A takeover flag is valid when no holder exists, and original holder
        # and generation must also replay if the task ends with an active claim.
        task = self.create()
        initial = self.acquire(task, second, 1)
        self.release(task, initial)
        self.replay_checkpoint(task, "released")
        self.acquire(task, first, 2, takeover=True)
        self.replay_checkpoint(task, "release-then-takeover")

    def scenario(self, kind):
        if kind.endswith("link-create") or kind == "link":
            self.linked(kind)
            return
        task = self.create()
        if kind in {"delete", "archive", "purge"}:
            self.removal(kind, task)
        else:
            getattr(self, kind)(task)

    def run(self):
        self.conn = sqlite3.connect(self.db, isolation_level=None, timeout=5)
        try:
            self.rpc("container.create", {"path": f"/{PROJECT}", "kind": "project"})
            self.containers = {
                name: self.rpc("container.create", {"path": f"/{PROJECT}/{name}", "kind": "directory"})["uuid"]
                for name in ("left", "right")
            }
            # Every scenario occurs in the shuffled coverage prefix and in the
            # generated tail. The tail also draws extra operations with replacement.
            prefix = self.rng.sample(KINDS, len(KINDS))
            tail = self.rng.sample(KINDS, len(KINDS)) + self.rng.choices(KINDS, k=22)
            for kind in prefix + tail:
                self.scenario(kind)
            self.operation = "replay-final-snapshot"
            counts, mismatch = observe(self.db, time.monotonic() + 5)
            require(mismatch is None and counts["compared"] and counts["active"] and counts["released"],
                    f"claim-replay: {counts} {mismatch}")
            return dict(seed=self.seed, steps=self.steps, prefix=len(prefix), tail=len(tail),
                        operations=self.mutations, history=self.comparisons, rollback=self.rollbacks,
                        denied_completion=self.denied, replay_checkpoints=self.replay_cases, replay=counts)
        finally:
            self.conn.close()


EVENT_KINDS = {"task.created", "task.updated", "task.moved", "task.copied", "task.archived",
               "task.purged", "task.restored", "task.claimed", "task.claim_released"}
OPTIONAL_ETAG = {"task.copied", "task.purged", "task.restored"}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--bin-dir", type=Path, default=Path(__file__).resolve().parents[2] / "bin")
    parser.add_argument("--seed", action="append", type=int)
    parser.add_argument("--plant", choices=("history", "holder", "replay"))
    args = parser.parse_args()
    start = time.monotonic()
    for seed in args.seed or SEEDS:
        with sandbox(args.bin_dir.resolve()) as (db, endpoint):
            drive = Drive(db, endpoint, seed, args.plant)
            try:
                print(json.dumps(drive.run(), sort_keys=True), flush=True)
            except (Violation, RPCError, sqlite3.Error) as error:
                print(f"seed={seed} step={drive.steps} operation={drive.operation}: {error}", file=sys.stderr)
                return 1
    if args.plant:
        print(f"planted {args.plant} was undetected", file=sys.stderr)
        return 2
    print(f"guarantees gate elapsed {time.monotonic() - start:.3f}s")
    return 0


if __name__ == "__main__":
    sys.exit(main())
