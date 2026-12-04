#!/usr/bin/env bash
# One-broker Qubership Kafka (tag 2.8.8) plus kafka-services with monitoring on.
set -euo pipefail
LAB="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
KCTX="${KCTX:-kind-fleet-manager}"
SRC="${LAB}/src/qubership-kafka/operator/charts/helm"
avail=$(docker run --rm --pid=host alpine awk '/MemAvailable/ {print $2}' /proc/meminfo)
echo "MemAvailable_kB=${avail}"
if [[ "${avail}" -lt 2097152 ]]; then
    echo "Docker VM has under 2 GiB available. Not installing Kafka."
    exit 2
fi
kubectl --context "${KCTX}" create namespace kafka --dry-run=client -o yaml | kubectl --context "${KCTX}" apply -f -
echo "Applying Kafka CRDs"
kubectl --context "${KCTX}" apply --server-side --force-conflicts -f "${SRC}/kafka/crds/crd.yaml"
kubectl --context "${KCTX}" apply --server-side --force-conflicts -f "${SRC}/kafka-service/crds/crd.yaml"
echo "Installing kafka"
helm --kube-context "${KCTX}" upgrade --install kafka "${SRC}/kafka" \
    --namespace kafka \
    --values "${LAB}/values/kafka.yaml" \
    --skip-crds \
    --wait --timeout 12m
echo "Waiting for the broker"
kubectl --context "${KCTX}" -n kafka wait --for=condition=ready pod -l component=kafka --timeout=10m
echo "Installing kafka-service"
helm --kube-context "${KCTX}" upgrade --install kafka-service "${SRC}/kafka-service" \
    --namespace kafka \
    --values "${LAB}/values/kafka-service.yaml" \
    --skip-crds \
    --wait --timeout 10m
kubectl --context "${KCTX}" get pods -n kafka
