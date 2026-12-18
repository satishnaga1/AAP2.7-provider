#!/usr/bin/env bash
# Create or replace the AAP credentials Secret. Prompts for the token, so it is
# not shown, saved in shell history or written to disk.
# Usage: scripts/create-credentials.sh <gateway-url> [--insecure]
# --insecure turns off certificate checks. Use it only in a lab.
set -euo pipefail
HOST="${1:?usage: $0 <gateway-url> [--insecure]}"
INSECURE=false
[ "${2:-}" = "--insecure" ] && INSECURE=true
read -rsp 'AAP token: ' TOKEN; echo
[[ "$TOKEN" =~ ^[A-Za-z0-9._~+/=-]+$ ]] || { echo "token is empty or has unexpected characters" >&2; exit 1; }
echo "kubectl context: $(kubectl config current-context)"
kubectl delete secret aap-native-credentials -n crossplane-system --ignore-not-found ${DRY_RUN:+--dry-run=server}
kubectl create ${DRY_RUN:+--dry-run=server} -f - <<YAML
apiVersion: v1
kind: Secret
metadata:
  name: aap-native-credentials
  namespace: crossplane-system
stringData:
  credentials: '{"host":"${HOST}","token":"${TOKEN}","insecure_skip_verify":${INSECURE}}'
YAML
