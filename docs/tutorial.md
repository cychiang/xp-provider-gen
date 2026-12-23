# Build a provider and run it locally

You will build **provider-local**, a small Crossplane provider, in about thirty minutes. It manages
`Bucket` resources and stores each one as a ConfigMap in your local cluster, so you need no cloud
account.

```mermaid
flowchart LR
    B["Bucket<br/>that you apply"] --> P["provider-local<br/>that you write"] --> C["ConfigMap<br/>in the cluster"]
```

You need these tools:

- Go, at the version in this repository's `go.mod` or newer
- Docker, [kind](https://kind.sigs.k8s.io/), and `kubectl`
- `xp-provider-gen` on your `PATH`, [installed](../README.md#install) or built with `make build`

## 1. Scaffold

```bash
mkdir provider-local && cd provider-local
xp-provider-gen init --domain=example.com --repo=github.com/example/provider-local
xp-provider-gen create api --group=storage --version=v1alpha1 --kind=Bucket
```

You now have a provider that builds, with one commit. You will edit five files:

| File | What you will do |
|---|---|
| `apis/storage/v1alpha1/bucket_types.go` | Define a Bucket |
| `apis/v1alpha1/types.go` | Add a `namespace` setting |
| `internal/provider/client.go` | Build the client |
| `internal/controller/bucket/external.go` | Write the logic |
| `internal/controller/bucket/external_test.go` | Test the logic |

## 2. Define your API

Replace the two TODO structs in `apis/storage/v1alpha1/bucket_types.go`:

```go
// BucketParameters are the configurable fields of a Bucket.
// +kubebuilder:object:generate=true
type BucketParameters struct {
	// Data is written verbatim to the bucket's backing ConfigMap.
	// +optional
	Data map[string]string `json:"data,omitempty"`
}

// BucketObservation are the observable fields of a Bucket.
// +kubebuilder:object:generate=true
type BucketObservation struct {
	// Keys is the number of keys currently in the backing ConfigMap.
	Keys int `json:"keys,omitempty"`
}
```

Generate the CRDs and deepcopy code:

```bash
make generate
```

## 3. Extend the ProviderConfig

Settings for the whole provider are in the ProviderConfig. Add `Namespace` to
`ProviderConfigSpec` in `apis/v1alpha1/types.go`:

```go
type ProviderConfigSpec struct {
	// Credentials required to authenticate to this provider.
	Credentials ProviderCredentials `json:"credentials"`

	// Namespace is where this provider writes the ConfigMaps that back
	// Buckets. Defaults to "default".
	// +optional
	Namespace string `json:"namespace,omitempty"`
}
```

Run `make generate` again. Your client can now read `cfg.Spec.Namespace`.

## 4. Build your client

Replace the code in `internal/provider/client.go`, below the license header. `cfg.Kube` is a client
for the cluster that the provider runs in:

```go
package provider

import (
	"context"

	"sigs.k8s.io/controller-runtime/pkg/client"
)

// Client is everything External needs to manage buckets: a cluster client
// and the namespace the backing ConfigMaps live in.
type Client struct {
	Kube      client.Client
	Namespace string
}

// NewClient builds the provider's client from the resolved ProviderConfig.
// It needs no credentials, because the cluster itself is the external system.
func NewClient(_ context.Context, cfg ClientConfig) (*Client, error) {
	ns := cfg.Spec.Namespace
	if ns == "" {
		ns = "default"
	}
	return &Client{Kube: cfg.Kube, Namespace: ns}, nil
}
```

Keep the names `Client` and `NewClient`, because generated code calls them. A real provider also
[parses its credentials](provider-guide.md#the-api-client) here.

## 5. Implement the external client

Replace the code in `internal/controller/bucket/external.go`, below the license header:

```go
package bucket

import (
	"context"
	"maps"

	corev1 "k8s.io/api/core/v1"
	kerrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"

	"github.com/crossplane/crossplane-runtime/v2/pkg/controller"
	"github.com/crossplane/crossplane-runtime/v2/pkg/errors"
	"github.com/crossplane/crossplane-runtime/v2/pkg/meta"
	"github.com/crossplane/crossplane-runtime/v2/pkg/reconciler/managed"
	"github.com/crossplane/crossplane-runtime/v2/pkg/resource"
	xpv2 "github.com/crossplane/crossplane/apis/v2/core/v2"
	ctrl "sigs.k8s.io/controller-runtime"

	"github.com/example/provider-local/apis/storage/v1alpha1"
	"github.com/example/provider-local/internal/provider"
)

const errNotBucket = "managed resource is not a Bucket custom resource"

// External implements the observe/create/update/delete logic for Bucket.
// Each Bucket is backed by a ConfigMap in the namespace the ProviderConfig
// names; the ConfigMap's name is the Bucket's external name.
type External struct {
	client *provider.Client
}

// NewExternal builds the Bucket external client. The connector calls it
// once the ProviderConfig has been resolved into a *provider.Client.
func NewExternal(c *provider.Client) *External {
	return &External{client: c}
}

// ReconcilerOptions returns extra reconciler options for Bucket. Return
// nil when you need none.
func ReconcilerOptions(_ ctrl.Manager, _ controller.Options) ([]managed.ReconcilerOption, error) {
	return nil, nil
}

func (e *External) configMap(cr *v1alpha1.Bucket) types.NamespacedName {
	return types.NamespacedName{Name: meta.GetExternalName(cr), Namespace: e.client.Namespace}
}

func (e *External) Observe(ctx context.Context, mg resource.Managed) (managed.ExternalObservation, error) {
	cr, ok := mg.(*v1alpha1.Bucket)
	if !ok {
		return managed.ExternalObservation{}, errors.New(errNotBucket)
	}
	if meta.GetExternalName(cr) == "" {
		return managed.ExternalObservation{ResourceExists: false}, nil
	}

	cm := &corev1.ConfigMap{}
	if err := e.client.Kube.Get(ctx, e.configMap(cr), cm); err != nil {
		if kerrors.IsNotFound(err) {
			return managed.ExternalObservation{ResourceExists: false}, nil
		}
		return managed.ExternalObservation{}, errors.Wrap(err, "cannot get ConfigMap")
	}

	cr.Status.AtProvider.Keys = len(cm.Data)
	cr.Status.SetConditions(xpv2.Available())
	return managed.ExternalObservation{
		ResourceExists:   true,
		ResourceUpToDate: maps.Equal(cm.Data, cr.Spec.ForProvider.Data),
	}, nil
}

func (e *External) Create(ctx context.Context, mg resource.Managed) (managed.ExternalCreation, error) {
	cr, ok := mg.(*v1alpha1.Bucket)
	if !ok {
		return managed.ExternalCreation{}, errors.New(errNotBucket)
	}
	cr.Status.SetConditions(xpv2.Creating())
	meta.SetExternalName(cr, cr.GetName())

	cm := &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{Name: cr.GetName(), Namespace: e.client.Namespace},
		Data:       cr.Spec.ForProvider.Data,
	}
	if err := e.client.Kube.Create(ctx, cm); err != nil {
		return managed.ExternalCreation{}, errors.Wrap(err, "cannot create ConfigMap")
	}
	return managed.ExternalCreation{}, nil
}

func (e *External) Update(ctx context.Context, mg resource.Managed) (managed.ExternalUpdate, error) {
	cr, ok := mg.(*v1alpha1.Bucket)
	if !ok {
		return managed.ExternalUpdate{}, errors.New(errNotBucket)
	}

	cm := &corev1.ConfigMap{}
	if err := e.client.Kube.Get(ctx, e.configMap(cr), cm); err != nil {
		return managed.ExternalUpdate{}, errors.Wrap(err, "cannot get ConfigMap")
	}
	cm.Data = cr.Spec.ForProvider.Data
	if err := e.client.Kube.Update(ctx, cm); err != nil {
		return managed.ExternalUpdate{}, errors.Wrap(err, "cannot update ConfigMap")
	}
	return managed.ExternalUpdate{}, nil
}

func (e *External) Delete(ctx context.Context, mg resource.Managed) (managed.ExternalDelete, error) {
	cr, ok := mg.(*v1alpha1.Bucket)
	if !ok {
		return managed.ExternalDelete{}, errors.New(errNotBucket)
	}
	cr.Status.SetConditions(xpv2.Deleting())

	cm := &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{Name: meta.GetExternalName(cr), Namespace: e.client.Namespace},
	}
	if err := e.client.Kube.Delete(ctx, cm); err != nil && !kerrors.IsNotFound(err) {
		return managed.ExternalDelete{}, errors.Wrap(err, "cannot delete ConfigMap")
	}
	return managed.ExternalDelete{}, nil
}

func (e *External) Disconnect(_ context.Context) error {
	return nil
}
```

`Observe` decides what happens. It says whether the ConfigMap exists and matches the spec. The
reconciler then calls `Create`, `Update`, or `Delete`. The
[provider guide](provider-guide.md#the-external-client) has a diagram.

## 6. Unit-test it

`create api` wrote a test for the example logic that you replaced. Replace the code in
`internal/controller/bucket/external_test.go` with a test for your logic. It uses a fake cluster:

```go
package bucket

import (
	"context"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	"github.com/crossplane/crossplane-runtime/v2/pkg/meta"

	"github.com/example/provider-local/apis/storage/v1alpha1"
	"github.com/example/provider-local/internal/provider"
)

func bucket(name string, data map[string]string) *v1alpha1.Bucket {
	b := &v1alpha1.Bucket{ObjectMeta: metav1.ObjectMeta{Name: name}}
	b.Spec.ForProvider.Data = data
	meta.SetExternalName(b, name)
	return b
}

func TestBucketLifecycle(t *testing.T) {
	ctx := context.Background()
	kube := fake.NewClientBuilder().Build()
	e := NewExternal(&provider.Client{Kube: kube, Namespace: "default"})
	b := bucket("demo", map[string]string{"owner": "team-a"})

	obs, err := e.Observe(ctx, b)
	if err != nil || obs.ResourceExists {
		t.Fatalf("Observe before create: exists=%v err=%v", obs.ResourceExists, err)
	}

	if _, err := e.Create(ctx, b); err != nil {
		t.Fatalf("Create: %v", err)
	}
	obs, err = e.Observe(ctx, b)
	if err != nil || !obs.ResourceExists || !obs.ResourceUpToDate {
		t.Fatalf("Observe after create: %+v err=%v", obs, err)
	}

	b.Spec.ForProvider.Data = map[string]string{"owner": "team-b"}
	obs, _ = e.Observe(ctx, b)
	if obs.ResourceUpToDate {
		t.Fatal("Observe after spec change: want ResourceUpToDate=false")
	}
	if _, err := e.Update(ctx, b); err != nil {
		t.Fatalf("Update: %v", err)
	}
	cm := &corev1.ConfigMap{}
	if err := kube.Get(ctx, e.configMap(b), cm); err != nil || cm.Data["owner"] != "team-b" {
		t.Fatalf("ConfigMap after update: %v err=%v", cm.Data, err)
	}

	if _, err := e.Delete(ctx, b); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	obs, _ = e.Observe(ctx, b)
	if obs.ResourceExists {
		t.Fatal("Observe after delete: want ResourceExists=false")
	}
}
```

Run the tests, then every check:

```bash
go test ./...
make reviewable
```

## 7. Run it on kind

This command creates a kind cluster, installs your CRDs, and runs the controller. It keeps running,
so use a terminal of its own:

```bash
make dev
```

Wait for a log line with `Starting workers` and `Bucket`. In a second terminal, replace
`examples/provider/config.yaml` with:

```yaml
apiVersion: example.com/v1alpha1
kind: ProviderConfig
metadata:
  name: example
  namespace: default
spec:
  credentials:
    source: None
  namespace: default
```

Replace `examples/storage/bucket.yaml` with:

```yaml
apiVersion: storage.example.com/v1alpha1
kind: Bucket
metadata:
  name: demo
  namespace: default
spec:
  forProvider:
    data:
      owner: team-a
      tier: standard
  providerConfigRef:
    name: example
    kind: ProviderConfig
```

Apply both files:

```bash
kubectl apply -f examples/provider/config.yaml
kubectl apply -f examples/storage/bucket.yaml
kubectl get bucket
```

```
NAME   READY   SYNCED   EXTERNAL-NAME   AGE
demo   True    True     demo            8s
```

The ConfigMap exists too:

```bash
kubectl get configmap demo -o jsonpath='{.data}'
```

```
{"owner":"team-a","tier":"standard"}
```

Change `owner: team-a` to `owner: team-b` in the Bucket file and apply it again. The ConfigMap
changes too. Then delete the Bucket, and the ConfigMap goes with it:

```bash
kubectl delete -f examples/storage/bucket.yaml
kubectl get configmap demo
# Error from server (NotFound): configmaps "demo" not found
```

Press Ctrl-C in the first terminal, then delete the cluster:

```bash
make dev-clean
```

## 8. Take an upgrade

When a new `xp-provider-gen` is released, one command updates the generated files. It needs a clean
tree, so commit your work first:

```bash
git add -A && git commit -m "feat: implement Bucket"
xp-provider-gen update
git diff              # tool-owned files + dependency bumps only
make reviewable
git add -A && git commit -m "chore: update provider core"
```

With the same generator that you started with, `git diff` is empty and there is nothing to commit.
After a new release, it shows the changed files. [Upgrading](provider-guide.md#5-upgrading) says
what to expect.

## Where to go next

- Run `make e2e` to test the packaged provider. First edit
  `test/behavior/bucket-pause/chainsaw-test.yaml`, which still uses the example fields:

  | Replace | In `spec.forProvider` | In `status.atProvider` |
  |---|---|---|
  | `configurableField: before-pause` | `data: {a: "1"}` | `keys: 1` |
  | `configurableField: changed-while-paused` | `data: {a: "1", b: "2"}` | `keys: 2` |

- Add tests with `create-test`, as
  [Testing your provider](provider-guide.md#4-testing-your-provider) describes.
- Add a [command-line flag](provider-guide.md#cli-flags).
- Read `docs/ownership.md` in your provider to see which files are yours.
