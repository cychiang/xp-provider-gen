# Add another resource

Run `create api` once for each kind. It adds the new kind and leaves the others alone.

```mermaid
flowchart TD
    accDescr: Five steps: commit your work, run create api, edit the kind's files, run make generate, and run make reviewable.
    A["Commit your work"] --> B["create api"] --> C["Edit the kind's files"] --> D["make generate"] --> E["make reviewable"]
```

`create api` commits the whole working tree, so commit or stash your own edits first.

## Native

This example continues the [tutorial](tutorial.md). It adds a `Folder` that manages a Kubernetes
namespace.

### 1. Create the kind

```bash
git add -A && git commit -m "feat: implement Bucket"
xp-provider-gen create api --group=storage --version=v1alpha1 --kind=Folder
```

The new files are the same as for the first kind:

```
apis/storage/v1alpha1/folder_types.go              yours
internal/controller/folder/external.go             yours
internal/controller/folder/external_test.go        yours
examples/storage/folder.yaml                       yours
test/behavior/folder-pause/chainsaw-test.yaml      yours
internal/controller/folder/wiring.go               generated
package/crds/storage.example.com_folders.yaml      generated
```

`internal/controller/register.go` now starts both controllers. You do not edit it.

### 2. Define the fields

Replace the two TODO structs in `apis/storage/v1alpha1/folder_types.go`:

```go
// FolderParameters are the configurable fields of a Folder.
// +kubebuilder:object:generate=true
type FolderParameters struct {
	// Labels are set on the namespace. Other labels are left alone.
	// +optional
	Labels map[string]string `json:"labels,omitempty"`
}

// FolderObservation are the observable fields of a Folder.
// +kubebuilder:object:generate=true
type FolderObservation struct {
	// Phase is the namespace's phase, such as Active.
	Phase string `json:"phase,omitempty"`
}
```

### 3. Write the logic

Replace the code in `internal/controller/folder/external.go`, below the license header:

```go
package folder

import (
	"context"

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

const errNotFolder = "managed resource is not a Folder custom resource"

// External manages the namespace behind a Folder.
type External struct {
	client *provider.Client
}

// NewExternal builds the Folder external client.
func NewExternal(c *provider.Client) *External {
	return &External{client: c}
}

// ReconcilerOptions returns extra reconciler options for Folder.
func ReconcilerOptions(_ ctrl.Manager, _ controller.Options) ([]managed.ReconcilerOption, error) {
	return nil, nil
}

func (e *External) Observe(ctx context.Context, mg resource.Managed) (managed.ExternalObservation, error) {
	cr, ok := mg.(*v1alpha1.Folder)
	if !ok {
		return managed.ExternalObservation{}, errors.New(errNotFolder)
	}

	ns := &corev1.Namespace{}
	err := e.client.Kube.Get(ctx, types.NamespacedName{Name: meta.GetExternalName(cr)}, ns)
	if kerrors.IsNotFound(err) || meta.GetExternalName(cr) == "" {
		return managed.ExternalObservation{ResourceExists: false}, nil
	}
	if err != nil {
		return managed.ExternalObservation{}, errors.Wrap(err, "cannot get Namespace")
	}

	cr.Status.AtProvider.Phase = string(ns.Status.Phase)
	cr.Status.SetConditions(xpv2.Available())
	return managed.ExternalObservation{ResourceExists: true, ResourceUpToDate: hasLabels(ns, cr)}, nil
}

func (e *External) Create(ctx context.Context, mg resource.Managed) (managed.ExternalCreation, error) {
	cr, ok := mg.(*v1alpha1.Folder)
	if !ok {
		return managed.ExternalCreation{}, errors.New(errNotFolder)
	}
	cr.Status.SetConditions(xpv2.Creating())
	meta.SetExternalName(cr, cr.GetName())

	ns := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{
		Name:   cr.GetName(),
		Labels: cr.Spec.ForProvider.Labels,
	}}
	return managed.ExternalCreation{}, errors.Wrap(e.client.Kube.Create(ctx, ns), "cannot create Namespace")
}

func (e *External) Update(ctx context.Context, mg resource.Managed) (managed.ExternalUpdate, error) {
	cr, ok := mg.(*v1alpha1.Folder)
	if !ok {
		return managed.ExternalUpdate{}, errors.New(errNotFolder)
	}

	ns := &corev1.Namespace{}
	if err := e.client.Kube.Get(ctx, types.NamespacedName{Name: meta.GetExternalName(cr)}, ns); err != nil {
		return managed.ExternalUpdate{}, errors.Wrap(err, "cannot get Namespace")
	}
	meta.AddLabels(ns, cr.Spec.ForProvider.Labels)
	return managed.ExternalUpdate{}, errors.Wrap(e.client.Kube.Update(ctx, ns), "cannot update Namespace")
}

func (e *External) Delete(ctx context.Context, mg resource.Managed) (managed.ExternalDelete, error) {
	cr, ok := mg.(*v1alpha1.Folder)
	if !ok {
		return managed.ExternalDelete{}, errors.New(errNotFolder)
	}
	cr.Status.SetConditions(xpv2.Deleting())

	ns := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: meta.GetExternalName(cr)}}
	err := e.client.Kube.Delete(ctx, ns)
	if kerrors.IsNotFound(err) {
		return managed.ExternalDelete{}, nil
	}
	return managed.ExternalDelete{}, errors.Wrap(err, "cannot delete Namespace")
}

func (e *External) Disconnect(_ context.Context) error {
	return nil
}

func hasLabels(ns *corev1.Namespace, cr *v1alpha1.Folder) bool {
	for k, v := range cr.Spec.ForProvider.Labels {
		if got, ok := ns.Labels[k]; !ok || got != v {
			return false
		}
	}
	return true
}
```

