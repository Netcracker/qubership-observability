#!/usr/bin/env bash
# Create the shared lab on a Mac with Docker Desktop. Run once from a fresh lab directory.
set -euo pipefail
umask 077

lab_files="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
lab_dir="$HOME/fleet-manager-lab"
cluster=fleet-manager-lab
export KUBECONFIG="$lab_dir/kubeconfig"

if kind get clusters | grep -Fxq "$cluster"; then
    echo "The shared lab already exists. Use the start procedure in the lab inventory." >&2
    exit 1
fi

clusters="$(docker ps -a --filter label=io.x-k8s.kind.cluster --format '{{.Label "io.x-k8s.kind.cluster"}}' | sort -u)"
if [[ "$(printf '%s\n' "$clusters" | awk 'NF { n++ } END { print n+0 }')" -ge 2 ]]; then
    echo "Two kind clusters already exist, counting stopped clusters." >&2
    exit 1
fi

mkdir -p "$lab_dir/src"
kind create cluster --name "$cluster" --image kindest/node:v1.35.0 --kubeconfig "$KUBECONFIG" --wait 120s

cd "$lab_dir/src"
checkout() {
    local repo="$1" ref="$2" commit="$3"
    git init -q "$repo"
    git -C "$repo" fetch --quiet --depth 1 "https://github.com/Netcracker/$repo.git" "$ref"
    git -C "$repo" checkout --quiet --detach FETCH_HEAD
    [[ "$(git -C "$repo" rev-parse HEAD)" == "$commit" ]]
}

checkout qubership-monitoring-operator refs/tags/v0.88.1 144ab458f747f7ada1c619ab442cfcd22bd44189
checkout qubership-logging-operator refs/tags/v14.33.0 38ae6a81011038c84e5bb5300b12ee74c3d9cde3
checkout qubership-jaeger refs/tags/v0.29.0 0ecd4656c7859ac58fdf03d804d045308b1b0f9e
checkout qubership-open-telemetry-collector refs/tags/v1.4.0 d6351d45c9de876de3796c680ec0bd7331396999
checkout qubership-diag-proxy refs/tags/1.5.0 7fca43ff1b82b462dcac649ca8f3f028ad8bd0dd
checkout qubership-profiler-agent aaa3b97df104fd07d19459396bda633b38e38818 aaa3b97df104fd07d19459396bda633b38e38818

monitoring=qubership-monitoring-operator/charts/qubership-monitoring-operator
helm dependency build "$monitoring"
kubectl apply --server-side -f "$monitoring/crds/" \
    -f "$monitoring/charts/victoriametrics-operator/crds/" -f "$monitoring/charts/grafana-operator/crds/"
helm install monitoring-operator "$monitoring" -n monitoring --create-namespace --skip-crds \
    -f "$lab_files/monitoring.yaml"

helm install traefik traefik --repo https://traefik.github.io/charts --version 43.3.0 \
    -n ingress-system --create-namespace --set service.spec.type=ClusterIP \
    --set providers.kubernetesCRD.enabled=false --set ingressClass.isDefaultClass=true
kubectl apply -f https://github.com/kubernetes-sigs/metrics-server/releases/download/v0.8.0/components.yaml
kubectl -n kube-system patch deployment metrics-server --type=json \
    -p '[{"op":"add","path":"/spec/template/spec/containers/0/args/-","value":"--kubelet-insecure-tls"}]'

logging=qubership-logging-operator/charts
kubectl apply --server-side -f "$logging/qubership-logging-operator/crds"
helm install victorialogs "$logging/qubership-victorialogs" -n logging --create-namespace \
    --set victorialogs.retentionPeriod=1d,victorialogs.storage.size=2Gi,victorialogs.storage.storageClassName=standard \
    --set victorialogs.dockerImage=docker.io/victoriametrics/victoria-logs:v1.53.0
helm install logging "$logging/qubership-logging-operator" -n logging --skip-crds \
    --set containerRuntimeType=containerd,osKind=ubuntu,operatorImage=ghcr.io/netcracker/qubership-logging-operator:14.33.0 \
    --set graylog.install=false,fluentbit.install=true,fluentd.install=true \
    --set fluentbit.graylogOutput=false,fluentd.graylogOutput=false \
    --set fluentbit.output.http.enabled=true,fluentbit.output.http.host=victorialogs.logging.svc,fluentbit.output.http.port=9428 \
    --set fluentd.output.http.enabled=true,fluentd.output.http.host=http://victorialogs.logging.svc:9428
