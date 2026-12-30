//go:build !windows

package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

const (
	tfProvider        = "hashicorp/kubernetes"
	tfFrom            = "2.37.1"
	tfTo              = "2.38.0"
	upjetGroup        = "core"
	probeKind         = "ServiceAccount"
	configMapKind     = "ConfigMap"
	sensitiveKind     = "Secret"
	probeResource     = "kubernetes_service_account"
	configMapResource = "kubernetes_config_map"
	crossplaneNS      = "crossplane-system"
	providerConfigYML = "examples/providerconfig/providerconfig.yaml"
	clientsGo         = "internal/clients/clients.go"
	generatedMsg      = "Generate provider"
	configLine        = "ps.Configuration = creds"
	startupWatchdog   = 15 * time.Second
	unreachableAPI    = "Cannot create controller manager"
	startedMark       = "Starting Controller"
	fakeKubeconfig    = `apiVersion: v1
kind: Config
clusters:
- cluster:
    server: https://127.0.0.1:1
    insecure-skip-tls-verify: true
  name: fake
contexts:
- context:
    cluster: fake
    user: fake
  name: fake
current-context: fake
users:
- name: fake
  user:
    token: fake-token
`
)

var (
	tfCLIVersion   = regexp.MustCompile(`(?m)^export TERRAFORM_VERSION\s*\?*=\s*(\S+)$`)
	upjetResources = map[string]string{
		probeKind: probeResource, configMapKind: configMapResource, volumeKind: probeResource,
		// This one has a field that comes from a Secret.
		sensitiveKind: "kubernetes_secret",
	}
	upjetSeams = []string{
		clientsGo, "internal/clients/user.go", "internal/clients/user_test.go",
		probeConfig, "config/configmap/config.go", "examples/core/configmap.yaml",
	}
)

var upjetFlavor = &Flavor{
	Name:           upjetName,
	Scaffold:       stageUpjetInit,
	CreateAPIStage: stageUpjetCreateAPI,
	Generate:       stageUpjetGenerate,
	UserLogic:      stageUpjetUserLogic,
	Extra: []Stage{
		{Name: "tf-bump", Run: stageTerraformBump},
		{Name: "provider-starts", Run: stageProviderStarts},
		{Name: "scaffold-tests", Run: stageScaffoldTests},
	},
	LiveExtra: []Stage{
		{Name: "init-provider", Needs: []Capability{CapDocker}, Run: stageInitProvider},
	},
	Init: slices.Concat(commonInit,
		[]string{"--upjet", "--terraform-provider=" + tfProvider, "--terraform-provider-version=" + tfFrom}),
	CreateAPI:    upjetCreateAPI,
	Kinds:        []string{probeKind, configMapKind, sensitiveKind},
	ProbeKind:    probeKind,
	TestKind:     configMapKind,
	ToolProbe:    configZZ,
	UserProbe:    probeConfig,
	GeneratedMsg: generatedMsg,
	StockMsg:     userLogicMsg,
	ToolOwned: []string{
		configProvider, configZZ, makeFragment, ownershipDoc, providerMain, "internal/clients/resolve.go",
	},
	UserOwned: []string{
		makefile, agentsDoc, probeConfig, "config/configmap/config.go", clientsGo,
		"apis/namespaced/v1beta1/types.go", providerConfigYML,
	},
	Seams: upjetSeams,
	AssertUserLogic: func(e *Env) error {
		_, err := e.exec(e.Dir, "", "go", "test", "-count=1", "./internal/clients/")
		return err
	},
	Live: Live{
		Managed:      "configmap.core.example.m.com/example",
		ManagedNS:    crossplaneNS,
		Example:      "examples/core/configmap.yaml",
		ExternalName: "example",
		ExternalKey:  "hello",
		Created:      "world",
		Updated:      "updated-value",
		SpecPatch: func(value string) string {
			return fmt.Sprintf(`{"spec":{"forProvider":{"data":{"hello":%q}}}}`, value)
		},
		ProviderConfig: func(e *Env) error {
			if _, err := e.kubectl("", "apply", "-f", providerConfigYML); err != nil {
				return err
			}
			return e.assertPodSourcesClusterOnly()
		},
		Installed: assertControllersStarted,
	},
}

// podSourceConfig is a ProviderConfig of the given kind that reads its
// credentials from the provider's pod.
const podSourceConfig = `apiVersion: example.m.com/v1beta1
kind: %s
metadata:
  name: reads-the-pod
  namespace: default
spec:
  credentials:
    source: %s
`

