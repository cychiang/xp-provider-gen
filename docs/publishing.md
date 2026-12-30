# Publish the package

One command builds the package for each platform, and one pushes it. It works the same for native
and upjet.

```mermaid
flowchart TD
    accDescr: Six steps: commit on main, git tag, make build.all, make publish, the package is in ghcr.io under the owner and provider name with the version, and you install it in Crossplane.
    A["Commit on main"] --> B["git tag"] --> C["make build.all"] --> D["make publish"] --> E["ghcr.io/&lt;owner&gt;/<br/>&lt;provider&gt;:&lt;version&gt;"] --> F["Install it in Crossplane"]
```

## 1. Prepare

- Put a real maintainer in `package/crossplane.yaml`.
- Check `PROJECT_REPO` in your `Makefile`. Its owner is where the package goes.
- Log in with a token that can write packages:

```bash
docker login ghcr.io
```

## 2. Build and push

```bash
git checkout main          # with everything committed
git tag v0.1.0             # becomes the package version
make build.all
make publish
```

The package `ghcr.io/<owner>/<provider>:v0.1.0` contains the controller image, so nothing else is
pushed. Without a tag, the version comes from `git describe`.

Push the tag too:

```bash
git push origin main v0.1.0
```

## 3. Install it

```yaml
apiVersion: pkg.crossplane.io/v1
kind: Provider
metadata:
  name: provider-local
spec:
  package: ghcr.io/example/provider-local:v0.1.0
```

A new package on GitHub is private. Make it public in its settings on GitHub, or give the Provider
a `packagePullSecrets` entry.

Installing a new version restarts the provider. For an upjet provider, first read
[Before you restart the provider](upjet-provider.md#8-before-you-restart-the-provider).

## Change where it goes

| You want | Do this |
|---|---|
| Another owner on GitHub | Change `PROJECT_REPO` in your `Makefile`. Your Go module path can stay as it is |
| Another registry, or your repository is not on GitHub | Set `XPKG_REG_ORGS` in your `Makefile`, above the `include` |
| A channel tag, such as `stable` | Run `make promote CHANNEL=stable VERSION=v0.1.0` after you publish |

`make publish` pushes nothing from a branch other than `main`, `master`, or `release-*`. In a CI job
without a branch checked out, set `BRANCH_NAME=main`.

## The copyright line

New files name your provider's authors. To change the line in the code that `make generate` writes,
edit `hack/boilerplate.go.txt`, which is yours.