kubectl apply -f "$lab_files/victorialogs-route.yaml"

helm install alloy alloy --repo https://grafana.github.io/helm-charts --version 1.16.0 \
    -n profiling --create-namespace --set controller.type=deployment
helm install beyla beyla --repo https://grafana.github.io/helm-charts --version 1.16.22 \
    -n profiling --set 'config.data.discovery.instrument[0].k8s_namespace=fm-sample'

otel=qubership-open-telemetry-collector/charts/open-telemetry-collector
sed -i '' 's/template "otec.image"/template "otec.image" ./' "$otel/templates/deployment.yaml"
helm install otel "$otel" -n otel --create-namespace \
    --set imageTag=v1.4.0,MONITORING_ENABLED=true,JAEGER_COLLECTOR_HOST=jaeger-collector.jaeger.svc \
    --set OTEC_TAILBASED_GENERAL_PARAMETERS=null,OTEC_TAILBASED_POLICIES_PARAMETERS=null

kubectl create namespace jaeger
kubectl apply -f "$lab_files/jaeger-storage/"
kubectl -n jaeger rollout status statefulset/cassandra --timeout=5m
helm install jaeger qubership-jaeger/charts/qubership-jaeger -n jaeger --timeout 5m \
    --set cassandraSchemaJob.host=cassandra.jaeger.svc,cassandraSchemaJob.datacenter=datacenter1 \
    --set readinessProbe.install=false,statusProvisioner.install=false,hotrod.install=false,integrationTests.install=false \
    --set jaeger.prometheusMonitoringDashboard=false \
    --set query.ingress.install=true,query.ingress.host=jaeger.fleet-manager.test \
    --set CLOUD_PUBLIC_HOST=fleet-manager.test,GATEWAY_SYSTEM_TYPE=legacy-ingress

profiler=qubership-profiler-agent/deploy/charts/profiler-backend
profiler_image=fleet-manager/profiler-backend:aaa3b97
docker build --platform linux/arm64 -f qubership-profiler-agent/apps/profiler-backend/Dockerfile \
    -t "$profiler_image" qubership-profiler-agent
kind load docker-image "$profiler_image" --name "$cluster"
helm repo add seaweedfs https://seaweedfs.github.io/seaweedfs/helm
helm dependency build "$profiler"
private_values="$(mktemp "$lab_dir/profiler-values.XXXXXX")"
trap 'rm -f -- "$private_values"' EXIT
python3 - >"$private_values" <<'PY'
import json
import secrets

access_key = "lab" + secrets.token_hex(8)
secret_key = "lab" + secrets.token_hex(16)
credentials = {"accessKey": access_key, "secretKey": secret_key}
print(json.dumps({
    "s3": {"auth": credentials},
    "seaweedfs": {"s3": {"credentials": {"admin": credentials}}},
}))
PY
helm install profiler-backend "$profiler" -n profiler --create-namespace -f "$private_values" \
    --set seaweedfs.enabled=true,image.repository=fleet-manager/profiler-backend,image.tag=aaa3b97 \
    --set collector.replicas=1,query.replicas=1,collector.storage.storageClassName=standard \
    --set query.ingress.enabled=true,query.ingress.host=profiler.fleet-manager.test

kubectl apply -f "$lab_files/workloads/"
docker pull --platform linux/arm64 ghcr.io/netcracker/diag-proxy:1.5.0
docker image save --platform linux/arm64 ghcr.io/netcracker/diag-proxy:1.5.0 |
    docker exec -i "$cluster-control-plane" ctr --namespace k8s.io images import --platform linux/arm64 -
diag=qubership-diag-proxy/charts/diag-proxy
sed -i '' 's|^    name: .*SERVICE_NAME.*$|    app.kubernetes.io/name: "{{ .Values.SERVICE_NAME }}"|' \
    "$diag/templates/service.yaml"
helm install diag-proxy "$diag" -n fm-sample \
    --set SERVICE_NAME=nc-diagnostic-agent,IMAGE_REPOSITORY=ghcr.io/netcracker/diag-proxy,TAG=1.5.0 \
    --set JAEGER_NS=jaeger,ESC_COLLECTOR_NS=profiler,ESC_COLLECTOR_HOST=profiler-backend-collector-agent.profiler.svc \
    --set ESC_STATIC_HOST=profiler-backend-query.profiler.svc

kubectl get pods,ingress -A
