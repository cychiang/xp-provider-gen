# Upgrade to a new generator version

`update` moves the generated files and the dependencies of your provider to the version of
`xp-provider-gen` that you run. It keeps every file that is yours.

```bash
go install github.com/cychiang/xp-provider-gen/cmd/xp-provider-gen@latest
git status                 # must be clean
xp-provider-gen update
git diff                   # review
make reviewable
git add -A && git commit -m "chore: update provider core"
```

```mermaid
flowchart TD
    accDescr: update refuses and says why if the tree is not clean, PROJECT is not valid, or the generator is older. Otherwise it rewrites generated files, removes retired ones, bumps go.mod, and runs make reviewable, which starts with make generate. If it passes, it leaves the diff uncommitted. If it fails, it prints the commands that undo it.
    S["update"] --> C{"Clean tree, valid PROJECT,<br/>generator not older?"}
    C -->|No| R["Refuses and<br/>says why"]
    C -->|Yes| F["Rewrites generated files<br/>Removes retired ones"]
    F --> G["Bumps go.mod"]
    G --> V["Runs make reviewable,<br/>which starts with<br/>make generate"]
    V -->|Pass| D["Leaves the diff<br/>uncommitted"]
    V -->|Fail| E["Prints the commands<br/>that undo it"]
```

## Read the diff

| In the diff | Meaning |
|---|---|
| Files with the generated header, `go.mod`, `go.sum`, `zz_*` files, CRDs, `PROJECT` | Expected |
| A file that you did not have | Expected. A release can add one |
| `external.go`, `client.go`, `options.go`, a `*_types.go` file, `clients.go`, a kind's `config.go`, `AGENTS.md`, or your `Makefile` | A bug. [Report it](https://github.com/cychiang/xp-provider-gen/issues) |

`update` does not add a Go test or a test in `test/behavior/` that you lack, because it would not
match your logic. It prints the name instead. On upjet, it reports any other missing file of yours and does not create it.

## From v0.5.0 or older

Three changes affect upjet providers, and each can need work from you. Native providers are not
affected. Release the updated provider soon if several teams share its cluster.