Both kinds use the `Client` that you wrote in the tutorial. A namespace takes a moment to go away.
Until it is gone, `Observe` still finds it, and Crossplane keeps the Folder.

### 4. Test it

Replace the code in `internal/controller/folder/external_test.go`:

```go
package folder

import (
	"context"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	"github.com/example/provider-local/apis/storage/v1alpha1"
	"github.com/example/provider-local/internal/provider"
)

func TestFolderLifecycle(t *testing.T) {
	ctx := context.Background()
	e := NewExternal(&provider.Client{Kube: fake.NewClientBuilder().Build()})
	f := &v1alpha1.Folder{ObjectMeta: metav1.ObjectMeta{Name: "team-a"}}
	f.Spec.ForProvider.Labels = map[string]string{"owner": "team-a"}

	observe := func(step string, exists, upToDate bool) {
		t.Helper()
		obs, err := e.Observe(ctx, f)
		if err != nil || obs.ResourceExists != exists || obs.ResourceUpToDate != upToDate {
			t.Fatalf("%s: got %+v, err %v", step, obs, err)
		}
	}

	observe("before create", false, false)
	if _, err := e.Create(ctx, f); err != nil {
		t.Fatal(err)
	}
	observe("after create", true, true)

	f.Spec.ForProvider.Labels["owner"] = "team-b"
	observe("after a change", true, false)
	if _, err := e.Update(ctx, f); err != nil {
		t.Fatal(err)
	}
	observe("after update", true, true)

	if _, err := e.Delete(ctx, f); err != nil {
		t.Fatal(err)
	}
	observe("after delete", false, false)
}
```

```bash
make reviewable
```

### 5. Try it

Replace `examples/storage/folder.yaml` with:

```yaml
apiVersion: storage.example.com/v1alpha1
kind: Folder
metadata:
  name: team-a
  namespace: default
spec:
  forProvider:
    labels:
      owner: team-a
  providerConfigRef:
    name: example
    kind: ProviderConfig
```

If a cluster from an earlier `make dev` still exists, run `make dev-clean`. Then start `make dev` in
one terminal and wait for `Starting workers`. In another terminal:

```bash
kubectl apply -f examples/provider/config.yaml -f examples/storage/folder.yaml
kubectl wait folder.storage.example.com/team-a --for=condition=Ready --timeout=60s
kubectl get namespace team-a --show-labels
```

```
NAME     STATUS   AGE   LABELS
team-a   Active   3s    kubernetes.io/metadata.name=team-a,owner=team-a
```

### 6. Give the package access

`make dev` runs the controller with your own rights on the cluster. An installed package has fewer:
Crossplane lets it use its own kinds, Secrets, and ConfigMaps, but not namespaces. Any provider that
manages other objects in the cluster it runs in needs this step. Write `test/rbac.yaml`:

```yaml
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRole
metadata:
  name: provider-local-namespaces
rules:
  - apiGroups: [""]
    resources: [namespaces]
    verbs: [get, list, watch, create, update, patch, delete]
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRoleBinding
metadata:
  name: provider-local-namespaces
roleRef:
  apiGroup: rbac.authorization.k8s.io
  kind: ClusterRole
  name: provider-local-namespaces
subjects:
  - apiGroup: rbac.authorization.k8s.io
    kind: Group
    name: system:serviceaccounts:crossplane-system
```

Apply it in `test/setup.sh`, above the line that waits for the provider. Delete the comment there that
says no RBAC setup is needed:

```bash
${KUBECTL} apply -f "$(dirname "$0")/rbac.yaml"
```

The seeded `test/behavior/folder-pause` test expects a status field that repeats the spec. A Folder
has none, so delete that directory. Then
[update the Bucket's test](testing-your-provider.md#update-the-seeded-chainsaw-test) and run
`make e2e`.

This binding gives the rights to every service account in `crossplane-system`. That is fine on a test
cluster. On a shared cluster, bind the role to the provider's own service account.

## Upjet

Name the Terraform resource, then generate. This example continues the
[upjet guide](upjet-provider.md):

```bash
git add -A && git commit -m "feat: add ConfigMap"
xp-provider-gen create api --group=core --version=v1alpha1 --kind=Namespace \
  --terraform-resource=kubernetes_namespace
make generate
make reviewable
```

`create api` writes `config/namespace/config.go`, which is yours, and adds the resource to
`config/zz_resources.go`. `make generate` writes the types, the controllers, and the CRDs. Then
write `examples/core/namespace.yaml`, starting from
`examples-generated/namespaced/core/v1alpha1/namespace.yaml`. This example also needs
[access to namespaces](#6-give-the-package-access).

## Limits

- **Another group.** Use a new `--group`. A provider can serve any number of groups.
- **The same kind name twice.** `create api` refuses a kind name that the provider already has in
  another group or version, because the kind's folder is named after the kind alone. Use another
  name, such as `StorageBucket`. v0.5.0 and older do not refuse it. On native, the second kind
  then replaces the wiring of the first. On upjet, the second kind gets no configuration.
- **Undo a `create api`.** If it stopped with an error, nothing was committed. Run
  `git reset --hard && git clean -fd` to remove what it wrote. That also removes your own
  uncommitted edits.
