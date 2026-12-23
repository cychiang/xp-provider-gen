# xp-provider-gen

[![Test](https://github.com/cychiang/xp-provider-gen/actions/workflows/test.yml/badge.svg)](https://github.com/cychiang/xp-provider-gen/actions/workflows/test.yml)
[![Release](https://img.shields.io/github/v/release/cychiang/xp-provider-gen)](https://github.com/cychiang/xp-provider-gen/releases)
[![Go Reference](https://pkg.go.dev/badge/github.com/cychiang/xp-provider-gen.svg)](https://pkg.go.dev/github.com/cychiang/xp-provider-gen)

`xp-provider-gen` scaffolds [Crossplane](https://crossplane.io) providers and keeps them up to
date. You write the code that talks to your API. The generator writes the rest, and the same
commands give the same files every time.

```mermaid
flowchart LR
    I["init"] --> A["create api"] --> L["You write<br/>your logic"] --> T["make e2e"]
    N["New generator<br/>release"] --> U["update"] --> D["You review<br/>git diff"]
    D --> T
```

## Pick a flavor

```mermaid
flowchart TD
    Q{"Is there a good Terraform<br/>provider for your API?"}
    Q -->|No| N["native<br/>You write Go"]
    Q -->|Yes| U["upjet<br/>You write configuration"]
```

| | Native | Upjet |
|---|---|---|
| Types and controllers come from | Go types and logic that you write | The Terraform provider's schema |
| You write | `external.go`, `client.go`, `*_types.go` | `config/<kind>/config.go`, `clients.go` |
| Guide | [Tutorial](docs/tutorial.md), then the [provider guide](docs/provider-guide.md) | [Upjet guide](docs/upjet-provider.md) |

## Install

```bash
go install github.com/cychiang/xp-provider-gen/cmd/xp-provider-gen@latest
xp-provider-gen version
```

You can also download a binary from [Releases](https://github.com/cychiang/xp-provider-gen/releases)
or use the image `ghcr.io/cychiang/xp-provider-gen`. To build from source, clone this repository
and run `make build`. The binary is `bin/xp-provider-gen`.

`init` needs Git and network access. `make build` and `make e2e` in your provider need Docker.

## Scaffold a native provider

Run these commands in a new, empty directory:

```bash
mkdir provider-awesome && cd provider-awesome
xp-provider-gen init --domain=example.com --repo=github.com/example/provider-awesome
xp-provider-gen create api --group=compute --version=v1alpha1 --kind=Instance
make reviewable
```

You now have one commit, and a provider that builds, lints, and passes its unit tests.
[The tutorial](docs/tutorial.md) adds real logic and runs it on a local cluster.

## Scaffold an upjet provider

```bash
mkdir provider-k8s && cd provider-k8s
xp-provider-gen init --domain=example.com --repo=github.com/example/provider-k8s \
  --upjet --terraform-provider=hashicorp/kubernetes --terraform-provider-version=2.38.0
xp-provider-gen create api --group=core --version=v1alpha1 --kind=ConfigMap \
  --terraform-resource=kubernetes_config_map
make generate
make reviewable
```

An upjet provider does not compile until `make generate` has run. The first run downloads
Terraform and the provider schema, and takes a few minutes.

## Know which files are yours

```mermaid
flowchart LR
    U["update"] --> H{"Does the file have the<br/>generated header?"}
    H -->|Yes| O["Rewritten<br/>main.go, wiring.go"]
    H -->|No| K["Kept<br/>external.go, client.go"]
```

Every provider has a generated `docs/ownership.md` that lists both groups. `update` leaves its
result uncommitted, so you review one `git diff`.

## What a provider starts with

- **Tests.** A native kind gets a Go unit test, an example manifest for
  [uptest](https://github.com/crossplane/uptest), and a
  [chainsaw](https://kyverno.github.io/chainsaw/) test that pauses the resource. An upjet kind
  needs an example manifest from you first.
- **Crossplane v2 features.** The package declares `safe-start`. Management policies are on.
  Change logs are available with `--enable-changelogs`.
- **Pinned versions.** One [manifest](pkg/versions/dependencies.yaml) holds every dependency
  version, and `update` applies it to your provider.

## Commands

| Command | What it does |
|---|---|
| `init` | Creates the project and its first commit |
| `create api` | Adds a resource kind |
| `create-test` | Adds a chainsaw test for a kind |
| `update` | Moves the generated files and dependencies to this generator's version |

`xp-provider-gen <command> --help` lists the flags. `create api` stages the whole working tree
and [amends the first commit](docs/provider-guide.md#commits-while-you-scaffold) until you make
your own.

Coding agents can read the [xp-provider-gen skill](.agents/skills/xp-provider-gen/SKILL.md).

## Project status

The project is pre-1.0. A minor release can break flags, commands, or the generated layout. Its
release notes say what to change.

To report a bug or send a change, read [CONTRIBUTING.md](CONTRIBUTING.md). Report vulnerabilities
privately, as [SECURITY.md](SECURITY.md) describes. The license is [Apache 2.0](LICENSE).
