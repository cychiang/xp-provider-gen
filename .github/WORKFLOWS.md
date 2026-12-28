# GitHub Actions workflows

```mermaid
flowchart TD
    P["Pull request"] --> F["Lint, test, build,<br/>security, title,<br/>Go version"]
    P -->|Not only docs| E["Native and upjet<br/>e2e on kind"]
    W["Every week"] --> E
    W --> U["Upgrade from the<br/>newest release"]
    M["Run workflow button"] --> R["Release"]
```

| Workflow | Runs on | What it checks or does |
|---|---|---|
| `lint.yml` | Push, pull request | golangci-lint, `gofmt`, `go mod tidy`, and `make check-consistency` |
| `test.yml` | Push, pull request | Unit tests with coverage. On a push that changed more than docs, also the native e2e in fast mode |
| `build.yml` | Push, pull request | Binaries for each platform, and the Docker image |
| `security.yml` | Push, pull request | gosec and Trivy. Results go to the **Security** tab |
| `go-version.yml` | Push, pull request | `make check-go-version` |
| `pr-title.yml` | Pull request | The title is a conventional commit. A single commit must have the same subject |
| `e2e-native-full.yml` | Pull request unless only docs changed, weekly, by hand | The full native e2e. Weekly and by hand, also the upgrade run |
| `e2e-upjet.yml` | The same as `e2e-native-full.yml` | The full upjet e2e. Weekly and by hand, also the upgrade run |
| `init-stable-go.yml` | Pull requests that touch templates, plugin code, versions, or the `Makefile`, weekly, by hand | Scaffolds both flavors on the newest stable Go |
| `site.yml` | Pull requests and pushes to `main` that touch `docs/` or `site/`, by hand | Builds the website and checks its links. On `main`, also deploys it to GitHub Pages |
| `release.yml` | By hand | Tests, tags, and publishes a release |

"Push" means a push to `main` or `develop`. Each workflow file has its exact paths. Each e2e job
uploads its logs. The jobs in `e2e-native-full.yml` and `e2e-upjet.yml` also upload `report.json`.

To run one by hand:

```bash
gh workflow run e2e-native-full.yml
gh workflow run e2e-upjet.yml --ref my-branch
```

## Cut a release

```mermaid
flowchart LR
    A["Tests"] --> B["git-cliff<br/>version and notes"] --> C["GoReleaser<br/>binaries"] --> D["Docker image"]
```

1. Open **Actions**, then **Release**, then **Run workflow**.
2. Leave `dry_run` on. The run does every step but tags and publishes nothing.
3. Run it again with `dry_run` off. This run creates the tag, the GitHub release, and the image.

git-cliff computes the version from the commit subjects, so nobody types it. The run list says
"Release (dry run)" or "Release (publish)". A release has one checksums file for all archives. The
image is `ghcr.io/cychiang/xp-provider-gen`, for `linux/amd64` and `linux/arm64`.

## Dependency updates

`renovate.json` has the rules. Renovate updates Go modules, the commit SHAs of the actions, and
`pkg/versions/dependencies.yaml`. It moves the module versions in that file in
one pull request, because they only compile together.
