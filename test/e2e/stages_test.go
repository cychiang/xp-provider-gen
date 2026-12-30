//go:build !windows

package main

import (
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func suite(cases string) string {
	return `<testsuites name="chainsaw-report"><testsuite name="` + lifecycleTest + `">` + cases + `</testsuite></testsuites>`
}

func TestAssertChainsawRanNeedsTheLifecycleTestInTheReport(t *testing.T) {
	cases := []struct {
		name    string
		report  string
		wantErr bool
	}{
		{"passed", suite(`<testcase name="` + lifecycleTest + `"/>`), false},
		{"skipped", suite(`<testcase name="` + lifecycleTest + `"><skipped/></testcase>`), true},
		{"failure", suite(`<testcase name="` + lifecycleTest + `"><failure message="x"/></testcase>`), true},
		{"error", suite(`<testcase name="` + lifecycleTest + `"><error message="x"/></testcase>`), true},
		{"absent", suite(`<testcase name="other"/>`), true},
		{"report without the test", `<testsuites><testsuite name="uptest"/></testsuites>`, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := filepath.Join(t.TempDir(), "junit.xml")
			if err := os.WriteFile(f, []byte(c.report), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := assertChainsawRan(f); (err != nil) != c.wantErr {
				t.Fatalf("assertChainsawRan = %v, wantErr %t", err, c.wantErr)
			}
		})
	}
}

func TestAssertChainsawRanFailsWithoutAReport(t *testing.T) {
	if err := assertChainsawRan(filepath.Join(t.TempDir(), "junit.xml")); err == nil {
		t.Fatal("a missing report passed")
	}
}

func TestAssertProviderPollsNeedsThePollArgOnTheProviderDeployment(t *testing.T) {
	deploy := func(label, args string) string {
		return `{"items":[{"spec":{"selector":{"matchLabels":{"pkg.crossplane.io/provider":"` + label + `"}},` +
			`"template":{"spec":{"containers":[{"args":[` + args + `]}]}}}}]}`
	}
	cases := []struct {
		name        string
		deployments string
		wantErr     bool
	}{
		{"short poll applied", deploy(provider, `"--debug","`+pollArg+`"`), false},
		{"fallback runtime config", deploy(provider, `"--debug"`), true},
		{"another provider's deployment", deploy("provider-other", `"`+pollArg+`"`), true},
		{"no deployments", `{"items":[]}`, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if err := assertProviderPolls(c.deployments); (err != nil) != c.wantErr {
				t.Fatalf("assertProviderPolls = %v, wantErr %t", err, c.wantErr)
			}
		})
	}
}

func owned(files map[string]string) map[string][]byte {
	m := map[string][]byte{}
	for rel, s := range files {
		m[rel] = []byte(s)
	}
	return m
}

func TestCompareToolOwnedNeedsTheFreshScaffoldsFilesWithTheSameBytes(t *testing.T) {
	required := []string{connectorGo, widgetWiring, makeFragment}
	fresh := func() map[string]string {
		m := map[string]string{}
		for _, rel := range required {
			m[rel] = "head " + rel
		}
		return m
	}
	tampered := fresh()
	tampered[required[0]] = "stale"
	missing := fresh()
	delete(missing, required[1])
	extra := fresh()
	extra["internal/old.go"] = "a file head no longer renders"
	noConnector := fresh()
	delete(noConnector, required[0])

	twoWrong := fresh()
	twoWrong[required[0]] = "stale"
	delete(twoWrong, required[1])
	twoWrong["internal/old.go"] = "a file head no longer renders"
	n := len(required)

	cases := []struct {
		name                string
		got, want           map[string]string
		wantErr             string
		wantCompared, wantD *int
	}{
		{"identical", fresh(), fresh(), "", counted(n), counted(0)},
		{"a stale file", tampered, fresh(), "differs from a fresh scaffold: " + required[0], counted(n), counted(1)},
		{"a file update never wrote", missing, fresh(), "missing after update: " + required[1], counted(n), counted(1)},
		{"a file update left behind", extra, fresh(), "not in a fresh scaffold: internal/old.go", counted(n), counted(1)},
		{"three wrong at once", twoWrong, fresh(), "differs from a fresh scaffold", counted(n), counted(3)},
		{"an empty fresh set", fresh(), nil, errNoOwned.Error(), nil, nil},
		{"a fresh set without the connector", noConnector, noConnector, "no tool-owned " + required[0], nil, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			compared, differing, err := compareToolOwned(owned(c.got), owned(c.want), required)
			if c.wantErr == "" && err != nil {
				t.Fatalf("compareToolOwned = %v, want nil", err)
			}
			if c.wantErr != "" && (err == nil || !strings.Contains(err.Error(), c.wantErr)) {
				t.Fatalf("compareToolOwned = %v, want %q", err, c.wantErr)
			}
			if countOrNA(compared) != countOrNA(c.wantCompared) || countOrNA(differing) != countOrNA(c.wantD) {
				t.Fatalf("compared %s, differing %s, want %s and %s",
					countOrNA(compared), countOrNA(differing), countOrNA(c.wantCompared), countOrNA(c.wantD))
			}
		})
	}
}

