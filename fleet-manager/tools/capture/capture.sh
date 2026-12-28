#!/usr/bin/env bash
# Save redacted Kubernetes API responses without metadata.managedFields.
# Secrets use PartialObjectMetadata, with a job-name projection for VMAgent.
#
# Usage:
#   ./capture.sh <new-output-dir> [kubectl --as identity | --no-crd]
set -euo pipefail
umask 077
OUT="${1:?new output directory required}"
AS_USER="${2:-}"
KCTX="${KCTX:-kind-fleet-manager}"
REQUEST_TIMEOUT="${CAPTURE_REQUEST_TIMEOUT:-10}"
PROXY_TIMEOUT="${CAPTURE_PROXY_TIMEOUT:-4}"

fail() {
    printf '%s\n' "$*" >&2
    exit 1
}

decimal_seconds='^[0-9]+([.][0-9]+)?$'
if [[ ! "$REQUEST_TIMEOUT" =~ $decimal_seconds || -z "${REQUEST_TIMEOUT//[0.]/}" ||
    "$REQUEST_TIMEOUT" =~ ^0+[.]000 ]]; then
    fail "CAPTURE_REQUEST_TIMEOUT must be at least 0.001 seconds. Got '$REQUEST_TIMEOUT'."
fi
if [[ ! "$PROXY_TIMEOUT" =~ $decimal_seconds || -z "${PROXY_TIMEOUT//[0.]/}" ]]; then
    fail "CAPTURE_PROXY_TIMEOUT must be positive seconds. Got '$PROXY_TIMEOUT'."
fi

if command -v gtimeout >/dev/null; then
    TIMEOUT=gtimeout
elif command -v timeout >/dev/null; then
    TIMEOUT=timeout
else
    fail "Capture requires GNU timeout (gtimeout from coreutils on macOS)."
fi

mkdir -p -- "$(dirname -- "$OUT")"
mkdir -- "$OUT" || fail "Choose a new capture directory. Could not create '$OUT'."
work="$(mktemp -d)"
body="$work/body"
err="$work/error"
proxy_log="$work/proxy"
proxy_pid=""
cleanup() {
    if [[ -n "$proxy_pid" ]]; then
        kill -KILL "$proxy_pid" 2>/dev/null || true
        wait "$proxy_pid" 2>/dev/null || true
    fi
    rm -rf -- "$work"
}
trap cleanup EXIT
trap 'exit 129' HUP
trap 'exit 130' INT
trap 'exit 143' TERM

admin_kubectl=(kubectl --context "$KCTX")
read_kubectl=("${admin_kubectl[@]}")
if [[ -n "$AS_USER" && "$AS_USER" != --no-crd ]]; then
    read_kubectl+=(--as="$AS_USER")
fi

kubectl_request() {
    "$TIMEOUT" --kill-after=1s "${REQUEST_TIMEOUT}s" "$@"
}

ensure_proxy() {
    [[ -z "$proxy_pid" ]] || return 0
    local port
    port="$(python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1",0)); print(s.getsockname()[1])')"
    proxy_url="http://127.0.0.1:$port"
    "${read_kubectl[@]}" proxy --port="$port" --address=127.0.0.1 --accept-hosts='^127\.0\.0\.1$' \
        >"$proxy_log" 2>&1 &
    proxy_pid=$!
    if ! python3 - "$REQUEST_TIMEOUT" "$PROXY_TIMEOUT" "$proxy_url/version" >/dev/null 2>&1 <<'PY'
import subprocess
import sys
import time

request_timeout, proxy_timeout = map(float, sys.argv[1:3])
url = sys.argv[3]
deadline = time.monotonic() + proxy_timeout
while True:
    remaining = deadline - time.monotonic()
    probe_ms = int(min(request_timeout, remaining) * 1000)
    if probe_ms < 1:
        sys.exit(1)
    # A curl timeout below one millisecond can disable its timer.
    max_time = f"{probe_ms // 1000}.{probe_ms % 1000:03d}"
    try:
        status = subprocess.call(
            ["curl", "-q", "--noproxy", "*", "--max-time", max_time, "-sf", "-o", "/dev/null", url],
            timeout=remaining,
        )
    except subprocess.TimeoutExpired:
        sys.exit(1)
    if status == 0:
        sys.exit(0 if time.monotonic() < deadline else 1)

    time.sleep(min(0.2, max(0, deadline - time.monotonic())))
