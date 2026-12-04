#!/usr/bin/env bash
# Install VictoriaLogs, then the logging operator (Fluent Bit and FluentD, Graylog off).
set -euo pipefail
LAB="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
SRC="${LAB}/src/qubership-logging-operator"
KCTX="${KCTX:-kind-fleet-manager}"
NS=logging

avail=$(docker run --rm --pid=host alpine awk '/MemAvailable/ {print $2}' /proc/meminfo)
echo "MemAvailable_kB=${avail}"
if [[ "${avail}" -lt 2097152 ]]; then
    echo "Docker VM has under 2 GiB available. Not installing logging."
    exit 2
fi

kubectl --context "${KCTX}" apply --server-side --force-conflicts -f "${SRC}/charts/qubership-logging-operator/crds/"
# Fluent Bit and FluentD templates render GrafanaDashboard objects with no switch.
# Grafana itself stays off. Only the CRD is applied, from the monitoring chart that ships it.
kubectl --context "${KCTX}" apply --server-side --force-conflicts \
    -f "${LAB}/src/qubership-monitoring-operator/charts/qubership-monitoring-operator/charts/grafana-operator/crds/integreatly.org_grafanadashboards.yaml"

echo "Installing victorialogs"
helm --kube-context "${KCTX}" upgrade --install victorialogs "${SRC}/charts/qubership-victorialogs" \
    --namespace "${NS}" --create-namespace \
    --values "${LAB}/values/victorialogs.yaml" \
    --wait --timeout 8m
kubectl --context "${KCTX}" apply -f "${LAB}/values/victorialogs-ingress.yaml"

echo "Installing logging-service"
helm --kube-context "${KCTX}" upgrade --install logging-service "${SRC}/charts/qubership-logging-operator" \
    --namespace "${NS}" \
    --values "${LAB}/values/logging.yaml" \
    --skip-crds \
    --wait --timeout 10m
kubectl --context "${KCTX}" get pods,ingress -n "${NS}"
