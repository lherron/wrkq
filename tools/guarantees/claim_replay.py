"""Compare public claim state and history in one query-only SQLite snapshot."""

from contextlib import closing
from pathlib import Path
import sqlite3
import time


def snapshot(path, deadline):
    conn = sqlite3.connect(Path(path).resolve().as_uri() + "?mode=ro", uri=True, timeout=1)
    try:
        conn.execute("PRAGMA query_only=ON")
        conn.set_progress_handler(lambda: int(time.monotonic() >= deadline), 1000)
        conn.row_factory = sqlite3.Row
        conn.execute("BEGIN")
        return conn
    except BaseException:
        conn.close()
        raise


def clock_check(deadline):
    if time.monotonic() >= deadline:
        raise TimeoutError


CLAIMS = ("task.claimed", "task.claim_released")


def replay_task(conn, uuid, current, deadline):
    """An ordinary creation event establishes generation zero.

    A reused UUID, copied row or import without a creation event is excluded.
    A claim before the creation is a contradiction when an anchor exists.
    """
    anchors = conn.execute("""
        SELECT id FROM event_log
        WHERE resource_type = 'task' AND resource_uuid = ? AND event_type = 'task.created'
        LIMIT 2
    """, (uuid,)).fetchall()
    if len(anchors) != 1:
        return "unanchored", 0, None
    anchor = anchors[0]["id"]
    if conn.execute("""
        SELECT 1 FROM event_log WHERE resource_type = 'task' AND resource_uuid = ?
        AND event_type = 'task.purged' AND id > ? LIMIT 1
    """, (uuid, anchor)).fetchone():
        return "unanchored", 0, None

    generation = 0
    holder = (None, None, None)
    count = 0
    with closing(conn.execute("""
        SELECT id, event_type, json_valid(payload) AS valid,
            CASE WHEN json_valid(payload) THEN json_extract(payload, '$.claim_generation') END AS generation,
            CASE WHEN json_valid(payload) THEN json_extract(payload, '$.claimed_by') END AS principal,
            CASE WHEN json_valid(payload) THEN json_extract(payload, '$.claimed_scope') END AS scope,
            CASE WHEN json_valid(payload) THEN json_extract(payload, '$.claimed_node') END AS node,
            CASE WHEN json_valid(payload) THEN json_extract(payload, '$.take_over') END AS takeover,
            CASE WHEN json_valid(payload) THEN json_extract(payload, '$.prior_holder') END AS prior_principal,
            CASE WHEN json_valid(payload) THEN json_extract(payload, '$.prior_node') END AS prior_node
        FROM event_log WHERE resource_type = 'task' AND resource_uuid = ?
            AND event_type IN (?, ?) ORDER BY id
    """, (uuid, *CLAIMS))) as events:
        for event in events:
            clock_check(deadline)
            count += 1
            seq = event["id"]
            if not event["valid"] or seq <= anchor:
                return "mismatch", count, {"reason": "invalid-claim-event", "event": seq}
            expected = generation + (event["event_type"] == "task.claimed")
            if type(event["generation"]) is not int or event["generation"] != expected:
                return "mismatch", count, {"reason": "claim-generation", "event": seq,
                                            "expected_generation": expected}
            if event["event_type"] == "task.claimed":
                if holder[0] and event["takeover"] != 1:
                    return "mismatch", count, {"reason": "claim-with-existing-holder", "event": seq}
                holder = (event["principal"], event["scope"], event["node"])
                if not all(isinstance(value, str) and value for value in holder):
                    return "mismatch", count, {"reason": "incomplete-public-holder", "event": seq}
                generation = expected
            else:
                if not holder[0] or (holder[0], holder[2]) != (event["prior_principal"], event["prior_node"]):
                    return "mismatch", count, {"reason": "release-holder", "event": seq}
                holder = (None, None, None)
    expected = (generation, *holder)
    if expected != current:
        return "mismatch", count, {"reason": "claim-projection", "replayed_generation": generation,
                                    "row_generation": current[0],
                                    "differing_fields": [field for field, a, b in zip(
                                        ("generation", "principal", "scope", "node"), expected, current) if a != b]}
    return "pass", count, None


def coverage():
    return dict(candidates=0, compared=0, active=0, released=0, claim_events=0,
                excluded_unanchored=0, excluded_purged=0, excluded_missing=0, mismatches=0)


def observe(path, deadline):
    """Consider every task with row or event evidence of a claim, across the owner store."""
    counts = coverage()
    first_mismatch = None
    with closing(snapshot(path, deadline)) as conn, closing(conn.execute("""
        WITH candidates(uuid) AS (
            SELECT uuid FROM tasks WHERE claim_generation > 0 OR claimed_by_principal_ref IS NOT NULL
            UNION
            SELECT resource_uuid FROM event_log
            WHERE event_type IN (?, ?) AND resource_type = 'task' AND resource_uuid IS NOT NULL
        )
        SELECT candidates.uuid, t.id, t.claim_generation, t.claimed_by_principal_ref,
            t.claimed_scope_ref, t.claimed_node,
            CASE WHEN t.uuid IS NULL THEN EXISTS (
                SELECT 1 FROM event_log WHERE resource_type = 'task' AND resource_uuid = candidates.uuid
                AND event_type = 'task.purged'
            ) END AS purged
        FROM candidates LEFT JOIN tasks t ON t.uuid = candidates.uuid
        ORDER BY candidates.uuid
    """, CLAIMS)) as candidates:
        for uuid, task, *columns, purged in candidates:
            clock_check(deadline)
            counts["candidates"] += 1
            if task is None:
                counts["excluded_purged" if purged else "excluded_missing"] += 1
                continue
            result, events, mismatch = replay_task(conn, uuid, tuple(columns), deadline)
            if result == "unanchored":
                counts["excluded_unanchored"] += 1
                continue
            counts["compared"] += 1
            counts["active" if columns[1] else "released"] += 1
            counts["claim_events"] += events
            if mismatch:
                counts["mismatches"] += 1
                if first_mismatch is None:
                    first_mismatch = {"task": task, **mismatch}
    clock_check(deadline)
    return counts, first_mismatch
