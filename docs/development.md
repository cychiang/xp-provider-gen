# Develop the generator

```mermaid
flowchart LR
    A["Change"] --> B["make reviewable"] --> C{"Templates, engine,<br/>or pipeline?"}
    C -->|Yes| D["Scaffold diff<br/>and e2e"] --> E["Pull request"]
    C -->|No| E
```

## Requirements

| Tool | Needed for | Version |
|---|---|---|
| Go | Everything | The `go` line in `go.mod` |
| Git | Everything | Any recent version |
| golangci-lint | `make lint`, which installs it | `golangci_lint_version` in [`dependencies.yaml`](../pkg/versions/dependencies.yaml) |
| gosec | `make reviewable` | `go install github.com/securego/gosec/v2/cmd/gosec@latest` |
| Docker | Full e2e runs | Any recent version |

## Commands

| Command | What it does |
|---|---|
| `make build` | Builds `bin/xp-provider-gen` |
| `make reviewable` | Runs tidy, format, vet, lint, gosec, unit tests, and the consistency checks |
| `make lint-fix` | Fixes formatting and import order |
| `make check-go-version` | Checks that `go_version` is new enough for every pinned dependency |
| `make e2e-native`, `make e2e-upjet` | See [Test the generator](testing.md) |
| `make help` | Lists every target |

`make check-consistency` catches old names, undocumented make targets, error strings that do not
start with a gerund, and broken links in Markdown. To add a check, add a `report` block to
`hack/check-consistency.sh`.

## Dependency manifest

`pkg/versions/dependencies.yaml` holds the versions that a generated provider gets. Never write a
version in a template.

```mermaid
flowchart LR
    R["Renovate or you"] --> M["dependencies.yaml"]
    M --> I["init<br/>go.mod, Makefile"]
    M --> U["update<br/>existing providers"]
    M --> L["This repo's lint"]
```

- **Move the Crossplane, controller-runtime, and Kubernetes versions together.** One at a time does
  not compile. Renovate groups them in one pull request.
- **`go_version` is for generated providers.** This repository's own Go version is in `go.mod`, and
  the two are independent.
- **golangci-lint must be built with a Go at least as new as `go_version`.** Otherwise
  `make reviewable` fails in every generated provider.
- **Do not add a `toolchain` line to a provider's `go.mod`.** `hack/xp-provider-gen.mk` sets
  `GOTOOLCHAIN` instead.

## CI

[The workflow page](../.github/WORKFLOWS.md) says what runs when. Pin each GitHub Action to a commit
SHA, with its version in a comment.
