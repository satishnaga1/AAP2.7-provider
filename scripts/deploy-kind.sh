#!/usr/bin/env bash
# Install Crossplane (if missing) and this provider into a local kind cluster.
# Usage: scripts/deploy-kind.sh <kind-cluster> [version] [arch]
#
# It starts a local registry container (aap-registry, reachable only from this
# machine and the kind network) and pulls the image onto the cluster's nodes. Run
# scripts/build.sh first. Use a new version for every change: a version that is
# already installed is not pulled again.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."

CLUSTER="${1:?usage: $0 <kind-cluster> [version] [arch]}"
VERSION="${2:-v0.2.0}"
ARCH="${3:-amd64}"
CLI="${CROSSPLANE_CLI:-crossplane}"
CROSSPLANE_CHART="${CROSSPLANE_CHART:-2.4.1}"
PORT="${REGISTRY_PORT:-5001}"
REGISTRY=aap-registry.localhost:5000   # Crossplane uses plain HTTP for *.localhost.
XPKG="_output/provider-aap-${VERSION}-${ARCH}.xpkg"

[ -f "$XPKG" ] || { echo "$XPKG not found; run scripts/build.sh $VERSION $ARCH" >&2; exit 1; }

# Use a private kubeconfig so the current kubectl context does not matter.
mkdir -p _output
kind get kubeconfig --name "$CLUSTER" > _output/kubeconfig
export KUBECONFIG=_output/kubeconfig

if ! docker inspect aap-registry >/dev/null 2>&1; then
  docker run -d --restart=unless-stopped --name aap-registry --network kind \
    --network-alias aap-registry.localhost -p "127.0.0.1:${PORT}:5000" registry:2 >/dev/null
fi
docker start aap-registry >/dev/null

"$CLI" xpkg push -f "$XPKG" "localhost:${PORT}/provider-aap-native:${VERSION}"

# Nodes insist on HTTPS for this registry, so pull the image onto them here.
# MSYS_NO_PATHCONV stops Git Bash from rewriting arguments.
for node in $(kind get nodes --name "$CLUSTER"); do
  MSYS_NO_PATHCONV=1 docker exec "$node" ctr -n k8s.io images pull --plain-http \
    "$REGISTRY/provider-aap-native:${VERSION}" >/dev/null
done

if ! kubectl get crd providers.pkg.crossplane.io >/dev/null 2>&1; then
  # An isolated repo config avoids failures from stale repos on this machine.
  HELM_REPOSITORY_CONFIG=_output/helm-repositories.yaml helm upgrade --install crossplane crossplane --repo https://charts.crossplane.io/stable \
    --version "$CROSSPLANE_CHART" --namespace crossplane-system --create-namespace --wait --timeout 5m
fi

kubectl apply -f - <<EOF
apiVersion: pkg.crossplane.io/v1
kind: Provider
metadata:
  name: provider-aap-native
spec:
  package: ${REGISTRY}/provider-aap-native:${VERSION}
EOF
kubectl wait provider.pkg.crossplane.io/provider-aap-native --for=condition=Healthy --timeout=3m
kubectl get provider.pkg.crossplane.io provider-aap-native