func TestMakeSkippingGenerateSkipsOnlyGenerateAndReviewable(t *testing.T) {
	e := &Env{Ctx: t.Context(), Work: t.TempDir(), log: io.Discard}
	env, err := e.makeSkippingGenerate()
	if err != nil {
		t.Fatal(err)
	}
	for target, wantRan := range map[string]bool{"generate": false, "reviewable": false, "no-such-target": true} {
		_, err := e.execEnv(env, e.Work, "", filepath.Join(e.Work, "shim", "make"), target)
		if ran := err != nil; ran != wantRan {
			t.Errorf("make %s reached the real make: %t, want %t (%v)", target, ran, wantRan, err)
		}
	}
}

func TestCompareUserOwnedIgnoresGeneratedOutputAndFlagsAuthorFiles(t *testing.T) {
	const crd = "package/crds/acme.example_providerconfigs.yaml"
	const deepcopy = "apis/v1alpha1/zz_generated.deepcopy.go"
	const author = "internal/provider/options.go"
	const mine, oldGen, newGen = "mine", "old", "new"
	filter := func(m map[string]string) map[string][]byte {
		out := map[string][]byte{}
		for rel, b := range m {
			out[rel] = []byte(b)
		}
		return keepUserOwned(out)
	}
	before := map[string]string{author: mine, crd: oldGen, deepcopy: oldGen}
	cases := []struct {
		name        string
		now         map[string]string
		wantErr     string
		wantChanged int
	}{
		{"a controller-gen bump", map[string]string{author: mine, crd: newGen, deepcopy: newGen}, "", 0},
		{"a generated file update adds", map[string]string{author: mine, crd: oldGen, deepcopy: oldGen, "apis/v1alpha1/zz_generated.managed.go": newGen}, "", 0},
		{"an author file changes", map[string]string{author: "theirs", crd: oldGen, deepcopy: oldGen}, "changed by update: " + author, 1},
		{"an author file goes", map[string]string{crd: oldGen, deepcopy: oldGen}, "gone after update: " + author, 1},
		{"update adds an author file", map[string]string{author: mine, crd: oldGen, deepcopy: oldGen, "internal/provider/extra.go": "x"}, "added by update: internal/provider/extra.go", 1},
		{"a name that only resembles generated output", map[string]string{author: mine, "my_zz_generated.go": "x", "docs/package/crds/a.yaml": "x"}, "added by update: docs/package/crds/a.yaml\nadded by update: my_zz_generated.go", 2},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			changed, err := compareUserOwned(filter(before), filter(c.now))
			if c.wantErr == "" && err != nil {
				t.Fatalf("compareUserOwned = %v, want nil", err)
			}
			if c.wantErr != "" && (err == nil || !strings.Contains(err.Error(), c.wantErr)) {
				t.Fatalf("compareUserOwned = %v, want %q", err, c.wantErr)
			}
			if changed != c.wantChanged {
				t.Fatalf("changed %d, want %d", changed, c.wantChanged)
			}
		})
	}
}

