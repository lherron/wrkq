#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
BIN_DIR="$ROOT/bin"

if [[ ! -x "$BIN_DIR/wrkqadm" || ! -x "$BIN_DIR/wrkqd" ]]; then
  echo "Missing binaries. Run: just build" >&2
  exit 1
fi

if ! command -v curl >/dev/null 2>&1; then
  echo "curl is required for this smoke test." >&2
  exit 1
fi

if ! command -v python3 >/dev/null 2>&1; then
  echo "python3 is required for JSON parsing in this smoke test." >&2
  exit 1
fi

TMP_DIR="$(mktemp -d -t wrkqd-smoke-XXXXXX)"
PID1=""

cleanup() {
  if [[ -n "$PID1" ]]; then
    kill "$PID1" >/dev/null 2>&1 || true
    wait "$PID1" >/dev/null 2>&1 || true
  fi
  rm -rf "$TMP_DIR"
}
trap cleanup EXIT

free_port() {
  python3 - <<'PY'
import socket
sock = socket.socket()
sock.bind(("", 0))
port = sock.getsockname()[1]
sock.close()
print(port)
PY
}

wait_health() {
  local base_url="$1"
  for _ in {1..50}; do
    if curl -fsS -H "Content-Type: application/json" -H "X-Wrkq-Principal-Ref: agent:smoke-agent" "$base_url/health" >/dev/null 2>&1; then
      return 0
    fi
    sleep 0.1
  done
  echo "wrkqd did not become healthy at $base_url" >&2
  exit 1
}

init_db() {
  local dir="$1"
  local db_name="$2"
  local db_path="$dir/$db_name"
  local attach_dir="$dir/attachments"
  "$BIN_DIR/wrkqadm" init \
    --db "$db_path" \
    --attach-dir "$attach_dir" \
    --human-slug "smoke-human" \
    --human-name "Smoke Human" \
    --agent-slug "smoke-agent" \
    --agent-name "Smoke Agent" >/dev/null
  echo "$db_path"
}

echo "Temp dir: $TMP_DIR"

HOOK_CATALOG="$TMP_DIR/hook-catalog.json"
cat >"$HOOK_CATALOG" <<'JSON'
{"schemaVersion":"wrkf.hook-catalog.v0","hooks":{}}
JSON

DB1_DIR="$TMP_DIR/db1"
mkdir -p "$DB1_DIR"
DB1_PATH="$(init_db "$DB1_DIR" "wrkq1.db")"

PORT1="$(free_port)"
ADDR1="127.0.0.1:$PORT1"
BASE1="http://$ADDR1/v1"
WRKF_HOOK_CATALOG="$HOOK_CATALOG" "$BIN_DIR/wrkqd" --addr "$ADDR1" --db "$DB1_PATH" >/dev/null 2>&1 &
PID1=$!

wait_health "$BASE1"

python3 - "$BASE1/rpc" <<'PY'
import itertools
import json
import sys
import urllib.error
import urllib.request

url = sys.argv[1]
request_ids = itertools.count(1)


def rpc(method, **params):
    request_id = next(request_ids)
    frame = {"jsonrpc": "2.0", "id": request_id, "method": method, "params": params}
    request = urllib.request.Request(
        url,
        data=json.dumps(frame).encode(),
        headers={
            "Content-Type": "application/json",
            "X-Wrkq-Principal-Ref": "agent:smoke-agent",
        },
    )
    try:
        with urllib.request.urlopen(request, timeout=10) as response:
            reply = json.load(response)
    except urllib.error.HTTPError as error:
        raise SystemExit(f"{method} failed (HTTP {error.code}): {error.read().decode()}") from error
    assert reply["jsonrpc"] == "2.0" and reply["id"] == request_id, reply
    if "error" in reply:
        raise SystemExit(f"{method} failed: {reply['error']}")
    return reply["result"]


init = rpc("rpc.initialize", protocolVersion="2026-06-30", client={"name": "smoke", "version": "0"})
assert init["protocolVersion"] == "2026-06-30", init

tree = rpc("wrkq.task.treeView", path="inbox", states="any")
assert tree["path"] == "inbox", tree

task = rpc(
    "wrkq.task.create",
    path="inbox/smoke-task",
    title="Smoke Task",
    description="Initial smoke test task",
    priority=2,
    labels=["smoke", "wrkqd"],
)
selector = {"task": task["id"]}
listed = rpc("wrkq.task.list", path="inbox", limit=10)
assert any(item["uuid"] == task["uuid"] for item in listed["items"]), listed

shown = rpc("wrkq.task.show", **selector)
assert shown["uuid"] == task["uuid"], shown
patch = {"title": "Smoke Task Updated", "state": "in_progress"}
rpc("wrkq.task.update", **selector, patch=patch)
updated = rpc("wrkq.task.show", **selector)
assert all(updated[key] == value for key, value in patch.items()), updated

comment = rpc("wrkq.comment.add", **selector, body="Smoke test comment")
comments = rpc("wrkq.comment.list", **selector)["items"]
assert any(item["id"] == comment["id"] for item in comments), comments

second = rpc("wrkq.task.create", path="inbox/smoke-task-2", title="Smoke Task 2", description="Second task")
relation = {"fromTask": task["id"], "kind": "relates_to", "toTask": second["id"]}
added = rpc("wrkq.relation.add", **relation)
relations = rpc("wrkq.relation.list", **selector)["items"]
assert any(all(item[key] == added[key] for key in relation) for item in relations), relations
rpc("wrkq.relation.remove", **relation)
assert rpc("wrkq.relation.list", **selector)["items"] == []

archived = rpc("wrkq.task.delete", **selector, mode="archive")
assert archived["state"] == "archived", archived
restored = rpc("wrkq.task.restore", **selector, state="open")
assert restored["state"] == "open" and restored["uuid"] == task["uuid"], restored
PY

kill "$PID1" >/dev/null 2>&1 || true
wait "$PID1" >/dev/null 2>&1 || true
PID1=""

echo "wrkqd smoke test: PASS"
