#!/usr/bin/env bash
# End-to-end test of the managed objects against the mock AAP. Uses the current
# KUBECONFIG, which must point at a throwaway cluster with the provider and
# test/mockaap deployed.
set -uo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."
G=native.aap.m.crossplane.io
fail=0
check() { # description, expected, actual
  if [ "$2" = "$3" ]; then echo "PASS $1"; else echo "FAIL $1: want '$2' got '$3'"; fail=1; fi
}
mock() { kubectl logs deploy/mock-aap | grep -c "$1" || true; }
OBJECTS="projects.$G,inventories.$G,hosts.$G,groups.$G,jobtemplates.$G,workflowjobtemplates.$G,schedules.$G"

kubectl apply -f examples/full/objects.yaml >/dev/null
kubectl wait "$OBJECTS" --all --for=condition=Ready --timeout=150s >/dev/null
check "all objects of the example are Ready" 0 "$(kubectl get "$OBJECTS" --no-headers | grep -vc ' True *True ')"
check "each object was created once" 7 "$(mock 'CREATE [a-z_]*/[0-9]* crossplane-demo\|CREATE hosts/\|CREATE groups/')"
check "workflow steps were created" 3 "$(mock 'CREATE workflow_job_template_nodes/')"
check "workflow steps were linked" 2 "$(mock '[^N]LINK workflow_job_template_nodes/')"

kubectl apply -f examples/full/run.yaml >/dev/null
kubectl wait "workflowrun.$G/demo" --for=condition=Ready --timeout=90s >/dev/null
check "workflow runs successfully" successful "$(kubectl get "workflowrun.$G" demo -o 'jsonpath={.status.atProvider.status}')"

kubectl create secret generic demo-ssh --from-literal=ssh_key_data=not-a-real-key >/dev/null
kubectl apply -f examples/credential.yaml >/dev/null
kubectl wait "credential.$G/demo-ssh" --for=condition=Ready --timeout=60s >/dev/null
check "credential is Ready" True "$(kubectl get "credential.$G" demo-ssh -o 'jsonpath={.status.conditions[?(@.type=="Ready")].status}')"
check "secret input is not in the resource" 0 "$(kubectl get "credential.$G" demo-ssh -o yaml | grep -c not-a-real-key)"

kubectl apply -f - >/dev/null <<EOF
apiVersion: $G/v1alpha1
kind: Organization
metadata: {name: team-a, namespace: default}
spec:
  providerConfigRef: {kind: ClusterProviderConfig, name: default}
  forProvider: {name: Team A, description: one}
EOF
kubectl wait "organization.$G/team-a" --for=condition=Ready --timeout=60s >/dev/null
before=$(mock 'PATCH organizations/')
kubectl patch "organization.$G" team-a --type=merge -p '{"spec":{"forProvider":{"description":"two"}}}' >/dev/null
for _ in $(seq 60); do [ "$(mock 'PATCH organizations/')" != "$before" ] && break; sleep 1; done
check "an edit is sent to AAP" 1 "$(( $(mock 'PATCH organizations/') - before ))"

# By this time every object was reconciled several times.
check "objects do not flap" 0 "$(mock 'PATCH \(projects\|inventories\|hosts\|groups\|job_templates\|workflow_\|schedules\)')"

created=$(mock 'CREATE ')
kubectl delete "workflowrun.$G,organizations.$G,credentials.$G,$OBJECTS" --all --timeout=120s >/dev/null
check "everything that was created is deleted" "$created" "$(( $(mock 'DELETE ') + 3 ))"   # The 3 steps go with the workflow.
exit $fail