// assertPodSourcesClusterOnly requires the API server to refuse the credential
// sources that read the provider's pod in a namespaced ProviderConfig, and to
// accept them in a ClusterProviderConfig. The types belong to the author, so a
// provider that a release scaffolded keeps the CRD it had. scaffold-tests
// covers that provider.
func (e *Env) assertPodSourcesClusterOnly() error {
	for _, source := range []string{"Environment", "Filesystem"} {
		dryRun := func(kind string) (string, error) {
			return e.kubectl(fmt.Sprintf(podSourceConfig, kind, source), "create", "--dry-run=server", "-f", "-")
		}
		if out, err := dryRun("ClusterProviderConfig"); err != nil {
			return fmt.Errorf("a ClusterProviderConfig with source %s: %w\n%s", source, err, out)
		}
		if e.Case.Release() {
			continue
		}
		out, err := dryRun("ProviderConfig")
		err = refused(out, err, "a namespaced ProviderConfig cannot use", "a ProviderConfig with source "+source)
		if err != nil {
			return err
		}
	}
	return nil
}

func upjetCreateAPI(kind string) []string {
	return []string{
		"create", "api", "--group=" + upjetGroup, "--version=" + apiVersion, "--kind=" + kind,
		"--terraform-resource=" + upjetResources[kind],
	}
}

func stageUpjetInit(e *Env) error {
	if err := e.scaffold(upjetBaseLayout); err != nil {
		return err
	}
	pinned, err := e.read(makefile)
	if err != nil {
		return err
	}
	if err := contains(pinned, tfProvider, "the Makefile"); err != nil {
		return err
	}
	return e.assertCleanTree("init")
}

// stageUpjetCreateAPI adds the first kind only. The second is added after the
// first generate, as an author adds a kind to a provider that already has one.
func stageUpjetCreateAPI(e *Env) error { return e.createKind(e.F.Kinds[0]) }

func (e *Env) createKind(kind string) error {
	if _, err := e.gen(e.F.CreateAPI(kind)...); err != nil {
		return err
	}
	lower := strings.ToLower(kind)
	if err := e.assertLayout([]string{"config/" + lower + "/config.go"}); err != nil {
		return err
	}
	resources, err := e.read(e.F.ToolProbe)
	if err != nil {
		return err
	}
	for _, want := range []string{lower + ".Configure", lower + ".TerraformResource"} {
		if err := contains(resources, want, e.F.ToolProbe); err != nil {
			return err
		}
	}
	return nil
}

// stageUpjetGenerate runs upjet's real pipeline: it downloads Terraform, reads
// the provider schema and scrapes its docs, then writes the types, controllers
// and CRDs. It then adds the second kind and generates again, so the
// incremental generate an author runs for a new kind is covered too. Unlike
// native's, the output is not part of the scaffold, so the stage commits it for
// the stages that update the tree. The scaffold's generate leaves go.mod tidy,
// so a same-generator update changes nothing.
func stageUpjetGenerate(e *Env) error {
	subjects, err := e.git("log", "--format=%s")
	if err != nil {
		return err
	}
	if subjects != initialCommitMsg {
		return fmt.Errorf("want one %s before generate, git log has:\n%s", initialCommitMsg, subjects)
	}
	if err := e.make("submodules", targetGenerate); err != nil {
		return err
	}
	if err := e.assertUpjetGenerated(e.F.Kinds[:1]); err != nil {
		return err
	}
	for _, kind := range e.F.Kinds[1:] {
		if err := e.createKind(kind); err != nil {
			return err
		}
	}
	if err := e.make(targetGenerate); err != nil {
		return err
	}
	if err := e.assertUpjetGenerated(e.F.Kinds); err != nil {
		return err
	}
	if _, err := e.exec(e.Dir, "", "go", "build", "./..."); err != nil {
		return err
	}
	if err := e.assertOwnership(); err != nil {
		return err
	}
	return e.commit(generatedMsg)
}

func (e *Env) assertUpjetGenerated(kinds []string) error {
	want := []string{"apis/cluster/zz_register.go", "internal/controller/cluster/zz_setup.go"}
	for _, kind := range kinds {
		lower := strings.ToLower(kind)
		want = append(want,
			fmt.Sprintf("apis/cluster/%s/%s/zz_%s_types.go", upjetGroup, apiVersion, lower),
			fmt.Sprintf("internal/controller/cluster/%s/%s/zz_controller.go", upjetGroup, lower))
		crds, err := filepath.Glob(e.path(fmt.Sprintf("package/crds/*%ss.yaml", lower)))
		if err != nil || len(crds) == 0 {
			return fmt.Errorf("generate wrote no CRD for %s: %w", kind, err)
		}
	}
	if err := e.assertLayout(want); err != nil {
		return err
	}
	types, err := e.read(want[2])
	if err != nil {
		return err
	}
	return contains(types, "kubernetes", want[2]+" (the types should reflect the provider schema)")
}

