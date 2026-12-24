# Develop the generator

```mermaid
flowchart LR
    accDescr: Make a change and run make reviewable. If it touches templates, the engine, or the pipeline, also compare scaffolds and run the e2e. Then open a pull request.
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
| Node.js and Python 3 | The website | Any supported version |

## Commands

| Command | What it does |
|---|---|
| `make build` | Builds `bin/xp-provider-gen` |
| `make reviewable` | Runs tidy, format, vet, lint, gosec, unit tests, and the consistency checks |
| `make lint-fix` | Fixes formatting and import order |
| `make check-go-version` | Checks that `go_version` is new enough for every pinned dependency |
| `make e2e-native`, `make e2e-upjet` | See [Test the generator](testing.md) |
| `make site`, `make site-serve` | Builds the website and checks its links, or previews it |
| `make scaffold-numbers` | Counts the files and lines of a new provider again, for the tables and the chart |
| `make help` | Lists every target |

`make check-consistency` catches old names, undocumented make targets, error strings that do not
start with a gerund, and broken links in Markdown. To add a check, add a `report` block to
`hack/check-consistency.sh`.

## Dependency manifest

`pkg/versions/dependencies.yaml` holds the versions that a generated provider gets. Never write a
version in a template.

```mermaid
flowchart LR
    accDescr: Renovate or you change dependencies.yaml. init reads it for go.mod and the Makefile, update reads it for existing providers, and this repository reads it for its own lint.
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

## Website

`docs/` holds the only copy of the guides, and the website reads them from there. Write each page so
that it also works on github.com: start with one `#` heading, use no front matter, and link to other
files with relative paths.

- **Add a page** to `data/guides.yaml` in `site/`. The file sets the menu, its order, and the
  description of each page.
- **Give each diagram an `accDescr` line** that says in words what it shows. `make site` fails
  without one.
- **Load nothing from another host.** Fonts, search, and Mermaid come from `site/package.json`.
  `make site` fails on an outside script, style, or image.
- **Keep Hugo at 0.168, Sass at 1.x, and Mermaid at 11.x** until the Docsy theme supports newer
  versions. Hugo and Sass then fail the build, but Mermaid fails only in the browser, so look at
  a page with a diagram after you update it.

## CI

[The workflow page](../.github/WORKFLOWS.md) says what runs when. Pin each GitHub Action to a commit
SHA, with its version in a comment.
