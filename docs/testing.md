# Test the generator

```mermaid
flowchart LR
    accDescr: Four levels in order: make test for the generator's code, make reviewable for what CI checks, make e2e-native and make e2e-upjet for a real provider on kind, and --from=latest for an upgrade from the last release.
    U["make test<br/>the generator's code"] --> R["make reviewable<br/>what CI checks"]
    R --> E["make e2e-native<br/>make e2e-upjet<br/>a real provider on kind"]
    E --> F["--from=latest<br/>upgrade from the<br/>last release"]
```

| You changed | Run |
|---|---|
| Anything | `make reviewable` |
| A template, the engine, or the pipeline | The e2e for that flavor |
| Anything that `update` does | Both e2e runs with `E2E_ARGS=--from=latest` |

## Unit tests

```bash
make test         # go test -v -race ./...
make coverage     # writes coverage/coverage.html
```

## End-to-end tests

The program in `test/e2e` scaffolds a provider and runs a list of stages on it. It stops at the
first stage that fails, and it never skips a stage silently.

```bash
make e2e-native                                  # full run, needs Docker
make e2e-upjet                                   # full run, needs Docker and network access
make e2e-native E2E_ARGS=--mode=fast             # only the stages that need no Docker
make e2e-native E2E_ARGS=--from=latest           # upgrade from the newest release
make e2e-native E2E_ARGS=--report=report.json    # also write the result as JSON
```

```mermaid
flowchart TD
    accDescr: The stages run in this order: init, create-api, and generate, then repeat-scaffold, user-logic, stock-e2e, then update, orphan, create-test, and publish-plan, then build and install on kind, and last create, change, and delete a resource.
    A["init, create-api,<br/>generate"] --> B["repeat-scaffold<br/>same commands,<br/>same files"]
    B --> C["user-logic<br/>add a working API"]
    C --> K["stock-e2e<br/>the untouched scaffold's<br/>own make e2e"]
    K --> D["update, orphan, create-test,<br/>and publish-plan stages"]
    D --> E["Build, then install<br/>on kind"]
    E --> F["Create, change,<br/>and delete a resource"]
```

`repeat-scaffold` runs the scaffold commands again in a second directory. The two commits must
have the same paths, modes, and bytes, generated code included. If this stage fails, look for a
timestamp, a random value, or a map that is not sorted.

To print every stage in order, run:

```bash
go run ./test/e2e --list --flavor=native
```

`needs=[docker]` marks a stage that fast mode leaves out. `release-only=true` marks a stage that
runs only with `--from`.

### Read the verdict

| Verdict | Meaning | Exit code |
|---|---|---|
| `COMPLETE` | Every stage passed. | 0 |
| `PARTIAL` | Fast mode left out the Docker stages, and the line names them. | 0 |
| `FAILED` | A stage failed. Later stages print `NOT-RUN`. | 1 |

A full run without Docker exits 1 before the first stage. A failed run keeps its work directory and
prints the path.

### Flags

| Flag | Effect |
|---|---|
| `--flavor=native\|upjet` | The flavor. `make` sets it. |
| `--mode=full\|fast` | The default is `full`. |
| `--from=head\|latest\|<tag>` | The generator that runs `init` and `create api`. The default is `head`, your build. `latest` needs `gh`. |
| `--report=<file>` | Writes the result as JSON. |
| `--logs=<dir>` | Where the stage logs go. The default is a new temporary directory. |
| `--overlay=<dir>` | The files that `user-logic` adds. The default is `test/e2e/testdata/<flavor>`. |
| `--bin=<path>` | The generator to test. The default is `bin/xp-provider-gen`. |

Runs can go in parallel. Each has its own directory, kind cluster, and `KUBECONFIG`, and deletes
its cluster at the end.

### Read an upgrade run

With `--from`, a released generator creates the provider, and your build updates it. The run prints
one line:

```
UPGRADE tool_owned 21 compared 0 differing, user_owned 0 changed, generated 0 changed
```

| Count | JSON field | What it counts |
|---|---|---|
| Compared | `tool_owned_compared` | Tool-owned files in a fresh scaffold from your build |
| Differing | `tool_owned_differing` | Those that the updated provider lacks or has with other content, plus any extra ones |
| User-owned changed | `user_owned_changed` | Author's files that `update` touched. `PROJECT`, `go.mod`, and `go.sum` are left out |
| Generated changed | `generated_changed` | Files that `make generate` still changes after `update` |

All counts except the first must be 0. `n/a`, or `null` in JSON, means the check failed before it
could count.

### Read the JSON report

```json
{
  "schema": 1,
  "flavor": "upjet",
  "from": "v0.4.0",
  "head": "v0.4.0-19-g723b828",
  "verdict": "COMPLETE",
  "stages": [{"name": "init", "status": "pass", "seconds": 1.7}],
  "upgrade": {
    "tool_owned_compared": 21, "tool_owned_differing": 0,
    "user_owned_changed": 0, "generated_changed": 0
  }
}
```

A stage's `status` is `pass`, `fail`, or `not-run`. `from` is empty on a head run. `upgrade` is
missing if `update-to-head` failed before it measured. `schema` changes when a field is renamed or
removed.

### What fast mode does not prove

Fast mode never starts a controller. Only a full run shows a resource reconcile.

## Release-note rules

`hack/cliff-golden.sh` tests the rules in `cliff.toml` against a small repository that it creates.
It needs `git-cliff`. Every run of `release.yml` runs it.

## Try a change by hand

Build the binary and follow the [tutorial](tutorial.md) or the [upjet guide](upjet-provider.md).
Work in a directory outside this repository.
