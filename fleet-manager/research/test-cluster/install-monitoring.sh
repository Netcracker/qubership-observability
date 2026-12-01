#!/usr/bin/env bash
# Install qubership-monitoring-operator.
# Usage: ./install-monitoring.sh values/monitoring-vm.yaml
set -euo pipefail
LAB="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
VALUES="${1:?values file}"
SRC="${LAB}/src/qubership-monitoring-operator"
CHART="${SRC}/charts/qubership-monitoring-operator"
NS="${MONITORING_NAMESPACE:-monitoring}"
REL="${MONITORING_RELEASE:-monitoring-operator}"
KCTX="${KCTX:-kind-fleet-manager}"

mem_available_kb() {
    docker run --rm --pid=host alpine awk '/MemAvailable/ {print $2}' /proc/meminfo
}
avail="$(mem_available_kb)"
echo "MemAvailable_kB=${avail}"
if [[ "${avail}" -lt 2097152 ]]; then
    echo "Docker VM has under 2 GiB available (${avail} kB). Not installing monitoring."
    exit 2
fi

kubectl --context "${KCTX}" config use-context "${KCTX}" >/dev/null
echo "Building chart dependencies"
helm dependency build "${CHART}"

echo "Applying CRDs server-side (avoids last-applied annotation size limits)"
kubectl --context "${KCTX}" apply --server-side --force-conflicts -f "${CHART}/crds/"
# VictoriaMetrics subchart CRDs are not installed by Helm from an unpacked subchart.
kubectl --context "${KCTX}" apply --server-side --force-conflicts -f "${CHART}/charts/victoriametrics-operator/crds/"

echo "Installing ${REL} from ${VALUES}"
helm upgrade --install "${REL}" "${CHART}" \
    --namespace "${NS}" \
    --create-namespace \
    --values "${LAB}/${VALUES}" \
    --skip-crds \
    --wait --timeout 12m
kubectl --context "${KCTX}" get pods -n "${NS}" -o wide