PY
    then
        fail "kubectl proxy did not become ready within ${PROXY_TIMEOUT}s on context '$KCTX'."
    fi
}

save_object() {
    local path="$1" dest="$2"
    python3 "$(dirname -- "${BASH_SOURCE[0]}")/redact-recording.py" response --file "${dest##*/}" <"$body" >"$work/response" ||
        fail "GET '${path%%\?*}' did not return a JSON object or could not be redacted."
    mv -- "$work/response" "$dest"
}

request() {
    local path="$1"
    local accept="${2:-}"
    local expected="${3:-}"
    local resource="${path%%\?*}" rc
    response_code=""

    if [[ -z "$accept" && "$expected" != 404 ]]; then
        if kubectl_request "${read_kubectl[@]}" get --raw "$path" >"$body" 2>"$err"; then
            response_code=200
        else
            rc=$?
            # kubectl drops the response body on Forbidden. Read it through the proxy.
            if [[ "$expected" != 403 || "$rc" != 1 ]] || ! grep -Fq '(Forbidden)' "$err"; then
                fail "kubectl get --raw '$resource' failed (exit $rc, request timeout ${REQUEST_TIMEOUT}s)."
            fi
        fi
    fi

    if [[ -z "$response_code" ]]; then
        ensure_proxy
        local -a curl_request=(curl -q --noproxy '*' --max-time "$REQUEST_TIMEOUT" -sS)
        if [[ -n "$accept" ]]; then
            curl_request+=(-H "Accept: $accept")
        fi
        : >"$body"
        response_code="$("${curl_request[@]}" -o "$body" -w '%{http_code}' "$proxy_url$path" 2>/dev/null)" ||
            fail "Request '$resource' through kubectl proxy failed (curl exit $?, timeout ${REQUEST_TIMEOUT}s)."
    fi

    case "$response_code" in
    2??)
        [[ "$expected" != 404 ]] || fail "GET '$resource' returned HTTP $response_code. Expected HTTP 404."
        ;;
    *)
        [[ -n "$expected" && "$response_code" == "$expected" ]] || fail "GET '$resource' returned HTTP $response_code."
        ;;
    esac

}