func stageUpjetUserLogic(e *Env) error {
	if err := e.copyOverlay(); err != nil {
		return err
	}
	if err := e.wireUserDefaults(); err != nil {
		return err
	}
	if err := e.F.AssertUserLogic(e); err != nil {
		return err
	}
	if _, err := e.exec(e.Dir, "", "go", "build", "./..."); err != nil {
		return err
	}
	return e.commit(userLogicMsg)
}

// wireUserDefaults makes the scaffold's own clients.go call the author's
// function, so the deployed provider runs the author's code.
func (e *Env) wireUserDefaults() error {
	src, err := e.read(clientsGo)
	if err != nil {
		return err
	}
	if strings.Count(src, configLine) != 1 {
		return fmt.Errorf("%s has no single %q to wire the user defaults into", clientsGo, configLine)
	}
	return e.write(clientsGo, []byte(strings.Replace(src, configLine, "ps.Configuration = withUserDefaults(creds)", 1)))
}

// stageTerraformBump moves the wrapped Terraform provider from tfFrom to tfTo
// with update. It makes two tool-owned files stale and deletes one user-owned
// file first, so the stage fails unless update refreshes the first two and
// does not re-seed the third. The one user-owned file update may rewrite is the
// Makefile, and only by replacing the version.
func stageTerraformBump(e *Env) error {
	before, err := e.userOwned()
	if err != nil {
		return err
	}
	old, err := e.read(makefile)
	if err != nil {
		return err
	}
	const mark = "# tf-bump: stale tool-owned content"
	for _, rel := range []string{configProvider, makeFragment} {
		if err := e.appendLine(rel, mark); err != nil {
			return err
		}
	}
	if err := os.Remove(e.path(providerConfigYML)); err != nil {
		return err
	}
	if err := e.commit("make tool-owned files stale and delete the ProviderConfig example"); err != nil {
		return err
	}
	out, err := e.head("update", "--terraform-provider-version="+tfTo)
	if err != nil {
		return err
	}
	if err := contains(out, "removed 0", "update --terraform-provider-version"); err != nil {
		return err
	}
	if err := e.assertBumped(old); err != nil {
		return err
	}
	if err := e.assertCachesVersioned(); err != nil {
		return err
	}
	if err := e.assertRefreshedNotReseeded(mark, out); err != nil {
		return err
	}
	delete(before, providerConfigYML)
	if _, err := e.assertUserOwnedUnchanged(before, makefile); err != nil {
		return err
	}
	if _, _, err := e.assertToolOwnedMatchesFreshScaffold(); err != nil {
		return err
	}
	if _, err := e.git("checkout", "HEAD~1", "--", providerConfigYML); err != nil {
		return err
	}
	return e.commit("update provider")
}

// assertBumped requires the Makefile to be the old one with the version
// replaced and nothing else, and to pin the new provider binary.
func (e *Env) assertBumped(old string) error {
	now, err := e.read(makefile)
	if err != nil {
		return err
	}
	if want := strings.ReplaceAll(old, tfFrom, tfTo); now != want {
		return fmt.Errorf("update did more to the Makefile than replace %s with %s", tfFrom, tfTo)
	}
	if strings.Contains(now, tfFrom) || strings.Count(now, tfTo) != 2 {
		return fmt.Errorf("the Makefile pins %s %d times and %s still appears: %t, want 2 and false",
			tfTo, strings.Count(now, tfTo), tfFrom, strings.Contains(now, tfFrom))
	}
	return contains(now, "TERRAFORM_NATIVE_PROVIDER_BINARY ?= terraform-provider-kubernetes_v"+tfTo+"_x5", "the Makefile")
}

// assertCachesVersioned requires both versions' docs checkouts and the new
// Terraform workdir, so a bump can neither reuse the old docs nor wipe them.
func (e *Env) assertCachesVersioned() error {
	docs := ".work/" + tfProvider
	for _, rel := range []string{docs + "@" + tfFrom, docs + "@" + tfTo, ".work/terraform@" + tfTo} {
		if _, err := os.Stat(e.path(rel)); err != nil {
			return fmt.Errorf("the versioned cache is missing: %w", err)
		}
	}
	if _, err := os.Stat(e.path(docs)); err == nil {
		return fmt.Errorf("%s, the unversioned docs cache, is still in use", docs)
	}
	tag, err := e.git("-C", docs+"@"+tfTo, "describe", "--tags")
	if err != nil {
		return err
	}
	if tag != "v"+tfTo {
		return fmt.Errorf("the new docs checkout is at %q, want v%s", tag, tfTo)
	}
	return nil
}

