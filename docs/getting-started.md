# Install and pick a flavor

`xp-provider-gen` creates a [Crossplane](https://crossplane.io) provider project and keeps it up to
date. You write the part that is specific to your API.

```mermaid
flowchart LR
    accDescr: Six steps: install, init, create api, write your logic, make e2e, and make publish.
    A["Install"] --> B["init"] --> C["create api"] --> D["Write your<br/>logic"] --> E["make e2e"] --> F["make publish"]
```

## Install

```bash
go install github.com/cychiang/xp-provider-gen/cmd/xp-provider-gen@latest
xp-provider-gen version
```

You can also download a binary from [Releases](https://github.com/cychiang/xp-provider-gen/releases)
or use the image `ghcr.io/cychiang/xp-provider-gen`.

| You need | For |
|---|---|
| Git, `make`, and network access | Every command |
| Go 1.21 or later | Every command. It downloads the newer Go release that a provider needs |
| Docker, and `kubectl` | `make build`, `make e2e`, and running a provider on a local cluster |

## Pick a flavor

You choose once, at `init`. A project cannot change its flavor later.

```mermaid
flowchart TD
    accDescr: If there is a good Terraform provider for your API, choose upjet and write configuration. If not, choose native and write Go.
    Q{"Is there a good Terraform<br/>provider for your API?"}
    Q -->|No| N["native<br/>You write Go"]
    Q -->|Yes| U["upjet<br/>You write configuration"]
```

| | Native | Upjet |
|---|---|---|
| Types and controllers come from | Go types and logic that you write | The Terraform provider's schema |
| You write | `external.go`, `client.go`, `*_types.go` | `config/<kind>/config.go`, `clients.go` |
| Choose it when | You want full control of the API and its behavior | You need many resources that Terraform already covers |
| Works with | Any API that Go can call | One Terraform provider for each project |

## Create a native provider

Run these commands in a new, empty directory:

```bash
mkdir provider-awesome && cd provider-awesome
xp-provider-gen init --domain=example.com --repo=github.com/example/provider-awesome
xp-provider-gen create api --group=compute --version=v1alpha1 --kind=Instance
make reviewable
```

You now have one commit, and a provider that builds, lints, and passes its unit tests. The example
logic only pretends to manage something. To replace it with real logic, follow
[Build a provider and run it locally](tutorial.md).

## Create an upjet provider

```bash
mkdir provider-k8s && cd provider-k8s
xp-provider-gen init --domain=example.com --repo=github.com/example/provider-k8s \
  --upjet --terraform-provider=hashicorp/kubernetes --terraform-provider-version=2.38.0
xp-provider-gen create api --group=core --version=v1alpha1 --kind=ConfigMap \
  --terraform-resource=kubernetes_config_map
make generate
make reviewable
```

The project does not compile until `make generate` has run. The first run downloads Terraform and
the provider's schema. [Build an upjet provider](upjet-provider.md) continues from here.

## Next steps

- [How it works](how-it-works.md) shows what each command creates and which files are yours.
- [Add another resource](add-a-resource.md) and [connect credentials](connect-credentials.md) are
  the usual next tasks.
