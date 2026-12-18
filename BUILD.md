# Build provider-aap on Linux

This guide takes you from a fresh Linux machine to a provider package in your own
registry. To install and use the provider, see [README.md](README.md).

## What gets built

One file, `_output/provider-aap-<version>-<arch>.xpkg`. It is a Crossplane package that
holds both the provider program and its resource definitions (CRDs). Crossplane installs
it from a container registry.

## Build with GitHub Actions instead

GitHub can do steps 1 to 4 for you. Set it up once: in the repository, open
**Settings > Secrets and variables > Actions** and add two repository secrets.

| Secret | Value |
| --- | --- |
| `DOCKERHUB_USERNAME` | Your Docker Hub user name |
| `DOCKERHUB_TOKEN` | A Docker Hub access token with Read & Write permission |

To publish:

1. Open **Actions > provider > Run workflow**.
2. Enter the tag, for example `v0.3.0`, and start it.
3. When it finishes, install the provider with that tag (step 5).

It runs the tests, builds for amd64 and arm64, and pushes
`<dockerhub-user>/provider-aap-native:<tag>`. It refuses a tag that already exists,
because clusters do not pull the same tag twice. Pushes to `main` and pull requests are
tested and built, but never published.

## 1. Install the tools

| Tool | Needed for | Check |
| --- | --- | --- |
| Git | Getting the source | `git --version` |
| Docker Engine with the Buildx plugin | Compiling and building the image | `docker buildx version` |
| Crossplane CLI 2.3 or later | Building and pushing the package | `crossplane version --client` |
| `kubectl` | Installing the provider | `kubectl version --client` |

Go is not needed for a normal build, because the program is compiled inside Docker.

Install Docker from the [official instructions](https://docs.docker.com/engine/install/)
for your distribution; they include Buildx. To run Docker without `sudo`, add yourself to
the `docker` group, then log out and in again. Members of that group have root-level
access to the machine.

```bash
sudo usermod -aG docker "$USER"
```

Install the Crossplane CLI:

```bash
ARCH=amd64      # use arm64 on an ARM machine
curl -fsSLo crossplane "https://cli.crossplane.io/stable/current/bin/linux_${ARCH}/crossplane"
sudo install -m 0755 crossplane /usr/local/bin/crossplane && rm crossplane
crossplane version --client
```

The machine needs internet access to Docker Hub, `gcr.io` and `proxy.golang.org`.

## 2. Get the source

```bash
git clone https://github.com/satishnaga1/AAP2.7-provider.git
cd AAP2.7-provider
```

## 3. Build

```bash
scripts/build.sh v0.3.0
```

The last line should be `Built _output/provider-aap-v0.3.0-amd64.xpkg`. The first build
takes longer because it downloads the Go image and libraries.

The second argument is the CPU type of your **cluster nodes**, not of the build machine:

```bash
kubectl get nodes -L kubernetes.io/arch    # shows amd64 or arm64
scripts/build.sh v0.3.0 arm64              # only for ARM nodes
```

Use a new version for every build. Clusters do not pull a version again once they have it.

## 4. Push to a registry

Use an access token as the password, not your account password.

```bash
docker login -u <dockerhub-user>
crossplane xpkg push -f _output/provider-aap-v0.3.0-amd64.xpkg \
  docker.io/<dockerhub-user>/provider-aap-native:v0.3.0
```

Push the `.xpkg` with `crossplane xpkg push`. An image pushed with `docker push` has no
package metadata, and Crossplane cannot install it.

To support amd64 and arm64 nodes with one tag, build both and push them together:

```bash
scripts/build.sh v0.3.0 amd64
scripts/build.sh v0.3.0 arm64
crossplane xpkg push \
  -f _output/provider-aap-v0.3.0-amd64.xpkg,_output/provider-aap-v0.3.0-arm64.xpkg \
  docker.io/<dockerhub-user>/provider-aap-native:v0.3.0
```

## 5. Install or upgrade

The cluster needs Crossplane v2. Save this as `provider.yaml`. To upgrade later, change the
version and apply it again.

```yaml
apiVersion: pkg.crossplane.io/v1
kind: Provider
metadata:
  name: provider-aap-native
spec:
  package: docker.io/<dockerhub-user>/provider-aap-native:v0.3.0
```

```bash
kubectl apply -f provider.yaml
kubectl wait provider.pkg.crossplane.io/provider-aap-native --for=condition=Healthy --timeout=3m
```

Next, connect it to AAP and launch a job: [README.md](README.md), steps 3 and 4.

## Change the code

This needs the Go version named in `go.mod`, or a later one.

```bash
go test ./...
go vet ./...
```

After changing anything in `apis/` or `hack/gen`, regenerate the code and CRDs:

```bash
go generate ./...
```

| Path | Contents |
| --- | --- |
| `apis/v1alpha1/` | The resource types |
| `internal/aap/` | AAP REST client |
| `internal/controller/` | `kinds.go` maps each kind to the AAP API; `object.go` manages objects, `nodes.go` workflow steps and `run.go` launches |
| `hack/gen/` | Generates the repetitive part of every kind |
| `cmd/provider/` | Program entry point |
| `package/` | Crossplane package metadata and generated CRDs |
| `scripts/` | Build, deploy and credentials scripts |
| `test/` | Mock AAP and end-to-end tests |

## Troubleshooting

| Message | Fix |
| --- | --- |
| `permission denied` on `/var/run/docker.sock` | Add yourself to the `docker` group (step 1), or run the build with `sudo`. |
| `unknown flag: --provenance` | Install the Docker Buildx plugin (`docker-buildx-plugin`). |
| `crossplane CLI not found` | Install the CLI, or set `CROSSPLANE_CLI=/path/to/crossplane`. |
| `exec format error`, in the provider pod | The package is for the wrong CPU type. Build for the type your nodes use (step 3). |
| `UNAUTHORIZED` when pushing | Run `docker login` again with a token that has write permission. |
| `INSTALLED=False` in the cluster | Run `kubectl describe provider.pkg.crossplane.io provider-aap-native`. For a private repository, set `packagePullSecrets`. |
