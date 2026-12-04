#!/usr/bin/env bash
# Save raw Kubernetes API responses. Strips metadata.managedFields.
# Secrets are requested as PartialObjectMetadata only.
#
# Usage:
#   ./capture.sh <output-dir> [kubectl --as identity]
# Example:
#   ./capture.sh ../rego-feasibility/api/vm-backend
#   ./capture.sh ../rego-feasibility/api/denied system:serviceaccount:default:fm-restricted
set -euo pipefail
OUT="${1:?output directory}"
AS_USER="${2:-}"
KCTX="${KCTX:-kind-fleet-manager}"
mkdir -p "$OUT"

# Namespaces that hold the components this lab installed, including the ingress stack of the cluster setup.
CONFIGMAP_NS=(
    cert-manager istio-system local-path-storage
    monitoring logging jaeger kafka
    otel opentelemetry-operator-system
    demo-app demo-app-other
)

# One proxy for the whole run. kubectl get --raw drops the HTTP body on 403, so a miss
# is retried here and the API Status document is what gets saved.
PROXY_PORT=""
PROXY_PID=""
ensure_proxy() {
    [[ -n "$PROXY_PORT" ]] && return 0
    PROXY_PORT="$(python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1",0)); print(s.getsockname()[1]); s.close()')"
    local log
    log="$(mktemp)"
    local -a cmd=(kubectl --context "$KCTX" proxy --port="$PROXY_PORT" --address=127.0.0.1 --accept-hosts='^127\.0\.0\.1$')
    [[ -n "$AS_USER" ]] && cmd+=(--as="$AS_USER")
    "${cmd[@]}" >"$log" 2>&1 &
    PROXY_PID=$!
    local _
    for _ in 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16 17 18 19 20; do
        curl -sf -o /dev/null "http://127.0.0.1:${PROXY_PORT}/version" && return 0
        sleep 0.2
    done
    echo "proxy did not start" >&2
    cat "$log" >&2
    return 1
}
trap '[[ -n "${PROXY_PID:-}" ]] && kill "$PROXY_PID" >/dev/null 2>&1 || true' EXIT

path_to_file() {
    local p="${1%%\?*}"
    p="${p#/}"
    [[ -n "$p" ]] || p="root"
    printf '%s.json' "${p//\//__}"
}

# kubectl get --raw has no header flag in kubectl 1.36. Secrets use kubectl proxy so the
# PartialObjectMetadata Accept header can be set without putting a token in this script.
fetch_body() {
    local path="$1"
    local accept="$2"
    local tmp="$3"
    local err="$4"
    if [[ -z "$accept" ]]; then
        local -a cmd=(kubectl --context "$KCTX" get --raw "$path")
        [[ -n "$AS_USER" ]] && cmd+=(--as="$AS_USER")
        set +e
        "${cmd[@]}" >"$tmp" 2>"$err"
        local rc=$?
        set -e
        echo "$rc"
        return
    fi
    local port log pid
    port="$(python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1",0)); print(s.getsockname()[1]); s.close()')"
    log="$(mktemp)"
    local -a cmd=(kubectl --context "$KCTX" proxy --port="$port" --address=127.0.0.1 --accept-hosts='^127\.0\.0\.1$')
    [[ -n "$AS_USER" ]] && cmd+=(--as="$AS_USER")
    "${cmd[@]}" >"$log" 2>&1 &
    pid=$!
    local _
    for _ in 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15; do
        curl -sf -o /dev/null "http://127.0.0.1:${port}/version" && break
        sleep 0.2
    done
    local code
    code="$(curl -sS -H "Accept: ${accept}" -o "$tmp" -w '%{http_code}' "http://127.0.0.1:${port}${path}" 2>"$err" || true)"
    kill "$pid" >/dev/null 2>&1 || true
    wait "$pid" 2>/dev/null || true
    rm -f "$log"
    if [[ "$code" =~ ^2 ]]; then echo 0; else echo 1; fi
}

