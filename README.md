# provider-aap

A Crossplane v2 provider for Ansible Automation Platform (AAP) 2.7. It manages AAP
objects such as projects and job templates, launches jobs and workflows, and reports the
results. It calls the AAP REST API through the platform gateway and does not use Terraform.

| Kind | What it does |
| --- | --- |
| `JobRun`, `WorkflowRun` | Launches a job or workflow template. Ready when it succeeds. |
| `JobTemplate`, `WorkflowJobTemplate` | Manages a template; for a workflow, also its steps. |
| `Project` | Manages a project. Ready when its sync succeeds. |
| `Inventory`, `InventorySource`, `Host`, `Group` | Manages inventories and their contents. |
| `Credential` | Manages a credential. Secret values come from a Kubernetes Secret. |
| `Organization`, `ExecutionEnvironment`, `Schedule` | Manages the AAP object of the same name. |
| `ClusterProviderConfig` | AAP connection usable from every namespace. |
| `ProviderConfig` | AAP connection for one namespace; its Secret must be there too. |

The API group is `native.aap.m.crossplane.io/v1alpha1`. Every kind is namespaced except
`ClusterProviderConfig`.

Not supported: users, teams and roles, surveys, notifications, approval steps, smart
inventories, Event-Driven Ansible and Automation Hub.

## How it works

```text
kubectl apply         ->  Crossplane + provider-aap  ->  AAP 2.7 gateway  ->  objects, jobs
kubectl get jobruns   <-  ID and status              <-  AAP REST API     <-  result
```

You describe what you want as Kubernetes resources. The provider makes AAP match, and
copies the result into each resource's status:

```text
NAME         READY   SYNCED   JOB   STATUS       AGE
template-8   True    True     6     successful   14s
```

This is a young project with an alpha API, so try it in a lab before relying on it.
Launching a job template was tested on a real AAP 2.7 server. Everything else has so far
been tested only against the mock AAP in this repository.

To get started: build the package (step 1), deploy it (step 2), connect it to AAP
(step 3), and launch a job (step 4).

## 1. Build the package

[BUILD.md](BUILD.md) has the full Linux guide. In short, with Docker and the Crossplane CLI:

```bash
scripts/build.sh v0.3.0        # writes _output/provider-aap-v0.3.0-amd64.xpkg
```

## 2. Deploy

**Local kind cluster.** This also installs Crossplane if it is missing:

```bash
scripts/deploy-kind.sh <kind-cluster-name> v0.3.0
```

**Any other cluster.** Push to a registry the cluster can reach, then install:

```bash
crossplane xpkg push -f _output/provider-aap-v0.3.0-amd64.xpkg <registry>/provider-aap-native:v0.3.0
```

```yaml
apiVersion: pkg.crossplane.io/v1
kind: Provider
metadata:
  name: provider-aap-native
spec:
  package: <registry>/provider-aap-native:v0.3.0
```

### Upgrading

**From v0.2.0:** change the version in the `Provider`. Existing JobRuns do not run again.

**From v0.1.0:** install it as a new provider. v0.1.0 used the API group
`aap.m.crossplane.io`, which other AAP providers also use. The group is now
`native.aap.m.crossplane.io`, the `Provider` is named `provider-aap-native`, and the Secret
is named `aap-native-credentials`. Recreate the Secret, the provider config and any JobRuns
you need. A recreated JobRun launches its job again.

## 3. Connect to AAP 2.7

AAP 2.7 removed basic authentication and direct access to the controller. Use the
platform gateway URL and an OAuth2 token created in the gateway, with write scope. The
token's user needs permission for whatever you manage or launch.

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

## 5. Manage AAP objects

`examples/full/objects.yaml` creates a project, inventory, host, group, job template,
workflow and a disabled schedule. `run.yaml` then launches the workflow. The cluster needs
nothing beyond step 3; AAP needs access to GitHub for the sample project.

```bash
kubectl apply -f examples/full/objects.yaml
kubectl get managed -n default                    # wait until all are READY
kubectl apply -f examples/full/run.yaml
kubectl get workflowruns -w
```

To remove it all again, **including the objects in AAP**:

```bash
kubectl delete -f examples/full/run.yaml -f examples/full/objects.yaml
```

## Behaviour of managed objects

- **Deleting a resource deletes the object in AAP.** For an `Organization` or `Inventory`
  that includes its contents. To keep the object, set this before you delete the resource:
  `spec.managementPolicies: ["Observe", "Create", "Update", "LateInitialize"]`.
- **Objects refer to each other by their name in AAP**, for example `project: my-project`.
  A resource waits until the objects it names exist.
- **Changes made in AAP are undone** for every field you set, within about five minutes.
  Fields you leave out are not touched.
- **Lists are complete.** `hosts`, `children`, `credentials` and workflow `nodes` remove
  what is not listed, including workflow steps added in the AAP web interface. Leave the
  field out to manage the list in AAP.
- **Existing objects are not taken over.** If the name is already in use, the resource
  reports an error. To manage the existing object, add the annotation
  `crossplane.io/external-name: "<AAP ID>"`. From then on the rules above apply to it.
- **Credentials:** a changed Secret is sent to AAP within about five minutes.

## Behaviour of runs

- **One launch per `triggers` value.** Change `triggers` to launch again. Other edits
  do nothing until `triggers` changes.
- **A failed job is not retried.** The resource stays not Ready.
- **Overrides need "Prompt on launch".** If the template would ignore `limit`,
  `jobType`, `extraVars` or another override, the provider refuses to launch.
- **Deleting a run leaves the job running**, unless `cancelOnDelete: true`.
- **An unclear launch is never repeated.** If AAP's reply is lost, the resource stops and
  its `Synced` message says how to adopt the job or launch again. If the provider stops
  in the middle of a launch, Crossplane reports `cannot determine creation result`:
  check AAP, then remove the `crossplane.io/external-create-pending` annotation. If a
  job did start, first set `crossplane.io/external-name` to its ID, or to
  `workflow_jobs/<ID>` for a workflow.
- **Wait for a new workflow.** Launch a `WorkflowJobTemplate` only once it is Ready.
  Before that, its steps may be incomplete.

Do not put secrets in `extraVars`, `variables` or similar fields. They are stored in plain
text in the resource.

## Develop and test

See [BUILD.md](BUILD.md#change-the-code) for the code layout and unit tests.

The end-to-end tests run against `test/mockaap`, a small imitation of the AAP API. Use a
throwaway cluster: they delete resources of this provider in the `default` namespace.

```bash
kind create cluster --name aap-test
docker build --provenance=false --build-arg CMD=./test/mockaap -t mock-aap:test .
kind load docker-image mock-aap:test --name aap-test
scripts/build.sh v0.3.0 && scripts/deploy-kind.sh aap-test v0.3.0
kubectl apply -f test/mockaap/deploy.yaml -f examples/providerconfig.yaml
kubectl rollout status deploy/mock-aap && test/e2e.sh
kubectl rollout restart deploy/mock-aap && kubectl rollout status deploy/mock-aap && test/e2e-objects.sh
```
