# Test your provider

Run the fast tests while you write code, and the slow ones before you publish.

```mermaid
flowchart TD
    accDescr: Four commands in order: make test for your logic without a cluster, make reviewable which also generates and lints, make dev for native providers which runs your code from source on kind, and make e2e which runs the built package on Crossplane.
    U["make test<br/>your logic, no cluster"] --> R["make reviewable<br/>also generates and lints"]
    R --> D["make dev<br/>your code from source,<br/>on kind (native)"]
    D --> E["make e2e<br/>the built package,<br/>on Crossplane"]
```

| Command | What runs | Cluster | Flavor |
|---|---|---|---|
| `make test` | Unit tests | None | Both |
| `make reviewable` | Code generation, lint, and unit tests | None | Both |
| `make dev` | Your controller from source, for you to try | `<provider>-dev`, kept until `make dev-clean` | Native |
| `make test-integration` | Your controller from source | `<provider>-integration`, removed after the run | Native |
| `make local-deploy` | The built package, without tests | `<provider>-e2e` | Upjet |
| `make e2e` | The built package, uptest, and chainsaw | `<provider>-e2e`, kept until `make e2e-clean` | Both |
| `make test-behavior` | The chainsaw tests | Your current `kubectl` context | Both |

`make dev`, `make local-deploy`, and `make e2e` switch your current `kubectl` context.

Press Ctrl+C to stop `make dev`. The cluster stays, and `make dev` fails while it exists. To run
changed code on the same cluster:

```bash
make generate
kubectl apply -R -f package/crds
go run cmd/provider/main.go --debug
```

To start with an empty cluster, run `make dev-clean` and then `make dev`.

## What each test proves

```mermaid
flowchart LR
    accDescr: The unit test in external_test.go proves that Observe reports the right state and that Create and Update reach it. uptest applies the examples and proves that the packaged provider creates the resource, that it gets Ready and Synced, and that it is deleted. chainsaw tests in test/behavior prove that the controller behaves as you say, such as while it is paused.
    A["Unit test<br/>external_test.go"] --> A1["Observe reports the right state, Create and Update reach it"]
    B["uptest<br/>examples/&lt;group&gt;/&lt;kind&gt;.yaml"] --> B1["The packaged provider creates the resource, it gets Ready and Synced, and it is deleted"]
    C["chainsaw<br/>test/behavior/"] --> C1["The controller behaves as you say, such as while it is paused"]
```

`create api` seeds one of each for a native kind. All three are yours to edit:

| Seeded file | Tool |
|---|---|
| `internal/controller/<kind>/external_test.go` | Go test |
| `examples/<group>/<kind>.yaml` | [uptest](https://github.com/crossplane/uptest) |
| `test/behavior/<kind>-pause/chainsaw-test.yaml` | [chainsaw](https://kyverno.github.io/chainsaw/) |

The unit test matches the example logic in `external.go`, so change the two together. An upjet kind
has no Go logic to unit-test, and it needs an example manifest from you, as the
[upjet guide](upjet-provider.md#6-worked-example-managing-a-configmap-with-hashicorpkubernetes)
shows.

## Update the seeded chainsaw test

The seeded test pauses a resource, changes its spec, and checks that nothing happens until it runs
again. It uses the example field `configurableField`. After you define your own fields, change it in
three kinds of places. For the tutorial's Bucket:

| Replace | In `spec.forProvider` | In `status.atProvider` |
|---|---|---|
| `configurableField: before-pause` | `data: {a: "1"}` | `keys: 1` |
| `configurableField: changed-while-paused` | `data: {a: "1", b: "2"}` | `keys: 2` |

Then run everything:

```bash
make e2e
make e2e-clean
```

The provider in `make e2e` has fewer rights than in `make dev`. If a resource works with `make dev`
and never gets Ready in `make e2e`,
[give the package access](add-a-resource.md#6-give-the-package-access).

## Add a behavior test

```bash
xp-provider-gen create-test --name=bucket-drift --kind=Bucket
```

It writes `test/behavior/bucket-drift/chainsaw-test.yaml`, which applies a Bucket with the spec from
`examples/storage/bucket.yaml` and has TODOs for your assertions. It never overwrites a test.
