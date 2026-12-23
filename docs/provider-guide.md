# Build and upgrade a native provider

This guide is for a **native** provider, where you design the API and write the reconcile logic.
To wrap a Terraform provider, read the [upjet guide](upjet-provider.md). To learn by building
one, follow the [tutorial](tutorial.md).

```mermaid
flowchart TD
    R["Managed resource<br/>changes"] --> W["wiring.go<br/>reconciler"]
    W --> C["connector.go<br/>reads ProviderConfig<br/>and credentials"]
    C --> P["client.go<br/>NewClient"]
    P --> E["external.go<br/>Observe, Create,<br/>Update, Delete"]
    E --> X["Your API"]
    classDef yours fill:#d1f0d9,stroke:#1a7f37,color:#0b3d1a
    class P,E yours
```

You write the green files. The generator owns the others.

## 1. Scaffold

```bash
xp-provider-gen init --domain=example.com --repo=github.com/you/provider-acme
xp-provider-gen create api --group=compute --version=v1alpha1 --kind=Instance
```

`--domain` and `--repo` are required. `init` creates the project, adds the `crossplane/build` submodule, generates code, runs
`make reviewable`, and commits. `create api` adds a kind. Both leave a clean working tree.

### Commits while you scaffold

```mermaid
flowchart LR
    A["init<br/>Initial commit"] --> B["create api<br/>amends it"]
    B --> C["Your first<br/>commit"] --> D["create api<br/>adds a commit"]
```

- Make your own first commit before you push. Otherwise the next `create api` amends a commit
  that you already pushed.
- `create api` stages the whole working tree. Commit or stash unrelated edits first.
- Commits use your git identity. `init --git-name` and `--git-email` replace it for the commit
  that `init` makes. With no identity at all, the author is
  `xp-provider-gen <xp-provider-gen@example.com>`. Neither command writes to `.git/config`.

### The Go toolchain

`hack/xp-provider-gen.mk` sets `GOTOOLCHAIN` so that `make` uses the Go release this generator
was tested with. A newer Go on your machine would break the pinned golangci-lint with
`could not import`. A `GOTOOLCHAIN` that is already in your environment wins over this setting.

- **Offline.** Install the Go release that the fragment names, put it first on your `PATH`, and
  run `export GOTOOLCHAIN=local` before `make`.
- **In CI.** `actions/setup-go` exports `GOTOOLCHAIN=local`. Set `go-version-file: go.mod` so
  that the installed Go matches.

## 2. Write your code

| To do this | Edit |
|---|---|
| Observe, create, update, and delete | `internal/controller/<kind>/external.go` |
| Test that logic | `internal/controller/<kind>/external_test.go` |
| Add spec or status fields to a kind | `apis/<group>/<version>/<kind>_types.go` |
| Build the API client from credentials | `internal/provider/client.go` |
| Add flags or change controller options | `internal/provider/options.go` |
| Add settings to the ProviderConfig | `apis/v1alpha1/types.go` |
| Name the package's maintainer | `package/crossplane.yaml` |

Run `make generate` after you change a `types.go` file.

### The external client

By the time a method in `external.go` runs, the connector has read the credentials and built
your client:

```go
func (e *External) Observe(ctx context.Context, mg resource.Managed) (managed.ExternalObservation, error) {
	cr, ok := mg.(*v1alpha1.Instance)
	if !ok {
		return managed.ExternalObservation{}, errors.New(errNotInstance)
	}

	got, err := e.client.GetInstance(ctx, meta.GetExternalName(cr))
	if acme.IsNotFound(err) {
		return managed.ExternalObservation{ResourceExists: false}, nil
	}
	if err != nil {
		return managed.ExternalObservation{}, err
	}

	cr.Status.SetConditions(xpv2.Available())
	return managed.ExternalObservation{
		ResourceExists:   true,
		ResourceUpToDate: got.Size == cr.Spec.ForProvider.Size,
	}, nil
}
```

`GetInstance` and `acme.IsNotFound` stand for your own API client. What `Observe` returns
decides the next call:

