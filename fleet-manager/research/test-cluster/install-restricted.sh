#!/usr/bin/env bash
# Service account that can get/list the captured API, except pods, servicemonitors, and loggingservices.
set -euo pipefail
KCTX="${KCTX:-kind-fleet-manager}"
KCTX="$KCTX" python3 - <<'PY' | kubectl --context "$KCTX" apply -f -
import json, os, subprocess
crd = json.loads(subprocess.check_output(["kubectl", "--context", os.environ["KCTX"], "get", "crd", "-o", "json"]))
skip = {("","pods"), ("monitoring.coreos.com","servicemonitors"), ("logging.netcracker.com","loggingservices")}
groups = {}
fixed = [
    ("", ["configmaps","namespaces","nodes","secrets","services"]),
    ("apps", ["daemonsets","deployments","statefulsets"]),
    ("discovery.k8s.io", ["endpointslices"]),
    ("networking.k8s.io", ["ingresses"]),
]
for g, rs in fixed:
    groups.setdefault(g, set()).update(rs)
for item in crd["items"]:
    g = item["spec"]["group"]
    plural = item["spec"]["names"]["plural"]
    if (g, plural) in skip:
        continue
    groups.setdefault(g, set()).add(plural)
rules = []
for g in sorted(groups):
    rules.append({
        "apiGroups": [g],
        "resources": sorted(groups[g]),
        "verbs": ["get", "list"],
    })
rules.append({"nonResourceURLs": ["/api", "/apis", "/version"], "verbs": ["get"]})
doc = {
    "apiVersion": "v1",
    "kind": "List",
    "items": [
        {"apiVersion":"v1","kind":"ServiceAccount","metadata":{"name":"fm-restricted","namespace":"default"}},
        {"apiVersion":"rbac.authorization.k8s.io/v1","kind":"ClusterRole","metadata":{"name":"fm-restricted"},"rules":rules},
        {"apiVersion":"rbac.authorization.k8s.io/v1","kind":"ClusterRoleBinding","metadata":{"name":"fm-restricted"},
            "roleRef":{"apiGroup":"rbac.authorization.k8s.io","kind":"ClusterRole","name":"fm-restricted"},
            "subjects":[{"kind":"ServiceAccount","name":"fm-restricted","namespace":"default"}]},
    ],
}
print(json.dumps(doc))
PY
echo "fm-restricted applied"
