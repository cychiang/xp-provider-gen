//go:build !windows

package main

import (
	"fmt"
	"strings"
)

const (
	initProviderFlag = "--enable-init-provider"
	setInBoth        = "serviceaccount.core.example.m.com/set-in-both"

	// setInBothYAML sets part of a Terraform set in forProvider and more of it in
	// initProvider. Terraform refuses that once the provider uses initProvider.
	setInBothYAML = `apiVersion: core.example.m.com/v1alpha1
kind: ServiceAccount
metadata:
  name: set-in-both
  namespace: ` + crossplaneNS + `
spec:
  forProvider:
    metadata: [{name: set-in-both, namespace: default}]
    secret: [{name: a}]
  initProvider:
    secret: [{name: a}, {name: b}]
  providerConfigRef: {name: default, kind: ProviderConfig}
`
	initOnceYAML = `apiVersion: core.example.m.com/v1alpha1
kind: ConfigMap
metadata:
  name: init-once
  namespace: ` + crossplaneNS + `
spec:
  forProvider:
    metadata: [{name: init-once, namespace: default}]
    data: {always: "1"}
  initProvider:
    data: {once: "1"}
  providerConfigRef: {name: default, kind: ProviderConfig}
`
)

// stageInitProvider checks both settings of --enable-init-provider. Off, the
// default, a resource that Terraform would refuse syncs and can be deleted, and
// the provider says that it ignores the field. On, the field sets a value once.
func stageInitProvider(e *Env) error {
	// The provider's pod may write ConfigMaps, but no ServiceAccounts.
	if _, err := e.kubectl("", "create", "clusterrolebinding", "e2e-provider", "--clusterrole=cluster-admin",
		"--group=system:serviceaccounts:"+crossplaneNS); err != nil {
		return err
	}
	if err := e.applySynced(setInBothYAML, setInBoth); err != nil {
		return err
	}
	if err := e.assertIgnoredLines("set-in-both", 1); err != nil {
		return err
	}
	if _, err := e.kubectl("", "-n", crossplaneNS, "delete", setInBoth, "--timeout=60s"); err != nil {
		return err
	}
	if err := e.addProviderArg(initProviderFlag); err != nil {
		return err
	}
	if err := e.assertInitProviderSetsOnce(); err != nil {
		return err
	}
	return e.assertIgnoredLines("init-once", 0)
}

// assertIgnoredLines counts how often the provider logged that it ignores the
// initProvider of the named resource.
func (e *Env) assertIgnoredLines(name string, want int) error {
	logs, err := e.kubectl("", "-n", crossplaneNS, "logs", "-l", providerLabel+"="+provider, "--tail=-1")
	if err != nil {
		return err
	}
	n := 0
	for line := range strings.Lines(logs) {
		if strings.Contains(line, "Ignoring spec.initProvider") && strings.Contains(line, `"`+name+`"`) {
			n++
		}
	}
	if n != want {
		return fmt.Errorf("the provider logged %d times that it ignores the initProvider of %s, want %d", n, name, want)
	}
	return nil
}

// assertInitProviderSetsOnce edits both fields of the external object by hand.
// The provider must restore the one in forProvider and leave the other alone.
func (e *Env) assertInitProviderSetsOnce() error {
	const managed = "configmap.core.example.m.com/init-once"
	if err := e.applySynced(initOnceYAML, managed); err != nil {
		return err
	}
	data := func() (string, error) {
		return e.kubectl("", "-n", externalNS, "get", "configmap", "init-once",
			"-o", "jsonpath={.data.always},{.data.once}")
	}
	if err := e.eventually("initProvider sets a value on create", data, "1,1"); err != nil {
		return err
	}
	if _, err := e.kubectl("", "-n", externalNS, "patch", "configmap", "init-once", "--type=merge",
		"-p", `{"data":{"always":"2","once":"2"}}`); err != nil {
		return err
	}
	if err := e.eventually("only forProvider is restored", data, "1,2"); err != nil {
		return err
	}
	_, err := e.kubectl("", "-n", crossplaneNS, "delete", managed, "--timeout=60s")
	return err
}

func (e *Env) applySynced(manifest, managed string) error {
	if _, err := e.kubectl(manifest, "apply", "-f", "-"); err != nil {
		return err
	}
	for _, cond := range []string{"Ready", "Synced"} {
		_, err := e.kubectl("", "-n", crossplaneNS, "wait", managed, "--for=condition="+cond, "--timeout=60s")
		if err != nil {
			return err
		}
	}
	return nil
}

// addProviderArg restarts the provider with one more argument, and waits until
// only the new pod is left.
func (e *Env) addProviderArg(arg string) error {
	config, err := e.kubectl("", "get", "provider.pkg", provider, "-o", "jsonpath={.spec.runtimeConfigRef.name}")
	if err != nil {
		return err
	}
	const args = "/spec/deploymentTemplate/spec/template/spec/containers/0/args/-"
	patch := fmt.Sprintf(`[{"op":"add","path":%q,"value":%q}]`, args, arg)
	if _, err := e.kubectl("", "patch", "deploymentruntimeconfig", config, "--type=json", "-p", patch); err != nil {
		return err
	}
	return e.eventually("the provider runs with "+arg, func() (string, error) {
		return e.kubectl("", "-n", crossplaneNS, "get", "pods", "-l", providerLabel+"="+provider, "-o",
			"jsonpath={range .items[*]}{.spec.containers[0].args[-1:]}={.status.containerStatuses[0].ready};{end}")
	}, arg+"=true;")
}
