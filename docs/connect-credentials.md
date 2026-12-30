# Connect credentials

A managed resource names a ProviderConfig. The ProviderConfig says where the credentials are. Your
code turns them into a client.

```mermaid
flowchart TD
    accDescr: A managed resource names a ProviderConfig with providerConfigRef. The ProviderConfig names a Secret with secretRef. Your code in client.go or clients.go gets both and connects to your API.
    M["Managed resource"] -->|providerConfigRef| P["ProviderConfig"]
    P -->|secretRef| S["Secret"]
    P --> N["Your code<br/>client.go or clients.go"]
    S --> N
    N --> A["Your API"]
    classDef yours fill:#d1f0d9,stroke:#1a7f37,color:#0b3d1a
    class N yours
```

You write the green box. The generated code reads the ProviderConfig and the Secret.

| | Native | Upjet |
|---|---|---|
| Your file | `internal/provider/client.go` | `internal/clients/clients.go` |
| You get | `cfg.Credentials`, the bytes of the Secret's key | `data`, the same bytes |
| You return | Your `Client` | The Terraform provider's configuration |
| Default | An empty client | The Secret's JSON. A namespaced `ProviderConfig` can only set the keys in `namespacedKeys` |

Crossplane calls this code each time it reconciles a resource, so a changed Secret takes effect at
the next reconcile.

## Native: use a kubeconfig from a Secret

This example continues the [tutorial](tutorial.md). The provider now manages Buckets in the
cluster that a kubeconfig names, which can be a different one.

Replace the code in `internal/provider/client.go`, below the license header:

```go
package provider

import (
	"context"

	"k8s.io/client-go/tools/clientcmd"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/crossplane/crossplane-runtime/v2/pkg/errors"
)

// Client is everything External needs to manage buckets: a cluster client
// and the namespace the backing ConfigMaps live in.
type Client struct {
	Kube      client.Client
	Namespace string
}

// NewClient builds the client from the kubeconfig in the credentials Secret.
// Without credentials, it uses the cluster that the provider runs in.
func NewClient(_ context.Context, cfg ClientConfig) (*Client, error) {
	ns := cfg.Spec.Namespace
	if ns == "" {
		ns = "default"
	}
	if len(cfg.Credentials) == 0 {
		return &Client{Kube: cfg.Kube, Namespace: ns}, nil
	}

	rest, err := clientcmd.RESTConfigFromKubeConfig(cfg.Credentials)
	if err != nil {
		return nil, errors.Wrap(err, "cannot parse the kubeconfig in the credentials Secret")
	}
	kube, err := client.New(rest, client.Options{})
	if err != nil {
		return nil, errors.Wrap(err, "cannot create a client from the kubeconfig")
	}
	return &Client{Kube: kube, Namespace: ns}, nil
}
```

Test it in a new file, `internal/provider/client_test.go`:

```go
package provider

import (
	"context"
	"testing"
)

const kubeconfig = `
apiVersion: v1
kind: Config
current-context: target
contexts: [{name: target, context: {cluster: target, user: target}}]
clusters: [{name: target, cluster: {server: "https://127.0.0.1:1"}}]
users: [{name: target, user: {token: example}}]
`

func TestNewClient(t *testing.T) {
	ctx := context.Background()

	c, err := NewClient(ctx, ClientConfig{Credentials: []byte(kubeconfig)})
	if err != nil || c.Kube == nil {
		t.Fatalf("a valid kubeconfig: got %v, err %v", c, err)
	}
	if _, err := NewClient(ctx, ClientConfig{Credentials: []byte("not a kubeconfig")}); err == nil {
		t.Fatal("a broken kubeconfig: want an error")
	}
}
```

```bash
make reviewable
```

### Try it

If a cluster from an earlier `make dev` still exists, run `make dev-clean`. Then start `make dev` in
one terminal. In another, put the cluster's own kubeconfig in a Secret:

```bash
kubectl config view --minify --raw > kubeconfig.yaml
kubectl create secret generic bucket-credentials --from-file=credentials=kubeconfig.yaml
rm kubeconfig.yaml
```

Replace `examples/provider/config.yaml` with:

```yaml
apiVersion: example.com/v1alpha1
kind: ProviderConfig
metadata:
  name: example
  namespace: default
spec:
  credentials:
    source: Secret
    secretRef:
      name: bucket-credentials
      key: credentials
  namespace: default
```

