# provider-aap

A Crossplane v2 provider that launches Ansible Automation Platform (AAP) 2.7 job
templates and reports the result. It calls the AAP REST API through the platform
gateway and does not use Terraform.

| Kind | Scope | Purpose |
| --- | --- | --- |
| `JobRun` | Namespaced | Launches a job template. Ready when the job succeeds. |
| `ClusterProviderConfig` | Cluster | AAP connection usable from every namespace. |
| `ProviderConfig` | Namespaced | AAP connection for one namespace; its Secret must be there too. |

The API group is `native.aap.m.crossplane.io/v1alpha1`. Job templates must already exist in AAP.

## How it works

```text
kubectl apply JobRun  ->  Crossplane + provider-aap  ->  AAP 2.7 gateway  ->  job runs
kubectl get jobruns   <-  job ID and status          <-  AAP REST API     <-  result
```

You describe a job launch as a Kubernetes resource. The provider launches the job
template once, follows the job, and copies its result into the resource's status:

```text
NAME         READY   SYNCED   JOB   STATUS       AGE
template-8   True    True     6     successful   14s
```

Tested with Crossplane 2.4.1 on Kubernetes 1.34 and one AAP 2.7 server. This is a young
project with an alpha API, so try it in a lab before relying on it.

To get started: build the package (step 1), deploy it (step 2), connect it to AAP
(step 3), and launch a job (step 4).

## 1. Build the package

[BUILD.md](BUILD.md) has the full Linux guide. In short, with Docker and the Crossplane CLI:

```bash
scripts/build.sh v0.2.0        # writes _output/provider-aap-v0.2.0-amd64.xpkg
```

## 2. Deploy

**Local kind cluster.** This also installs Crossplane if it is missing:

```bash
scripts/deploy-kind.sh <kind-cluster-name> v0.2.0
```

**Any other cluster.** Push to a registry the cluster can reach, then install:

```bash
crossplane xpkg push -f _output/provider-aap-v0.2.0-amd64.xpkg <registry>/provider-aap-native:v0.2.0
```

```yaml
apiVersion: pkg.crossplane.io/v1
kind: Provider
metadata:
  name: provider-aap-native
spec:
  package: <registry>/provider-aap-native:v0.2.0
```

### Upgrading from v0.1.0

v0.1.0 used the API group `aap.m.crossplane.io`, which other AAP providers also use.
From v0.2.0 the group is `native.aap.m.crossplane.io`, the `Provider` is named
`provider-aap-native`, and the Secret is named `aap-native-credentials`. Install it as a
new provider, then recreate the Secret, the provider config and any JobRuns you need.
A recreated JobRun launches its job again.

## 3. Connect to AAP 2.7

AAP 2.7 removed basic authentication and direct access to the controller. Use the
platform gateway URL and an OAuth2 token created in the gateway, with write scope,
for a user who may execute the job template.

```bash
scripts/create-credentials.sh https://aap.example.com
kubectl apply -f examples/providerconfig.yaml
```

`host` is the gateway root, without `/api/controller`. It must be reachable from
inside the cluster. For a private CA, add `"ca_bundle"` with the PEM text. In a lab
only, `"insecure_skip_verify": true` turns off certificate checks.

## 4. Launch a job template

Set the template ID in `examples/jobrun.yaml`, then:

```bash
kubectl apply -f examples/jobrun.yaml
kubectl get jobruns -w
kubectl describe jobrun hello-world
```

## Behaviour

- **One launch per `triggers` value.** Change `triggers` to launch again. Other edits
  do nothing until `triggers` changes.
- **A failed job is not retried.** The JobRun stays not Ready.
- **Overrides need "Prompt on launch".** If the template would ignore `limit`,
  `jobType`, `extraVars` or another override, the provider refuses to launch.
- **Deleting a JobRun leaves the job running**, unless `cancelOnDelete: true`.
- **An unclear launch is never repeated.** If AAP's reply is lost, the JobRun stops and
  its `Synced` message says how to adopt the job or launch again. If the provider stops
  in the middle of a launch, Crossplane reports `cannot determine creation result`:
  check AAP, then remove the `crossplane.io/external-create-pending` annotation. If a
  job did start, first set `crossplane.io/external-name` to its ID.
- **Do not put secrets in `extraVars`.** They are stored in plain text in the resource.

## Develop and test

```bash
go test ./...
# After changing apis/:
go run sigs.k8s.io/controller-tools/cmd/controller-gen@v0.23.0 object crd \
  paths=./apis/v1alpha1 output:crd:dir=package/crds
```

`test/e2e.sh` runs against `test/mockaap`, a small imitation of the AAP API. Use a
throwaway cluster: the test deletes every JobRun in the `default` namespace.

```bash
kind create cluster --name aap-test
docker build --provenance=false --build-arg CMD=./test/mockaap -t mock-aap:test .
kind load docker-image mock-aap:test --name aap-test
scripts/deploy-kind.sh aap-test v0.2.0
kubectl apply -f test/mockaap/deploy.yaml -f examples/providerconfig.yaml
kubectl rollout status deploy/mock-aap && test/e2e.sh
```
