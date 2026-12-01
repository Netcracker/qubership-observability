#!/usr/bin/env bash
# Upstream OpenTelemetry Operator (cert-manager is already in the cluster), the Qubership
# collector, one Instrumentation, and one Java Pod.
set -euo pipefail
LAB="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
KCTX="${KCTX:-kind-fleet-manager}"
OTEL_OPERATOR_CHART_VERSION="${OTEL_OPERATOR_CHART_VERSION:-0.129.3}"
avail=$(docker run --rm --pid=host alpine awk '/MemAvailable/ {print $2}' /proc/meminfo)
echo "MemAvailable_kB=${avail}"
if [[ "${avail}" -lt 2097152 ]]; then
    echo "Docker VM has under 2 GiB available. Not installing OpenTelemetry."
    exit 2
fi
helm repo add open-telemetry https://open-telemetry.github.io/opentelemetry-helm-charts --force-update
helm repo update open-telemetry
echo "Installing OpenTelemetry Operator ${OTEL_OPERATOR_CHART_VERSION}"
helm --kube-context "${KCTX}" upgrade --install opentelemetry-operator open-telemetry/opentelemetry-operator \
    --version "${OTEL_OPERATOR_CHART_VERSION}" \
    --namespace opentelemetry-operator-system \
    --create-namespace \
    --set admissionWebhooks.certManager.enabled=true \
    --wait --timeout 8m
kubectl --context "${KCTX}" create namespace otel --dry-run=client -o yaml | kubectl --context "${KCTX}" apply -f -
echo "Installing qubership-open-telemetry-collector"
python3 "$LAB/patch-otel-image.py"
if ! helm --kube-context "${KCTX}" upgrade --install otel-collector \
    "${LAB}/src/qubership-open-telemetry-collector/charts/open-telemetry-collector" \
    --namespace otel \
    --values "${LAB}/values/otel-collector.yaml" \
    --wait --timeout 6m; then
    echo "qubership collector helm --wait failed; pod status follows"
    kubectl --context "${KCTX}" -n otel describe pods | sed -n '/Events:/,$p' | head -40
fi
kubectl --context "${KCTX}" apply -f "${LAB}/values/demo-app.yaml"
kubectl --context "${KCTX}" apply -f "${LAB}/values/instrumentation.yaml"
kubectl --context "${KCTX}" apply -f "${LAB}/values/java-sample.yaml"
kubectl --context "${KCTX}" -n demo-app rollout status deployment/demo --timeout=4m
kubectl --context "${KCTX}" -n demo-app wait --for=condition=ready pod/java-sample --timeout=6m ||
    kubectl --context "${KCTX}" -n demo-app describe pod java-sample | sed -n '/Events:/,$p' | head -30
kubectl --context "${KCTX}" get pods -n opentelemetry-operator-system
kubectl --context "${KCTX}" get pods -n otel
kubectl --context "${KCTX}" get pods,instrumentation,servicemonitor -n demo-app
kubectl --context "${KCTX}" get servicemonitor -n demo-app-other
