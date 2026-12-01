"""Access to the Kubernetes part of the snapshot (port of lib/kubernetes.rego).

Every read has an outcome; a rule may use the items of a read only when the
outcome is "ok", and reports anything else as a limitation through
limitation_for.
"""

REASON_TEXT = {
    "forbidden": "access denied (HTTP 403) when listing %s",
    "unsupported": "the cluster does not serve %s",
    "failed": "the request for %s failed",
    "not_collected": "%s was not collected",
}


DEFAULT_RESULT = {"status": "limitation", "value": "unknown", "reason": "rule reached no conclusion"}


class NoConclusion(Exception):
    """The rule cannot decide; the evaluator reports DEFAULT_RESULT.

    Raised where the Rego rule is undefined, such as items of a read that is not
    "ok" or that has no items, so that a rule cannot turn missing data into a
    definite status.
    """


class RuleConflict(Exception):
    """Two answers for one question, where Rego raises a conflict error."""


class Snapshot:
    def __init__(self, snapshot):
        self.raw = snapshot
        self.kubernetes = snapshot.get("kubernetes") or {}

    def readable(self, resource):
        """An "ok" read with items as a list. The collector always writes items for an
        ok read (docs/Design.md, section 3), so one without a list is a failed read."""
        entry = self.kubernetes.get(resource)
        return isinstance(entry, dict) and entry.get("outcome") == "ok" and isinstance(entry.get("items"), list)

    def items(self, resource):
        if not self.readable(resource):
            raise NoConclusion(resource)
        return self.kubernetes[resource]["items"]

    def items_or_empty(self, resource):
        return self.items(resource) if self.readable(resource) else []

    def items_in(self, resource, namespace):
        return [o for o in self.items_or_empty(resource) if o["metadata"].get("namespace") == namespace]

    def outcome(self, resource):
        entry = self.kubernetes.get(resource)
        if entry is None:
            return "not_collected"
        if entry.get("outcome") == "ok" and not self.readable(resource):
            return "failed"
        return entry.get("outcome")

    def reason(self, resource):
        return REASON_TEXT[self.outcome(resource)] % resource

    def limitation_for(self, resource):
        return {"status": "limitation", "value": "unknown", "reason": self.reason(resource)}


def evidence(resource, obj, field, value):
    """Evidence entry for one field of one object."""
    return {
        "resource": resource,
        "namespace": obj["metadata"].get("namespace", ""),
        "name": obj["metadata"]["name"],
        "field": field,
        "value": value,
    }


def ref_succeeds(obj, key):
    """Whether obj.key, written alone as a Rego expression, succeeds.

    The expression fails when the key is absent and also when its value is false, so
    this is not a test of presence: a key set to false gives False.
    """
    return isinstance(obj, dict) and key in obj and obj[key] is not False


def labels(obj):
    return obj["metadata"].get("labels") or {}
