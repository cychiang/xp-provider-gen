package config

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/crossplane/crossplane-runtime/v2/pkg/feature"
	"github.com/crossplane/crossplane-runtime/v2/pkg/resource"
	ujconfig "github.com/crossplane/upjet/v2/pkg/config"
	"github.com/crossplane/upjet/v2/pkg/terraform"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/xpg-e2e/provider-acme/apis/namespaced/core/v1alpha1"
)

// The text of a resource and of its credentials must reach Terraform as text.
func TestUserTextIsPlainText(t *testing.T) {
	const expr = "${1+1}"
	type named string
	text := func(s string) *string { return &s }
	mg := &v1alpha1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: "example", Namespace: "team-a", UID: "1"}}
	mg.Spec.ForProvider.Data = map[string]*string{
		"field": text(expr), expr: text("key"), "escaped": text("$" + expr), "directive": text("%{if 1+1}x%{endif}"),
	}
	mg.Spec.InitProvider.BinaryData = map[string]*string{"init": text(expr)}
	cached := map[string]any{
		"text": expr, expr: "key", "list": []string{expr}, "map": map[string]string{expr: expr},
		"maps": []map[string]any{{"a": expr}}, "named": named(expr), "pointer": text(expr), "number": 7,
	}

	pc := GetProviderNamespaced()
	r := pc.Resources["kubernetes_config_map"]
	r.ExternalName.SetIdentifierArgumentFn = func(base map[string]any, name string) { base["name"] = name + expr }
	plainTextArguments(pc)
	ts, err := PlainTextSetup(func(context.Context, client.Client, resource.Managed) (terraform.Setup, error) {
		return terraform.Setup{
			Requirement:   terraform.ProviderRequirement{Source: "hashicorp/kubernetes", Version: "2.38.0"},
			Configuration: cached,
		}, nil
	})(t.Context(), nil, mg)
	if err != nil {
		t.Fatal(err)
	}

	features := &feature.Flags{}
	features.Enable(feature.EnableBetaManagementPolicies)
	dir := t.TempDir()
	fp, err := terraform.NewFileProducer(t.Context(), nil, dir, mg, ts, r, terraform.WithFileProducerFeatures(features))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fp.WriteMainTF(); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "main.tf.json"))
	if err != nil {
		t.Fatal(err)
	}
	if left := strings.NewReplacer("$${", "", "%%{", "").Replace(string(raw)); strings.Contains(left, "${") || strings.Contains(left, "%{") {
		t.Errorf("main.tf.json holds an expression:\n%s", raw)
	}
	if got, want := strings.Count(string(raw), "1+1"), 14; got != want {
		t.Errorf("main.tf.json holds %d of %d texts:\n%s", got, want, raw)
	}
	if *mg.Spec.ForProvider.Data["field"] != expr || cached["text"] != expr {
		t.Error("the resource or the author's configuration changed")
	}
}

// The provider itself must escape the arguments of every resource, in both scopes.
func TestEveryResourceTakesPlainText(t *testing.T) {
	for scope, pc := range map[string]*ujconfig.Provider{"cluster": GetProvider(), "namespaced": GetProviderNamespaced()} {
		if len(pc.Resources) == 0 {
			t.Errorf("%s: no resources", scope)
		}
		for name, r := range pc.Resources {
			base := map[string]any{"text": "${1+1}"}
			if r.ExternalName.SetIdentifierArgumentFn != nil {
				r.ExternalName.SetIdentifierArgumentFn(base, "")
			}
			if base["text"] != "$${1+1}" {
				t.Errorf("%s %s: Terraform gets %q", scope, name, base["text"])
			}
		}
	}
}

func TestPlainTextRefusesAValueItCannotEncode(t *testing.T) {
	_, err := PlainTextSetup(func(context.Context, client.Client, resource.Managed) (terraform.Setup, error) {
		return terraform.Setup{Configuration: map[string]any{"broken": func() {}}}, nil
	})(t.Context(), nil, nil)
	if err == nil || !strings.Contains(err.Error(), "broken") {
		t.Errorf("got error %v, want one that names the argument", err)
	}
}