```mermaid
flowchart TD
    O["Observe"] --> D{"Resource is<br/>being deleted?"}
    D -->|Yes| Y{"ResourceExists?"}
    Y -->|Yes| X["Delete"]
    Y -->|No| F["Remove the finalizer"]
    D -->|No| E{"ResourceExists?"}
    E -->|No| C["Create"]
    E -->|Yes| U{"ResourceUpToDate?"}
    U -->|No| P["Update"]
    U -->|Yes| W["Wait for the<br/>next poll"]
```

### The API client

`NewClient` turns a ProviderConfig into the client that `external.go` uses:

```go
func NewClient(_ context.Context, cfg ClientConfig) (*Client, error) {
	var creds struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(cfg.Credentials, &creds); err != nil {
		return nil, errors.Wrap(err, "cannot parse credentials")
	}
	return &Client{http: newAuthedClient(creds.Token), base: cfg.Spec.Endpoint}, nil
}
```

### Adding settings to the ProviderConfig

The example above reads `cfg.Spec.Endpoint`. To make it exist, add the field in
`apis/v1alpha1/types.go` and run `make generate`:

```go
type ProviderConfigSpec struct {
	Credentials ProviderCredentials `json:"credentials"`

	// Endpoint is the API base URL.
	// +optional
	Endpoint string `json:"endpoint,omitempty"`
}
```

### Where credentials come from

The credentials source is `Secret`, `None`, or `InjectedIdentity`. A `secretRef` names a Secret
in the ProviderConfig's own namespace, so one tenant's config cannot read another tenant's
Secret.

For workload identity, use `None`. `cfg.Credentials` is then empty, and you build the client
from the pod's identity. `cfg.Kube` is a cluster client for any other lookup.

### CLI flags

`options.go` and `client.go` are in one package, so `NewClient` can read a flag directly:

```go
var region = new(string)

func Flags(app *kingpin.Application) {
	region = app.Flag("region", "Target region.").Envar("REGION").Default("us-east-1").String()
}
```

`Configure` runs after the flags are parsed. An error from it stops startup.

### Per-kind reconciler options

`ReconcilerOptions` in `external.go` sets options for one kind:

```go
func ReconcilerOptions(mgr ctrl.Manager, _ controller.Options) ([]managed.ReconcilerOption, error) {
	return []managed.ReconcilerOption{
		managed.WithInitializers(managed.NewNameAsExternalName(mgr.GetClient())),
	}, nil
}
```

### Memory on large clusters

- **Secrets.** By default, the first Secret that the provider reads makes it cache every Secret in
  the cluster. With `--no-enable-secret-cache`, or `ENABLE_SECRET_CACHE=false`, it reads each
  Secret from the API server instead. That uses less memory and makes more API calls.
- **CRDs.** The provider watches CRDs to start each controller when its CRD is ready. It drops
  their schemas before it caches them.
- **CRD events.** To ignore CRDs from other API groups, set
  `o.Groups = []string{"compute.example.com"}` in `Configure`. List every group that you serve.
  The controller for a missing group never starts, and nothing reports an error.

## 3. Names you must not rename

Generated code calls these six names. You can change anything else in their files.

| Name | File |
|---|---|
| `Client`, `NewClient` | `internal/provider/client.go` |
| `Flags`, `Configure` | `internal/provider/options.go` |
| `NewExternal`, `ReconcilerOptions` | `internal/controller/<kind>/external.go` |

## 4. Testing your provider

`create api` seeds three tests for each kind. All three are yours to edit.

