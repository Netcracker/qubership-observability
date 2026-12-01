#!/usr/bin/env bash
# Delete only the fleet-manager cluster this lab created.
# Does not delete kind-registry, Docker, or any other cluster.
set -euo pipefail
LAB="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ENV_FILE="${LAB}/cluster-settings.sh"
# shellcheck disable=SC1090
source "$ENV_FILE"
KCTX="kind-${CLUSTER_NAME}"
if ! kubectl --context "${KCTX}" -n kube-system get configmap fleet-manager-lab >/dev/null 2>&1; then
    echo "Context ${KCTX} has no ConfigMap kube-system/fleet-manager-lab, which install-monitoring.sh writes." >&2
    echo "Not deleting kind cluster ${CLUSTER_NAME}: it may not be the one this lab set up." >&2
    exit 1
fi
kind delete cluster --name "${CLUSTER_NAME}"
echo "Deleted kind cluster ${CLUSTER_NAME}."
echo "Host storage ${STORAGE_ROOT} was kept. Remove it yourself if you want the bytes back."
echo "kind-registry was not touched."
