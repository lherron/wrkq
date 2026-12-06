"""Read the latest wrkq replay fact and compare it with the activated revision pair."""

from datetime import datetime
import re

from foundry_probe import Measurement


REVISION = re.compile(r"[0-9a-f]{40}")


def measure(ctx):
    expected = {key: ctx.params.get("expected_" + key) for key in ("checker_revision", "owner_revision")}
    detail = {"expected": expected}
    count = 0

    def result(level, reason, summary):
        detail["reason"] = reason
        return [Measurement("current-state", count, "tasks", level, summary, detail)]

    if not all(isinstance(value, str) and REVISION.fullmatch(value) for value in expected.values()):
        return result("amber", "unconfigured", "Claim replay activation needs both expected revisions")
    if not ctx.facts:
        return result("amber", "missing", "No claim replay measurement in the fact window")
    fact = ctx.facts[-1]
    attrs = fact["attrs"]
    detail["measured"] = attrs
    detail["posted_at"] = fact["at"]
    try:
        count = int(attrs["compared"])
        mismatches = int(attrs["mismatches"])
        max_age = int(ctx.params.get("max_age_seconds", 36 * 3600))
        now, measured_at = (datetime.fromisoformat(value.replace("Z", "+00:00"))
                            for value in (ctx.now, attrs["measured_at"]))
        age = (now - measured_at).total_seconds()
        if not (0 <= mismatches <= count and 0 < max_age <= 48 * 3600):
            raise ValueError
    except (KeyError, ValueError, TypeError):
        count = 0
        return result("amber", "malformed", "Claim replay fact or freshness setting is invalid")

    if age < 0 or age > max_age:
        return result("amber", "stale", "Claim replay measurement is outside the freshness window")
    if attrs.get("outcome") == "unavailable" and attrs.get("reason") != "zero-coverage":
        return result("amber", "unavailable", "Claim replay measurement is unavailable")
    if any(attrs.get(key) != value for key, value in expected.items()):
        return result("amber", "wrong-revision", "Claim replay measurement is for a different revision pair")
    if count == 0:
        return result("amber", "zero-coverage", "Claim replay compared zero tasks")
    if attrs.get("outcome") == "mismatch" and mismatches > 0:
        return result("red", "mismatch", f"Claim history disagrees for {mismatches} of {count} compared tasks")
    if attrs.get("outcome") == "pass" and mismatches == 0:
        return result("ok", "pass", f"Claim history agrees for {count} compared tasks")
    return result("amber", "unavailable", "Claim replay measurement is unavailable")