```bash
kubectl apply -f examples/provider/config.yaml -f examples/storage/bucket.yaml
kubectl wait bucket.storage.example.com/demo --for=condition=Ready --timeout=60s
kubectl get bucket demo
```

```
NAME   READY   SYNCED   EXTERNAL-NAME   AGE
demo   True    True     demo            4s
```

**Never commit a real Secret.** Keep `examples/` free of credentials, and create the Secret by hand
or with your secret manager. `make e2e` uses a cluster of its own, so create the Secret in
`test/setup.sh` from an environment variable. The kubeconfig of this example does not work there,
because its address is `127.0.0.1`. Set `source: None` again before you run `make e2e`.

### When the credentials are wrong

The resource says so. Look at its conditions:

```bash
kubectl get bucket demo -o jsonpath='{.status.conditions[?(@.type=="Synced")].message}'
```

```
connect failed: cannot create client: cannot parse the kubeconfig in the credentials Secret: ...
```

## Upjet: use a service account token

This example continues the [upjet guide](upjet-provider.md). The Secret holds the arguments of the
Terraform provider's `provider` block, as JSON. For `hashicorp/kubernetes` they are `host`, `token`,
and `cluster_ca_certificate`.

Create a service account that may edit the `default` namespace, and store its token:

```bash
kubectl -n crossplane-system create serviceaccount terraform
kubectl create rolebinding terraform --clusterrole=edit \
  --serviceaccount=crossplane-system:terraform --namespace=default

TOKEN=$(kubectl -n crossplane-system create token terraform --duration=24h)
CA=$(kubectl get configmap kube-root-ca.crt -o jsonpath='{.data.ca\.crt}')
jq -n --arg token "$TOKEN" --arg ca "$CA" \
  '{host: "https://kubernetes.default.svc", token: $token, cluster_ca_certificate: $ca}' > creds.json
kubectl -n crossplane-system create secret generic provider-k8s-creds \
  --from-file=credentials=creds.json --dry-run=client -o yaml | kubectl apply -f -
rm creds.json
```

`examples/providerconfig/providerconfig.yaml` already points at the Secret `provider-k8s-creds`.
Allow its keys in `internal/clients/clients.go`:

```go
var namespacedKeys = []string{"host", "token", "cluster_ca_certificate"}
```

Change the rest of the file only if your Secret has another shape than the Terraform provider expects.

### Choose the keys

`namespacedKeys` lists the keys that a namespaced `ProviderConfig` may set. The list starts empty,
so such a config can only use credentials without keys, `{}`. A `ClusterProviderConfig` and the
cluster-scoped `ProviderConfig` may set every key, because administrators create them.

Look up each argument in the documentation of your Terraform provider:

| The argument | Allow it |
|---|---|
| Is the value of a token, a password, or an access key, or names a region or an account | Yes |
| Is the address of your API | Only if the provider never sends the pod's own identity to that address |
| Names a file or a folder, such as `config_path` | No. It is a file in the provider's pod |
| Runs a command, such as `exec` | No. It runs in the provider's pod |

A resource whose config sets another key reports `Synced=False` and names the key.

## Choose a source

| `credentials.source` | Use it for | What your code gets |
|---|---|---|
| `Secret` | Tokens, keys, and kubeconfigs | The bytes of the Secret's key |
| `None` | An identity that the pod already has, such as workload identity | Nothing. Build the client from the pod's identity |
| `Environment`, `Filesystem` | Upjet only, and not in a namespaced `ProviderConfig`. An environment variable or a file in the provider's pod | The bytes of the variable or the file |

Do not use `InjectedIdentity`. The CRD accepts it, but no generated code handles it, so the resource
reports an error. Use `None` instead.

A namespaced ProviderConfig can only read a Secret in its own namespace, so one team's
ProviderConfig cannot read another team's Secret. Its `source` cannot be an environment variable or
a file of the provider's pod either. With `None`, or with a Secret that sets no credentials, your
client may still use the pod's own identity. If teams must not share that identity, give it no
rights in your API, or refuse such a config in your code.

On upjet, use a `ClusterProviderConfig` for `Environment` and `Filesystem`. A cluster-scoped
resource uses the cluster-scoped `ProviderConfig`, which accepts them too. Let only administrators
create these two kinds.