func TestAssertLayoutNamesEveryMissingFile(t *testing.T) {
	dir := t.TempDir()
	e := &Env{Dir: dir}
	if err := os.WriteFile(filepath.Join(dir, "present"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := e.assertLayout([]string{"present"}); err != nil {
		t.Fatalf("assertLayout = %v, want nil", err)
	}
	err := e.assertLayout([]string{"present", "gone/a.go", "gone/b.go"})
	if err == nil || !strings.Contains(err.Error(), "gone/a.go\ngone/b.go") || strings.Contains(err.Error(), "present") {
		t.Fatalf("assertLayout = %v, want exactly the two missing files", err)
	}
}

func TestUpjetOutputIsLeftOutOfTheUserOwnedCheckButAuthorFilesAreNot(t *testing.T) {
	const author = "internal/clients/user.go"
	generated := []string{
		"internal/controller/cluster/core/secret/zz_controller.go", "apis/cluster/zz_register.go",
		"examples-generated/namespaced/core/v1alpha1/secret.yaml", "config/schema.json", "config/provider-metadata.yaml",
	}
	for _, rel := range generated {
		if !isGeneratedOutput(rel) {
			t.Errorf("%s is upjet's generated output and was not left out", rel)
		}
	}
	for _, rel := range []string{author, "config/serviceaccount/config.go", "docs/schema.json", "examples/core/configmap.yaml"} {
		if isGeneratedOutput(rel) {
			t.Errorf("%s is the author's and was left out", rel)
		}
	}
}

func TestAssertBumpedAcceptsOnlyTheVersionReplacedInTheMakefile(t *testing.T) {
	old := "export TERRAFORM_PROVIDER_VERSION ?= " + tfFrom + "\n" +
		"export TERRAFORM_NATIVE_PROVIDER_BINARY ?= terraform-provider-kubernetes_v" + tfFrom + "_x5\n# mine\n"
	bumped := strings.ReplaceAll(old, tfFrom, tfTo)
	for name, c := range map[string]struct {
		now     string
		wantErr bool
	}{
		"the version replaced":    {bumped, false},
		"nothing changed":         {old, true},
		"an edit besides":         {bumped + "# more\n", true},
		"one line left behind":    {strings.Replace(bumped, tfTo, tfFrom, 1), true},
		"an author line removed":  {strings.ReplaceAll(bumped, "# mine\n", ""), true},
		"the binary line missing": {strings.ReplaceAll(old, "terraform-provider-kubernetes_v"+tfFrom+"_x5", "x"), true},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "Makefile"), []byte(c.now), 0o600); err != nil {
				t.Fatal(err)
			}
			err := (&Env{Dir: dir}).assertBumped(old)
			if (err != nil) != c.wantErr {
				t.Fatalf("assertBumped = %v, wantErr %t", err, c.wantErr)
			}
		})
	}
}

func TestUpjetCreateAPINamesTheTerraformResource(t *testing.T) {
	for kind, want := range map[string]string{
		probeKind: "--terraform-resource=kubernetes_service_account", configMapKind: "--terraform-resource=kubernetes_config_map",
		volumeKind: "--terraform-resource=kubernetes_service_account",
	} {
		if args := upjetCreateAPI(kind); !slices.Contains(args, want) || !slices.Contains(args, "--kind="+kind) {
			t.Errorf("create api for %s is %v, want %s", kind, args, want)
		}
	}
}

func TestUnstartedControllersNamesTheKindsNoStartLineMentions(t *testing.T) {
	logs := `{"msg":"Starting Controller","controller":"managed/serviceaccount.core.example.m.com"}
{"msg":"Starting Controller","controller":"providerconfig/config.example.m.com"}
{"msg":"Starting workers","controller":"managed/configmap.core.example.m.com"}`
	got := unstartedControllers(logs, []string{probeKind, configMapKind})
	if want := []string{configMapKind}; !slices.Equal(got, want) {
		t.Errorf("unstarted %v, want %v: a worker line is not a started controller", got, want)
	}
	if got := unstartedControllers("", []string{probeKind}); !slices.Equal(got, []string{probeKind, "ProviderConfig"}) {
		t.Errorf("an empty log left %v unstarted", got)
	}
}

