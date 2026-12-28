# Native provider reference

This page describes the parts of a **native** provider that you edit. To learn by building one,
follow the [tutorial](tutorial.md) first. To wrap a Terraform provider, read the
[upjet guide](upjet-provider.md).

```mermaid
flowchart TD
    accDescr: When a managed resource changes, the reconciler in wiring.go runs. connector.go reads the ProviderConfig and credentials and calls NewClient in client.go. The result goes to external.go, where Observe, Create, Update, and Delete call your API. You own client.go and external.go.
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

`--domain` and `--repo` are required. `init` creates the project, adds the `crossplane/build`
submodule, generates code, runs `make reviewable`, and commits. `create api` adds a kind, whose name
must be [new in the provider](add-a-resource.md#limits). Both leave a clean working tree.

### Commits while you scaffold

```mermaid
flowchart TD
    accDescr: init makes the initial commit, and create api amends it. After your first own commit, create api adds a new commit.
    A["init<br/>makes the initial commit"] --> B["create api<br/>amends it"]
    B --> C["Your first commit"] --> D["create api<br/>adds a commit"]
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
    accDescr: Observe runs first. If the resource is being deleted, Delete runs while the external resource exists, and then the finalizer is removed. If it is not being deleted, Create runs when the resource does not exist, Update runs when it is not up to date, and otherwise the controller waits for the next poll.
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

[Connect credentials](connect-credentials.md) has a complete example. `cfg.Kube` is a cluster client
for any other lookup.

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

[Test your provider](testing-your-provider.md) lists the commands and the seeded tests.

## 5. Upgrading

[Upgrade to a new generator version](upgrading.md) has the steps and what to expect in the diff.

## 6. Publishing

[Publish the package](publishing.md) covers the build, the registry, and the install.

## Find out more

- `docs/ownership.md` in your provider lists every file and its owner.
- `AGENTS.md` in your provider is a short guide for people and coding agents. It is yours to edit.
- [Architecture](architecture.md) explains how the generator works.