finish_list() {
    local path="$1" accept="$2" token encoded seen_token
    local -a seen=("")
    : >"$work/pages"
    while :; do
        token="$(jq -ers 'if length == 1 and (.[0].items | type) == "array"
            then (.[0].metadata.continue // "") | if type == "string" then . else error("invalid continue token") end
            else error("expected one list object with an items array") end' "$body" 2>/dev/null)" ||
            fail "GET '$path' did not return a Kubernetes list page."
        cat "$body" >>"$work/pages"
        printf '\n' >>"$work/pages"
        [[ -n "$token" ]] || break
        for seen_token in "${seen[@]}"; do
            [[ "$seen_token" != "$token" ]] || fail "GET '$path' repeated its continuation token."
        done
        seen+=("$token")
        encoded="$(jq -nr --arg token "$token" '$token | @uri')"
        request "$path&continue=$encoded" "$accept"
    done
    if ((${#seen[@]} > 1)); then
        jq -es '.[0].metadata.resourceVersion as $version
            | if all(.[]; .metadata.resourceVersion == $version) then
                (map(.items) | add) as $items
                | .[0] | .items = $items | del(.metadata.continue, .metadata.remainingItemCount)
            else error("resourceVersion changed between pages") end' "$work/pages" >"$body" 2>/dev/null ||
            fail "Could not combine list pages for '$path'."
    fi
}

fetch() {
    local path="$1" accept="${2:-}" expected="${3:-}"
    local stem="${path%%\?*}"
    stem="${stem#/}"
    local dest="$OUT/${stem//\//__}.json"
    request "$path" "$accept" "$expected"
    case "$response_code" in
    404)
        printf '404 page not found\n' >"$work/response"
        mv -- "$work/response" "$dest"
        ;;
    2??)
        if [[ "$path" == *'?limit=500' ]]; then
            finish_list "$path" "$accept"
        fi
        save_object "$path" "$dest"
        ;;
    *)
        save_object "$path" "$dest"
        ;;
    esac
    printf '%s %s\n' "$response_code" "$path"
}

if [[ "$AS_USER" == --no-crd ]]; then
    fetch '/apis/operator.victoriametrics.com/v1beta1/vmagents?limit=500' "" 404
    fetch '/apis/logging.netcracker.com/v1/loggingservices?limit=500' "" 404
    printf 'wrote 2 files in %s\n' "$OUT"
    exit 0
fi

# The restricted identity in the T002 recording lacks access to these lists.
fetch_list() {
    local path="$1"
    local expected=""
    if [[ -n "$AS_USER" ]]; then
        case "$path" in
        /api/v1/pods | /apis/monitoring.coreos.com/*/servicemonitors | /apis/logging.netcracker.com/*/loggingservices)
            expected=403
            ;;
        esac
    fi
    fetch "$path?limit=500" "" "$expected"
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
    fetch_list "$path"
done

jq -r '.items[] | .metadata.name
    | if type == "string" and test("^[a-z0-9]([-a-z0-9]*[a-z0-9])?$") then .
        else error("invalid namespace name") end' "$OUT/api__v1__namespaces.json" >"$work/namespaces" ||
    fail "Could not enumerate namespaces on context '$KCTX'."
while read -r ns; do
    fetch "/api/v1/namespaces/${ns}/configmaps?limit=500"
done <"$work/namespaces"

fetch "/api/v1/secrets?limit=500" \
    "application/json;as=PartialObjectMetadataList;g=meta.k8s.io;v=v1"

# Read the complete list as admin. The restricted account can only list the allowed custom resources.
crd_path=/apis/apiextensions.k8s.io/v1/customresourcedefinitions
crd_status=0
# A detached credential plugin can hold stderr open after kubectl times out.
kubectl_request "${admin_kubectl[@]}" get --raw "$crd_path" >"$body" 2>"$err" || crd_status=$?
if ((crd_status != 0)); then
    fail "Could not enumerate CRDs on context '$KCTX' (kubectl exit $crd_status, request timeout ${REQUEST_TIMEOUT}s)."
fi
jq -rs 'if length == 1 and (.[0] | type == "object" and (.items | type == "array"))
        then .[0] else error("Expected one JSON object with an items array.") end
    | .items[]
    | .spec.group as $g
    | .spec.names.plural as $p
    | .spec.versions[]
    | select(.storage == true)
    | "\($g) \(.name) \($p)"' "$body" >"$work/crds" || fail "Could not parse the CRD list on context '$KCTX'."
save_object "$crd_path" "$OUT/customresourcedefinitions.json"
printf '200 %s\n' "$crd_path"
while read -r group version plural; do
    fetch_list "/apis/${group}/${version}/${plural}"
done <"$work/crds"

# Use only VMAgents visible to the capture identity. Never persist the raw Secret body.
if [[ -z "$AS_USER" && -f "$OUT/apis__operator.victoriametrics.com__v1beta1__vmagents.json" ]]; then
    jq -r '.items[] | [.metadata.namespace, .metadata.name] | @tsv' \
        "$OUT/apis__operator.victoriametrics.com__v1beta1__vmagents.json" >"$work/vmagents"
    while IFS=$'\t' read -r ns name; do
        sanitizer="$(dirname -- "${BASH_SOURCE[0]}")/sanitize-vmagent.py"
        secret="$(python3 "$sanitizer" --secret-name "$name")"
        if ! kubectl_request "${read_kubectl[@]}" get --raw "/api/v1/namespaces/$ns/secrets/$secret" 2>/dev/null |
            python3 "$sanitizer" >"$work/projected"; then
            fail "Could not capture VMAgent job names from '$ns/$secret'."
        fi
        jq --arg ns "$ns" --arg name "$secret" --rawfile config "$work/projected" '
            if any(.items[]; .metadata.namespace == $ns and .metadata.name == $name) then
                .items |= map(if .metadata.namespace == $ns and .metadata.name == $name
                    then .kind = "Secret" | .apiVersion = "v1" | .data = {"vmagent.yaml.gz": $config}
                    else . end)
            else error("VMAgent Secret missing from the metadata list")
            end' "$OUT/api__v1__secrets.json" >"$work/response"
        mv -- "$work/response" "$OUT/api__v1__secrets.json"
    done <"$work/vmagents"
fi

# Discovery document for every group version the API server serves.
fetch /api/v1
jq -r '.groups[].versions[].groupVersion
    | if type == "string" and length > 0 then . else error("invalid groupVersion") end' \
    "$OUT/apis.json" >"$work/groups" ||
    fail "Could not enumerate API group versions from /apis on context '$KCTX'."
while read -r gv; do
    fetch "/apis/${gv}"
done <"$work/groups"

echo "wrote $(find "$OUT" -name '*.json' | wc -l | tr -d ' ') files in $OUT"