func gitRepo(t *testing.T, files map[string]string) *Env {
	t.Helper()
	e := &Env{Ctx: t.Context(), Dir: t.TempDir(), log: io.Discard, F: upjetFlavor}
	// Hiding the global and system config and the identity variables leaves no
	// identity, so with useConfigOnly any commit that does not pass its own
	// identity fails.
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	for _, k := range []string{"GIT_AUTHOR_NAME", "GIT_AUTHOR_EMAIL", "GIT_COMMITTER_NAME", "GIT_COMMITTER_EMAIL", "EMAIL", "GIT_CONFIG_COUNT", "GIT_CONFIG_PARAMETERS"} {
		t.Setenv(k, "")
		os.Unsetenv(k)
	}
	for _, args := range [][]string{{cmdInit, "-q"}, {"config", "user.useConfigOnly", "true"}} {
		if _, err := e.git(args...); err != nil {
			t.Fatal(err)
		}
	}
	for rel, s := range files {
		if err := e.write(rel, []byte(s)); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.commit(userLogicMsg); err != nil {
		t.Fatal(err)
	}
	return e
}

func TestStockCloneChecksOutTheNamedCommitAndFailsWhenThereIsNone(t *testing.T) {
	e := gitRepo(t, map[string]string{"a": "1"})
	if err := e.write("a", []byte("2")); err != nil {
		t.Fatal(err)
	}
	if err := e.commit("later"); err != nil {
		t.Fatal(err)
	}
	want, err := e.git("rev-parse", "HEAD~1")
	if err != nil {
		t.Fatal(err)
	}
	e.Work = t.TempDir()
	e.F = &Flavor{StockMsg: "no such commit"}
	if err := stageStockClone(e); err == nil {
		t.Error("stageStockClone found a commit no message names")
	}
	e.F = &Flavor{StockMsg: userLogicMsg}
	if err := stageStockClone(e); err != nil {
		t.Fatal(err)
	}
	got, err := e.exec(e.stock(), "", "git", "rev-parse", "HEAD")
	if err != nil || got != want {
		t.Errorf("the stock clone is at %q, %v, want %q", got, err, want)
	}
}

func TestSameTreeComparesPathsModesAndBytes(t *testing.T) {
	const script = "run.sh"
	cases := []struct {
		name   string
		change func(dir string) error
		want   string
	}{
		{"identical", func(string) error { return nil }, ""},
		{"other bytes", func(dir string) error {
			return os.WriteFile(filepath.Join(dir, script), []byte("b"), 0o600)
		}, "changed by a second scaffold: " + script},
		{"other mode", func(dir string) error {
			return os.Chmod(filepath.Join(dir, script), 0o700) // #nosec G302 -- the executable bit is what this case changes
		}, "changed by a second scaffold: " + script},
		{"extra file", func(dir string) error {
			return os.WriteFile(filepath.Join(dir, "new"), nil, 0o600)
		}, "added by a second scaffold: new"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			scaffold := func(change func(string) error) *Env {
				e := &Env{Ctx: t.Context(), Dir: t.TempDir(), F: &Flavor{GeneratedMsg: "scaffold"}, log: io.Discard}
				if err := os.WriteFile(filepath.Join(e.Dir, script), []byte("a"), 0o600); err != nil {
					t.Fatal(err)
				}
				if err := change(e.Dir); err != nil {
					t.Fatal(err)
				}
				if _, err := e.git("init", "-q"); err != nil {
					t.Fatal(err)
				}
				if err := e.commit("scaffold"); err != nil {
					t.Fatal(err)
				}
				return e
			}
			first := scaffold(func(string) error { return nil })
			if err := first.appendLine(script, "a later stage's change"); err != nil {
				t.Fatal(err)
			}
			if err := first.commit(userLogicMsg); err != nil {
				t.Fatal(err)
			}
			err := sameTree(first, scaffold(c.change))
			switch {
			case c.want == "" && err != nil:
				t.Fatalf("sameTree = %v, want nil", err)
			case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)):
				t.Fatalf("sameTree = %v, want %q", err, c.want)
			}
		})
	}
}
