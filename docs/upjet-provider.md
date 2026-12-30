# Build an upjet provider

An **upjet** provider wraps a Terraform provider. You choose which Terraform resources to expose.
[Upjet](https://github.com/crossplane/upjet) generates their API types, controllers, and CRDs
from the Terraform schema. If there is no good Terraform provider for your API, build a
[native provider](provider-guide.md) instead.

```mermaid
flowchart TD
    accDescr: make generate reads the Terraform provider's schema and docs and your config.go for each kind, and writes the API types, CRDs, and controllers. A controller gets credentials from your clients.go and calls the Terraform provider, which calls your API.
    S["Terraform provider<br/>schema and docs"] --> G["make generate"]
    C["config/&lt;kind&gt;/config.go"] --> G
    G --> T["API types and CRDs"]
    G --> R["Controllers"]
    R --> X["clients.go<br/>credentials"] --> P["Terraform provider"] --> A["Your API"]
    classDef yours fill:#d1f0d9,stroke:#1a7f37,color:#0b3d1a
    class C,X yours
```

You write the green files.

## 1. Scaffold

[Install the generator](getting-started.md#install). You also need Docker and `kubectl`. Run `init` in a
new, empty directory, because its commit includes every file that is already there:

```bash
xp-provider-gen init --domain=example.com --repo=github.com/you/provider-k8s \
  --upjet \
  --terraform-provider=hashicorp/kubernetes \
  --terraform-provider-version=2.38.0
```

`--terraform-provider` and `--terraform-provider-version` are required. The generator derives the
documentation repository from the provider name. If it is wrong, set `--terraform-provider-repo`
and `--terraform-provider-docs-path`.

The new project does not compile yet, because `cmd/provider` imports packages that step 3
generates.

## 2. Add the resources you need

```bash
xp-provider-gen create api --group=core --version=v1alpha1 --kind=ConfigMap \
  --terraform-resource=kubernetes_config_map
```

This command writes `config/configmap/config.go`, where you set the kind's API group and external
name. It also adds the resource to `config/zz_resources.go`. Repeat it for each resource,
with [a new kind name](add-a-resource.md#limits) each time.

## 3. Generate

```bash
make generate
```

The first run needs network access and takes a few minutes. It downloads Terraform, reads the
schema into `config/schema.json`, and reads the documentation into
`config/provider-metadata.yaml`. Then it generates the types, controllers, CRDs, and example
manifests.

Run it again after each `create api` and after each change under `config/`.

## 4. Map your credentials

`internal/clients/clients.go` turns a ProviderConfig into the Terraform provider's configuration.
The credentials Secret holds that configuration as JSON. List the keys that a namespaced
`ProviderConfig` may set in `namespacedKeys`. The list starts empty, and
[Choose the keys](connect-credentials.md#choose-the-keys) helps you fill it. Change the rest of
`clients.go` if your provider expects another shape. [Connect credentials](connect-credentials.md#upjet-use-a-service-account-token)
has a complete example.

Upjet generates cluster-scoped and namespaced resources, so the project has ProviderConfigs for
both:

| Resource scope | ProviderConfig kinds | Types |
|---|---|---|
| Namespaced | `ProviderConfig`, `ClusterProviderConfig` | `apis/namespaced/v1beta1` |
| Cluster | `ProviderConfig` | `apis/cluster/v1beta1` |

The API group of a namespaced resource has an extra `m`. For the domain `example.com`, it is
`core.example.m.com`. A namespaced `ProviderConfig` takes its credentials from a Secret in the
resource's own namespace. The two cluster-scoped kinds can name a Secret in any namespace, or an
environment variable or a file in the provider's pod.
`examples/providerconfig/providerconfig.yaml` has a `ProviderConfig` for each scope.

## 5. Build and deploy

```bash
make build                          # binary, image, and package
make local-deploy                   # kind cluster, Crossplane, and your provider
KUBECTL=kubectl ./test/setup.sh     # wait for the provider, apply the ProviderConfigs
```

`make local-deploy` creates the kind cluster `<provider>-e2e` and switches your `kubectl` context
to it. The image contains Terraform and the Terraform provider, so the pod downloads nothing.

Every upjet `make` prints two warnings about overriding `go.generate`. They are expected.

| Command | What it does |
|---|---|
| `make e2e` | Deploys, then runs uptest on each `examples/<group>/<kind>.yaml` and the chainsaw tests |
| `make test-behavior` | Runs the chainsaw tests on the current cluster |
| `make e2e-clean` | Deletes the kind cluster |

`make e2e` has nothing to test until you write an example, as section 6 shows. `make dev` and
`make test-integration` exist only on native.

## 6. Worked example: managing a ConfigMap with hashicorp/kubernetes

Scaffold with the commands in sections 1 and 2, then run sections 3 and 5. Write
`examples/core/configmap.yaml`:

```yaml
apiVersion: core.example.m.com/v1alpha1
kind: ConfigMap
metadata:
  name: example
  namespace: crossplane-system
  annotations:
    uptest.upbound.io/timeout: "120"
    uptest.upbound.io/conditions: "Ready,Synced"
spec:
  forProvider:
    metadata:
      - name: example
        namespace: default
    data:
      hello: world
  providerConfigRef:
    name: default
    kind: ProviderConfig
```

The resource, its ProviderConfig, and the credentials Secret must be in one namespace. The
scaffold puts the last two in `crossplane-system`.

```bash
kubectl apply -f examples/core/configmap.yaml
kubectl wait configmap.core.example.m.com/example -n crossplane-system --for=condition=Ready --timeout=2m
kubectl get configmap example -n default -o jsonpath='{.data}'
```

```
{"hello":"world"}
```

When you change `data` and apply again, the ConfigMap changes in place. When you delete the
resource, the ConfigMap goes too. Its external name is the Terraform ID, `default/example`.

This example needs no credentials. The Secret holds `{}`, so `hashicorp/kubernetes` uses the pod's
own ServiceAccount. A cloud API needs real credentials.

`make e2e` now tests this file. To add a chainsaw test for it, run:

```bash
xp-provider-gen create-test --name=configmap-basic --kind=ConfigMap
```

For another kind:

1. Copy `examples-generated/namespaced/<group>/<version>/<kind>.yaml` to
   `examples/<group>/<kind>.yaml`.
2. Replace each `${...}` value, because Terraform expressions are copied as plain text.
3. Keep `namespace: crossplane-system`, and add the `providerConfigRef` from the example above.
   Without it, the resource looks for a `ClusterProviderConfig`, which the scaffold does not create.
4. Add the two `uptest.upbound.io` annotations from the example above.

## 7. Bumping the Terraform provider

Commit your work, then run `update` with the new version:

```bash
xp-provider-gen update --terraform-provider-version=<new-version>
```

It changes both version lines in your Makefile, then does everything a plain `update` does. To
change only the Terraform provider, edit `TERRAFORM_PROVIDER_VERSION` and
`TERRAFORM_NATIVE_PROVIDER_BINARY` by hand and run `make generate`.

```mermaid
flowchart TD
    accDescr: After a new Terraform provider version, run make generate. If the schema of a resource did not change, there is no diff. If it changed, review the new types and CRDs. If the resource was removed, the build fails with undefined: Kind, so delete its config folder and its zz_resources.go entries and generate again.
    B["New Terraform<br/>provider version"] --> G["make generate"]
    G --> Q{"Did the resource's<br/>schema change?"}
    Q -->|No| N["No diff"]
    Q -->|Yes| C["Review the new types<br/>and CRDs"]
    Q -->|Resource removed| X["Build fails:<br/>undefined: Kind"]
    X --> R["Delete config/&lt;kind&gt;/ and its<br/>zz_resources.go entries"] --> G
```

The flag needs a semantic version and an upjet provider. It refuses to run
while `TERRAFORM_PROVIDER_VERSION` or `TERRAFORM_NATIVE_PROVIDER_BINARY` is set in your
environment, because that value would win over the Makefile.

The generator sets the version of the Terraform CLI, and `make` refuses 1.6.0 or later. Those
versions have the BSL license.

## 8. Before you restart the provider

**If the provider restarts while a resource is being deleted, the external resource can stay.** The
resource disappears from Kubernetes, and nothing reports an error. In a cloud, the external resource
can go on costing money. Installing a new version of the provider restarts it too.

The cause is in Upjet, in [issue 803](https://github.com/crossplane/upjet/issues/803). A fix is
proposed in [pull request 807](https://github.com/crossplane/upjet/pull/807). In our test, a native
provider deleted its external resource after the same steps.

Before a planned restart, list the resources that are being deleted:

```bash
kubectl get managed -A -o json | jq -r '.items[]
  | select(.metadata.deletionTimestamp)
  | "\(.kind) \(.metadata.namespace // "-") \(.metadata.name) \(.metadata.annotations["crossplane.io/external-name"])"'
```

1. Wait until the list is empty. Do not delete resources until the new pod is ready and has
   reconciled them.
2. If you cannot wait, save the list. The last column is the external name.
3. After the restart, look for each saved name in your API. Delete what is left there by hand.

After an unplanned restart there is no list. Compare the external resources in your API with the
external names that `kubectl get managed -A` shows.

## 9. Initial values with initProvider

`spec.initProvider` holds values that Terraform sets when it creates the external resource. **The
provider ignores them unless the person who installs it turns them on.** While they are off, the
provider logs `Ignoring spec.initProvider` once for each resource that has them.

They are off by default because some existing resources stop syncing when you turn them on.

### Check your resources first

List every resource that sets `initProvider`:

```bash
kubectl get managed -A -o json | jq -r '.items[]
  | select((.spec.initProvider // {}) != {})
  | "\(.kind) \(.metadata.namespace // "-") \(.metadata.name)"'
```

Look for these two cases in each one:

| In the resource | Example | Change it before you turn the values on |
|---|---|---|
| A Terraform set that has more entries in `initProvider` than in `forProvider`, or fields that `forProvider` lacks | `secret: [{name: a}]` in `forProvider`, and `secret: [{name: a}, {name: b}]` in `initProvider` | Remove the set from `initProvider`, or give `forProvider` the same entries. The second changes the external resource |
| A map key in `initProvider` that contains `${` or `%{` | `data: {"${x}": "1"}` | Remove the key |

- The Terraform provider's documentation calls such a field `Block Set` or, for example, `Set of
  String`. The cause is in Upjet, in [issue 299](https://github.com/crossplane/upjet/issues/299).
- `forProvider` can hold entries that nobody wrote there, because the provider copies values from
  the external resource into it. So look at the resource in the cluster, not at your manifest.

If you miss one, it reports `Synced=False` and you cannot delete it. Its external resource stays as
it is. Make the same change then, and the resource recovers.

### Turn the values on

Create a `DeploymentRuntimeConfig`, and name it in the `Provider`:

```yaml
apiVersion: pkg.crossplane.io/v1beta1
kind: DeploymentRuntimeConfig
metadata:
  name: init-provider
spec:
  deploymentTemplate:
    spec:
      selector: {}
      template:
        spec:
          containers:
            - name: package-runtime
              args: ["--enable-init-provider"]
```

```bash
kubectl patch provider.pkg provider-k8s --type merge \
  -p '{"spec":{"runtimeConfigRef":{"name":"init-provider"}}}'
```

This restarts the provider, so read [Before you restart the provider](#8-before-you-restart-the-provider)
first. If the provider already has a runtime config, add the argument there instead. The switch
applies to the whole provider, and has no effect together with `--no-enable-management-policies`.

- A new resource gets the values when its external resource is created. An existing one does not.
- When both fields set the same map, a key that only `initProvider` has stays as it is when someone
  changes it later. The provider can copy other fields into `forProvider` after creation. It then keeps them at that value.
- A Secret reference in `initProvider` works with either setting.

To turn the values off again, remove the argument. That also frees a resource that is stuck. It can
change external resources: when both fields set the same map, Terraform removes the keys that only
`initProvider` has.

## What you own

| Yours | Generated |
|---|---|
| `config/<kind>/config.go` | `config/provider.go`, `config/zz_resources.go` |
| `internal/clients/clients.go` | `internal/clients/resolve.go` |
| `apis/*/v1beta1/types.go` | ProviderConfig controllers, `cmd/provider/main.go` |
| `Makefile`, with your Terraform provider version | `hack/xp-provider-gen.mk`, with the build steps |
| `package/crossplane.yaml`, `test/`, `AGENTS.md` | Every other `zz_*` file, from `make generate` |

`docs/ownership.md` in your provider has the full list. Replace the placeholder maintainer in
`package/crossplane.yaml` before you publish.

[Publishing](publishing.md) and [upgrading](upgrading.md) work as on native. The
[Go toolchain](provider-guide.md#the-go-toolchain) and
[Secret cache](provider-guide.md#memory-on-large-clusters) settings are the same on both flavors.

## Find out more

- [Add another resource](add-a-resource.md#upjet) and [test your provider](testing-your-provider.md).
- [Upjet's resource configuration guide](https://github.com/crossplane/upjet/blob/main/docs/configuring-a-resource.md)
  covers external names, references, and sensitive fields.
