#!/usr/bin/env python3
"""Run the owner's read-only claim replay once and optionally publish its result."""

import argparse
from datetime import datetime, timezone
import json
import os
from pathlib import Path
import re
import signal
import sqlite3
import subprocess
import sys
import time
from urllib.error import URLError
from urllib.parse import urlsplit
import uuid

from claim_replay import clock_check, coverage, observe
from workrpc import RPCError, initialize

FACT = "guarantee.claim_replay"
PUBLISHER = "agent:wrkq-claim-replay"
SOURCE_FILES = ("run_claim_replay.py", "claim_replay.py", "workrpc.py")
REVISION = re.compile(r"[0-9a-f]{40}")


def source_revision():
    source = Path(__file__).resolve().parent
    root = source.parents[1]

    def git(*argv):
        env = {key: value for key, value in os.environ.items() if not key.startswith("GIT_")}
        return subprocess.check_output(["git", "-C", root, *argv], env=env, stderr=subprocess.DEVNULL,
                                       timeout=3)

    revision = git("rev-parse", "HEAD").decode().strip()
    for name in SOURCE_FILES:
        file = source / name
        if git("cat-file", "blob", f"{revision}:{file.relative_to(root)}") != file.read_bytes():
            raise ValueError("checker source differs from HEAD")
    return revision


def owner_identity(endpoint, token, db, deadline):
    clock_check(deadline)
    owner = initialize(endpoint, token, timeout=min(3, deadline - time.monotonic()))
    server = owner["server"]
    if not REVISION.fullmatch(server.get("revision", "")) or not db.samefile(owner["database"]["path"]):
        raise ValueError("owner identity is not comparable")
    file = db.stat()
    return server["revision"], server["pid"], owner["database"]["migrationHash"], file.st_dev, file.st_ino


def measure(args):
    start = time.monotonic()
    deadline = start + args.timeout
    counts = coverage()
    checker = owner = "unknown"
    reason = "unavailable"
    mismatch = None

    def timed_out(*_):
        raise TimeoutError

    signal.signal(signal.SIGALRM, timed_out)
    signal.setitimer(signal.ITIMER_REAL, args.timeout)
    try:
        checker = source_revision()
        token = args.token_file.read_text().strip()
        if not token:
            raise ValueError("empty token")
        before = owner_identity(args.owner, token, args.db, deadline)
        owner = before[0]
        counts, mismatch = observe(args.db, deadline)
        if owner_identity(args.owner, token, args.db, deadline) != before or source_revision() != checker:
            raise ValueError("revision or database changed during observation")
        clock_check(deadline)
        reason = "claim-mismatch" if mismatch else "compared" if counts["compared"] else "zero-coverage"
    except (TimeoutError, subprocess.TimeoutExpired):
        reason = "timeout"
    except (sqlite3.Error, URLError, RPCError, OSError, ValueError, KeyError, subprocess.SubprocessError):
        reason = "timeout" if time.monotonic() >= deadline else "unavailable"
    finally:
        signal.setitimer(signal.ITIMER_REAL, 0)

    outcome = {"compared": "pass", "claim-mismatch": "mismatch"}.get(reason, "unavailable")
    return dict(outcome=outcome, reason=reason, checker_revision=checker, owner_revision=owner,
                measured_at=datetime.now(timezone.utc).isoformat(timespec="seconds"),
                elapsed_ms=round(1000 * (time.monotonic() - start)), **counts,
                **({"first_mismatch": mismatch} if outcome == "mismatch" else {}))


def publish(args, result):
    target = urlsplit(args.owner)
    locator = f"rpc://{target.netloc}"
    env = {key: value for key, value in os.environ.items()
           if not key.startswith(("WRKQ", "HRC_", "ASP_", "AGENT_"))}
    env["WRKQD_TOKEN_FILE"] = str(args.token_file.resolve())
    env["HRC_SESSION_REF"] = ""
    attrs = [x for key, value in result.items() if key != "first_mismatch"
             for x in ("--attr", f"{key}={value}")]
    argv = [args.wrkp, "--db", locator, "--as", PUBLISHER, "post", args.publish,
            "--type", FACT, "--key", f"{FACT}:{uuid.uuid4()}",
            "-m", f"Claim replay {result['outcome']} ({result['compared']} compared)", *attrs]
    subprocess.run(argv, env=env, timeout=10, stdout=subprocess.DEVNULL,
                   stderr=subprocess.DEVNULL, check=True)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--db", required=True, type=Path, help="local path served by the named owner")
    parser.add_argument("--owner", required=True, help="http://host:port of the local serving wrkqd")
    parser.add_argument("--token-file", required=True, type=Path)
    parser.add_argument("--timeout", type=float, default=30, help="maximum seconds for measurement")
    parser.add_argument("--publish", metavar="PROJECT", help="post one project fact via the measured owner")
    parser.add_argument("--wrkp", type=Path, default=Path.home() / ".local/bin/wrkp")
    args = parser.parse_args()
    owner = urlsplit(args.owner)
    if (owner.scheme != "http" or not owner.hostname or not owner.port or owner.username is not None
            or owner.path or owner.query or owner.fragment or not 0 < args.timeout <= 300):
        parser.error("expected an http://host:port owner and a timeout in (0, 300] seconds")
    result = measure(args)
    print(json.dumps(result, sort_keys=True), flush=True)
    if args.publish:
        try:
            publish(args, result)
        except (OSError, subprocess.SubprocessError):
            print("claim replay fact publication failed", file=sys.stderr)
            return 3
    return {"pass": 0, "mismatch": 1, "unavailable": 2}[result["outcome"]]


if __name__ == "__main__":
    sys.exit(main())
