#!/usr/bin/env bash
# End-to-end test against the mock AAP. Uses the current KUBECONFIG, which must
# point at a throwaway cluster with the provider and test/mockaap deployed.
set -uo pipefail
fail=0
check() { # description, expected, actual
  if [ "$2" = "$3" ]; then echo "PASS $1"; else echo "FAIL $1: want '$2' got '$3'"; fail=1; fi
}
launches() { kubectl logs deploy/mock-aap | grep -c "LAUNCHED job=.*template=$1 " || true; }
field() { kubectl get jobrun "$1" -o "jsonpath=$2"; }
jobrun() { # name, forProvider as JSON
  kubectl apply -f - >/dev/null <<EOF
apiVersion: native.aap.m.crossplane.io/v1alpha1
kind: JobRun
metadata: {name: $1, namespace: default}
spec:
  providerConfigRef: {kind: ClusterProviderConfig, name: default}
  forProvider: $2
EOF
}
wait_status() { kubectl wait jobrun/"$1" --for=jsonpath='{.status.atProvider.status}'="$2" --timeout=90s >/dev/null; }

jobrun ok '{"jobTemplateName":"hello-world","extraVars":{"environment":"dev"},"triggers":{"run":"1"}}'
jobrun failing '{"jobTemplateId":9}'
jobrun blocked '{"jobTemplateId":8,"limit":"web01"}'
jobrun lost '{"jobTemplateId":10}'
jobrun long '{"jobTemplateId":11,"cancelOnDelete":true}'

kubectl wait jobrun/ok --for=condition=Ready --timeout=90s >/dev/null
check "job succeeds and JobRun is Ready" "successful" "$(field ok '{.status.atProvider.status}')"
check "launched exactly once" 1 "$(launches 7)"
check "extra vars reach AAP" 1 "$(kubectl logs deploy/mock-aap | grep -c 'extra_vars:map\[environment:dev\]')"

kubectl patch jobrun ok --type=merge -p '{"spec":{"forProvider":{"triggers":{"run":"2"}}}}' >/dev/null
first=$(field ok '{.status.atProvider.id}')
for _ in $(seq 90); do [ "$(field ok '{.status.atProvider.id}')" != "$first" ] && break; sleep 1; done
kubectl wait jobrun/ok --for=condition=Ready --timeout=90s >/dev/null
check "changed trigger launches one more" 2 "$(launches 7)"

wait_status failing failed
check "failed job is not Ready" False "$(field failing '{.status.conditions[?(@.type=="Ready")].status}')"

kubectl wait jobrun/blocked --for=condition=Synced=False --timeout=60s >/dev/null
check "limit without prompt is refused" 0 "$(launches 8)"

kubectl wait jobrun/lost --for=condition=Synced=False --timeout=60s >/dev/null
kubectl annotate jobrun lost poke=1 >/dev/null
for _ in $(seq 60); do field lost '{.status.conditions[?(@.type=="Synced")].message}' | grep -q 'nothing more is launched' && break; sleep 1; done
check "lost reply does not launch twice" 1 "$(launches 10)"

wait_status long running
kubectl delete jobrun long --timeout=90s >/dev/null
check "cancelOnDelete cancels" 1 "$(kubectl logs deploy/mock-aap | grep -c CANCELED)"

kubectl rollout restart -n crossplane-system "$(kubectl get deploy -n crossplane-system -o name | grep provider-aap-native)" >/dev/null
kubectl rollout status -n crossplane-system "$(kubectl get deploy -n crossplane-system -o name | grep provider-aap-native)" --timeout=90s >/dev/null
kubectl annotate jobrun ok failing poke=1 >/dev/null
kubectl delete jobrun --all --timeout=90s >/dev/null
check "provider restart launches nothing" "2 1 1" "$(launches 7) $(launches 9) $(launches 10)"
check "no usages left behind" 0 "$(kubectl get providerconfigusages.native.aap.m.crossplane.io -A --no-headers 2>/dev/null | wc -l | tr -d ' ')"
if kubectl apply --dry-run=server -f - >/dev/null 2>&1 <<EOF
apiVersion: native.aap.m.crossplane.io/v1alpha1
kind: JobRun
metadata: {name: bad, namespace: default}
spec: {forProvider: {jobTemplateId: 1, jobTemplateName: x}}
EOF
then check "both id and name rejected" rejected accepted; else check "both id and name rejected" rejected rejected; fi
exit $fail
