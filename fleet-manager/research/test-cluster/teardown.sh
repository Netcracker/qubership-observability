#!/usr/bin/env bash
# Delete only the fleet-manager cluster this lab created.
# Does not delete kind-registry, Docker, or any other cluster.
set -euo pipefail
LAB="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ENV_FILE="${LAB}/fleet-manager.env"
# shellcheck disable=SC1090
source "$ENV_FILE"
kind delete cluster --name "${CLUSTER_NAME}"
echo "Deleted kind cluster ${CLUSTER_NAME}."
echo "Host storage ${STORAGE_ROOT} was kept. Remove it yourself if you want the bytes back."
echo "kind-registry was not touched."