| Seeded file | What it checks |
|---|---|
| `internal/controller/<kind>/external_test.go` | What `Observe` reports for each state, and that `Create` and `Update` leave the resource up to date |
| `examples/<group>/<kind>.yaml` | [uptest](https://github.com/crossplane/uptest) creates the resource, waits for `Ready` and `Synced`, then deletes it |
| `test/behavior/<kind>-pause/` | [chainsaw](https://kyverno.github.io/chainsaw/) checks that `crossplane.io/paused` stops reconciliation |

The unit test matches the example logic in `external.go`, so change the two together.
`create-test` adds more chainsaw tests.

| Command | What it runs | Cluster |
|---|---|---|
| `make test` | Unit tests | None |
| `make test-integration` | Your controller from source | `<provider>-integration`, removed after the run |
| `make test-behavior` | The chainsaw tests | Your current `kubectl` context |
| `make e2e` | The built package, uptest, and chainsaw | `<provider>-e2e`, kept until `make e2e-clean` |
| `make dev` | Your controller from source, for you to try | `<provider>-dev`, kept until `make dev-clean` |

`make e2e` and `make dev` switch your current `kubectl` context.

## 5. Upgrading

Install the new generator, then run:

```bash
git status                 # must be clean
xp-provider-gen update
git diff                   # review
make reviewable
git add -A && git commit -m "chore: update provider core"
```

```mermaid
flowchart TD
    S["update"] --> C{"Clean tree, valid PROJECT,<br/>generator not older?"}
    C -->|No| R["Refuses and<br/>says why"]
    C -->|Yes| F["Rewrites generated files<br/>Removes retired ones"]
    F --> G["Bumps go.mod"]
    G --> V["Runs make generate<br/>and make reviewable"]
    V -->|Pass| D["Leaves the diff<br/>uncommitted"]
    V -->|Fail| E["Prints the commands<br/>that undo it"]
```

**Expect these in the diff:** files with the generated header, `go.mod` and `go.sum`,
`zz_generated.*`, CRDs, and `PROJECT`. A new release can also add a file that you did not have.
`update` does not
add a Go test that you lack, because a seeded test would not match your logic. It prints the name.

**Report a bug if you see these:** changes to `external.go`, `client.go`, `options.go`, a
`*_types.go` file, `AGENTS.md`, or your `Makefile`.

| Situation | What to do |
|---|---|
| You want a list of files, not counts | Run `update --verbose`. |
| `create api` refuses after you upgrade the generator | Run `update` first. |
| `update` says the generator is older | Install the newer one. To downgrade, set `version:` under `crossplane.go.kubebuilder.io` in `PROJECT` to the older version, and commit. |
| `update` prints a line about the `build` submodule | Run the commands it prints if you want that commit. `update` never moves the submodule. |
| Your `go` directive is higher than the generator's | Nothing. `update` keeps the higher one. |
| Your provider is from v0.4.2 or older, and you ran `init` without `--repo` | `PROJECT_REPO` in your `Makefile` names `github.com/crossplane-contrib`. Change it to your own repository before you run `make publish`. `update` does not need `--repo`. |
| `go.mod` moves to Go 1.27 | `make` downloads that Go for you. If your CI installs Go itself, raise the version there. |
| Generated files now name your authors and publishing goes to another registry | This happens once, on a provider from v0.4.2 or older. Your own files keep their copyright line. See [Publishing](#6-publishing). |
| A generated file lost its header | Delete it, commit, and run `update`, which creates it again. |

**Never paste the generated header into your own file**, not even in a comment. The header is
`// Code generated by xp-provider-gen. DO NOT EDIT.`. `update` finds
generated files by that line, so it would overwrite or delete yours.

## 6. Publishing

```bash
git checkout main          # with everything committed
make build.all
make publish
```

`make publish` pushes the package to `ghcr.io/<owner>/<provider>`. The package contains the controller
image, so nothing else is pushed. The owner comes from `PROJECT_REPO` in your `Makefile`. If the
repository moves to another account, change `PROJECT_REPO`, and the registry follows. Your Go module path can stay as it is.

- Log in first, with a token that can write packages: `docker login ghcr.io`.
- If the repository is not on GitHub, or to use another registry, set `XPKG_REG_ORGS` in your `Makefile`, above the `include`.
- To tag a published version with a channel, run `make promote CHANNEL=stable VERSION=<version>`.
- `make publish` pushes nothing from a branch other than `main`, `master`, or `release-*`. In a CI job
  without a branch checked out, set `BRANCH_NAME=main`.

New files name your provider's authors in the copyright line. To change it for code that
`make generate` writes, edit `hack/boilerplate.go.txt`, which is yours.

## Find out more

- `docs/ownership.md` in your provider lists every file and its owner.
- `AGENTS.md` in your provider is a short guide for people and coding agents. It is yours to edit.
- [Architecture](architecture.md) explains how the generator works.