func (e *Env) assertRefreshedNotReseeded(mark, out string) error {
	for _, rel := range []string{configProvider, makeFragment} {
		s, err := e.read(rel)
		if err != nil {
			return err
		}
		if strings.Contains(s, mark) {
			return fmt.Errorf("update did not refresh the tool-owned %s", rel)
		}
	}
	if _, err := os.Stat(e.path(providerConfigYML)); err == nil {
		return fmt.Errorf("update re-seeded the user-owned %s", providerConfigYML)
	}
	return contains(out, "Not seeded", "update's report of the deleted "+providerConfigYML)
}

// stageProviderStarts proves the generated provider runs, not only builds: it
// builds through the scaffold's own make and prints its flags, then registers
// its scheme and must fail to reach an API server that is not there, without a
// panic. The stages that deploy it show the
// controllers start against a real API server.
func stageProviderStarts(e *Env) error {
	if err := e.make("go.build"); err != nil {
		return err
	}
	built, err := filepath.Glob(e.path("_output/bin/*/provider"))
	if err != nil || len(built) == 0 {
		return fmt.Errorf("make go.build produced no provider binary: %w", err)
	}
	if _, err := e.exec(e.Dir, "", built[0], "--help"); err != nil {
		return err
	}
	mk, err := e.read(makeFragment)
	if err != nil {
		return err
	}
	m := tfCLIVersion.FindStringSubmatch(mk)
	if m == nil {
		return fmt.Errorf("hack/xp-provider-gen.mk pins no TERRAFORM_VERSION")
	}
	kubeconfig := filepath.Join(e.Work, "unreachable.kubeconfig")
	if err := os.WriteFile(kubeconfig, []byte(fakeKubeconfig), 0o600); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(e.Ctx, startupWatchdog)
	defer cancel()
	timed := *e
	timed.Ctx = ctx
	out, _ := timed.execEnv([]string{"KUBECONFIG=" + kubeconfig}, e.Dir, "", built[0],
		"--terraform-version="+m[1], "--terraform-provider-source="+tfProvider,
		"--terraform-provider-version="+tfTo, "--debug")
	if strings.Contains(out, "panic:") || strings.Contains(out, "runtime error") {
		return fmt.Errorf("the provider panicked registering its scheme:\n%s", out)
	}
	return contains(out, unreachableAPI, "the provider's startup against an unreachable API server")
}

// scaffoldTests test the scaffold's own files. They are no part of the overlay,
// because an older release fails them until update-to-head has replaced or added
// those files.
var scaffoldTests = map[string]string{
	"resolve_test.go":      "internal/clients",
	"plaintext_test.go":    "config",
	"initprovider_test.go": "config",
}

// stageScaffoldTests checks that a user's credentials and text cannot act in the
// provider's pod, and that the provider says when it ignores initProvider.
func stageScaffoldTests(e *Env) error {
	main, err := e.read(providerMain)
	if err != nil {
		return err
	}
	if err := contains(main, "config.PlainTextSetup(", providerMain); err != nil {
		return err
	}
	for name, dir := range scaffoldTests {
		// #nosec G304 -- fixed names in this repository
		b, err := os.ReadFile(filepath.Join(e.Repo, "test/e2e/testdata", name))
		if err != nil {
			return err
		}
		if err := e.write(filepath.Join(dir, name), b); err != nil {
			return err
		}
	}
	if _, err := e.exec(e.Dir, "", "go", "test", "-count=1", "./internal/clients/", "./config/"); err != nil {
		return err
	}
	for name, dir := range scaffoldTests {
		if err := os.Remove(e.path(filepath.Join(dir, name))); err != nil {
			return err
		}
	}
	return nil
}

// assertControllersStarted waits for the deployed provider to log that it
// started a controller for every kind it generated and for ProviderConfig. A
// provider can be Healthy while a generated controller never registers, and
// only the kind the cluster stages reconcile would show it.
func assertControllersStarted(e *Env) error {
	return e.eventually("controllers not yet started", func() (string, error) {
		logs, err := e.kubectl("", "-n", crossplaneNS, "logs", "-l", providerLabel+"="+provider,
			"--all-containers", "--tail=-1")
		if err != nil {
			return "", err
		}
		return strings.Join(unstartedControllers(logs, e.F.Kinds), ","), nil
	}, "")
}

// unstartedControllers names the kinds, and ProviderConfig, that no
// "Starting Controller" line of the provider's log mentions.
func unstartedControllers(logs string, kinds []string) []string {
	var missing []string
	for _, name := range append(slices.Clone(kinds), "ProviderConfig") {
		started := slices.ContainsFunc(strings.Split(logs, "\n"), func(line string) bool {
			return strings.Contains(line, startedMark) && strings.Contains(strings.ToLower(line), strings.ToLower(name))
		})
		if !started {
			missing = append(missing, name)
		}
	}
	return missing
}