fetch() {
    local path="$1"
    local accept="${2:-}"
    local name="${3:-}"
    local dest="$OUT/${name:-$(path_to_file "$path")}"
    local tmp err rc
    tmp="$(mktemp)"
    err="$(mktemp)"
    rc="$(fetch_body "$path" "$accept" "$tmp" "$err")"
    if [[ ! -s "$tmp" ]]; then
        ensure_proxy
        if [[ -n "$accept" ]]; then
            curl -sS -H "Accept: ${accept}" -o "$tmp" "http://127.0.0.1:${PROXY_PORT}${path}" || true
        else
            curl -sS -o "$tmp" "http://127.0.0.1:${PROXY_PORT}${path}" || true
        fi
    fi
    if [[ ! -s "$tmp" ]]; then
        python3 - "$err" "$tmp" <<'PY'
import sys
err, tmp = sys.argv[1], sys.argv[2]
text = open(err, encoding="utf-8", errors="replace").read()
start = text.find("{")
if start >= 0:
    open(tmp, "w", encoding="utf-8").write(text[start:])
PY
    fi
    if [[ -s "$tmp" ]] && jq -e . "$tmp" >/dev/null 2>&1; then
        jq 'def stripm:
            if type == "object" then
                (if (.metadata | type) == "object" then .metadata |= del(.managedFields) else . end)
                | (if (.metadata.annotations | type) == "object"
                    then .metadata.annotations |= with_entries(select(.key | contains("last-applied") | not))
                    else . end)
                | (if (.items | type) == "array" then .items |= map(stripm) else . end)
            else . end;
        stripm' "$tmp" >"$dest"
    elif [[ -s "$tmp" ]]; then
        cp "$tmp" "$dest"
    else
        jq -n --arg path "$path" --argjson rc "$rc" --rawfile err "$err" \
            '{kind:"Status", apiVersion:"v1", metadata:{}, status:"Failure", message:$err, code:$rc, requestPath:$path}' >"$dest"
    fi
    rm -f "$tmp" "$err"
    echo "$rc $path"
}

fetch /api
fetch /apis
fetch /version

for path in \
    /api/v1/namespaces \
    /api/v1/nodes \
    /api/v1/pods \
    /api/v1/services \
    /apis/discovery.k8s.io/v1/endpointslices \
    /apis/apps/v1/deployments \
    /apis/apps/v1/daemonsets \
    /apis/apps/v1/statefulsets \
    /apis/networking.k8s.io/v1/ingresses; do
    fetch "${path}?limit=500"
done

for ns in "${CONFIGMAP_NS[@]}"; do
    fetch "/api/v1/namespaces/${ns}/configmaps?limit=500"
done

fetch "/api/v1/secrets?limit=500" \
    "application/json;as=PartialObjectMetadataList;g=meta.k8s.io;v=v1"

# Every CRD storage version. The list is whatever the cluster has installed.
while read -r group version plural; do
    [[ -n "$group" ]] || continue
    fetch "/apis/${group}/${version}/${plural}?limit=500"
done < <(kubectl --context "$KCTX" get crd -o json | jq -r '
    .items[]
    | .spec.group as $g
    | .spec.names.plural as $p
    | .spec.versions[]
    | select(.storage == true)
    | "\($g) \(.name) \($p)"')

# CRD definitions, plus the discovery document for every group version the apiserver serves.
fetch "/apis/apiextensions.k8s.io/v1/customresourcedefinitions?limit=500" "" customresourcedefinitions.json
fetch /api/v1
while read -r gv; do
    [[ -n "$gv" ]] || continue
    fetch "/apis/${gv}"
done < <(kubectl --context "$KCTX" get --raw /apis | jq -r '.groups[] | .versions[].groupVersion')

echo "wrote $(find "$OUT" -name '*.json' | wc -l | tr -d ' ') files in $OUT"
