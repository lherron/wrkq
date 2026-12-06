"""Small HTTP transport for the gates. Diagnostics omit request and response data."""

import json
from urllib.request import Request, urlopen


class RPCError(Exception):
    pass


def call(endpoint, token, method, params, *, principal=None, scope=None, timeout=5):
    headers = {"Authorization": f"Bearer {token}", "Content-Type": "application/json"}
    if principal:
        headers["X-Wrkq-Principal-Ref"] = principal
    if scope:
        headers["X-Wrkq-Scope-Ref"] = scope
    data = json.dumps(dict(jsonrpc="2.0", id=1, method=method, params=params)).encode()
    with urlopen(Request(endpoint + "/v1/rpc", data=data, headers=headers), timeout=timeout) as response:
        frame = json.load(response)
    if "error" in frame:
        error = frame["error"]
        raise RPCError(error.get("data", {}).get("code", error["code"]))
    return frame["result"]


def initialize(endpoint, token, timeout=5):
    return call(endpoint, token, "rpc.initialize", {"protocolVersion": "2026-06-30"}, timeout=timeout)
