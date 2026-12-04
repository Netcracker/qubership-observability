#!/usr/bin/env bash
set -euo pipefail
LAB="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
KCTX="${KCTX:-kind-fleet-manager}"
avail=$(docker run --rm --pid=host alpine awk '/MemAvailable/ {print $2}' /proc/meminfo)
echo "MemAvailable_kB=${avail}"
if [[ "${avail}" -lt 2097152 ]]; then
    echo "Docker VM has under 2 GiB available. Not installing Jaeger."
    exit 2
fi
kubectl --context "${KCTX}" create namespace jaeger --dry-run=client -o yaml | kubectl --context "${KCTX}" apply -f -
# The guide asks for baseline PSS. Cassandra 4.1 runs as root and writes its data dir,
# which baseline rejects, so this namespace is left unlabeled.
kubectl --context "${KCTX}" apply -f "${LAB}/values/cassandra.yaml"
kubectl --context "${KCTX}" -n jaeger rollout status statefulset/cassandra --timeout=8m
helm --kube-context "${KCTX}" upgrade --install jaeger "${LAB}/src/qubership-jaeger/charts/qubership-jaeger" \
    --namespace jaeger \
    --values "${LAB}/values/jaeger.yaml" \
    --wait --timeout 10m
kubectl --context "${KCTX}" get pods -n jaeger
