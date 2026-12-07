#!/usr/bin/env bash
# Upstream OpenTelemetry Operator (cert-manager is already in the cluster), the Qubership
# collector, one Instrumentation, and one Java Pod.
set -euo pipefail
LAB="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
KCTX="${KCTX:-kind-fleet-manager}"
OTEL_OPERATOR_CHART_VERSION="${OTEL_OPERATOR_CHART_VERSION:-0.129.3}"

run_with_buffered_output() {
    local output="$work/$((++command_number))" status=0
    # A detached credential plugin can keep the command's output descriptors open.
    "$@" >"$output.stdout" 2>"$output.stderr" || status=$?
    cat "$output.stdout"
    cat "$output.stderr" >&2
    return "$status"
}

fail_with_pod_diagnostics() {
    local status="$1" message="$2" namespace="$3"
    shift 3
    printf '%s\n' "$message" >&2
    run_with_buffered_output kubectl --context "$KCTX" --request-timeout=15s -n "$namespace" describe "$@" >&2 || true
    exit "$status"
}

avail=$(docker run --rm --pid=host alpine awk '/MemAvailable/ {print $2}' /proc/meminfo)
echo "MemAvailable_kB=${avail}"
if [[ "${avail}" -lt 2097152 ]]; then
    echo "Docker VM has under 2 GiB available. Not installing OpenTelemetry."
    exit 2
fi
helm repo add open-telemetry https://open-telemetry.github.io/opentelemetry-helm-charts --force-update
helm repo update open-telemetry
work="$(mktemp -d)"
command_number=0
trap 'rm -rf -- "$work"' EXIT
trap 'exit 129' HUP
trap 'exit 130' INT
trap 'exit 143' TERM
echo "Installing OpenTelemetry Operator ${OTEL_OPERATOR_CHART_VERSION}"
run_with_buffered_output helm --kube-context "${KCTX}" upgrade --install opentelemetry-operator open-telemetry/opentelemetry-operator \
    --version "${OTEL_OPERATOR_CHART_VERSION}" \
    --namespace opentelemetry-operator-system \
    --create-namespace \
    --set admissionWebhooks.certManager.enabled=true \
    --wait --timeout 8m ||
    fail_with_pod_diagnostics "$?" "OpenTelemetry Operator installation failed." opentelemetry-operator-system pods
kubectl --context "${KCTX}" create namespace otel --dry-run=client -o yaml | kubectl --context "${KCTX}" apply -f -
echo "Installing qubership-open-telemetry-collector"
python3 "$LAB/patch-otel-image.py"
run_with_buffered_output helm --kube-context "${KCTX}" upgrade --install otel-collector \
    "${LAB}/src/qubership-open-telemetry-collector/charts/open-telemetry-collector" \
    --namespace otel \
    --values "${LAB}/values/otel-collector.yaml" \
    --wait --timeout 6m ||
    fail_with_pod_diagnostics "$?" "Qubership OpenTelemetry Collector installation failed." otel pods
run_with_buffered_output kubectl --context "${KCTX}" -n otel rollout status deployment/qubership-open-telemetry-collector --timeout=6m ||
    fail_with_pod_diagnostics "$?" "Qubership OpenTelemetry Collector rollout failed." otel pods
kubectl --context "${KCTX}" apply -f "${LAB}/values/demo-app.yaml"
kubectl --context "${KCTX}" apply -f "${LAB}/values/instrumentation.yaml"
kubectl --context "${KCTX}" apply -f "${LAB}/values/java-sample.yaml"
run_with_buffered_output kubectl --context "${KCTX}" -n demo-app rollout status deployment/demo --timeout=4m ||
    fail_with_pod_diagnostics "$?" "Sample application rollout failed." demo-app pods
run_with_buffered_output kubectl --context "${KCTX}" -n demo-app wait --for=condition=ready pod/java-sample --timeout=6m ||
    fail_with_pod_diagnostics "$?" "Java sample Pod readiness failed." demo-app pod java-sample
kubectl --context "${KCTX}" get pods -n opentelemetry-operator-system
kubectl --context "${KCTX}" get pods -n otel
kubectl --context "${KCTX}" get pods,instrumentation,servicemonitor -n demo-app
kubectl --context "${KCTX}" get servicemonitor -n demo-app-other