| Change | Arrives with `update` | What you do |
|---|---|---|
| A namespaced `ProviderConfig` cannot read the provider's pod | Yes | [Move the configs that do](#move-configs-that-read-the-pod) |
| Terraform takes the text of a user as plain text | Yes | [Check for Terraform expressions](#check-for-terraform-expressions) |
| A namespaced `ProviderConfig` can only set the credentials keys that you allow | No, `clients.go` is yours | [Limit the credentials keys](#limit-the-credentials-keys) |

### Move configs that read the pod

After `update`, a namespaced `ProviderConfig` with `source: Environment` or `source: Filesystem` no
longer works. Those sources read the provider's pod, so a config in any namespace could use
credentials that belong to the provider.

Find the configs that must change. Replace `example.m.com` with your provider's namespaced API group:

```bash
kubectl get providerconfigs.example.m.com -A \
  -o custom-columns=NAMESPACE:.metadata.namespace,NAME:.metadata.name,SOURCE:.spec.credentials.source
```

Before you install the updated provider, do one of these for each config that it lists with
`Environment` or `Filesystem`:

- Put the credentials in a Secret in the config's namespace, and set `source: Secret`.
- Create a `ClusterProviderConfig` with the same `credentials`, and set `kind: ClusterProviderConfig`
  and its name in the `providerConfigRef` of each resource. Resources in every namespace can then use
  these credentials, so do this only if every team may.

A resource that still uses such a config reports `Synced=False` with the reason. Its external
resource stays as it is, but the provider does not update or delete it until you change the config.

`apis/namespaced/v1beta1/types.go` is yours, so `update` does not change your CRD, and the API server
still accepts such a config. To refuse it there too, add this line above the `Spec` field of
`ProviderConfig`, not of `ClusterProviderConfig`, and run `make generate`:

```go
// +kubebuilder:validation:XValidation:rule="!(self.credentials.source in ['Environment', 'Filesystem'])",message="a namespaced ProviderConfig cannot use the Environment or Filesystem source: use a Secret in its namespace, or a ClusterProviderConfig"
```

### Check for Terraform expressions

Terraform evaluates `${...}` and `%{...}` in its configuration. Until now it also did so in the text
of a resource and in the credentials. After `update`, Terraform gets that text exactly as the user
wrote it.

List the resources that have such text:

```bash
kubectl get managed -A -o json | jq -r '.items[]
  | select([.spec, .metadata.annotations["crossplane.io/external-name"] | .. | strings, (objects | keys[])]
      | any(test("[$%][{]")))
  | "\(.kind) \(.metadata.namespace // "-") \(.metadata.name)"'
```

- If the text is an expression, replace it with its result. Otherwise the external resource gets the
  expression itself as its value.
- If someone wrote `$${` or `%%{` to get a plain `${` or `%{`, remove the extra `$` or `%`.

Check the credentials Secrets for the same text. An expression that your own code puts into
`ps.Configuration`, or into an argument in `config.go`, becomes plain text too. Compute the value in Go.

Text with `${` or `%{` has these limits:

- `GetIDFn` and `GetImportIDFn` get it as `$${` and `%%{`, in the arguments and in the provider's
  configuration. This also applies to an `ExternalName` from Upjet that builds the ID from a template,
  such as `TemplatedStringAsIdentifier`. Do not build an ID from such text.
- When the provider restarts, a value that comes from a Secret can cause one more update. If a change
  of that field needs a new external resource, the resource reports `Synced=False` until the text changes.
- Upjet does not mask a credential with such text in Terraform's error messages. Use another value for it.

### Limit the credentials keys

The keys in the credentials are arguments of the Terraform provider. Some arguments name a file or
run a command, and both happen in the provider's pod. So a namespaced `ProviderConfig` must only set
the keys that you allow.

`internal/clients/clients.go` is yours, so `update` does not add this limit. It prints a warning until
you do:

1. Add the list of keys above `TerraformSetupBuilder`. This one is for `hashicorp/kubernetes`:

   ```go
   // namespacedKeys are the keys that the credentials of a namespaced ProviderConfig may set.
   var namespacedKeys = []string{"host", "token", "cluster_ca_certificate"}
   ```

2. Add the check after the code that fills `creds`, and before you use `creds`:

   ```go
   if err := CheckCredentialKeys(mg, creds, namespacedKeys); err != nil {
   	return ps, err
   }
   ```

[Choose the keys](connect-credentials.md#choose-the-keys) says which arguments are safe to allow. A
resource whose config sets another key reports `Synced=False` and names the key. Its external
resource stays as it is.

## From v0.4.2 or older

| What changed in v0.5.0 | What to do |
|---|---|
| `init` requires `--repo` | Add it to your scripts. `update` does not need it |
| `make publish` pushes to the GitHub owner in `PROJECT_REPO` | If you ran `init` without `--repo`, `PROJECT_REPO` in your `Makefile` names `github.com/crossplane-contrib`. Change it to your own repository. To use another registry, see [Publish the package](publishing.md#change-where-it-goes) |
| Providers use Go 1.27 | `make` downloads it for you. If your CI installs Go itself, raise the version there |
| Generated files name your authors in the copyright line | Nothing. Your own files keep their line |

## When something is in the way

| Situation | What to do |
|---|---|
| You want a list of files, not counts | Run `update --verbose` |
| `create api` refuses after you upgrade the generator | Run `update` first |
| `update` says the generator is older | Install the newer one. To downgrade, set `version:` under `crossplane.go.kubebuilder.io` in `PROJECT` to the older version, and commit |
| `update` prints a line about the `build` submodule | Run the commands it prints if you want that commit. `update` never moves the submodule |
| Your `go` directive is higher than the generator's | Nothing. `update` keeps the higher one |
| `update` says it kept a newer dependency | Nothing. One of your dependencies may need it. If your provider does not compile, move the other modules of that family, such as `k8s.io/*`, to the same version |
| A generated file lost its header | Delete it, commit, and run `update`, which creates it again |

**Never paste the generated header into your own file**, not even in a comment. The header is
`// Code generated by xp-provider-gen. DO NOT EDIT.`. `update` finds generated files by that line,
so it would overwrite or delete yours.

## Upgrade the Terraform provider

Upjet has a second version to move. See
[Bumping the Terraform provider](upjet-provider.md#7-bumping-the-terraform-provider).
